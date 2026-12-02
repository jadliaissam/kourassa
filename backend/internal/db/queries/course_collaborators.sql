-- Course sharing with named professors (M10-T04a). A share row belongs to
-- the course's owner (owner RLS); its collaborator reads their own rows.
-- What a collaborator reaches goes through app_shared_courses (migration
-- 00109), which also checks that both still share an active org.

-- What the account may do with a course: the course's owner and the
-- account's role, 'owner' on its own course. No row: neither (404).
-- name: CourseAccess :one
-- scope-exempt: the owner's course (owner_id) or one shared with the account (app_shared_courses); RLS backs both
SELECT c.owner_id, (CASE WHEN c.owner_id = @account_id::uuid THEN 'owner' ELSE coalesce(cc.role, '') END)::text AS role
FROM courses c
LEFT JOIN course_collaborators cc ON cc.course_id = c.id AND cc.professor_id = @account_id::uuid
WHERE c.id = @id AND (c.owner_id = @account_id::uuid OR c.id IN (SELECT app_shared_courses(false)));

-- The course's collaborators, oldest share first; active: they still share
-- an active org with the owner (otherwise the share is suspended).
-- name: ListCollaborators :many
-- scope-exempt: the owner's shares (owner_id); accounts joined for the professors' global rows (org_id NULL) only
SELECT cc.professor_id, cc.role, cc.created_at, cc.updated_at, app_name(a.display_name, a.display_name_ar) AS display_name, a.email,
       app_colleague(cc.professor_id)::boolean AS active
FROM course_collaborators cc
JOIN accounts a ON a.id = cc.professor_id AND a.org_id IS NULL
WHERE cc.course_id = @course_id AND cc.owner_id = @owner_id
ORDER BY cc.created_at, cc.professor_id
LIMIT 100;

-- name: CountCollaborators :one
SELECT count(*)::integer FROM course_collaborators WHERE course_id = @course_id AND owner_id = @owner_id;

-- name: GetCollaboratorForUpdate :one
SELECT * FROM course_collaborators
WHERE course_id = @course_id AND owner_id = @owner_id AND professor_id = @professor_id
FOR UPDATE;

-- name: InsertCollaborator :one
INSERT INTO course_collaborators (course_id, owner_id, professor_id, role, created_by)
VALUES (@course_id, @owner_id, @professor_id, @role, @created_by)
RETURNING *;

-- name: SetCollaboratorRole :one
UPDATE course_collaborators SET role = @role, updated_at = now()
WHERE course_id = @course_id AND owner_id = @owner_id AND professor_id = @professor_id
RETURNING *;

-- name: DeleteCollaborator :execrows
DELETE FROM course_collaborators WHERE course_id = @course_id AND owner_id = @owner_id AND professor_id = @professor_id;

-- A colleague of the account by email (SECURITY DEFINER, 00109): no row for
-- anyone else, so the form cannot probe another org's accounts.
-- name: FindColleague :one
SELECT d.id::uuid AS id, d.display_name::text AS display_name, d.email::text AS email
FROM app_find_colleague(@email::text) AS d (id, display_name, email);

-- A colleague of the account by id (no row for anyone else).
-- name: GetColleague :one
-- scope-exempt: professors are global rows (org_id NULL); app_colleague decides
SELECT id, app_name(display_name, display_name_ar) AS display_name, email FROM accounts
WHERE id = @id AND org_id IS NULL AND kind = 'professor' AND app_colleague(id);

-- The courses shared with the account, newest first; keyset on (created_at,
-- id). An empty before_id starts at the top.
-- name: ListSharedCourses :many
-- scope-exempt: the account's own share rows (professor_id) and the courses app_shared_courses allows; accounts joined for the owner's name only
SELECT sqlc.embed(c), cc.role, app_name(a.display_name, a.display_name_ar) AS owner_name
FROM course_collaborators cc
JOIN courses c ON c.id = cc.course_id AND c.owner_id = cc.owner_id
JOIN accounts a ON a.id = c.owner_id AND a.org_id IS NULL
WHERE cc.professor_id = @account_id AND cc.course_id IN (SELECT app_shared_courses(false))
  AND (sqlc.narg(before_id)::uuid IS NULL OR (c.created_at, c.id) < (sqlc.narg(before_at)::timestamptz, sqlc.narg(before_id)::uuid))
ORDER BY c.created_at DESC, c.id DESC
LIMIT @lim;

-- A professor's name, for a shared course's owner.
-- name: ProfessorName :one
-- scope-exempt: professors are global rows (org_id NULL)
SELECT app_name(display_name, display_name_ar) AS display_name FROM accounts WHERE id = @id AND org_id IS NULL AND kind = 'professor';

-- The topics of the classes reading a course an edit collaborator changed
-- (SECURITY DEFINER, 00109; content.updated).
-- name: SharedCourseClassTopics :many
SELECT ('class:' || d.id::text)::text AS topic
FROM app_shared_course_class_ids(@course_id::uuid) AS d (id)
ORDER BY 1;

-- Whether a course file is used by a course shared with the account (any
-- role): the collaborator's download.
-- name: SharedCourseFileReader :one
-- scope-exempt: course_files of the courses app_shared_courses allows; RLS backs it
SELECT EXISTS (
  SELECT 1 FROM course_files cf
  WHERE cf.file_id = @file_id AND cf.course_id IN (SELECT app_shared_courses(false))
)::boolean AS ok;

-- Whether the owner's classes use a section (and its chapters) or an item
-- (SECURITY DEFINER, 00110): an edit collaborator's delete is refused then.
-- name: CourseContentInUse :one
SELECT app_course_content_in_use(@course_id::uuid, sqlc.narg(section_id)::uuid, sqlc.narg(item_id)::uuid)::boolean AS in_use;
