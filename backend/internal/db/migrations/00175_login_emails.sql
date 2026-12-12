-- Login emails (LE-T01s, docs/specs/auth.md "Login emails"). A platform
-- admin adds a second address to a professor's or student's account; it signs
-- in with its own password, which its holder sets from a link sent to that
-- address, then changes from the account page. The signup (primary) address
-- stays on accounts.email and is never removed; the admin may change it on an
-- account without Google.
--
-- account_emails: platform table without RLS, like sessions and
-- password_resets: login looks an address up before any scope exists, and
-- the rows hold an account id, an address and a password hash. Queries name
-- the account or the address they act on.
--
-- One address, one account, across both tables (ACCOUNTS.md decision 1):
-- the unique index covers account_emails, and two triggers refuse an address
-- the other table holds, under a transaction lock on the address so two
-- concurrent writes cannot both pass. They raise unique_violation (23505),
-- which every path that creates an account or changes its address already
-- answers as "address taken".
--
-- password_resets.account_email_id: a link for a login email (NULL: the
-- primary). sessions.login_email_id: the login email a session signed in
-- with; removing that address ends its sessions (cascade).
--
-- accounts: a platform admin may update a student of the org its request
-- scopes (the admin's email change), like a professor already may.
--
-- app_account_home answers a platform admin's routes, which name an account
-- by id only, with its kind and institution (yes or no on existence).

-- +goose Up
CREATE TABLE account_emails (
  id          uuid PRIMARY KEY,
  account_id  uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  email       text NOT NULL CHECK (length(email) BETWEEN 3 AND 320),
  -- Set from the link sent to the address: no password, no sign-in.
  password_hash text,
  -- When a link sent to the address was used.
  verified_at timestamptz,
  -- The platform admin who added it.
  created_by  uuid REFERENCES accounts (id) ON DELETE SET NULL,
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX account_emails_email_key ON account_emails (lower(email));
CREATE INDEX account_emails_account_idx ON account_emails (account_id, created_at);
GRANT SELECT, INSERT, UPDATE, DELETE ON account_emails TO kourassa_app;

ALTER TABLE password_resets ADD COLUMN account_email_id uuid REFERENCES account_emails (id) ON DELETE CASCADE;
CREATE INDEX password_resets_account_email_idx ON password_resets (account_email_id) WHERE account_email_id IS NOT NULL;

ALTER TABLE sessions ADD COLUMN login_email_id uuid REFERENCES account_emails (id) ON DELETE CASCADE;
CREATE INDEX sessions_login_email_idx ON sessions (login_email_id) WHERE login_email_id IS NOT NULL;

-- Definers: they must see every account and every login email (students of
-- other institutions included) to refuse a taken address.
-- +goose StatementBegin
CREATE FUNCTION app_login_email_guard_accounts()
RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
BEGIN
  -- One of 256 locks per address (two-key form, its own key space): a bulk
  -- insert of many accounts takes at most 256 locks, not one per row.
  PERFORM pg_advisory_xact_lock(hashtext('login_email'), hashtext(lower(NEW.email)) & 255);
  IF EXISTS (SELECT 1 FROM account_emails e WHERE lower(e.email) = lower(NEW.email)) THEN
    RAISE EXCEPTION 'this address is a login email of an account'
      USING ERRCODE = 'unique_violation', CONSTRAINT = 'account_emails_email_key';
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION app_login_email_guard_emails()
RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
BEGIN
  -- One of 256 locks per address (two-key form, its own key space): a bulk
  -- insert of many accounts takes at most 256 locks, not one per row.
  PERFORM pg_advisory_xact_lock(hashtext('login_email'), hashtext(lower(NEW.email)) & 255);
  IF EXISTS (SELECT 1 FROM accounts a WHERE lower(a.email) = lower(NEW.email)) THEN
    RAISE EXCEPTION 'this address is the signup address of an account'
      USING ERRCODE = 'unique_violation', CONSTRAINT = 'accounts_email_key';
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd

CREATE TRIGGER accounts_login_email_guard BEFORE INSERT OR UPDATE OF email ON accounts
  FOR EACH ROW EXECUTE FUNCTION app_login_email_guard_accounts();
CREATE TRIGGER account_emails_guard BEFORE INSERT OR UPDATE OF email ON account_emails
  FOR EACH ROW EXECUTE FUNCTION app_login_email_guard_emails();

CREATE POLICY account_update_admin_student ON accounts FOR UPDATE TO kourassa_app
  USING (org_id IS NOT NULL AND org_id = app_org_id() AND app_role() = 'platform_admin')
  WITH CHECK (org_id IS NOT NULL AND org_id = app_org_id() AND app_role() = 'platform_admin');

-- Sign-in by a login email: the account it belongs to, with the same status
-- answer as app_student_logins (a staff deletion answers
-- 'deletion_scheduled'), in an institution that is not archived.
-- +goose StatementBegin
CREATE FUNCTION app_login_email(p_email text)
RETURNS TABLE (email_id uuid, account_id uuid, kind text, org_id uuid, password_hash text, status text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT e.id, a.id, a.kind, a.org_id, e.password_hash,
         CASE WHEN a.status = 'pending_deletion' AND a.deletion_source IS NOT NULL THEN 'deletion_scheduled' ELSE a.status END
  FROM account_emails e
  JOIN accounts a ON a.id = e.account_id
  LEFT JOIN orgs o ON o.id = a.org_id
  WHERE lower(e.email) = lower(p_email) AND a.kind IN ('professor', 'student')
    AND (a.org_id IS NULL OR o.archived_at IS NULL)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_login_email(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_login_email(text) TO kourassa_app;

-- +goose StatementBegin
CREATE FUNCTION app_account_home(p_id uuid)
RETURNS TABLE (kind text, org_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT a.kind, a.org_id FROM accounts a WHERE a.id = p_id
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_account_home(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_account_home(uuid) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_account_home(uuid);
DROP FUNCTION app_login_email(text);
DROP POLICY account_update_admin_student ON accounts;
DROP TRIGGER account_emails_guard ON account_emails;
DROP TRIGGER accounts_login_email_guard ON accounts;
DROP FUNCTION app_login_email_guard_emails();
DROP FUNCTION app_login_email_guard_accounts();
ALTER TABLE sessions DROP COLUMN login_email_id;
ALTER TABLE password_resets DROP COLUMN account_email_id;
DROP TABLE account_emails;
