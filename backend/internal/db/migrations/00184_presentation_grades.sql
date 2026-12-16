-- Presentations in the gradebook (PR-T05, docs/specs/presentations.md,
-- "Gradebook"). A presentation may feed a manual column of its class's
-- gradebook (20 points): presentations.assessment_id names it. Several
-- presentations may feed one column (one "Exposés" column for every group).
-- The column's cells are not stored: the gradebook computes each assigned
-- student's mark on 20 from their presentation marks when it reads them
-- (no grades rows). Overrides, the final switch (00183), publication,
-- rattrapage, the export and the student's Grades tab are the manual
-- column's, unchanged.
--
-- The link is cleared when the column goes (SET NULL on assessment_id only:
-- the gradebook's delete of a manual column, the class's purge). The API
-- links only a column that is already a presentation column, or one it
-- creates for the purpose.
--
-- Additive: a new nullable column, a grant and an index; older binaries
-- never read it.

-- +goose Up
ALTER TABLE presentations ADD COLUMN assessment_id uuid;
ALTER TABLE presentations ADD CONSTRAINT presentations_assessment_fkey
  FOREIGN KEY (assessment_id, class_id, org_id) REFERENCES assessments (id, class_id, org_id) ON DELETE SET NULL (assessment_id);
-- The gradebook's read (a column's presentations) and the FK's action.
CREATE INDEX presentations_assessment_idx ON presentations (assessment_id) WHERE assessment_id IS NOT NULL;
GRANT UPDATE (assessment_id) ON presentations TO kourassa_app;

-- +goose Down
REVOKE UPDATE (assessment_id) ON presentations FROM kourassa_app;
DROP INDEX presentations_assessment_idx;
ALTER TABLE presentations DROP CONSTRAINT presentations_assessment_fkey;
ALTER TABLE presentations DROP COLUMN assessment_id;
