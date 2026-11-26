-- PhD supervision (M13-T01a): org-scoped, supervisor-owned PhD records,
-- minimal co-supervisors (view + comment), and comments.
-- Spec: docs/specs/phd.md.

-- name: CreatePhdRecord :one
INSERT INTO phd_records (
  id, org_id, supervisor_id, student_id, title, abstract_md,
  laboratory, specialty, enrollment_year, state, started_on, defended_on
)
VALUES (
  @id, @org_id, @supervisor_id, @student_id, @title, @abstract_md,
  @laboratory, @specialty, @enrollment_year, 'active', sqlc.narg(started_on), sqlc.narg(defended_on)
)
RETURNING *;

-- name: GetPhdRecordForProfessor :one
-- scope-exempt: phd_records is filtered by org_id; supervisor_id is a global professor account (org_id NULL)
SELECT p.*,
       sup.display_name AS supervisor_name,
       st.display_name AS student_name,
       st.email AS student_email,
       st.status AS student_status,
       sp.institutional_id AS student_institutional_id,
       o.archived_at AS org_archived_at,
       coalesce(om.status, '')::text AS membership_status,
       sup.status AS supervisor_status,
       (CASE WHEN p.supervisor_id = @professor_id::uuid THEN 'supervisor' ELSE 'cosupervisor' END)::text AS role
FROM phd_records p
JOIN orgs o ON o.id = p.org_id
JOIN accounts sup ON sup.id = p.supervisor_id
JOIN accounts st ON st.id = p.student_id AND st.org_id = p.org_id
LEFT JOIN student_profiles sp ON sp.account_id = st.id AND sp.org_id = st.org_id
LEFT JOIN org_memberships om ON om.org_id = p.org_id AND om.professor_id = p.supervisor_id
WHERE p.id = @id AND p.org_id = @org_id
  AND (
    p.supervisor_id = @professor_id::uuid
    OR EXISTS (
      SELECT 1 FROM phd_cosupervisors pc
      WHERE pc.phd_id = p.id AND pc.org_id = p.org_id AND pc.professor_id = @professor_id::uuid
    )
  );

-- name: GetPhdRecordAccess :one
-- scope-exempt: phd_records is filtered by org_id; supervisor_id is a global professor account (org_id NULL)
SELECT p.id, p.org_id, p.supervisor_id, p.student_id, p.title, p.state,
       o.archived_at AS org_archived_at,
       coalesce(om.status, '')::text AS membership_status,
       sup.status AS supervisor_status,
       (CASE WHEN p.supervisor_id = @professor_id::uuid THEN 'supervisor' ELSE 'cosupervisor' END)::text AS role
FROM phd_records p
JOIN orgs o ON o.id = p.org_id
JOIN accounts sup ON sup.id = p.supervisor_id
LEFT JOIN org_memberships om ON om.org_id = p.org_id AND om.professor_id = p.supervisor_id
WHERE p.id = @id AND p.org_id = @org_id
  AND (
    p.supervisor_id = @professor_id::uuid
    OR EXISTS (
      SELECT 1 FROM phd_cosupervisors pc
      WHERE pc.phd_id = p.id AND pc.org_id = p.org_id AND pc.professor_id = @professor_id::uuid
    )
  );

-- name: GetPhdRecordAccessForUpdate :one
-- scope-exempt: phd_records is filtered by org_id; supervisor_id is a global professor account (org_id NULL)
SELECT p.id, p.org_id, p.supervisor_id, p.student_id, p.title, p.state,
       o.archived_at AS org_archived_at,
       coalesce(om.status, '')::text AS membership_status,
       sup.status AS supervisor_status,
       (CASE WHEN p.supervisor_id = @professor_id::uuid THEN 'supervisor' ELSE 'cosupervisor' END)::text AS role
FROM phd_records p
JOIN orgs o ON o.id = p.org_id
JOIN accounts sup ON sup.id = p.supervisor_id
LEFT JOIN org_memberships om ON om.org_id = p.org_id AND om.professor_id = p.supervisor_id
WHERE p.id = @id AND p.org_id = @org_id
  AND (
    p.supervisor_id = @professor_id::uuid
    OR EXISTS (
      SELECT 1 FROM phd_cosupervisors pc
      WHERE pc.phd_id = p.id AND pc.org_id = p.org_id AND pc.professor_id = @professor_id::uuid
    )
  )
FOR NO KEY UPDATE OF p;

-- name: GetPhdRecordForUpdate :one
SELECT * FROM phd_records
WHERE id = @id AND org_id = @org_id
FOR NO KEY UPDATE;

-- Newest first; keyset on (created_at, id).
-- name: ListProfessorPhdRecords :many
-- scope-exempt: phd_records is filtered by org_id; supervisor_id is a global professor account (org_id NULL)
SELECT p.*,
       sup.display_name AS supervisor_name,
       st.display_name AS student_name,
       st.email AS student_email,
       st.status AS student_status,
       sp.institutional_id AS student_institutional_id,
       o.archived_at AS org_archived_at,
       coalesce(om.status, '')::text AS membership_status,
       sup.status AS supervisor_status,
       (CASE WHEN p.supervisor_id = @professor_id::uuid THEN 'supervisor' ELSE 'cosupervisor' END)::text AS role
FROM phd_records p
JOIN orgs o ON o.id = p.org_id
JOIN accounts sup ON sup.id = p.supervisor_id
JOIN accounts st ON st.id = p.student_id AND st.org_id = p.org_id
LEFT JOIN student_profiles sp ON sp.account_id = st.id AND sp.org_id = st.org_id
LEFT JOIN org_memberships om ON om.org_id = p.org_id AND om.professor_id = p.supervisor_id
WHERE p.org_id = @org_id
  AND (
    p.supervisor_id = @professor_id::uuid
    OR EXISTS (
      SELECT 1 FROM phd_cosupervisors pc
      WHERE pc.phd_id = p.id AND pc.org_id = p.org_id AND pc.professor_id = @professor_id::uuid
    )
  )
  AND (sqlc.narg(state)::text IS NULL OR p.state = sqlc.narg(state)::text)
  AND (sqlc.narg(before_id)::uuid IS NULL OR (p.created_at, p.id) < (sqlc.narg(before_at)::timestamptz, sqlc.narg(before_id)::uuid))
ORDER BY p.created_at DESC, p.id DESC
LIMIT @lim;

-- name: UpdatePhdRecord :one
UPDATE phd_records
SET title = @title,
    abstract_md = @abstract_md,
    laboratory = @laboratory,
    specialty = @specialty,
    enrollment_year = @enrollment_year,
    state = @state,
    started_on = sqlc.narg(started_on),
    defended_on = sqlc.narg(defended_on),
    updated_at = now()
WHERE id = @id AND org_id = @org_id AND supervisor_id = @supervisor_id
RETURNING *;

-- name: TouchPhdRecordUpdated :exec
UPDATE phd_records SET updated_at = now()
WHERE id = @id AND org_id = @org_id;

-- name: DeletePhdRecord :execrows
DELETE FROM phd_records
WHERE id = @id AND org_id = @org_id AND supervisor_id = @supervisor_id;

-- Batch read of co-supervisors across a page of PhD records (no N+1).
-- name: ListPhdCosupervisorsBatch :many
-- scope-exempt: phd_cosupervisors is filtered by org_id; professor_id is a global professor account (org_id NULL)
SELECT pc.phd_id, pc.professor_id, a.display_name, a.email, a.status,
       coalesce(om.status, '')::text AS membership_status, pc.added_at
FROM phd_cosupervisors pc
JOIN accounts a ON a.id = pc.professor_id AND a.org_id IS NULL
LEFT JOIN org_memberships om ON om.org_id = pc.org_id AND om.professor_id = pc.professor_id
WHERE pc.org_id = @org_id AND pc.phd_id = ANY(@phd_ids::uuid[])
ORDER BY pc.phd_id, pc.added_at ASC, pc.professor_id ASC;

-- name: CountPhdCosupervisors :one
SELECT count(*)::integer FROM phd_cosupervisors
WHERE phd_id = @phd_id AND org_id = @org_id;

-- name: IsPhdCosupervisor :one
SELECT EXISTS (
  SELECT 1 FROM phd_cosupervisors
  WHERE phd_id = @phd_id AND org_id = @org_id AND professor_id = @professor_id
)::boolean;

-- name: AddPhdCosupervisor :one
INSERT INTO phd_cosupervisors (phd_id, org_id, professor_id)
VALUES (@phd_id, @org_id, @professor_id)
RETURNING *;

-- name: RemovePhdCosupervisor :execrows
DELETE FROM phd_cosupervisors
WHERE phd_id = @phd_id AND org_id = @org_id AND professor_id = @professor_id;

-- name: GetOrgActiveProfessor :one
-- scope-exempt: org_memberships is filtered by org_id; professor_id is a global professor account (org_id NULL)
SELECT a.id, a.status AS account_status, om.status AS membership_status
FROM org_memberships om
JOIN accounts a ON a.id = om.professor_id AND a.org_id IS NULL AND a.kind = 'professor'
WHERE om.org_id = @org_id AND om.professor_id = @professor_id;

-- Bounded lookup of active professors in the org for co-supervisor selection.
-- name: SearchOrgActiveProfessors :many
-- scope-exempt: org_memberships is filtered by org_id; professor_id is a global professor account (org_id NULL)
SELECT a.id, a.display_name, a.email
FROM org_memberships om
JOIN accounts a ON a.id = om.professor_id AND a.org_id IS NULL
WHERE om.org_id = @org_id
  AND om.status = 'active'
  AND a.kind = 'professor'
  AND a.status = 'active'
  AND (sqlc.narg(pattern)::text IS NULL
       OR lower(a.display_name) LIKE sqlc.narg(pattern)::text
       OR lower(a.email) LIKE sqlc.narg(pattern)::text)
ORDER BY lower(a.display_name), a.id
LIMIT @lim;

-- name: GetOrgStudentAccountForPhd :one
SELECT id, status FROM accounts
WHERE id = @id AND org_id = @org_id AND kind = 'student' AND email NOT LIKE ('former-%' || chr(64) || 'deleted.invalid');

-- Bounded lookup of active students in the org for PhD record creation.
-- name: SearchOrgActiveStudentsForPhd :many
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

-- Student reads: only PhD records where caller is student_id in their org.
-- name: ListMyPhdRecords :many
-- scope-exempt: phd_records is filtered by org_id; supervisor_id is a global professor account (org_id NULL)
SELECT p.*,
       sup.display_name AS supervisor_name,
       st.display_name AS student_name,
       st.email AS student_email,
       st.status AS student_status,
       sp.institutional_id AS student_institutional_id,
       o.archived_at AS org_archived_at,
       coalesce(om.status, '')::text AS membership_status,
       sup.status AS supervisor_status
FROM phd_records p
JOIN orgs o ON o.id = p.org_id
JOIN accounts sup ON sup.id = p.supervisor_id
JOIN accounts st ON st.id = p.student_id AND st.org_id = p.org_id
LEFT JOIN student_profiles sp ON sp.account_id = st.id AND sp.org_id = st.org_id
LEFT JOIN org_memberships om ON om.org_id = p.org_id AND om.professor_id = p.supervisor_id
WHERE p.org_id = @org_id AND p.student_id = @student_id
  AND (sqlc.narg(before_id)::uuid IS NULL OR (p.created_at, p.id) < (sqlc.narg(before_at)::timestamptz, sqlc.narg(before_id)::uuid))
ORDER BY p.created_at DESC, p.id DESC
LIMIT @lim;

-- name: GetMyPhdRecord :one
-- scope-exempt: phd_records is filtered by org_id; supervisor_id is a global professor account (org_id NULL)
SELECT p.*,
       sup.display_name AS supervisor_name,
       st.display_name AS student_name,
       st.email AS student_email,
       st.status AS student_status,
       sp.institutional_id AS student_institutional_id,
       o.archived_at AS org_archived_at,
       coalesce(om.status, '')::text AS membership_status,
       sup.status AS supervisor_status
FROM phd_records p
JOIN orgs o ON o.id = p.org_id
JOIN accounts sup ON sup.id = p.supervisor_id
JOIN accounts st ON st.id = p.student_id AND st.org_id = p.org_id
LEFT JOIN student_profiles sp ON sp.account_id = st.id AND sp.org_id = st.org_id
LEFT JOIN org_memberships om ON om.org_id = p.org_id AND om.professor_id = p.supervisor_id
WHERE p.id = @id AND p.org_id = @org_id AND p.student_id = @student_id;

-- name: GetMyPhdRecordForUpdate :one
-- scope-exempt: phd_records is filtered by org_id; supervisor_id is a global professor account (org_id NULL)
SELECT p.id, p.org_id, p.supervisor_id, p.student_id, p.title, p.state,
       o.archived_at AS org_archived_at,
       coalesce(om.status, '')::text AS membership_status,
       sup.status AS supervisor_status
FROM phd_records p
JOIN orgs o ON o.id = p.org_id
JOIN accounts sup ON sup.id = p.supervisor_id
LEFT JOIN org_memberships om ON om.org_id = p.org_id AND om.professor_id = p.supervisor_id
WHERE p.id = @id AND p.org_id = @org_id AND p.student_id = @student_id
FOR NO KEY UPDATE OF p;

-- Comments (newest first; keyset on created_at, id).
-- name: ListPhdComments :many
-- scope-exempt: phd_comments is filtered by org_id; author_id may be a global professor account (org_id NULL)
SELECT c.id, c.org_id, c.phd_id, c.author_id, c.target_kind, c.target_id, c.body_md, c.created_at,
       a.display_name AS author_name, a.kind AS author_kind
FROM phd_comments c
JOIN accounts a ON a.id = c.author_id
WHERE c.phd_id = @phd_id AND c.org_id = @org_id
  AND (sqlc.narg(before_id)::uuid IS NULL OR (c.created_at, c.id) < (sqlc.narg(before_at)::timestamptz, sqlc.narg(before_id)::uuid))
ORDER BY c.created_at DESC, c.id DESC
LIMIT @lim;

-- name: CreatePhdComment :one
INSERT INTO phd_comments (id, org_id, phd_id, author_id, target_kind, target_id, body_md)
VALUES (@id, @org_id, @phd_id, @author_id, @target_kind, sqlc.narg(target_id), @body_md)
RETURNING *;

-- name: ListActivePhdCosupervisorIDs :many
-- scope-exempt: phd_cosupervisors is filtered by org_id; professor_id is a global professor account (org_id NULL)
SELECT pc.professor_id
FROM phd_cosupervisors pc
JOIN org_memberships om ON om.org_id = pc.org_id AND om.professor_id = pc.professor_id AND om.status = 'active'
JOIN accounts a ON a.id = pc.professor_id AND a.org_id IS NULL AND a.status = 'active'
WHERE pc.phd_id = @phd_id AND pc.org_id = @org_id
ORDER BY pc.professor_id;

-- Thesis stages (ordered by position, id; capped at 100 per PhD record).
-- name: ListPhdStages :many
SELECT *
FROM phd_stages
WHERE phd_id = @phd_id AND org_id = @org_id
ORDER BY position, id
LIMIT @lim;

-- name: CountPhdStages :one
SELECT count(*)::integer FROM phd_stages
WHERE phd_id = @phd_id AND org_id = @org_id;

-- name: CreatePhdStage :one
INSERT INTO phd_stages (id, org_id, phd_id, title, description_md, due_on, position, status, completed_at, created_by)
VALUES (@id, @org_id, @phd_id, @title, @description_md, sqlc.narg(due_on), @position, 'todo', NULL, @created_by)
RETURNING *;

-- name: GetPhdStageForUpdate :one
SELECT * FROM phd_stages
WHERE id = @id AND phd_id = @phd_id AND org_id = @org_id
FOR NO KEY UPDATE;

-- name: UpdatePhdStage :one
UPDATE phd_stages
SET title = @title,
    description_md = @description_md,
    due_on = sqlc.narg(due_on),
    status = @status,
    completed_at = sqlc.narg(completed_at),
    updated_at = now()
WHERE id = @id AND phd_id = @phd_id AND org_id = @org_id
RETURNING *;

-- name: PhdStageIDs :many
SELECT id FROM phd_stages
WHERE phd_id = @phd_id AND org_id = @org_id
ORDER BY position, id;

-- name: ReorderPhdStages :execrows
UPDATE phd_stages s SET position = o.ord - 1, updated_at = now()
FROM unnest(@ids::uuid[]) WITH ORDINALITY AS o (id, ord)
WHERE s.id = o.id AND s.phd_id = @phd_id AND s.org_id = @org_id AND s.position <> o.ord - 1;

-- name: DeletePhdStage :one
DELETE FROM phd_stages
WHERE id = @id AND phd_id = @phd_id AND org_id = @org_id
RETURNING position;

-- name: ClosePhdStageGap :exec
UPDATE phd_stages SET position = position - 1
WHERE phd_id = @phd_id AND org_id = @org_id AND position > @position;

-- Yearly progress reports (M13-T03a; newest academic year first, capped at 20 per PhD record).
-- name: ListPhdYearlyReports :many
-- scope-exempt: phd_yearly_reports is filtered by org_id; reviewed_by is a global professor account (org_id NULL)
SELECT r.id, r.org_id, r.phd_id, r.year_label, r.summary_md, r.state, r.reviewer_note_md,
       r.reviewed_at, r.reviewed_by, coalesce(rv.display_name, '')::text AS reviewer_name,
       r.created_at, r.updated_at
FROM phd_yearly_reports r
LEFT JOIN accounts rv ON rv.id = r.reviewed_by
WHERE r.phd_id = @phd_id AND r.org_id = @org_id
ORDER BY r.year_label DESC, r.id DESC
LIMIT @lim;

-- name: CountPhdYearlyReports :one
SELECT count(*)::integer FROM phd_yearly_reports
WHERE phd_id = @phd_id AND org_id = @org_id;

-- name: CreatePhdYearlyReport :one
INSERT INTO phd_yearly_reports (id, org_id, phd_id, year_label, summary_md)
VALUES (@id, @org_id, @phd_id, @year_label, @summary_md)
ON CONFLICT (phd_id, year_label) DO NOTHING
RETURNING *;

-- name: GetPhdYearlyReportForUpdate :one
SELECT * FROM phd_yearly_reports
WHERE id = @id AND phd_id = @phd_id AND org_id = @org_id
FOR NO KEY UPDATE;

-- name: GetPhdYearlyReportState :one
SELECT state FROM phd_yearly_reports
WHERE id = @id AND phd_id = @phd_id AND org_id = @org_id;

-- name: PhdYearlyReportExists :one
SELECT EXISTS (
  SELECT 1 FROM phd_yearly_reports
  WHERE id = @id AND phd_id = @phd_id AND org_id = @org_id
)::boolean;

-- name: UpdatePhdYearlyReportSummary :one
UPDATE phd_yearly_reports
SET summary_md = @summary_md, updated_at = now()
WHERE id = @id AND phd_id = @phd_id AND org_id = @org_id AND state = 'submitted'
RETURNING *;

-- name: TouchPhdYearlyReport :exec
UPDATE phd_yearly_reports SET updated_at = now()
WHERE id = @id AND phd_id = @phd_id AND org_id = @org_id;

-- name: ReviewPhdYearlyReport :one
UPDATE phd_yearly_reports
SET state = 'reviewed',
    reviewer_note_md = @reviewer_note_md,
    reviewed_at = @reviewed_at,
    reviewed_by = @reviewed_by,
    updated_at = now()
WHERE id = @id AND phd_id = @phd_id AND org_id = @org_id
RETURNING *;

-- name: AddPhdYearlyReportFile :exec
INSERT INTO phd_yearly_report_files (report_id, file_id, org_id, phd_id, position)
VALUES (@report_id, @file_id, @org_id, @phd_id, @position);

-- name: DeletePhdYearlyReportFiles :exec
DELETE FROM phd_yearly_report_files
WHERE report_id = @report_id AND phd_id = @phd_id AND org_id = @org_id;

-- name: ListPhdYearlyReportFilesBatch :many
SELECT rf.report_id, f.id, f.name, f.mime, f.size
FROM phd_yearly_report_files rf
JOIN files f ON f.id = rf.file_id AND f.org_id = rf.org_id
WHERE rf.org_id = @org_id AND rf.report_id = ANY(@report_ids::uuid[])
ORDER BY rf.report_id, rf.position ASC, f.id ASC;

-- name: GetPhdYearlyReportFile :one
SELECT f.*
FROM phd_yearly_report_files rf
JOIN files f ON f.id = rf.file_id AND f.org_id = rf.org_id
WHERE rf.phd_id = @phd_id AND rf.org_id = @org_id AND rf.file_id = @file_id
LIMIT 1;

-- Publications and conferences (M13-T04a; newest year first, capped at 100 per PhD record).
-- name: ListPhdDeliverables :many
SELECT * FROM phd_deliverables
WHERE phd_id = @phd_id AND org_id = @org_id
ORDER BY year DESC NULLS FIRST, created_at DESC, id DESC
LIMIT @lim;

-- name: CountPhdDeliverables :one
SELECT count(*)::integer FROM phd_deliverables
WHERE phd_id = @phd_id AND org_id = @org_id;

-- name: CreatePhdDeliverable :one
INSERT INTO phd_deliverables (id, org_id, phd_id, kind, title, venue, year, status, doi_or_url, authors_text, notes_md, created_by_role)
VALUES (@id, @org_id, @phd_id, @kind, @title, @venue, sqlc.narg(year), @status, @doi_or_url, @authors_text, @notes_md, @created_by_role)
RETURNING *;

-- name: GetPhdDeliverableForUpdate :one
SELECT * FROM phd_deliverables
WHERE id = @id AND phd_id = @phd_id AND org_id = @org_id
FOR NO KEY UPDATE;

-- name: PhdDeliverableExists :one
SELECT EXISTS (
  SELECT 1 FROM phd_deliverables
  WHERE id = @id AND phd_id = @phd_id AND org_id = @org_id
)::boolean;

-- name: UpdatePhdDeliverable :one
UPDATE phd_deliverables
SET kind = @kind,
    title = @title,
    venue = @venue,
    year = sqlc.narg(year),
    status = @status,
    doi_or_url = @doi_or_url,
    authors_text = @authors_text,
    notes_md = @notes_md,
    updated_at = now()
WHERE id = @id AND phd_id = @phd_id AND org_id = @org_id
RETURNING *;

-- name: DeletePhdDeliverable :execrows
DELETE FROM phd_deliverables
WHERE id = @id AND phd_id = @phd_id AND org_id = @org_id AND created_by_role = @created_by_role;
