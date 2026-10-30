-- Courses (M1-T01): professor-owned, no org_id (ROADMAP 2.2). One course can
-- feed classes in several orgs; a class requires one (M1-T02). Only the
-- owner sees and edits it (owner RLS); the platform admin reads it only by
-- impersonating the professor. syllabus_md comes in M2.

-- +goose Up
CREATE TABLE courses (
  id          uuid PRIMARY KEY,
  owner_id    uuid NOT NULL REFERENCES accounts (id),
  title       text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
  description text NOT NULL DEFAULT '' CHECK (length(description) <= 5000),
  -- The teaching language of the course, not the interface's.
  language    text NOT NULL CHECK (language IN ('fr', 'ar', 'en')),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now()
);
-- The owner's list, newest first (keyset on created_at, id).
CREATE INDEX courses_owner_idx ON courses (owner_id, created_at DESC, id DESC);

SELECT app_enable_owner_rls('courses');

-- No DELETE: courses are not deleted in M1 (classes will point at them).
GRANT SELECT, INSERT ON courses TO kourassa_app;
GRANT UPDATE (title, description, language, updated_at) ON courses TO kourassa_app;

-- +goose Down
DROP TABLE courses;
