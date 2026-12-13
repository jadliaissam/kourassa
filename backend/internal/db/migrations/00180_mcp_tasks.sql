-- MCP connector long jobs (MCP-T07, docs/specs/mcp.md "Long jobs (Tasks
-- extension)"). A task-capable tool called by a client that takes tasks
-- (2026-07-28: the io.modelcontextprotocol/tasks extension; 2025-11-25: a
-- task-augmented tools/call) answers a task handle at once; the work runs on
-- the jobs queue (job mcp.task, payload ids only) and the client polls
-- tasks/get. A task row is bound to the grant, the account and the org: the
-- task id (random, version 4) of another grant is not found.
--
-- args holds the call's arguments until the task settles (then emptied);
-- result is the tool's CallToolResult (completed, isError included), error
-- the JSON-RPC error of a failed task; progress the ids a resumed run needs
-- (an AI request, a roster draft). cancellable turns false right before an
-- irreversible write (a roster commit), after which a cancel is refused.
--
-- Account RLS like mcp_files: the professor's own rows (the call that makes
-- it, the polls and the job all run in the professor's scope), plus the
-- platform admin. No DELETE for the app role: app_prune_mcp_tasks (definer,
-- bounded, from the mcp.prune task) fails tasks left working past their run
-- bound and deletes tasks past their ttl.
--
-- roster_imports.file_id becomes nullable: roster_import's CSV or rows come
-- in the call, not through an uploaded file (POST
-- /app/classes/{id}/roster-imports/inline). Additive (a NOT NULL relaxed).
-- Inline drafts left unused an hour are pruned (app_prune_roster_drafts).

-- +goose Up
CREATE TABLE mcp_tasks (
  id               uuid PRIMARY KEY,
  grant_id         uuid NOT NULL REFERENCES mcp_grants (id) ON DELETE CASCADE,
  account_id       uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  org_id           uuid NOT NULL REFERENCES orgs (id),
  client_id        text NOT NULL CHECK (length(client_id) BETWEEN 1 AND 255),
  protocol_version text NOT NULL CHECK (protocol_version IN ('2026-07-28', '2025-11-25')),
  tool             text NOT NULL CHECK (length(tool) BETWEEN 1 AND 80),
  args             jsonb NOT NULL CHECK (jsonb_typeof(args) = 'object' AND pg_column_size(args) <= 2097152),
  args_sha256      bytea NOT NULL CHECK (length(args_sha256) = 32),
  locale           text NOT NULL CHECK (length(locale) BETWEEN 2 AND 10),
  status           text NOT NULL DEFAULT 'working'
                     CHECK (status IN ('working', 'input_required', 'completed', 'failed', 'cancelled')),
  status_message   text CHECK (length(status_message) <= 500),
  result           jsonb CHECK (jsonb_typeof(result) = 'object' AND pg_column_size(result) <= 4194304),
  error            jsonb CHECK (jsonb_typeof(error) = 'object'),
  progress         jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(progress) = 'object' AND pg_column_size(progress) <= 4096),
  cancellable      boolean NOT NULL DEFAULT true,
  runs             integer NOT NULL DEFAULT 0 CHECK (runs >= 0),
  ttl_ms           integer NOT NULL CHECK (ttl_ms BETWEEN 60000 AND 86400000),
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),
  expires_at       timestamptz NOT NULL,
  CHECK ((status = 'completed') = (result IS NOT NULL)),
  CHECK ((status = 'failed') = (error IS NOT NULL))
);
CREATE INDEX mcp_tasks_grant_idx ON mcp_tasks (grant_id, created_at DESC, id DESC);
CREATE INDEX mcp_tasks_working_idx ON mcp_tasks (account_id) WHERE status = 'working';
CREATE INDEX mcp_tasks_stale_idx ON mcp_tasks (updated_at) WHERE status = 'working';
CREATE INDEX mcp_tasks_expires_idx ON mcp_tasks (expires_at);
ALTER TABLE mcp_tasks ENABLE ROW LEVEL SECURITY;
ALTER TABLE mcp_tasks FORCE ROW LEVEL SECURITY;
CREATE POLICY mcp_tasks_own ON mcp_tasks TO kourassa_app
  USING (account_id = app_account_id())
  WITH CHECK (account_id = app_account_id());
CREATE POLICY mcp_tasks_admin ON mcp_tasks TO kourassa_app
  USING (app_role() = 'platform_admin')
  WITH CHECK (app_role() = 'platform_admin');
GRANT SELECT, INSERT ON mcp_tasks TO kourassa_app;
GRANT UPDATE (status, status_message, result, error, progress, cancellable, runs, args, updated_at) ON mcp_tasks TO kourassa_app;

-- +goose StatementBegin
CREATE FUNCTION app_prune_mcp_tasks(p_limit integer, p_stale_s integer, p_unstarted_s integer) RETURNS integer
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  lim integer := least(greatest(p_limit, 0), 10000);
  n integer;
  m integer;
  u integer;
BEGIN
  -- A task that started (runs > 0) and is still working past its run
  -- bound was interrupted (a worker that died): it fails, its arguments go.
  UPDATE mcp_tasks SET status = 'failed', args = '{}', updated_at = now(),
    status_message = 'The task was interrupted before it finished.',
    error = jsonb_build_object('code', -32603, 'message', 'The task was interrupted before it finished.')
  WHERE id IN (
    SELECT id FROM mcp_tasks WHERE status = 'working' AND runs > 0 AND updated_at < now() - make_interval(secs => greatest(p_stale_s, 60))
    ORDER BY updated_at LIMIT lim);
  GET DIAGNOSTICS m = ROW_COUNT;
  -- A task never started (its job never claimed, or kept waiting behind
  -- the professor's running tasks) past p_unstarted_s after its creation.
  UPDATE mcp_tasks SET status = 'failed', args = '{}', updated_at = now(),
    status_message = 'The task was not started in time: call the tool again.',
    error = jsonb_build_object('code', -32603, 'message', 'The task was not started in time: call the tool again.')
  WHERE id IN (
    SELECT id FROM mcp_tasks WHERE status = 'working' AND runs = 0 AND created_at < now() - make_interval(secs => greatest(p_unstarted_s, 60))
    ORDER BY created_at LIMIT lim);
  GET DIAGNOSTICS u = ROW_COUNT;
  DELETE FROM mcp_tasks WHERE id IN (
    SELECT id FROM mcp_tasks WHERE expires_at < now() ORDER BY expires_at LIMIT lim);
  GET DIAGNOSTICS n = ROW_COUNT;
  RETURN greatest(n, m, u);
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_prune_mcp_tasks(integer, integer, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_prune_mcp_tasks(integer, integer, integer) TO kourassa_app;

-- roster_import's inline drafts (no file) left unused: a draft or a
-- discarded draft an hour old holds the list's names and emails for
-- nothing. Bounded batch, from the mcp.prune task; a draft an entry points
-- to (never: only a commit makes them) is kept.
-- +goose StatementBegin
CREATE FUNCTION app_prune_roster_drafts(p_limit integer, p_age_s integer) RETURNS integer
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  n integer;
BEGIN
  DELETE FROM roster_imports i WHERE i.id IN (
    SELECT d.id FROM roster_imports d
    WHERE d.file_id IS NULL AND d.state IN ('draft', 'discarded') AND d.created_at < now() - make_interval(secs => greatest(p_age_s, 600))
      AND NOT EXISTS (SELECT 1 FROM roster_entries e WHERE e.import_id = d.id)
    ORDER BY d.created_at LIMIT least(greatest(p_limit, 0), 10000));
  GET DIAGNOSTICS n = ROW_COUNT;
  RETURN n;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_prune_roster_drafts(integer, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_prune_roster_drafts(integer, integer) TO kourassa_app;
CREATE INDEX roster_imports_inline_draft_idx ON roster_imports (created_at) WHERE file_id IS NULL AND state IN ('draft', 'discarded');

ALTER TABLE roster_imports ALTER COLUMN file_id DROP NOT NULL;

-- +goose Down
-- roster_imports.file_id stays nullable: drafts made inline may exist, and
-- their entries point to them.
DROP INDEX roster_imports_inline_draft_idx;
DROP FUNCTION app_prune_roster_drafts(integer, integer);
DROP FUNCTION app_prune_mcp_tasks(integer, integer, integer);
DROP TABLE mcp_tasks;
