-- name: CreateOrg :one
INSERT INTO orgs (id, name, slug)
VALUES (@id, @name, @slug)
RETURNING *;

-- name: GetOrg :one
SELECT * FROM orgs WHERE id = @id;
