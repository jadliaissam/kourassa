-- Question pools (M10-T01a): a quiz's layout holds hand-picked questions
-- (assessment_items) and draws ("tirages"): a set of candidate questions of
-- the course's bank, a number to draw and the points of each drawn question.
-- A draw belongs to the quiz (frozen with it, locked once it opens) and
-- lives in the class's org like the items. Each attempt draws on its own at
-- its start (attempts.start); every question drawn is worth the draw's
-- points, so every attempt has the same total.
--
-- position is the draw's place in the quiz's layout, in the same sequence as
-- the items' positions (the layout interleaves them).

-- +goose Up
CREATE TABLE assessment_pools (
  id            uuid PRIMARY KEY,
  assessment_id uuid NOT NULL,
  org_id        uuid NOT NULL,
  class_id      uuid NOT NULL,
  title         text NOT NULL DEFAULT '' CHECK (length(title) <= 60 AND title !~ '[[:cntrl:]]'),
  pick_count    integer NOT NULL CHECK (pick_count BETWEEN 1 AND 100),
  points        numeric(6,2) NOT NULL CHECK (points > 0 AND points <= 100),
  position      integer NOT NULL CHECK (position >= 0),
  FOREIGN KEY (assessment_id, class_id, org_id) REFERENCES assessments (id, class_id, org_id) ON DELETE CASCADE,
  UNIQUE (id, org_id)
);
CREATE INDEX assessment_pools_quiz_idx ON assessment_pools (assessment_id, position);
SELECT app_enable_org_rls('assessment_pools');
GRANT SELECT, INSERT, DELETE ON assessment_pools TO kourassa_app;
GRANT UPDATE (position) ON assessment_pools TO kourassa_app;

-- A draw's candidates: questions of the bank (the professor's, owner RLS; the
-- API checks they are of the class's course). The foreign key keeps a
-- candidate from leaving the bank (no CASCADE), as for the items. position
-- keeps the order the professor picked them in.
CREATE TABLE assessment_pool_questions (
  pool_id     uuid NOT NULL,
  org_id      uuid NOT NULL,
  question_id uuid NOT NULL REFERENCES questions (id),
  position    integer NOT NULL DEFAULT 0 CHECK (position >= 0),
  PRIMARY KEY (pool_id, question_id),
  FOREIGN KEY (pool_id, org_id) REFERENCES assessment_pools (id, org_id) ON DELETE CASCADE
);
CREATE INDEX assessment_pool_questions_question_idx ON assessment_pool_questions (question_id);
SELECT app_enable_org_rls('assessment_pool_questions');
GRANT SELECT, INSERT, DELETE ON assessment_pool_questions TO kourassa_app;

-- Which draw an attempt's question came from: for the professor's views
-- only, never sent to a student.
ALTER TABLE attempt_questions ADD COLUMN pool_id uuid;

-- The candidates of a published quiz's draws with their content, for an
-- attempt's draw and snapshot: beside app_attempt_questions (00050), the same
-- conditions (an active member of the quiz's class, a quiz out of draft, the
-- transaction's own account). The key goes to the server, never to a client.
-- 20 draws of 200 candidates at most.
-- +goose StatementBegin
CREATE FUNCTION app_attempt_pool_questions(p_quiz uuid, p_org uuid, p_account uuid)
RETURNS TABLE (pool_id uuid, pool_position integer, pick_count integer, points numeric,
               question_id uuid, kind text, prompt_md text, data jsonb, answer_key jsonb)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT p.id, p.position, p.pick_count, p.points, c.question_id, q.kind, q.prompt_md, q.data, q.answer_key
  FROM assessments a
  JOIN class_members m ON m.class_id = a.class_id AND m.org_id = a.org_id AND m.account_id = p_account AND m.status = 'active'
  JOIN assessment_pools p ON p.assessment_id = a.id AND p.org_id = a.org_id
  JOIN assessment_pool_questions c ON c.pool_id = p.id AND c.org_id = p.org_id
  JOIN questions q ON q.id = c.question_id
  WHERE a.id = p_quiz AND a.org_id = p_org AND a.kind = 'quiz' AND a.state <> 'draft' AND p_account = app_account_id()
  ORDER BY p.position, p.id, c.position, c.question_id
  LIMIT 4000
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_attempt_pool_questions(uuid, uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_attempt_pool_questions(uuid, uuid, uuid) TO kourassa_app;

-- The definer reads the draws as the table owner (FORCE RLS); like
-- question_use_lookup (00049), the policies keep it working if the owner is
-- ever a plain role. They never apply to kourassa_app.
CREATE POLICY pool_lookup ON assessment_pools FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY pool_lookup ON assessment_pool_questions FOR SELECT TO CURRENT_USER USING (true);

-- The class purge (00061) removes a class's quizzes, and with them their
-- draws through the cascade.
CREATE POLICY purge_class ON assessment_pools TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON assessment_pool_questions TO CURRENT_USER USING (true) WITH CHECK (true);

-- +goose Down
DROP POLICY purge_class ON assessment_pool_questions;
DROP POLICY purge_class ON assessment_pools;
DROP POLICY pool_lookup ON assessment_pool_questions;
DROP POLICY pool_lookup ON assessment_pools;
DROP FUNCTION app_attempt_pool_questions(uuid, uuid, uuid);
ALTER TABLE attempt_questions DROP COLUMN pool_id;
DROP TABLE assessment_pool_questions;
DROP TABLE assessment_pools;
