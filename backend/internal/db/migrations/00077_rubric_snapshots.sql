-- Attaching a rubric (M5-T03b): a professor attaches one of their rubrics
-- (00076) to an assignment or to an essay or code question of a bank. What
-- is stored is a snapshot, a copy taken at that moment:
--   {"source_id", "source_rev", "title", "description", "criteria",
--    "total_points", "attached_at"}
-- (criteria with their criterion and level ids, as the library's), so editing
-- or deleting the library rubric never changes it. NULL: no rubric.
--   assignments.rubric  the assignment's own row (not assessments: a
--                       gradebook column of any kind; only an assignment
--                       takes a rubric, M5 decision 5)
--   questions.rubric    essay and code questions only (the CHECK)
-- Detaching or replacing one is refused once the item is graded: for a
-- question, any answer_grades row of it, in any of the professor's classes
-- and orgs (app_question_graded, a definer: answer_grades is org-scoped).
-- The server is the authority on the snapshot's shape
-- (docs/specs/rubrics.md); the checks here are a backstop. Additive.

-- +goose Up
ALTER TABLE assignments ADD COLUMN rubric jsonb
  CHECK (rubric IS NULL OR (jsonb_typeof(rubric) = 'object' AND pg_column_size(rubric) <= 1048576));
GRANT UPDATE (rubric) ON assignments TO kourassa_app;

ALTER TABLE questions ADD COLUMN rubric jsonb
  CHECK (rubric IS NULL OR (kind IN ('essay', 'code') AND jsonb_typeof(rubric) = 'object' AND pg_column_size(rubric) <= 1048576));
GRANT UPDATE (rubric) ON questions TO kourassa_app;

-- A question's grades, across attempts (the "graded" check below).
CREATE INDEX answer_grades_question_idx ON answer_grades (question_id);

-- Whether any answer to the question has a grade, in any class and org.
-- Answers only for the transaction's own account and its own question.
-- +goose StatementBegin
CREATE FUNCTION app_question_graded(p_question uuid, p_owner uuid)
RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT EXISTS (
    SELECT 1 FROM answer_grades g
    JOIN questions q ON q.id = g.question_id
    WHERE g.question_id = p_question AND q.owner_id = p_owner AND p_owner = app_account_id())
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_question_graded(uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_question_graded(uuid, uuid) TO kourassa_app;
-- The definer reads answer_grades as the table owner (FORCE RLS) through
-- the purge_class / purge_student policies (00073), and questions through
-- orphan_lookup (00044).

-- +goose Down
DROP FUNCTION app_question_graded(uuid, uuid);
DROP INDEX answer_grades_question_idx;
ALTER TABLE questions DROP COLUMN rubric;
ALTER TABLE assignments DROP COLUMN rubric;
