-- Attendance sessions and records (M1-T10): every query names org_id and the class.

-- name: CreateAttendanceSession :one
INSERT INTO attendance_sessions (id, org_id, class_id, group_id, status, planned_for, opened_at, ends_at, late_after_minutes, secret, created_by)
VALUES (sqlc.arg(id), sqlc.arg(org_id), sqlc.arg(class_id), sqlc.narg(group_id), sqlc.arg(status), sqlc.narg(planned_for), sqlc.narg(opened_at),
        sqlc.arg(ends_at), sqlc.arg(late_after_minutes), sqlc.arg(secret), sqlc.arg(created_by))
RETURNING *;

-- name: GetAttendanceSessionForUpdate :one
SELECT * FROM attendance_sessions WHERE id = @id AND org_id = @org_id AND class_id = @class_id FOR NO KEY UPDATE;

-- A class's open and planned sessions with their group and record counts:
-- open first, then planned by date (bounded: a class has a handful).
-- name: ListCurrentAttendanceSessions :many
SELECT s.id, s.group_id, coalesce(g.name, '')::text AS group_name, coalesce(g.kind, '')::text AS group_kind, s.status, s.planned_for, s.opened_at, s.ends_at,
       s.late_after_minutes, s.closed_at, s.created_at,
       count(r.member_id) FILTER (WHERE r.status = 'present') AS present,
       count(r.member_id) FILTER (WHERE r.status = 'late') AS late,
       count(r.member_id) FILTER (WHERE r.status = 'absent') AS absent,
       count(r.member_id) FILTER (WHERE r.status = 'excused') AS excused
FROM attendance_sessions s
LEFT JOIN class_groups g ON g.id = s.group_id AND g.org_id = s.org_id
LEFT JOIN attendance_records r ON r.session_id = s.id AND r.org_id = s.org_id
WHERE s.org_id = @org_id AND s.class_id = @class_id AND s.status IN ('open', 'planned')
GROUP BY s.id, g.name, g.kind
ORDER BY s.status = 'planned', coalesce(s.opened_at, s.planned_for), s.id
LIMIT 100;

-- name: UpdateAttendanceSession :one
UPDATE attendance_sessions SET group_id = sqlc.narg(group_id), planned_for = sqlc.narg(planned_for), ends_at = sqlc.arg(ends_at),
  late_after_minutes = sqlc.arg(late_after_minutes), updated_at = now()
WHERE id = sqlc.arg(id) AND org_id = sqlc.arg(org_id) AND class_id = sqlc.arg(class_id)
RETURNING *;

-- A planned session opens now, keeping its length.
-- name: OpenAttendanceSession :one
UPDATE attendance_sessions SET status = 'open', opened_at = sqlc.arg(now)::timestamptz,
  ends_at = sqlc.arg(now)::timestamptz + (ends_at - planned_for), updated_at = now()
WHERE id = sqlc.arg(id) AND org_id = sqlc.arg(org_id) AND class_id = sqlc.arg(class_id) AND status = 'planned'
RETURNING *;

-- Closes an open session once: a second close (or the sweeper racing the
-- professor) finds it closed and changes nothing. due_only keeps a session
-- the professor extended past now open.
-- name: CloseAttendanceSession :one
UPDATE attendance_sessions SET status = 'closed', closed_at = sqlc.arg(now)::timestamptz, closed_by = sqlc.narg(closed_by), updated_at = now()
WHERE id = sqlc.arg(id) AND org_id = sqlc.arg(org_id) AND status = 'open' AND (NOT sqlc.arg(due_only)::boolean OR ends_at <= sqlc.arg(now)::timestamptz)
RETURNING *;

-- Every active member of the session's group (of the class when it has no
-- group) without a record gets an absent one; ON CONFLICT keeps a record a
-- check-in or a professor already wrote.
-- name: WriteAbsentRecords :execrows
INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, source)
SELECT sqlc.arg(session_id)::uuid, m.id, m.class_id, m.org_id, 'absent', 'auto_close'
FROM class_members m
WHERE m.org_id = sqlc.arg(org_id) AND m.class_id = sqlc.arg(class_id) AND m.status = 'active'
  AND (sqlc.narg(group_id)::uuid IS NULL OR EXISTS (
        SELECT 1 FROM member_groups mg WHERE mg.member_id = m.id AND mg.org_id = m.org_id AND mg.group_id = sqlc.narg(group_id)::uuid))
ON CONFLICT (session_id, member_id) DO NOTHING;

-- name: DeletePlannedAttendanceSession :execrows
DELETE FROM attendance_sessions WHERE id = @id AND org_id = @org_id AND class_id = @class_id AND status = 'planned';

-- The sweeper's batch: open sessions past their end, across orgs
-- (SECURITY DEFINER, migration 00018).
-- name: DueAttendanceSessions :many
SELECT d.id::uuid AS id, d.org_id::uuid AS org_id
FROM app_due_attendance_sessions(@now::timestamptz, @lim::integer) AS d (id, org_id);

-- name: CountAttendanceRecords :many
SELECT status, count(*) FROM attendance_records WHERE org_id = @org_id AND session_id = @session_id GROUP BY status ORDER BY status;
