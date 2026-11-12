-- Gradebook (M3-T13): the cells a professor writes. grades holds a manual
-- column's cell, in the column's points; grade_overrides holds a
-- professor's override of any cell, quiz or manual: a value (on 20 for a
-- quiz, in the column's points for a manual column) or an excusal, with its
-- reason. Quiz cells are derived from attempts and the gradebook is computed
-- on read (docs/specs/gradebook.md). Org-scoped like the class (org RLS).
-- The routes that write them come with M3-T14.

-- +goose Up
CREATE TABLE grades (
  assessment_id uuid NOT NULL,
  member_id     uuid NOT NULL,
  org_id        uuid NOT NULL,
  class_id      uuid NOT NULL,
  -- In the column's points; at most its max_points (the API checks).
  value         numeric(7,3) NOT NULL CHECK (value >= 0),
  updated_by    uuid NOT NULL REFERENCES accounts (id),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (assessment_id, member_id),
  -- A column's cells go with it; a member's are a record (as attempts).
  FOREIGN KEY (assessment_id, class_id, org_id) REFERENCES assessments (id, class_id, org_id) ON DELETE CASCADE,
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id)
);
-- The gradebook reads a class's cells in one query.
CREATE INDEX grades_class_idx ON grades (class_id);
CREATE INDEX grades_member_idx ON grades (member_id);
SELECT app_enable_org_rls('grades');
-- No org, class, column or member change.
GRANT SELECT, INSERT, DELETE ON grades TO kourassa_app;
GRANT UPDATE (value, updated_by, updated_at) ON grades TO kourassa_app;

CREATE TABLE grade_overrides (
  assessment_id uuid NOT NULL,
  member_id     uuid NOT NULL,
  org_id        uuid NOT NULL,
  class_id      uuid NOT NULL,
  value         numeric(7,3) CHECK (value >= 0),
  excused       boolean NOT NULL DEFAULT false,
  reason        text NOT NULL CHECK (length(reason) BETWEEN 1 AND 500),
  updated_by    uuid NOT NULL REFERENCES accounts (id),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (assessment_id, member_id),
  -- Either a value or an excusal.
  CHECK (excused <> (value IS NOT NULL)),
  FOREIGN KEY (assessment_id, class_id, org_id) REFERENCES assessments (id, class_id, org_id) ON DELETE CASCADE,
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id)
);
CREATE INDEX grade_overrides_class_idx ON grade_overrides (class_id);
CREATE INDEX grade_overrides_member_idx ON grade_overrides (member_id);
SELECT app_enable_org_rls('grade_overrides');
GRANT SELECT, INSERT, DELETE ON grade_overrides TO kourassa_app;
GRANT UPDATE (value, excused, reason, updated_by, updated_at) ON grade_overrides TO kourassa_app;

-- +goose Down
DROP TABLE grade_overrides;
DROP TABLE grades;
