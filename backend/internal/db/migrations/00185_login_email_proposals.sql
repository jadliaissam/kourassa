-- Login emails from an official list (docs/specs/auth.md "From an official
-- list"). When a professor confirms a match, the list's address is added to
-- the student's account as a proposal: it signs in, and takes a reset link,
-- only once the student accepts it on the account page. The professor writes
-- the list, so the address is not the student's word until then. Refusing
-- deletes the login email (its row cascades here).
--
-- account_email_proposals: platform table without RLS, like account_emails:
-- one row per login email that waits for its account's yes.
--
-- app_login_email skips a proposed address: sign-in and the forgotten
-- password link answer as for an unknown address.

-- +goose Up
CREATE TABLE account_email_proposals (
  email_id   uuid PRIMARY KEY REFERENCES account_emails (id) ON DELETE CASCADE,
  created_at timestamptz NOT NULL DEFAULT now()
);
GRANT SELECT, INSERT, DELETE ON account_email_proposals TO kourassa_app;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_login_email(p_email text)
RETURNS TABLE (email_id uuid, account_id uuid, kind text, org_id uuid, password_hash text, status text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT e.id, a.id, a.kind, a.org_id, e.password_hash,
         CASE WHEN a.status = 'pending_deletion' AND a.deletion_source IS NOT NULL THEN 'deletion_scheduled' ELSE a.status END
  FROM account_emails e
  JOIN accounts a ON a.id = e.account_id
  LEFT JOIN orgs o ON o.id = a.org_id
  WHERE lower(e.email) = lower(p_email) AND a.kind IN ('professor', 'student')
    AND (a.org_id IS NULL OR o.archived_at IS NULL)
    AND NOT EXISTS (SELECT 1 FROM account_email_proposals p WHERE p.email_id = e.id)
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_login_email(p_email text)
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
DROP TABLE account_email_proposals;
