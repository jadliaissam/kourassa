-- Participation marks (M1-T16). Every query carries the org.

-- name: CreateParticipationMark :one
INSERT INTO participation_marks (id, org_id, class_id, member_id, session_id, value, tag, note, created_by)
VALUES (@id, @org_id, @class_id, @member_id, sqlc.narg(session_id), @value, sqlc.narg(tag), sqlc.narg(note), @created_by)
RETURNING *;

-- An active member of the class (a mark is for a student of the class).
-- name: GetActiveMember :one
SELECT m.id, app_name(a.display_name, a.display_name_ar) AS display_name
FROM class_members m
JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id
WHERE m.id = @member_id AND m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active';

-- An opened session of the class (a planned one could still be deleted, a
-- cancelled one counts nowhere, H-T01s).
-- name: SessionOfClass :one
SELECT id FROM attendance_sessions WHERE id = @id AND class_id = @class_id AND org_id = @org_id AND status IN ('open', 'closed');

-- One student's marks in a class, newest first (bounded; keyset by
-- created_at, id).
-- name: ListParticipationMarks :many
SELECT * FROM participation_marks
WHERE org_id = @org_id AND class_id = @class_id AND member_id = @member_id
  AND (sqlc.narg(before_at)::timestamptz IS NULL OR (created_at, id) < (sqlc.narg(before_at)::timestamptz, sqlc.narg(before_id)::uuid))
ORDER BY created_at DESC, id DESC
LIMIT @lim;

-- The class's totals per member (the live roster's +n / −n).
-- name: ParticipationTotals :many
SELECT member_id, count(*) FILTER (WHERE value = 1)::int AS plus, count(*) FILTER (WHERE value = -1)::int AS minus
FROM participation_marks
WHERE org_id = @org_id AND class_id = @class_id
GROUP BY member_id;

-- name: DeleteParticipationMark :one
DELETE FROM participation_marks WHERE id = @id AND class_id = @class_id AND org_id = @org_id
RETURNING *;
