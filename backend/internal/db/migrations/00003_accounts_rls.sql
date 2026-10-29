-- Row-level security on accounts (carried from the M0-T03 review). Students are
-- org-scoped personal data; professors and platform admins (org_id NULL) are
-- global identities that login resolves before any scope exists, so their rows
-- stay readable without one. A student row is visible only inside its org (or
-- to the account itself). See docs/specs/db-tenancy.md.

-- +goose Up
ALTER TABLE accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE accounts FORCE ROW LEVEL SECURITY;
CREATE POLICY account_scope ON accounts TO kourassa_app
  USING (org_id IS NULL OR org_id = app_org_id() OR id = app_account_id())
  WITH CHECK (org_id IS NULL OR org_id = app_org_id() OR id = app_account_id());

-- +goose Down
DROP POLICY account_scope ON accounts;
ALTER TABLE accounts NO FORCE ROW LEVEL SECURITY;
ALTER TABLE accounts DISABLE ROW LEVEL SECURITY;
