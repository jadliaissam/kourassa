-- A signed-in professor's open invitations (invites for the account's
-- address in active orgs): the workspace lists them so an existing professor
-- can join from there, even after leaving the invite page without joining.
-- The request runs in the professor's active org, which cannot see another
-- org's invites, hence the definer function. Spec: docs/specs/invites.md.

-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION app_open_invites_for_email(p_email text, p_now timestamptz)
RETURNS TABLE (id uuid, org_id uuid, org_name text, expires_at timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT i.id, i.org_id, o.name, i.expires_at
  FROM invites i JOIN orgs o ON o.id = i.org_id
  WHERE lower(i.email) = lower(p_email) AND i.accepted_at IS NULL AND i.revoked_at IS NULL
    AND i.expires_at > p_now AND o.archived_at IS NULL
  ORDER BY i.created_at, i.id
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_open_invites_for_email(text, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_open_invites_for_email(text, timestamptz) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_open_invites_for_email(text, timestamptz);
