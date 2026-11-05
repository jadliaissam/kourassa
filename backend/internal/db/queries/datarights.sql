-- Student data export (M1-T23a): the student's own data in their org. Every
-- query carries the org and the account; lists are bounded (the caller asks
-- for one row more to tell a cut list).

-- name: ExportAccount :one
SELECT a.email, a.email_verified_at, a.display_name, a.locale, a.theme, a.phone, a.photo_file_id, a.created_at, a.last_seen_at,
       o.name AS org_name, o.timezone AS org_timezone,
       p.institutional_id, p.institutional_id_confirmed_at, p.institutional_email, p.institutional_email_verified_at
FROM accounts a
JOIN orgs o ON o.id = a.org_id
LEFT JOIN student_profiles p ON p.account_id = a.id AND p.org_id = a.org_id
WHERE a.id = @account_id AND a.org_id = @org_id AND a.kind = 'student';

-- name: ExportClasses :many
SELECT c.title, prof.display_name AS professor_name, m.status, m.joined_at,
       coalesce((SELECT string_agg(g.name, ', ' ORDER BY g.kind, g.name)
                 FROM member_groups mg JOIN class_groups g ON g.id = mg.group_id AND g.org_id = mg.org_id
                 WHERE mg.member_id = m.id AND mg.org_id = m.org_id), '')::text AS groups
FROM class_members m
JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id
-- Not an org filter: a professor's account is global (org_id NULL).
JOIN accounts prof ON prof.id = c.owner_id AND prof.org_id IS NULL
WHERE m.org_id = @org_id AND m.account_id = @account_id
ORDER BY m.joined_at, m.id
LIMIT @lim;

-- name: ExportAttendance :many
SELECT c.title AS class_title, s.opened_at, coalesce(g.name, '')::text AS group_name, r.status, r.checked_in_at, r.source,
       r.correction_reason, coalesce(host(r.check_in_ip), '')::text AS check_in_ip, r.check_in_user_agent
FROM attendance_records r
JOIN class_members m ON m.id = r.member_id AND m.org_id = r.org_id
JOIN attendance_sessions s ON s.id = r.session_id AND s.org_id = r.org_id
JOIN classes c ON c.id = r.class_id AND c.org_id = r.org_id
LEFT JOIN class_groups g ON g.id = s.group_id AND g.org_id = s.org_id
WHERE r.org_id = @org_id AND m.account_id = @account_id
ORDER BY s.opened_at, s.id
LIMIT @lim;

-- name: ExportJustifications :many
SELECT c.title AS class_title, s.opened_at, j.note, f.name AS file_name, j.status, j.created_at, j.decided_at, j.decision_note
FROM absence_justifications j
JOIN class_members m ON m.id = j.member_id AND m.org_id = j.org_id
JOIN attendance_sessions s ON s.id = j.session_id AND s.org_id = j.org_id
JOIN classes c ON c.id = j.class_id AND c.org_id = j.org_id
LEFT JOIN files f ON f.id = j.file_id AND f.org_id = j.org_id
WHERE j.org_id = @org_id AND m.account_id = @account_id
ORDER BY j.created_at, j.id
LIMIT @lim;

-- Account deletion (M1-T23b).

-- The student asks: frozen for 7 days (no session; logging in cancels).
-- name: RequestStudentDeletion :one
UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now()
WHERE id = @id AND org_id = @org_id AND kind = 'student' AND status = 'active'
RETURNING deletion_requested_at;

-- A login during the 7 days cancels; after them (the purge starts a minute
-- later, and deletes the files first) it no longer can, and the login fails.
-- name: CancelStudentDeletion :execrows
UPDATE accounts SET status = 'active', deletion_requested_at = NULL
WHERE id = @id AND org_id = @org_id AND kind = 'student' AND status = 'pending_deletion'
  AND deletion_requested_at > now() - interval '7 days';

-- name: DueStudentDeletions :many
SELECT d.id::uuid AS id, d.org_id::uuid AS org_id
FROM app_due_student_deletions(@lim::integer) AS d (id, org_id);

-- The objects to remove from storage before the purge.
-- name: StudentFileKeys :many
SELECT object_key FROM files WHERE owner_id = @account_id AND org_id = @org_id;

-- name: PurgeStudent :one
SELECT coalesce(app_purge_student(@account_id::uuid), '00000000-0000-0000-0000-000000000000'::uuid)::uuid AS former;
