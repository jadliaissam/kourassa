-- Class chat (M8-T01a, docs/specs/chat.md).

-- The class as the chat sees it, for an account that is its owner or one of
-- its active members (no row otherwise): the switches, what makes it
-- read-only, its class channel (null until first turned on) and, for a
-- member, their DM channel (null until first used, M8-T02a).
-- name: ChatClass :one
SELECT c.id, c.org_id, c.owner_id, c.chat_class_enabled, c.chat_dm_enabled, (c.owner_id = @account_id)::boolean AS is_owner,
       c.archived_at AS class_archived_at, o.archived_at AS org_archived_at,
       (CASE WHEN ow.status <> 'active' THEN ow.status WHEN om.status IS DISTINCT FROM 'active' THEN 'disabled' ELSE 'active' END)::text AS owner_status,
       ch.id AS channel_id, dm.id AS dm_channel_id, me.id AS member_id,
       -- The caller muted in the class channel (M8-T04a).
       -- A mute ends at chat_muted_until (UX3-T04s): the comparison is the expiry.
       (me.chat_muted_at IS NOT NULL AND (me.chat_muted_until IS NULL OR me.chat_muted_until > @now::timestamptz))::boolean AS muted,
       (CASE WHEN me.chat_muted_at IS NOT NULL AND me.chat_muted_until > @now::timestamptz THEN me.chat_muted_until END) AS muted_until,
       -- Unread (M8-T05a): others' live messages above the caller's read
       -- mark, counted up to 100 (the web shows 99+), 0 without a channel.
       -- ORDER BY id makes the planner walk chat_messages_channel_idx from the
       -- mark (UX3-T04s: without it a plan scanned the whole table).
       (SELECT count(*) FROM (
          SELECT 1 FROM chat_messages um
          WHERE um.channel_id = ch.id AND um.org_id = @org_id AND um.deleted_at IS NULL AND um.sender_id <> @account_id
            AND um.id > coalesce((SELECT r.last_read_id FROM chat_reads r WHERE r.channel_id = ch.id AND r.account_id = @account_id AND r.org_id = @org_id),
                                 '00000000-0000-0000-0000-000000000000'::uuid)
          ORDER BY um.id
          LIMIT 100) cu)::int AS class_unread,
       (SELECT count(*) FROM (
          SELECT 1 FROM chat_messages um
          WHERE um.channel_id = dm.id AND um.org_id = @org_id AND um.deleted_at IS NULL AND um.sender_id <> @account_id
            AND um.id > coalesce((SELECT r.last_read_id FROM chat_reads r WHERE r.channel_id = dm.id AND r.account_id = @account_id AND r.org_id = @org_id),
                                 '00000000-0000-0000-0000-000000000000'::uuid)
          ORDER BY um.id
          LIMIT 100) du)::int AS dm_unread
FROM classes c
JOIN orgs o ON o.id = c.org_id
-- Not an org filter: a professor's account is global (org_id NULL), readable from any scope.
JOIN accounts ow ON ow.id = c.owner_id AND ow.org_id IS NULL
LEFT JOIN org_memberships om ON om.org_id = c.org_id AND om.professor_id = c.owner_id
LEFT JOIN chat_channels ch ON ch.class_id = c.id AND ch.org_id = c.org_id AND ch.kind = 'class'
-- The caller's active membership (unique per class and account) and its DM.
LEFT JOIN class_members me ON me.class_id = c.id AND me.org_id = c.org_id AND me.account_id = @account_id AND me.status = 'active'
LEFT JOIN chat_channels dm ON dm.member_id = me.id AND dm.org_id = c.org_id AND dm.kind = 'dm'
WHERE c.id = @id AND c.org_id = @org_id
  AND (c.owner_id = @account_id OR me.id IS NOT NULL);

-- A channel and its class, for an account that may read it (no row
-- otherwise): a class channel's owner or active members; a DM's
-- (M8-T02a) class owner or its own member, only while that member is
-- active (a member who is not active hides the DM from both sides).
-- enabled is the switch of the channel's kind.
-- name: ChatChannel :one
SELECT ch.id, ch.kind, ch.class_id, ch.project_id,
       (CASE
          WHEN ch.kind = 'class' THEN c.chat_class_enabled
          WHEN ch.kind = 'dm' THEN c.chat_dm_enabled
          ELSE true
        END)::boolean AS enabled,
       (coalesce(c.owner_id, p.supervisor_id) = @account_id)::boolean AS is_owner,
       -- The channel's audience (M8-T05a typing): the owner and a DM's member's account.
       coalesce(c.owner_id, p.supervisor_id)::uuid AS owner_id, dm.account_id AS dm_account_id,
       coalesce(c.archived_at, p.archived_at) AS class_archived_at, o.archived_at AS org_archived_at,
       (CASE WHEN ow.status <> 'active' THEN ow.status WHEN om.status IS DISTINCT FROM 'active' THEN 'disabled' ELSE 'active' END)::text AS owner_status,
       -- The caller muted in this class channel (M8-T04a; never in a DM or project).
       (ch.kind = 'class' AND EXISTS (
          SELECT 1 FROM class_members mm
          WHERE mm.class_id = ch.class_id AND mm.org_id = @org_id AND mm.account_id = @account_id AND mm.status = 'active' AND mm.chat_muted_at IS NOT NULL
            AND (mm.chat_muted_until IS NULL OR mm.chat_muted_until > @now::timestamptz)))::boolean AS muted
FROM chat_channels ch
LEFT JOIN classes c ON c.id = ch.class_id AND c.org_id = ch.org_id
LEFT JOIN projects p ON p.id = ch.project_id AND p.org_id = ch.org_id
JOIN orgs o ON o.id = ch.org_id
-- Not an org filter: a professor's account is global (org_id NULL), readable from any scope.
JOIN accounts ow ON ow.id = coalesce(c.owner_id, p.supervisor_id) AND ow.org_id IS NULL
LEFT JOIN org_memberships om ON om.org_id = ch.org_id AND om.professor_id = coalesce(c.owner_id, p.supervisor_id)
LEFT JOIN class_members dm ON dm.id = ch.member_id AND dm.class_id = ch.class_id AND dm.org_id = ch.org_id
-- The DM member's account: a disabled one (a deleted student's "former"
-- account, app_purge_student) hides the DM like a member who left.
LEFT JOIN accounts da ON da.id = dm.account_id AND da.org_id = ch.org_id
WHERE ch.id = @id AND ch.org_id = @org_id
  AND CASE
        WHEN ch.kind = 'class' THEN
          c.id IS NOT NULL AND (c.owner_id = @account_id OR EXISTS (
            SELECT 1 FROM class_members m
            WHERE m.class_id = ch.class_id AND m.org_id = @org_id AND m.account_id = @account_id AND m.status = 'active'))
        WHEN ch.kind = 'dm' THEN
          c.id IS NOT NULL AND coalesce(dm.status = 'active' AND da.status <> 'disabled' AND (dm.account_id = @account_id OR c.owner_id = @account_id), false)
        ELSE
          p.id IS NOT NULL AND (p.supervisor_id = @account_id OR EXISTS (
            SELECT 1 FROM project_students ps
            WHERE ps.project_id = p.id AND ps.org_id = @org_id AND ps.account_id = @account_id))
      END;

-- The owner's switches.
-- name: SetClassChat :exec
UPDATE classes SET chat_class_enabled = @class_enabled, chat_dm_enabled = @dm_enabled, updated_at = now()
WHERE id = @id AND org_id = @org_id AND owner_id = @owner_id;

-- The class channel, made when the switch is first turned on.
-- name: EnsureClassChannel :exec
INSERT INTO chat_channels (id, org_id, class_id, kind) VALUES (@id, @org_id, @class_id, 'class')
ON CONFLICT (class_id) WHERE kind = 'class' DO NOTHING;

-- A write's first lock: the channel's class, shared (the switch, an
-- archive and every membership change lock the class row first, so they
-- wait for the write, or the write sees them). Before the channel's lock:
-- the class purge and the switch lock the class first too, so the order is
-- always class, then channel, then message (no deadlock cycle).
-- name: ShareChatClass :exec
SELECT 1 FROM classes c JOIN chat_channels ch ON ch.class_id = c.id AND ch.org_id = c.org_id
WHERE ch.id = @id AND ch.org_id = @org_id AND c.org_id = @org_id
FOR SHARE OF c;

-- name: ShareChatProject :exec
SELECT 1 FROM projects p JOIN chat_channels ch ON ch.project_id = p.id AND ch.org_id = p.org_id
WHERE ch.id = @id AND ch.org_id = @org_id AND p.org_id = @org_id
FOR SHARE OF p;

-- name: ProjectChatTopicsFor :many
SELECT p.supervisor_id AS account_id
FROM projects p
WHERE p.id = @project_id AND p.org_id = @org_id
UNION
SELECT ps.account_id
FROM project_students ps
JOIN accounts a ON a.id = ps.account_id AND a.org_id = ps.org_id AND a.status <> 'disabled'
WHERE ps.project_id = @project_id AND ps.org_id = @org_id;

-- A write's channel (a send, a delete), after ShareChatClass: the same
-- access as ChatChannel, the channel locked (writes to one channel run one
-- at a time, and read its last message id), the writer's name and kind
-- for the reply, and the participants of a DM (its events' user: topics).
-- Every insert into chat_messages must run after this lock and advance
-- the channel's last_message_id (SetChatChannelLast): the keyset ?after=
-- relies on ids growing in commit order per channel.
-- name: ChatWriteTarget :one
SELECT ch.id, ch.org_id, ch.kind, ch.class_id, ch.project_id, ch.last_message_id,
       (CASE
          WHEN ch.kind = 'class' THEN c.chat_class_enabled
          WHEN ch.kind = 'dm' THEN c.chat_dm_enabled
          ELSE true
        END)::boolean AS enabled,
       (coalesce(c.owner_id, p.supervisor_id) = @account_id)::boolean AS is_owner,
       coalesce(c.owner_id, p.supervisor_id)::uuid AS owner_id, dm.account_id AS dm_account_id,
       coalesce(c.archived_at, p.archived_at) AS class_archived_at, o.archived_at AS org_archived_at,
       (CASE WHEN ow.status <> 'active' THEN ow.status WHEN om.status IS DISTINCT FROM 'active' THEN 'disabled' ELSE 'active' END)::text AS owner_status,
       app_name(me.display_name, me.display_name_ar) AS my_name, me.kind AS my_kind,
       -- The caller muted in this class channel (M8-T04a; never in a DM or project).
       (ch.kind = 'class' AND EXISTS (
          SELECT 1 FROM class_members mm
          WHERE mm.class_id = ch.class_id AND mm.org_id = @org_id AND mm.account_id = @account_id AND mm.status = 'active' AND mm.chat_muted_at IS NOT NULL
            AND (mm.chat_muted_until IS NULL OR mm.chat_muted_until > @now::timestamptz)))::boolean AS muted
FROM chat_channels ch
LEFT JOIN classes c ON c.id = ch.class_id AND c.org_id = ch.org_id
LEFT JOIN projects p ON p.id = ch.project_id AND p.org_id = ch.org_id
JOIN orgs o ON o.id = ch.org_id
-- Not an org filter: a professor's account is global (org_id NULL), readable from any scope.
JOIN accounts ow ON ow.id = coalesce(c.owner_id, p.supervisor_id) AND ow.org_id IS NULL
LEFT JOIN org_memberships om ON om.org_id = ch.org_id AND om.professor_id = coalesce(c.owner_id, p.supervisor_id)
JOIN accounts me ON me.id = @account_id AND (me.org_id IS NULL OR me.org_id = ch.org_id)
LEFT JOIN class_members dm ON dm.id = ch.member_id AND dm.class_id = ch.class_id AND dm.org_id = ch.org_id
-- The DM member's account: a disabled one (a deleted student's "former"
-- account, app_purge_student) hides the DM like a member who left.
LEFT JOIN accounts da ON da.id = dm.account_id AND da.org_id = ch.org_id
WHERE ch.id = @id AND ch.org_id = @org_id
  AND CASE
        WHEN ch.kind = 'class' THEN
          c.id IS NOT NULL AND (c.owner_id = @account_id OR EXISTS (
            SELECT 1 FROM class_members m
            WHERE m.class_id = ch.class_id AND m.org_id = @org_id AND m.account_id = @account_id AND m.status = 'active'))
        WHEN ch.kind = 'dm' THEN
          c.id IS NOT NULL AND coalesce(dm.status = 'active' AND da.status <> 'disabled' AND (dm.account_id = @account_id OR c.owner_id = @account_id), false)
        ELSE
          p.id IS NOT NULL AND (p.supervisor_id = @account_id OR EXISTS (
            SELECT 1 FROM project_students ps
            WHERE ps.project_id = p.id AND ps.org_id = @org_id AND ps.account_id = @account_id))
      END
FOR NO KEY UPDATE OF ch;

-- name: SetChatChannelLast :exec
UPDATE chat_channels SET last_message_id = @last_id WHERE id = @id AND org_id = @org_id;

-- A new message (after ChatWriteTarget's lock; see there); no row when
-- (sender_id, client_id) exists. file_id (M8-T03a) is checked by the
-- caller and taken by TakeChatFile after this insert; another message's
-- file is refused by chat_messages_file_key (23505).
-- name: InsertChatMessage :one
INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body, file_id, reply_to_id)
VALUES (@id, @org_id, @class_id, @channel_id, @sender_id, @client_id, @body, sqlc.narg(file_id), sqlc.narg(reply_to_id))
ON CONFLICT (sender_id, client_id) DO NOTHING
RETURNING created_at;

-- A sent message's file (M8-T03a), after its insert: the sender's own
-- chat_attachment in the org, never sent before, marked uploaded (the
-- caller checked it in the bucket) and referenced once. A chat
-- attachment's uploaded_at is set here only, so it says the file was sent
-- once: a file is sent at most once, even after its message is deleted.
-- No row: not such a file (any more). The release is the table's trigger
-- (00093): a tombstone or a deleted message gives the reference back.
-- name: TakeChatFile :one
UPDATE files SET uploaded_at = now(), ref_count = ref_count + 1
WHERE id = @id AND org_id = @org_id AND owner_id = @owner_id AND purpose = 'chat_attachment' AND uploaded_at IS NULL
RETURNING id, name, mime, size;

-- The sender's message with that client id (a resend).
-- name: ChatMessageByClientID :one
SELECT id, channel_id FROM chat_messages WHERE sender_id = @sender_id AND client_id = @client_id AND org_id = @org_id;

-- One message as the channel shows it (a null sender: a deleted account;
-- its file, M8-T03a).
-- name: GetChatMessage :one
SELECT m.id, m.channel_id, m.sender_id, coalesce(app_name(a.display_name, a.display_name_ar), '')::text AS sender_name, a.kind AS sender_kind, m.body, m.created_at, m.deleted_at, m.deleted_by,
       m.file_id, f.name AS file_name, f.mime AS file_mime, f.size AS file_size,
       -- The reply's parent (UX3-T01s): its sender, a 141-character excerpt
       -- (the handler cuts it), its attachment's name; deleted_at set: a
       -- tombstone (no text is read).
       m.reply_to_id, pm.deleted_at AS reply_deleted_at, coalesce(app_name(pa.display_name, pa.display_name_ar), '')::text AS reply_sender_name,
       coalesce(CASE WHEN pm.deleted_at IS NULL THEN left(btrim(regexp_replace(pm.body, '\s+', ' ', 'g')), 141) END, '')::text AS reply_excerpt,
       coalesce(CASE WHEN pm.deleted_at IS NULL THEN pf.name END, '')::text AS reply_file_name,
       (pin.message_id IS NOT NULL)::boolean AS pinned,
       -- This message is the answer to answer_of (marked at answer_at); it is
       -- a question whose answer is answer_id.
       ans.question_id AS answer_of, ans.marked_at AS answer_at, acc.message_id AS answer_id
FROM chat_messages m
LEFT JOIN accounts a ON a.id = m.sender_id AND (a.org_id IS NULL OR a.org_id = m.org_id)
-- The attachment (M8-T03a): null when none or released.
LEFT JOIN files f ON f.id = m.file_id AND f.org_id = m.org_id
LEFT JOIN chat_messages pm ON pm.id = m.reply_to_id AND pm.org_id = m.org_id AND pm.channel_id = m.channel_id
LEFT JOIN accounts pa ON pa.id = pm.sender_id AND (pa.org_id IS NULL OR pa.org_id = pm.org_id)
LEFT JOIN files pf ON pf.id = pm.file_id AND pf.org_id = pm.org_id
LEFT JOIN chat_pins pin ON pin.message_id = m.id
LEFT JOIN chat_answers ans ON ans.message_id = m.id
LEFT JOIN chat_answers acc ON acc.question_id = m.id
WHERE m.id = @id AND m.org_id = @org_id;

-- A channel's page before a message, newest first (the newest page when
-- before is null; the bound keeps it an index range).
-- name: ChatMessagesBefore :many
SELECT m.id, m.channel_id, m.sender_id, coalesce(app_name(a.display_name, a.display_name_ar), '')::text AS sender_name, a.kind AS sender_kind, m.body, m.created_at, m.deleted_at, m.deleted_by,
       m.file_id, f.name AS file_name, f.mime AS file_mime, f.size AS file_size,
       -- The reply's parent (UX3-T01s): its sender, a 141-character excerpt
       -- (the handler cuts it), its attachment's name; deleted_at set: a
       -- tombstone (no text is read).
       m.reply_to_id, pm.deleted_at AS reply_deleted_at, coalesce(app_name(pa.display_name, pa.display_name_ar), '')::text AS reply_sender_name,
       coalesce(CASE WHEN pm.deleted_at IS NULL THEN left(btrim(regexp_replace(pm.body, '\s+', ' ', 'g')), 141) END, '')::text AS reply_excerpt,
       coalesce(CASE WHEN pm.deleted_at IS NULL THEN pf.name END, '')::text AS reply_file_name,
       (pin.message_id IS NOT NULL)::boolean AS pinned,
       -- This message is the answer to answer_of (marked at answer_at); it is
       -- a question whose answer is answer_id.
       ans.question_id AS answer_of, ans.marked_at AS answer_at, acc.message_id AS answer_id
FROM chat_messages m
LEFT JOIN accounts a ON a.id = m.sender_id AND (a.org_id IS NULL OR a.org_id = m.org_id)
-- The attachment (M8-T03a): null when none or released.
LEFT JOIN files f ON f.id = m.file_id AND f.org_id = m.org_id
LEFT JOIN chat_messages pm ON pm.id = m.reply_to_id AND pm.org_id = m.org_id AND pm.channel_id = m.channel_id
LEFT JOIN accounts pa ON pa.id = pm.sender_id AND (pa.org_id IS NULL OR pa.org_id = pm.org_id)
LEFT JOIN files pf ON pf.id = pm.file_id AND pf.org_id = pm.org_id
LEFT JOIN chat_pins pin ON pin.message_id = m.id
LEFT JOIN chat_answers ans ON ans.message_id = m.id
LEFT JOIN chat_answers acc ON acc.question_id = m.id
WHERE m.channel_id = @channel_id AND m.org_id = @org_id
  AND m.id < coalesce(sqlc.narg(before)::uuid, 'ffffffff-ffff-ffff-ffff-ffffffffffff'::uuid)
ORDER BY m.id DESC
LIMIT @lim;

-- A channel's page after a message (oldest first).
-- name: ChatMessagesAfter :many
SELECT m.id, m.channel_id, m.sender_id, coalesce(app_name(a.display_name, a.display_name_ar), '')::text AS sender_name, a.kind AS sender_kind, m.body, m.created_at, m.deleted_at, m.deleted_by,
       m.file_id, f.name AS file_name, f.mime AS file_mime, f.size AS file_size,
       -- The reply's parent (UX3-T01s): its sender, a 141-character excerpt
       -- (the handler cuts it), its attachment's name; deleted_at set: a
       -- tombstone (no text is read).
       m.reply_to_id, pm.deleted_at AS reply_deleted_at, coalesce(app_name(pa.display_name, pa.display_name_ar), '')::text AS reply_sender_name,
       coalesce(CASE WHEN pm.deleted_at IS NULL THEN left(btrim(regexp_replace(pm.body, '\s+', ' ', 'g')), 141) END, '')::text AS reply_excerpt,
       coalesce(CASE WHEN pm.deleted_at IS NULL THEN pf.name END, '')::text AS reply_file_name,
       (pin.message_id IS NOT NULL)::boolean AS pinned,
       -- This message is the answer to answer_of (marked at answer_at); it is
       -- a question whose answer is answer_id.
       ans.question_id AS answer_of, ans.marked_at AS answer_at, acc.message_id AS answer_id
FROM chat_messages m
LEFT JOIN accounts a ON a.id = m.sender_id AND (a.org_id IS NULL OR a.org_id = m.org_id)
-- The attachment (M8-T03a): null when none or released.
LEFT JOIN files f ON f.id = m.file_id AND f.org_id = m.org_id
LEFT JOIN chat_messages pm ON pm.id = m.reply_to_id AND pm.org_id = m.org_id AND pm.channel_id = m.channel_id
LEFT JOIN accounts pa ON pa.id = pm.sender_id AND (pa.org_id IS NULL OR pa.org_id = pm.org_id)
LEFT JOIN files pf ON pf.id = pm.file_id AND pf.org_id = pm.org_id
LEFT JOIN chat_pins pin ON pin.message_id = m.id
LEFT JOIN chat_answers ans ON ans.message_id = m.id
LEFT JOIN chat_answers acc ON acc.question_id = m.id
WHERE m.channel_id = @channel_id AND m.org_id = @org_id AND m.id > @after::uuid
ORDER BY m.id
LIMIT @lim;

-- A message's channel (a delete reads it before taking the channel's lock).
-- name: ChatMessageChannel :one
SELECT channel_id FROM chat_messages WHERE id = @id AND org_id = @org_id;

-- A message locked for its deletion (or a report on it, M8-T04a).
-- sender_member_id: the sender's membership in the message's class (the
-- owner's moderation delete audits it, never the account: the member row
-- moves to the "former" account when the student is deleted, M8-T06a);
-- NULL for the owner's own message or a deleted account's.
-- name: LockChatMessage :one
SELECT x.id, x.channel_id, x.class_id, x.sender_id, x.deleted_at, x.reply_to_id, m.id AS sender_member_id
FROM chat_messages x
LEFT JOIN class_members m ON m.class_id = x.class_id AND m.org_id = x.org_id AND m.account_id = x.sender_id
WHERE x.id = @id AND x.org_id = @org_id
FOR NO KEY UPDATE OF x;

-- The tombstone: the text and the file go (the trigger of 00093 releases
-- the file's reference), who and when stay.
-- name: TombstoneChatMessage :exec
UPDATE chat_messages SET body = '', file_id = NULL, deleted_at = @now::timestamptz, deleted_by = @by::uuid
WHERE id = @id AND org_id = @org_id AND deleted_at IS NULL;

-- DMs (M8-T02a).

-- A DM's get-or-create: the class shared (like a send's first lock: the
-- switches, an archive and every membership change lock the class row
-- first), with the target member and its DM channel (null until made). The
-- target is member_id when given, else the caller's own membership. A row
-- only when the member is active, its account not disabled (a deleted
-- student's memberships move to a disabled "former" account), and the
-- caller is the class's owner or that member. The member row is shared
-- too: a student's deletion (which moves the membership, then drops its
-- DM) waits for this open's commit, or this open sees it and finds no row.
-- name: ChatDMTarget :one
SELECT c.id AS class_id, c.org_id, c.chat_dm_enabled, (c.owner_id = @account_id)::boolean AS is_owner,
       c.archived_at AS class_archived_at, o.archived_at AS org_archived_at,
       (CASE WHEN ow.status <> 'active' THEN ow.status WHEN om.status IS DISTINCT FROM 'active' THEN 'disabled' ELSE 'active' END)::text AS owner_status,
       m.id AS member_id, ch.id AS channel_id
FROM classes c
JOIN orgs o ON o.id = c.org_id
-- Not an org filter: a professor's account is global (org_id NULL), readable from any scope.
JOIN accounts ow ON ow.id = c.owner_id AND ow.org_id IS NULL
LEFT JOIN org_memberships om ON om.org_id = c.org_id AND om.professor_id = c.owner_id
JOIN class_members m ON m.class_id = c.id AND m.org_id = c.org_id AND m.status = 'active'
  AND CASE WHEN sqlc.narg(member_id)::uuid IS NULL THEN m.account_id = @account_id ELSE m.id = sqlc.narg(member_id)::uuid END
JOIN accounts sa ON sa.id = m.account_id AND sa.org_id = c.org_id AND sa.status <> 'disabled'
LEFT JOIN chat_channels ch ON ch.member_id = m.id AND ch.org_id = c.org_id AND ch.kind = 'dm'
WHERE c.id = @id AND c.org_id = @org_id
  AND (c.owner_id = @account_id OR m.account_id = @account_id)
FOR SHARE OF c, m;

-- A member's DM channel, made once (a concurrent make waits on the unique
-- index and makes nothing: no row).
-- name: InsertDMChannel :one
INSERT INTO chat_channels (id, org_id, class_id, kind, member_id) VALUES (@id, @org_id, @class_id, 'dm', @member_id)
ON CONFLICT (member_id) WHERE kind = 'dm' DO NOTHING
RETURNING id;

-- name: DMChannelOf :one
SELECT id FROM chat_channels WHERE member_id = @member_id AND org_id = @org_id AND kind = 'dm';

-- The owner's DMs of a class: those with a message, of active members
-- whose account is not disabled,
-- newest last message first, keyset on last_message_id (unique: a message
-- id). The student's display name only (no email, no photo). unread
-- (M8-T05a): the student's live messages above the owner's read mark, up
-- to 100.
-- name: ChatDMList :many
SELECT ch.id, ch.member_id, app_name(a.display_name, a.display_name_ar) AS display_name, ch.last_message_id, lm.created_at AS last_message_at,
       (SELECT count(*) FROM (
          SELECT 1 FROM chat_messages um
          WHERE um.channel_id = ch.id AND um.org_id = @org_id AND um.deleted_at IS NULL AND um.sender_id <> @account_id
            AND um.id > coalesce((SELECT r.last_read_id FROM chat_reads r WHERE r.channel_id = ch.id AND r.account_id = @account_id AND r.org_id = @org_id),
                                 '00000000-0000-0000-0000-000000000000'::uuid)
          LIMIT 100) u)::int AS unread
FROM chat_channels ch
JOIN class_members m ON m.id = ch.member_id AND m.class_id = ch.class_id AND m.org_id = ch.org_id AND m.status = 'active'
JOIN accounts a ON a.id = m.account_id AND a.org_id = ch.org_id AND a.status <> 'disabled'
JOIN chat_messages lm ON lm.id = ch.last_message_id AND lm.org_id = ch.org_id
WHERE ch.class_id = @class_id AND ch.org_id = @org_id AND ch.kind = 'dm' AND ch.last_message_id IS NOT NULL
  AND ch.last_message_id < coalesce(sqlc.narg(before)::uuid, 'ffffffff-ffff-ffff-ffff-ffffffffffff'::uuid)
ORDER BY ch.last_message_id DESC
LIMIT @lim;

-- Moderation (M8-T04a).

-- A member of the owner's class to mute or unmute (after the class's lock,
-- classes.Locked): an active member whose account is not disabled.
-- name: ChatMuteTarget :one
SELECT m.id, m.account_id, m.chat_muted_at, m.chat_muted_until FROM class_members m
JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id AND a.status <> 'disabled'
WHERE m.id = @member_id AND m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active'
FOR NO KEY UPDATE OF m;

-- name: SetChatMute :exec
UPDATE class_members SET chat_muted_at = sqlc.narg(muted_at)::timestamptz, chat_muted_until = sqlc.narg(muted_until)::timestamptz
WHERE id = @member_id AND class_id = @class_id AND org_id = @org_id;

-- name: ChatClassTitle :one
SELECT title FROM classes WHERE id = @id AND org_id = @org_id;

-- A report, once per message and reporter (no row: already reported).
-- name: InsertChatReport :one
INSERT INTO chat_reports (id, org_id, class_id, message_id, reporter_id, author_id, kind, reason)
VALUES (@id, @org_id, @class_id, @message_id, @reporter_id, sqlc.narg(author_id), sqlc.narg(kind), sqlc.narg(reason))
ON CONFLICT (message_id, reporter_id) DO NOTHING
RETURNING created_at;

-- The owner's reports of a class, open or handled, newest first (keyset on
-- the report's id, a UUIDv7: before is the previous page's last id, the
-- greatest uuid for the first page), each with its message as the channel
-- shows it and the reporter's display name. One query per status so the
-- partial indexes chat_reports_open_idx and chat_reports_handled_idx serve
-- them in any plan (UX3-T04s).
-- name: ListOpenChatReports :many
SELECT r.id, r.kind, r.reason, r.created_at, r.handled_at, r.handled_by, r.decision, r.warned, r.mute_until,
       r.reporter_id, app_name(ra.display_name, ra.display_name_ar) AS reporter_name,
       m.id AS message_id, m.channel_id, m.sender_id, coalesce(app_name(sa.display_name, sa.display_name_ar), '')::text AS sender_name, sa.kind AS sender_kind, m.body,
       m.created_at AS message_created_at, m.deleted_at, m.deleted_by,
       m.file_id, f.name AS file_name, f.mime AS file_mime, f.size AS file_size
FROM chat_reports r
-- Only messages of the report's own class channel (the report route
-- checks it; the list does not trust it).
JOIN chat_messages m ON m.id = r.message_id AND m.org_id = r.org_id AND m.class_id = r.class_id
JOIN chat_channels ch ON ch.id = m.channel_id AND ch.org_id = m.org_id AND ch.class_id = r.class_id AND ch.kind = 'class'
JOIN accounts ra ON ra.id = r.reporter_id AND ra.org_id = r.org_id
LEFT JOIN accounts sa ON sa.id = m.sender_id AND (sa.org_id IS NULL OR sa.org_id = m.org_id)
LEFT JOIN files f ON f.id = m.file_id AND f.org_id = m.org_id
WHERE r.class_id = @class_id AND r.org_id = @org_id AND r.handled_at IS NULL AND r.id < @before::uuid
ORDER BY r.id DESC
LIMIT @lim;

-- name: ListHandledChatReports :many
SELECT r.id, r.kind, r.reason, r.created_at, r.handled_at, r.handled_by, r.decision, r.warned, r.mute_until,
       r.reporter_id, app_name(ra.display_name, ra.display_name_ar) AS reporter_name,
       m.id AS message_id, m.channel_id, m.sender_id, coalesce(app_name(sa.display_name, sa.display_name_ar), '')::text AS sender_name, sa.kind AS sender_kind, m.body,
       m.created_at AS message_created_at, m.deleted_at, m.deleted_by,
       m.file_id, f.name AS file_name, f.mime AS file_mime, f.size AS file_size
FROM chat_reports r
JOIN chat_messages m ON m.id = r.message_id AND m.org_id = r.org_id AND m.class_id = r.class_id
JOIN chat_channels ch ON ch.id = m.channel_id AND ch.org_id = m.org_id AND ch.class_id = r.class_id AND ch.kind = 'class'
JOIN accounts ra ON ra.id = r.reporter_id AND ra.org_id = r.org_id
LEFT JOIN accounts sa ON sa.id = m.sender_id AND (sa.org_id IS NULL OR sa.org_id = m.org_id)
LEFT JOIN files f ON f.id = m.file_id AND f.org_id = m.org_id
WHERE r.class_id = @class_id AND r.org_id = @org_id AND r.handled_at IS NOT NULL AND r.id < @before::uuid
ORDER BY r.id DESC
LIMIT @lim;

-- A report of the class marked handled once (no row: unknown, or already
-- handled; ChatReport tells which).
-- name: HandleChatReport :execrows
UPDATE chat_reports SET handled_at = @now::timestamptz, handled_by = @by::uuid, decision = 'dismiss'
WHERE id = @id AND class_id = @class_id AND org_id = @org_id AND handled_at IS NULL;

-- name: ChatReport :one
SELECT id, handled_at, handled_by FROM chat_reports WHERE id = @id AND class_id = @class_id AND org_id = @org_id;

-- Unread, typing, presence (M8-T05a).

-- Whether a message is one of the channel's (a read mark's target).
-- name: ChatMessageInChannel :one
SELECT EXISTS (SELECT 1 FROM chat_messages WHERE id = @id AND channel_id = @channel_id AND org_id = @org_id)::boolean;

-- The reader's mark moved forward only: a row the first time, else a
-- larger id (uuid order is the ids' order); no row when it would not move
-- (the same or a lower id). The conflict's row lock makes concurrent marks
-- keep the largest.
-- name: AdvanceChatRead :one
INSERT INTO chat_reads (channel_id, account_id, org_id, class_id, last_read_id, updated_at)
VALUES (@channel_id, @account_id, @org_id, @class_id, @last_read_id, now())
ON CONFLICT (channel_id, account_id) DO UPDATE SET last_read_id = excluded.last_read_id, updated_at = excluded.updated_at
WHERE chat_reads.last_read_id < excluded.last_read_id
RETURNING last_read_id;

-- name: ChatReadOf :one
SELECT last_read_id FROM chat_reads WHERE channel_id = @channel_id AND account_id = @account_id AND org_id = @org_id;

-- The caller's unread per class (the navigation), over the channels they
-- read in their classes that are not archived (nor their org): as the class's owner, the
-- class channel (on or off) and the DMs of active members whose account is
-- not disabled; as an active student, the class channel while on and her
-- own DM while the DM switch is on. Each channel counts others' live
-- messages above the caller's mark, up to 100. Classes without unread are
-- left out.
-- name: ChatUnreadByClass :many
WITH mine AS (
  -- The owner's: the class channel, and the DMs of active members.
  SELECT ch.id AS channel_id, c.id AS class_id
  FROM classes c
  JOIN orgs o ON o.id = c.org_id AND o.archived_at IS NULL
  JOIN chat_channels ch ON ch.class_id = c.id AND ch.org_id = c.org_id
  LEFT JOIN class_members dm ON dm.id = ch.member_id AND dm.class_id = c.id AND dm.org_id = c.org_id AND dm.status = 'active'
  LEFT JOIN accounts da ON da.id = dm.account_id AND da.org_id = c.org_id
  WHERE c.org_id = @org_id AND c.owner_id = @account_id AND c.archived_at IS NULL
    AND (ch.kind = 'class' OR coalesce(da.status <> 'disabled', false))
  UNION ALL
  -- An active student's: the class channel while on, her DM while on.
  SELECT ch.id, c.id
  FROM class_members me
  JOIN classes c ON c.id = me.class_id AND c.org_id = me.org_id AND c.archived_at IS NULL
  JOIN orgs o ON o.id = c.org_id AND o.archived_at IS NULL
  JOIN chat_channels ch ON ch.class_id = c.id AND ch.org_id = c.org_id
    AND ((ch.kind = 'class' AND c.chat_class_enabled) OR (ch.kind = 'dm' AND ch.member_id = me.id AND c.chat_dm_enabled))
  WHERE me.org_id = @org_id AND me.account_id = @account_id AND me.status = 'active' AND c.owner_id <> @account_id
)
SELECT mine.class_id, sum(u.n)::int AS unread
FROM mine
LEFT JOIN chat_reads r ON r.channel_id = mine.channel_id AND r.account_id = @account_id AND r.org_id = @org_id
CROSS JOIN LATERAL (
  SELECT count(*) AS n FROM (
    SELECT 1 FROM chat_messages um
    WHERE um.channel_id = mine.channel_id AND um.org_id = @org_id AND um.deleted_at IS NULL AND um.sender_id <> @account_id
      AND um.id > coalesce(r.last_read_id, '00000000-0000-0000-0000-000000000000'::uuid)
    LIMIT 100) x) u
GROUP BY mine.class_id
HAVING sum(u.n) > 0
ORDER BY mine.class_id
LIMIT 500;

-- The presence's audience of a class for its owner: the active student
-- members whose account is not disabled (their account, to find their
-- sockets).
-- name: ChatPresenceMembers :many
SELECT m.id, m.account_id FROM class_members m
JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id AND a.status <> 'disabled'
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active'
ORDER BY m.id;

-- Reactions, replies, pins, accepted answers (UX3-T01s).

-- A reply's parent: a live message of the channel (no row otherwise), with
-- what the reply shows of it.
-- name: ChatReplyTarget :one
SELECT m.id, coalesce(app_name(pa.display_name, pa.display_name_ar), '')::text AS sender_name,
       left(btrim(regexp_replace(m.body, '\s+', ' ', 'g')), 141)::text AS excerpt, coalesce(f.name, '')::text AS file_name
FROM chat_messages m
LEFT JOIN accounts pa ON pa.id = m.sender_id AND (pa.org_id IS NULL OR pa.org_id = m.org_id)
LEFT JOIN files f ON f.id = m.file_id AND f.org_id = m.org_id
WHERE m.id = @id AND m.channel_id = @channel_id AND m.org_id = @org_id AND m.deleted_at IS NULL;

-- A page's reactions in one query (the ids are at most a page): the count
-- per message and emoji, whether the caller is among them, in the order of
-- the first reaction.
-- name: ChatReactionsOf :many
SELECT message_id, emoji, count(*)::int AS n, bool_or(account_id = @account_id)::boolean AS mine
FROM chat_reactions
WHERE org_id = @org_id AND message_id = ANY (@ids::uuid[])
GROUP BY message_id, emoji
ORDER BY message_id, min(created_at), emoji;

-- A reaction of the caller on a live message (no row: the message is
-- deleted or unknown; already there: nothing). The channel, the class and
-- the org are the message's.
-- name: AddChatReaction :execrows
INSERT INTO chat_reactions (message_id, account_id, emoji, org_id, class_id, channel_id)
SELECT m.id, @account_id, @emoji, m.org_id, m.class_id, m.channel_id
FROM chat_messages m WHERE m.id = @message_id AND m.org_id = @org_id AND m.deleted_at IS NULL
ON CONFLICT (message_id, account_id, emoji) DO NOTHING;

-- name: RemoveChatReaction :execrows
DELETE FROM chat_reactions WHERE message_id = @message_id AND account_id = @account_id AND emoji = @emoji AND org_id = @org_id;

-- name: CountChatPins :one
SELECT count(*)::int FROM chat_pins WHERE channel_id = @channel_id AND org_id = @org_id;

-- name: AddChatPin :execrows
INSERT INTO chat_pins (message_id, org_id, class_id, channel_id, pinned_by)
VALUES (@message_id, @org_id, @class_id, @channel_id, @pinned_by)
ON CONFLICT (message_id) DO NOTHING;

-- name: RemoveChatPin :execrows
DELETE FROM chat_pins WHERE message_id = @message_id AND org_id = @org_id;

-- A channel's pinned messages as the channel shows them, newest pin first,
-- at most lim.
-- name: ChatPinned :many
SELECT m.id, m.channel_id, m.sender_id, coalesce(app_name(a.display_name, a.display_name_ar), '')::text AS sender_name, a.kind AS sender_kind, m.body, m.created_at, m.deleted_at, m.deleted_by,
       m.file_id, f.name AS file_name, f.mime AS file_mime, f.size AS file_size,
       m.reply_to_id, pm.deleted_at AS reply_deleted_at, coalesce(app_name(pa.display_name, pa.display_name_ar), '')::text AS reply_sender_name,
       coalesce(CASE WHEN pm.deleted_at IS NULL THEN left(btrim(regexp_replace(pm.body, '\s+', ' ', 'g')), 141) END, '')::text AS reply_excerpt,
       coalesce(CASE WHEN pm.deleted_at IS NULL THEN pf.name END, '')::text AS reply_file_name,
       (pin.message_id IS NOT NULL)::boolean AS pinned,
       ans.question_id AS answer_of, ans.marked_at AS answer_at, acc.message_id AS answer_id
FROM chat_pins pin
JOIN chat_messages m ON m.id = pin.message_id AND m.org_id = pin.org_id
LEFT JOIN accounts a ON a.id = m.sender_id AND (a.org_id IS NULL OR a.org_id = m.org_id)
LEFT JOIN files f ON f.id = m.file_id AND f.org_id = m.org_id
LEFT JOIN chat_messages pm ON pm.id = m.reply_to_id AND pm.org_id = m.org_id AND pm.channel_id = m.channel_id
LEFT JOIN accounts pa ON pa.id = pm.sender_id AND (pa.org_id IS NULL OR pa.org_id = pm.org_id)
LEFT JOIN files pf ON pf.id = pm.file_id AND pf.org_id = pm.org_id
LEFT JOIN chat_answers ans ON ans.message_id = m.id
LEFT JOIN chat_answers acc ON acc.question_id = m.id
WHERE pin.channel_id = @channel_id AND pin.org_id = @org_id
ORDER BY pin.pinned_at DESC, pin.message_id DESC
LIMIT @lim;

-- A question of the channel, locked (a tombstone waits for the answer's
-- commit, or this sees it); no row: unknown or of another channel.
-- name: ChatQuestionLive :one
SELECT (deleted_at IS NULL)::boolean FROM chat_messages WHERE id = @id AND channel_id = @channel_id AND org_id = @org_id
FOR SHARE;

-- The answer marked on a question (no row: none).
-- name: ChatAnswerOf :one
SELECT message_id FROM chat_answers WHERE question_id = @question_id AND org_id = @org_id;

-- name: AddChatAnswer :exec
INSERT INTO chat_answers (question_id, message_id, org_id, class_id, channel_id, marked_by)
VALUES (@question_id, @message_id, @org_id, @class_id, @channel_id, @marked_by);

-- The answer mark of a message that is one (its question; no row: none).
-- name: RemoveChatAnswer :one
DELETE FROM chat_answers WHERE message_id = @message_id AND org_id = @org_id RETURNING question_id;

-- name: RemoveChatAnswerOfQuestion :exec
DELETE FROM chat_answers WHERE question_id = @question_id AND org_id = @org_id;

-- Moderation v2 (UX3-T04s, docs/specs/chat.md "Moderation v2").

-- The open and handled counts of a class's reports: index-only ranges of
-- chat_reports_open_idx and chat_reports_handled_idx, the class's own reports
-- (a class's reports are one per message and reporter, a few hundred at most).
-- name: ChatReportCounts :one
SELECT
  (SELECT count(*) FROM (SELECT 1 FROM chat_reports r
     WHERE r.class_id = @class_id AND r.org_id = @org_id AND r.handled_at IS NULL) o)::int AS open,
  (SELECT count(*) FROM (SELECT 1 FROM chat_reports r
     WHERE r.class_id = @class_id AND r.org_id = @org_id AND r.handled_at IS NOT NULL) h)::int AS handled;

-- A report of the owner's class locked for its decision, with the facts the
-- decision needs about the message and its sender's membership (the
-- membership of any status; the decision's own checks say what it needs).
-- Only reports on the class channel's messages.
-- name: ChatReportForDecision :one
SELECT r.id, r.handled_at, r.message_id, m.channel_id, m.sender_id, m.deleted_at AS message_deleted_at,
       mem.id AS author_member_id
FROM chat_reports r
JOIN chat_messages m ON m.id = r.message_id AND m.org_id = r.org_id AND m.class_id = r.class_id
JOIN chat_channels ch ON ch.id = m.channel_id AND ch.org_id = m.org_id AND ch.class_id = r.class_id AND ch.kind = 'class'
LEFT JOIN class_members mem ON mem.class_id = r.class_id AND mem.org_id = r.org_id AND mem.account_id = m.sender_id
WHERE r.id = @id AND r.class_id = @class_id AND r.org_id = @org_id
FOR NO KEY UPDATE OF r;

-- A decision, once (no row: already handled).
-- name: DecideChatReport :execrows
UPDATE chat_reports SET handled_at = @now::timestamptz, handled_by = @by::uuid, decision = @decision::text,
       warned = @warned::boolean, mute_until = sqlc.narg(mute_until)::timestamptz
WHERE id = @id AND class_id = @class_id AND org_id = @org_id AND handled_at IS NULL;

-- One report for the review screen: ListChatReports's row plus the author.
-- name: ChatReportReview :one
SELECT r.id, r.kind, r.reason, r.created_at, r.handled_at, r.handled_by, r.decision, r.warned, r.mute_until,
       r.reporter_id, app_name(ra.display_name, ra.display_name_ar) AS reporter_name, r.author_id,
       coalesce(app_name(aa.display_name, aa.display_name_ar), '')::text AS author_name, mem.id AS author_member_id,
       m.id AS message_id, m.channel_id, m.sender_id, coalesce(app_name(sa.display_name, sa.display_name_ar), '')::text AS sender_name, sa.kind AS sender_kind, m.body,
       m.created_at AS message_created_at, m.deleted_at, m.deleted_by,
       m.file_id, f.name AS file_name, f.mime AS file_mime, f.size AS file_size
FROM chat_reports r
JOIN chat_messages m ON m.id = r.message_id AND m.org_id = r.org_id AND m.class_id = r.class_id
JOIN chat_channels ch ON ch.id = m.channel_id AND ch.org_id = m.org_id AND ch.class_id = r.class_id AND ch.kind = 'class'
JOIN accounts ra ON ra.id = r.reporter_id AND ra.org_id = r.org_id
LEFT JOIN accounts aa ON aa.id = r.author_id AND aa.org_id = r.org_id
LEFT JOIN class_members mem ON mem.class_id = r.class_id AND mem.org_id = r.org_id AND mem.account_id = r.author_id
LEFT JOIN accounts sa ON sa.id = m.sender_id AND (sa.org_id IS NULL OR sa.org_id = m.org_id)
LEFT JOIN files f ON f.id = m.file_id AND f.org_id = m.org_id
WHERE r.id = @id AND r.class_id = @class_id AND r.org_id = @org_id;

-- The author's other reports in the class, newest first, bounded by lim
-- (chat_reports_author_idx). No reporter, no details.
-- name: ChatAuthorHistory :many
SELECT r.id, r.kind, r.created_at, r.handled_at, r.decision, r.warned, r.mute_until, r.message_id
FROM chat_reports r
WHERE r.author_id = @author_id AND r.class_id = @class_id AND r.org_id = @org_id AND r.id <> @except_id
ORDER BY r.id DESC
LIMIT @lim;

-- The class's semester as a time window in the org's zone (the semester's
-- first day at 00:00 to the day after its last).
-- name: ChatSemesterWindow :one
SELECT s.label, (s.starts_on::timestamp AT TIME ZONE o.timezone)::timestamptz AS since,
       ((s.ends_on + 1)::timestamp AT TIME ZONE o.timezone)::timestamptz AS until
FROM classes c
JOIN semesters s ON s.id = c.semester_id AND s.org_id = c.org_id
JOIN orgs o ON o.id = c.org_id
WHERE c.id = @id AND c.org_id = @org_id;

-- The author's semester counts: her messages in the class channel (live or
-- deleted; at most 10000 counted, chat_messages_author_idx, index-only), and,
-- from her latest 1000 reports in the class (chat_reports_author_idx, newest
-- first), those received in the window and the decisions taken in it (a
-- report handled before UX3-T04s with no decision counts as dismissed).
-- name: ChatAuthorStats :one
SELECT mm.n::int AS messages, r.reports::int AS reports, r.deleted::int AS deleted, r.muted::int AS muted, r.warned::int AS warned, r.dismissed::int AS dismissed
FROM (SELECT count(*) AS n FROM (SELECT 1 FROM chat_messages x
        WHERE x.sender_id = @author_id AND x.channel_id = @channel_id AND x.created_at >= @since::timestamptz AND x.created_at < @until::timestamptz
        LIMIT 10000) a) mm
CROSS JOIN (
  SELECT count(*) FILTER (WHERE y.created_at >= @since::timestamptz AND y.created_at < @until::timestamptz) AS reports,
         count(*) FILTER (WHERE y.handled_at >= @since::timestamptz AND y.handled_at < @until::timestamptz AND coalesce(y.decision, 'dismiss') = 'delete') AS deleted,
         count(*) FILTER (WHERE y.handled_at >= @since::timestamptz AND y.handled_at < @until::timestamptz AND coalesce(y.decision, 'dismiss') = 'mute') AS muted,
         count(*) FILTER (WHERE y.handled_at >= @since::timestamptz AND y.handled_at < @until::timestamptz AND y.warned) AS warned,
         count(*) FILTER (WHERE y.handled_at >= @since::timestamptz AND y.handled_at < @until::timestamptz AND coalesce(y.decision, 'dismiss') = 'dismiss') AS dismissed
  FROM (SELECT z.created_at, z.handled_at, z.decision, z.warned FROM chat_reports z
        WHERE z.author_id = @author_id AND z.class_id = @class_id AND z.org_id = @org_id
        ORDER BY z.id DESC LIMIT 1000) y) r;

-- The class's recent decisions, newest first, keyset on (handled_at, id)
-- (chat_reports_decided_idx). The report's own columns are the record; the
-- audit row (chat.report_decided) is written with it. The first page and the
-- pages after a cursor are two queries: a row comparison with parameters in
-- it is an index condition even in a generic plan, a coalesce around them
-- is not.
-- name: ChatRecentDecisions :many
SELECT r.id, r.kind, r.handled_at, r.decision, r.warned, r.mute_until, r.message_id, r.author_id,
       coalesce(app_name(ha.display_name, ha.display_name_ar), '')::text AS handled_by_name, coalesce(app_name(aa.display_name, aa.display_name_ar), '')::text AS author_name, mem.id AS author_member_id
FROM chat_reports r
LEFT JOIN accounts ha ON ha.id = r.handled_by AND (ha.org_id IS NULL OR ha.org_id = r.org_id)
LEFT JOIN accounts aa ON aa.id = r.author_id AND aa.org_id = r.org_id
LEFT JOIN class_members mem ON mem.class_id = r.class_id AND mem.org_id = r.org_id AND mem.account_id = r.author_id
WHERE r.class_id = @class_id AND r.org_id = @org_id AND r.handled_at IS NOT NULL
ORDER BY r.handled_at DESC, r.id DESC
LIMIT @lim;

-- name: ChatRecentDecisionsBefore :many
SELECT r.id, r.kind, r.handled_at, r.decision, r.warned, r.mute_until, r.message_id, r.author_id,
       coalesce(app_name(ha.display_name, ha.display_name_ar), '')::text AS handled_by_name, coalesce(app_name(aa.display_name, aa.display_name_ar), '')::text AS author_name, mem.id AS author_member_id
FROM chat_reports r
LEFT JOIN accounts ha ON ha.id = r.handled_by AND (ha.org_id IS NULL OR ha.org_id = r.org_id)
LEFT JOIN accounts aa ON aa.id = r.author_id AND aa.org_id = r.org_id
LEFT JOIN class_members mem ON mem.class_id = r.class_id AND mem.org_id = r.org_id AND mem.account_id = r.author_id
WHERE r.class_id = @class_id AND r.org_id = @org_id AND r.handled_at IS NOT NULL
  AND (r.handled_at, r.id) < (@before_at::timestamptz, @before_id::uuid)
ORDER BY r.handled_at DESC, r.id DESC
LIMIT @lim;
