-- Read-only impersonation (ROADMAP M0-T20). Design: docs/specs/impersonation.md.
--
-- sessions.reauthenticated_at: when the session's account last proved its
-- identity again (password now, Google later); starting an impersonation
-- needs one within the last 5 minutes and spends it.
--
-- sessions.parent_session_id: an impersonation session's parent is the
-- admin's own session; deleting the parent (logout, device revoke, reset,
-- the sweeper's expiry purge) deletes the impersonation with it.
--
-- impersonations: one row per started impersonation, kept for good like the
-- audit log (no foreign keys, so deleting an account never touches it). The
-- reason is free text typed by the admin, which audit_log.meta must not hold
-- (IDs and numbers only): the audit rows carry this row's id instead. Only
-- the platform admin reads or writes it.

-- +goose Up
ALTER TABLE sessions ADD COLUMN reauthenticated_at timestamptz;
ALTER TABLE sessions ADD COLUMN parent_session_id uuid REFERENCES sessions (id) ON DELETE CASCADE;
CREATE INDEX sessions_parent_idx ON sessions (parent_session_id) WHERE parent_session_id IS NOT NULL;

CREATE TABLE impersonations (
  id         uuid PRIMARY KEY,
  admin_id   uuid NOT NULL,
  account_id uuid NOT NULL,
  org_id     uuid NOT NULL,
  session_id uuid NOT NULL,
  reason     text NOT NULL CHECK (char_length(reason) BETWEEN 1 AND 500),
  started_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX impersonations_account_idx ON impersonations (account_id, started_at DESC);

GRANT SELECT, INSERT ON impersonations TO kourassa_app;
ALTER TABLE impersonations ENABLE ROW LEVEL SECURITY;
ALTER TABLE impersonations FORCE ROW LEVEL SECURITY;
CREATE POLICY admin_only ON impersonations TO kourassa_app
  USING (app_role() = 'platform_admin')
  WITH CHECK (app_role() = 'platform_admin');

-- +goose Down
DROP TABLE impersonations;
ALTER TABLE sessions DROP COLUMN parent_session_id;
ALTER TABLE sessions DROP COLUMN reauthenticated_at;
