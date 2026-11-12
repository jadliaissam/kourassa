-- Saved answers (M3-T08): the student's answer to each question of an
-- attempt, saved over the socket as they go (attempt.answer_save). rev is
-- the client's revision of that answer: a save applies only when its rev
-- is above the stored one, so a stale, duplicate or out-of-order save
-- changes nothing. Org-scoped (org RLS), like the attempt.
--
-- answer, by kind: single and true_false a string (the choice id, or
-- "true" / "false"); multiple an array of choice ids; numeric and
-- short_text the text as typed; word_bag an array with the word id in each
-- blank ("" for an empty one). null: cleared.

-- +goose Up
CREATE TABLE attempt_answers (
  attempt_id  uuid NOT NULL,
  org_id      uuid NOT NULL,
  question_id uuid NOT NULL,
  rev         bigint NOT NULL CHECK (rev > 0),
  answer      jsonb NOT NULL,
  saved_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (attempt_id, question_id),
  FOREIGN KEY (attempt_id, org_id) REFERENCES attempts (id, org_id) ON DELETE CASCADE,
  FOREIGN KEY (attempt_id, question_id) REFERENCES attempt_questions (attempt_id, question_id) ON DELETE CASCADE
);
SELECT app_enable_org_rls('attempt_answers');
GRANT SELECT, INSERT ON attempt_answers TO kourassa_app;
GRANT UPDATE (rev, answer, saved_at) ON attempt_answers TO kourassa_app;

-- +goose Down
DROP TABLE attempt_answers;
