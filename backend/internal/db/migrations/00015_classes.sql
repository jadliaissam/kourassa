-- Classes (M1-T02): org-scoped (org RLS), owned by the professor who
-- created it, linked to one of their courses (required) and a semester of
-- the same org. Settings from ROADMAP 2.6; grading_config is edited from M3.
-- join_code is unique platform-wide: a code alone finds the class and so
-- the org (M1-T05).

-- +goose Up
-- A class's semester must be of the class's org (composite FK below).
ALTER TABLE semesters ADD CONSTRAINT semesters_id_org_key UNIQUE (id, org_id);

CREATE TABLE classes (
  id                         uuid PRIMARY KEY,
  org_id                     uuid NOT NULL REFERENCES orgs (id),
  course_id                  uuid NOT NULL REFERENCES courses (id),
  semester_id                uuid NOT NULL,
  owner_id                   uuid NOT NULL REFERENCES accounts (id),
  title                      text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
  join_code                  text NOT NULL UNIQUE CHECK (join_code ~ '^[A-HJ-NP-Z2-9]{8}$'),
  join_enabled               boolean NOT NULL DEFAULT true,
  join_auto_approve          boolean NOT NULL DEFAULT false,
  projector_show_names       boolean NOT NULL DEFAULT true,
  default_session_minutes    integer NOT NULL DEFAULT 120 CHECK (default_session_minutes BETWEEN 10 AND 480),
  default_late_after_minutes integer NOT NULL DEFAULT 10 CHECK (default_late_after_minutes BETWEEN 0 AND 120),
  qr_step_seconds            integer NOT NULL DEFAULT 20 CHECK (qr_step_seconds BETWEEN 10 AND 120),
  grade_release              text NOT NULL DEFAULT 'manual' CHECK (grade_release IN ('manual', 'auto')),
  grading_config             jsonb NOT NULL DEFAULT '{"scale": 20, "pass_mark": 10, "rattrapage_rule": "best_of_two", "final_rounding": 0.25}',
  archived_at                timestamptz,
  purge_at                   timestamptz,
  created_at                 timestamptz NOT NULL DEFAULT now(),
  updated_at                 timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT classes_semester_fkey FOREIGN KEY (semester_id, org_id) REFERENCES semesters (id, org_id),
  UNIQUE (id, org_id)
);
-- The owner's classes in an org, newest first (keyset on created_at, id).
CREATE INDEX classes_owner_idx ON classes (org_id, owner_id, created_at DESC, id DESC);
CREATE INDEX classes_course_idx ON classes (course_id);
CREATE INDEX classes_semester_idx ON classes (semester_id);

SELECT app_enable_org_rls('classes');

-- No DELETE (archive comes with M1-T22); org_id, owner_id never change.
GRANT SELECT, INSERT ON classes TO kourassa_app;
GRANT UPDATE (course_id, semester_id, title, join_code, join_enabled, join_auto_approve, projector_show_names,
              default_session_minutes, default_late_after_minutes, qr_step_seconds, grade_release, grading_config,
              archived_at, purge_at, updated_at) ON classes TO kourassa_app;

-- +goose Down
DROP TABLE classes;
ALTER TABLE semesters DROP CONSTRAINT semesters_id_org_key;
