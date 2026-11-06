-- Class release settings (M2-T06). The class's rows carry its org; the
-- outline is the professor's course (owner RLS on course_sections).

-- The class's course outline with each section's release, sections first.
-- name: ClassOutline :many
SELECT s.id, s.parent_id, s.title, s.position, s.depth,
       (SELECT count(*) FROM course_items i WHERE i.section_id = s.id AND i.owner_id = s.owner_id)::integer AS items,
       r.mode, r.opens_at, r.released_at
FROM course_sections s
LEFT JOIN class_section_release r ON r.class_id = @class_id AND r.org_id = @org_id AND r.section_id = s.id
WHERE s.course_id = @course_id AND s.owner_id = @owner_id
ORDER BY s.depth, s.position, s.id
LIMIT 5100;

-- name: GetOwnSection :one
SELECT * FROM course_sections WHERE id = @id AND course_id = @course_id AND owner_id = @owner_id;

-- name: UpsertRelease :one
INSERT INTO class_section_release (class_id, org_id, section_id, mode, opens_at, released_at, updated_by)
VALUES (@class_id, @org_id, @section_id, @mode, sqlc.narg(opens_at), sqlc.narg(released_at), @updated_by)
ON CONFLICT (class_id, section_id) DO UPDATE SET mode = excluded.mode, opens_at = excluded.opens_at,
  released_at = excluded.released_at, updated_by = excluded.updated_by, updated_at = now()
RETURNING *;

-- name: GetRelease :one
SELECT * FROM class_section_release WHERE class_id = @class_id AND org_id = @org_id AND section_id = @section_id;

-- name: DeleteRelease :execrows
DELETE FROM class_section_release WHERE class_id = @class_id AND org_id = @org_id AND section_id = @section_id;

-- The sweeper's batch (SECURITY DEFINER, migration 00040).
-- name: DueReleases :many
SELECT d.class_id::uuid AS class_id, d.org_id::uuid AS org_id, d.section_id::uuid AS section_id
FROM app_due_releases(@now::timestamptz, @lim::integer) AS d (class_id, org_id, section_id);

-- Marks a scheduled release as gone out (once: a second run finds it done).
-- name: MarkReleased :execrows
UPDATE class_section_release SET released_at = @now
WHERE class_id = @class_id AND org_id = @org_id AND section_id = @section_id
  AND mode = 'scheduled' AND released_at IS NULL AND opens_at <= @now;

-- Whether a section is visible to the class's students (SECURITY DEFINER).
-- name: SectionVisible :one
SELECT app_section_visible(@class_id::uuid, @org_id::uuid, @section_id::uuid, @now::timestamptz)::boolean AS visible;

-- The classes that released a section or its chapters (the delete
-- confirmation; SECURITY DEFINER, across the owner's orgs).
-- name: SectionReleaseClasses :many
SELECT d.class_id::uuid AS class_id, d.class_title::text AS class_title, d.org_name::text AS org_name
FROM app_section_release_classes(@section_id::uuid, @owner_id::uuid) AS d (class_id, class_title, org_name);
