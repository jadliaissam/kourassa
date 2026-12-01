-- Absence justifications (M1-T21). Every query carries the org.

-- The student's own record in a session of the class (their membership is
-- the actor's): what may be justified.
-- name: OwnRecordForJustification :one
SELECT r.session_id, r.member_id, r.status, s.opened_at, s.status AS session_status, c.title AS class_title, c.owner_id,
       c.archived_at AS class_archived_at, o.archived_at AS org_archived_at,
       (CASE WHEN a.status <> 'active' THEN a.status WHEN om.status IS DISTINCT FROM 'active' THEN 'disabled' ELSE 'active' END)::text AS owner_status
FROM attendance_records r
JOIN class_members m ON m.id = r.member_id AND m.org_id = r.org_id
JOIN attendance_sessions s ON s.id = r.session_id AND s.org_id = r.org_id
JOIN classes c ON c.id = r.class_id AND c.org_id = r.org_id
JOIN orgs o ON o.id = r.org_id
-- Not an org filter: a professor's account is global (org_id NULL), readable from any scope.
JOIN accounts a ON a.id = c.owner_id AND a.org_id IS NULL
LEFT JOIN org_memberships om ON om.org_id = r.org_id AND om.professor_id = c.owner_id
WHERE r.session_id = @session_id AND r.class_id = @class_id AND r.org_id = @org_id
  AND m.account_id = @account_id AND m.status = 'active';

-- name: CreateJustification :one
INSERT INTO absence_justifications (id, org_id, class_id, session_id, member_id, file_id, note)
VALUES (@id, @org_id, @class_id, @session_id, @member_id, sqlc.narg(file_id), sqlc.narg(note))
RETURNING *;

-- The student's records in a class to justify or justified: absent and late
-- ones of closed or open sessions, with the latest justification (bounded).
-- A cancelled session's records count nowhere (H-T01s): not listed.
-- name: MyJustifiableRecords :many
SELECT r.session_id, s.opened_at, coalesce(g.name, '')::text AS group_name, r.status,
       coalesce(j.id, '00000000-0000-0000-0000-000000000000'::uuid) AS justification_id, coalesce(j.status, '')::text AS justification_status,
       j.decision_note, coalesce(j.created_at, 'epoch'::timestamptz) AS justified_at
FROM attendance_records r
JOIN class_members m ON m.id = r.member_id AND m.org_id = r.org_id
JOIN attendance_sessions s ON s.id = r.session_id AND s.org_id = r.org_id AND s.status <> 'cancelled'
LEFT JOIN class_groups g ON g.id = s.group_id AND g.org_id = s.org_id
LEFT JOIN LATERAL (
  SELECT * FROM absence_justifications x
  WHERE x.session_id = r.session_id AND x.member_id = r.member_id AND x.org_id = r.org_id
  ORDER BY x.created_at DESC LIMIT 1
) j ON true
WHERE r.class_id = @class_id AND r.org_id = @org_id AND m.account_id = @account_id
  AND (r.status IN ('absent', 'late') OR j.id IS NOT NULL)
ORDER BY s.opened_at DESC, s.id DESC
LIMIT 200;

-- The class's justifications for the professor (of a status, of a member),
-- newest first (bounded); none of a cancelled session (H-T01s).
-- name: ListJustifications :many
SELECT j.*, app_name(a.display_name, a.display_name_ar) AS display_name, s.opened_at, coalesce(g.name, '')::text AS group_name, r.status AS record_status,
       f.name AS file_name
FROM absence_justifications j
JOIN class_members m ON m.id = j.member_id AND m.org_id = j.org_id
JOIN accounts a ON a.id = m.account_id AND a.org_id = j.org_id
JOIN attendance_sessions s ON s.id = j.session_id AND s.org_id = j.org_id AND s.status <> 'cancelled'
JOIN attendance_records r ON r.session_id = j.session_id AND r.member_id = j.member_id AND r.org_id = j.org_id
LEFT JOIN class_groups g ON g.id = s.group_id AND g.org_id = s.org_id
LEFT JOIN files f ON f.id = j.file_id AND f.org_id = j.org_id
WHERE j.org_id = @org_id AND j.class_id = @class_id
  AND (sqlc.narg(status)::text IS NULL OR j.status = sqlc.narg(status)::text)
  AND (sqlc.narg(member_id)::uuid IS NULL OR j.member_id = sqlc.narg(member_id)::uuid)
  AND (sqlc.narg(session_id)::uuid IS NULL OR j.session_id = sqlc.narg(session_id)::uuid)
ORDER BY j.status <> 'pending', j.created_at DESC, j.id DESC
LIMIT 200;

-- name: GetJustificationForUpdate :one
SELECT j.*, a.email, a.locale, app_name(a.display_name, a.display_name_ar) AS display_name, a.id AS account_id, s.status AS session_status
FROM absence_justifications j
JOIN class_members m ON m.id = j.member_id AND m.org_id = j.org_id
JOIN accounts a ON a.id = m.account_id AND a.org_id = j.org_id
JOIN attendance_sessions s ON s.id = j.session_id AND s.org_id = j.org_id
WHERE j.id = @id AND j.class_id = @class_id AND j.org_id = @org_id
FOR UPDATE OF j;

-- name: DecideJustification :one
UPDATE absence_justifications SET status = @status, decided_by = @decided_by, decided_at = now(), decision_note = sqlc.narg(decision_note)
WHERE id = @id AND org_id = @org_id AND status = 'pending'
RETURNING *;

-- Whether a justification file may be read by the account: the student who
-- submitted it, or the professor who owns the class (M1-T21).
-- name: JustificationFileReader :one
SELECT EXISTS (
  SELECT 1 FROM absence_justifications j
  JOIN classes c ON c.id = j.class_id AND c.org_id = j.org_id
  WHERE j.file_id = @file_id AND j.org_id = @org_id AND c.owner_id = @account_id
)::boolean AS professor;
