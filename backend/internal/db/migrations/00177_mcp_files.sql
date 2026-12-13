-- MCP connector exports (MCP-T02, docs/specs/mcp.md "Rules for every
-- tool": large files as a resource_link, 10 minutes, readable only with the
-- same grant). An export tool stores the file it made here; GET
-- /mcp/files/{token} (or resources/read on the same URI) answers it once,
-- to a bearer token of the same grant, before it expires.
--
-- Account RLS like the usage tables: the professor's own rows (the request
-- that made it and the one that reads it both run in the professor's
-- scope), plus the platform admin. The token is stored as its SHA-256 only.
--
-- Housekeeping: app_prune_mcp_files (definer, bounded) deletes files an
-- hour past their expiry, from the same mcp.prune task.
-- Additive.

-- +goose Up
CREATE TABLE mcp_files (
  id           uuid PRIMARY KEY,
  token_hash   bytea NOT NULL UNIQUE CHECK (length(token_hash) = 32),
  grant_id     uuid NOT NULL REFERENCES mcp_grants (id) ON DELETE CASCADE,
  account_id   uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  org_id       uuid NOT NULL REFERENCES orgs (id),
  tool         text NOT NULL CHECK (length(tool) BETWEEN 1 AND 80),
  filename     text NOT NULL CHECK (length(filename) BETWEEN 1 AND 255),
  content_type text NOT NULL CHECK (length(content_type) BETWEEN 1 AND 255),
  body         bytea NOT NULL CHECK (length(body) <= 10485760),
  created_at   timestamptz NOT NULL DEFAULT now(),
  expires_at   timestamptz NOT NULL,
  used_at      timestamptz
);
CREATE INDEX mcp_files_expires_idx ON mcp_files (expires_at);
CREATE INDEX mcp_files_grant_idx ON mcp_files (grant_id);
ALTER TABLE mcp_files ENABLE ROW LEVEL SECURITY;
ALTER TABLE mcp_files FORCE ROW LEVEL SECURITY;
CREATE POLICY mcp_files_own ON mcp_files TO kourassa_app
  USING (account_id = app_account_id())
  WITH CHECK (account_id = app_account_id());
CREATE POLICY mcp_files_admin ON mcp_files TO kourassa_app
  USING (app_role() = 'platform_admin')
  WITH CHECK (app_role() = 'platform_admin');
GRANT SELECT, INSERT, DELETE ON mcp_files TO kourassa_app;
GRANT UPDATE (used_at) ON mcp_files TO kourassa_app;

-- +goose StatementBegin
CREATE FUNCTION app_prune_mcp_files(p_limit integer) RETURNS integer
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  n integer;
BEGIN
  DELETE FROM mcp_files WHERE id IN (
    SELECT id FROM mcp_files WHERE expires_at < now() - interval '1 hour'
    ORDER BY expires_at LIMIT least(greatest(p_limit, 0), 10000));
  GET DIAGNOSTICS n = ROW_COUNT;
  RETURN n;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_prune_mcp_files(integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_prune_mcp_files(integer) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_prune_mcp_files(integer);
DROP TABLE mcp_files;
