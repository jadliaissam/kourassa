-- The admin's professor directory (global accounts, org_id IS NULL).

-- Keyset on (lower(email), id). pattern: a LIKE pattern (escaped by the
-- caller) on email or name, NULL for all.
-- name: ListProfessors :many
SELECT id, email, app_name(display_name, display_name_ar) AS display_name, coalesce(app_alt_name(display_name, display_name_ar), '')::text AS alt_name, status, last_seen_at, created_at FROM accounts
WHERE org_id IS NULL AND kind = 'professor'
  AND (@status::text = 'all' OR status = @status::text)
  AND (sqlc.narg(pattern)::text IS NULL OR lower(email) LIKE sqlc.narg(pattern)::text OR (lower(display_name) LIKE sqlc.narg(pattern)::text OR lower(display_name_ar) LIKE sqlc.narg(pattern)::text))
  AND (sqlc.narg(after_id)::uuid IS NULL OR (lower(email), id) > (lower(sqlc.narg(after_email)::text), sqlc.narg(after_id)::uuid))
ORDER BY lower(email), id
LIMIT @lim;

-- name: GetProfessor :one
SELECT * FROM accounts WHERE id = @id AND org_id IS NULL AND kind = 'professor';

-- A change only: no row when the account already has that status or is
-- being deleted (the caller re-reads to tell which).
-- name: SetProfessorStatus :execrows
UPDATE accounts SET status = @status
WHERE id = @id AND org_id IS NULL AND kind = 'professor' AND status <> @status AND status <> 'pending_deletion';

-- name: ListProfessorOrgs :many
-- scope-exempt: the platform admin reads a professor's memberships across orgs (org_memberships admin clause)
SELECT o.id, o.name, o.slug, o.archived_at, m.status, m.created_at, o.timezone
FROM org_memberships m JOIN orgs o ON o.id = m.org_id
WHERE m.professor_id = @professor_id
ORDER BY lower(o.name), o.id
LIMIT 100;

-- name: ListOpenInvitesForEmail :many
-- scope-exempt: the platform admin reads invites across orgs (invites_admin_read, migration 00009)
SELECT i.id, i.org_id, o.name AS org_name, i.expires_at, i.created_at, o.timezone AS org_timezone
FROM invites i JOIN orgs o ON o.id = i.org_id
WHERE lower(i.email) = lower(@email) AND i.accepted_at IS NULL AND i.revoked_at IS NULL
ORDER BY i.created_at DESC
LIMIT 100;
