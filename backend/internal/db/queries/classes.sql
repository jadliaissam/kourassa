-- Classes (M1-T02): org-scoped; every query names org_id and the owner.

-- name: CreateClass :one
INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code, join_enabled, join_auto_approve,
                     projector_show_names, default_session_minutes, default_late_after_minutes, qr_step_seconds, grade_release)
VALUES (@id, @org_id, @course_id, @semester_id, @owner_id, @title, @join_code, @join_enabled, @join_auto_approve,
        @projector_show_names, @default_session_minutes, @default_late_after_minutes, @qr_step_seconds, @grade_release)
RETURNING *;

-- name: GetClass :one
SELECT * FROM classes WHERE id = @id AND org_id = @org_id AND owner_id = @owner_id;

-- name: GetClassForUpdate :one
SELECT * FROM classes WHERE id = @id AND org_id = @org_id AND owner_id = @owner_id FOR NO KEY UPDATE;

-- The owner's classes in the org with their course and semester, newest
-- first; keyset on (created_at, id).
-- name: ListClasses :many
SELECT c.*, co.title AS course_title, s.label AS semester_label
FROM classes c
JOIN courses co ON co.id = c.course_id
JOIN semesters s ON s.id = c.semester_id AND s.org_id = c.org_id
WHERE c.org_id = @org_id AND c.owner_id = @owner_id
  AND (sqlc.narg(before_id)::uuid IS NULL OR (c.created_at, c.id) < (sqlc.narg(before_at)::timestamptz, sqlc.narg(before_id)::uuid))
ORDER BY c.created_at DESC, c.id DESC
LIMIT @lim;

-- name: UpdateClass :one
UPDATE classes SET course_id = @course_id, semester_id = @semester_id, title = @title, join_enabled = @join_enabled,
  join_auto_approve = @join_auto_approve, projector_show_names = @projector_show_names,
  default_session_minutes = @default_session_minutes, default_late_after_minutes = @default_late_after_minutes,
  qr_step_seconds = @qr_step_seconds, grade_release = @grade_release, updated_at = now()
WHERE id = @id AND org_id = @org_id AND owner_id = @owner_id
RETURNING *;

-- name: SetClassJoinCode :one
UPDATE classes SET join_code = @join_code, updated_at = now()
WHERE id = @id AND org_id = @org_id AND owner_id = @owner_id
RETURNING *;

-- name: GetSemesterInOrg :one
SELECT * FROM semesters WHERE id = @id AND org_id = @org_id;

-- Archive (purge a year later, M3-T19) or unarchive the owner's class (M1-T22).
-- name: SetClassArchived :one
UPDATE classes SET archived_at = CASE WHEN @archive::boolean THEN now() END,
  purge_at = CASE WHEN @archive::boolean THEN now() + interval '1 year' END, updated_at = now()
WHERE id = @id AND org_id = @org_id AND owner_id = @owner_id
RETURNING *;
