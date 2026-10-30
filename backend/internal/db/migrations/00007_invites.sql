-- Professor invites (ROADMAP M0-T12). Design: docs/specs/invites.md.
--
-- Org-scoped, standard org RLS; the platform admin manages them in a scope
-- set to the org in the URL (like academic years). The person opening an
-- invite link has no session and no org scope, so the token is looked up
-- through app_invite_by_token(): a SECURITY DEFINER function that finds one
-- invite by the SHA-256 of its token and returns only what the invite page
-- needs. Nothing else of the table is reachable without a scope.

-- +goose Up
CREATE TABLE invites (
  id          uuid PRIMARY KEY,
  org_id      uuid NOT NULL REFERENCES orgs (id),
  email       text NOT NULL CHECK (length(email) BETWEEN 3 AND 254),
  -- The language of the invite email (and of the acceptance page).
  locale      text NOT NULL CHECK (locale IN ('fr', 'ar')),
  token_hash  bytea NOT NULL UNIQUE,
  expires_at  timestamptz NOT NULL,
  accepted_at timestamptz,
  revoked_at  timestamptz,
  invited_by  uuid NOT NULL REFERENCES accounts (id),
  -- A resend revokes the old invite and creates this one.
  replaces    uuid REFERENCES invites (id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  CHECK (accepted_at IS NULL OR revoked_at IS NULL)
);
-- At most one open invite per address and org (an expired one counts as open
-- until it is resent or revoked).
CREATE UNIQUE INDEX invites_open_email_key ON invites (org_id, lower(email))
  WHERE accepted_at IS NULL AND revoked_at IS NULL;
CREATE INDEX invites_org_created ON invites (org_id, created_at DESC);

SELECT app_enable_org_rls('invites');
GRANT SELECT, INSERT, UPDATE ON invites TO kourassa_app;
-- The definer function runs as the table owner. A superuser owner bypasses
-- RLS anyway; this policy keeps the lookup working if the owner is ever a
-- plain role (FORCE subjects the owner to the policies, which otherwise only
-- name kourassa_app). It grants the owner nothing it does not already own.
CREATE POLICY invite_token_lookup ON invites FOR SELECT TO CURRENT_USER USING (true);

-- +goose StatementBegin
CREATE FUNCTION app_invite_by_token(p_hash bytea)
RETURNS TABLE (id uuid, org_id uuid, email text, locale text, expires_at timestamptz,
               accepted_at timestamptz, revoked_at timestamptz, org_name text, org_archived boolean)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT i.id, i.org_id, i.email, i.locale, i.expires_at, i.accepted_at, i.revoked_at,
         o.name, o.archived_at IS NOT NULL
  FROM invites i JOIN orgs o ON o.id = i.org_id
  WHERE i.token_hash = p_hash
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_invite_by_token(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_invite_by_token(bytea) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_invite_by_token(bytea);
DROP TABLE invites;
