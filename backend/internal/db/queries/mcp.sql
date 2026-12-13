-- MCP connector: the OAuth authorization server, grants, providers, settings
-- and limits (MCP-T01, docs/specs/mcp.md). oauth_* are platform tables (no
-- RLS); the provider and settings tables are read by every scope and written
-- by the platform admin (RLS); mcp_grants and mcp_limit_overrides are account
-- tables (RLS: the account's own rows, or the platform admin).

-- name: GetMcpSettings :one
SELECT * FROM mcp_settings WHERE id;

-- name: UpdateMcpSettings :one
UPDATE mcp_settings SET enabled = @enabled, calls_per_minute = @calls_per_minute, calls_per_day = @calls_per_day,
  writes_per_hour = @writes_per_hour, alerts_enabled = @alerts_enabled, alert_warn_percent = @alert_warn_percent,
  alert_email = @alert_email, global_capacity_per_day = sqlc.narg(global_capacity_per_day),
  alert_warning = @alert_warning, alert_repeated_email = @alert_repeated_email, alert_capacity_email = @alert_capacity_email,
  updated_by = @updated_by, updated_at = now()
WHERE id
RETURNING *;

-- name: ListMcpProviders :many
-- scope-exempt: the platform admin counts every professor's grants (mcp_grants_admin)
SELECT p.*,
  (SELECT count(DISTINCT g.account_id) FROM mcp_grants g
   WHERE g.provider_id = p.id AND g.revoked_at IS NULL)::int AS professors
FROM mcp_providers p
ORDER BY lower(p.name), p.id;

-- name: ListMcpProviderMatches :many
SELECT * FROM mcp_provider_matches ORDER BY provider_id, match_kind, match_value;

-- name: GetMcpProvider :one
SELECT * FROM mcp_providers WHERE id = @id;

-- name: GetMcpProviderForUpdate :one
SELECT * FROM mcp_providers WHERE id = @id FOR UPDATE;

-- The provider a host belongs to, whether it is on or off.
-- name: FindMcpProviderByMatch :one
SELECT p.* FROM mcp_provider_matches m JOIN mcp_providers p ON p.id = m.provider_id
WHERE m.match_kind = @match_kind AND m.match_value = @match_value;

-- name: CreateMcpProvider :one
INSERT INTO mcp_providers (id, name, logo_url, enabled, created_by)
VALUES (@id, @name, sqlc.narg(logo_url), @enabled, sqlc.narg(created_by))
RETURNING *;

-- name: UpdateMcpProvider :one
UPDATE mcp_providers SET name = @name, logo_url = sqlc.narg(logo_url), enabled = @enabled, updated_at = now()
WHERE id = @id
RETURNING *;

-- Whether any grant, active or revoked, names the provider (it cannot be
-- deleted then: ON DELETE RESTRICT).
-- name: McpProviderHasGrants :one
-- scope-exempt: the platform admin reads every professor's grants (mcp_grants_admin)
SELECT EXISTS (SELECT 1 FROM mcp_grants WHERE provider_id = @provider_id) AS used;

-- name: DeleteMcpProvider :execrows
DELETE FROM mcp_providers WHERE id = @id;

-- name: DeleteMcpProviderMatches :exec
DELETE FROM mcp_provider_matches WHERE provider_id = @provider_id;

-- name: AddMcpProviderMatch :exec
INSERT INTO mcp_provider_matches (provider_id, match_kind, match_value) VALUES (@provider_id, @match_kind, @match_value);

-- name: GetOAuthClient :one
SELECT * FROM oauth_clients WHERE client_id = @client_id;

-- name: CreateOAuthClient :one
INSERT INTO oauth_clients (client_id, kind, name, redirect_uris, application_type, token_endpoint_auth_method,
  client_secret_hash, metadata, provider_id, fetched_at)
VALUES (@client_id, @kind, @name, @redirect_uris, @application_type, @token_endpoint_auth_method,
  sqlc.narg(client_secret_hash), @metadata, sqlc.narg(provider_id), sqlc.narg(fetched_at))
RETURNING *;

-- A Client ID Metadata Document fetched again (or for the first time).
-- name: UpsertCimdClient :one
INSERT INTO oauth_clients (client_id, kind, name, redirect_uris, application_type, metadata, provider_id, fetched_at)
VALUES (@client_id, 'cimd', @name, @redirect_uris, @application_type, @metadata, sqlc.narg(provider_id), @fetched_at)
ON CONFLICT (client_id) DO UPDATE SET name = EXCLUDED.name, redirect_uris = EXCLUDED.redirect_uris,
  application_type = EXCLUDED.application_type, metadata = EXCLUDED.metadata, provider_id = EXCLUDED.provider_id,
  fetched_at = EXCLUDED.fetched_at
WHERE oauth_clients.kind = 'cimd'
RETURNING *;

-- name: TouchOAuthClient :exec
UPDATE oauth_clients SET last_used_at = @at WHERE client_id = @client_id;

-- name: CreateOAuthAuthRequest :exec
INSERT INTO oauth_auth_requests (id, client_id, provider_id, redirect_uri, redirect_uri_sent, state, code_challenge, scopes, resource, expires_at)
VALUES (@id, @client_id, @provider_id, @redirect_uri, @redirect_uri_sent, sqlc.narg(state), @code_challenge, @scopes, @resource, @expires_at);

-- A pending request with its client and provider, while it is valid.
-- name: GetOAuthAuthRequest :one
SELECT r.*, c.name AS client_name, c.kind AS client_kind, p.name AS provider_name, p.logo_url AS provider_logo_url,
  p.enabled AS provider_enabled
FROM oauth_auth_requests r
JOIN oauth_clients c ON c.client_id = r.client_id
JOIN mcp_providers p ON p.id = r.provider_id
WHERE r.id = @id AND r.expires_at > @now;

-- Binds a request to the first professor who opens it; no row: another
-- professor holds it.
-- name: BindOAuthAuthRequest :execrows
UPDATE oauth_auth_requests SET account_id = @account_id
WHERE id = @id AND (account_id IS NULL OR account_id = @account_id);

-- Consent given or refused: the request is spent.
-- name: TakeOAuthAuthRequest :one
DELETE FROM oauth_auth_requests
WHERE id = @id AND expires_at > @now AND (account_id IS NULL OR account_id = @account_id)
RETURNING *;

-- name: DeleteExpiredOAuthAuthRequests :execrows
DELETE FROM oauth_auth_requests WHERE expires_at <= @now;

-- name: CreateMcpGrant :one
INSERT INTO mcp_grants (id, account_id, org_id, client_id, provider_id, scopes)
VALUES (@id, @account_id, @org_id, @client_id, @provider_id, @scopes)
RETURNING *;

-- name: GetMcpGrant :one
-- scope-exempt: by primary key; RLS limits it to the account's own grants (or the platform admin)
SELECT * FROM mcp_grants WHERE id = @id AND account_id = @account_id;

-- The account's active grants, every org, newest first.
-- name: ListMyMcpGrants :many
-- scope-exempt: a professor lists their own grants of every org (account_id; RLS mcp_grants_own)
SELECT g.id, g.org_id, g.client_id, g.provider_id, g.scopes, g.created_at, g.last_used_at,
  c.name AS client_name, c.kind AS client_kind, o.name AS org_name, p.name AS provider_name, p.logo_url AS provider_logo_url,
  -- Verified: a CIMD client whose provider is the one of its document's host.
  (c.kind = 'cimd' AND EXISTS (SELECT 1 FROM mcp_provider_matches m WHERE m.provider_id = g.provider_id
    AND m.match_kind = 'cimd_host' AND m.match_value = lower(substring(c.client_id FROM '^https://([^/:?#]+)'))))::boolean AS client_verified
FROM mcp_grants g
JOIN oauth_clients c ON c.client_id = g.client_id
JOIN orgs o ON o.id = g.org_id
JOIN mcp_providers p ON p.id = g.provider_id
WHERE g.account_id = @account_id AND g.revoked_at IS NULL
ORDER BY g.created_at DESC, g.id
LIMIT 200;

-- Revokes the active grants that match every filter given (at least one),
-- and returns them for the audit rows.
-- name: RevokeMcpGrants :many
-- scope-exempt: filters by grant, account, org or provider; RLS limits a professor to their own grants
UPDATE mcp_grants SET revoked_at = now(), revoked_by = sqlc.narg(revoked_by), revoked_reason = @reason
WHERE revoked_at IS NULL
  AND num_nonnulls(sqlc.narg(grant_id)::uuid, sqlc.narg(account_id)::uuid, sqlc.narg(org_id)::uuid, sqlc.narg(provider_id)::uuid,
    sqlc.narg(client_id)::text) > 0
  AND (sqlc.narg(grant_id)::uuid IS NULL OR id = sqlc.narg(grant_id)::uuid)
  AND (sqlc.narg(account_id)::uuid IS NULL OR account_id = sqlc.narg(account_id)::uuid)
  AND (sqlc.narg(org_id)::uuid IS NULL OR org_id = sqlc.narg(org_id)::uuid)
  AND (sqlc.narg(provider_id)::uuid IS NULL OR provider_id = sqlc.narg(provider_id)::uuid)
  AND (sqlc.narg(client_id)::text IS NULL OR client_id = sqlc.narg(client_id)::text)
RETURNING id, account_id, org_id, client_id, provider_id;

-- At most once a minute per grant.
-- name: TouchMcpGrant :exec
-- scope-exempt: by primary key and account; RLS mcp_grants_own
UPDATE mcp_grants SET last_used_at = @at
WHERE id = @id AND account_id = @account_id AND (last_used_at IS NULL OR last_used_at < @before);

-- name: RevokeOAuthTokensOfGrants :exec
UPDATE oauth_tokens SET revoked_at = now() WHERE grant_id = ANY(@grant_ids::uuid[]) AND revoked_at IS NULL;

-- name: DeleteOAuthCodesOfGrants :exec
DELETE FROM oauth_codes WHERE grant_id = ANY(@grant_ids::uuid[]);

-- name: CreateOAuthCode :exec
INSERT INTO oauth_codes (code_hash, grant_id, account_id, client_id, redirect_uri, redirect_uri_sent, code_challenge, scopes, resource, expires_at)
VALUES (@code_hash, @grant_id, @account_id, @client_id, @redirect_uri, @redirect_uri_sent, @code_challenge, @scopes, @resource, @expires_at);

-- name: GetOAuthCodeForUpdate :one
SELECT * FROM oauth_codes WHERE code_hash = @code_hash FOR UPDATE;

-- name: SpendOAuthCode :exec
UPDATE oauth_codes SET used_at = @at WHERE code_hash = @code_hash;

-- name: CreateOAuthToken :exec
INSERT INTO oauth_tokens (id, token_hash, kind, grant_id, account_id, client_id, family_id, scopes, resource, expires_at, absolute_expires_at)
VALUES (@id, @token_hash, @kind, @grant_id, @account_id, @client_id, @family_id, @scopes, @resource, @expires_at, @absolute_expires_at);

-- name: GetOAuthTokenForUpdate :one
SELECT * FROM oauth_tokens WHERE token_hash = @token_hash FOR UPDATE;

-- name: GetOAuthToken :one
SELECT * FROM oauth_tokens WHERE token_hash = @token_hash;

-- name: SpendOAuthToken :exec
UPDATE oauth_tokens SET used_at = @at WHERE id = @id;

-- name: RevokeOAuthToken :exec
UPDATE oauth_tokens SET revoked_at = now() WHERE id = @id AND revoked_at IS NULL;

-- name: RevokeOAuthTokenFamily :exec
UPDATE oauth_tokens SET revoked_at = now() WHERE family_id = @family_id AND revoked_at IS NULL;

-- name: GetMcpLimitOverride :one
SELECT * FROM mcp_limit_overrides WHERE account_id = @account_id;

-- name: UpsertMcpLimitOverride :one
INSERT INTO mcp_limit_overrides (account_id, enabled, calls_per_minute, calls_per_day, writes_per_hour, note, updated_by, updated_at)
VALUES (@account_id, sqlc.narg(enabled), sqlc.narg(calls_per_minute), sqlc.narg(calls_per_day), sqlc.narg(writes_per_hour),
  sqlc.narg(note), @updated_by, now())
ON CONFLICT (account_id) DO UPDATE SET enabled = EXCLUDED.enabled, calls_per_minute = EXCLUDED.calls_per_minute,
  calls_per_day = EXCLUDED.calls_per_day, writes_per_hour = EXCLUDED.writes_per_hour, note = EXCLUDED.note,
  updated_by = EXCLUDED.updated_by, updated_at = now()
RETURNING *;

-- name: DeleteMcpLimitOverride :one
DELETE FROM mcp_limit_overrides WHERE account_id = @account_id RETURNING *;

-- When the session's account last proved its identity: the sign-in, or a
-- later re-authentication.
-- name: SessionAuthenticatedAt :one
SELECT greatest(created_at, coalesce(reauthenticated_at, created_at))::timestamptz AS at
FROM sessions WHERE id = @id;

-- The housekeeping's bounded batch (sweeper task mcp.prune).
-- name: PruneMcp :one
-- scope-exempt: the sweeper's TTL across accounts (a definer, bounded batch)
SELECT app_prune_mcp(@lim::integer)::integer;
