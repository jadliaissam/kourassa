-- Question bank (M3-T01): one bank per course. Professor-owned like the
-- course (owner RLS, no org). kind is the question's type: the choice types
-- here (single, multiple, true_false); M3-T02 and M3-T03 add theirs.
--   data       what a student may see: {"choices": [{"id", "text"}],
--              "partial_credit": bool} (true_false: {}).
--   answer_key what only the professor and the grader see:
--              {"correct": [choice ids]} (true_false: {"value": bool}).
-- A choice's id never changes once given, so grading and saved answers name
-- choices by id, never by position (docs/specs/questions.md).
-- The prompt is Markdown and may show the course's files (images): the
-- "unused file" rules below count a question's prompt as a use.

-- +goose Up
CREATE TABLE questions (
  id             uuid PRIMARY KEY,
  course_id      uuid NOT NULL,
  owner_id       uuid NOT NULL,
  kind           text NOT NULL CHECK (kind IN ('single', 'multiple', 'true_false')),
  prompt_md      text NOT NULL CHECK (length(prompt_md) BETWEEN 1 AND 20000),
  data           jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(data) = 'object' AND pg_column_size(data) <= 65536),
  answer_key     jsonb NOT NULL CHECK (jsonb_typeof(answer_key) = 'object' AND pg_column_size(answer_key) <= 65536),
  default_points numeric(6,2) NOT NULL DEFAULT 1 CHECK (default_points > 0 AND default_points <= 100),
  tags           text[] NOT NULL DEFAULT '{}' CHECK (cardinality(tags) <= 10),
  -- The question this one was copied from (M3-T12); no FK: the source may go.
  copied_from    uuid,
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (id, course_id),
  FOREIGN KEY (course_id, owner_id) REFERENCES courses (id, owner_id)
);
-- The bank's list, newest first (keyset on id: UUIDv7 is in creation order).
CREATE INDEX questions_course_idx ON questions (course_id, id DESC);
-- The tag filter.
CREATE INDEX questions_tags_idx ON questions USING gin (tags);

SELECT app_enable_owner_rls('questions');

-- No owner, course or kind change.
GRANT SELECT, INSERT, DELETE ON questions TO kourassa_app;
GRANT UPDATE (prompt_md, data, answer_key, default_points, tags, updated_at) ON questions TO kourassa_app;

-- The cleanup's orphans (00042): a question's prompt is a use too.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_orphan_course_files(p_before timestamptz, p_limit integer)
RETURNS TABLE (course_id uuid, owner_id uuid, file_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT cf.course_id, cf.owner_id, cf.file_id FROM course_files cf
  WHERE cf.created_at < p_before
    AND NOT EXISTS (
      SELECT 1 FROM course_items i
      WHERE i.course_id = cf.course_id
        AND (i.file_id = cf.file_id OR (i.kind = 'page' AND position('/app/files/' || cf.file_id::text IN i.body_md) > 0)))
    AND NOT EXISTS (
      SELECT 1 FROM courses c WHERE c.id = cf.course_id AND position('/app/files/' || cf.file_id::text IN c.syllabus_md) > 0)
    AND NOT EXISTS (
      SELECT 1 FROM questions q WHERE q.course_id = cf.course_id AND position('/app/files/' || cf.file_id::text IN q.prompt_md) > 0)
  ORDER BY cf.created_at
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd

-- The definer reads questions as the table owner (FORCE RLS); like
-- release_lookup (00040), this keeps it working if the owner is ever a plain
-- role.
CREATE POLICY orphan_lookup ON questions FOR SELECT TO CURRENT_USER USING (true);

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_orphan_course_files(p_before timestamptz, p_limit integer)
RETURNS TABLE (course_id uuid, owner_id uuid, file_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT cf.course_id, cf.owner_id, cf.file_id FROM course_files cf
  WHERE cf.created_at < p_before
    AND NOT EXISTS (
      SELECT 1 FROM course_items i
      WHERE i.course_id = cf.course_id
        AND (i.file_id = cf.file_id OR (i.kind = 'page' AND position('/app/files/' || cf.file_id::text IN i.body_md) > 0)))
    AND NOT EXISTS (
      SELECT 1 FROM courses c WHERE c.id = cf.course_id AND position('/app/files/' || cf.file_id::text IN c.syllabus_md) > 0)
  ORDER BY cf.created_at
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd
DROP TABLE questions;
