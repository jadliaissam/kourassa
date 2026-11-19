-- AI keys (M9-T01a): professor_ai_keys (owner RLS), org_ai_keys (org RLS),
-- classes.ai_org_key_enabled. Every query names its owner or org.

-- name: ListProfessorAIKeys :many
SELECT * FROM professor_ai_keys WHERE owner_id = @owner_id ORDER BY provider;

-- name: GetProfessorAIKey :one
SELECT * FROM professor_ai_keys WHERE owner_id = @owner_id AND provider = @provider;

-- A save locks the row it may keep the sealed key of, so a concurrent
-- replacement, deletion or rekey is never undone by a stale read.
-- name: GetProfessorAIKeyForUpdate :one
SELECT * FROM professor_ai_keys WHERE owner_id = @owner_id AND provider = @provider FOR UPDATE;

-- The id is chosen by the caller (it is part of the ciphertext's additional
-- data); a replacement keeps the row's id, so the caller reads it first.
-- name: UpsertProfessorAIKey :one
INSERT INTO professor_ai_keys (id, owner_id, provider, label, base_url, model, ciphertext, nonce, key_version, last4)
VALUES (@id, @owner_id, @provider, @label, @base_url, @model, @ciphertext, @nonce, @key_version, @last4)
ON CONFLICT (owner_id, provider) DO UPDATE
SET label = EXCLUDED.label, base_url = EXCLUDED.base_url, model = EXCLUDED.model,
    ciphertext = EXCLUDED.ciphertext, nonce = EXCLUDED.nonce, key_version = EXCLUDED.key_version,
    last4 = EXCLUDED.last4, updated_at = now()
WHERE professor_ai_keys.id = EXCLUDED.id
RETURNING *;

-- name: DeleteProfessorAIKey :execrows
DELETE FROM professor_ai_keys WHERE owner_id = @owner_id AND provider = @provider;

-- name: ListOrgAIKeys :many
SELECT * FROM org_ai_keys WHERE org_id = @org_id ORDER BY provider;

-- name: GetOrgAIKey :one
SELECT * FROM org_ai_keys WHERE org_id = @org_id AND provider = @provider;

-- name: GetOrgAIKeyForUpdate :one
SELECT * FROM org_ai_keys WHERE org_id = @org_id AND provider = @provider FOR UPDATE;

-- created_by is the admin who first saved the org's key for this provider.
-- name: UpsertOrgAIKey :one
INSERT INTO org_ai_keys (id, org_id, provider, label, base_url, model, ciphertext, nonce, key_version, last4, created_by)
VALUES (@id, @org_id, @provider, @label, @base_url, @model, @ciphertext, @nonce, @key_version, @last4, @created_by)
ON CONFLICT (org_id, provider) DO UPDATE
SET label = EXCLUDED.label, base_url = EXCLUDED.base_url, model = EXCLUDED.model,
    ciphertext = EXCLUDED.ciphertext, nonce = EXCLUDED.nonce, key_version = EXCLUDED.key_version,
    last4 = EXCLUDED.last4, updated_at = now()
WHERE org_ai_keys.id = EXCLUDED.id
RETURNING *;

-- name: DeleteOrgAIKey :execrows
DELETE FROM org_ai_keys WHERE org_id = @org_id AND provider = @provider;

-- The org's classes for the admin's org-key switches: title, owner's name,
-- archived or not; keyset on (title, id), at most @lim rows.
-- name: ListOrgClassesForAI :many
-- scope-exempt: classes filtered by org_id; accounts joined only for each class's owner name
SELECT c.id, c.title, c.archived_at, c.ai_org_key_enabled, a.display_name AS owner_name
FROM classes c JOIN accounts a ON a.id = c.owner_id
WHERE c.org_id = @org_id
  AND (sqlc.narg(after_title)::text IS NULL OR (c.title, c.id) > (sqlc.narg(after_title)::text, sqlc.narg(after_id)::uuid))
ORDER BY c.title, c.id
LIMIT @lim;

-- name: SetClassAIOrgKey :one
UPDATE classes SET ai_org_key_enabled = @enabled, updated_at = now()
WHERE id = @id AND org_id = @org_id
RETURNING id, ai_org_key_enabled;

-- name: GetClassAIOrgKey :one
SELECT id, ai_org_key_enabled FROM classes WHERE id = @id AND org_id = @org_id FOR NO KEY UPDATE;

-- Rekey (`kourassa ai-rekey`, run on the owner pool, not a request path):
-- every key not yet sealed with @version, in bounded batches.
-- name: ListProfessorAIKeysToRekey :many
-- scope-exempt: the ai-rekey command on the owner pool, across owners (bounded batch)
SELECT * FROM professor_ai_keys WHERE key_version <> @version ORDER BY id LIMIT 100;

-- name: RekeyProfessorAIKey :execrows
-- scope-exempt: the ai-rekey command on the owner pool; guarded by the old version
UPDATE professor_ai_keys SET ciphertext = @ciphertext, nonce = @nonce, key_version = @key_version
WHERE id = @id AND key_version = @old_version;

-- name: ListOrgAIKeysToRekey :many
-- scope-exempt: the ai-rekey command on the owner pool, across orgs (bounded batch)
SELECT * FROM org_ai_keys WHERE key_version <> @version ORDER BY id LIMIT 100;

-- name: RekeyOrgAIKey :execrows
-- scope-exempt: the ai-rekey command on the owner pool; guarded by the old version
UPDATE org_ai_keys SET ciphertext = @ciphertext, nonce = @nonce, key_version = @key_version
WHERE id = @id AND key_version = @old_version;
