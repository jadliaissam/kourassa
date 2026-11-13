-- Rattrapage (M3-T15): a manual column of the gradebook may be the
-- rattrapage of another column of the same class (a manual column, or a
-- closed quiz). Its grades combine with that column's by the class's rule
-- (classes.grading_config.rattrapage_rule; docs/specs/gradebook.md): it has
-- no category and no date of its own, and one column has one rattrapage at
-- most. The link is set at creation and never changes (no UPDATE grant).
-- A column that has a rattrapage is not deleted before it (the API says so).

-- +goose Up
ALTER TABLE assessments ADD COLUMN replaces_assessment_id uuid;
ALTER TABLE assessments ADD CONSTRAINT assessments_replaces_fkey
  FOREIGN KEY (replaces_assessment_id, class_id, org_id) REFERENCES assessments (id, class_id, org_id);
ALTER TABLE assessments ADD CONSTRAINT assessments_rattrapage_check
  CHECK (replaces_assessment_id IS NULL
    OR (kind = 'manual' AND replaces_assessment_id <> id AND category_id IS NULL AND closes_at IS NULL));
CREATE UNIQUE INDEX assessments_replaces_idx ON assessments (replaces_assessment_id) WHERE replaces_assessment_id IS NOT NULL;

-- +goose Down
DROP INDEX assessments_replaces_idx;
ALTER TABLE assessments DROP CONSTRAINT assessments_rattrapage_check;
ALTER TABLE assessments DROP CONSTRAINT assessments_replaces_fkey;
ALTER TABLE assessments DROP COLUMN replaces_assessment_id;
