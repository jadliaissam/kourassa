-- The professor's AI instructions in three layers (M9-T09, server half).
-- Spec: docs/specs/ai.md ("Prompts (M9-T09s)"). Each layer is optional text
-- the professor writes about their own teaching, 4,000 characters at most;
-- never student data. The text is read by the AI worker when a request runs
-- and sent to the provider; it is never copied into ai_requests, a job
-- payload, an audit row or a log.
--
-- professor_ai_settings: the professor's own AI settings, for now the
-- professor prompt sent with every request of theirs (section generation,
-- question generation, grading suggestions). Owner RLS; goes with the account.
--
-- class_ai_prompts: one class prompt per professor per class (owner,
-- 2026-11-19: the key is the class plus the professor, never shared between
-- professors). Owner RLS on owner_id (the professor): another professor never
-- reads or writes it, whatever the class. Goes with the account and with the
-- class (the class purge deletes the class row: cascade).
--
-- course_section_ai_prompts: the section prompt, the course owner's, sent
-- only with "Générer le contenu" for that section. A table of its own, not a
-- column of course_sections, so the course's collaborators (whose policies
-- on course_sections read and, for an editor, update every column, 00109)
-- never read or write it: owner RLS only. Not copied with a section. Goes
-- with the section, the course and the account (cascade).
--
-- ai_section_drafts: a section generation's Markdown, waiting for the
-- professor (a draft: nothing is saved into the course or published by the
-- AI; the professor saves it through the course's page save). Owner RLS;
-- kept 7 days (app_purge_ai_section_drafts), gone with the request, the
-- section, the course or the class.
--
-- ai_generations.class_id: the class a question generation names (its prompt
-- frames the request); set null when the class goes.
--
-- ai_requests.kind gains 'section'.
-- Additive: new tables, a nullable column, a widened CHECK and a
-- function; older binaries never read them.

-- +goose Up
CREATE TABLE professor_ai_settings (
  owner_id   uuid PRIMARY KEY REFERENCES accounts (id) ON DELETE CASCADE,
  prompt     text NOT NULL CHECK (length(prompt) BETWEEN 1 AND 4000),
  updated_at timestamptz NOT NULL DEFAULT now()
);
SELECT app_enable_owner_rls('professor_ai_settings');
GRANT SELECT, INSERT, DELETE ON professor_ai_settings TO kourassa_app;
GRANT UPDATE (prompt, updated_at) ON professor_ai_settings TO kourassa_app;

CREATE TABLE class_ai_prompts (
  class_id   uuid NOT NULL REFERENCES classes (id) ON DELETE CASCADE,
  owner_id   uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  prompt     text NOT NULL CHECK (length(prompt) BETWEEN 1 AND 4000),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (class_id, owner_id)
);
-- The account's cascade.
CREATE INDEX class_ai_prompts_owner_idx ON class_ai_prompts (owner_id);
SELECT app_enable_owner_rls('class_ai_prompts');
GRANT SELECT, INSERT, DELETE ON class_ai_prompts TO kourassa_app;
GRANT UPDATE (prompt, updated_at) ON class_ai_prompts TO kourassa_app;

CREATE TABLE course_section_ai_prompts (
  section_id uuid PRIMARY KEY,
  course_id  uuid NOT NULL,
  owner_id   uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  prompt     text NOT NULL CHECK (length(prompt) BETWEEN 1 AND 4000),
  updated_at timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (section_id, course_id) REFERENCES course_sections (id, course_id) ON DELETE CASCADE,
  FOREIGN KEY (course_id, owner_id) REFERENCES courses (id, owner_id) ON DELETE CASCADE
);
-- The account's and the course's cascades.
CREATE INDEX course_section_ai_prompts_owner_idx ON course_section_ai_prompts (owner_id);
CREATE INDEX course_section_ai_prompts_course_idx ON course_section_ai_prompts (course_id);
SELECT app_enable_owner_rls('course_section_ai_prompts');
GRANT SELECT, INSERT, DELETE ON course_section_ai_prompts TO kourassa_app;
GRANT UPDATE (prompt, updated_at) ON course_section_ai_prompts TO kourassa_app;

ALTER TABLE ai_generations ADD COLUMN class_id uuid REFERENCES classes (id) ON DELETE SET NULL;
CREATE INDEX ai_generations_class_idx ON ai_generations (class_id) WHERE class_id IS NOT NULL;

-- NOT VALID then VALIDATE: the validation takes a lighter lock than a plain ADD.
ALTER TABLE ai_requests DROP CONSTRAINT ai_requests_kind_check;
ALTER TABLE ai_requests ADD CONSTRAINT ai_requests_kind_check CHECK (kind IN ('key_test', 'generate', 'suggest', 'section')) NOT VALID;
ALTER TABLE ai_requests VALIDATE CONSTRAINT ai_requests_kind_check;

CREATE TABLE ai_section_drafts (
  request_id uuid PRIMARY KEY REFERENCES ai_requests (id) ON DELETE CASCADE,
  owner_id   uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  course_id  uuid NOT NULL,
  section_id uuid NOT NULL,
  class_id   uuid NOT NULL REFERENCES classes (id) ON DELETE CASCADE,
  -- The class's AI language when asked (M9-T07): the content's language.
  language   text NOT NULL CHECK (language IN ('fr', 'ar', 'en')),
  -- The result, set when the request is done.
  markdown   text CHECK (markdown IS NULL OR length(markdown) <= 100000),
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL DEFAULT now() + interval '7 days',
  FOREIGN KEY (course_id, owner_id) REFERENCES courses (id, owner_id) ON DELETE CASCADE,
  FOREIGN KEY (section_id, course_id) REFERENCES course_sections (id, course_id) ON DELETE CASCADE
);
CREATE INDEX ai_section_drafts_section_idx ON ai_section_drafts (section_id, created_at DESC);
CREATE INDEX ai_section_drafts_class_idx ON ai_section_drafts (class_id);
CREATE INDEX ai_section_drafts_owner_idx ON ai_section_drafts (owner_id);
CREATE INDEX ai_section_drafts_expires_idx ON ai_section_drafts (expires_at);
SELECT app_enable_owner_rls('ai_section_drafts');
GRANT SELECT, INSERT ON ai_section_drafts TO kourassa_app;
GRANT UPDATE (markdown) ON ai_section_drafts TO kourassa_app;
-- The purge below runs as the table's owner, across professors.
CREATE POLICY ai_purge ON ai_section_drafts TO CURRENT_USER USING (true) WITH CHECK (true);

-- +goose StatementBegin
CREATE FUNCTION app_purge_ai_section_drafts(p_now timestamptz) RETURNS integer
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  -- p_now is the caller's clock (tests move it), never more than a minute ahead of the database's.
  t timestamptz := least(p_now, now() + interval '1 minute');
  n integer;
BEGIN
  -- Bounded per run (the sweeper runs hourly).
  DELETE FROM ai_section_drafts WHERE request_id IN (SELECT request_id FROM ai_section_drafts WHERE expires_at <= t LIMIT 10000);
  GET DIAGNOSTICS n = ROW_COUNT;
  RETURN n;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_purge_ai_section_drafts(timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_purge_ai_section_drafts(timestamptz) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_purge_ai_section_drafts(timestamptz);
DROP TABLE ai_section_drafts;
-- Rows the old CHECK refuses are rewritten first: a section request keeps
-- counting in the usage as a generation (an older binary finds no generation
-- row for it and fails it ai_course_gone if it is still open).
UPDATE ai_requests SET kind = 'generate' WHERE kind = 'section';
ALTER TABLE ai_requests DROP CONSTRAINT ai_requests_kind_check;
ALTER TABLE ai_requests ADD CONSTRAINT ai_requests_kind_check CHECK (kind IN ('key_test', 'generate', 'suggest'));
DROP INDEX ai_generations_class_idx;
ALTER TABLE ai_generations DROP COLUMN class_id;
DROP TABLE course_section_ai_prompts;
DROP TABLE class_ai_prompts;
DROP TABLE professor_ai_settings;
