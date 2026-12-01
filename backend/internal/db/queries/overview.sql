-- The class overview (UX2-T01s, docs/specs/class-overview.md): one query per
-- part, each bounded, every one naming the class and its org. They run in
-- the class owner's scope.

-- The tab counts that are plain counts, in one row. A draft is a quiz, a lab
-- or an assignment not published yet. Materials: the items of the class's
-- course.
-- name: OverviewCounts :one
SELECT
  (SELECT count(*) FROM class_members m WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active')::int AS students,
  (SELECT count(*) FROM class_members m WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'pending')::int AS pending_requests,
  (SELECT count(*) FROM assessments a WHERE a.class_id = @class_id AND a.org_id = @org_id AND a.kind = 'quiz')::int AS quizzes,
  (SELECT count(*) FROM assessments a JOIN assignments g ON g.assessment_id = a.id AND g.org_id = a.org_id WHERE a.class_id = @class_id AND a.org_id = @org_id)::int AS assignments,
  (SELECT count(*) FROM labs l WHERE l.class_id = @class_id AND l.org_id = @org_id)::int AS labs,
  ((SELECT count(*) FROM assessments a WHERE a.class_id = @class_id AND a.org_id = @org_id AND a.kind = 'quiz' AND a.state = 'draft')
   + (SELECT count(*) FROM assessments a JOIN assignments g ON g.assessment_id = a.id AND g.org_id = a.org_id WHERE a.class_id = @class_id AND a.org_id = @org_id AND g.state = 'draft')
   + (SELECT count(*) FROM labs l WHERE l.class_id = @class_id AND l.org_id = @org_id AND l.state = 'draft'))::int AS drafts,
  (SELECT count(*) FROM course_items i WHERE i.course_id = @course_id AND i.owner_id = @owner_id)::int AS materials;

-- The owner's unread in the class: others' live messages above the owner's
-- read mark in the class channel (on or off) and in the DMs of active members
-- whose account is not disabled, each channel counted up to 100
-- (ChatUnreadByClass's rule for one class).
-- name: OverviewUnread :one
SELECT coalesce(sum(u.n), 0)::int AS unread
FROM chat_channels ch
LEFT JOIN class_members dm ON dm.id = ch.member_id AND dm.class_id = ch.class_id AND dm.org_id = ch.org_id AND dm.status = 'active'
LEFT JOIN accounts da ON da.id = dm.account_id AND da.org_id = ch.org_id
LEFT JOIN chat_reads r ON r.channel_id = ch.id AND r.account_id = @account_id AND r.org_id = @org_id
CROSS JOIN LATERAL (
  SELECT count(*) AS n FROM (
    SELECT 1 FROM chat_messages um
    WHERE um.channel_id = ch.id AND um.org_id = @org_id AND um.deleted_at IS NULL AND um.sender_id <> @account_id
      AND um.id > coalesce(r.last_read_id, '00000000-0000-0000-0000-000000000000'::uuid)
    LIMIT 100) x) u
WHERE ch.class_id = @class_id AND ch.org_id = @org_id
  AND (ch.kind = 'class' OR coalesce(da.status <> 'disabled', false));

-- The oldest pending requests (names only: the professor reads them in the
-- pending list).
-- name: OverviewRequesters :many
SELECT m.id, app_name(a.display_name, a.display_name_ar) AS display_name
FROM class_members m
JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'pending'
ORDER BY m.joined_at, m.id
LIMIT 3;

-- The next session: the open one, else the earliest planned one that has not
-- ended. number: its place among the class's sessions that were held (open
-- or closed, in the order they opened), a planned one coming after them all.
-- room: the generated session's slot's.
-- name: OverviewNextSession :one
SELECT s.id, s.status, coalesce(s.opened_at, s.planned_for)::timestamptz AS starts_at, s.ends_at,
       s.group_id, coalesce(g.name, '')::text AS group_name, coalesce(g.kind, '')::text AS group_kind,
       coalesce(t.room, '')::text AS room,
       ((SELECT count(*) FROM attendance_sessions p
         WHERE p.class_id = s.class_id AND p.org_id = s.org_id AND p.status IN ('open', 'closed')
           AND (s.status = 'planned' OR (p.opened_at, p.id) <= (s.opened_at, s.id))) + (s.status = 'planned')::int)::int AS number
FROM attendance_sessions s
LEFT JOIN class_groups g ON g.id = s.group_id AND g.org_id = s.org_id
LEFT JOIN timetable_slots t ON t.id = s.slot_id AND t.org_id = s.org_id
WHERE s.class_id = @class_id AND s.org_id = @org_id
  AND (s.status = 'open' OR (s.status = 'planned' AND s.ends_at > @now::timestamptz))
ORDER BY s.status = 'planned', coalesce(s.opened_at, s.planned_for), s.id
LIMIT 1;

-- The class's usual room: the one most of its current timetable slots carry
-- (ties: alphabetical); empty without a named slot.
-- name: OverviewRoom :one
SELECT coalesce((
  SELECT t.room FROM timetable_slots t
  WHERE t.class_id = @class_id AND t.org_id = @org_id AND t.room <> '' AND (t.active_to IS NULL OR t.active_to >= @today::date)
  GROUP BY t.room ORDER BY count(*) DESC, t.room LIMIT 1), '')::text AS room;

-- The last 8 closed sessions, oldest first, with what the active members'
-- records say. number: the session's place among the held ones.
-- name: OverviewAttendance :many
WITH held AS (
  SELECT s.id, s.status, s.opened_at, row_number() OVER (ORDER BY s.opened_at, s.id)::int AS number
  FROM attendance_sessions s
  WHERE s.class_id = @class_id AND s.org_id = @org_id AND s.status IN ('open', 'closed')
), last8 AS (
  SELECT h.id, h.opened_at, h.number FROM held h WHERE h.status = 'closed' ORDER BY h.opened_at DESC, h.id DESC LIMIT 8
)
SELECT l.id, l.number, l.opened_at::timestamptz AS at,
       count(r.member_id) FILTER (WHERE r.status = 'present')::int AS present,
       count(r.member_id) FILTER (WHERE r.status = 'late')::int AS late,
       count(r.member_id) FILTER (WHERE r.status = 'absent')::int AS absent,
       count(r.member_id) FILTER (WHERE r.status = 'excused')::int AS excused
FROM last8 l
LEFT JOIN attendance_records r ON r.session_id = l.id AND r.org_id = @org_id AND r.class_id = @class_id
  AND EXISTS (SELECT 1 FROM class_members m WHERE m.id = r.member_id AND m.org_id = r.org_id AND m.status = 'active')
GROUP BY l.id, l.number, l.opened_at
ORDER BY l.opened_at, l.id;

-- The active members of active accounts whose present rate over the class's
-- closed sessions is under @threshold %, with at least @min_sessions counted
-- sessions (the at-risk rule's rate: present and late over present, late and
-- absent; excused out).
-- name: OverviewUnderRate :one
SELECT count(*)::int AS under FROM (
  SELECT r.member_id,
         count(*) FILTER (WHERE r.status IN ('present', 'late')) AS attended,
         count(*) FILTER (WHERE r.status IN ('present', 'late', 'absent')) AS counted
  FROM attendance_sessions s
  JOIN attendance_records r ON r.session_id = s.id AND r.org_id = s.org_id AND r.class_id = s.class_id
  JOIN class_members m ON m.id = r.member_id AND m.org_id = r.org_id AND m.status = 'active'
  JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id AND a.status = 'active'
  WHERE s.class_id = @class_id AND s.org_id = @org_id AND s.status = 'closed'
  GROUP BY r.member_id) AS x
WHERE x.counted >= sqlc.arg(min_sessions)::bigint AND x.attended * 100 < sqlc.arg(threshold)::bigint * x.counted;

-- Students who handed in a quiz (an attempt submitted or scored; one in
-- progress is not handed in). A null quiz counts none.
-- name: OverviewQuizSubmitted :one
SELECT count(DISTINCT t.member_id)::int AS submitted
FROM attempts t
JOIN class_members m ON m.id = t.member_id AND m.org_id = t.org_id AND m.status = 'active'
WHERE t.assessment_id = sqlc.narg(assessment_id)::uuid AND t.class_id = @class_id AND t.org_id = @org_id AND t.state <> 'in_progress';

-- Open assignments closing within the window, soonest first (the active
-- members' submissions counted).
-- name: OverviewClosing :many
SELECT a.id, a.title, a.closes_at::timestamptz AS closes_at,
       (SELECT count(*) FROM assignment_submissions x
        JOIN class_members m ON m.id = x.member_id AND m.org_id = x.org_id AND m.status = 'active'
        WHERE x.assessment_id = a.id AND x.org_id = a.org_id)::int AS submitted
FROM assessments a
JOIN assignments g ON g.assessment_id = a.id AND g.org_id = a.org_id
WHERE a.class_id = @class_id AND a.org_id = @org_id AND a.kind = 'manual' AND g.state = 'open'
  AND (g.opens_at IS NULL OR g.opens_at <= @now::timestamptz)
  AND a.closes_at > @now::timestamptz AND a.closes_at <= @until::timestamptz
ORDER BY a.closes_at, a.id
LIMIT 2;

-- The labs not published yet, the latest touched first.
-- name: OverviewDraftLabs :many
SELECT l.id, l.title, l.updated_at
FROM labs l
WHERE l.class_id = @class_id AND l.org_id = @org_id AND l.state = 'draft'
ORDER BY l.updated_at DESC, l.id
LIMIT 2;

-- The teaching time per activity type (H-T02s, class-overview.md "hours"):
-- always three rows, cours, td, tp. A session's type is its group's kind, a
-- whole-class one cours. Done: closed sessions, except those to verify and
-- not confirmed (counted apart); each its actual time capped at its planned
-- length (least(closed_at, ends_at) - opened_at, never negative), summed in
-- seconds and rounded to the nearest minute. Cancelled ones: a count only.
-- has_group: the class has a group of that kind.
-- name: OverviewHours :many
WITH x AS (
  SELECT coalesce(g.kind, 'cours') AS kind, s.status,
         (s.status = 'closed' AND s.to_verify_at IS NOT NULL AND s.verified_at IS NULL) AS to_verify,
         extract(epoch FROM greatest(least(s.closed_at, s.ends_at) - s.opened_at, interval '0')) AS secs
  FROM attendance_sessions s
  LEFT JOIN class_groups g ON g.id = s.group_id AND g.class_id = @class_id AND g.org_id = s.org_id
  WHERE s.class_id = @class_id AND s.org_id = @org_id AND s.status IN ('closed', 'cancelled')
)
SELECT k.kind::text AS kind,
       EXISTS (SELECT 1 FROM class_groups cg WHERE cg.class_id = @class_id AND cg.org_id = @org_id AND cg.kind = k.kind)::boolean AS has_group,
       count(x.kind) FILTER (WHERE x.status = 'closed' AND NOT x.to_verify)::int AS sessions,
       round(coalesce(sum(x.secs) FILTER (WHERE x.status = 'closed' AND NOT x.to_verify), 0) / 60)::int AS done_minutes,
       count(x.kind) FILTER (WHERE x.to_verify)::int AS to_verify,
       round(coalesce(sum(x.secs) FILTER (WHERE x.to_verify), 0) / 60)::int AS to_verify_minutes,
       count(x.kind) FILTER (WHERE x.status = 'cancelled')::int AS cancelled
FROM unnest('{cours,td,tp}'::text[]) AS k (kind)
LEFT JOIN x ON x.kind = k.kind
GROUP BY k.kind
ORDER BY array_position('{cours,td,tp}'::text[], k.kind);
