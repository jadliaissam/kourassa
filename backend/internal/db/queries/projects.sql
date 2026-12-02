-- Projects and internships (M12-T01a): org-scoped, supervisor-owned, and
-- student-linked. Spec: docs/specs/projects.md.

-- name: CreateProject :one
INSERT INTO projects (id, org_id, supervisor_id, semester_id, title, kind, state, description_md, company_name, external_supervisor, starts_on, ends_on)
VALUES (@id, @org_id, @supervisor_id, sqlc.narg(semester_id), @title, @kind, 'active', @description_md, @company_name, @external_supervisor, sqlc.narg(starts_on), sqlc.narg(ends_on))
RETURNING *;

-- name: GetProject :one
-- scope-exempt: projects is filtered by org_id; supervisor_id is a global professor account (org_id NULL)
SELECT p.*, s.label AS semester_label, app_name(sup.display_name, sup.display_name_ar) AS supervisor_name, o.archived_at AS org_archived_at,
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
SELECT p.*, s.label AS semester_label, app_name(sup.display_name, sup.display_name_ar) AS supervisor_name, o.archived_at AS org_archived_at,
       coalesce(om.status, '')::text AS membership_status, sup.status AS supervisor_status
FROM projects p
JOIN orgs o ON o.id = p.org_id
JOIN accounts sup ON sup.id = p.supervisor_id
LEFT JOIN org_memberships om ON om.org_id = p.org_id AND om.professor_id = p.supervisor_id
LEFT JOIN semesters s ON s.id = p.semester_id AND s.org_id = p.org_id
WHERE p.org_id = @org_id AND p.supervisor_id = @supervisor_id
  AND (sqlc.narg(state)::text IS NULL OR p.state = sqlc.narg(state)::text)
  AND (sqlc.narg(kind)::text IS NULL OR p.kind = sqlc.narg(kind)::text)
  -- Search (PX-T05s): a lowercased, escaped LIKE pattern on the title or a
  -- linked student's name; NULL means no search.
  AND (sqlc.narg(pattern)::text IS NULL
       OR lower(p.title) LIKE sqlc.narg(pattern)::text
       OR EXISTS (SELECT 1 FROM project_students qs
                  JOIN accounts qa ON qa.id = qs.account_id AND qa.org_id = qs.org_id
                  WHERE qs.project_id = p.id AND qs.org_id = p.org_id
                    AND (lower(qa.display_name) LIKE sqlc.narg(pattern)::text OR lower(qa.display_name_ar) LIKE sqlc.narg(pattern)::text)))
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
SELECT ps.project_id, ps.account_id, app_name(a.display_name, a.display_name_ar) AS display_name, a.email, a.status, sp.institutional_id, ps.created_at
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
SELECT a.id, app_name(a.display_name, a.display_name_ar) AS display_name, coalesce(app_alt_name(a.display_name, a.display_name_ar), '')::text AS alt_name, a.email, sp.institutional_id
FROM accounts a
LEFT JOIN student_profiles sp ON sp.account_id = a.id AND sp.org_id = a.org_id
WHERE a.org_id = @org_id
  AND a.kind = 'student'
  AND a.status = 'active'
  AND a.email NOT LIKE ('former-%' || chr(64) || 'deleted.invalid')
  AND (sqlc.narg(pattern)::text IS NULL
       OR (lower(a.display_name) LIKE sqlc.narg(pattern)::text OR lower(a.display_name_ar) LIKE sqlc.narg(pattern)::text)
       OR lower(a.email) LIKE sqlc.narg(pattern)::text
       OR lower(sp.institutional_id) LIKE sqlc.narg(pattern)::text)
ORDER BY lower(a.display_name), a.id
LIMIT @lim;

-- The Arabic interface's order (docs/plans/NAMES.md decision 6): the shown
-- name, which in Arabic is coalesce(display_name_ar, display_name), the
-- expression of accounts_org_active_students_ar_idx (00158). SearchOrgActiveStudents
-- keeps the French order on accounts_org_active_students_idx (00139): there
-- the shown name is display_name.
-- name: SearchOrgActiveStudentsAr :many
SELECT a.id, app_name(a.display_name, a.display_name_ar) AS display_name, coalesce(app_alt_name(a.display_name, a.display_name_ar), '')::text AS alt_name, a.email, sp.institutional_id
FROM accounts a
LEFT JOIN student_profiles sp ON sp.account_id = a.id AND sp.org_id = a.org_id
WHERE a.org_id = @org_id
  AND a.kind = 'student'
  AND a.status = 'active'
  AND a.email NOT LIKE ('former-%' || chr(64) || 'deleted.invalid')
  AND (sqlc.narg(pattern)::text IS NULL
       OR (lower(a.display_name) LIKE sqlc.narg(pattern)::text OR lower(a.display_name_ar) LIKE sqlc.narg(pattern)::text)
       OR lower(a.email) LIKE sqlc.narg(pattern)::text
       OR lower(sp.institutional_id) LIKE sqlc.narg(pattern)::text)
ORDER BY lower(coalesce(a.display_name_ar, a.display_name)), a.id
LIMIT @lim;

-- Student reads: only projects linked to the caller in their org.
-- name: ListMyProjects :many
-- scope-exempt: projects and project_students are filtered by org_id; supervisor_id is a global professor account (org_id NULL)
SELECT p.*, s.label AS semester_label, app_name(sup.display_name, sup.display_name_ar) AS supervisor_name, o.archived_at AS org_archived_at,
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
SELECT p.*, s.label AS semester_label, app_name(sup.display_name, sup.display_name_ar) AS supervisor_name, o.archived_at AS org_archived_at,
       coalesce(om.status, '')::text AS membership_status, sup.status AS supervisor_status
FROM project_students ps
JOIN projects p ON p.id = ps.project_id AND p.org_id = ps.org_id
JOIN orgs o ON o.id = p.org_id
JOIN accounts sup ON sup.id = p.supervisor_id
LEFT JOIN org_memberships om ON om.org_id = p.org_id AND om.professor_id = p.supervisor_id
LEFT JOIN semesters s ON s.id = p.semester_id AND s.org_id = p.org_id
WHERE ps.project_id = @project_id AND ps.org_id = @org_id AND ps.account_id = @account_id;

-- Milestones (M12-T02a).

-- name: GetMyProjectForUpdate :one
-- scope-exempt: projects and project_students are filtered by org_id; supervisor_id is a global professor account (org_id NULL)
SELECT p.id, p.org_id, p.supervisor_id, p.title, p.state, o.archived_at AS org_archived_at,
       coalesce(om.status, '')::text AS membership_status, sup.status AS supervisor_status
FROM project_students ps
JOIN projects p ON p.id = ps.project_id AND p.org_id = ps.org_id
JOIN orgs o ON o.id = p.org_id
JOIN accounts sup ON sup.id = p.supervisor_id
LEFT JOIN org_memberships om ON om.org_id = p.org_id AND om.professor_id = p.supervisor_id
WHERE ps.project_id = @project_id AND ps.org_id = @org_id AND ps.account_id = @account_id
FOR NO KEY UPDATE OF p;

-- name: TouchProjectUpdatedInOrg :exec
UPDATE projects SET updated_at = now()
WHERE id = @id AND org_id = @org_id;

-- name: ListProjectMilestones :many
SELECT id, org_id, project_id, title, description_md, due_at, position, status, completed_at, created_by, created_at, updated_at
FROM project_milestones
WHERE project_id = @project_id AND org_id = @org_id
ORDER BY position, id
LIMIT @lim;

-- name: CountProjectMilestones :one
SELECT count(*)::integer FROM project_milestones
WHERE project_id = @project_id AND org_id = @org_id;

-- name: CreateProjectMilestone :one
INSERT INTO project_milestones (id, org_id, project_id, title, description_md, due_at, position, status, completed_at, created_by)
VALUES (@id, @org_id, @project_id, @title, @description_md, sqlc.narg(due_at), @position, 'todo', NULL, @created_by)
RETURNING *;

-- name: GetProjectMilestoneForUpdate :one
SELECT * FROM project_milestones
WHERE id = @id AND project_id = @project_id AND org_id = @org_id
FOR NO KEY UPDATE;

-- name: UpdateProjectMilestone :one
UPDATE project_milestones
SET title = @title,
    description_md = @description_md,
    due_at = sqlc.narg(due_at),
    status = @status,
    completed_at = sqlc.narg(completed_at),
    updated_at = now()
WHERE id = @id AND project_id = @project_id AND org_id = @org_id
RETURNING *;

-- name: UpdateProjectMilestoneStatus :one
UPDATE project_milestones
SET status = @status,
    completed_at = sqlc.narg(completed_at),
    updated_at = now()
WHERE id = @id AND project_id = @project_id AND org_id = @org_id
RETURNING *;

-- name: ProjectMilestoneIDs :many
SELECT id FROM project_milestones
WHERE project_id = @project_id AND org_id = @org_id
ORDER BY position, id;

-- name: ReorderProjectMilestones :execrows
UPDATE project_milestones m SET position = o.ord - 1, updated_at = now()
FROM unnest(@ids::uuid[]) WITH ORDINALITY AS o (id, ord)
WHERE m.id = o.id AND m.project_id = @project_id AND m.org_id = @org_id AND m.position <> o.ord - 1;

-- name: DeleteProjectMilestone :one
DELETE FROM project_milestones
WHERE id = @id AND project_id = @project_id AND org_id = @org_id
RETURNING position;

-- name: CloseProjectMilestoneGap :exec
UPDATE project_milestones SET position = position - 1
WHERE project_id = @project_id AND org_id = @org_id AND position > @position;

-- name: ListActiveProjectStudentIDs :many
SELECT ps.account_id
FROM project_students ps
JOIN accounts a ON a.id = ps.account_id AND a.org_id = ps.org_id
WHERE ps.project_id = @project_id AND ps.org_id = @org_id AND a.org_id = @org_id AND a.status = 'active'
ORDER BY ps.account_id;

-- Meetings (M12-T03a).

-- name: ListProjectMeetings :many
SELECT id, org_id, project_id, title, scheduled_at, location, agenda_md, minutes_md, state, created_by, created_at, updated_at
FROM project_meetings
WHERE project_id = @project_id AND org_id = @org_id
ORDER BY scheduled_at DESC, id DESC
LIMIT @lim;

-- name: CountProjectMeetings :one
SELECT count(*)::integer FROM project_meetings
WHERE project_id = @project_id AND org_id = @org_id;

-- name: CreateProjectMeeting :one
INSERT INTO project_meetings (id, org_id, project_id, title, scheduled_at, location, agenda_md, minutes_md, state, created_by)
VALUES (@id, @org_id, @project_id, @title, @scheduled_at, @location, @agenda_md, '', 'scheduled', @created_by)
RETURNING *;

-- name: GetProjectMeetingForUpdate :one
SELECT * FROM project_meetings
WHERE id = @id AND project_id = @project_id AND org_id = @org_id
FOR NO KEY UPDATE;

-- name: UpdateProjectMeeting :one
UPDATE project_meetings
SET title = @title,
    scheduled_at = @scheduled_at,
    location = @location,
    agenda_md = @agenda_md,
    minutes_md = @minutes_md,
    state = @state,
    updated_at = now()
WHERE id = @id AND project_id = @project_id AND org_id = @org_id
RETURNING *;

-- name: DeleteProjectMeeting :execrows
DELETE FROM project_meetings
WHERE id = @id AND project_id = @project_id AND org_id = @org_id;

-- Versioned reports (M12-T04a).

-- name: GetProjectReportStats :one
SELECT count(*)::integer AS count, coalesce(max(rev), 0)::integer AS max_rev
FROM project_reports
WHERE project_id = @project_id AND org_id = @org_id;

-- name: CreateProjectReport :one
INSERT INTO project_reports (id, org_id, project_id, rev, note_md, submitted_by)
VALUES (@id, @org_id, @project_id, @rev, @note_md, @submitted_by)
RETURNING *;

-- name: AddProjectReportFile :exec
INSERT INTO project_report_files (report_id, file_id, org_id, project_id, position)
VALUES (@report_id, @file_id, @org_id, @project_id, @position);

-- name: ListProjectReports :many
-- scope-exempt: project_reports is filtered by org_id; submitted_by is an account in org_id (or org tombstone)
SELECT r.id, r.org_id, r.project_id, r.rev, r.note_md, r.submitted_by, app_name(a.display_name, a.display_name_ar) AS submitted_by_name, r.created_at
FROM project_reports r
JOIN accounts a ON a.id = r.submitted_by
WHERE r.project_id = @project_id AND r.org_id = @org_id
ORDER BY r.rev DESC
LIMIT @lim;

-- name: ListProjectReportFilesBatch :many
SELECT prf.report_id, f.id, f.name, f.mime, f.size
FROM project_report_files prf
JOIN files f ON f.id = prf.file_id AND f.org_id = prf.org_id
WHERE prf.org_id = @org_id AND prf.report_id = ANY(@report_ids::uuid[])
ORDER BY prf.report_id, prf.position ASC, f.id ASC;

-- name: GetProjectReportFile :one
SELECT f.*
FROM project_report_files prf
JOIN files f ON f.id = prf.file_id AND f.org_id = prf.org_id
WHERE prf.project_id = @project_id AND prf.org_id = @org_id AND prf.file_id = @file_id
LIMIT 1;

-- Report feedback (M12-T05a).

-- name: GetProjectReportForFeedback :one
SELECT id, org_id, project_id, rev
FROM project_reports
WHERE id = @id AND project_id = @project_id AND org_id = @org_id;

-- name: CountProjectReportFeedback :one
SELECT count(*)::integer
FROM project_report_feedback
WHERE report_id = @report_id AND project_id = @project_id AND org_id = @org_id;

-- name: CreateProjectReportFeedback :one
INSERT INTO project_report_feedback (id, org_id, project_id, report_id, author_id, status, comment_md)
VALUES (@id, @org_id, @project_id, @report_id, @author_id, @status, @comment_md)
RETURNING *;

-- name: ListProjectReportFeedbackBatch :many
-- scope-exempt: project_report_feedback is filtered by org_id; author_id is a global professor account (org_id NULL)
SELECT f.id, f.report_id, f.status, f.comment_md, app_name(a.display_name, a.display_name_ar) AS author_name, f.created_at
FROM project_report_feedback f
JOIN accounts a ON a.id = f.author_id
WHERE f.org_id = @org_id AND f.report_id = ANY(@report_ids::uuid[])
ORDER BY f.report_id, f.created_at DESC, f.id DESC;

-- Project messaging (M12-T06a).

-- name: EnsureProjectChatChannel :exec
INSERT INTO chat_channels (id, org_id, project_id, kind)
VALUES (@id, @org_id, @project_id, 'project')
ON CONFLICT (project_id) WHERE kind = 'project' DO NOTHING;

-- name: GetProjectChatChannel :one
SELECT ch.id, ch.last_message_id, r.last_read_id,
       (SELECT count(*) FROM (
          SELECT 1 FROM chat_messages um
          WHERE um.channel_id = ch.id AND um.org_id = @org_id AND um.deleted_at IS NULL AND um.sender_id <> @account_id
            AND um.id > coalesce(r.last_read_id, '00000000-0000-0000-0000-000000000000'::uuid)
          LIMIT 100
        ) x)::int AS unread
FROM chat_channels ch
LEFT JOIN chat_reads r ON r.channel_id = ch.id AND r.account_id = @account_id AND r.org_id = @org_id
WHERE ch.project_id = @project_id AND ch.org_id = @org_id AND ch.kind = 'project';

-- List attention (PX-T05s): one row per project of a list page (at most 50
-- ids that the caller's scoped list query returned, so the projects table is
-- not read again; every part is still filtered by org_id), each part read on
-- its per-project index. Reads only: no chat channel is created and no read
-- mark moves. The rules are the overviews' (docs/specs/projects.md).
-- name: ListProjectAttentionBatch :many
SELECT p.id::uuid AS project_id,
       (SELECT count(*) FROM project_milestones om
         WHERE om.project_id = p.id AND om.org_id = @org_id AND om.status <> 'done' AND om.due_at < @now::timestamptz)::integer AS overdue_milestones,
       (SELECT m.due_at FROM project_milestones m
         WHERE m.project_id = p.id AND m.org_id = @org_id AND m.status <> 'done' AND m.due_at >= @now::timestamptz
         ORDER BY m.due_at
         LIMIT 1) AS next_due_at,
       (SELECT count(*) FROM project_meetings pm
         WHERE pm.project_id = p.id AND pm.org_id = @org_id AND pm.state = 'scheduled' AND pm.scheduled_at <= @now::timestamptz)::integer AS past_scheduled_meetings,
       (SELECT min(mt.scheduled_at) FROM project_meetings mt
         WHERE mt.project_id = p.id AND mt.org_id = @org_id AND mt.state = 'scheduled' AND mt.scheduled_at > @now::timestamptz) AS next_meeting_at,
       (lr.id IS NOT NULL)::boolean AS has_report,
       coalesce((SELECT true FROM project_report_feedback af
                 WHERE af.report_id = lr.id AND af.org_id = @org_id
                 LIMIT 1), false)::boolean AS latest_has_feedback,
       -- The latest verdict (a comment is not one) on the latest version asks for a revision.
       coalesce((SELECT f.status FROM project_report_feedback f
         WHERE f.report_id = lr.id AND f.org_id = @org_id AND f.status <> 'commented'
         ORDER BY f.created_at DESC, f.id DESC
         LIMIT 1) = 'needs_revision', false)::boolean AS revision_requested,
       -- As GetProjectChatChannel counts it; no channel yet: 0.
       (SELECT count(*) FROM (
          SELECT 1 FROM chat_messages um
          WHERE um.channel_id = chn.id AND um.org_id = @org_id AND um.deleted_at IS NULL AND um.sender_id <> @account_id
            AND um.id > coalesce(chn.last_read_id, '00000000-0000-0000-0000-000000000000'::uuid)
          LIMIT 100
        ) x)::integer AS unread
FROM unnest(@project_ids::uuid[]) AS p (id)
LEFT JOIN LATERAL (
  SELECT r.id FROM project_reports r
  WHERE r.project_id = p.id AND r.org_id = @org_id
  ORDER BY r.rev DESC
  LIMIT 1
) lr ON true
LEFT JOIN LATERAL (
  SELECT ch.id, cr.last_read_id FROM chat_channels ch
  LEFT JOIN chat_reads cr ON cr.channel_id = ch.id AND cr.account_id = @account_id AND cr.org_id = @org_id
  WHERE ch.project_id = p.id AND ch.org_id = @org_id AND ch.kind = 'project'
  LIMIT 1
) chn ON true;
