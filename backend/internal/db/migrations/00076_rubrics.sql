-- Rubrics (M5-T03a): the professor's own grading grids, criteria × levels
-- with points. Account-owned like courses (owner RLS, no org): one rubric is
-- reusable across classes and orgs. The criteria are one validated JSON
-- document, in display order (the array order is the reorder):
--   [{"id", "title", "description",
--     "levels": [{"id", "title", "description", "points"}]}]
-- The server is the authority on its shape and bounds (docs/specs/rubrics.md);
-- the checks here are a backstop. rev counts the saves (optimistic
-- concurrency). The total is derived from the criteria, never stored.
-- Attaching one to an assessment or a question copies it (M5-T03b): a
-- rubric can be deleted at any time. Additive.

-- +goose Up
CREATE TABLE rubrics (
  id          uuid PRIMARY KEY,
  owner_id    uuid NOT NULL REFERENCES accounts (id),
  title       text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
  description text NOT NULL DEFAULT '' CHECK (length(description) <= 2000),
  criteria    jsonb NOT NULL CHECK (jsonb_typeof(criteria) = 'array'
                                    AND jsonb_array_length(criteria) BETWEEN 1 AND 20
                                    AND pg_column_size(criteria) <= 1048576),
  rev         integer NOT NULL DEFAULT 1 CHECK (rev >= 1),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now()
);
-- The owner's list, most recently updated first.
CREATE INDEX rubrics_owner_idx ON rubrics (owner_id, updated_at DESC, id DESC);

SELECT app_enable_owner_rls('rubrics');

-- No owner change.
GRANT SELECT, INSERT, DELETE ON rubrics TO kourassa_app;
GRANT UPDATE (title, description, criteria, rev, updated_at) ON rubrics TO kourassa_app;

-- +goose Down
DROP TABLE rubrics;
