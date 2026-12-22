-- Final grades, apart from their publication (GF-T01, docs/specs/gradebook.md,
-- "Final, then published").
--
-- assessments.grades_final_at: when the professor added the column's marks
-- to the gradebook as final; null: provisional, the marks are saved and
-- shown to the professor but count in no average and no final. Publishing
-- to students (grades_published_at, 00058) is a separate switch: a column
-- may be final and not published, published and not final, both or none.
--
-- Until now every column counted in the professor's gradebook as soon as it
-- had marks: every existing row is final here (at its publication, else at
-- its creation), so nothing an existing gradebook shows changes. Columns
-- created from now on start provisional.

-- +goose Up
ALTER TABLE assessments ADD COLUMN grades_final_at timestamptz;
UPDATE assessments SET grades_final_at = coalesce(grades_published_at, created_at);
GRANT UPDATE (grades_final_at) ON assessments TO kourassa_app;

-- +goose Down
ALTER TABLE assessments DROP COLUMN grades_final_at;
