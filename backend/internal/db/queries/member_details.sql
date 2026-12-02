-- The professor's page for one student of a class (M1-T20). Every query
-- carries the org.

-- name: MemberDetails :one
SELECT m.id AS member_id, m.status, m.joined_at, (CASE WHEN m.chat_muted_at IS NOT NULL AND (m.chat_muted_until IS NULL OR m.chat_muted_until > @now::timestamptz) THEN m.chat_muted_at END) AS chat_muted_at,
       (CASE WHEN m.chat_muted_at IS NOT NULL AND m.chat_muted_until > @now::timestamptz THEN m.chat_muted_until END) AS chat_muted_until, app_name(a.display_name, a.display_name_ar) AS display_name, coalesce(app_alt_name(a.display_name, a.display_name_ar), '')::text AS alt_name, a.email,
       p.institutional_id, p.institutional_id_confirmed_at, p.institutional_email, p.institutional_email_verified_at,
       EXISTS (SELECT 1 FROM roster_entries e WHERE e.claimed_by = m.id AND e.org_id = m.org_id AND e.class_id = m.class_id AND e.state = 'active')::boolean AS roster_matched
FROM class_members m
JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id
LEFT JOIN student_profiles p ON p.account_id = a.id AND p.org_id = m.org_id
WHERE m.id = @member_id AND m.class_id = @class_id AND m.org_id = @org_id;

-- name: MemberGroupsOf :many
SELECT g.id, g.kind, g.name FROM member_groups mg
JOIN class_groups g ON g.id = mg.group_id AND g.org_id = mg.org_id
WHERE mg.member_id = @member_id AND mg.org_id = @org_id
ORDER BY g.kind, g.name;

-- A student's records in the class, newest first (bounded).
-- name: MemberAttendance :many
SELECT s.id AS session_id, s.opened_at, s.status AS session_status, s.group_id, coalesce(g.name, '')::text AS group_name, coalesce(g.kind, '')::text AS group_kind,
       r.status, r.source, r.checked_in_at, r.correction_reason
FROM attendance_records r
JOIN attendance_sessions s ON s.id = r.session_id AND s.org_id = r.org_id AND s.status <> 'cancelled'
LEFT JOIN class_groups g ON g.id = s.group_id AND g.org_id = s.org_id
WHERE r.member_id = @member_id AND r.org_id = @org_id AND r.class_id = @class_id
ORDER BY s.opened_at DESC, s.id DESC
LIMIT 500;

-- name: MemberParticipationTotals :one
SELECT count(*) FILTER (WHERE value = 1)::int AS plus, count(*) FILTER (WHERE value = -1)::int AS minus
FROM participation_marks WHERE member_id = @member_id AND org_id = @org_id AND class_id = @class_id;

-- name: GetMemberNote :one
SELECT * FROM member_notes WHERE member_id = @member_id AND org_id = @org_id AND class_id = @class_id;

-- name: UpsertMemberNote :one
INSERT INTO member_notes (member_id, org_id, class_id, body, updated_by)
VALUES (@member_id, @org_id, @class_id, @body, @updated_by)
ON CONFLICT (member_id) DO UPDATE SET body = excluded.body, updated_by = excluded.updated_by, updated_at = now()
RETURNING *;

-- name: DeleteMemberNote :execrows
DELETE FROM member_notes WHERE member_id = @member_id AND org_id = @org_id AND class_id = @class_id;

-- The student's counts at closed sessions, per session group (NULL: the
-- whole class), for the page's rates (as M1-T19).
-- name: MemberRates :many
SELECT s.group_id, coalesce(g.name, '')::text AS group_name, coalesce(g.kind, '')::text AS group_kind,
       count(*) FILTER (WHERE r.status IN ('present', 'late'))::int AS came,
       count(*) FILTER (WHERE r.status = 'absent')::int AS absent
FROM attendance_records r
JOIN attendance_sessions s ON s.id = r.session_id AND s.org_id = r.org_id AND s.status = 'closed'
LEFT JOIN class_groups g ON g.id = s.group_id AND g.org_id = s.org_id
WHERE r.member_id = @member_id AND r.org_id = @org_id AND r.class_id = @class_id
GROUP BY s.group_id, g.name, g.kind
ORDER BY g.kind NULLS FIRST, g.name;
