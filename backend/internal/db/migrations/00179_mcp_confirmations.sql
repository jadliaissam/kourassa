-- MCP connector confirmations (MCP-T05, docs/specs/mcp.md "Confirmation of
-- risky actions"). A destructive tool, a tool that reaches students, or a
-- write that would change more than 20 rows runs in two steps: the first
-- call checks the arguments without writing and stores a confirmation here;
-- the second call must present it (the 2026-07-28 requestState next to the
-- client's elicitation answer, or the confirmation_token argument of the
-- older protocol versions). A confirmation is random, stored as its SHA-256
-- only, bound to the grant, the account, the org, the tool and the SHA-256
-- of the canonical arguments, valid 5 minutes and used once.
--
-- Account RLS like mcp_files: the professor's own rows (the call that makes
-- it and the call that uses it both run in the professor's scope), plus the
-- platform admin.
--
-- Housekeeping: app_prune_mcp_confirmations (definer, bounded) deletes
-- confirmations an hour past their expiry, from the mcp.prune task.
-- Additive.

-- +goose Up
CREATE TABLE mcp_confirmations (
  id          uuid PRIMARY KEY,
  token_hash  bytea NOT NULL UNIQUE CHECK (length(token_hash) = 32),
  grant_id    uuid NOT NULL REFERENCES mcp_grants (id) ON DELETE CASCADE,
  account_id  uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  org_id      uuid NOT NULL REFERENCES orgs (id),
  tool        text NOT NULL CHECK (length(tool) BETWEEN 1 AND 80),
  args_sha256 bytea NOT NULL CHECK (length(args_sha256) = 32),
  -- How the professor confirms: the client's form elicitation (2026-07-28)
  -- or the confirmation_token argument (2025-11-25, 2025-06-18).
  channel     text NOT NULL CHECK (channel IN ('elicitation', 'token')),
  preview     jsonb NOT NULL CHECK (jsonb_typeof(preview) = 'object' AND pg_column_size(preview) <= 16384),
  created_at  timestamptz NOT NULL DEFAULT now(),
  expires_at  timestamptz NOT NULL,
  used_at     timestamptz
);
CREATE INDEX mcp_confirmations_expires_idx ON mcp_confirmations (expires_at);
CREATE INDEX mcp_confirmations_grant_idx ON mcp_confirmations (grant_id);
ALTER TABLE mcp_confirmations ENABLE ROW LEVEL SECURITY;
ALTER TABLE mcp_confirmations FORCE ROW LEVEL SECURITY;
CREATE POLICY mcp_confirmations_own ON mcp_confirmations TO kourassa_app
  USING (account_id = app_account_id())
  WITH CHECK (account_id = app_account_id());
CREATE POLICY mcp_confirmations_admin ON mcp_confirmations TO kourassa_app
  USING (app_role() = 'platform_admin')
  WITH CHECK (app_role() = 'platform_admin');
GRANT SELECT, INSERT, DELETE ON mcp_confirmations TO kourassa_app;
GRANT UPDATE (used_at) ON mcp_confirmations TO kourassa_app;

-- +goose StatementBegin
CREATE FUNCTION app_prune_mcp_confirmations(p_limit integer) RETURNS integer
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  n integer;
BEGIN
  DELETE FROM mcp_confirmations WHERE id IN (
    SELECT id FROM mcp_confirmations WHERE expires_at < now() - interval '1 hour'
    ORDER BY expires_at LIMIT least(greatest(p_limit, 0), 10000));
  GET DIAGNOSTICS n = ROW_COUNT;
  RETURN n;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_prune_mcp_confirmations(integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_prune_mcp_confirmations(integer) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_prune_mcp_confirmations(integer);
DROP TABLE mcp_confirmations;
