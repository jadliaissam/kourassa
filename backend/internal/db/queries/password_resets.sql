-- Password resets: a platform table without RLS (migration 00008).

-- name: CreatePasswordReset :one
INSERT INTO password_resets (id, account_id, token_hash, expires_at, requested_by)
VALUES (@id, @account_id, @token_hash, @expires_at, sqlc.narg(requested_by))
RETURNING *;

-- The per-account throttle: was a reset email sent since @since?
-- name: RecentPasswordReset :one
SELECT EXISTS (SELECT 1 FROM password_resets WHERE account_id = @account_id AND created_at > @since) AS recent;

-- name: GetPasswordResetForUpdate :one
SELECT * FROM password_resets WHERE token_hash = @token_hash FOR UPDATE;

-- Using one link spends every open link of the account.
-- name: SpendPasswordResets :exec
UPDATE password_resets SET used_at = now() WHERE account_id = @account_id AND used_at IS NULL;

-- Housekeeping (sweeper): a day after expiry nothing reads them.
-- name: DeleteOldPasswordResets :execrows
DELETE FROM password_resets WHERE expires_at < @before;
