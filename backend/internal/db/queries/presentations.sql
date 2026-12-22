-- Student presentations (PR-T01s, docs/specs/presentations.md). The
-- professor's queries name the class the caller checked with classes.Owned
-- or classes.Locked; the student's name their active membership. The
-- calendar reads are in calendar.sql, the export's in datarights.sql.

-- name: ListPresentations :many
SELECT p.id, p.class_id, p.title, p.description, p.scheduled_at, p.duration_minutes, p.room, p.status, p.status_motif,
       p.status_changed_at, p.uploads_reopened, p.marks_published_at, p.created_at, p.updated_at, p.assessment_id
FROM presentations p
WHERE p.class_id = @class_id AND p.org_id = @org_id AND (sqlc.narg(id)::uuid IS NULL OR p.id = sqlc.narg(id)::uuid)
ORDER BY p.scheduled_at NULLS LAST, p.created_at, p.id
LIMIT 500;

-- The presentations the account is assigned to in the class, as an active
-- member (a pending or removed member sees none).
-- name: MyPresentations :many
SELECT p.id, p.class_id, p.title, p.description, p.scheduled_at, p.duration_minutes, p.room, p.status, p.status_motif,
       p.status_changed_at, p.uploads_reopened, p.marks_published_at, p.created_at, p.updated_at, m.id AS member_id
FROM class_members m
JOIN presentation_assignees pa ON pa.member_id = m.id AND pa.org_id = m.org_id AND pa.class_id = m.class_id
JOIN presentations p ON p.id = pa.presentation_id AND p.org_id = pa.org_id
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.account_id = @account_id AND m.status = 'active'
  AND (sqlc.narg(id)::uuid IS NULL OR p.id = sqlc.narg(id)::uuid)
ORDER BY p.scheduled_at NULLS LAST, p.created_at, p.id
LIMIT 500;

-- A student's write: their active membership, the class's read-only state
-- and the presentation they are assigned to, locked until the commit.
-- name: MyPresentationContext :one
SELECT m.id AS member_id, c.title AS class_title, c.owner_id,
       c.archived_at AS class_archived_at, o.archived_at AS org_archived_at,
       (CASE WHEN acc.status <> 'active' THEN acc.status WHEN om.status IS DISTINCT FROM 'active' THEN 'disabled' ELSE 'active' END)::text AS owner_status,
       p.title, p.status, p.status_motif, p.uploads_reopened
FROM class_members m
JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id
JOIN orgs o ON o.id = m.org_id
-- Not an org filter: a professor's account is global (org_id NULL), readable from any scope.
JOIN accounts acc ON acc.id = c.owner_id AND acc.org_id IS NULL
LEFT JOIN org_memberships om ON om.org_id = m.org_id AND om.professor_id = c.owner_id
JOIN presentation_assignees pa ON pa.member_id = m.id AND pa.org_id = m.org_id AND pa.presentation_id = @presentation_id
JOIN presentations p ON p.id = pa.presentation_id AND p.org_id = pa.org_id
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.account_id = @account_id AND m.status = 'active'
FOR UPDATE OF p;

-- name: LockPresentation :one
SELECT id, title, status, status_motif, uploads_reopened, marks_published_at, assessment_id
FROM presentations
WHERE id = @id AND class_id = @class_id AND org_id = @org_id
FOR UPDATE;

-- The class row is locked by the caller (classes.Locked): the count bound holds.
-- name: CountPresentations :one
SELECT count(*) FROM presentations WHERE class_id = @class_id AND org_id = @org_id;

-- name: CreatePresentation :exec
INSERT INTO presentations (id, org_id, class_id, title, description, scheduled_at, duration_minutes, room)
VALUES (@id, @org_id, @class_id, @title, @description, sqlc.narg(scheduled_at), sqlc.narg(duration_minutes), sqlc.narg(room));

-- name: UpdatePresentation :exec
UPDATE presentations
SET title = @title, description = @description, scheduled_at = sqlc.narg(scheduled_at), duration_minutes = sqlc.narg(duration_minutes),
    room = sqlc.narg(room), updated_at = now()
WHERE id = @id AND class_id = @class_id AND org_id = @org_id;

-- name: DeletePresentation :execrows
DELETE FROM presentations WHERE id = @id AND class_id = @class_id AND org_id = @org_id;

-- The group of each presentation, with the members' shown names and
-- statuses (a removed member stays listed for the professor).
-- name: PresentationAssignees :many
SELECT pa.presentation_id, pa.member_id, m.status AS member_status, app_name(a.display_name, a.display_name_ar)::text AS name
FROM presentation_assignees pa
JOIN class_members m ON m.id = pa.member_id AND m.org_id = pa.org_id
JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id
WHERE pa.presentation_id = ANY (@ids::uuid[]) AND pa.class_id = @class_id AND pa.org_id = @org_id
ORDER BY pa.presentation_id, 4, pa.member_id
LIMIT 10000;

-- name: AddPresentationAssignees :execrows
INSERT INTO presentation_assignees (presentation_id, member_id, org_id, class_id)
SELECT @presentation_id, m.id, m.org_id, m.class_id
FROM class_members m
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active' AND m.id = ANY (@member_ids::uuid[])
ON CONFLICT DO NOTHING;

-- name: RemovePresentationAssignees :execrows
DELETE FROM presentation_assignees
WHERE presentation_id = @presentation_id AND class_id = @class_id AND org_id = @org_id AND member_id = ANY (@member_ids::uuid[]);

-- The accounts to tell among members: active members with an active account.
-- name: NotifiableMembers :many
SELECT m.account_id
FROM class_members m
JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active' AND a.status = 'active' AND m.id = ANY (@member_ids::uuid[])
ORDER BY m.account_id;

-- name: PresentationCategories :many
SELECT id, presentation_id, name, max_points::float8 AS max_points, position
FROM presentation_categories
WHERE presentation_id = ANY (@ids::uuid[]) AND class_id = @class_id AND org_id = @org_id
ORDER BY presentation_id, position, id
LIMIT 10000;

-- name: DeletePresentationCategoriesExcept :exec
DELETE FROM presentation_categories
WHERE presentation_id = @presentation_id AND org_id = @org_id AND NOT (id = ANY (@keep::uuid[]));

-- name: UpdatePresentationCategory :execrows
UPDATE presentation_categories SET name = @name, max_points = @max_points::float8, position = @position
WHERE id = @id AND presentation_id = @presentation_id AND org_id = @org_id;

-- name: CreatePresentationCategory :exec
INSERT INTO presentation_categories (id, presentation_id, org_id, class_id, name, max_points, position)
VALUES (@id, @presentation_id, @org_id, @class_id, @name, @max_points::float8, @position);

-- name: PresentationMarksAboveMax :one
SELECT count(*)
FROM presentation_marks mk
JOIN presentation_categories pc ON pc.id = mk.category_id AND pc.org_id = mk.org_id
WHERE mk.presentation_id = @presentation_id AND mk.org_id = @org_id AND mk.value > pc.max_points;

-- The marks of the presentations; one member's only when member_id is set.
-- name: PresentationMarks :many
SELECT presentation_id, category_id, member_id, value::float8 AS value
FROM presentation_marks
WHERE presentation_id = ANY (@ids::uuid[]) AND class_id = @class_id AND org_id = @org_id
  AND (sqlc.narg(member_id)::uuid IS NULL OR member_id = sqlc.narg(member_id)::uuid)
ORDER BY presentation_id, member_id, category_id
LIMIT 10000;

-- Sets one mark: the category and the assignee are the presentation's, the
-- value at most the category's maximum (else no row).
-- name: SetPresentationMark :execrows
INSERT INTO presentation_marks (category_id, member_id, presentation_id, org_id, class_id, value)
SELECT pc.id, pa.member_id, pc.presentation_id, pc.org_id, pc.class_id, @value::float8
FROM presentation_categories pc
JOIN presentation_assignees pa ON pa.presentation_id = pc.presentation_id AND pa.org_id = pc.org_id AND pa.member_id = @member_id
WHERE pc.id = @category_id AND pc.presentation_id = @presentation_id AND pc.org_id = @org_id AND @value::float8 <= pc.max_points
ON CONFLICT (category_id, member_id) DO UPDATE SET value = EXCLUDED.value, updated_at = now();

-- name: ClearPresentationMark :execrows
DELETE FROM presentation_marks
WHERE category_id = @category_id AND member_id = @member_id AND presentation_id = @presentation_id AND org_id = @org_id;

-- name: SetPresentationMarksPublished :exec
UPDATE presentations SET marks_published_at = sqlc.narg(published_at), updated_at = now()
WHERE id = @id AND class_id = @class_id AND org_id = @org_id;

-- A change of status (not of the motif alone) moves status_changed_at and
-- clears a reopening of the uploads (SET reads the row's old status).
-- name: SetPresentationStatus :exec
UPDATE presentations
SET status = @status, status_motif = sqlc.narg(motif),
    status_changed_at = CASE WHEN status <> @status::text THEN now() ELSE status_changed_at END,
    uploads_reopened = uploads_reopened AND status = @status::text, updated_at = now()
WHERE id = @id AND class_id = @class_id AND org_id = @org_id;

-- name: SetPresentationUploadsReopened :exec
UPDATE presentations SET uploads_reopened = @reopened, updated_at = now()
WHERE id = @id AND class_id = @class_id AND org_id = @org_id;

-- The resources of the presentations, with the uploader's shown name (the
-- file's owner: a student of the org, or a professor, whose account is
-- global).
-- name: PresentationResources :many
SELECT r.id, r.presentation_id, r.member_id, r.created_at, f.id AS file_id, f.name, f.mime, f.size,
       app_name(u.display_name, u.display_name_ar)::text AS uploader_name
FROM presentation_resources r
JOIN files f ON f.id = r.file_id AND f.org_id = r.org_id
JOIN accounts u ON u.id = f.owner_id AND (u.org_id = r.org_id OR u.org_id IS NULL)
WHERE r.presentation_id = ANY (@ids::uuid[]) AND r.class_id = @class_id AND r.org_id = @org_id
ORDER BY r.presentation_id, r.created_at, r.id
LIMIT 10000;

-- name: CountPresentationResources :one
SELECT count(*) FROM presentation_resources WHERE presentation_id = @presentation_id AND org_id = @org_id;

-- name: PresentationFileTaken :one
SELECT EXISTS (SELECT 1 FROM presentation_resources WHERE file_id = @file_id AND org_id = @org_id)::boolean;

-- name: CreatePresentationResource :exec
INSERT INTO presentation_resources (id, presentation_id, org_id, class_id, file_id, member_id)
VALUES (@id, @presentation_id, @org_id, @class_id, @file_id, sqlc.narg(member_id));

-- name: PresentationResource :one
SELECT id, file_id, member_id
FROM presentation_resources
WHERE id = @id AND presentation_id = @presentation_id AND class_id = @class_id AND org_id = @org_id;

-- name: DeletePresentationResource :execrows
DELETE FROM presentation_resources WHERE id = @id AND presentation_id = @presentation_id AND org_id = @org_id;

-- The gradebook link (PR-T05). The class's presentation columns (those
-- that presentations feed), each with how many presentations feed it.
-- name: PresentationGradeColumns :many
SELECT a.id, a.title, a.category_id, a.grades_final_at, a.grades_published_at,
       (SELECT count(*) FROM presentations p WHERE p.assessment_id = a.id AND p.org_id = a.org_id)::integer AS presentations
FROM assessments a
WHERE a.class_id = @class_id AND a.org_id = @org_id AND a.kind = 'manual'
  AND EXISTS (SELECT 1 FROM presentations p WHERE p.assessment_id = a.id AND p.org_id = a.org_id)
ORDER BY a.created_at, a.id
LIMIT 200;

-- A new presentation column: a manual column over 20, no date (a student
-- who presents nothing in it is never missing), provisional.
-- name: CreatePresentationColumn :exec
INSERT INTO assessments (id, org_id, class_id, kind, title, category_id, max_points)
VALUES (@id, @org_id, @class_id, 'manual', @title, sqlc.narg(category_id), 20);

-- name: SetPresentationColumn :exec
UPDATE presentations SET assessment_id = sqlc.narg(assessment_id), updated_at = now()
WHERE id = @id AND class_id = @class_id AND org_id = @org_id;

-- How many presentations feed the column.
-- name: CountColumnPresentations :one
SELECT count(*)::integer FROM presentations WHERE assessment_id = @assessment_id AND org_id = @org_id;

-- Whether the column holds an override or a typed grade, of any member (a
-- removed one's too): removing the column would lose it.
-- name: PresentationColumnHeld :one
SELECT (EXISTS (SELECT 1 FROM grades g WHERE g.assessment_id = @id AND g.org_id = @org_id)
    OR EXISTS (SELECT 1 FROM grade_overrides o WHERE o.assessment_id = @id AND o.org_id = @org_id))::boolean AS held;
