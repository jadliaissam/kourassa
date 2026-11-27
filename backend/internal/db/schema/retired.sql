-- Columns the code no longer reads or writes, still in the database.
--
-- sqlc reads this file after internal/db/migrations (sqlc.yaml) and never
-- runs it: goose does not see it. A column is retired here for one release
-- first, so the generated queries name it nowhere (sqlc expands SELECT * and
-- RETURNING * from this schema) while the database keeps it; a rollback to
-- that release's code then still works after the next release drops it.
-- When a later migration drops the column, remove its line here (sqlc would
-- refuse to drop it twice).

-- The students' AI notice (M9-T07, migration 00099), removed by AI-T01s
-- (docs/specs/ai.md "Class AI settings"): NOT NULL DEFAULT true, so the
-- inserts that do not name it still work. Dropped in the following release.
ALTER TABLE classes DROP COLUMN ai_notice_enabled;
