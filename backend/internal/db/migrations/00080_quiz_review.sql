-- Quiz review modes (M5-T06, M5 decision 8). Per quiz, what a student sees
-- of their attempts once the review is open: 'score' (the result only, the
-- default: as before), 'answers' (their answers, the points earned, the
-- professor's comments) or 'key' (the same, and the right answers). The
-- review is open for a quiz when ALL of these hold (app_quiz_review_open,
-- the one definition the API and the image definer share):
--   - review_mode is not 'score';
--   - the quiz is published (not a draft) and its grades are published
--     (grades_published_at: the professor's publication, or the class's
--     automatic release; a withdrawal clears it and closes the review);
--   - its close plus the longest extension of any member is past, so
--     nobody may still start;
--   - no attempt of it is in progress (any student).
-- A course image a prompt shows also reaches the student while the review
-- is open and a submitted attempt of theirs holds the question. The
-- essay/code rubric detail ("Montrer la grille", assessments.show_rubric,
-- 00079) is read through app_review_rubrics (questions are owner RLS).
-- Spec: docs/specs/attempts.md (Review modes). Additive.

-- +goose Up
ALTER TABLE assessments ADD COLUMN review_mode text NOT NULL DEFAULT 'score'
  CHECK (review_mode IN ('score', 'answers', 'key'));
GRANT UPDATE (review_mode) ON assessments TO kourassa_app;

-- Whether the quiz's review is open at p_now (the caller's clock: the
-- server's), capped as 00058's app_due_grade_publications: never more than
-- a minute ahead of the database's clock, so an API clock running ahead can
-- not open a review (and its key) early. An invoker: under the app role it
-- reads through org RLS; inside a definer, as the table owner through the
-- existing owner policies (purge_class on assessments, assessment_extensions
-- and attempts, 00061).
-- +goose StatementBegin
CREATE FUNCTION app_quiz_review_open(p_quiz uuid, p_org uuid, p_now timestamptz)
RETURNS boolean
LANGUAGE sql STABLE SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT EXISTS (
    SELECT 1 FROM assessments a
    WHERE a.id = p_quiz AND a.org_id = p_org AND a.kind = 'quiz' AND a.state <> 'draft'
      AND a.review_mode <> 'score'
      AND a.grades_published_at IS NOT NULL
      AND a.closes_at IS NOT NULL
      AND a.closes_at + make_interval(secs => coalesce((
            SELECT max(e.extension_s) FROM assessment_extensions e
            WHERE e.assessment_id = a.id AND e.org_id = a.org_id), 0)) <= least(p_now, now() + interval '1 minute')
      AND NOT EXISTS (
            SELECT 1 FROM attempts t
            WHERE t.assessment_id = a.id AND t.org_id = a.org_id AND t.state = 'in_progress'))
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_quiz_review_open(uuid, uuid, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_quiz_review_open(uuid, uuid, timestamptz) TO kourassa_app;

-- The rubric snapshots (questions.rubric, owner RLS) of the essay and code
-- questions a submitted attempt of the account holds in the quiz, while its
-- review is open and the professor shows the rubric (show_rubric). Only for
-- the transaction's own account, an active member of the quiz's class.
-- +goose StatementBegin
CREATE FUNCTION app_review_rubrics(p_quiz uuid, p_org uuid, p_account uuid, p_now timestamptz)
RETURNS TABLE (question_id uuid, rubric jsonb)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT DISTINCT q.id, q.rubric
  FROM assessments a
  JOIN class_members m ON m.class_id = a.class_id AND m.org_id = a.org_id AND m.account_id = p_account AND m.status = 'active'
  JOIN attempts t ON t.assessment_id = a.id AND t.org_id = a.org_id AND t.member_id = m.id AND t.state IN ('submitted', 'scored', 'grading')
  JOIN attempt_questions aq ON aq.attempt_id = t.id AND aq.org_id = t.org_id
  JOIN questions q ON q.id = aq.question_id AND q.kind IN ('essay', 'code') AND q.rubric IS NOT NULL
  WHERE a.id = p_quiz AND a.org_id = p_org AND a.show_rubric AND p_account = app_account_id()
    AND app_quiz_review_open(a.id, a.org_id, p_now)
  LIMIT 100
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_review_rubrics(uuid, uuid, uuid, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_review_rubrics(uuid, uuid, uuid, timestamptz) TO kourassa_app;
-- The definer reads assessments (purge_class), class_members
-- (course_file_lookup), attempts and attempt_questions (attempt_image_lookup)
-- and questions (orphan_lookup) through the existing owner policies.

-- 00052's body, plus: an image of a question's prompt while the quiz's
-- review is open (the database's clock, as the rest of this definer) and a
-- submitted attempt of the student holds the question.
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
              AND position('/app/files/' || f.id::text IN aq.snapshot->>'prompt_md') > 0)
          -- M5-T06: and while the quiz's review is open, through a submitted
          -- attempt of the student holding the question.
          OR EXISTS (
            SELECT 1 FROM attempts t
            JOIN attempt_questions aq ON aq.attempt_id = t.id AND aq.org_id = t.org_id
            WHERE t.class_id = c.id AND t.org_id = c.org_id AND t.member_id = m.id
              AND t.state IN ('submitted', 'scored', 'grading')
              AND position('/app/files/' || f.id::text IN aq.snapshot->>'prompt_md') > 0
              AND app_quiz_review_open(t.assessment_id, t.org_id, now()))))
$$;
-- +goose StatementEnd

-- +goose Down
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
DROP FUNCTION app_review_rubrics(uuid, uuid, uuid, timestamptz);
DROP FUNCTION app_quiz_review_open(uuid, uuid, timestamptz);
REVOKE UPDATE (review_mode) ON assessments FROM kourassa_app;
ALTER TABLE assessments DROP COLUMN review_mode;
