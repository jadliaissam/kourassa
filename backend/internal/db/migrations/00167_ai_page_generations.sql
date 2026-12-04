-- Page content generation (AI-T02s). Spec: docs/specs/ai.md ("Page content
-- generation (AI-T02s)"). The professor asks, with their own key, for the
-- Markdown content of one page of their course; the web pastes the text into
-- the page editor (the server writes nothing to the course).
--
-- ai_page_generations: one row per page request, owner RLS. It holds the
-- professor's optional instructions for the page (prompt) only until the run
-- settles (cleared then, done, failed or canceled), and the answer (markdown)
-- for the GET of the request; kept 1 hour (expires_at), purged hourly by
-- app_purge_ai_page_generations. Goes with the request, the page, the course
-- and the account (cascade). ai_requests itself keeps ids and tokens only.
--
-- ai_requests.kind gains 'page'.
-- Additive: a new table, a widened CHECK and a function; older binaries
-- never read them.

-- +goose Up
-- NOT VALID then VALIDATE: the validation takes a lighter lock than a plain ADD.
ALTER TABLE ai_requests DROP CONSTRAINT ai_requests_kind_check;
ALTER TABLE ai_requests ADD CONSTRAINT ai_requests_kind_check CHECK (kind IN ('key_test', 'generate', 'suggest', 'section', 'page')) NOT VALID;
ALTER TABLE ai_requests VALIDATE CONSTRAINT ai_requests_kind_check;

CREATE TABLE ai_page_generations (
  request_id uuid PRIMARY KEY REFERENCES ai_requests (id) ON DELETE CASCADE,
  owner_id   uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  course_id  uuid NOT NULL,
  item_id    uuid NOT NULL REFERENCES course_items (id) ON DELETE CASCADE,
  -- The professor's instructions for this page, until the run settles.
  prompt     text CHECK (prompt IS NULL OR length(prompt) BETWEEN 1 AND 4000),
  -- The result, set when the request is done (a page's bound).
  markdown   text CHECK (markdown IS NULL OR length(markdown) <= 100000),
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL DEFAULT now() + interval '1 hour',
  FOREIGN KEY (course_id, owner_id) REFERENCES courses (id, owner_id) ON DELETE CASCADE
);
-- The cascades from the account, the course and the page; the purge.
CREATE INDEX ai_page_generations_owner_idx ON ai_page_generations (owner_id);
CREATE INDEX ai_page_generations_course_idx ON ai_page_generations (course_id);
CREATE INDEX ai_page_generations_item_idx ON ai_page_generations (item_id);
CREATE INDEX ai_page_generations_expires_idx ON ai_page_generations (expires_at);
SELECT app_enable_owner_rls('ai_page_generations');
GRANT SELECT, INSERT ON ai_page_generations TO kourassa_app;
GRANT UPDATE (prompt, markdown) ON ai_page_generations TO kourassa_app;
-- The purge below runs as the table's owner, across professors.
CREATE POLICY ai_purge ON ai_page_generations TO CURRENT_USER USING (true) WITH CHECK (true);

-- +goose StatementBegin
CREATE FUNCTION app_purge_ai_page_generations(p_now timestamptz) RETURNS integer
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  -- p_now is the caller's clock (tests move it), never more than a minute ahead of the database's.
  t timestamptz := least(p_now, now() + interval '1 minute');
  n integer;
BEGIN
  -- Bounded per run (the sweeper runs hourly).
  DELETE FROM ai_page_generations WHERE request_id IN (SELECT request_id FROM ai_page_generations WHERE expires_at <= t LIMIT 10000);
  GET DIAGNOSTICS n = ROW_COUNT;
  RETURN n;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_purge_ai_page_generations(timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_purge_ai_page_generations(timestamptz) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_purge_ai_page_generations(timestamptz);
DROP TABLE ai_page_generations;
-- Rows the old CHECK refuses are rewritten first: a page request keeps
-- counting in the usage as a section generation (an older binary finds no
-- section draft for it and fails it ai_target_gone if it is still open).
UPDATE ai_requests SET kind = 'section' WHERE kind = 'page';
ALTER TABLE ai_requests DROP CONSTRAINT ai_requests_kind_check;
ALTER TABLE ai_requests ADD CONSTRAINT ai_requests_kind_check CHECK (kind IN ('key_test', 'generate', 'suggest', 'section'));
