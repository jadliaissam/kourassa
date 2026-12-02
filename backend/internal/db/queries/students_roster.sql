-- The students list (UX4-T01s, docs/specs/class-members.md "The students
-- list"). Every query names org_id and the class; one statement per part.

-- The class's active members, by name; one more than the cap, to tell a
-- truncated class (2000, the gradebook's cap). alt_name, the version not
-- shown, is searched by the q filter too (N-T03s).
-- name: StudentsRosterMembers :many
SELECT m.id, m.joined_at, a.display_name, a.alt_name, a.email, a.status AS account_status,
       (CASE WHEN m.chat_muted_at IS NOT NULL AND (m.chat_muted_until IS NULL OR m.chat_muted_until > @now::timestamptz) THEN m.chat_muted_at END) AS chat_muted_at,
       (CASE WHEN m.chat_muted_at IS NOT NULL AND m.chat_muted_until > @now::timestamptz THEN m.chat_muted_until END) AS chat_muted_until
FROM class_members m
-- OFFSET 0 keeps the planner from turning the lookup into a hash join that
-- reads every account of the platform: one primary-key probe per member.
CROSS JOIN LATERAL (SELECT app_name(x.display_name, x.display_name_ar) AS display_name, coalesce(app_alt_name(x.display_name, x.display_name_ar), '')::text AS alt_name, x.email, x.status FROM accounts x WHERE x.id = m.account_id AND x.org_id = m.org_id OFFSET 0) a
WHERE m.org_id = @org_id AND m.class_id = @class_id AND m.status = 'active'
ORDER BY lower(a.display_name), m.id
LIMIT 2001;

-- The class's groups with their memberships (one row per member of a group;
-- one row, member null, for an empty group): through the class's groups and
-- member_groups_group_idx, never by class on member_groups.
-- name: StudentsRosterGroups :many
SELECT g.id, g.kind, g.name, mg.member_id
FROM class_groups g
LEFT JOIN LATERAL (SELECT x.member_id FROM member_groups x WHERE x.group_id = g.id AND x.org_id = g.org_id OFFSET 0) mg ON true
WHERE g.org_id = @org_id AND g.class_id = @class_id
ORDER BY g.kind, g.name, g.id;

-- Each member's attended and counted records over the class's closed
-- sessions: the at-risk rule's rate (present and late over present, late and
-- absent; excused out), as the overview's under-rate count.
-- name: StudentsRosterAttendance :many
SELECT r.member_id,
       count(*) FILTER (WHERE r.status IN ('present', 'late'))::int AS attended,
       count(*) FILTER (WHERE r.status IN ('present', 'late', 'absent'))::int AS counted
FROM attendance_sessions s
JOIN attendance_records r ON r.session_id = s.id AND r.org_id = s.org_id AND r.class_id = s.class_id
WHERE s.class_id = @class_id AND s.org_id = @org_id AND s.status = 'closed'
GROUP BY r.member_id;

-- The official list's active entries and who claims them.
-- name: StudentsRosterClaims :one
SELECT count(*)::int AS entries,
       coalesce(array_agg(e.claimed_by) FILTER (WHERE e.claimed_by IS NOT NULL), '{}')::uuid[] AS claimed
FROM roster_entries e
WHERE e.class_id = @class_id AND e.org_id = @org_id AND e.state = 'active';

-- name: StudentsPendingCount :one
SELECT count(*)::int FROM class_members
WHERE class_id = @class_id AND org_id = @org_id AND status = 'pending';

-- The members of a bulk action, locked in id order (so two bulk actions
-- never deadlock): any status, the account's status and the mute columns.
-- name: StudentsBulkTargets :many
SELECT m.id, m.account_id, m.status, a.status AS account_status, m.chat_muted_at, m.chat_muted_until
FROM class_members m
JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id
WHERE m.org_id = @org_id AND m.class_id = @class_id AND m.id = ANY(@ids::uuid[])
ORDER BY m.id
FOR NO KEY UPDATE OF m;

-- One mark per member, the same value, tag and note (the members are active:
-- the caller checked them under lock). The ids are derived from the request's
-- client_id, so a replay inserts nothing (the members whose mark was made are
-- not returned).
-- name: BulkCreateParticipationMarks :many
INSERT INTO participation_marks (id, org_id, class_id, member_id, value, tag, note, created_by)
SELECT x.id, @org_id, @class_id, y.member_id, @value::smallint, sqlc.narg(tag)::text, sqlc.narg(note)::text, @created_by
FROM unnest(@mark_ids::uuid[]) WITH ORDINALITY AS x (id, n)
JOIN unnest(@member_ids::uuid[]) WITH ORDINALITY AS y (member_id, n) ON y.n = x.n
ON CONFLICT (id) DO NOTHING
RETURNING member_id;

-- Sets, or with a null muted_at clears, the mute of active members. keep_at
-- leaves the time of a mute that still holds (a new end only).
-- name: SetChatMuteMany :execrows
UPDATE class_members
SET chat_muted_at = CASE WHEN @keep_at::boolean THEN chat_muted_at ELSE sqlc.narg(muted_at)::timestamptz END,
    chat_muted_until = sqlc.narg(muted_until)::timestamptz
WHERE org_id = @org_id AND class_id = @class_id AND status = 'active' AND id = ANY(@ids::uuid[]);

-- Removal of many members: the status, the groups and the claims (as one
-- member's removal). Removed ones are left alone.
-- name: StudentsRemoveMembers :many
UPDATE class_members SET status = 'removed', updated_at = now()
WHERE org_id = @org_id AND class_id = @class_id AND status <> 'removed' AND id = ANY(@ids::uuid[])
RETURNING id, account_id;

-- name: StudentsDeleteMemberGroups :exec
DELETE FROM member_groups WHERE org_id = @org_id AND class_id = @class_id AND member_id = ANY(@ids::uuid[]);

-- name: StudentsReleaseRosterClaims :exec
UPDATE roster_entries SET claimed_by = NULL, updated_at = now()
WHERE org_id = @org_id AND class_id = @class_id AND claimed_by = ANY(@ids::uuid[]);
