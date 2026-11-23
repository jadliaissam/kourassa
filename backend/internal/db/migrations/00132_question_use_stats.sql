-- Bank counts and uses (UX7-T01s): app_question_use_stats says, for each
-- question of one course used by at least one quiz, in how many quizzes it
-- sits (as an item or as a candidate of a draw) and when the latest of them
-- was run (its opening, else its creation). A quiz can sit in any of the
-- owner's orgs, out of the request's org scope, so this is a definer like
-- app_question_quizzes (00049, 00104). It answers for the transaction's own
-- account when it owns the course, and for a collaborator of the course at any
-- role (the bank is read by them); it gives counts and dates only, never a
-- quiz's title (those stay with the owner's uses route). Questions never
-- used are absent from the result. No new index: the course's question ids
-- (questions_course_idx) are gathered into an array first, so the quiz tables
-- are read by assessment_items_question_idx and
-- assessment_pool_questions_question_idx, never scanned whole.

-- +goose Up
-- The definer's reads of questions, items, quizzes and draws are covered by
-- orphan_lookup (00044), question_use_lookup (00049) and pool_lookup (00103).

-- +goose StatementBegin
CREATE FUNCTION app_question_use_stats(p_course uuid)
RETURNS TABLE (question_id uuid, quizzes integer, last_used_at timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  WITH qs AS MATERIALIZED (
    SELECT COALESCE(array_agg(q.id), '{}') AS ids FROM questions q
    WHERE q.course_id = p_course AND (q.owner_id = app_account_id() OR p_course IN (SELECT app_shared_courses(false)))
  )
  SELECT u.question_id, count(DISTINCT u.quiz_id)::integer, max(u.at)
  FROM (
    SELECT i.question_id, i.assessment_id AS quiz_id, COALESCE(a.opens_at, a.created_at) AS at
    FROM qs CROSS JOIN assessment_items i
    JOIN assessments a ON a.id = i.assessment_id AND a.org_id = i.org_id
    WHERE i.question_id = ANY (qs.ids)
    UNION ALL
    SELECT pq.question_id, p.assessment_id, COALESCE(a.opens_at, a.created_at)
    FROM qs CROSS JOIN assessment_pool_questions pq
    JOIN assessment_pools p ON p.id = pq.pool_id AND p.org_id = pq.org_id
    JOIN assessments a ON a.id = p.assessment_id AND a.org_id = p.org_id
    WHERE pq.question_id = ANY (qs.ids)
  ) u
  GROUP BY u.question_id
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_question_use_stats(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_question_use_stats(uuid) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_question_use_stats(uuid);
