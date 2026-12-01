-- Class release settings (M2-T06). The class's rows carry its org; the
-- outline is the professor's course (owner RLS on course_sections).

-- The class's course outline with each section's release, sections first.
-- name: ClassOutline :many
SELECT s.id, s.parent_id, s.title, s.position, s.depth,
       (SELECT count(*) FROM course_items i WHERE i.section_id = s.id AND i.owner_id = s.owner_id)::integer AS items,
       r.mode, r.opens_at, r.released_at, r.prerequisite_item_id, pi.title AS prerequisite_title
FROM course_sections s
LEFT JOIN class_section_release r ON r.class_id = @class_id AND r.org_id = @org_id AND r.section_id = s.id
LEFT JOIN course_items pi ON pi.id = r.prerequisite_item_id AND pi.owner_id = s.owner_id
WHERE s.course_id = @course_id AND s.owner_id = @owner_id
ORDER BY s.depth, s.position, s.id
LIMIT 5100;

-- name: GetOwnSection :one
SELECT * FROM course_sections WHERE id = @id AND course_id = @course_id AND owner_id = @owner_id;

-- name: UpsertRelease :one
INSERT INTO class_section_release (class_id, org_id, section_id, mode, opens_at, released_at, prerequisite_item_id, updated_by)
VALUES (@class_id, @org_id, @section_id, @mode, sqlc.narg(opens_at), sqlc.narg(released_at), sqlc.narg(prerequisite_item_id), @updated_by)
ON CONFLICT (class_id, section_id) DO UPDATE SET mode = excluded.mode, opens_at = excluded.opens_at,
  released_at = excluded.released_at, prerequisite_item_id = excluded.prerequisite_item_id,
  updated_by = excluded.updated_by, updated_at = now()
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

-- Whether a section is visible to one member of the class (M10-T06a: the
-- after_item mode opens per student; SECURITY DEFINER).
-- name: SectionVisibleTo :one
SELECT app_section_visible(@class_id::uuid, @org_id::uuid, @section_id::uuid, @now::timestamptz, @member_id::uuid)::boolean AS visible;

-- The prerequisite of an after_item release (M10-T06a): an item of the
-- class's course, its section and parent, and whether its section comes
-- before the released one in reading order (a section, then its chapters).
-- name: PrerequisiteItem :one
WITH ord AS (
  SELECT s.id, s.parent_id,
         row_number() OVER (ORDER BY COALESCE(ps.position, s.position), COALESCE(ps.id, s.id), s.depth, s.position, s.id) AS n
  FROM course_sections s
  LEFT JOIN course_sections ps ON ps.id = s.parent_id AND ps.owner_id = s.owner_id
  WHERE s.course_id = @course_id AND s.owner_id = @owner_id
)
SELECT i.id, i.section_id, oi.parent_id, (oi.n < od.n)::boolean AS earlier
FROM course_items i
JOIN ord oi ON oi.id = i.section_id
JOIN ord od ON od.id = @section_id::uuid
WHERE i.id = @item_id AND i.course_id = @course_id AND i.owner_id = @owner_id;

-- The class's after_item releases whose prerequisite is an item of the
-- section or of one of its chapters (refusing a stricter rule on it).
-- name: DependentReleases :many
SELECT r.section_id FROM class_section_release r
JOIN course_items i ON i.id = r.prerequisite_item_id AND i.owner_id = @owner_id
JOIN course_sections s ON s.id = i.section_id AND s.owner_id = @owner_id
WHERE r.class_id = @class_id AND r.org_id = @org_id AND r.mode = 'after_item'
  AND (s.id = @section_id OR s.parent_id = @section_id)
ORDER BY r.section_id
LIMIT 100;

-- The class's after_item releases on one prerequisite, each with whether the
-- member sees the section now (the unlock event, M10-T06a).
-- name: PrerequisiteDependents :many
SELECT r.section_id, app_section_visible(r.class_id, r.org_id, r.section_id, @now::timestamptz, @member_id::uuid)::boolean AS visible
FROM class_section_release r
WHERE r.class_id = @class_id AND r.org_id = @org_id AND r.mode = 'after_item' AND r.prerequisite_item_id = @item_id
ORDER BY r.section_id
LIMIT 100;

-- The prerequisite items of the class's after_item releases (the student
-- reader marks them: done, they open something).
-- name: ClassPrerequisites :many
SELECT DISTINCT r.prerequisite_item_id::uuid AS item_id FROM class_section_release r
WHERE r.class_id = @class_id AND r.org_id = @org_id AND r.mode = 'after_item'
LIMIT 5100;

-- The accounts of the class's active students who see a section now (the
-- after_item ones: content.released on each student's own topic).
-- name: MembersSeeing :many
SELECT m.account_id FROM class_members m
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active'
  AND app_section_visible(m.class_id, m.org_id, @section_id::uuid, @now::timestamptz, m.id)
ORDER BY m.account_id
LIMIT 5000;

-- The sweeper's batch of after_item releases whose date passed (SECURITY
-- DEFINER, migration 00108).
-- name: DueAfterItemReleases :many
SELECT d.class_id::uuid AS class_id, d.org_id::uuid AS org_id, d.section_id::uuid AS section_id
FROM app_due_after_item_releases(@now::timestamptz, @lim::integer) AS d (class_id, org_id, section_id);

-- Stamps an after_item release's date as passed (once).
-- name: MarkAfterItemReleased :execrows
UPDATE class_section_release SET released_at = @now
WHERE class_id = @class_id AND org_id = @org_id AND section_id = @section_id
  AND mode = 'after_item' AND released_at IS NULL AND opens_at <= @now;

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
SELECT count(*)::integer AS students FROM class_members m
JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id AND a.status = 'active'
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active';

-- Every item of the class's course (released or not) with how many of the
-- class's active students (active members of active accounts) marked it done,
-- in one query. The recipients are a hashed set first: the accounts join is
-- never probed per item.
-- name: ClassItemProgress :many
WITH act AS MATERIALIZED (
  SELECT m.id FROM class_members m JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id AND a.status = 'active'
  WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active'
),
agg AS MATERIALIZED (
  SELECT p.item_id, count(*) AS done
  FROM item_progress p JOIN act ON act.id = p.member_id
  WHERE p.class_id = @class_id AND p.org_id = @org_id
  GROUP BY p.item_id
)
SELECT i.id, i.section_id, i.kind, i.title, COALESCE(agg.done, 0)::integer AS done
FROM course_items i
LEFT JOIN agg ON agg.item_id = i.id
WHERE i.course_id = @course_id AND i.owner_id = @owner_id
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
  AND app_section_visible(@class_id::uuid, @org_id::uuid, s.id, @now::timestamptz, @member_id::uuid)
ORDER BY COALESCE(ps.position, s.position), COALESCE(ps.id, s.id), s.depth, s.position, s.id, i.position, i.id
LIMIT 20000;

-- A released section's labels and whether the class's students see it now
-- (its parent too, for a chapter; SECURITY DEFINER, migration 00083): the
-- content.released notification (M7-T01c).
-- name: ReleaseNotice :one
SELECT n.class_title::text AS class_title, n.section_title::text AS section_title, n.visible::boolean AS visible
FROM app_release_notice(@class_id::uuid, @org_id::uuid, @section_id::uuid, @now::timestamptz) AS n (class_title, section_title, visible);

-- UX6-T01s: the Supports aggregates.

-- The class's switch: a release tells its students (default on).
-- name: ClassNotifyOnRelease :one
SELECT notify_on_release FROM classes WHERE id = @id AND org_id = @org_id;

-- name: SetClassNotifyOnRelease :one
UPDATE classes SET notify_on_release = @notify_on_release, updated_at = now()
WHERE id = @id AND org_id = @org_id AND owner_id = @owner_id
RETURNING *;

-- Every item of the class's course (hidden ones too) with how many of the
-- class's active students (active members of active accounts: the bell's
-- recipients) marked it done and when last, in one query.
-- name: ClassItemStats :many
WITH act AS MATERIALIZED (
  SELECT m.id FROM class_members m JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id AND a.status = 'active'
  WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active'
),
agg AS MATERIALIZED (
  SELECT p.item_id, count(*) AS done, max(p.done_at) AS last_done_at
  FROM item_progress p JOIN act ON act.id = p.member_id
  WHERE p.class_id = @class_id AND p.org_id = @org_id
  GROUP BY p.item_id
)
SELECT i.id, i.section_id, i.kind, i.title, i.position, COALESCE(agg.done, 0)::integer AS done,
       COALESCE(agg.last_done_at, 'epoch'::timestamptz)::timestamptz AS last_done_at -- epoch: nobody yet
FROM course_items i
LEFT JOIN agg ON agg.item_id = i.id
WHERE i.course_id = @course_id AND i.owner_id = @owner_id
ORDER BY i.section_id, i.position, i.id
LIMIT 20000;

-- How many active students finished every item of a section (scope 'own':
-- its own items) or of a section and its chapters (scope 'subtree', on the
-- top-level section). A section without items has no row.
-- name: ClassSectionCompletion :many
WITH act AS MATERIALIZED (
  SELECT m.id FROM class_members m JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id AND a.status = 'active'
  WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active'
),
own_d AS MATERIALIZED (
  SELECT p.member_id, i.section_id, count(*) AS c
  FROM item_progress p
  JOIN act ON act.id = p.member_id
  JOIN course_items i ON i.id = p.item_id AND i.course_id = @course_id AND i.owner_id = @owner_id
  WHERE p.class_id = @class_id AND p.org_id = @org_id
  GROUP BY p.member_id, i.section_id
),
own_n AS MATERIALIZED (
  SELECT section_id, count(*) AS n FROM course_items WHERE course_id = @course_id AND owner_id = @owner_id GROUP BY section_id
),
sec AS MATERIALIZED (
  SELECT id, COALESCE(parent_id, id) AS root FROM course_sections WHERE course_id = @course_id AND owner_id = @owner_id
),
root_n AS MATERIALIZED (SELECT sec.root, sum(own_n.n) AS n FROM own_n JOIN sec ON sec.id = own_n.section_id GROUP BY sec.root),
root_d AS MATERIALIZED (SELECT sec.root, own_d.member_id, sum(own_d.c) AS c FROM own_d JOIN sec ON sec.id = own_d.section_id GROUP BY sec.root, own_d.member_id)
SELECT 'own'::text AS scope, o.section_id AS section_id, (count(*) FILTER (WHERE od.c = o.n))::integer AS completed
FROM own_n o LEFT JOIN own_d od ON od.section_id = o.section_id GROUP BY o.section_id
UNION ALL
SELECT 'subtree'::text, r.root, (count(*) FILTER (WHERE rd.c = r.n))::integer
FROM root_n r LEFT JOIN root_d rd ON rd.root = r.root GROUP BY r.root;

-- Active students (active members of active accounts: the bell's recipients) who marked no item done among the items the class sees now
-- (section_ids: the sections and chapters the whole class sees; with none, every
-- active student): as many as there are, and a page of them in name order
-- (keyset on (name, id)).
-- name: CountNotFinished :one
WITH seen AS MATERIALIZED (
  SELECT DISTINCT p.member_id
  FROM item_progress p JOIN course_items i ON i.id = p.item_id AND i.course_id = @course_id AND i.owner_id = @owner_id
  WHERE p.class_id = @class_id AND p.org_id = @org_id AND i.section_id = ANY(@section_ids::uuid[])
)
SELECT count(*)::integer FROM class_members m
JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id AND a.status = 'active'
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active'
  AND NOT EXISTS (SELECT 1 FROM seen WHERE seen.member_id = m.id);

-- name: ListNotFinished :many
WITH seen AS MATERIALIZED (
  SELECT DISTINCT p.member_id
  FROM item_progress p JOIN course_items i ON i.id = p.item_id AND i.course_id = @course_id AND i.owner_id = @owner_id
  WHERE p.class_id = @class_id AND p.org_id = @org_id AND i.section_id = ANY(@section_ids::uuid[])
)
SELECT m.id, m.account_id, app_name(a.display_name, a.display_name_ar) AS display_name, a.email, lower(app_name(a.display_name, a.display_name_ar))::text AS sort_name
FROM class_members m
JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id AND a.status = 'active'
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active'
  AND NOT EXISTS (SELECT 1 FROM seen WHERE seen.member_id = m.id)
  AND (sqlc.narg(after_id)::uuid IS NULL OR (lower(app_name(a.display_name, a.display_name_ar)), m.id) > (sqlc.narg(after_name)::text, sqlc.narg(after_id)::uuid))
ORDER BY lower(app_name(a.display_name, a.display_name_ar)), m.id
LIMIT @lim;

-- The release rows of the class, with the prerequisite's section when the
-- row is an after_item one (a bulk change's dependents check).
-- name: ClassReleaseRows :many
SELECT r.section_id, r.mode, r.opens_at, r.released_at, r.prerequisite_item_id, pi.section_id AS prerequisite_section_id
FROM class_section_release r
LEFT JOIN course_items pi ON pi.id = r.prerequisite_item_id AND pi.owner_id = @owner_id
WHERE r.class_id = @class_id AND r.org_id = @org_id;

-- Bulk show: every given section gets (or keeps) mode visible. A row already
-- visible is left alone (nothing is written, released_at kept); one that was
-- visible with its stamp or scheduled in the past keeps its stamp. Returns the
-- sections that changed.
-- name: BulkShowSections :many
INSERT INTO class_section_release (class_id, org_id, section_id, mode, opens_at, released_at, prerequisite_item_id, updated_by)
SELECT @class_id, @org_id, s, 'visible', NULL, @now::timestamptz, NULL, @updated_by FROM unnest(@section_ids::uuid[]) AS s
ON CONFLICT (class_id, section_id) DO UPDATE SET mode = 'visible', opens_at = NULL,
  released_at = COALESCE(CASE WHEN class_section_release.mode = 'visible' OR (class_section_release.mode = 'scheduled' AND class_section_release.opens_at <= @now::timestamptz)
                              THEN class_section_release.released_at END, @now::timestamptz),
  prerequisite_item_id = NULL, updated_by = excluded.updated_by, updated_at = now()
WHERE class_section_release.mode <> 'visible'
RETURNING section_id;

-- Bulk hide: the given sections lose their row. Returns the ones that had one.
-- name: BulkHideSections :many
DELETE FROM class_section_release WHERE class_id = @class_id AND org_id = @org_id AND section_id = ANY(@section_ids::uuid[])
RETURNING section_id;

-- The owner's classes that use a course, across their orgs (UX6-T04; SECURITY
-- DEFINER, migration 00131): the course page's linked classes.
-- name: CourseClasses :many
SELECT d.class_id::uuid AS class_id, d.org_id::uuid AS org_id, d.org_name::text AS org_name, d.class_title::text AS class_title,
       d.semester_label::text AS semester_label, d.students::integer AS students, (d.archived_at IS NOT NULL)::boolean AS archived
FROM app_course_classes(@course_id::uuid, @owner_id::uuid) AS d (class_id, org_id, org_name, class_title, semester_label, students, archived_at);
