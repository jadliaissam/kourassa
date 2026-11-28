-- Google sign-in for students (G-T02s). A Google identity belongs to one
-- account across the platform, and the callback finds a student by it, or an
-- open professor invitation by address, before any session exists. Spec:
-- docs/specs/auth.md "Google sign-in".

-- +goose Up
CREATE UNIQUE INDEX accounts_google_sub_key ON accounts (google_sub) WHERE google_sub IS NOT NULL;
-- The new index serves the lookups by identity.
DROP INDEX accounts_global_google_key;
DROP INDEX accounts_org_google_key;

-- Like app_student_logins: active institutions only, and a deletion the staff
-- scheduled answers 'deletion_scheduled'.
-- +goose StatementBegin
CREATE FUNCTION app_student_by_google_sub(p_sub text)
RETURNS TABLE (id uuid, org_id uuid, status text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT a.id, a.org_id,
         CASE WHEN a.status = 'pending_deletion' AND a.deletion_source IS NOT NULL THEN 'deletion_scheduled' ELSE a.status END
  FROM accounts a
  JOIN orgs o ON o.id = a.org_id
  WHERE a.kind = 'student' AND a.google_sub = p_sub AND o.archived_at IS NULL
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_student_by_google_sub(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_student_by_google_sub(text) TO kourassa_app;

-- Yes or no only: an invited professor must not become a student.
-- +goose StatementBegin
CREATE FUNCTION app_email_has_open_invite(p_email text, p_now timestamptz)
RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT EXISTS (SELECT 1 FROM invites i JOIN orgs o ON o.id = i.org_id
                 WHERE lower(i.email) = lower(p_email) AND i.accepted_at IS NULL AND i.revoked_at IS NULL
                   AND i.expires_at > p_now AND o.archived_at IS NULL)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_email_has_open_invite(text, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_email_has_open_invite(text, timestamptz) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_email_has_open_invite(text, timestamptz);
DROP FUNCTION app_student_by_google_sub(text);
CREATE UNIQUE INDEX accounts_global_google_key ON accounts (google_sub) WHERE org_id IS NULL AND google_sub IS NOT NULL;
CREATE UNIQUE INDEX accounts_org_google_key ON accounts (org_id, google_sub) WHERE org_id IS NOT NULL AND google_sub IS NOT NULL;
DROP INDEX accounts_google_sub_key;
