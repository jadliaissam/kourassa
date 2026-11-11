-- Quiz attempts (M3-T06): a student's attempt at a quiz, with its own copy
-- of the questions (attempt_questions.snapshot: the prompt, the choices or
-- words in this attempt's order, the key and the points), taken when it
-- starts. Editing the bank, or the quiz once open, never changes a started
-- attempt. Org-scoped (org RLS). Answers come with M3-T08, scores with
-- M3-T09.
--
-- deadline_at = min(started_at + time limit, closes_at) + extension: an
-- extension may pass the close (Round 58; ROADMAP issue 9).

-- +goose Up
CREATE TABLE attempts (
  id            uuid PRIMARY KEY,
  org_id        uuid NOT NULL,
  class_id      uuid NOT NULL,
  assessment_id uuid NOT NULL,
  member_id     uuid NOT NULL,
  attempt_no    integer NOT NULL CHECK (attempt_no BETWEEN 1 AND 10),
  started_at    timestamptz NOT NULL,
  deadline_at   timestamptz NOT NULL CHECK (deadline_at > started_at),
  extension_s   integer NOT NULL DEFAULT 0 CHECK (extension_s >= 0),
  state         text NOT NULL DEFAULT 'in_progress' CHECK (state IN ('in_progress', 'submitted', 'scored')),
  submitted_at  timestamptz,
  score         numeric(7,2),
  -- The devices that read the attempt: [{"at", "fp"}], the last 50.
  device_log    jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(device_log) = 'array'),
  created_at    timestamptz NOT NULL DEFAULT now(),
  CHECK ((state = 'in_progress') = (submitted_at IS NULL)),
  FOREIGN KEY (assessment_id, class_id, org_id) REFERENCES assessments (id, class_id, org_id),
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id),
  UNIQUE (assessment_id, member_id, attempt_no),
  UNIQUE (id, org_id)
);
-- One attempt in progress per student and quiz.
CREATE UNIQUE INDEX attempts_in_progress_idx ON attempts (assessment_id, member_id) WHERE state = 'in_progress';
-- The sweeper's batch (M3-T09): attempts past their deadline.
CREATE INDEX attempts_deadline_idx ON attempts (deadline_at) WHERE state = 'in_progress';
SELECT app_enable_org_rls('attempts');
GRANT SELECT, INSERT ON attempts TO kourassa_app;
GRANT UPDATE (deadline_at, extension_s, state, submitted_at, score, device_log) ON attempts TO kourassa_app;

CREATE TABLE attempt_questions (
  attempt_id  uuid NOT NULL,
  org_id      uuid NOT NULL,
  position    integer NOT NULL CHECK (position >= 0),
  question_id uuid NOT NULL,
  points      numeric(6,2) NOT NULL CHECK (points > 0),
  snapshot    jsonb NOT NULL CHECK (jsonb_typeof(snapshot) = 'object'),
  PRIMARY KEY (attempt_id, position),
  UNIQUE (attempt_id, question_id),
  FOREIGN KEY (attempt_id, org_id) REFERENCES attempts (id, org_id) ON DELETE CASCADE
);
SELECT app_enable_org_rls('attempt_questions');
-- Written once, at the start.
GRANT SELECT, INSERT ON attempt_questions TO kourassa_app;

-- The questions of a published quiz with their content, for an attempt's
-- snapshot. Questions are the professor's (owner RLS): this definer reads
-- them for an active member of the quiz's class, and only for the
-- transaction's own account. The key goes to the server, never to a
-- client (the attempt's answers leave it out).
-- +goose StatementBegin
CREATE FUNCTION app_attempt_questions(p_quiz uuid, p_org uuid, p_account uuid)
RETURNS TABLE (question_id uuid, points numeric, item_position integer, kind text, prompt_md text, data jsonb, answer_key jsonb)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT i.question_id, i.points, i.position, q.kind, q.prompt_md, q.data, q.answer_key
  FROM assessments a
  JOIN class_members m ON m.class_id = a.class_id AND m.org_id = a.org_id AND m.account_id = p_account AND m.status = 'active'
  JOIN assessment_items i ON i.assessment_id = a.id AND i.org_id = a.org_id
  JOIN questions q ON q.id = i.question_id
  WHERE a.id = p_quiz AND a.org_id = p_org AND a.kind = 'quiz' AND a.state <> 'draft' AND p_account = app_account_id()
  ORDER BY i.position
  LIMIT 100
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_attempt_questions(uuid, uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_attempt_questions(uuid, uuid, uuid) TO kourassa_app;
-- The definer reads class_members (course_file_lookup, 00037), assessments
-- and assessment_items (question_use_lookup, 00049) and questions
-- (orphan_lookup, 00044) through the existing lookup policies.

-- +goose Down
DROP FUNCTION app_attempt_questions(uuid, uuid, uuid);
DROP TABLE attempt_questions;
DROP TABLE attempts;
