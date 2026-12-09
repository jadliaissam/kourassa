-- Surveys (SV-T01s, docs/specs/surveys.md). The professor's queries name the
-- class the caller checked with classes.Owned or classes.Locked; the
-- student's name their active membership; the public ones run in the org
-- scope app_public_survey returned.

-- name: ListSurveys :many
SELECT sqlc.embed(s),
       (SELECT count(*) FROM survey_responses r WHERE r.survey_id = s.id AND r.org_id = s.org_id AND r.source = 'class') AS class_responses,
       (SELECT count(*) FROM survey_responses r WHERE r.survey_id = s.id AND r.org_id = s.org_id AND r.source = 'public') AS public_responses,
       (SELECT count(*) FROM survey_drafts d WHERE d.survey_id = s.id AND d.org_id = s.org_id) AS drafts,
       (SELECT count(*) FROM survey_questions q WHERE q.survey_id = s.id AND q.org_id = s.org_id AND q.type <> 'statement') AS questions
FROM surveys s
WHERE s.class_id = @class_id AND s.org_id = @org_id AND (sqlc.narg(id)::uuid IS NULL OR s.id = sqlc.narg(id)::uuid)
ORDER BY s.created_at DESC, s.id
LIMIT 500;

-- The class row is locked by the caller (classes.Locked): the count bound holds.
-- name: CountSurveys :one
SELECT count(*) FROM surveys WHERE class_id = @class_id AND org_id = @org_id;

-- name: CreateSurvey :exec
INSERT INTO surveys (id, org_id, class_id, title, description, thanks_message, opens_at, closes_at, anonymous, max_responses,
  allow_edit, allow_draft, group_ids, reminder_hours, access, public_token, public_paused, public_cap, public_pow, template)
VALUES (@id, @org_id, @class_id, @title, @description, @thanks_message, sqlc.narg(opens_at), sqlc.narg(closes_at), @anonymous, @max_responses,
  @allow_edit, @allow_draft, @group_ids::uuid[], sqlc.narg(reminder_hours), @access, sqlc.narg(public_token), @public_paused,
  sqlc.narg(public_cap), @public_pow, sqlc.narg(template));

-- name: LockSurvey :one
SELECT * FROM surveys
WHERE id = @id AND class_id = @class_id AND org_id = @org_id
FOR UPDATE;

-- name: UpdateSurveySettings :exec
UPDATE surveys
SET title = @title, description = @description, thanks_message = @thanks_message, opens_at = sqlc.narg(opens_at),
    closes_at = sqlc.narg(closes_at), anonymous = @anonymous, max_responses = @max_responses, allow_edit = @allow_edit,
    allow_draft = @allow_draft, group_ids = @group_ids::uuid[], reminder_hours = sqlc.narg(reminder_hours), updated_at = now()
WHERE id = @id AND class_id = @class_id AND org_id = @org_id;

-- name: DeleteSurvey :execrows
DELETE FROM surveys WHERE id = @id AND class_id = @class_id AND org_id = @org_id;

-- name: SetSurveyAccess :exec
UPDATE surveys
SET access = @access, public_token = sqlc.narg(public_token), public_cap = sqlc.narg(public_cap), public_pow = @public_pow,
    public_paused = @public_paused, closes_at = coalesce(sqlc.narg(closes_at), closes_at), updated_at = now()
WHERE id = @id AND class_id = @class_id AND org_id = @org_id;

-- name: SetSurveyToken :exec
UPDATE surveys SET public_token = @public_token, updated_at = now()
WHERE id = @id AND class_id = @class_id AND org_id = @org_id AND access <> 'signin';

-- name: SetSurveyPaused :exec
UPDATE surveys SET public_paused = @public_paused, updated_at = now()
WHERE id = @id AND class_id = @class_id AND org_id = @org_id AND access <> 'signin';

-- name: OpenSurvey :exec
UPDATE surveys
SET status = 'open', opened_at = coalesce(opened_at, now()), closed_at = NULL, closes_at = sqlc.narg(closes_at),
    open_notified_at = coalesce(open_notified_at, sqlc.narg(open_notified_at)), updated_at = now()
WHERE id = @id AND class_id = @class_id AND org_id = @org_id;

-- name: CloseSurvey :exec
UPDATE surveys SET status = 'closed', closed_at = now(), updated_at = now()
WHERE id = @id AND class_id = @class_id AND org_id = @org_id;

-- name: CountSurveyResponses :one
SELECT count(*) FROM survey_responses WHERE survey_id = @survey_id AND org_id = @org_id AND source = @source;

-- name: SurveyHasResponses :one
SELECT EXISTS (SELECT 1 FROM survey_responses WHERE survey_id = @survey_id AND org_id = @org_id);

-- ---- The form: four statements for any size ----

-- name: SurveyPages :many
SELECT id, position, title, description FROM survey_pages
WHERE survey_id = @survey_id AND org_id = @org_id
ORDER BY position
LIMIT 20;

-- name: SurveyQuestions :many
SELECT id, page_id, position, key, type, label, help, placeholder, required, default_value, institutional_id, settings
FROM survey_questions
WHERE survey_id = @survey_id AND org_id = @org_id
ORDER BY position
LIMIT 200;

-- name: SurveyOptions :many
SELECT id, question_id, kind, position, value, label, exclusive FROM survey_options
WHERE survey_id = @survey_id AND org_id = @org_id
ORDER BY question_id, kind, position
LIMIT 20000;

-- name: SurveyLogic :many
SELECT id, question_id, page_id, action, condition FROM survey_logic
WHERE survey_id = @survey_id AND org_id = @org_id
LIMIT 220;

-- Questions, options and rules go with their pages (cascade).
-- name: DeleteSurveyForm :exec
DELETE FROM survey_pages WHERE survey_id = @survey_id AND org_id = @org_id;

-- name: InsertSurveyPages :exec
INSERT INTO survey_pages (id, survey_id, org_id, class_id, position, title, description)
SELECT x.id, @survey_id, @org_id, @class_id, x.position, x.title, x.description
FROM jsonb_to_recordset(@rows::jsonb) AS x(id uuid, position smallint, title text, description text);

-- name: InsertSurveyQuestions :exec
INSERT INTO survey_questions (id, survey_id, page_id, org_id, class_id, position, key, type, label, help, placeholder, required,
  default_value, institutional_id, settings)
SELECT x.id, @survey_id, x.page_id, @org_id, @class_id, x.position, x.key, x.type, x.label, x.help, x.placeholder, x.required,
       x.default_value, x.institutional_id, x.settings
FROM jsonb_to_recordset(@rows::jsonb) AS x(id uuid, page_id uuid, position smallint, key text, type text, label text, help text,
  placeholder text, required boolean, default_value text, institutional_id boolean, settings jsonb);

-- name: InsertSurveyOptions :exec
INSERT INTO survey_options (id, question_id, survey_id, org_id, class_id, kind, position, value, label, exclusive)
SELECT x.id, x.question_id, @survey_id, @org_id, @class_id, x.kind, x.position, x.value, x.label, x.exclusive
FROM jsonb_to_recordset(@rows::jsonb) AS x(id uuid, question_id uuid, kind text, position smallint, value text, label text, exclusive boolean);

-- name: InsertSurveyLogic :exec
INSERT INTO survey_logic (id, survey_id, org_id, class_id, question_id, page_id, action, condition)
SELECT x.id, @survey_id, @org_id, @class_id, x.question_id, x.page_id, x.action, x.condition
FROM jsonb_to_recordset(@rows::jsonb) AS x(id uuid, question_id uuid, page_id uuid, action text, condition jsonb);

-- The wording of a form with responses (one statement per table).
-- name: UpdateSurveyPagesWording :exec
UPDATE survey_pages p SET title = x.title, description = x.description
FROM jsonb_to_recordset(@rows::jsonb) AS x(id uuid, title text, description text)
WHERE p.id = x.id AND p.survey_id = @survey_id AND p.org_id = @org_id;

-- name: UpdateSurveyQuestionsWording :exec
UPDATE survey_questions q SET label = x.label, help = x.help, placeholder = x.placeholder, default_value = x.default_value,
    settings = x.settings
FROM jsonb_to_recordset(@rows::jsonb) AS x(id uuid, label text, help text, placeholder text, default_value text, settings jsonb)
WHERE q.id = x.id AND q.survey_id = @survey_id AND q.org_id = @org_id;

-- name: UpdateSurveyOptionsWording :exec
UPDATE survey_options o SET label = x.label
FROM jsonb_to_recordset(@rows::jsonb) AS x(id uuid, label text)
WHERE o.id = x.id AND o.survey_id = @survey_id AND o.org_id = @org_id;

-- name: TouchSurvey :exec
UPDATE surveys SET updated_at = now() WHERE id = @id AND class_id = @class_id AND org_id = @org_id;

-- The groups among ids that are the class's.
-- name: CountClassGroupsIn :one
SELECT count(*) FROM class_groups WHERE class_id = @class_id AND org_id = @org_id AND id = ANY (@ids::uuid[]);

-- The accounts a survey targets: the class's active members with an active
-- account, in one of the groups (every member when there is none).
-- name: SurveyTargetAccounts :many
SELECT m.account_id
FROM class_members m
JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active' AND a.status = 'active'
  AND (cardinality(@group_ids::uuid[]) = 0 OR EXISTS (
    SELECT 1 FROM member_groups g WHERE g.member_id = m.id AND g.org_id = m.org_id AND g.group_id = ANY (@group_ids::uuid[])))
ORDER BY m.account_id
LIMIT 2000;

-- ---- The student ----

-- The surveys open now to the account in the class, as an active member it
-- targets, with what it has done.
-- name: MySurveys :many
SELECT sqlc.embed(s), m.id AS member_id,
       coalesce((SELECT r.submitted_count FROM survey_respondents r
                 WHERE r.survey_id = s.id AND r.member_id = m.id AND r.org_id = s.org_id), 0)::smallint AS submitted,
       EXISTS (SELECT 1 FROM survey_drafts d WHERE d.survey_id = s.id AND d.member_id = m.id AND d.org_id = s.org_id) AS has_draft
FROM class_members m
JOIN surveys s ON s.class_id = m.class_id AND s.org_id = m.org_id
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.account_id = @account_id AND m.status = 'active'
  AND s.status = 'open' AND s.access IN ('signin', 'both')
  AND (s.opens_at IS NULL OR s.opens_at <= now()) AND (s.closes_at IS NULL OR s.closes_at > now())
  AND (sqlc.narg(id)::uuid IS NULL OR s.id = sqlc.narg(id)::uuid)
  AND (cardinality(s.group_ids) = 0 OR EXISTS (
    SELECT 1 FROM member_groups g WHERE g.member_id = m.id AND g.org_id = m.org_id AND g.group_id = ANY (s.group_ids)))
ORDER BY s.closes_at NULLS LAST, s.created_at, s.id
LIMIT 200;

-- A student's write: the survey open to them (as MySurveys), their active
-- membership, the class's read-only state, the survey locked until the
-- commit.
-- name: MySurveyContext :one
SELECT sqlc.embed(s), m.id AS member_id, c.title AS class_title, c.owner_id,
       c.archived_at AS class_archived_at, o.archived_at AS org_archived_at,
       (CASE WHEN acc.status <> 'active' THEN acc.status WHEN om.status IS DISTINCT FROM 'active' THEN 'disabled' ELSE 'active' END)::text AS owner_status
FROM class_members m
JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id
JOIN orgs o ON o.id = m.org_id
-- Not an org filter: a professor's account is global (org_id NULL), readable from any scope.
JOIN accounts acc ON acc.id = c.owner_id AND acc.org_id IS NULL
LEFT JOIN org_memberships om ON om.org_id = m.org_id AND om.professor_id = c.owner_id
JOIN surveys s ON s.class_id = m.class_id AND s.org_id = m.org_id AND s.id = @survey_id
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.account_id = @account_id AND m.status = 'active'
  AND s.status = 'open' AND s.access IN ('signin', 'both')
  AND (s.opens_at IS NULL OR s.opens_at <= now()) AND (s.closes_at IS NULL OR s.closes_at > now())
  AND (cardinality(s.group_ids) = 0 OR EXISTS (
    SELECT 1 FROM member_groups g WHERE g.member_id = m.id AND g.org_id = m.org_id AND g.group_id = ANY (s.group_ids)))
FOR UPDATE OF s;

-- A draft's context: MySurveyContext with a shared lock (drafts do not
-- serialise with each other; a submit or an edit, FOR UPDATE, waits).
-- name: MySurveyDraftContext :one
SELECT sqlc.embed(s), m.id AS member_id, c.title AS class_title, c.owner_id,
       c.archived_at AS class_archived_at, o.archived_at AS org_archived_at,
       (CASE WHEN acc.status <> 'active' THEN acc.status WHEN om.status IS DISTINCT FROM 'active' THEN 'disabled' ELSE 'active' END)::text AS owner_status
FROM class_members m
JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id
JOIN orgs o ON o.id = m.org_id
-- Not an org filter: a professor's account is global (org_id NULL), readable from any scope.
JOIN accounts acc ON acc.id = c.owner_id AND acc.org_id IS NULL
LEFT JOIN org_memberships om ON om.org_id = m.org_id AND om.professor_id = c.owner_id
JOIN surveys s ON s.class_id = m.class_id AND s.org_id = m.org_id AND s.id = @survey_id
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.account_id = @account_id AND m.status = 'active'
  AND s.status = 'open' AND s.access IN ('signin', 'both')
  AND (s.opens_at IS NULL OR s.opens_at <= now()) AND (s.closes_at IS NULL OR s.closes_at > now())
  AND (cardinality(s.group_ids) = 0 OR EXISTS (
    SELECT 1 FROM member_groups g WHERE g.member_id = m.id AND g.org_id = m.org_id AND g.group_id = ANY (s.group_ids)))
FOR SHARE OF s;

-- name: MyRespondent :one
SELECT coalesce((SELECT submitted_count FROM survey_respondents
                 WHERE survey_id = @survey_id AND member_id = @member_id AND org_id = @org_id), 0)::smallint;

-- name: CountRespondents :one
SELECT count(*) FROM survey_respondents WHERE survey_id = @survey_id AND org_id = @org_id;

-- name: AddRespondent :exec
INSERT INTO survey_respondents (survey_id, member_id, org_id, class_id, submitted_count)
VALUES (@survey_id, @member_id, @org_id, @class_id, 1)
ON CONFLICT (survey_id, member_id) DO UPDATE SET submitted_count = survey_respondents.submitted_count + 1;

-- name: MyDraft :one
SELECT answers, updated_at FROM survey_drafts WHERE survey_id = @survey_id AND member_id = @member_id AND org_id = @org_id;

-- name: SaveDraft :exec
INSERT INTO survey_drafts (survey_id, member_id, org_id, class_id, answers)
VALUES (@survey_id, @member_id, @org_id, @class_id, @answers)
ON CONFLICT (survey_id, member_id) DO UPDATE SET answers = excluded.answers, updated_at = now();

-- name: DeleteDraft :exec
DELETE FROM survey_drafts WHERE survey_id = @survey_id AND member_id = @member_id AND org_id = @org_id;

-- An identified student's own responses (newest first).
-- name: MyResponses :many
SELECT id, submitted_at, updated_at FROM survey_responses
WHERE survey_id = @survey_id AND member_id = @member_id AND org_id = @org_id
ORDER BY submitted_at DESC, id
LIMIT 20;

-- name: LockMyResponse :one
SELECT id FROM survey_responses
WHERE id = @id AND survey_id = @survey_id AND member_id = @member_id AND org_id = @org_id
FOR UPDATE;

-- anonymous: the time is kept to the day (no link by time to the respondents).
-- name: CreateSurveyResponse :exec
INSERT INTO survey_responses (id, survey_id, org_id, class_id, source, member_id, submitted_at, updated_at)
VALUES (@id, @survey_id, @org_id, @class_id, @source, sqlc.narg(member_id),
        CASE WHEN @day_only::boolean THEN date_trunc('day', now()) ELSE now() END,
        CASE WHEN @day_only::boolean THEN date_trunc('day', now()) ELSE now() END);

-- name: TouchSurveyResponse :exec
UPDATE survey_responses SET updated_at = now() WHERE id = @id AND survey_id = @survey_id AND org_id = @org_id;

-- name: InsertSurveyAnswers :exec
INSERT INTO survey_answers (response_id, question_id, item, survey_id, org_id, class_id, value_text, value_number, value_date,
  value_time, value_datetime, value_bool, value_choices, value_other)
SELECT @response_id, x.question_id, x.item, @survey_id, @org_id, @class_id, x.value_text, x.value_number, x.value_date,
       x.value_time, x.value_datetime, x.value_bool, x.value_choices, x.value_other
FROM jsonb_to_recordset(@rows::jsonb) AS x(question_id uuid, item text, value_text text, value_number numeric, value_date date,
  value_time time, value_datetime timestamp, value_bool boolean, value_choices text[], value_other text);

-- name: DeleteSurveyAnswers :exec
DELETE FROM survey_answers WHERE response_id = @response_id AND survey_id = @survey_id AND org_id = @org_id;

-- The answers of responses, as text (numbers exact, dates ISO).
-- name: SurveyAnswers :many
SELECT response_id, question_id, item, value_text, coalesce(value_number::text, '')::text AS value_number,
       coalesce(to_char(value_date, 'YYYY-MM-DD'), '')::text AS value_date, coalesce(to_char(value_time, 'HH24:MI'), '')::text AS value_time,
       coalesce(to_char(value_datetime, 'YYYY-MM-DD"T"HH24:MI'), '')::text AS value_datetime,
       value_bool, value_choices, value_other
FROM survey_answers
WHERE response_id = ANY (@response_ids::uuid[]) AND survey_id = @survey_id AND org_id = @org_id
ORDER BY response_id, question_id, item
LIMIT 50000;

-- ---- The public link (in the org scope of app_public_survey) ----

-- name: PublicSurvey :one
SELECT * FROM surveys WHERE id = @id AND org_id = @org_id;

-- name: LockPublicSurvey :one
SELECT * FROM surveys WHERE id = @id AND org_id = @org_id FOR UPDATE;

-- name: AddSurveyDevice :execrows
INSERT INTO survey_public_devices (survey_id, device_hash, org_id, class_id)
VALUES (@survey_id, @device_hash, @org_id, @class_id)
ON CONFLICT DO NOTHING;
