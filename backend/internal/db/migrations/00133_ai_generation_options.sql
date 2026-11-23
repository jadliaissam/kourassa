-- AI generation options (UX7-T04s). Spec: docs/specs/ai.md "Generation
-- options (UX7-T04s)".
--
-- ai_generations keeps what the professor chose beyond the topic and the
-- pages: pasted text (the professor's own words about their course, kept 7
-- days like the topic), style examples (ids of the course's questions), a
-- level, extra tags, three switches, per-kind counts, and what came of the
-- run (the pasted text's and pages' word count, the dropped split into
-- invalid and duplicate; "dropped" stays the total). The topic becomes
-- optional (a generation needs one of topic, text, pages).
--
-- ai_question_drafts gets the extra tags (added after IA when accepted) and
-- the cited source passage (nullable, 500 characters at most).
--
-- ai_requests gets the status 'canceled' (finished_at set, as done and
-- failed), so a professor can stop a queued or running generation.
--
-- Additive: new nullable or defaulted columns, and two CHECKs relaxed (the
-- topic's lower bound, the statuses). Nothing is dropped from the data.

-- +goose Up
ALTER TABLE ai_generations DROP CONSTRAINT ai_generations_topic_check;
ALTER TABLE ai_generations ADD CONSTRAINT ai_generations_topic_check CHECK (length(topic) <= 500);
ALTER TABLE ai_generations
  ADD COLUMN source_text      text    NOT NULL DEFAULT '' CHECK (length(source_text) <= 30000),
  ADD COLUMN source_words     integer NOT NULL DEFAULT 0 CHECK (source_words >= 0),
  ADD COLUMN example_ids      uuid[]  NOT NULL DEFAULT '{}' CHECK (cardinality(example_ids) <= 3),
  ADD COLUMN level            text    NOT NULL DEFAULT 'mixed' CHECK (level IN ('discovery', 'intermediate', 'advanced', 'mixed')),
  ADD COLUMN tags             text[]  NOT NULL DEFAULT '{}' CHECK (cardinality(tags) <= 8),
  ADD COLUMN explain          boolean NOT NULL DEFAULT false,
  ADD COLUMN cite_source      boolean NOT NULL DEFAULT false,
  ADD COLUMN avoid_duplicates boolean NOT NULL DEFAULT false,
  ADD COLUMN counts           jsonb CHECK (counts IS NULL OR jsonb_typeof(counts) = 'object'),
  ADD COLUMN dropped_invalid   integer NOT NULL DEFAULT 0 CHECK (dropped_invalid >= 0),
  ADD COLUMN dropped_duplicate integer NOT NULL DEFAULT 0 CHECK (dropped_duplicate >= 0);
-- Rows made before this migration dropped only invalid questions.
UPDATE ai_generations SET dropped_invalid = dropped;
GRANT UPDATE (dropped_invalid, dropped_duplicate) ON ai_generations TO kourassa_app;

ALTER TABLE ai_question_drafts
  ADD COLUMN tags         text[] NOT NULL DEFAULT '{}' CHECK (cardinality(tags) <= 8),
  ADD COLUMN source_quote text CHECK (source_quote IS NULL OR length(source_quote) BETWEEN 1 AND 500);

-- NOT VALID then VALIDATE: the validation takes a lighter lock than a plain ADD.
ALTER TABLE ai_requests DROP CONSTRAINT ai_requests_status_check, DROP CONSTRAINT ai_requests_check1;
ALTER TABLE ai_requests
  ADD CONSTRAINT ai_requests_status_check CHECK (status IN ('queued', 'running', 'done', 'failed', 'canceled')) NOT VALID,
  ADD CONSTRAINT ai_requests_check1 CHECK ((status IN ('done', 'failed', 'canceled')) = (finished_at IS NOT NULL)) NOT VALID;
ALTER TABLE ai_requests VALIDATE CONSTRAINT ai_requests_status_check;
ALTER TABLE ai_requests VALIDATE CONSTRAINT ai_requests_check1;

-- The open-request count reads the canceled requests still in flight (the
-- cancel keeps their slot until the call settles): a small partial index.
CREATE INDEX ai_requests_canceled_idx ON ai_requests (owner_id, finished_at) WHERE status = 'canceled' AND tokens_in = 0 AND tokens_out = 0;

-- +goose Down
DROP INDEX ai_requests_canceled_idx;
-- Rows the old CHECKs refuse are rewritten first.
UPDATE ai_requests SET status = 'failed', error_code = 'ai_canceled' WHERE status = 'canceled';
UPDATE ai_generations SET topic = '-' WHERE topic = '';
ALTER TABLE ai_requests DROP CONSTRAINT ai_requests_check1;
ALTER TABLE ai_requests ADD CONSTRAINT ai_requests_check1 CHECK ((status IN ('done', 'failed')) = (finished_at IS NOT NULL));
ALTER TABLE ai_requests DROP CONSTRAINT ai_requests_status_check;
ALTER TABLE ai_requests ADD CONSTRAINT ai_requests_status_check CHECK (status IN ('queued', 'running', 'done', 'failed'));
ALTER TABLE ai_question_drafts DROP COLUMN source_quote, DROP COLUMN tags;
ALTER TABLE ai_generations
  DROP COLUMN dropped_duplicate, DROP COLUMN dropped_invalid, DROP COLUMN counts, DROP COLUMN avoid_duplicates,
  DROP COLUMN cite_source, DROP COLUMN explain, DROP COLUMN tags, DROP COLUMN level, DROP COLUMN example_ids,
  DROP COLUMN source_words, DROP COLUMN source_text;
ALTER TABLE ai_generations DROP CONSTRAINT ai_generations_topic_check;
ALTER TABLE ai_generations ADD CONSTRAINT ai_generations_topic_check CHECK (length(topic) BETWEEN 1 AND 500);
