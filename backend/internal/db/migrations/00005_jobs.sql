-- Background jobs (ROADMAP M0-T09): a Postgres-backed queue claimed with
-- FOR UPDATE SKIP LOCKED. Design and states: docs/specs/jobs.md.
--
-- Platform table, no RLS: a job is not tenant data, it is work for the worker,
-- which runs without any org scope. The request role must INSERT (enqueue in
-- the caller's transaction, transactional-outbox style) and the worker, which
-- shares the request pool, must claim, update and delete, so kourassa_app gets
-- full DML. Payloads therefore must not hold more than the job needs, and
-- finished jobs are deleted (see docs/specs/db-tenancy.md).

-- +goose Up
CREATE TABLE jobs (
  id           uuid PRIMARY KEY,
  kind         text NOT NULL CHECK (kind ~ '^[a-z][a-z0-9_.]{0,63}$'),
  payload      jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(payload) = 'object'),
  -- queued: waiting for run_at. running: claimed, locked_until is the lease.
  -- dead: out of attempts (or failed permanently); kept for inspection. A
  -- finished job is deleted, so there is no done state.
  state        text NOT NULL DEFAULT 'queued' CHECK (state IN ('queued', 'running', 'dead')),
  run_at       timestamptz NOT NULL,
  attempts     integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
  max_attempts integer NOT NULL DEFAULT 8 CHECK (max_attempts BETWEEN 1 AND 100),
  locked_until timestamptz,
  locked_by    text,
  last_error   text,
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  CHECK ((state = 'running') = (locked_until IS NOT NULL))
);
-- The claim looks at due queued jobs and at running jobs whose lease expired.
CREATE INDEX jobs_due_idx ON jobs (run_at) WHERE state = 'queued';
CREATE INDEX jobs_lease_idx ON jobs (locked_until) WHERE state = 'running';
CREATE INDEX jobs_dead_idx ON jobs (updated_at) WHERE state = 'dead';

GRANT SELECT, INSERT, UPDATE, DELETE ON jobs TO kourassa_app;

-- +goose Down
DROP TABLE jobs;
