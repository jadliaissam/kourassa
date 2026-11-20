-- Drop-lowest per category (M10-T05): how many of a student's lowest counted
-- cells a category's average leaves out. 0 (the default) leaves everything
-- as it was. The server keeps it at most the category's columns less one and
-- the engine caps it per student, so one cell at least always counts
-- (docs/specs/grading.md).

-- +goose Up
ALTER TABLE grade_categories ADD COLUMN drop_lowest integer NOT NULL DEFAULT 0 CHECK (drop_lowest >= 0);
GRANT UPDATE (drop_lowest) ON grade_categories TO kourassa_app;

-- +goose Down
ALTER TABLE grade_categories DROP COLUMN drop_lowest;
