-- name: CreateAccount :one
INSERT INTO accounts (id, kind, org_id, email, display_name)
VALUES (@id, @kind, sqlc.narg(org_id), @email, @display_name)
RETURNING *;

-- name: GetAccount :one
SELECT * FROM accounts WHERE id = @id;
