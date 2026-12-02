-- Chat search, shared files (UX3-T03s, docs/specs/chat.md). The channels a
-- caller may read are decided here once (the same rules as ChatChannel); every
-- other query of the search reads only inside that set. Matching uses the
-- folded text (app_fold, 00120) with LIKE on an escaped pattern; ranking is
-- app_match_rank (0 starts with, 1 a word starts with, 2 contains, 3 not
-- ranked). The candidates are the matches among each channel's newest @win
-- messages, ranked and paged by the handler.

-- The channels of a class the caller may read now: the class channel for its
-- owner (on or off) or an active member while its switch is on; a DM for the
-- owner (while its member is active) or the member herself while the DM
-- switch is on. member_name and member_account_id are a DM's student.
-- name: ChatSearchChannels :many
SELECT ch.id, ch.kind, ch.member_id, coalesce(app_name(da.display_name, da.display_name_ar), '')::text AS member_name, dm.account_id AS member_account_id
FROM chat_channels ch
JOIN classes c ON c.id = ch.class_id AND c.org_id = ch.org_id
LEFT JOIN class_members dm ON dm.id = ch.member_id AND dm.class_id = ch.class_id AND dm.org_id = ch.org_id
LEFT JOIN accounts da ON da.id = dm.account_id AND da.org_id = ch.org_id
WHERE ch.class_id = @class_id AND ch.org_id = @org_id AND c.org_id = @org_id
  AND (c.owner_id = @account_id OR CASE WHEN ch.kind = 'class' THEN c.chat_class_enabled ELSE c.chat_dm_enabled END)
  AND CASE WHEN ch.kind = 'class' THEN
        c.owner_id = @account_id OR EXISTS (
          SELECT 1 FROM class_members m
          WHERE m.class_id = ch.class_id AND m.org_id = @org_id AND m.account_id = @account_id AND m.status = 'active')
      ELSE coalesce(dm.status = 'active' AND da.status <> 'disabled' AND (dm.account_id = @account_id OR c.owner_id = @account_id), false) END
ORDER BY ch.kind, ch.id;

-- The message candidates and the coverage of each channel, in ONE statement
-- (one snapshot, so a concurrent insert or delete cannot make the hits and the
-- window's bounds disagree): the channel's newest @win live messages (and one
-- more, to know the channel goes further back) are read and matched. Two kinds of rows come back, told apart by id:
--   a hit row: the matching message (id, rank); n, oldest, oldest_at unused;
--   a window row, id = the zero uuid: how many messages the window held (n),
--   its oldest id and that message's time, and whether the channel has live
--   messages older than the window (has_older: the search did not cover them).
-- A channel with no live message has no window row. The handler caps a
-- channel's hits at 1001. Only the window's rows are folded (app_fold is not
-- leakproof, so under RLS no index can serve it: the window is the bound).
-- (The window reads one row more than @win: its presence is has_older.)
-- name: ChatSearchMessageWindow :many
WITH recent AS MATERIALIZED (
  SELECT c.channel_id, w.id, w.sender_id, w.created_at, w.fb, row_number() OVER (PARTITION BY c.channel_id ORDER BY w.id DESC) AS rn
  FROM unnest(@channels::uuid[]) AS c(channel_id)
  CROSS JOIN LATERAL (
    SELECT m.id, m.sender_id, m.created_at, app_fold(m.body) AS fb
    FROM chat_messages m
    WHERE m.channel_id = c.channel_id AND m.org_id = @org_id AND m.deleted_at IS NULL
    ORDER BY m.id DESC
    LIMIT @win_plus_one::int) w),
stats AS (
  SELECT r.channel_id, least(max(r.rn), @win::int)::int AS n, (max(r.rn) > @win::int) AS has_older,
         (array_agg(r.id ORDER BY r.id))[CASE WHEN max(r.rn) > @win::int THEN 2 ELSE 1 END] AS oldest,
         (array_agg(r.created_at ORDER BY r.id))[CASE WHEN max(r.rn) > @win::int THEN 2 ELSE 1 END] AS oldest_at
  FROM recent r GROUP BY r.channel_id)
SELECT s.channel_id::uuid AS channel_id, '00000000-0000-0000-0000-000000000000'::uuid AS id, 0::int AS rank,
       s.n, s.oldest::uuid AS oldest, s.oldest_at::timestamptz AS oldest_at, s.has_older::boolean AS has_older
FROM stats s
UNION ALL
SELECT r.channel_id::uuid, r.id, coalesce(app_match_rank(r.fb, @q::text), 3)::int, 0::int,
       '00000000-0000-0000-0000-000000000000'::uuid, '1970-01-01 00:00:00+00'::timestamptz, false
FROM recent r
WHERE r.rn <= @win::int AND r.fb LIKE @pattern::text
  AND (sqlc.narg(from_id)::uuid IS NULL OR r.sender_id = sqlc.narg(from_id)::uuid)
  AND (sqlc.narg(since)::timestamptz IS NULL OR r.created_at >= sqlc.narg(since)::timestamptz)
  AND (sqlc.narg(until)::timestamptz IS NULL OR r.created_at < sqlc.narg(until)::timestamptz);

-- The messages of a page of candidates, with their sender and attachment.
-- name: ChatSearchMessagesByID :many
SELECT m.id, m.channel_id, m.sender_id, coalesce(app_name(a.display_name, a.display_name_ar), '')::text AS sender_name, a.kind AS sender_kind, m.body, m.created_at,
       m.file_id, f.name AS file_name, f.mime AS file_mime, f.size AS file_size
FROM chat_messages m
LEFT JOIN accounts a ON a.id = m.sender_id AND (a.org_id IS NULL OR a.org_id = m.org_id)
LEFT JOIN files f ON f.id = m.file_id AND f.org_id = m.org_id
WHERE m.org_id = @org_id AND m.channel_id = ANY(@channels::uuid[]) AND m.deleted_at IS NULL AND m.id = ANY(@ids::uuid[]);

-- The file candidates of each channel: the live messages whose attachment's
-- name matches, newest first, at most 1001 per channel. The inner query walks
-- the channel's newest @win attachments (chat_messages_channel_file_idx) and
-- only those names are folded, whatever the size of the files table.
-- name: ChatSearchFileCandidates :many
SELECT c.channel_id::uuid AS channel_id, x.id, x.rank
FROM unnest(@channels::uuid[]) AS c(channel_id)
CROSS JOIN LATERAL (
  SELECT r.id, coalesce(app_match_rank(app_fold(f.name), @q::text), 3)::int AS rank
  FROM (
    SELECT m.id, m.org_id, m.file_id, m.sender_id, m.created_at
    FROM chat_messages m
    WHERE m.channel_id = c.channel_id AND m.org_id = @org_id AND m.deleted_at IS NULL AND m.file_id IS NOT NULL
    ORDER BY m.id DESC
    LIMIT @win::int) r
  JOIN files f ON f.id = r.file_id AND f.org_id = r.org_id AND f.purpose = 'chat_attachment'
  WHERE app_fold(f.name) LIKE @pattern::text
    AND (sqlc.narg(from_id)::uuid IS NULL OR r.sender_id = sqlc.narg(from_id)::uuid)
    AND (sqlc.narg(since)::timestamptz IS NULL OR r.created_at >= sqlc.narg(since)::timestamptz)
    AND (sqlc.narg(until)::timestamptz IS NULL OR r.created_at < sqlc.narg(until)::timestamptz)
  ORDER BY r.id DESC
  LIMIT 1001) x;

-- The file hits of a page of candidates (message ids).
-- name: ChatSearchFilesByID :many
SELECT m.id, m.channel_id, m.sender_id, coalesce(app_name(a.display_name, a.display_name_ar), '')::text AS sender_name, a.kind AS sender_kind, m.created_at,
       f.id AS file_id, f.name AS file_name, f.mime AS file_mime, f.size AS file_size
FROM chat_messages m
JOIN files f ON f.id = m.file_id AND f.org_id = m.org_id
LEFT JOIN accounts a ON a.id = m.sender_id AND (a.org_id IS NULL OR a.org_id = m.org_id)
WHERE m.org_id = @org_id AND m.channel_id = ANY(@channels::uuid[]) AND m.deleted_at IS NULL AND m.file_id IS NOT NULL AND m.id = ANY(@ids::uuid[]);

-- The people whose name matches: the class's owner and members who wrote a
-- live message in a readable channel, or who are in dm_people (the people the
-- caller has a readable DM with, computed from the readable channels). Both
-- name versions match, the better rank kept (N-T03s). Ranked, then by name.
-- name: ChatSearchPeople :many
SELECT a.id, app_name(a.display_name, a.display_name_ar) AS name, coalesce(app_alt_name(a.display_name, a.display_name_ar), '')::text AS alt_name, a.kind,
       coalesce(least(app_match_rank(app_fold(a.display_name), @q::text), app_match_rank(app_fold(a.display_name_ar), @q::text)), 3)::int AS rank
FROM accounts a
WHERE (a.org_id IS NULL OR a.org_id = @org_id)
  AND a.id IN (
    SELECT c.owner_id FROM classes c WHERE c.id = @class_id AND c.org_id = @org_id
    UNION SELECT cm.account_id FROM class_members cm WHERE cm.class_id = @class_id AND cm.org_id = @org_id)
  AND (app_fold(a.display_name) LIKE @pattern::text OR app_fold(a.display_name_ar) LIKE @pattern::text)
  AND (a.id = ANY(@dm_people::uuid[]) OR EXISTS (
    SELECT 1 FROM unnest(@channels::uuid[]) AS rc(id)
    WHERE EXISTS (SELECT 1 FROM chat_messages m WHERE m.sender_id = a.id AND m.channel_id = rc.id AND m.deleted_at IS NULL AND m.org_id = @org_id)))
ORDER BY rank, lower(app_name(a.display_name, a.display_name_ar)), a.id
LIMIT @lim;

-- The people hits counted up to 1001.
-- name: ChatSearchPeopleCount :one
SELECT count(*)::int FROM (
  SELECT 1 FROM accounts a
  WHERE (a.org_id IS NULL OR a.org_id = @org_id)
    AND a.id IN (
      SELECT c.owner_id FROM classes c WHERE c.id = @class_id AND c.org_id = @org_id
      UNION SELECT cm.account_id FROM class_members cm WHERE cm.class_id = @class_id AND cm.org_id = @org_id)
    AND (app_fold(a.display_name) LIKE @pattern::text OR app_fold(a.display_name_ar) LIKE @pattern::text)
    AND (a.id = ANY(@dm_people::uuid[]) OR EXISTS (
      SELECT 1 FROM unnest(@channels::uuid[]) AS rc(id)
      WHERE EXISTS (SELECT 1 FROM chat_messages m WHERE m.sender_id = a.id AND m.channel_id = rc.id AND m.deleted_at IS NULL AND m.org_id = @org_id)))
  LIMIT 1001) x;

-- One character's fold and whether the query's white-space rule takes it for
-- space: the handler maps a match in the folded text back to the original
-- text with them (highlight offsets).
-- name: ChatFoldChars :many
SELECT c::text AS ch, app_fold(c)::text AS folded, (c ~ '^\s$')::boolean AS is_space
FROM unnest(@chars::text[]) AS c;

-- The query folded as the columns are.
-- name: ChatFoldQuery :one
SELECT app_fold(@q::text)::text;

-- A channel's shared files, newest message first (keyset on the message id):
-- the page of messages is cut first on the channel's file index, then joined.
-- name: ChatChannelFiles :many
SELECT m.id AS message_id, m.channel_id, m.sender_id, coalesce(app_name(a.display_name, a.display_name_ar), '')::text AS sender_name, a.kind AS sender_kind, m.created_at,
       f.id AS file_id, f.name AS file_name, f.mime AS file_mime, f.size AS file_size
FROM (
  SELECT p.id, p.org_id, p.channel_id, p.sender_id, p.created_at, p.file_id
  FROM chat_messages p
  WHERE p.channel_id = @channel_id AND p.org_id = @org_id AND p.file_id IS NOT NULL AND p.deleted_at IS NULL
    AND p.id < coalesce(sqlc.narg(before)::uuid, 'ffffffff-ffff-ffff-ffff-ffffffffffff'::uuid)
  ORDER BY p.id DESC
  LIMIT @lim) m
JOIN files f ON f.id = m.file_id AND f.org_id = m.org_id
LEFT JOIN accounts a ON a.id = m.sender_id AND (a.org_id IS NULL OR a.org_id = m.org_id)
ORDER BY m.id DESC;
