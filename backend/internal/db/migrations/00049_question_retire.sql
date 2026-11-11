-- Retiring questions (M3-T05a): a question a quiz used cannot be deleted, so
-- a professor can retire it instead: out of the bank's list and of the quiz
-- picker, kept by the quizzes that use it, restorable, and outside the
-- bank's cap. app_question_quizzes says which quizzes use a question: they
-- can sit in any of the professor's orgs, out of the request's RLS scope.
-- Like app_course_class_ids (00043), it answers only for the transaction's
-- own account.

-- +goose Up
ALTER TABLE questions ADD COLUMN retired_at timestamptz;
GRANT UPDATE (retired_at) ON questions TO kourassa_app;
-- Taking one question out of a quiz moves the ones after it up.
GRANT UPDATE (position) ON assessment_items TO kourassa_app;

-- +goose StatementBegin
CREATE FUNCTION app_question_quizzes(p_question uuid, p_owner uuid, p_now timestamptz)
RETURNS TABLE (quiz_id uuid, class_id uuid, org_id uuid, title text, class_title text, opened boolean)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT a.id, a.class_id, a.org_id, a.title, c.title,
         NOT (a.state = 'draft' OR (a.state = 'scheduled' AND a.opens_at > p_now))
  FROM assessment_items i
  JOIN assessments a ON a.id = i.assessment_id AND a.org_id = i.org_id
  JOIN classes c ON c.id = a.class_id AND c.org_id = a.org_id
  WHERE i.question_id = p_question AND c.owner_id = p_owner AND p_owner = app_account_id()
  ORDER BY a.created_at DESC, a.id DESC
  LIMIT 50
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_question_quizzes(uuid, uuid, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_question_quizzes(uuid, uuid, timestamptz) TO kourassa_app;

-- The definer reads these as the table owner (FORCE RLS); like
-- check_in_lookup (00019, which covers classes), the policies keep it working
-- if the owner is ever a plain role.
CREATE POLICY question_use_lookup ON assessment_items FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY question_use_lookup ON assessments FOR SELECT TO CURRENT_USER USING (true);

-- +goose Down
DROP POLICY question_use_lookup ON assessments;
DROP POLICY question_use_lookup ON assessment_items;
DROP FUNCTION app_question_quizzes(uuid, uuid, timestamptz);
REVOKE UPDATE (position) ON assessment_items FROM kourassa_app;
REVOKE UPDATE (retired_at) ON questions FROM kourassa_app;
ALTER TABLE questions DROP COLUMN retired_at;
