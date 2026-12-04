-- Rubric uses (UX12-T05s, docs/specs/rubrics.md "Uses, import and
-- templates"): the library's list counts the snapshots that name each rubric
-- (rubric->>'source_id') on the owner's assignments of the active org and
-- on the owner's questions. Partial indexes: only items with a rubric. Built
-- CONCURRENTLY outside a transaction, so writes are never blocked while the
-- tables are read. IF NOT EXISTS: a run interrupted half-way is resumed by
-- dropping the invalid index by hand first. Additive; Down drops them.

-- +goose NO TRANSACTION

-- +goose Up
CREATE INDEX CONCURRENTLY IF NOT EXISTS assignments_rubric_source_idx ON assignments (org_id, (rubric->>'source_id')) WHERE rubric IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS questions_rubric_source_idx ON questions (owner_id, (rubric->>'source_id')) WHERE rubric IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS questions_rubric_source_idx;
DROP INDEX CONCURRENTLY IF EXISTS assignments_rubric_source_idx;
