-- M3-T07: a student taking a quiz sees the images of its questions' prompts.
-- A course file reaches a student through app_course_file_for_student
-- (00037, narrowed to released content by 00040); a file only a question
-- uses was out of reach. It now also reaches the student while an attempt
-- of theirs in progress, before its deadline, holds a question whose prompt
-- names it (the attempt's own copy: a later edit of the bank changes
-- nothing). Not after: the student sees the score only (M3-T09).

-- +goose Up
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_course_file_for_student(p_file uuid, p_account uuid, p_org uuid)
RETURNS TABLE (object_key text, name text, mime text, uploaded_at timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT f.object_key, f.name, f.mime, f.uploaded_at
  FROM files f
  WHERE f.id = p_file AND f.owner_kind = 'professor' AND f.purpose = 'course_file'
    AND EXISTS (
      SELECT 1 FROM course_files cf
      JOIN classes c ON c.course_id = cf.course_id AND c.org_id = p_org
      JOIN class_members m ON m.class_id = c.id AND m.org_id = c.org_id
      JOIN courses co ON co.id = c.course_id
      WHERE cf.file_id = f.id AND m.account_id = p_account AND m.status = 'active'
        AND (position('/app/files/' || f.id::text IN co.syllabus_md) > 0
          OR EXISTS (
            SELECT 1 FROM course_items i
            WHERE i.course_id = c.course_id
              AND (i.file_id = f.id OR (i.kind = 'page' AND position('/app/files/' || f.id::text IN i.body_md) > 0))
              AND app_section_visible(c.id, c.org_id, i.section_id, now()))
          -- M3-T07: an image of a question's prompt, while the student is
          -- taking an attempt (in progress, before its deadline) of a quiz
          -- of this class that holds the question.
          OR EXISTS (
            SELECT 1 FROM attempts t
            JOIN attempt_questions aq ON aq.attempt_id = t.id AND aq.org_id = t.org_id
            WHERE t.class_id = c.id AND t.org_id = c.org_id AND t.member_id = m.id
              AND t.state = 'in_progress' AND t.deadline_at > now()
              AND position('/app/files/' || f.id::text IN aq.snapshot->>'prompt_md') > 0)))
$$;
-- +goose StatementEnd
-- The definer reads attempts and attempt_questions as the table owner
-- (FORCE RLS), like the other lookups.
CREATE POLICY attempt_image_lookup ON attempts FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY attempt_image_lookup ON attempt_questions FOR SELECT TO CURRENT_USER USING (true);

-- +goose Down
DROP POLICY attempt_image_lookup ON attempt_questions;
DROP POLICY attempt_image_lookup ON attempts;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_course_file_for_student(p_file uuid, p_account uuid, p_org uuid)
RETURNS TABLE (object_key text, name text, mime text, uploaded_at timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT f.object_key, f.name, f.mime, f.uploaded_at
  FROM files f
  WHERE f.id = p_file AND f.owner_kind = 'professor' AND f.purpose = 'course_file'
    AND EXISTS (
      SELECT 1 FROM course_files cf
      JOIN classes c ON c.course_id = cf.course_id AND c.org_id = p_org
      JOIN class_members m ON m.class_id = c.id AND m.org_id = c.org_id
      JOIN courses co ON co.id = c.course_id
      WHERE cf.file_id = f.id AND m.account_id = p_account AND m.status = 'active'
        AND (position('/app/files/' || f.id::text IN co.syllabus_md) > 0
          OR EXISTS (
            SELECT 1 FROM course_items i
            WHERE i.course_id = c.course_id
              AND (i.file_id = f.id OR (i.kind = 'page' AND position('/app/files/' || f.id::text IN i.body_md) > 0))
              AND app_section_visible(c.id, c.org_id, i.section_id, now()))))
$$;
-- +goose StatementEnd
