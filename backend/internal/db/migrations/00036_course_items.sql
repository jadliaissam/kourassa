-- Course items (M2-T03): the content of a section or a chapter. A page holds
-- Markdown (rendered and sanitized in the browser, docs/specs/markdown.md);
-- a link holds an http(s) URL. Files (M2-T04) and videos (M2-T05) add their
-- kinds. Professor-owned like the course (owner RLS, no org); deleting a
-- section (or its chapter) deletes its items. position orders them within
-- their section.

-- +goose Up
ALTER TABLE course_sections ADD CONSTRAINT course_sections_id_course_key UNIQUE (id, course_id);

CREATE TABLE course_items (
  id          uuid PRIMARY KEY,
  course_id   uuid NOT NULL,
  owner_id    uuid NOT NULL,
  section_id  uuid NOT NULL,
  kind        text NOT NULL CHECK (kind IN ('page', 'link')),
  title       text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
  body_md     text NOT NULL DEFAULT '' CHECK (length(body_md) <= 100000),
  url         text CHECK (length(url) <= 2000 AND url ~ '^https?://'),
  position    integer NOT NULL CHECK (position >= 0),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  -- A link has its URL and no body; a page has no URL.
  CHECK ((kind = 'link') = (url IS NOT NULL)),
  CHECK (kind = 'page' OR body_md = ''),
  FOREIGN KEY (course_id, owner_id) REFERENCES courses (id, owner_id),
  FOREIGN KEY (section_id, course_id) REFERENCES course_sections (id, course_id) ON DELETE CASCADE
);
CREATE INDEX course_items_section_idx ON course_items (section_id, position);
-- The outline's counts per section of a course.
CREATE INDEX course_items_course_idx ON course_items (course_id, section_id);

SELECT app_enable_owner_rls('course_items');

-- No owner, course or section change (moving between sections is not in M2).
GRANT SELECT, INSERT, DELETE ON course_items TO kourassa_app;
GRANT UPDATE (title, body_md, url, position, updated_at) ON course_items TO kourassa_app;

-- +goose Down
DROP TABLE course_items;
ALTER TABLE course_sections DROP CONSTRAINT course_sections_id_course_key;
