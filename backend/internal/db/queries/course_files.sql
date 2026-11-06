-- Course files (M2-T04): the files a course uses. Owner RLS backs the
-- owner_id filter.

-- The professor's own file (the upload to confirm).
-- name: GetOwnFile :one
SELECT * FROM files WHERE id = @id AND org_id IS NULL AND owner_id = @owner_id;

-- Links a file to a course once: a row back means a new link (count it).
-- name: LinkCourseFile :execrows
INSERT INTO course_files (course_id, owner_id, file_id) VALUES (@course_id, @owner_id, @file_id)
ON CONFLICT (course_id, file_id) DO NOTHING;

-- A file the course uses, uploaded.
-- name: GetCourseFile :one
SELECT f.* FROM course_files cf JOIN files f ON f.id = cf.file_id
WHERE cf.course_id = @course_id AND cf.owner_id = @owner_id AND cf.file_id = @file_id AND f.org_id IS NULL AND f.uploaded_at IS NOT NULL;
