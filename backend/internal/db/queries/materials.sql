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

-- The student reader (M2-T07): its two reads of course content are the
-- SECURITY DEFINER functions of migration 00041, queried in
-- internal/materials/student.go (sqlc cannot type their nullable columns).

-- The items the student marked done in the class.
-- name: MyProgress :many
SELECT p.item_id, p.done_at FROM item_progress p
JOIN class_members m ON m.id = p.member_id AND m.org_id = p.org_id
WHERE p.class_id = @class_id AND p.org_id = @org_id AND m.account_id = @account_id;

-- name: MarkItemDone :execrows
INSERT INTO item_progress (member_id, item_id, class_id, org_id) VALUES (@member_id, @item_id, @class_id, @org_id)
ON CONFLICT (member_id, item_id) DO NOTHING;

-- name: UnmarkItemDone :execrows
DELETE FROM item_progress WHERE member_id = @member_id AND item_id = @item_id AND class_id = @class_id AND org_id = @org_id;

-- The class's read-only inputs (classes.ReadOnlyReason) for a student write.
-- name: ClassReadOnlyForMember :one
SELECT c.archived_at AS class_archived_at, o.archived_at AS org_archived_at,
       (CASE WHEN a.status <> 'active' THEN a.status WHEN om.status IS DISTINCT FROM 'active' THEN 'disabled' ELSE 'active' END)::text AS owner_status
FROM classes c
JOIN orgs o ON o.id = c.org_id
-- Not an org filter: a professor's account is global (org_id NULL).
JOIN accounts a ON a.id = c.owner_id AND a.org_id IS NULL
LEFT JOIN org_memberships om ON om.org_id = c.org_id AND om.professor_id = c.owner_id
WHERE c.id = @class_id AND c.org_id = @org_id;

-- Progress for the professor (M2-T08). Counts come from item_progress and
-- only count the class's current (active) students.

-- name: ClassActiveStudents :one
SELECT count(*)::integer AS students FROM class_members
WHERE class_id = @class_id AND org_id = @org_id AND status = 'active';

-- Every item of the class's course (released or not) with how many of the
-- class's active students marked it done, in one query.
-- name: ClassItemProgress :many
SELECT i.id, i.section_id, i.kind, i.title, count(m.id)::integer AS done
FROM course_items i
LEFT JOIN item_progress p ON p.item_id = i.id AND p.class_id = @class_id AND p.org_id = @org_id
LEFT JOIN class_members m ON m.id = p.member_id AND m.org_id = p.org_id AND m.class_id = p.class_id AND m.status = 'active'
WHERE i.course_id = @course_id AND i.owner_id = @owner_id
GROUP BY i.id
ORDER BY i.section_id, i.position, i.id
LIMIT 20000;

-- name: ClassMemberID :one
SELECT id FROM class_members WHERE id = @member_id AND class_id = @class_id AND org_id = @org_id;

-- The released items of the class's course in reading order (a section,
-- then its chapters), each with when the member marked it done.
-- name: MemberItemProgress :many
SELECT i.id, i.section_id, s.title AS section_title, i.kind, i.title, p.done_at
FROM course_sections s
LEFT JOIN course_sections ps ON ps.id = s.parent_id AND ps.owner_id = s.owner_id
JOIN course_items i ON i.section_id = s.id AND i.owner_id = s.owner_id
LEFT JOIN item_progress p ON p.item_id = i.id AND p.member_id = @member_id AND p.class_id = @class_id AND p.org_id = @org_id
WHERE s.course_id = @course_id AND s.owner_id = @owner_id
  AND app_section_visible(@class_id::uuid, @org_id::uuid, s.id, @now::timestamptz)
ORDER BY COALESCE(ps.position, s.position), COALESCE(ps.id, s.id), s.depth, s.position, s.id, i.position, i.id
LIMIT 20000;

-- A released section's labels and whether the class's students see it now
-- (its parent too, for a chapter; SECURITY DEFINER, migration 00083): the
-- content.released notification (M7-T01c).
-- name: ReleaseNotice :one
SELECT n.class_title::text AS class_title, n.section_title::text AS section_title, n.visible::boolean AS visible
FROM app_release_notice(@class_id::uuid, @org_id::uuid, @section_id::uuid, @now::timestamptz) AS n (class_title, section_title, visible);
