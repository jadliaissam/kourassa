-- Quiz uses of a question, over draws (M10-T01b): app_question_quizzes (00049)
-- also finds a quiz that has the question only as a candidate of one of its
-- draws, so the bank's delete dialog lists it and offers "Retirer de ce quiz".
-- Same signature and conditions (the transaction's own account, 50 at most);
-- a quiz holding the question both ways (it cannot, by the save's rule) is
-- listed once. The draw tables' pool_lookup policies (00103) cover the
-- definer's reads.

-- +goose Up
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_question_quizzes(p_question uuid, p_owner uuid, p_now timestamptz)
RETURNS TABLE (quiz_id uuid, class_id uuid, org_id uuid, title text, class_title text, opened boolean)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT u.id, u.class_id, u.org_id, u.title, u.class_title, u.opened
  FROM (
    SELECT DISTINCT a.id, a.class_id, a.org_id, a.title, c.title AS class_title, a.created_at,
           NOT (a.state = 'draft' OR (a.state = 'scheduled' AND a.opens_at > p_now)) AS opened
    FROM assessments a
    JOIN classes c ON c.id = a.class_id AND c.org_id = a.org_id
    WHERE c.owner_id = p_owner AND p_owner = app_account_id()
      AND (EXISTS (SELECT 1 FROM assessment_items i WHERE i.assessment_id = a.id AND i.org_id = a.org_id AND i.question_id = p_question)
        OR EXISTS (SELECT 1 FROM assessment_pool_questions pq JOIN assessment_pools p ON p.id = pq.pool_id AND p.org_id = pq.org_id
                   WHERE p.assessment_id = a.id AND p.org_id = a.org_id AND pq.question_id = p_question))
  ) u
  ORDER BY u.created_at DESC, u.id DESC
  LIMIT 50
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_question_quizzes(p_question uuid, p_owner uuid, p_now timestamptz)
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
