-- Rubrics (M5-T03a): professor-owned; every query names owner_id.

-- Serializes one professor's rubric creations (the count below holds).
-- name: LockRubricCreate :exec
SELECT pg_advisory_xact_lock(hashtextextended(@lock_key::text, 0));

-- name: CountRubrics :one
SELECT count(*)::integer FROM rubrics WHERE owner_id = @owner_id;

-- name: CreateRubric :one
INSERT INTO rubrics (id, owner_id, title, description, criteria)
VALUES (@id, @owner_id, @title, @description, @criteria)
RETURNING *;

-- name: GetRubric :one
SELECT * FROM rubrics WHERE id = @id AND owner_id = @owner_id;

-- name: GetRubricForUpdate :one
SELECT * FROM rubrics WHERE id = @id AND owner_id = @owner_id FOR NO KEY UPDATE;

-- The whole library (at most 200), most recently updated first.
-- name: ListRubrics :many
SELECT * FROM rubrics WHERE owner_id = @owner_id
ORDER BY updated_at DESC, id DESC;

-- name: UpdateRubric :one
UPDATE rubrics SET title = @title, description = @description, criteria = @criteria, rev = rev + 1, updated_at = now()
WHERE id = @id AND owner_id = @owner_id
RETURNING *;

-- name: DeleteRubric :execrows
DELETE FROM rubrics WHERE id = @id AND owner_id = @owner_id;
