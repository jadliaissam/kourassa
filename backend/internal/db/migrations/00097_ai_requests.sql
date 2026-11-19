-- AI requests (M9-T02b, M9 decision 6). Spec: docs/specs/ai.md ("Request
-- pipeline").
--
-- One row per call a professor asks of a provider: the key test now, the
-- question generation and grading suggestions later (M9-T04, T05). A row is
-- written with its job in one transaction; the worker opens the key in
-- memory, calls the provider outside any transaction and settles the row.
-- It keeps ids, the provider, the model, a status, a stable error code and
-- the token counts: never a prompt, an answer, a student's text or the key.
--
-- Owner RLS on owner_id (the professor who asked). key_org_id (the org
-- whose key serves the request; named so as not to read as a tenancy
-- column) and class_id are set when key_source = 'org'; the admin's usage
-- per org (M9-T06) reads them through a definer.
-- key_id names the professor_ai_keys or org_ai_keys row (two tables, so no
-- foreign key); a key deleted meanwhile fails the request with ai_no_key.
--
-- app_stale_ai_requests: the sweeper's look-up across owners (ids only):
-- running for 5 minutes, or still queued after 10 (the job died or the
-- worker never ran it).
--
-- Data rights: a professor's requests go with the account (cascade); the
-- class and course links are cleared when those go. No student data.
-- key_org_id has no delete action: orgs are archived, never deleted.
-- Additive: a new table and function; older binaries never read them.

-- +goose Up
CREATE TABLE ai_requests (
  id            uuid PRIMARY KEY,
  owner_id      uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  key_org_id    uuid REFERENCES orgs (id),
  class_id      uuid REFERENCES classes (id) ON DELETE SET NULL,
  course_id     uuid REFERENCES courses (id) ON DELETE SET NULL,
  kind          text NOT NULL CHECK (kind IN ('key_test', 'generate', 'suggest')),
  key_source    text NOT NULL CHECK (key_source IN ('professor', 'org')),
  key_id        uuid NOT NULL,
  provider      text NOT NULL CHECK (provider IN ('openai', 'anthropic', 'gemini')),
  model         text NOT NULL CHECK (length(model) BETWEEN 1 AND 100),
  status        text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'done', 'failed')),
  error_code    text CHECK (error_code IS NULL OR error_code ~ '^[a-z_]{1,40}$'),
  provider_code text CHECK (provider_code IS NULL OR provider_code ~ '^[A-Za-z0-9_.-]{1,40}$'),
  tokens_in     integer NOT NULL DEFAULT 0 CHECK (tokens_in >= 0),
  tokens_out    integer NOT NULL DEFAULT 0 CHECK (tokens_out >= 0),
  created_at    timestamptz NOT NULL DEFAULT now(),
  started_at    timestamptz,
  finished_at   timestamptz,
  CHECK ((key_source = 'org') = (key_org_id IS NOT NULL)),
  CHECK ((status IN ('done', 'failed')) = (finished_at IS NOT NULL)),
  CHECK (status <> 'failed' OR error_code IS NOT NULL)
);
-- The professor's own list and month counts (M9-T06), newest first.
CREATE INDEX ai_requests_owner_idx ON ai_requests (owner_id, created_at DESC);
-- Open requests: the per-professor in-flight bound and the sweeper.
CREATE INDEX ai_requests_open_idx ON ai_requests (created_at) WHERE status IN ('queued', 'running');
CREATE INDEX ai_requests_class_idx ON ai_requests (class_id) WHERE class_id IS NOT NULL;
CREATE INDEX ai_requests_course_idx ON ai_requests (course_id) WHERE course_id IS NOT NULL;
SELECT app_enable_owner_rls('ai_requests');
GRANT SELECT ON ai_requests TO kourassa_app;
GRANT INSERT (id, owner_id, key_org_id, class_id, course_id, kind, key_source, key_id, provider, model) ON ai_requests TO kourassa_app;
GRANT UPDATE (model, status, error_code, provider_code, tokens_in, tokens_out, started_at, finished_at) ON ai_requests TO kourassa_app;

-- +goose StatementBegin
CREATE FUNCTION app_stale_ai_requests(p_now timestamptz, p_limit integer)
RETURNS TABLE (id uuid, owner_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT r.id, r.owner_id FROM ai_requests r
  WHERE r.status IN ('queued', 'running')
    -- p_now is the caller's clock (tests move it), never more than a minute ahead of the database's.
    AND ((r.status = 'running' AND r.started_at <= least(p_now, now() + interval '1 minute') - interval '5 minutes')
      OR (r.status = 'queued' AND r.created_at <= least(p_now, now() + interval '1 minute') - interval '10 minutes'))
  ORDER BY r.created_at
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_stale_ai_requests(timestamptz, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_stale_ai_requests(timestamptz, integer) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_stale_ai_requests(timestamptz, integer);
DROP TABLE ai_requests;
