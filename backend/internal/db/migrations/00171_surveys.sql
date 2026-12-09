-- Surveys (SV-T01s, docs/plans/SURVEYS.md; spec docs/specs/surveys.md). A
-- class's professor builds a survey (pages, questions, options, logic),
-- opens and closes it; the class's targeted active students answer it when
-- it is signed-in (access signin or both); anyone holding its public link
-- answers it when it is public (access public or both) and the org allows
-- public surveys.
--
-- orgs.public_surveys_enabled: the org's opt-in (default off). Off, every
-- public link answers 404 (app_public_survey checks it) and no survey can be
-- made public.
-- surveys: the survey and its settings. access signin has no token; public
-- and both carry public_token (random, at least 128 bits) and public_cap.
-- anonymous: a class response keeps no member (survey_respondents only
-- counts). open_notified_at, reminded_at, close_notified_at: for the
-- notification jobs (SV-T02s holds the scheduled ones).
-- survey_pages, survey_questions, survey_options: the form. settings is the
-- question's checked, type-specific configuration (the server writes it).
-- survey_options: kind option (choices, grid columns, ranking items) or row
-- (a grid's rows).
-- survey_logic: one show or hide rule per question or page; the condition
-- names earlier questions by id.
-- survey_responses: a submitted response, source class or public. member_id
-- is set only for an identified class response.
-- survey_answers: one typed value per question (a grid: one per row, item
-- the row's value).
-- survey_respondents: who answered a class survey and how often (never what):
-- the cap per student, "has answered" for an anonymous survey.
-- survey_drafts: a student's saved draft (checked answers, not a response).
-- survey_public_devices: the soft one-response-per-device rule (a hash of a
-- cookie and the survey; never linked to a response, no IP, no agent).
-- survey_recipes: the export recipes (SV-T05s; no route yet).
--
-- Org RLS, forced, on every table; ownership (the class's owner, the active
-- member) is in the queries. Everything goes with the class (cascade); the
-- responses, respondents and drafts of a member with the member. The student
-- purge keeps the rows with the "former" member and the merge moves them
-- with the membership (no function change; SV-T02s adds the data-rights
-- steps). No file reference (the file question comes with SV-T02s).
--
-- Additive: one column with a default, nine new tables and one function;
-- older binaries never read them.

-- +goose Up
ALTER TABLE orgs ADD COLUMN public_surveys_enabled boolean NOT NULL DEFAULT false;
-- orgs already has a table-wide UPDATE grant (00002).

CREATE TABLE surveys (
  id                uuid PRIMARY KEY,
  org_id            uuid NOT NULL,
  class_id          uuid NOT NULL,
  title             text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
  description       text NOT NULL DEFAULT '' CHECK (length(description) <= 10000),
  thanks_message    text NOT NULL DEFAULT '' CHECK (length(thanks_message) <= 2000),
  status            text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'open', 'closed')),
  opens_at          timestamptz,
  closes_at         timestamptz,
  anonymous         boolean NOT NULL DEFAULT false,
  max_responses     smallint NOT NULL DEFAULT 1 CHECK (max_responses BETWEEN 1 AND 20),
  allow_edit        boolean NOT NULL DEFAULT false,
  allow_draft       boolean NOT NULL DEFAULT true,
  group_ids         uuid[] NOT NULL DEFAULT '{}' CHECK (cardinality(group_ids) <= 20),
  reminder_hours    smallint CHECK (reminder_hours BETWEEN 1 AND 168),
  access            text NOT NULL DEFAULT 'signin' CHECK (access IN ('signin', 'public', 'both')),
  public_token      text UNIQUE CHECK (public_token ~ '^[A-Za-z0-9_-]{32,64}$'),
  public_paused     boolean NOT NULL DEFAULT false,
  public_cap        integer CHECK (public_cap BETWEEN 1 AND 5000),
  public_pow        boolean NOT NULL DEFAULT true,
  template          text CHECK (length(template) BETWEEN 1 AND 50),
  opened_at         timestamptz,
  closed_at         timestamptz,
  open_notified_at  timestamptz,
  reminded_at       timestamptz,
  close_notified_at timestamptz,
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT surveys_window_check CHECK (opens_at IS NULL OR closes_at IS NULL OR closes_at > opens_at),
  CONSTRAINT surveys_anonymous_edit_check CHECK (NOT (anonymous AND allow_edit)),
  CONSTRAINT surveys_token_check CHECK ((access = 'signin') = (public_token IS NULL)),
  CONSTRAINT surveys_cap_check CHECK ((access = 'signin') = (public_cap IS NULL)),
  UNIQUE (id, class_id, org_id),
  FOREIGN KEY (class_id, org_id) REFERENCES classes (id, org_id) ON DELETE CASCADE
);
-- The class's list and its cascade.
CREATE INDEX surveys_class_idx ON surveys (class_id, created_at);
SELECT app_enable_org_rls('surveys');
GRANT SELECT, INSERT, DELETE ON surveys TO kourassa_app;
GRANT UPDATE (title, description, thanks_message, status, opens_at, closes_at, anonymous, max_responses, allow_edit, allow_draft,
  group_ids, reminder_hours, access, public_token, public_paused, public_cap, public_pow, opened_at, closed_at,
  open_notified_at, reminded_at, close_notified_at, updated_at) ON surveys TO kourassa_app;

CREATE TABLE survey_pages (
  id          uuid PRIMARY KEY,
  survey_id   uuid NOT NULL,
  org_id      uuid NOT NULL,
  class_id    uuid NOT NULL,
  position    smallint NOT NULL CHECK (position BETWEEN 0 AND 19),
  title       text NOT NULL DEFAULT '' CHECK (length(title) <= 200),
  description text NOT NULL DEFAULT '' CHECK (length(description) <= 5000),
  UNIQUE (survey_id, position),
  UNIQUE (id, survey_id),
  FOREIGN KEY (survey_id, class_id, org_id) REFERENCES surveys (id, class_id, org_id) ON DELETE CASCADE
);
SELECT app_enable_org_rls('survey_pages');
GRANT SELECT, INSERT, DELETE ON survey_pages TO kourassa_app;
GRANT UPDATE (title, description) ON survey_pages TO kourassa_app;

CREATE TABLE survey_questions (
  id               uuid PRIMARY KEY,
  survey_id        uuid NOT NULL,
  page_id          uuid NOT NULL,
  org_id           uuid NOT NULL,
  class_id         uuid NOT NULL,
  position         smallint NOT NULL CHECK (position BETWEEN 0 AND 199),
  key              text NOT NULL CHECK (key ~ '^[a-z][a-z0-9_]{0,63}$'),
  type             text NOT NULL CHECK (type IN ('short_text', 'long_text', 'number', 'email', 'url', 'phone', 'date', 'time', 'datetime',
                     'single_choice', 'multiple_choice', 'yes_no', 'rating', 'likert', 'ranking', 'slider', 'statement')),
  label            text NOT NULL CHECK (length(label) BETWEEN 1 AND 10000),
  help             text NOT NULL DEFAULT '' CHECK (length(help) <= 2000),
  placeholder      text NOT NULL DEFAULT '' CHECK (length(placeholder) <= 200),
  required         boolean NOT NULL DEFAULT false,
  default_value    text CHECK (length(default_value) <= 1000),
  institutional_id boolean NOT NULL DEFAULT false,
  settings         jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(settings) = 'object' AND length(settings::text) <= 16384),
  UNIQUE (survey_id, position),
  UNIQUE (survey_id, key),
  UNIQUE (id, survey_id),
  FOREIGN KEY (page_id, survey_id) REFERENCES survey_pages (id, survey_id) ON DELETE CASCADE,
  FOREIGN KEY (survey_id, class_id, org_id) REFERENCES surveys (id, class_id, org_id) ON DELETE CASCADE
);
CREATE INDEX survey_questions_page_idx ON survey_questions (page_id);
SELECT app_enable_org_rls('survey_questions');
GRANT SELECT, INSERT, DELETE ON survey_questions TO kourassa_app;
-- Once a survey has responses only the wording changes (docs/specs/surveys.md §3);
-- settings for the scale labels (min_label, max_label), the rest unchanged.
GRANT UPDATE (label, help, placeholder, default_value, settings) ON survey_questions TO kourassa_app;

CREATE TABLE survey_options (
  id          uuid PRIMARY KEY,
  question_id uuid NOT NULL,
  survey_id   uuid NOT NULL,
  org_id      uuid NOT NULL,
  class_id    uuid NOT NULL,
  kind        text NOT NULL DEFAULT 'option' CHECK (kind IN ('option', 'row')),
  position    smallint NOT NULL CHECK (position BETWEEN 0 AND 99),
  value       text NOT NULL CHECK (value ~ '^[A-Za-z0-9_.-]{1,100}$'),
  label       text NOT NULL CHECK (length(label) BETWEEN 1 AND 500),
  exclusive   boolean NOT NULL DEFAULT false,
  UNIQUE (question_id, kind, value),
  UNIQUE (question_id, kind, position),
  FOREIGN KEY (question_id, survey_id) REFERENCES survey_questions (id, survey_id) ON DELETE CASCADE,
  FOREIGN KEY (survey_id, class_id, org_id) REFERENCES surveys (id, class_id, org_id) ON DELETE CASCADE
);
CREATE INDEX survey_options_survey_idx ON survey_options (survey_id);
SELECT app_enable_org_rls('survey_options');
GRANT SELECT, INSERT, DELETE ON survey_options TO kourassa_app;
GRANT UPDATE (label) ON survey_options TO kourassa_app;

CREATE TABLE survey_logic (
  id          uuid PRIMARY KEY,
  survey_id   uuid NOT NULL,
  org_id      uuid NOT NULL,
  class_id    uuid NOT NULL,
  question_id uuid UNIQUE,
  page_id     uuid UNIQUE,
  action      text NOT NULL CHECK (action IN ('show', 'hide')),
  condition   jsonb NOT NULL CHECK (jsonb_typeof(condition) = 'object' AND length(condition::text) <= 8192),
  CONSTRAINT survey_logic_target_check CHECK (num_nonnulls(question_id, page_id) = 1),
  FOREIGN KEY (question_id, survey_id) REFERENCES survey_questions (id, survey_id) ON DELETE CASCADE,
  FOREIGN KEY (page_id, survey_id) REFERENCES survey_pages (id, survey_id) ON DELETE CASCADE,
  FOREIGN KEY (survey_id, class_id, org_id) REFERENCES surveys (id, class_id, org_id) ON DELETE CASCADE
);
CREATE INDEX survey_logic_survey_idx ON survey_logic (survey_id);
SELECT app_enable_org_rls('survey_logic');
-- Never updated: the form's replace rewrites the rules.
GRANT SELECT, INSERT, DELETE ON survey_logic TO kourassa_app;

CREATE TABLE survey_responses (
  id           uuid PRIMARY KEY,
  survey_id    uuid NOT NULL,
  org_id       uuid NOT NULL,
  class_id     uuid NOT NULL,
  source       text NOT NULL CHECK (source IN ('class', 'public')),
  member_id    uuid,
  submitted_at timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT survey_responses_member_check CHECK (source = 'class' OR member_id IS NULL),
  UNIQUE (id, survey_id),
  FOREIGN KEY (survey_id, class_id, org_id) REFERENCES surveys (id, class_id, org_id) ON DELETE CASCADE,
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id) ON DELETE CASCADE
);
-- The caps (per source) and the results; the member's own responses and cascade.
CREATE INDEX survey_responses_survey_idx ON survey_responses (survey_id, source);
CREATE INDEX survey_responses_member_idx ON survey_responses (member_id) WHERE member_id IS NOT NULL;
SELECT app_enable_org_rls('survey_responses');
GRANT SELECT, INSERT, DELETE ON survey_responses TO kourassa_app;
GRANT UPDATE (updated_at) ON survey_responses TO kourassa_app;

CREATE TABLE survey_answers (
  response_id    uuid NOT NULL,
  question_id    uuid NOT NULL,
  item           text NOT NULL DEFAULT '' CHECK (length(item) <= 100),
  survey_id      uuid NOT NULL,
  org_id         uuid NOT NULL,
  class_id       uuid NOT NULL,
  value_text     text CHECK (length(value_text) <= 10000),
  value_number   numeric,
  value_date     date,
  value_time     time,
  value_datetime timestamp,
  value_bool     boolean,
  value_choices  text[] CHECK (cardinality(value_choices) <= 100),
  value_other    text CHECK (length(value_other) <= 1000),
  CONSTRAINT survey_answers_value_check CHECK (num_nonnulls(value_text, value_number, value_date, value_time, value_datetime, value_bool,
    value_choices, value_other) >= 1),
  PRIMARY KEY (response_id, question_id, item),
  FOREIGN KEY (response_id, survey_id) REFERENCES survey_responses (id, survey_id) ON DELETE CASCADE,
  FOREIGN KEY (question_id, survey_id) REFERENCES survey_questions (id, survey_id) ON DELETE CASCADE,
  FOREIGN KEY (survey_id, class_id, org_id) REFERENCES surveys (id, class_id, org_id) ON DELETE CASCADE
);
CREATE INDEX survey_answers_question_idx ON survey_answers (question_id);
-- The survey's cascade (a survey delete, a class purge) and its results.
CREATE INDEX survey_answers_survey_idx ON survey_answers (survey_id);
SELECT app_enable_org_rls('survey_answers');
-- An edit replaces the response's answers (delete, insert).
GRANT SELECT, INSERT, DELETE ON survey_answers TO kourassa_app;

CREATE TABLE survey_respondents (
  survey_id       uuid NOT NULL,
  member_id       uuid NOT NULL,
  org_id          uuid NOT NULL,
  class_id        uuid NOT NULL,
  submitted_count smallint NOT NULL CHECK (submitted_count BETWEEN 1 AND 20),
  PRIMARY KEY (survey_id, member_id),
  FOREIGN KEY (survey_id, class_id, org_id) REFERENCES surveys (id, class_id, org_id) ON DELETE CASCADE,
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id) ON DELETE CASCADE
);
CREATE INDEX survey_respondents_member_idx ON survey_respondents (member_id);
SELECT app_enable_org_rls('survey_respondents');
GRANT SELECT, INSERT, DELETE ON survey_respondents TO kourassa_app;
GRANT UPDATE (submitted_count) ON survey_respondents TO kourassa_app;

CREATE TABLE survey_drafts (
  survey_id  uuid NOT NULL,
  member_id  uuid NOT NULL,
  org_id     uuid NOT NULL,
  class_id   uuid NOT NULL,
  answers    jsonb NOT NULL CHECK (jsonb_typeof(answers) = 'object' AND length(answers::text) <= 300000),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (survey_id, member_id),
  FOREIGN KEY (survey_id, class_id, org_id) REFERENCES surveys (id, class_id, org_id) ON DELETE CASCADE,
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id) ON DELETE CASCADE
);
CREATE INDEX survey_drafts_member_idx ON survey_drafts (member_id);
SELECT app_enable_org_rls('survey_drafts');
GRANT SELECT, INSERT, DELETE ON survey_drafts TO kourassa_app;
GRANT UPDATE (answers, updated_at) ON survey_drafts TO kourassa_app;

CREATE TABLE survey_public_devices (
  survey_id   uuid NOT NULL,
  device_hash bytea NOT NULL CHECK (length(device_hash) = 32),
  org_id      uuid NOT NULL,
  class_id    uuid NOT NULL,
  PRIMARY KEY (survey_id, device_hash),
  FOREIGN KEY (survey_id, class_id, org_id) REFERENCES surveys (id, class_id, org_id) ON DELETE CASCADE
);
SELECT app_enable_org_rls('survey_public_devices');
GRANT SELECT, INSERT, DELETE ON survey_public_devices TO kourassa_app;

CREATE TABLE survey_recipes (
  id         uuid PRIMARY KEY,
  survey_id  uuid NOT NULL,
  org_id     uuid NOT NULL,
  class_id   uuid NOT NULL,
  name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
  recipe     jsonb NOT NULL CHECK (jsonb_typeof(recipe) = 'object' AND length(recipe::text) <= 65536),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (survey_id, name),
  FOREIGN KEY (survey_id, class_id, org_id) REFERENCES surveys (id, class_id, org_id) ON DELETE CASCADE
);
SELECT app_enable_org_rls('survey_recipes');
GRANT SELECT, INSERT, DELETE ON survey_recipes TO kourassa_app;
GRANT UPDATE (name, recipe, updated_at) ON survey_recipes TO kourassa_app;

-- The purges, the member delete and the merge (definers) run as the table
-- owner under FORCE RLS (00031, 00061, 00113, 00114).
CREATE POLICY purge_class ON surveys TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON survey_pages TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON survey_questions TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON survey_options TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON survey_logic TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON survey_responses TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_student ON survey_responses TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON survey_responses TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON survey_answers TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON survey_answers TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON survey_respondents TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_student ON survey_respondents TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON survey_respondents TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON survey_drafts TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_student ON survey_drafts TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON survey_drafts TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON survey_public_devices TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON survey_recipes TO CURRENT_USER USING (true) WITH CHECK (true);
-- The public lookup (a definer, below) reads surveys as the owner.
CREATE POLICY public_link_lookup ON surveys FOR SELECT TO CURRENT_USER USING (true);

-- The survey a public link opens, when it answers: the token matches, the
-- survey is public or both, not paused, open and inside its window, its org
-- allows public surveys, and the class is not read-only (neither it nor the
-- org archived, its owner active).
-- Only the ids: the request then reads in the org's scope. Nothing for any
-- other link (one 404 for unknown, paused, closed and off).
-- +goose StatementBegin
CREATE FUNCTION app_public_survey(p_token text)
RETURNS TABLE (survey_id uuid, org_id uuid, class_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT s.id, s.org_id, s.class_id
  FROM surveys s
  JOIN orgs o ON o.id = s.org_id
  JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id
  JOIN accounts acc ON acc.id = c.owner_id AND acc.status = 'active'
  JOIN org_memberships om ON om.org_id = s.org_id AND om.professor_id = c.owner_id AND om.status = 'active'
  WHERE s.public_token = p_token AND s.access IN ('public', 'both') AND NOT s.public_paused
    AND s.status = 'open' AND (s.opens_at IS NULL OR s.opens_at <= now()) AND (s.closes_at IS NULL OR s.closes_at > now())
    AND o.public_surveys_enabled AND o.archived_at IS NULL AND c.archived_at IS NULL
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_public_survey(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_public_survey(text) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_public_survey(text);
DROP TABLE survey_recipes;
DROP TABLE survey_public_devices;
DROP TABLE survey_drafts;
DROP TABLE survey_respondents;
DROP INDEX survey_answers_survey_idx;
DROP TABLE survey_answers;
DROP TABLE survey_responses;
DROP TABLE survey_logic;
DROP TABLE survey_options;
DROP TABLE survey_questions;
DROP TABLE survey_pages;
DROP TABLE surveys;
ALTER TABLE orgs DROP COLUMN public_surveys_enabled;
