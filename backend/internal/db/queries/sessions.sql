-- name: CreateSession :one
INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id)
VALUES (@id, @account_id, @token_hash, @expires_at, sqlc.narg(active_org_id))
RETURNING *;

-- name: GetSessionByTokenHash :one
SELECT * FROM sessions WHERE token_hash = @token_hash AND expires_at > now();
