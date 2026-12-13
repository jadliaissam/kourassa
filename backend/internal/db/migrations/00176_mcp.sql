-- MCP connector (docs/specs/mcp.md), every table of phases 1 and 2: the
-- OAuth 2.1 authorization server (clients, pending authorization requests,
-- codes, tokens), the professors' grants, the accepted AI providers, the
-- global switch and limits, the per-professor overrides, the usage counters,
-- the admin's alerts and the sessions of 2025-11-25 clients.
--
-- Platform tables without RLS (listed in TestSchemaTenancyRules), like
-- sessions: each is read before any scope exists, by a key only its holder
-- knows (a token or code hash, a request id, a client id), or is platform
-- configuration only the platform admin writes (authz.Platform routes):
--   oauth_clients, oauth_auth_requests, oauth_codes, oauth_tokens,
--   mcp_sessions, mcp_providers, mcp_provider_matches, mcp_settings.
-- Codes and tokens carry account_id so the lookup can narrow the
-- transaction to the account before reading its grant.
--
-- Account tables with RLS (the account's own rows, plus the platform admin):
--   mcp_grants, mcp_limit_overrides, mcp_usage, mcp_usage_daily: the account
--   reads and writes its own rows (account_id = app_account_id()); the
--   platform admin reaches every row (revocations, limits, usage).
--   mcp_alerts: written from a professor's call (their own row, or a global
--   one with account_id NULL); read and marked read by the platform admin.
-- A grant is an account's, not an org's academic data: a professor lists
-- their grants of every org, so the policies key on account_id.
--
-- Providers: a provider has one or more match values (mcp_provider_matches),
-- because one provider may connect through CIMD and DCR, or through several
-- redirect hosts (the "Local tools" loopback hosts). A value belongs to one
-- provider. Seeded: Claude, ChatGPT, Gemini (redirect host
-- gemini.google.com, to confirm when Google documents it) and Local tools
-- (off).
-- Additive.

-- +goose Up
CREATE TABLE mcp_providers (
  id         uuid PRIMARY KEY,
  name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
  logo_url   text CHECK (logo_url IS NULL OR (length(logo_url) <= 2048 AND logo_url ~ '^https://')),
  enabled    boolean NOT NULL DEFAULT true,
  created_by uuid REFERENCES accounts (id) ON DELETE SET NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
GRANT SELECT, INSERT, UPDATE, DELETE ON mcp_providers TO kourassa_app;

-- cimd_host: the host of a Client ID Metadata Document URL (client_id);
-- redirect_host: the host of a redirect URI (DCR clients, and every client
-- whose redirect is a loopback address). Exact, lower-case host names.
CREATE TABLE mcp_provider_matches (
  provider_id uuid NOT NULL REFERENCES mcp_providers (id) ON DELETE CASCADE,
  match_kind  text NOT NULL CHECK (match_kind IN ('cimd_host', 'redirect_host')),
  match_value text NOT NULL CHECK (length(match_value) BETWEEN 1 AND 253 AND match_value = lower(match_value)),
  PRIMARY KEY (match_kind, match_value)
);
CREATE INDEX mcp_provider_matches_provider_idx ON mcp_provider_matches (provider_id);
GRANT SELECT, INSERT, UPDATE, DELETE ON mcp_provider_matches TO kourassa_app;

-- Registered (DCR) and fetched (CIMD) clients. A CIMD row is a cache of the
-- document (fetched_at); provider_id is the provider matched when it was
-- registered or fetched (each authorization request matches again).
CREATE TABLE oauth_clients (
  client_id        text PRIMARY KEY CHECK (length(client_id) BETWEEN 1 AND 512),
  kind             text NOT NULL CHECK (kind IN ('dcr', 'cimd')),
  name             text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
  redirect_uris    text[] NOT NULL CHECK (cardinality(redirect_uris) BETWEEN 1 AND 10),
  application_type text NOT NULL DEFAULT 'web' CHECK (application_type IN ('web', 'native')),
  token_endpoint_auth_method text NOT NULL DEFAULT 'none' CHECK (token_endpoint_auth_method IN ('none', 'client_secret_post')),
  client_secret_hash bytea,
  metadata         jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(metadata) = 'object'),
  provider_id      uuid REFERENCES mcp_providers (id) ON DELETE SET NULL,
  fetched_at       timestamptz,
  created_at       timestamptz NOT NULL DEFAULT now(),
  last_used_at     timestamptz,
  CHECK ((token_endpoint_auth_method = 'client_secret_post') = (client_secret_hash IS NOT NULL)),
  CHECK (kind = 'dcr' OR token_endpoint_auth_method = 'none')
);
GRANT SELECT, INSERT, UPDATE, DELETE ON oauth_clients TO kourassa_app;

-- A pending GET /oauth/authorize, waiting for the professor's consent (10
-- minutes). account_id binds it to the first professor who opens it.
CREATE TABLE oauth_auth_requests (
  id             uuid PRIMARY KEY,
  client_id      text NOT NULL REFERENCES oauth_clients (client_id) ON DELETE CASCADE,
  provider_id    uuid NOT NULL REFERENCES mcp_providers (id) ON DELETE CASCADE,
  redirect_uri   text NOT NULL CHECK (length(redirect_uri) <= 2048),
  state          text CHECK (state IS NULL OR length(state) <= 1024),
  code_challenge text NOT NULL CHECK (length(code_challenge) = 43),
  scopes         text[] NOT NULL CHECK (cardinality(scopes) >= 1 AND scopes <@ ARRAY['kourassa.read', 'kourassa.write']),
  resource       text NOT NULL,
  account_id     uuid REFERENCES accounts (id) ON DELETE CASCADE,
  created_at     timestamptz NOT NULL DEFAULT now(),
  expires_at     timestamptz NOT NULL
);
CREATE INDEX oauth_auth_requests_expires_idx ON oauth_auth_requests (expires_at);
GRANT SELECT, INSERT, UPDATE, DELETE ON oauth_auth_requests TO kourassa_app;

CREATE TABLE mcp_grants (
  id             uuid PRIMARY KEY,
  account_id     uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  org_id         uuid NOT NULL REFERENCES orgs (id),
  client_id      text NOT NULL REFERENCES oauth_clients (client_id) ON DELETE CASCADE,
  provider_id    uuid NOT NULL REFERENCES mcp_providers (id) ON DELETE CASCADE,
  scopes         text[] NOT NULL CHECK (cardinality(scopes) >= 1 AND scopes <@ ARRAY['kourassa.read', 'kourassa.write']),
  created_at     timestamptz NOT NULL DEFAULT now(),
  last_used_at   timestamptz,
  revoked_at     timestamptz,
  revoked_by     uuid REFERENCES accounts (id) ON DELETE SET NULL,
  revoked_reason text CHECK (revoked_reason IS NULL OR revoked_reason ~ '^[a-z_]{1,40}$'),
  CHECK ((revoked_at IS NULL) = (revoked_reason IS NULL))
);
-- One active grant per professor, org and client.
CREATE UNIQUE INDEX mcp_grants_active_key ON mcp_grants (account_id, org_id, client_id) WHERE revoked_at IS NULL;
CREATE INDEX mcp_grants_account_idx ON mcp_grants (account_id, created_at);
CREATE INDEX mcp_grants_provider_idx ON mcp_grants (provider_id) WHERE revoked_at IS NULL;
CREATE INDEX mcp_grants_org_idx ON mcp_grants (org_id) WHERE revoked_at IS NULL;
ALTER TABLE mcp_grants ENABLE ROW LEVEL SECURITY;
ALTER TABLE mcp_grants FORCE ROW LEVEL SECURITY;
CREATE POLICY mcp_grants_own ON mcp_grants TO kourassa_app
  USING (account_id = app_account_id())
  WITH CHECK (account_id = app_account_id());
CREATE POLICY mcp_grants_admin ON mcp_grants TO kourassa_app
  USING (app_role() = 'platform_admin')
  WITH CHECK (app_role() = 'platform_admin');
GRANT SELECT, INSERT ON mcp_grants TO kourassa_app;
GRANT UPDATE (scopes, last_used_at, revoked_at, revoked_by, revoked_reason) ON mcp_grants TO kourassa_app;

-- Authorization codes: SHA-256 only, 60 s, single use (used_at).
CREATE TABLE oauth_codes (
  code_hash      bytea PRIMARY KEY CHECK (length(code_hash) = 32),
  grant_id       uuid NOT NULL REFERENCES mcp_grants (id) ON DELETE CASCADE,
  account_id     uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  client_id      text NOT NULL,
  redirect_uri   text NOT NULL,
  code_challenge text NOT NULL,
  scopes         text[] NOT NULL,
  resource       text NOT NULL,
  created_at     timestamptz NOT NULL DEFAULT now(),
  expires_at     timestamptz NOT NULL,
  used_at        timestamptz
);
CREATE INDEX oauth_codes_expires_idx ON oauth_codes (expires_at);
CREATE INDEX oauth_codes_grant_idx ON oauth_codes (grant_id);
GRANT SELECT, INSERT, UPDATE, DELETE ON oauth_codes TO kourassa_app;

-- Access (1 h) and refresh tokens (30 days idle, 90 days absolute from the
-- family's start), SHA-256 only. A refresh rotation keeps family_id; a used
-- refresh token (used_at) presented again revokes the family and the grant.
CREATE TABLE oauth_tokens (
  id                  uuid PRIMARY KEY,
  token_hash          bytea NOT NULL UNIQUE CHECK (length(token_hash) = 32),
  kind                text NOT NULL CHECK (kind IN ('access', 'refresh')),
  grant_id            uuid NOT NULL REFERENCES mcp_grants (id) ON DELETE CASCADE,
  account_id          uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  client_id           text NOT NULL,
  family_id           uuid NOT NULL,
  scopes              text[] NOT NULL,
  resource            text NOT NULL,
  created_at          timestamptz NOT NULL DEFAULT now(),
  expires_at          timestamptz NOT NULL,
  absolute_expires_at timestamptz NOT NULL,
  used_at             timestamptz,
  revoked_at          timestamptz
);
CREATE INDEX oauth_tokens_grant_idx ON oauth_tokens (grant_id);
CREATE INDEX oauth_tokens_family_idx ON oauth_tokens (family_id);
CREATE INDEX oauth_tokens_expires_idx ON oauth_tokens (absolute_expires_at);
GRANT SELECT, INSERT, UPDATE, DELETE ON oauth_tokens TO kourassa_app;

-- The global switch, the default limits and the alert settings: one row.
CREATE TABLE mcp_settings (
  id                      boolean PRIMARY KEY DEFAULT true CHECK (id),
  enabled                 boolean NOT NULL DEFAULT true,
  calls_per_minute        integer NOT NULL DEFAULT 60 CHECK (calls_per_minute BETWEEN 0 AND 1000000),
  calls_per_day           integer NOT NULL DEFAULT 2000 CHECK (calls_per_day BETWEEN 0 AND 1000000),
  writes_per_hour         integer NOT NULL DEFAULT 120 CHECK (writes_per_hour BETWEEN 0 AND 1000000),
  alerts_enabled          boolean NOT NULL DEFAULT true,
  alert_warn_percent      integer NOT NULL DEFAULT 80 CHECK (alert_warn_percent BETWEEN 1 AND 100),
  alert_email             boolean NOT NULL DEFAULT true,
  -- Global calls per day the platform is sized for (NULL: no capacity alert).
  global_capacity_per_day integer CHECK (global_capacity_per_day IS NULL OR global_capacity_per_day BETWEEN 1 AND 100000000),
  updated_by              uuid REFERENCES accounts (id) ON DELETE SET NULL,
  updated_at              timestamptz NOT NULL DEFAULT now()
);
INSERT INTO mcp_settings (id) VALUES (true);
GRANT SELECT, UPDATE ON mcp_settings TO kourassa_app;

-- Per-professor overrides: NULL inherits the global value.
CREATE TABLE mcp_limit_overrides (
  account_id       uuid PRIMARY KEY REFERENCES accounts (id) ON DELETE CASCADE,
  enabled          boolean,
  calls_per_minute integer CHECK (calls_per_minute IS NULL OR calls_per_minute BETWEEN 0 AND 1000000),
  calls_per_day    integer CHECK (calls_per_day IS NULL OR calls_per_day BETWEEN 0 AND 1000000),
  writes_per_hour  integer CHECK (writes_per_hour IS NULL OR writes_per_hour BETWEEN 0 AND 1000000),
  note             text CHECK (note IS NULL OR length(note) <= 500),
  updated_by       uuid REFERENCES accounts (id) ON DELETE SET NULL,
  updated_at       timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE mcp_limit_overrides ENABLE ROW LEVEL SECURITY;
ALTER TABLE mcp_limit_overrides FORCE ROW LEVEL SECURITY;
-- The professor's own calls read their override; only the admin writes.
CREATE POLICY mcp_limit_overrides_own_read ON mcp_limit_overrides FOR SELECT TO kourassa_app
  USING (account_id = app_account_id());
CREATE POLICY mcp_limit_overrides_admin ON mcp_limit_overrides TO kourassa_app
  USING (app_role() = 'platform_admin')
  WITH CHECK (app_role() = 'platform_admin');
GRANT SELECT, INSERT, UPDATE, DELETE ON mcp_limit_overrides TO kourassa_app;

-- Quota counters: one row per account, bucket and window (minute, day,
-- writes per hour); rows older than 2 days are swept.
CREATE TABLE mcp_usage (
  account_id   uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  bucket       text NOT NULL CHECK (bucket ~ '^[a-z_]{1,32}$'),
  window_start timestamptz NOT NULL,
  count        integer NOT NULL DEFAULT 0 CHECK (count >= 0),
  PRIMARY KEY (account_id, bucket, window_start)
);
CREATE INDEX mcp_usage_window_idx ON mcp_usage (window_start);
ALTER TABLE mcp_usage ENABLE ROW LEVEL SECURITY;
ALTER TABLE mcp_usage FORCE ROW LEVEL SECURITY;
CREATE POLICY mcp_usage_own ON mcp_usage TO kourassa_app
  USING (account_id = app_account_id())
  WITH CHECK (account_id = app_account_id());
CREATE POLICY mcp_usage_admin ON mcp_usage TO kourassa_app
  USING (app_role() = 'platform_admin')
  WITH CHECK (app_role() = 'platform_admin');
GRANT SELECT, INSERT, UPDATE, DELETE ON mcp_usage TO kourassa_app;

-- Daily usage for the admin's dashboard, kept 13 months. provider_id has no
-- foreign key: the history outlives a deleted provider.
CREATE TABLE mcp_usage_daily (
  account_id  uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  org_id      uuid NOT NULL REFERENCES orgs (id),
  day         date NOT NULL,
  provider_id uuid NOT NULL,
  tool        text NOT NULL CHECK (length(tool) BETWEEN 1 AND 80),
  calls       integer NOT NULL DEFAULT 0 CHECK (calls >= 0),
  writes      integer NOT NULL DEFAULT 0 CHECK (writes >= 0),
  errors      integer NOT NULL DEFAULT 0 CHECK (errors >= 0),
  refused     integer NOT NULL DEFAULT 0 CHECK (refused >= 0),
  PRIMARY KEY (account_id, org_id, day, provider_id, tool)
);
CREATE INDEX mcp_usage_daily_day_idx ON mcp_usage_daily (day);
ALTER TABLE mcp_usage_daily ENABLE ROW LEVEL SECURITY;
ALTER TABLE mcp_usage_daily FORCE ROW LEVEL SECURITY;
CREATE POLICY mcp_usage_daily_own ON mcp_usage_daily TO kourassa_app
  USING (account_id = app_account_id())
  WITH CHECK (account_id = app_account_id());
CREATE POLICY mcp_usage_daily_admin ON mcp_usage_daily TO kourassa_app
  USING (app_role() = 'platform_admin')
  WITH CHECK (app_role() = 'platform_admin');
GRANT SELECT, INSERT, UPDATE, DELETE ON mcp_usage_daily TO kourassa_app;

-- The admin's alerts. The unique key is the throttle: one alert per
-- professor (NULL: a global alert), kind, limit and window.
CREATE TABLE mcp_alerts (
  id           uuid PRIMARY KEY,
  account_id   uuid REFERENCES accounts (id) ON DELETE CASCADE,
  kind         text NOT NULL CHECK (kind IN ('warning', 'reached', 'repeated', 'global_capacity')),
  limit_name   text NOT NULL CHECK (limit_name IN ('minute', 'day', 'writes_hour', 'capacity_day')),
  limit_value  integer NOT NULL CHECK (limit_value >= 0),
  window_start timestamptz NOT NULL,
  created_at   timestamptz NOT NULL DEFAULT now(),
  read_at      timestamptz,
  CONSTRAINT mcp_alerts_throttle_key UNIQUE NULLS NOT DISTINCT (account_id, kind, limit_name, window_start)
);
CREATE INDEX mcp_alerts_created_idx ON mcp_alerts (created_at);
ALTER TABLE mcp_alerts ENABLE ROW LEVEL SECURITY;
ALTER TABLE mcp_alerts FORCE ROW LEVEL SECURITY;
-- A professor's call inserts its own alert (or a global one); it never
-- reads alerts back (INSERT ... ON CONFLICT DO NOTHING needs no SELECT).
CREATE POLICY mcp_alerts_insert_own ON mcp_alerts FOR INSERT TO kourassa_app
  WITH CHECK (app_role() = 'professor' AND (account_id IS NULL OR account_id = app_account_id()));
CREATE POLICY mcp_alerts_admin ON mcp_alerts TO kourassa_app
  USING (app_role() = 'platform_admin')
  WITH CHECK (app_role() = 'platform_admin');
GRANT SELECT, INSERT, DELETE ON mcp_alerts TO kourassa_app;
GRANT UPDATE (read_at) ON mcp_alerts TO kourassa_app;

-- Sessions of 2025-11-25 clients (Mcp-Session-Id), so any API instance can
-- serve them. The id is random; queries also name the grant.
CREATE TABLE mcp_sessions (
  id               uuid PRIMARY KEY,
  grant_id         uuid NOT NULL REFERENCES mcp_grants (id) ON DELETE CASCADE,
  protocol_version text NOT NULL CHECK (length(protocol_version) BETWEEN 1 AND 32),
  client_info      jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(client_info) = 'object'),
  created_at       timestamptz NOT NULL DEFAULT now(),
  last_seen_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX mcp_sessions_grant_idx ON mcp_sessions (grant_id);
CREATE INDEX mcp_sessions_seen_idx ON mcp_sessions (last_seen_at);
GRANT SELECT, INSERT, UPDATE, DELETE ON mcp_sessions TO kourassa_app;

-- Seeded providers (fixed ids so a later migration can name them).
INSERT INTO mcp_providers (id, name, enabled) VALUES
  ('01940000-0000-7000-8000-000000000001', 'Claude', true),
  ('01940000-0000-7000-8000-000000000002', 'ChatGPT', true),
  ('01940000-0000-7000-8000-000000000003', 'Gemini', true),
  ('01940000-0000-7000-8000-000000000004', 'Local tools', false);
INSERT INTO mcp_provider_matches (provider_id, match_kind, match_value) VALUES
  ('01940000-0000-7000-8000-000000000001', 'cimd_host', 'claude.ai'),
  ('01940000-0000-7000-8000-000000000001', 'redirect_host', 'claude.ai'),
  ('01940000-0000-7000-8000-000000000002', 'cimd_host', 'chatgpt.com'),
  ('01940000-0000-7000-8000-000000000002', 'redirect_host', 'chatgpt.com'),
  ('01940000-0000-7000-8000-000000000003', 'redirect_host', 'gemini.google.com'),
  ('01940000-0000-7000-8000-000000000004', 'redirect_host', 'localhost'),
  ('01940000-0000-7000-8000-000000000004', 'redirect_host', '127.0.0.1'),
  ('01940000-0000-7000-8000-000000000004', 'redirect_host', '::1');

-- +goose Down
DROP TABLE mcp_sessions;
DROP TABLE mcp_alerts;
DROP TABLE mcp_usage_daily;
DROP TABLE mcp_usage;
DROP TABLE mcp_limit_overrides;
DROP TABLE mcp_settings;
DROP TABLE oauth_tokens;
DROP TABLE oauth_codes;
DROP TABLE mcp_grants;
DROP TABLE oauth_auth_requests;
DROP TABLE oauth_clients;
DROP TABLE mcp_provider_matches;
DROP TABLE mcp_providers;
