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

-- Among ids, the course's files that nothing in the course uses any more: no
-- item points to them, and no page's, question's or the syllabus' text shows them
-- (/app/files/{id}), in id order. The caller holds the course's row lock, as every write
-- to its items and texts does: the answer stays true until the commit.
-- name: UnusedCourseFiles :many
SELECT cf.file_id FROM course_files cf
WHERE cf.course_id = @course_id AND cf.owner_id = @owner_id AND cf.file_id = ANY(@ids::uuid[])
  AND NOT EXISTS (
    SELECT 1 FROM course_items i
    WHERE i.course_id = cf.course_id AND i.owner_id = cf.owner_id
      AND (i.file_id = cf.file_id OR (i.kind = 'page' AND position('/app/files/' || cf.file_id::text IN i.body_md) > 0)))
  AND NOT EXISTS (
    SELECT 1 FROM courses c
    WHERE c.id = cf.course_id AND c.owner_id = cf.owner_id AND position('/app/files/' || cf.file_id::text IN c.syllabus_md) > 0)
  AND NOT EXISTS (
    SELECT 1 FROM questions qn
    WHERE qn.course_id = cf.course_id AND qn.owner_id = cf.owner_id AND position('/app/files/' || cf.file_id::text IN qn.prompt_md) > 0)
ORDER BY cf.file_id; -- the copy locks files in id order too (no deadlock)

-- name: UnlinkCourseFile :execrows
DELETE FROM course_files WHERE course_id = @course_id AND owner_id = @owner_id AND file_id = @file_id;

-- One course fewer uses the file: its count after.
-- name: ReleaseProfessorFile :one
UPDATE files SET ref_count = ref_count - 1
WHERE id = @id AND org_id IS NULL AND owner_id = @owner_id AND ref_count > 0
RETURNING ref_count, object_key;

-- name: DeleteProfessorFile :execrows
DELETE FROM files WHERE id = @id AND org_id IS NULL AND owner_id = @owner_id AND ref_count = 0;

-- The items of a section and of its chapters, for the files they use
-- (before the section's delete cascades to them).
-- name: SectionItemsFiles :many
SELECT i.file_id, i.body_md FROM course_items i
WHERE i.course_id = @course_id AND i.owner_id = @owner_id
  AND (i.section_id = @section_id OR i.section_id IN (
    SELECT s.id FROM course_sections s WHERE s.parent_id = @section_id AND s.course_id = @course_id AND s.owner_id = @owner_id))
  AND (i.file_id IS NOT NULL OR i.body_md LIKE '%/app/files/%');

-- The cleanup's batches (SECURITY DEFINER, migration 00042).
-- name: OrphanCourseFiles :many
SELECT d.course_id::uuid AS course_id, d.owner_id::uuid AS owner_id, d.file_id::uuid AS file_id
FROM app_orphan_course_files(@before::timestamptz, @lim::integer) AS d (course_id, owner_id, file_id);

-- name: UnconfirmedCourseFiles :many
SELECT d.owner_id::uuid AS owner_id, d.file_id::uuid AS file_id
FROM app_unconfirmed_course_files(@before::timestamptz, @lim::integer) AS d (owner_id, file_id);

-- An upload never confirmed (no course links it), past the grace: its row
-- goes; the caller queues the object's deletion. A course logo or banner
-- upload never set on a course too (MD-T01s).
-- name: DeleteUnconfirmedCourseFile :one
DELETE FROM files f
WHERE f.id = @id AND f.org_id IS NULL AND f.owner_id = @owner_id AND f.purpose IN ('course_file', 'course_logo', 'course_banner') AND f.ref_count = 0
  AND f.created_at < @before AND NOT EXISTS (SELECT 1 FROM course_files cf WHERE cf.owner_id = @owner_id AND cf.file_id = f.id)
  AND NOT EXISTS (SELECT 1 FROM courses x WHERE x.owner_id = @owner_id AND x.logo_file_id = f.id)
  AND NOT EXISTS (SELECT 1 FROM courses x WHERE x.owner_id = @owner_id AND x.banner_file_id = f.id)
RETURNING f.object_key;
