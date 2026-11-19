-- AI question generation (M9-T04a, M9 decision 7). Spec: docs/specs/ai.md
-- ("Question generation").
--
-- ai_generations: what a generate request asks (the topic, the chosen
-- material pages by id, the kinds, the count, the language), kept beside its
-- ai_requests row (which holds no text) for the worker; and what came of it
-- (drafts kept, items dropped as invalid). The professor's own words about
-- their course: no student data. Owner RLS; gone with the request, the
-- course or after 7 days (app_purge_ai_drafts).
--
-- ai_question_drafts: the generated questions, each already checked by
-- internal/questions, waiting for the professor to accept (a normal question
-- is created) or discard them. Nothing enters the bank without an accept.
-- Owner RLS; 7 days, then purged (and never listed once expired).
--
-- app_purge_ai_drafts: the sweeper's purge across owners (a count only).
-- Additive: new tables and a function.

-- +goose Up
CREATE TABLE ai_generations (
  request_id uuid PRIMARY KEY REFERENCES ai_requests (id) ON DELETE CASCADE,
  owner_id   uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  course_id  uuid NOT NULL,
  topic      text NOT NULL CHECK (length(topic) BETWEEN 1 AND 500),
  item_ids   uuid[] NOT NULL DEFAULT '{}' CHECK (cardinality(item_ids) <= 20),
  kinds      text[] NOT NULL CHECK (cardinality(kinds) BETWEEN 1 AND 5
               AND kinds <@ ARRAY['single', 'multiple', 'true_false', 'numeric', 'short_text']::text[]),
  count      integer NOT NULL CHECK (count BETWEEN 1 AND 10),
  language   text NOT NULL CHECK (language IN ('fr', 'ar', 'en')),
  drafts     integer NOT NULL DEFAULT 0 CHECK (drafts BETWEEN 0 AND 10),
  dropped    integer NOT NULL DEFAULT 0 CHECK (dropped >= 0),
  created_at timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (course_id, owner_id) REFERENCES courses (id, owner_id) ON DELETE CASCADE
);
CREATE INDEX ai_generations_course_idx ON ai_generations (course_id, created_at DESC);
CREATE INDEX ai_generations_created_idx ON ai_generations (created_at);
SELECT app_enable_owner_rls('ai_generations');
GRANT SELECT, INSERT ON ai_generations TO kourassa_app;
GRANT UPDATE (drafts, dropped) ON ai_generations TO kourassa_app;

CREATE TABLE ai_question_drafts (
  id             uuid PRIMARY KEY,
  owner_id       uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  course_id      uuid NOT NULL,
  request_id     uuid REFERENCES ai_requests (id) ON DELETE SET NULL,
  position       integer NOT NULL CHECK (position BETWEEN 0 AND 9),
  kind           text NOT NULL CHECK (kind IN ('single', 'multiple', 'true_false', 'numeric', 'short_text')),
  prompt_md      text NOT NULL CHECK (length(prompt_md) BETWEEN 1 AND 20000),
  data           jsonb NOT NULL,
  answer_key     jsonb NOT NULL,
  default_points numeric(6, 2) NOT NULL DEFAULT 1 CHECK (default_points > 0 AND default_points <= 100),
  created_at     timestamptz NOT NULL DEFAULT now(),
  expires_at     timestamptz NOT NULL DEFAULT now() + interval '7 days',
  FOREIGN KEY (course_id, owner_id) REFERENCES courses (id, owner_id) ON DELETE CASCADE
);
CREATE INDEX ai_question_drafts_course_idx ON ai_question_drafts (course_id, created_at DESC, position);
CREATE INDEX ai_question_drafts_expires_idx ON ai_question_drafts (expires_at);
SELECT app_enable_owner_rls('ai_question_drafts');
GRANT SELECT, INSERT, DELETE ON ai_question_drafts TO kourassa_app;

-- +goose StatementBegin
CREATE FUNCTION app_purge_ai_drafts(p_now timestamptz) RETURNS integer
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  -- p_now is the caller's clock (tests move it), never more than a minute ahead of the database's.
  t timestamptz := least(p_now, now() + interval '1 minute');
  n integer;
  m integer;
BEGIN
  -- Bounded per run (the sweeper runs hourly).
  DELETE FROM ai_question_drafts WHERE id IN (SELECT id FROM ai_question_drafts WHERE expires_at <= t LIMIT 10000);
  GET DIAGNOSTICS n = ROW_COUNT;
  DELETE FROM ai_generations WHERE request_id IN (SELECT request_id FROM ai_generations WHERE created_at <= t - interval '7 days' LIMIT 10000);
  GET DIAGNOSTICS m = ROW_COUNT;
  RETURN n + m;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_purge_ai_drafts(timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_purge_ai_drafts(timestamptz) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_purge_ai_drafts(timestamptz);
DROP TABLE ai_question_drafts;
DROP TABLE ai_generations;
