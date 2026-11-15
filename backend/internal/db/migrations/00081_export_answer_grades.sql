-- The student's export of their essay and code grades (M5-T07a review,
-- the access right: law 09-08, GDPR Art. 15). A grade's points and the
-- professor's comment are the student's personal data; essay and code have
-- no key, so they go out once the quiz is closed for everyone and its grades
-- are published, whatever its review mode (app_quiz_review_open, 00080,
-- also asks for a mode other than "score": the app's review shows more,
-- the key). The per-criterion detail stays under "Montrer la grille"
-- (show_rubric, the professor's display choice).
--   app_quiz_closed_for_all   00080's rule without the mode: published (not
--                             a draft), grades published, closed plus the
--                             longest extension past, no attempt in progress;
--                             the caller's clock capped at the database's
--                             plus a minute.
--   app_export_rubrics        the essay and code rubric snapshots (questions
--                             are owner RLS) of the account's submitted
--                             attempts, with show_rubric, once closed for all;
--                             the transaction's own account, an active member
--                             (as app_review_rubrics).
-- 00080 is unchanged. Spec: docs/specs/data-rights.md (M5). Additive.

-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION app_quiz_closed_for_all(p_quiz uuid, p_org uuid, p_now timestamptz)
RETURNS boolean
LANGUAGE sql STABLE SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT EXISTS (
    SELECT 1 FROM assessments a
    WHERE a.id = p_quiz AND a.org_id = p_org AND a.kind = 'quiz' AND a.state <> 'draft'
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
REVOKE ALL ON FUNCTION app_quiz_closed_for_all(uuid, uuid, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_quiz_closed_for_all(uuid, uuid, timestamptz) TO kourassa_app;

-- +goose StatementBegin
CREATE FUNCTION app_export_rubrics(p_quiz uuid, p_org uuid, p_account uuid, p_now timestamptz)
RETURNS TABLE (question_id uuid, rubric jsonb)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT DISTINCT q.id, q.rubric
  FROM assessments a
  JOIN class_members m ON m.class_id = a.class_id AND m.org_id = a.org_id AND m.account_id = p_account AND m.status = 'active'
  JOIN attempts t ON t.assessment_id = a.id AND t.org_id = a.org_id AND t.member_id = m.id AND t.state IN ('submitted', 'scored', 'grading')
  JOIN attempt_questions aq ON aq.attempt_id = t.id AND aq.org_id = t.org_id
  JOIN questions q ON q.id = aq.question_id AND q.kind IN ('essay', 'code') AND q.rubric IS NOT NULL
  WHERE a.id = p_quiz AND a.org_id = p_org AND a.show_rubric AND p_account = app_account_id()
    AND app_quiz_closed_for_all(a.id, a.org_id, p_now)
  LIMIT 100
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_export_rubrics(uuid, uuid, uuid, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_export_rubrics(uuid, uuid, uuid, timestamptz) TO kourassa_app;
-- The definer reads through the owner policies app_review_rubrics uses
-- (00080): no new policy.

-- +goose Down
DROP FUNCTION app_export_rubrics(uuid, uuid, uuid, timestamptz);
DROP FUNCTION app_quiz_closed_for_all(uuid, uuid, timestamptz);
