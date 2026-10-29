-- Tighten writes on accounts (carried from the M0-T04 review). 00003 gave one
-- policy for every command, so any scope could update or delete a professor's
-- row (org_id NULL), forge a platform admin, or change its own kind.
--
-- Reads stay as before (login looks global rows up with no scope). Writes:
--   insert  platform admin: global rows; anyone: a professor row (invite
--           acceptance, authorized by the invite token in the app); inside an
--           org scope: a student of that org. Never a platform_admin row
--           unless the scope is the platform admin's.
--   update/delete  the account itself, a student of the scoped org (professor
--           scope only: a student cannot touch a classmate), or (platform
--           admin) a global row. A password reset runs in the account's own
--           scope after the reset token is verified.
-- Column grants stop an account from changing id, kind, org_id or created_at.

-- +goose Up
DROP POLICY account_scope ON accounts;

CREATE POLICY account_select ON accounts FOR SELECT TO kourassa_app
  USING (org_id IS NULL OR org_id = app_org_id() OR id = app_account_id());

CREATE POLICY account_insert ON accounts FOR INSERT TO kourassa_app
  WITH CHECK (
    (org_id IS NULL AND app_role() = 'platform_admin')
    OR (org_id IS NULL AND kind = 'professor')
    OR (org_id IS NOT NULL AND kind = 'student' AND org_id = app_org_id()));

CREATE POLICY account_update ON accounts FOR UPDATE TO kourassa_app
  USING (id = app_account_id() OR (org_id IS NOT NULL AND org_id = app_org_id() AND app_role() = 'professor')
         OR (org_id IS NULL AND app_role() = 'platform_admin'))
  WITH CHECK (id = app_account_id() OR (org_id IS NOT NULL AND org_id = app_org_id() AND app_role() = 'professor')
         OR (org_id IS NULL AND app_role() = 'platform_admin'));

CREATE POLICY account_delete ON accounts FOR DELETE TO kourassa_app
  USING (id = app_account_id() OR (org_id IS NOT NULL AND org_id = app_org_id() AND app_role() = 'professor')
         OR (org_id IS NULL AND app_role() = 'platform_admin'));

REVOKE UPDATE ON accounts FROM kourassa_app;
GRANT UPDATE (email, email_verified_at, password_hash, google_sub, display_name, locale, theme, phone,
              photo_file_id, status, deletion_requested_at, last_seen_at) ON accounts TO kourassa_app;

-- +goose Down
REVOKE UPDATE ON accounts FROM kourassa_app;
GRANT UPDATE ON accounts TO kourassa_app;
DROP POLICY account_delete ON accounts;
DROP POLICY account_update ON accounts;
DROP POLICY account_insert ON accounts;
DROP POLICY account_select ON accounts;
CREATE POLICY account_scope ON accounts TO kourassa_app
  USING (org_id IS NULL OR org_id = app_org_id() OR id = app_account_id())
  WITH CHECK (org_id IS NULL OR org_id = app_org_id() OR id = app_account_id());
