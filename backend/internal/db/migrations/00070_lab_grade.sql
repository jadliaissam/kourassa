-- Lab grade (M4-T07): a lab may be graded /20 in one of the class's
-- categories. Its grade is an ordinary manual column of the gradebook
-- (assessments of kind 'manual', 20 points) that names its lab: typing,
-- overrides, publication and withdrawal, rattrapage, the class's numbers,
-- the export and the student's Grades tab work on it unchanged. One column
-- per lab at most. The link is set at the column's creation and never
-- changes (no UPDATE grant); a lab deleted while it still has a column
-- leaves an ordinary manual column (SET NULL, a safety net: the API deletes
-- an empty column with its lab and refuses a lab whose column holds grades).
-- The class's purge deletes assessments before labs: unchanged. The lab's
-- category is the column's (no labs.category_id).
-- labs.closed_at: when the lab closed (the professor's close, the sweeper's
-- due close, its session's close), set in the closing statement and never
-- after; the column's empty cells count as 0 from it (or from the due date,
-- if earlier). Labs closed before this migration take their last change,
-- which their close was (a closed lab is not edited). Spec:
-- docs/specs/labs.md (Lab grade). Additive.

-- +goose Up
ALTER TABLE labs ADD COLUMN closed_at timestamptz;
UPDATE labs SET closed_at = updated_at WHERE state = 'closed';
ALTER TABLE labs ADD CONSTRAINT labs_closed_at_check CHECK ((state = 'closed') = (closed_at IS NOT NULL));
GRANT UPDATE (closed_at) ON labs TO kourassa_app;

ALTER TABLE assessments ADD COLUMN lab_id uuid;
ALTER TABLE assessments ADD CONSTRAINT assessments_lab_fkey
  FOREIGN KEY (lab_id, class_id, org_id) REFERENCES labs (id, class_id, org_id) ON DELETE SET NULL (lab_id);
ALTER TABLE assessments ADD CONSTRAINT assessments_lab_check
  CHECK (lab_id IS NULL OR (kind = 'manual' AND replaces_assessment_id IS NULL));
CREATE UNIQUE INDEX assessments_lab_idx ON assessments (lab_id) WHERE lab_id IS NOT NULL;

-- +goose Down
DROP INDEX assessments_lab_idx;
ALTER TABLE assessments DROP CONSTRAINT assessments_lab_check;
ALTER TABLE assessments DROP CONSTRAINT assessments_lab_fkey;
ALTER TABLE assessments DROP COLUMN lab_id;
REVOKE UPDATE (closed_at) ON labs FROM kourassa_app;
ALTER TABLE labs DROP CONSTRAINT labs_closed_at_check;
ALTER TABLE labs DROP COLUMN closed_at;
