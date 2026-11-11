-- Grade categories (M3-T04): the groups of a class's assessments (quizzes,
-- exam, practical work…), each with a weight. Weights are relative: a
-- category's share of the final grade is its weight over the sum of the
-- weights of the categories that count (docs/specs/grading.md). Org-scoped
-- like the class (org RLS). The class's grading rules stay in
-- classes.grading_config and classes.grade_release (00015).

-- +goose Up
CREATE TABLE grade_categories (
  id         uuid PRIMARY KEY,
  org_id     uuid NOT NULL,
  class_id   uuid NOT NULL,
  name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 60),
  weight     numeric(6,2) NOT NULL CHECK (weight > 0 AND weight <= 1000),
  position   integer NOT NULL CHECK (position >= 0),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (class_id, org_id) REFERENCES classes (id, org_id),
  -- An assessment names its category of the same class (M3-T05).
  UNIQUE (id, class_id, org_id)
);
CREATE INDEX grade_categories_class_idx ON grade_categories (class_id, position);
-- One name once in a class, whatever the case.
CREATE UNIQUE INDEX grade_categories_name_idx ON grade_categories (class_id, lower(name));

SELECT app_enable_org_rls('grade_categories');

-- No org or class change.
GRANT SELECT, INSERT, DELETE ON grade_categories TO kourassa_app;
GRANT UPDATE (name, weight, position, updated_at) ON grade_categories TO kourassa_app;

-- +goose Down
DROP TABLE grade_categories;
