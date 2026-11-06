-- Courses (M1-T01): professor-owned; every query names owner_id.

-- name: CreateCourse :one
INSERT INTO courses (id, owner_id, title, description, language)
VALUES (@id, @owner_id, @title, @description, @language)
RETURNING *;

-- name: GetCourse :one
SELECT * FROM courses WHERE id = @id AND owner_id = @owner_id;

-- name: GetCourseForUpdate :one
SELECT * FROM courses WHERE id = @id AND owner_id = @owner_id FOR NO KEY UPDATE;

-- Newest first; keyset on (created_at, id). An empty before_id starts at the top.
-- name: ListCourses :many
SELECT * FROM courses
WHERE owner_id = @owner_id
  AND (sqlc.narg(before_id)::uuid IS NULL OR (created_at, id) < (sqlc.narg(before_at)::timestamptz, sqlc.narg(before_id)::uuid))
ORDER BY created_at DESC, id DESC
LIMIT @lim;

-- name: UpdateCourse :one
UPDATE courses SET title = @title, description = @description, language = @language, updated_at = now()
WHERE id = @id AND owner_id = @owner_id
RETURNING *;

-- name: SetCourseSyllabus :one
UPDATE courses SET syllabus_md = @syllabus_md, updated_at = now()
WHERE id = @id AND owner_id = @owner_id
RETURNING *;

-- The class topics of every class that reads the course, sorted, across the
-- owner's orgs (SECURITY DEFINER, migration 00043; content.updated).
-- name: CourseClassTopics :many
SELECT ('class:' || d.id::text)::text AS topic
FROM app_course_class_ids(@course_id::uuid, @owner_id::uuid) AS d (id)
ORDER BY 1;
