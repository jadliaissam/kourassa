-- Open-quiz badges (M3-T10): a quiz's opening and closing are announced on
-- its class topic (quiz.opened, quiz.closed; IDs only). window_announced is
-- the last one announced: the publish of a quiz already open and a close by
-- hand announce in their transaction; the sweeper
-- (quizzes.announce_windows) announces the openings and closings that come
-- with the clock. It reads assessments through question_use_lookup (00049).

-- +goose Up
ALTER TABLE assessments ADD COLUMN window_announced text NOT NULL DEFAULT 'none' CHECK (window_announced IN ('none', 'opened', 'closed'));
GRANT UPDATE (window_announced) ON assessments TO kourassa_app;
-- The quizzes published before this migration count as announced as they
-- stand: the first sweeper run sends no burst of old news.
UPDATE assessments SET window_announced = CASE
    WHEN state = 'closed' OR closes_at <= now() THEN 'closed'
    WHEN opens_at <= now() THEN 'opened'
    ELSE 'none' END
WHERE kind = 'quiz' AND state <> 'draft' AND opens_at IS NOT NULL AND closes_at IS NOT NULL;
-- The sweeper's look-up: published quizzes whose window has news.
CREATE INDEX assessments_window_idx ON assessments (opens_at, closes_at) WHERE state IN ('scheduled', 'open') AND window_announced <> 'closed';

-- +goose StatementBegin
CREATE FUNCTION app_due_quiz_windows(p_now timestamptz, p_limit integer)
RETURNS TABLE (id uuid, org_id uuid, class_id uuid, event text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT a.id, a.org_id, a.class_id,
         CASE WHEN a.closes_at <= least(p_now, now() + interval '1 minute') THEN 'closed' ELSE 'opened' END
  FROM assessments a
  WHERE a.kind = 'quiz' AND a.state IN ('scheduled', 'open') AND a.window_announced <> 'closed'
    AND a.opens_at IS NOT NULL AND a.closes_at IS NOT NULL
    -- p_now is the caller's clock (tests move it), never more than a minute ahead of the database's.
    AND ((a.window_announced = 'none' AND a.opens_at <= least(p_now, now() + interval '1 minute'))
      OR a.closes_at <= least(p_now, now() + interval '1 minute'))
  ORDER BY a.opens_at
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_due_quiz_windows(timestamptz, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_due_quiz_windows(timestamptz, integer) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_due_quiz_windows(timestamptz, integer);
DROP INDEX assessments_window_idx;
REVOKE UPDATE (window_announced) ON assessments FROM kourassa_app;
ALTER TABLE assessments DROP COLUMN window_announced;
