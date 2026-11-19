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
INSERT INTO professor_ai_keys (id, owner_id, provider, label, base_url, model, ciphertext, nonce, key_version, last4, price_in_per_mtok, price_out_per_mtok)
VALUES (@id, @owner_id, @provider, @label, @base_url, @model, @ciphertext, @nonce, @key_version, @last4, sqlc.narg(price_in_per_mtok), sqlc.narg(price_out_per_mtok))
ON CONFLICT (owner_id, provider) DO UPDATE
SET label = EXCLUDED.label, base_url = EXCLUDED.base_url, model = EXCLUDED.model,
    price_in_per_mtok = EXCLUDED.price_in_per_mtok, price_out_per_mtok = EXCLUDED.price_out_per_mtok,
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
INSERT INTO org_ai_keys (id, org_id, provider, label, base_url, model, ciphertext, nonce, key_version, last4, created_by, price_in_per_mtok, price_out_per_mtok)
VALUES (@id, @org_id, @provider, @label, @base_url, @model, @ciphertext, @nonce, @key_version, @last4, @created_by, sqlc.narg(price_in_per_mtok), sqlc.narg(price_out_per_mtok))
ON CONFLICT (org_id, provider) DO UPDATE
SET label = EXCLUDED.label, base_url = EXCLUDED.base_url, model = EXCLUDED.model,
    price_in_per_mtok = EXCLUDED.price_in_per_mtok, price_out_per_mtok = EXCLUDED.price_out_per_mtok,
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

-- AI requests (M9-T02b): owner RLS on owner_id, the professor who asked.

-- name: GetProfessorAIKeyByID :one
SELECT * FROM professor_ai_keys WHERE id = @id AND owner_id = @owner_id;

-- name: GetOrgAIKeyByID :one
SELECT * FROM org_ai_keys WHERE id = @id AND org_id = @org_id;

-- Whether the org's key may serve this class for this professor (decision 3):
-- the professor owns the class, in that org, and the admin's switch is on.
-- name: ClassAllowsOrgKey :one
SELECT EXISTS (
  SELECT 1 FROM classes
  WHERE id = @class_id AND org_id = @org_id AND owner_id = @owner_id AND ai_org_key_enabled
)::boolean AS allowed;

-- Serializes one professor's request creation (the open-request bound),
-- until the end of the transaction.
-- name: LockAIRequestsOfOwner :exec
SELECT pg_advisory_xact_lock(hashtextextended(@lock_key::text, 0));

-- name: CountOpenAIRequests :one
SELECT count(*)::integer FROM ai_requests WHERE owner_id = @owner_id AND status IN ('queued', 'running');

-- name: InsertAIRequest :one
INSERT INTO ai_requests (id, owner_id, key_org_id, class_id, course_id, kind, key_source, key_id, provider, model)
VALUES (@id, @owner_id, sqlc.narg(key_org_id), sqlc.narg(class_id), sqlc.narg(course_id), @kind, @key_source, @key_id, @provider, @model)
RETURNING *;

-- name: GetAIRequest :one
SELECT * FROM ai_requests WHERE id = @id AND owner_id = @owner_id;

-- The worker takes the request (again, after a crash: running stays
-- running, and its first start stays the sweeper's bound). Done or failed
-- (the sweeper was first): no row.
-- name: StartAIRequest :one
UPDATE ai_requests SET status = 'running', started_at = coalesce(started_at, now())
WHERE id = @id AND owner_id = @owner_id AND status IN ('queued', 'running')
RETURNING *;

-- The worker's result; only a request still running (not failed by the
-- sweeper meanwhile) is settled.
-- name: FinishAIRequest :execrows
UPDATE ai_requests
SET status = @status, error_code = sqlc.narg(error_code), provider_code = sqlc.narg(provider_code),
    model = @model, tokens_in = @tokens_in, tokens_out = @tokens_out, finished_at = now()
WHERE id = @id AND owner_id = @owner_id AND status = 'running';

-- The sweeper: a stale request fails with ai_timeout (the same bounds as
-- app_stale_ai_requests, so a request settled meanwhile is left alone).
-- name: FailStaleAIRequest :execrows
UPDATE ai_requests SET status = 'failed', error_code = 'ai_timeout', finished_at = now()
WHERE id = @id AND owner_id = @owner_id
  AND ((status = 'running' AND started_at <= least(@now::timestamptz, now() + interval '1 minute') - interval '5 minutes')
    OR (status = 'queued' AND created_at <= least(@now::timestamptz, now() + interval '1 minute') - interval '10 minutes'));

-- name: StaleAIRequests :many
-- scope-exempt: the sweeper's look-up across owners (a definer returning ids only).
SELECT d.id::uuid AS id, d.owner_id::uuid AS owner_id
FROM app_stale_ai_requests(@now::timestamptz, @lim::integer) AS d (id, owner_id);

-- Caps and usage (M9-T06a, M9 decision 9).

-- The transaction's clock (a new row's created_at): the caps' windows.
-- name: TxNow :one
SELECT now()::timestamptz AS now;

-- A professor's requests since a time (the per-minute limit and the
-- monthly cap; every kind and status counts).
-- name: CountAIRequestsSince :one
SELECT count(*)::integer FROM ai_requests WHERE owner_id = @owner_id AND created_at >= @since;

-- The org's monthly token budget for its key (no row: 0).
-- name: GetOrgAIBudget :one
SELECT coalesce((SELECT monthly_tokens FROM org_ai_budgets WHERE org_id = @org_id), 0)::bigint AS monthly_tokens;

-- name: UpsertOrgAIBudget :one
INSERT INTO org_ai_budgets (org_id, monthly_tokens, updated_by) VALUES (@org_id, @monthly_tokens, @updated_by)
ON CONFLICT (org_id) DO UPDATE SET monthly_tokens = EXCLUDED.monthly_tokens, updated_by = EXCLUDED.updated_by, updated_at = now()
RETURNING *;

-- The tokens the org's key served since a time, across professors (a
-- definer that raises outside the org's scope).
-- name: OrgAITokensSince :one
-- scope-exempt: a definer that checks app.org_id itself and raises otherwise
SELECT coalesce(sum(u.tokens_in + u.tokens_out), 0)::bigint AS tokens
FROM app_org_ai_usage(@org_id::uuid, @since::timestamptz, 'infinity'::timestamptz) AS u (owner_id, provider, requests, tokens_in, tokens_out);

-- The professor's own usage in a period, by provider and key source.
-- name: OwnAIUsage :many
SELECT provider, key_source, count(*)::integer AS requests,
       coalesce(sum(tokens_in), 0)::bigint AS tokens_in, coalesce(sum(tokens_out), 0)::bigint AS tokens_out
FROM ai_requests
WHERE owner_id = @owner_id AND created_at >= @from_at AND created_at < @to_at
GROUP BY provider, key_source
ORDER BY provider, key_source;

-- The org key's usage in a period by professor and provider, for the
-- platform admin in the org's scope (bounded: professors x providers).
-- name: OrgAIUsage :many
-- scope-exempt: a definer that checks app.org_id itself; accounts joined only for each professor's name
SELECT u.owner_id::uuid AS owner_id, u.provider::text AS provider, u.requests::integer AS requests,
       u.tokens_in::bigint AS tokens_in, u.tokens_out::bigint AS tokens_out, a.display_name
FROM app_org_ai_usage(@org_id::uuid, @from_at::timestamptz, @to_at::timestamptz) AS u (owner_id, provider, requests, tokens_in, tokens_out)
JOIN accounts a ON a.id = u.owner_id
ORDER BY a.display_name, u.owner_id, u.provider
LIMIT 3000;

-- The org's timezone (the budget's month).
-- name: GetOrgTimezone :one
SELECT timezone FROM orgs WHERE id = @id;
