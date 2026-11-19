-- AI grading suggestions (M9-T05a, M9 decision 8). Spec: docs/specs/ai.md
-- ("Grading suggestions").
--
-- ai_suggestions: one per suggest request, on an assignment's student or on
-- one attempt's essay or code answer. Written with its ai_requests row when
-- the professor asks; the worker reads the work then (never stored here),
-- sends it pseudonymized, and fills the result: with a rubric, one level per
-- criterion among the snapshot's (unknown ones dropped and counted) and a
-- comment per criterion; without, points clamped to [0, max_points]; and an
-- overall comment draft. It records what it was made on (the submission's
-- revision, the item's points, the rubric snapshot's source and
-- attached_at) so the grader can tell a stale suggestion. Never a grade:
-- nothing here reaches the gradebook or a student; the professor applies it
-- to the grading form and saves as usual.
--
-- Org RLS; read only by the class's owner (every query names owner_id). Kept
-- 7 days (app_purge_ai_suggestions, hourly), and gone with the request, the
-- assessment, the member or the attempt (cascade).
-- Additive: a new table and function.

-- +goose Up
CREATE TABLE ai_suggestions (
  request_id         uuid PRIMARY KEY REFERENCES ai_requests (id) ON DELETE CASCADE,
  org_id             uuid NOT NULL,
  class_id           uuid NOT NULL,
  owner_id           uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  -- The assignment, or the quiz of the attempt.
  assessment_id      uuid NOT NULL REFERENCES assessments (id) ON DELETE CASCADE,
  member_id          uuid NOT NULL,
  target             text NOT NULL CHECK (target IN ('assignment', 'answer')),
  attempt_id         uuid REFERENCES attempts (id) ON DELETE CASCADE,
  question_id        uuid,
  -- The class's AI language when asked (M9-T07), the comments' language.
  language           text NOT NULL CHECK (language IN ('fr', 'ar', 'en')),
  -- What it was made on (set when the result is stored).
  submission_rev     integer,
  max_points         numeric(7, 2),
  rubric_source_id   uuid,
  rubric_attached_at timestamptz,
  -- The result: points (the rubric's capped total once every criterion has
  -- a level, else the points suggested), the levels, how many items were
  -- dropped, the overall comment.
  points             numeric(7, 2) CHECK (points IS NULL OR points >= 0),
  criteria           jsonb CHECK (criteria IS NULL OR (jsonb_typeof(criteria) = 'array' AND pg_column_size(criteria) <= 262144)),
  dropped            integer NOT NULL DEFAULT 0 CHECK (dropped >= 0),
  comment            text CHECK (comment IS NULL OR length(comment) <= 2000),
  created_at         timestamptz NOT NULL DEFAULT now(),
  expires_at         timestamptz NOT NULL DEFAULT now() + interval '7 days',
  CHECK ((target = 'answer') = (attempt_id IS NOT NULL AND question_id IS NOT NULL)),
  CHECK (target = 'answer' OR (attempt_id IS NULL AND question_id IS NULL)),
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id) ON DELETE CASCADE
);
-- The grader's lists: an assignment's students, a question's answers.
CREATE INDEX ai_suggestions_item_idx ON ai_suggestions (assessment_id, created_at DESC);
CREATE INDEX ai_suggestions_member_idx ON ai_suggestions (member_id);
CREATE INDEX ai_suggestions_attempt_idx ON ai_suggestions (attempt_id) WHERE attempt_id IS NOT NULL;
CREATE INDEX ai_suggestions_expires_idx ON ai_suggestions (expires_at);
SELECT app_enable_org_rls('ai_suggestions');
GRANT SELECT, INSERT ON ai_suggestions TO kourassa_app;
GRANT UPDATE (submission_rev, max_points, rubric_source_id, rubric_attached_at, points, criteria, dropped, comment) ON ai_suggestions TO kourassa_app;
-- The purge below runs as the table's owner, across orgs.
CREATE POLICY ai_purge ON ai_suggestions TO CURRENT_USER USING (true) WITH CHECK (true);

-- +goose StatementBegin
CREATE FUNCTION app_purge_ai_suggestions(p_now timestamptz) RETURNS integer
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  -- p_now is the caller's clock (tests move it), never more than a minute ahead of the database's.
  t timestamptz := least(p_now, now() + interval '1 minute');
  n integer;
BEGIN
  -- Bounded per run (the sweeper runs hourly).
  DELETE FROM ai_suggestions WHERE request_id IN (SELECT request_id FROM ai_suggestions WHERE expires_at <= t LIMIT 10000);
  GET DIAGNOSTICS n = ROW_COUNT;
  RETURN n;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_purge_ai_suggestions(timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_purge_ai_suggestions(timestamptz) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_purge_ai_suggestions(timestamptz);
DROP TABLE ai_suggestions;
