-- Course sections and chapters (M2-T02): one nesting level. A section has no
-- parent; a chapter's parent is a section of the same course. Professor-owned
-- like the course (owner RLS, no org: the course feeds classes in any of the
-- owner's orgs). The database holds the rules:
--   - (course_id, owner_id) points to the course and its owner, so a section
--     never sits in someone else's course;
--   - depth is generated (0 section, 1 chapter) and a chapter's parent must
--     be (same course, depth 0): a chapter under a chapter is impossible.
-- Deleting a section deletes its chapters. position orders the siblings.

-- +goose Up
ALTER TABLE courses ADD CONSTRAINT courses_id_owner_key UNIQUE (id, owner_id);

CREATE TABLE course_sections (
  id          uuid PRIMARY KEY,
  course_id   uuid NOT NULL,
  owner_id    uuid NOT NULL,
  parent_id   uuid,
  depth       smallint GENERATED ALWAYS AS (CASE WHEN parent_id IS NULL THEN 0 ELSE 1 END) STORED,
  -- The parent's required depth: 0 for a chapter, NULL (no check) for a section.
  parent_depth smallint GENERATED ALWAYS AS (CASE WHEN parent_id IS NULL THEN NULL ELSE 0 END) STORED,
  title       text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
  position    integer NOT NULL CHECK (position >= 0),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (course_id, owner_id) REFERENCES courses (id, owner_id),
  UNIQUE (id, course_id, depth),
  FOREIGN KEY (parent_id, course_id, parent_depth) REFERENCES course_sections (id, course_id, depth) ON DELETE CASCADE
);
-- The course's outline in order: sections, then each one's chapters.
CREATE INDEX course_sections_course_idx ON course_sections (course_id, parent_id, position);

SELECT app_enable_owner_rls('course_sections');

-- No owner, course or parent change: a section stays where it was created.
GRANT SELECT, INSERT, DELETE ON course_sections TO kourassa_app;
GRANT UPDATE (title, position, updated_at) ON course_sections TO kourassa_app;

-- +goose Down
DROP TABLE course_sections;
ALTER TABLE courses DROP CONSTRAINT courses_id_owner_key;
