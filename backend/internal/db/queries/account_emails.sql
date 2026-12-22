-- Login emails (LE-T01s; migration 00175, docs/specs/auth.md "Login
-- emails"). account_emails has no RLS (like sessions): every query names the
-- account or the address it acts on.

-- name: ListAccountEmails :many
SELECT * FROM account_emails WHERE account_id = @account_id ORDER BY created_at, id;

-- name: GetAccountEmail :one
SELECT * FROM account_emails WHERE id = @id AND account_id = @account_id;

-- name: CountAccountEmails :one
SELECT count(*) FROM account_emails WHERE account_id = @account_id;

-- name: CreateAccountEmail :one
INSERT INTO account_emails (id, account_id, email, created_by)
VALUES (@id, @account_id, @email, sqlc.narg(created_by))
RETURNING *;

-- name: DeleteAccountEmail :execrows
DELETE FROM account_emails WHERE id = @id AND account_id = @account_id;

-- A link sent to the address was used: its password, and the address is
-- proven.
-- name: SetAccountEmailPassword :execrows
UPDATE account_emails SET password_hash = @password_hash, verified_at = coalesce(verified_at, @now)
WHERE id = @id AND account_id = @account_id;

-- A change from the account page: only over the hash just checked (a reset
-- in between wins).
-- name: ChangeAccountEmailPassword :execrows
UPDATE account_emails SET password_hash = @new_hash
WHERE id = @id AND account_id = @account_id AND password_hash = @old_hash;

-- Sign-in by a login email: the account it belongs to (definer, any scope);
-- org_id is the nil uuid for a global account.
-- name: LoginEmail :many
SELECT d.email_id::uuid AS email_id, d.account_id::uuid AS account_id, d.kind::text AS kind,
       coalesce(d.org_id, '00000000-0000-0000-0000-000000000000')::uuid AS org_id,
       coalesce(d.password_hash, '')::text AS password_hash, d.status::text AS status
FROM app_login_email(@email::text) AS d (email_id, account_id, kind, org_id, password_hash, status);

-- The kind and institution of an account a platform admin's route names.
-- name: AccountHome :one
-- org_id: the nil uuid for a global account.
SELECT d.kind::text AS kind, coalesce(d.org_id, '00000000-0000-0000-0000-000000000000')::uuid AS org_id
FROM app_account_home(@id::uuid) AS d (kind, org_id);

-- The sessions signed in with a login email, but keep (the current one).
-- name: DeleteLoginEmailSessions :execrows
DELETE FROM sessions WHERE login_email_id = @login_email_id AND id <> @keep;

-- A platform admin's change of the signup address, on an account without
-- Google: the new address is unproven until a link or code sent to it is
-- used.
-- name: AdminSetAccountEmail :execrows
-- scope-exempt: by primary key; the update policies limit it to a global row (platform admin) or a student of the scoped org
UPDATE accounts SET email = @email, email_verified_at = NULL WHERE id = @id AND google_sub IS NULL;

-- Codes and links sent to an address the account no longer has.
-- name: DeleteEmailVerifications :exec
DELETE FROM email_verifications WHERE account_id = @account_id;

-- name: LockAccountEmails :exec
-- Serializes the admin's adds to one account, so the count limit holds.
SELECT pg_advisory_xact_lock(hashtextextended('account_emails:' || sqlc.arg(account_id)::uuid::text, 0));

-- name: ProposeAccountEmail :exec
-- A login email from an official list waits for its account's yes
-- (migration 00185): it signs in only once accepted.
INSERT INTO account_email_proposals (email_id) VALUES (@email_id);

-- name: ListProposedAccountEmails :many
-- The account's login emails that wait for its yes.
SELECT p.email_id FROM account_email_proposals p
JOIN account_emails e ON e.id = p.email_id
WHERE e.account_id = @account_id;

-- name: AcceptAccountEmail :execrows
-- The account says yes to a proposed login email: it signs in from now on.
DELETE FROM account_email_proposals p USING account_emails e
WHERE p.email_id = e.id AND e.id = @id AND e.account_id = @account_id;

-- An address a merge carries from the absorbed account to the kept one
-- (its password and proof kept; an unproven one is proposed next).
-- name: CreateCarriedAccountEmail :one
INSERT INTO account_emails (id, account_id, email, password_hash, verified_at, created_by)
VALUES (@id, @account_id, @email, sqlc.narg(password_hash), sqlc.narg(verified_at), sqlc.narg(created_by))
RETURNING *;
