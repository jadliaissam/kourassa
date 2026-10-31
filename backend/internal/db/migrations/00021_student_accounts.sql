-- Student accounts with email and password (M1-T04a). A student signs up
-- from a class's join link or code (the class fixes the org; one account per
-- org, ROADMAP 2.4), verifies the address with a 6-digit code or a link, and
-- logs in with email and password (a picker when the address has accounts in
-- several orgs). Google comes with M1-T04b. Spec: docs/specs/auth.md.

-- +goose Up
-- Platform table without RLS, like password_resets (00008): the link is
-- opened without a session (the token is the credential); rows hold only an
-- account id and hashes. A code or link works 30 minutes; a new one spends
-- the old ones.
CREATE TABLE email_verifications (
  id         uuid PRIMARY KEY,
  account_id uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  code_hash  bytea NOT NULL,
  token_hash bytea NOT NULL UNIQUE,
  attempts   integer NOT NULL DEFAULT 0,
  expires_at timestamptz NOT NULL,
  used_at    timestamptz,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX email_verifications_account ON email_verifications (account_id, created_at DESC);
GRANT SELECT, INSERT, UPDATE, DELETE ON email_verifications TO kourassa_app;

-- Signup knows only a join code: app_class_by_join_code() returns what the
-- signup page shows and the org the account goes to, for a class whose
-- joining is open. The code is the class's shareable key.
-- +goose StatementBegin
CREATE FUNCTION app_class_by_join_code(p_code text)
RETURNS TABLE (class_id uuid, org_id uuid, class_title text, org_name text, professor_name text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT c.id, c.org_id, c.title, o.name, a.display_name
  FROM classes c
  JOIN orgs o ON o.id = c.org_id
  JOIN accounts a ON a.id = c.owner_id
  WHERE c.join_code = upper(p_code) AND c.join_enabled AND c.archived_at IS NULL AND o.archived_at IS NULL
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_class_by_join_code(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_class_by_join_code(text) TO kourassa_app;

-- Login knows only an address: app_student_logins() returns the student
-- accounts with it (at most 5, active orgs), for the password check. Like
-- GetGlobalAccountByEmail for professors, it runs before any session.
-- +goose StatementBegin
CREATE FUNCTION app_student_logins(p_email text)
RETURNS TABLE (id uuid, org_id uuid, org_name text, password_hash text, status text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT a.id, a.org_id, o.name, a.password_hash, a.status
  FROM accounts a
  JOIN orgs o ON o.id = a.org_id
  WHERE a.kind = 'student' AND lower(a.email) = lower(p_email) AND o.archived_at IS NULL
  ORDER BY o.name, a.id
  LIMIT 5
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_student_logins(text) FROM PUBLIC;
-- The student lookup by address across orgs (login, forgot password).
CREATE INDEX accounts_student_email_idx ON accounts (lower(email)) WHERE org_id IS NOT NULL;
GRANT EXECUTE ON FUNCTION app_student_logins(text) TO kourassa_app;

-- +goose Down
DROP INDEX accounts_student_email_idx;
DROP FUNCTION app_student_logins(text);
DROP FUNCTION app_class_by_join_code(text);
DROP TABLE email_verifications;
