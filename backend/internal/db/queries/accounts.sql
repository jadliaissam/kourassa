-- name: CreateAccount :one
INSERT INTO accounts (id, kind, org_id, email, display_name)
VALUES (@id, @kind, sqlc.narg(org_id), @email, @display_name)
RETURNING *;

-- locale NULL keeps the column default (fr).
-- name: CreatePasswordAccount :one
INSERT INTO accounts (id, kind, org_id, email, email_verified_at, password_hash, display_name, locale)
VALUES (@id, @kind, sqlc.narg(org_id), @email, sqlc.narg(email_verified_at), @password_hash, @display_name,
        coalesce(sqlc.narg(locale)::text, 'fr'))
RETURNING *;

-- name: GetAccount :one
-- scope-exempt: by primary key; RLS limits it to the scope (global rows, the scoped org, the account itself)
SELECT * FROM accounts WHERE id = @id;

-- Professors and platform admins (org_id NULL). RLS lets these rows through
-- without a scope, which is what login needs.
-- name: GetGlobalAccountByEmail :one
SELECT * FROM accounts WHERE org_id IS NULL AND lower(email) = lower(@email);

-- name: TouchAccountLastSeen :exec
-- scope-exempt: by primary key; the update policy limits it to the account itself or the scoped org
UPDATE accounts SET last_seen_at = @at WHERE id = @id;

-- name: SetAccountPassword :execrows
-- scope-exempt: by primary key; RLS (account_update) limits it to the account itself or the platform admin
UPDATE accounts SET password_hash = @password_hash WHERE id = @id;

-- Session start: the account's status under a share lock, so a concurrent
-- deactivation (which updates the row) is ordered before or after it.
-- name: LockAccountStatus :one
-- scope-exempt: by primary key, the session's own account (RLS: account_update via app_account_id)
SELECT status FROM accounts WHERE id = @id FOR SHARE;
