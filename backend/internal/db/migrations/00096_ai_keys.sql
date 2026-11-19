-- AI keys (M9-T01a, M9 decisions 1-3). Spec: docs/specs/ai.md.
--
-- Two tables, one per owner kind, so each keeps the standard policy:
--   * professor_ai_keys: a professor's own key per provider (owner RLS);
--   * org_ai_keys: the org's default key per provider (org RLS), written
--     only by the platform admin (the API checks the role).
-- The key itself is AES-256-GCM ciphertext (internal/ai/keyring): a fresh
-- 12-byte nonce per write, the keyring version that sealed it, and the
-- additional data `ai_key|<table>|<id>|<owner id>|<provider>` binding the
-- ciphertext to its row: copied to another row or owner, it fails to open.
-- Only the last four characters are kept in clear, for the screens.
--
-- classes.ai_org_key_enabled: the admin's switch letting the org's key serve
-- that class (owner, 2026-11-19), off by default. A professor's own key
-- needs no switch.
--
-- Data rights: no student data. A professor's keys go with the account
-- (cascade). The org's keys stay with the org (orgs are archived, never
-- deleted); created_by is cleared if that admin account goes.
--
-- Additive: new tables and a defaulted column; older binaries never read them.

-- +goose Up
CREATE TABLE professor_ai_keys (
  id          uuid PRIMARY KEY,
  owner_id    uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  provider    text NOT NULL CHECK (provider IN ('openai', 'anthropic', 'gemini')),
  label       text NOT NULL DEFAULT '' CHECK (length(label) <= 60),
  base_url    text CHECK (base_url IS NULL OR (provider = 'openai' AND length(base_url) BETWEEN 9 AND 300)),
  model       text NOT NULL CHECK (length(model) BETWEEN 1 AND 100),
  ciphertext  bytea NOT NULL CHECK (length(ciphertext) BETWEEN 17 AND 4112),
  nonce       bytea NOT NULL CHECK (length(nonce) = 12),
  key_version integer NOT NULL CHECK (key_version BETWEEN 1 AND 1000),
  last4       text NOT NULL CHECK (length(last4) BETWEEN 1 AND 4),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (owner_id, provider)
);
SELECT app_enable_owner_rls('professor_ai_keys');
GRANT SELECT, INSERT, DELETE ON professor_ai_keys TO kourassa_app;
GRANT UPDATE (label, base_url, model, ciphertext, nonce, key_version, last4, updated_at) ON professor_ai_keys TO kourassa_app;

CREATE TABLE org_ai_keys (
  id          uuid PRIMARY KEY,
  org_id      uuid NOT NULL REFERENCES orgs (id),
  provider    text NOT NULL CHECK (provider IN ('openai', 'anthropic', 'gemini')),
  label       text NOT NULL DEFAULT '' CHECK (length(label) <= 60),
  base_url    text CHECK (base_url IS NULL OR (provider = 'openai' AND length(base_url) BETWEEN 9 AND 300)),
  model       text NOT NULL CHECK (length(model) BETWEEN 1 AND 100),
  ciphertext  bytea NOT NULL CHECK (length(ciphertext) BETWEEN 17 AND 4112),
  nonce       bytea NOT NULL CHECK (length(nonce) = 12),
  key_version integer NOT NULL CHECK (key_version BETWEEN 1 AND 1000),
  last4       text NOT NULL CHECK (length(last4) BETWEEN 1 AND 4),
  created_by  uuid REFERENCES accounts (id) ON DELETE SET NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (org_id, provider)
);
SELECT app_enable_org_rls('org_ai_keys');
GRANT SELECT, INSERT, DELETE ON org_ai_keys TO kourassa_app;
GRANT UPDATE (label, base_url, model, ciphertext, nonce, key_version, last4, created_by, updated_at) ON org_ai_keys TO kourassa_app;

ALTER TABLE classes ADD COLUMN ai_org_key_enabled boolean NOT NULL DEFAULT false;
GRANT UPDATE (ai_org_key_enabled) ON classes TO kourassa_app;

-- +goose Down
REVOKE UPDATE (ai_org_key_enabled) ON classes FROM kourassa_app;
ALTER TABLE classes DROP COLUMN ai_org_key_enabled;
DROP TABLE org_ai_keys;
DROP TABLE professor_ai_keys;
