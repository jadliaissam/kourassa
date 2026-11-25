-- Projects and internships (M12-T01a): org-scoped, supervisor-owned, and
-- student-linked. Spec: docs/specs/projects.md.

-- name: CreateProject :one
INSERT INTO projects (id, org_id, supervisor_id, semester_id, title, kind, state, description_md, company_name, external_supervisor, starts_on, ends_on)
VALUES (@id, @org_id, @supervisor_id, sqlc.narg(semester_id), @title, @kind, 'active', @description_md, @company_name, @external_supervisor, sqlc.narg(starts_on), sqlc.narg(ends_on))
RETURNING *;

-- name: GetProject :one
-- scope-exempt: projects is filtered by org_id; supervisor_id is a global professor account (org_id NULL)
SELECT p.*, s.label AS semester_label, sup.display_name AS supervisor_name, o.archived_at AS org_archived_at,
       coalesce(om.status, '')::text AS membership_status, sup.status AS supervisor_status
FROM projects p
JOIN orgs o ON o.id = p.org_id
JOIN accounts sup ON sup.id = p.supervisor_id
LEFT JOIN org_memberships om ON om.org_id = p.org_id AND om.professor_id = p.supervisor_id
LEFT JOIN semesters s ON s.id = p.semester_id AND s.org_id = p.org_id
WHERE p.id = @id AND p.org_id = @org_id AND p.supervisor_id = @supervisor_id;

-- name: GetProjectForUpdate :one
SELECT * FROM projects
WHERE id = @id AND org_id = @org_id AND supervisor_id = @supervisor_id
FOR NO KEY UPDATE;

-- Newest first; keyset on (created_at, id).
-- name: ListProjects :many
-- scope-exempt: projects is filtered by org_id; supervisor_id is a global professor account (org_id NULL)
SELECT p.*, s.label AS semester_label, sup.display_name AS supervisor_name, o.archived_at AS org_archived_at,
       coalesce(om.status, '')::text AS membership_status, sup.status AS supervisor_status
FROM projects p
JOIN orgs o ON o.id = p.org_id
JOIN accounts sup ON sup.id = p.supervisor_id
LEFT JOIN org_memberships om ON om.org_id = p.org_id AND om.professor_id = p.supervisor_id
LEFT JOIN semesters s ON s.id = p.semester_id AND s.org_id = p.org_id
WHERE p.org_id = @org_id AND p.supervisor_id = @supervisor_id
  AND (sqlc.narg(state)::text IS NULL OR p.state = sqlc.narg(state)::text)
  AND (sqlc.narg(kind)::text IS NULL OR p.kind = sqlc.narg(kind)::text)
  AND (sqlc.narg(before_id)::uuid IS NULL OR (p.created_at, p.id) < (sqlc.narg(before_at)::timestamptz, sqlc.narg(before_id)::uuid))
ORDER BY p.created_at DESC, p.id DESC
LIMIT @lim;

-- name: UpdateProject :one
UPDATE projects
SET semester_id = sqlc.narg(semester_id),
    title = @title,
    kind = @kind,
    state = @state,
    description_md = @description_md,
    company_name = @company_name,
    external_supervisor = @external_supervisor,
    starts_on = sqlc.narg(starts_on),
    ends_on = sqlc.narg(ends_on),
    archived_at = CASE
      WHEN @state::text = 'archived' THEN coalesce(archived_at, now())
      ELSE NULL
    END,
    updated_at = now()
WHERE id = @id AND org_id = @org_id AND supervisor_id = @supervisor_id
RETURNING *;

-- name: TouchProjectUpdated :exec
UPDATE projects SET updated_at = now()
WHERE id = @id AND org_id = @org_id AND supervisor_id = @supervisor_id;

-- name: DeleteProject :execrows
DELETE FROM projects
WHERE id = @id AND org_id = @org_id AND supervisor_id = @supervisor_id;

-- Batch read of linked students across a page of projects (no N+1).
-- name: ListProjectStudentsBatch :many
SELECT ps.project_id, ps.account_id, a.display_name, a.email, a.status, sp.institutional_id, ps.created_at
FROM project_students ps
JOIN accounts a ON a.id = ps.account_id AND a.org_id = ps.org_id
LEFT JOIN student_profiles sp ON sp.account_id = a.id AND sp.org_id = a.org_id
WHERE ps.org_id = @org_id AND ps.project_id = ANY(@project_ids::uuid[])
ORDER BY ps.project_id, ps.created_at ASC, ps.account_id ASC;

-- name: CountProjectStudents :one
SELECT count(*)::integer FROM project_students
WHERE project_id = @project_id AND org_id = @org_id;

-- name: IsStudentLinkedToProject :one
SELECT EXISTS (
  SELECT 1 FROM project_students
  WHERE project_id = @project_id AND org_id = @org_id AND account_id = @account_id
)::boolean;

-- name: LinkProjectStudent :one
INSERT INTO project_students (project_id, org_id, account_id)
VALUES (@project_id, @org_id, @account_id)
RETURNING *;

-- name: UnlinkProjectStudent :execrows
DELETE FROM project_students
WHERE project_id = @project_id AND org_id = @org_id AND account_id = @account_id;

-- name: GetOrgStudentAccount :one
SELECT id, status FROM accounts
WHERE id = @id AND org_id = @org_id AND kind = 'student' AND email NOT LIKE 'former-%@deleted.invalid';

-- Bounded lookup of active students in the org for linking.
-- name: SearchOrgActiveStudents :many
SELECT a.id, a.display_name, a.email, sp.institutional_id
FROM accounts a
LEFT JOIN student_profiles sp ON sp.account_id = a.id AND sp.org_id = a.org_id
WHERE a.org_id = @org_id
  AND a.kind = 'student'
  AND a.status = 'active'
  AND a.email NOT LIKE ('former-%' || chr(64) || 'deleted.invalid')
  AND (sqlc.narg(pattern)::text IS NULL
       OR lower(a.display_name) LIKE sqlc.narg(pattern)::text
       OR lower(a.email) LIKE sqlc.narg(pattern)::text
       OR lower(sp.institutional_id) LIKE sqlc.narg(pattern)::text)
ORDER BY lower(a.display_name), a.id
LIMIT @lim;

-- Student reads: only projects linked to the caller in their org.
-- name: ListMyProjects :many
-- scope-exempt: projects and project_students are filtered by org_id; supervisor_id is a global professor account (org_id NULL)
SELECT p.*, s.label AS semester_label, sup.display_name AS supervisor_name, o.archived_at AS org_archived_at,
       coalesce(om.status, '')::text AS membership_status, sup.status AS supervisor_status
FROM project_students ps
JOIN projects p ON p.id = ps.project_id AND p.org_id = ps.org_id
JOIN orgs o ON o.id = p.org_id
JOIN accounts sup ON sup.id = p.supervisor_id
LEFT JOIN org_memberships om ON om.org_id = p.org_id AND om.professor_id = p.supervisor_id
LEFT JOIN semesters s ON s.id = p.semester_id AND s.org_id = p.org_id
WHERE ps.org_id = @org_id AND ps.account_id = @account_id
  AND (sqlc.narg(before_id)::uuid IS NULL OR (p.created_at, p.id) < (sqlc.narg(before_at)::timestamptz, sqlc.narg(before_id)::uuid))
ORDER BY p.created_at DESC, p.id DESC
LIMIT @lim;

-- name: GetMyProject :one
-- scope-exempt: projects and project_students are filtered by org_id; supervisor_id is a global professor account (org_id NULL)
SELECT p.*, s.label AS semester_label, sup.display_name AS supervisor_name, o.archived_at AS org_archived_at,
       coalesce(om.status, '')::text AS membership_status, sup.status AS supervisor_status
FROM project_students ps
JOIN projects p ON p.id = ps.project_id AND p.org_id = ps.org_id
JOIN orgs o ON o.id = p.org_id
JOIN accounts sup ON sup.id = p.supervisor_id
LEFT JOIN org_memberships om ON om.org_id = p.org_id AND om.professor_id = p.supervisor_id
LEFT JOIN semesters s ON s.id = p.semester_id AND s.org_id = p.org_id
WHERE ps.project_id = @project_id AND ps.org_id = @org_id AND ps.account_id = @account_id;
