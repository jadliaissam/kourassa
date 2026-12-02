-- The automatic release's look-up of armed manual columns (UX11-T01s,
-- docs/specs/gradebook.md "Manual columns, automatically"): few rows at any
-- time, null for all at creation. Built CONCURRENTLY outside a transaction,
-- so writes to assessments are never blocked while the table is read.
-- IF NOT EXISTS: a run interrupted half-way is resumed by dropping the invalid
-- index by hand first. Additive; Down drops it.

-- +goose NO TRANSACTION

-- +goose Up
CREATE INDEX CONCURRENTLY IF NOT EXISTS assessments_grades_auto_idx ON assessments (grades_auto_at) WHERE grades_auto_at IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS assessments_grades_auto_idx;
