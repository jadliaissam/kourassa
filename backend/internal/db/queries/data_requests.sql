-- Student data requests by staff (DR-T01s). Spec: docs/specs/data-rights.md
-- "Staff requests (DR-T01s)".

-- The professor's relation to a student in the org: an active member of a
-- class they own, a student of a project they supervise, or of a PhD record
-- they supervise. Each EXISTS starts from the student's own keys.
-- name: IsProfessorsStudent :one
SELECT (EXISTS (SELECT 1 FROM class_members m JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id
                WHERE m.account_id = @student_id AND m.org_id = @org_id AND m.status = 'active' AND c.org_id = @org_id AND c.owner_id = @professor_id)
     OR EXISTS (SELECT 1 FROM project_students ps JOIN projects p ON p.id = ps.project_id AND p.org_id = ps.org_id
                WHERE ps.org_id = @org_id AND ps.account_id = @student_id AND p.org_id = @org_id AND p.supervisor_id = @professor_id)
     OR EXISTS (SELECT 1 FROM phd_records r
                WHERE r.org_id = @org_id AND r.student_id = @student_id AND r.supervisor_id = @professor_id))::boolean AS mine;

-- A student account of the org, with what the requests and the admin's
-- actions need.
-- name: GetDataRightsStudent :one
SELECT a.id, a.email, a.display_name, a.locale, a.status, a.deletion_requested_at, a.deletion_source,
       o.name AS org_name, o.timezone AS org_timezone
FROM accounts a
JOIN orgs o ON o.id = a.org_id
WHERE a.id = @id AND a.org_id = @org_id AND a.kind = 'student';

-- name: CreateDataRequest :one
INSERT INTO student_data_requests (id, org_id, student_id, requested_by, kind, reason)
VALUES (@id, @org_id, @student_id, @requested_by, @kind, @reason)
RETURNING id, created_at;

-- One request, its student and its professor.
-- name: GetDataRequest :one
-- scope-exempt: student_data_requests is filtered by org_id; the joined accounts by primary key (the student's carries the org, the professor's is global)
SELECT r.id, r.org_id, r.student_id, r.requested_by, r.kind, r.reason, r.state, r.decision_note, r.decided_at, r.cancelled_at, r.created_at,
       s.display_name AS student_name, s.email AS student_email, s.status AS student_status,
       p.display_name AS requester_name, p.email AS requester_email
FROM student_data_requests r
JOIN accounts s ON s.id = r.student_id
JOIN accounts p ON p.id = r.requested_by
WHERE r.id = @id AND r.org_id = @org_id;

-- name: LockDataRequest :one
SELECT id, kind, state, requested_by, student_id FROM student_data_requests
WHERE id = @id AND org_id = @org_id
FOR UPDATE;

-- name: WithdrawDataRequest :execrows
UPDATE student_data_requests SET state = 'withdrawn', decided_at = now(), updated_at = now()
WHERE id = @id AND org_id = @org_id AND requested_by = @requested_by AND state = 'open';

-- name: RejectDataRequest :execrows
UPDATE student_data_requests SET state = 'rejected', decided_by = @decided_by, decision_note = sqlc.narg(note), decided_at = now(), updated_at = now()
WHERE id = @id AND org_id = @org_id AND state = 'open';

-- The admin did it: the student's open request of the kind (at most one).
-- name: ApproveDataRequests :many
UPDATE student_data_requests SET state = 'approved', decided_by = @decided_by, decided_at = now(), updated_at = now()
WHERE org_id = @org_id AND student_id = @student_id AND kind = @kind AND state = 'open'
RETURNING id, requested_by;

-- The admin cancelled the scheduled deletion: its approved requests.
-- name: CancelDeletionRequests :many
UPDATE student_data_requests SET state = 'cancelled', cancelled_at = now(), updated_at = now()
WHERE org_id = @org_id AND student_id = @student_id AND kind = 'deletion' AND state = 'approved'
RETURNING id, requested_by;

-- The professor's requests in the org, newest first (keyset).
-- name: ListProfessorDataRequests :many
-- scope-exempt: student_data_requests is filtered by org_id; the student's account is joined by primary key and org
SELECT r.id, r.student_id, r.kind, r.reason, r.state, r.decision_note, r.decided_at, r.cancelled_at, r.created_at,
       s.display_name AS student_name
FROM student_data_requests r
JOIN accounts s ON s.id = r.student_id
WHERE r.requested_by = @requested_by AND r.org_id = @org_id
  AND (sqlc.narg(before_id)::uuid IS NULL OR (r.created_at, r.id) < (sqlc.narg(before_at)::timestamptz, sqlc.narg(before_id)::uuid))
ORDER BY r.created_at DESC, r.id DESC
LIMIT @lim;

-- The professor's requests about one student (a handful).
-- name: ListProfessorStudentDataRequests :many
-- scope-exempt: student_data_requests is filtered by org_id; the student's account is joined by primary key
SELECT r.id, r.student_id, r.kind, r.reason, r.state, r.decision_note, r.decided_at, r.cancelled_at, r.created_at,
       s.display_name AS student_name
FROM student_data_requests r
JOIN accounts s ON s.id = r.student_id
WHERE r.student_id = @student_id AND r.org_id = @org_id AND r.requested_by = @requested_by
  AND (sqlc.narg(before_id)::uuid IS NULL OR (r.created_at, r.id) < (sqlc.narg(before_at)::timestamptz, sqlc.narg(before_id)::uuid))
ORDER BY r.created_at DESC, r.id DESC
LIMIT @lim;

-- The org's requests, newest first (keyset).
-- name: ListOrgDataRequests :many
-- scope-exempt: student_data_requests is filtered by org_id; the joined accounts by primary key (the professor's is global)
SELECT r.id, r.student_id, r.requested_by, r.kind, r.reason, r.state, r.decision_note, r.decided_at, r.cancelled_at, r.created_at,
       s.display_name AS student_name, s.email AS student_email, s.status AS student_status,
       p.display_name AS requester_name, p.email AS requester_email
FROM (
  -- The page first (the org's index, in order), then its two accounts.
  SELECT x.id, x.student_id, x.requested_by, x.kind, x.reason, x.state, x.decision_note, x.decided_at, x.cancelled_at, x.created_at
  FROM student_data_requests x
  -- created_at < 'infinity' (always true) names the org index's predicate: only this
  -- all-states list can use that index, so the one-state list (below) never
  -- scans it and filters (00153).
  WHERE x.org_id = @org_id AND x.created_at < 'infinity'::timestamptz
    AND (sqlc.narg(before_id)::uuid IS NULL OR (x.created_at, x.id) < (sqlc.narg(before_at)::timestamptz, sqlc.narg(before_id)::uuid))
  ORDER BY x.created_at DESC, x.id DESC
  LIMIT @lim
) r
JOIN accounts s ON s.id = r.student_id
JOIN accounts p ON p.id = r.requested_by
ORDER BY r.created_at DESC, r.id DESC;

-- The org's requests in one state, newest first (keyset).
-- name: ListOrgDataRequestsByState :many
-- scope-exempt: student_data_requests is filtered by org_id; the joined accounts by primary key (the professor's is global)
SELECT r.id, r.student_id, r.requested_by, r.kind, r.reason, r.state, r.decision_note, r.decided_at, r.cancelled_at, r.created_at,
       s.display_name AS student_name, s.email AS student_email, s.status AS student_status,
       p.display_name AS requester_name, p.email AS requester_email
FROM (
  -- The page first, in the (org, state) index's own order (state is one
  -- value, so this is newest first), then its two accounts.
  SELECT x.id, x.student_id, x.requested_by, x.kind, x.reason, x.state, x.decision_note, x.decided_at, x.cancelled_at, x.created_at
  FROM student_data_requests x
  WHERE x.org_id = @org_id AND x.state = @state
    AND (sqlc.narg(before_id)::uuid IS NULL OR (x.created_at, x.id) < (sqlc.narg(before_at)::timestamptz, sqlc.narg(before_id)::uuid))
  ORDER BY x.org_id, x.state, x.created_at DESC, x.id DESC
  LIMIT @lim
) r
JOIN accounts s ON s.id = r.student_id
JOIN accounts p ON p.id = r.requested_by
ORDER BY r.created_at DESC, r.id DESC;

-- A student's open requests (at most one per kind).
-- name: ListStudentOpenDataRequests :many
-- scope-exempt: student_data_requests is filtered by org_id; the joined accounts by primary key (the professor's is global)
SELECT r.id, r.student_id, r.requested_by, r.kind, r.reason, r.state, r.decision_note, r.decided_at, r.cancelled_at, r.created_at,
       s.display_name AS student_name, s.email AS student_email, s.status AS student_status,
       p.display_name AS requester_name, p.email AS requester_email
FROM student_data_requests r
JOIN accounts s ON s.id = r.student_id
JOIN accounts p ON p.id = r.requested_by
WHERE r.student_id = @student_id AND r.org_id = @org_id AND r.state = 'open'
ORDER BY r.created_at DESC, r.id DESC
LIMIT 10;

-- The admin's status changes (SECURITY DEFINER, 00152).
-- name: ScheduleStaffDeletion :one
SELECT app_schedule_staff_deletion(@org_id::uuid, @student_id::uuid)::jsonb AS result;

-- name: CancelStaffDeletion :one
SELECT app_cancel_staff_deletion(@org_id::uuid, @student_id::uuid)::text AS result;
