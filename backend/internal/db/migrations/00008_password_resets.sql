-- Password resets (ROADMAP M0-T14). Design: docs/specs/auth.md.
--
-- Platform table, no RLS, like sessions: the request that uses a reset token
-- has no session and no scope (the token is the credential), and rows hold
-- only an account id and a token hash. Links work 30 minutes, once.

-- +goose Up
CREATE TABLE password_resets (
  id          uuid PRIMARY KEY,
  account_id  uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  token_hash  bytea NOT NULL UNIQUE,
  expires_at  timestamptz NOT NULL,
  used_at     timestamptz,
  -- Who asked: the account itself (NULL) or the platform admin.
  requested_by uuid REFERENCES accounts (id) ON DELETE SET NULL,
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX password_resets_account ON password_resets (account_id, created_at DESC);

GRANT SELECT, INSERT, UPDATE, DELETE ON password_resets TO kourassa_app;

-- +goose Down
DROP TABLE password_resets;
