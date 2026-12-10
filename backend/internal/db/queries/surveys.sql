-- Surveys (SV-T01s, docs/specs/surveys.md). The professor's queries name the
-- class the caller checked with classes.Owned or classes.Locked, or (a
-- global survey, SG-T01s) the caller as its owner_id; the student's name
-- their active membership; the public ones run in the org scope
-- app_public_survey returned. A child row's class_id is always its survey
-- row's (NULL for a global survey), never the request's; child rows are
-- read by survey_id.

-- name: ListSurveys :many
SELECT sqlc.embed(s),
       (SELECT count(*) FROM survey_responses r WHERE r.survey_id = s.id AND r.org_id = s.org_id AND r.source = 'class') AS class_responses,
       (SELECT count(*) FROM survey_responses r WHERE r.survey_id = s.id AND r.org_id = s.org_id AND r.source = 'public') AS public_responses,
       (SELECT count(*) FROM survey_drafts d WHERE d.survey_id = s.id AND d.org_id = s.org_id) AS drafts,
       (SELECT count(*) FROM survey_questions q WHERE q.survey_id = s.id AND q.org_id = s.org_id AND q.type <> 'statement') AS questions
FROM surveys s
WHERE s.class_id = @class_id::uuid AND s.org_id = @org_id AND (sqlc.narg(id)::uuid IS NULL OR s.id = sqlc.narg(id)::uuid)
ORDER BY s.created_at DESC, s.id
LIMIT 500;

-- An owner's global surveys (ListSurveys's columns).
-- name: ListGlobalSurveys :many
SELECT sqlc.embed(s),
       (SELECT count(*) FROM survey_responses r WHERE r.survey_id = s.id AND r.org_id = s.org_id AND r.source = 'class') AS class_responses,
       (SELECT count(*) FROM survey_responses r WHERE r.survey_id = s.id AND r.org_id = s.org_id AND r.source = 'public') AS public_responses,
       (SELECT count(*) FROM survey_drafts d WHERE d.survey_id = s.id AND d.org_id = s.org_id) AS drafts,
       (SELECT count(*) FROM survey_questions q WHERE q.survey_id = s.id AND q.org_id = s.org_id AND q.type <> 'statement') AS questions
FROM surveys s
WHERE s.scope = 'global' AND s.owner_id = @owner_id::uuid AND s.org_id = @org_id
  AND (sqlc.narg(id)::uuid IS NULL OR s.id = sqlc.narg(id)::uuid)
ORDER BY s.created_at DESC, s.id
LIMIT 500;

-- The class row is locked by the caller (classes.Locked): the count bound holds.
-- name: CountSurveys :one
SELECT count(*) FROM surveys WHERE class_id = @class_id::uuid AND org_id = @org_id;

-- name: CountGlobalSurveys :one
SELECT count(*) FROM surveys WHERE scope = 'global' AND owner_id = @owner_id::uuid AND org_id = @org_id;

-- The owner's open global surveys (the bound on open links, SG-T02s).
-- name: CountOpenGlobalSurveys :one
SELECT count(*) FROM surveys WHERE scope = 'global' AND owner_id = @owner_id::uuid AND org_id = @org_id AND status = 'open';

-- Serializes one owner's global survey creates and openings (the bounds
-- on global surveys and on open ones), until the end of the transaction.
-- name: LockGlobalSurveysOfOwner :exec
-- scope-exempt: an advisory lock keyed on the owner's id, reads no table
SELECT pg_advisory_xact_lock(hashtextextended('global_surveys:' || @owner_id::text, 0));

-- scope follows class_id (global without one); owner_id only for a global
-- survey (the CHECKs hold both).
-- name: CreateSurvey :exec
INSERT INTO surveys (id, org_id, class_id, scope, owner_id, title, description, thanks_message, opens_at, closes_at, anonymous, max_responses,
  allow_edit, allow_draft, group_ids, reminder_hours, access, public_token, public_paused, public_cap, public_pow, template)
VALUES (@id, @org_id, sqlc.narg(class_id), CASE WHEN sqlc.narg(class_id)::uuid IS NULL THEN 'global' ELSE 'class' END, sqlc.narg(owner_id), @title, @description, @thanks_message, sqlc.narg(opens_at), sqlc.narg(closes_at), @anonymous, @max_responses,
  @allow_edit, @allow_draft, @group_ids::uuid[], sqlc.narg(reminder_hours), @access, sqlc.narg(public_token), @public_paused,
  sqlc.narg(public_cap), @public_pow, sqlc.narg(template));

-- The survey of the class (class_id set), or the owner's global survey.
-- name: LockSurvey :one
SELECT * FROM surveys
WHERE id = @id AND org_id = @org_id
  AND (class_id = sqlc.narg(class_id)::uuid OR (sqlc.narg(class_id)::uuid IS NULL AND scope = 'global' AND owner_id = @owner_id::uuid))
FOR UPDATE;

-- name: UpdateSurveySettings :exec
UPDATE surveys
SET title = @title, description = @description, thanks_message = @thanks_message, opens_at = sqlc.narg(opens_at),
    closes_at = sqlc.narg(closes_at), anonymous = @anonymous, max_responses = @max_responses, allow_edit = @allow_edit,
    allow_draft = @allow_draft, group_ids = @group_ids::uuid[], reminder_hours = sqlc.narg(reminder_hours),
    -- A new closing date or reminder delay: the reminder goes again (SV-T02s).
    reminded_at = CASE WHEN closes_at IS DISTINCT FROM sqlc.narg(closes_at) OR reminder_hours IS DISTINCT FROM sqlc.narg(reminder_hours)
                       THEN NULL ELSE reminded_at END,
    updated_at = now()
WHERE id = @id AND class_id IS NOT DISTINCT FROM sqlc.narg(class_id)::uuid AND org_id = @org_id
  AND (class_id IS NOT NULL OR owner_id = sqlc.narg(owner_id)::uuid);

-- name: DeleteSurvey :execrows
DELETE FROM surveys WHERE id = @id AND class_id IS NOT DISTINCT FROM sqlc.narg(class_id)::uuid AND org_id = @org_id
  AND (class_id IS NOT NULL OR owner_id = sqlc.narg(owner_id)::uuid);

-- name: SetSurveyAccess :exec
UPDATE surveys
SET access = @access, public_token = sqlc.narg(public_token), public_cap = sqlc.narg(public_cap), public_pow = @public_pow,
    public_paused = @public_paused, closes_at = coalesce(sqlc.narg(closes_at), closes_at), updated_at = now()
WHERE id = @id AND class_id IS NOT DISTINCT FROM sqlc.narg(class_id)::uuid AND org_id = @org_id
  AND (class_id IS NOT NULL OR owner_id = sqlc.narg(owner_id)::uuid);

-- name: SetSurveyToken :exec
UPDATE surveys SET public_token = @public_token, updated_at = now()
WHERE id = @id AND class_id IS NOT DISTINCT FROM sqlc.narg(class_id)::uuid AND org_id = @org_id
  AND (class_id IS NOT NULL OR owner_id = sqlc.narg(owner_id)::uuid) AND access <> 'signin';

-- name: SetSurveyPaused :exec
UPDATE surveys SET public_paused = @public_paused, updated_at = now()
WHERE id = @id AND class_id IS NOT DISTINCT FROM sqlc.narg(class_id)::uuid AND org_id = @org_id
  AND (class_id IS NOT NULL OR owner_id = sqlc.narg(owner_id)::uuid) AND access <> 'signin';

-- name: OpenSurvey :exec
UPDATE surveys
SET status = 'open', opened_at = coalesce(opened_at, now()), closed_at = NULL, closes_at = sqlc.narg(closes_at),
    open_notified_at = coalesce(open_notified_at, sqlc.narg(open_notified_at)), updated_at = now()
WHERE id = @id AND class_id IS NOT DISTINCT FROM sqlc.narg(class_id)::uuid AND org_id = @org_id
  AND (class_id IS NOT NULL OR owner_id = sqlc.narg(owner_id)::uuid);

-- name: CloseSurvey :exec
UPDATE surveys SET status = 'closed', closed_at = now(), updated_at = now()
WHERE id = @id AND class_id IS NOT DISTINCT FROM sqlc.narg(class_id)::uuid AND org_id = @org_id
  AND (class_id IS NOT NULL OR owner_id = sqlc.narg(owner_id)::uuid);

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
SELECT x.id, @survey_id, @org_id, (SELECT sv.class_id FROM surveys sv WHERE sv.id = @survey_id AND sv.org_id = @org_id), x.position, x.title, x.description
FROM jsonb_to_recordset(@rows::jsonb) AS x(id uuid, position smallint, title text, description text);

-- name: InsertSurveyQuestions :exec
INSERT INTO survey_questions (id, survey_id, page_id, org_id, class_id, position, key, type, label, help, placeholder, required,
  default_value, institutional_id, settings)
SELECT x.id, @survey_id, x.page_id, @org_id, (SELECT sv.class_id FROM surveys sv WHERE sv.id = @survey_id AND sv.org_id = @org_id), x.position, x.key, x.type, x.label, x.help, x.placeholder, x.required,
       x.default_value, x.institutional_id, x.settings
FROM jsonb_to_recordset(@rows::jsonb) AS x(id uuid, page_id uuid, position smallint, key text, type text, label text, help text,
  placeholder text, required boolean, default_value text, institutional_id boolean, settings jsonb);

-- name: InsertSurveyOptions :exec
INSERT INTO survey_options (id, question_id, survey_id, org_id, class_id, kind, position, value, label, exclusive)
SELECT x.id, x.question_id, @survey_id, @org_id, (SELECT sv.class_id FROM surveys sv WHERE sv.id = @survey_id AND sv.org_id = @org_id), x.kind, x.position, x.value, x.label, x.exclusive
FROM jsonb_to_recordset(@rows::jsonb) AS x(id uuid, question_id uuid, kind text, position smallint, value text, label text, exclusive boolean);

-- name: InsertSurveyLogic :exec
INSERT INTO survey_logic (id, survey_id, org_id, class_id, question_id, page_id, action, condition)
SELECT x.id, @survey_id, @org_id, (SELECT sv.class_id FROM surveys sv WHERE sv.id = @survey_id AND sv.org_id = @org_id), x.question_id, x.page_id, x.action, x.condition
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
UPDATE surveys SET updated_at = now() WHERE id = @id AND class_id IS NOT DISTINCT FROM sqlc.narg(class_id)::uuid AND org_id = @org_id
  AND (class_id IS NOT NULL OR owner_id = sqlc.narg(owner_id)::uuid);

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
VALUES (@id, @survey_id, @org_id, (SELECT sv.class_id FROM surveys sv WHERE sv.id = @survey_id AND sv.org_id = @org_id), @source, sqlc.narg(member_id),
        CASE WHEN @day_only::boolean THEN date_trunc('day', now()) ELSE now() END,
        CASE WHEN @day_only::boolean THEN date_trunc('day', now()) ELSE now() END);

-- name: TouchSurveyResponse :exec
UPDATE survey_responses SET updated_at = now() WHERE id = @id AND survey_id = @survey_id AND org_id = @org_id;

-- name: InsertSurveyAnswers :exec
INSERT INTO survey_answers (response_id, question_id, item, survey_id, org_id, class_id, value_text, value_number, value_date,
  value_time, value_datetime, value_bool, value_choices, value_other)
SELECT @response_id, x.question_id, x.item, @survey_id, @org_id, (SELECT sv.class_id FROM surveys sv WHERE sv.id = @survey_id AND sv.org_id = @org_id), x.value_text, x.value_number, x.value_date,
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
VALUES (@survey_id, @device_hash, @org_id, (SELECT sv.class_id FROM surveys sv WHERE sv.id = @survey_id AND sv.org_id = @org_id))
ON CONFLICT DO NOTHING;

-- ---- Results (SV-T02s): the professor's, on the class checked with classes.Owned ----
-- Every results query reads the same filtered set of responses: the survey's,
-- of one source (or both), inside [from_at, to_at), of one group's members
-- (identified responses only: an anonymous one has no member), and without
-- the anonymous ones unless anon (fewer than MinAnonymousResults of them).

-- The filtered set's counts, anonymous ones included.
-- name: SurveyResultCounts :one
SELECT count(*) AS total, count(*) FILTER (WHERE r.member_id IS NULL) AS anonymous,
       count(*) FILTER (WHERE r.source = 'class') AS class, count(*) FILTER (WHERE r.source = 'public') AS public
FROM survey_responses r
WHERE r.survey_id = @survey_id AND r.org_id = @org_id
  AND (@source::text = '' OR r.source = @source::text)
  AND (sqlc.narg(from_at)::timestamptz IS NULL OR r.submitted_at >= sqlc.narg(from_at)::timestamptz)
  AND (sqlc.narg(to_at)::timestamptz IS NULL OR r.submitted_at < sqlc.narg(to_at)::timestamptz)
  AND (sqlc.narg(group_id)::uuid IS NULL OR EXISTS (
    SELECT 1 FROM member_groups g WHERE g.member_id = r.member_id AND g.org_id = r.org_id AND g.group_id = sqlc.narg(group_id)::uuid));

-- Per question and grid row: the answers, the "other" texts, yes and no, and
-- the numbers' and dates' statistics (min and max as text, numbers exact).
-- name: SurveyResultStats :many
SELECT a.question_id, a.item, count(*) AS answered, count(a.value_other) AS others,
       count(*) FILTER (WHERE a.value_bool) AS yes, count(*) FILTER (WHERE NOT a.value_bool) AS no,
       count(a.value_number) AS numbers,
       coalesce(avg(a.value_number)::float8, 0)::float8 AS mean,
       coalesce(percentile_cont(0.5) WITHIN GROUP (ORDER BY a.value_number::float8), 0)::float8 AS median,
       coalesce(min(a.value_number)::text, to_char(min(a.value_date), 'YYYY-MM-DD'), to_char(min(a.value_time), 'HH24:MI'),
                to_char(min(a.value_datetime), 'YYYY-MM-DD"T"HH24:MI'), '')::text AS min_value,
       coalesce(max(a.value_number)::text, to_char(max(a.value_date), 'YYYY-MM-DD'), to_char(max(a.value_time), 'HH24:MI'),
                to_char(max(a.value_datetime), 'YYYY-MM-DD"T"HH24:MI'), '')::text AS max_value
FROM survey_answers a
JOIN survey_responses r ON r.id = a.response_id AND r.survey_id = a.survey_id AND r.org_id = a.org_id
WHERE a.survey_id = @survey_id AND a.org_id = @org_id AND r.survey_id = @survey_id AND r.org_id = @org_id
  AND (@source::text = '' OR r.source = @source::text)
  AND (sqlc.narg(from_at)::timestamptz IS NULL OR r.submitted_at >= sqlc.narg(from_at)::timestamptz)
  AND (sqlc.narg(to_at)::timestamptz IS NULL OR r.submitted_at < sqlc.narg(to_at)::timestamptz)
  AND (sqlc.narg(group_id)::uuid IS NULL OR EXISTS (
    SELECT 1 FROM member_groups g WHERE g.member_id = r.member_id AND g.org_id = r.org_id AND g.group_id = sqlc.narg(group_id)::uuid))
  AND (@anon::boolean OR r.member_id IS NOT NULL)
GROUP BY a.question_id, a.item
ORDER BY a.question_id, a.item
LIMIT 20000;

-- Per question: the responses that answered it (a grid counts once).
-- name: SurveyResultAnswered :many
SELECT a.question_id, count(DISTINCT a.response_id) AS answered
FROM survey_answers a
JOIN survey_responses r ON r.id = a.response_id AND r.survey_id = a.survey_id AND r.org_id = a.org_id
WHERE a.survey_id = @survey_id AND a.org_id = @org_id AND r.survey_id = @survey_id AND r.org_id = @org_id
  AND (@source::text = '' OR r.source = @source::text)
  AND (sqlc.narg(from_at)::timestamptz IS NULL OR r.submitted_at >= sqlc.narg(from_at)::timestamptz)
  AND (sqlc.narg(to_at)::timestamptz IS NULL OR r.submitted_at < sqlc.narg(to_at)::timestamptz)
  AND (sqlc.narg(group_id)::uuid IS NULL OR EXISTS (
    SELECT 1 FROM member_groups g WHERE g.member_id = r.member_id AND g.org_id = r.org_id AND g.group_id = sqlc.narg(group_id)::uuid))
  AND (@anon::boolean OR r.member_id IS NOT NULL)
GROUP BY a.question_id
LIMIT 200;

-- Per question, grid row and chosen value: how often, the sum of its
-- positions (a ranking's mean place) and how often first. lim is the form's
-- bound (choiceBound): every declared value of every question and grid row.
-- name: SurveyResultChoices :many
SELECT a.question_id, a.item, (a.value_choices[g.i])::text AS value, count(*) AS n, sum(g.i)::bigint AS pos_sum,
       count(*) FILTER (WHERE g.i = 1) AS firsts
FROM survey_answers a
JOIN survey_responses r ON r.id = a.response_id AND r.survey_id = a.survey_id AND r.org_id = a.org_id
CROSS JOIN LATERAL generate_subscripts(a.value_choices, 1) AS g (i)
WHERE a.survey_id = @survey_id AND a.org_id = @org_id AND r.survey_id = @survey_id AND r.org_id = @org_id
  AND (@source::text = '' OR r.source = @source::text)
  AND (sqlc.narg(from_at)::timestamptz IS NULL OR r.submitted_at >= sqlc.narg(from_at)::timestamptz)
  AND (sqlc.narg(to_at)::timestamptz IS NULL OR r.submitted_at < sqlc.narg(to_at)::timestamptz)
  AND (sqlc.narg(group_id)::uuid IS NULL OR EXISTS (
    SELECT 1 FROM member_groups g WHERE g.member_id = r.member_id AND g.org_id = r.org_id AND g.group_id = sqlc.narg(group_id)::uuid))
  AND (@anon::boolean OR r.member_id IS NOT NULL)
GROUP BY a.question_id, a.item, a.value_choices[g.i]
ORDER BY a.question_id, a.item, a.value_choices[g.i]
LIMIT @lim;

-- Per rating question (question_ids): how often each value was given.
-- name: SurveyResultNumberCounts :many
SELECT a.question_id, a.value_number::text AS value, count(*) AS n
FROM survey_answers a
JOIN survey_responses r ON r.id = a.response_id AND r.survey_id = a.survey_id AND r.org_id = a.org_id
WHERE a.survey_id = @survey_id AND a.org_id = @org_id AND r.survey_id = @survey_id AND r.org_id = @org_id
  AND (@source::text = '' OR r.source = @source::text)
  AND (sqlc.narg(from_at)::timestamptz IS NULL OR r.submitted_at >= sqlc.narg(from_at)::timestamptz)
  AND (sqlc.narg(to_at)::timestamptz IS NULL OR r.submitted_at < sqlc.narg(to_at)::timestamptz)
  AND (sqlc.narg(group_id)::uuid IS NULL OR EXISTS (
    SELECT 1 FROM member_groups g WHERE g.member_id = r.member_id AND g.org_id = r.org_id AND g.group_id = sqlc.narg(group_id)::uuid))
  AND (@anon::boolean OR r.member_id IS NOT NULL)
  AND a.question_id = ANY (@question_ids::uuid[]) AND a.value_number IS NOT NULL
GROUP BY a.question_id, a.value_number
ORDER BY a.question_id, a.value_number
LIMIT 4000;

-- Per question, the latest texts (and "other" texts), cut to 500 characters.
-- name: SurveyResultTexts :many
SELECT x.question_id, x.text FROM (
  SELECT a.question_id, left(coalesce(a.value_text, a.value_other), 500)::text AS text,
         row_number() OVER (PARTITION BY a.question_id ORDER BY r.submitted_at DESC, r.id) AS rn
  FROM survey_answers a
JOIN survey_responses r ON r.id = a.response_id AND r.survey_id = a.survey_id AND r.org_id = a.org_id
  WHERE a.survey_id = @survey_id AND a.org_id = @org_id AND r.survey_id = @survey_id AND r.org_id = @org_id
  AND (@source::text = '' OR r.source = @source::text)
  AND (sqlc.narg(from_at)::timestamptz IS NULL OR r.submitted_at >= sqlc.narg(from_at)::timestamptz)
  AND (sqlc.narg(to_at)::timestamptz IS NULL OR r.submitted_at < sqlc.narg(to_at)::timestamptz)
  AND (sqlc.narg(group_id)::uuid IS NULL OR EXISTS (
    SELECT 1 FROM member_groups g WHERE g.member_id = r.member_id AND g.org_id = r.org_id AND g.group_id = sqlc.narg(group_id)::uuid))
  AND (@anon::boolean OR r.member_id IS NOT NULL)
    AND (a.value_text IS NOT NULL OR a.value_other IS NOT NULL)
) x
WHERE x.rn <= 20
ORDER BY x.question_id, x.rn
LIMIT 4000;

-- The class's active members the survey targets, and how many of them answered.
-- name: SurveyResultReach :one
SELECT count(*) AS targeted,
       count(*) FILTER (WHERE EXISTS (SELECT 1 FROM survey_respondents x
                                      WHERE x.survey_id = @survey_id AND x.member_id = m.id AND x.org_id = m.org_id)) AS answered
FROM class_members m
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active'
  AND (cardinality(@group_ids::uuid[]) = 0 OR EXISTS (
    SELECT 1 FROM member_groups g WHERE g.member_id = m.id AND g.org_id = m.org_id AND g.group_id = ANY (@group_ids::uuid[])));

-- A page of the filtered responses, newest first; the student's name for an
-- identified one only.
-- name: SurveyResponsesPage :many
SELECT r.id, r.source, r.member_id, r.submitted_at, r.updated_at,
       coalesce(app_name(acc.display_name, acc.display_name_ar), '')::text AS display_name
FROM survey_responses r
LEFT JOIN class_members m ON m.id = r.member_id AND m.org_id = r.org_id
LEFT JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id
WHERE r.survey_id = @survey_id AND r.org_id = @org_id
  AND (@source::text = '' OR r.source = @source::text)
  AND (sqlc.narg(from_at)::timestamptz IS NULL OR r.submitted_at >= sqlc.narg(from_at)::timestamptz)
  AND (sqlc.narg(to_at)::timestamptz IS NULL OR r.submitted_at < sqlc.narg(to_at)::timestamptz)
  AND (sqlc.narg(group_id)::uuid IS NULL OR EXISTS (
    SELECT 1 FROM member_groups g WHERE g.member_id = r.member_id AND g.org_id = r.org_id AND g.group_id = sqlc.narg(group_id)::uuid))
  AND (@anon::boolean OR r.member_id IS NOT NULL)
ORDER BY r.submitted_at DESC, r.id
LIMIT @lim OFFSET @off;

-- name: SurveyResponseOne :one
SELECT r.id, r.source, r.member_id, r.submitted_at, r.updated_at,
       coalesce(app_name(acc.display_name, acc.display_name_ar), '')::text AS display_name
FROM survey_responses r
LEFT JOIN class_members m ON m.id = r.member_id AND m.org_id = r.org_id
LEFT JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id
WHERE r.id = @id AND r.survey_id = @survey_id AND r.org_id = @org_id;

-- The anonymous responses of a survey (the single response's threshold).
-- name: CountAnonymousResponses :one
SELECT count(*) FROM survey_responses WHERE survey_id = @survey_id AND org_id = @org_id AND member_id IS NULL;

-- Who answered (never what): the targeted active members and anyone who
-- answered, with how often.
-- name: SurveyRespondentList :many
SELECT m.id AS member_id, app_name(acc.display_name, acc.display_name_ar) AS display_name, m.status, coalesce(x.submitted_count, 0)::smallint AS submitted_count
FROM class_members m
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id
LEFT JOIN survey_respondents x ON x.survey_id = @survey_id AND x.member_id = m.id AND x.org_id = m.org_id
WHERE m.class_id = @class_id AND m.org_id = @org_id
  AND (x.member_id IS NOT NULL OR (m.status = 'active' AND (cardinality(@group_ids::uuid[]) = 0 OR EXISTS (
    SELECT 1 FROM member_groups g WHERE g.member_id = m.id AND g.org_id = m.org_id AND g.group_id = ANY (@group_ids::uuid[])))))
ORDER BY app_name(acc.display_name, acc.display_name_ar), m.id
LIMIT 2000;

-- ---- The timed steps (SV-T02s): the sweeper's ----

-- name: DueSurveys :many
-- scope-exempt: the sweeper's lookup across orgs (a definer returning ids only).
SELECT d.id::uuid AS id, d.org_id::uuid AS org_id, d.kind::text AS kind
FROM app_due_surveys(@now::timestamptz, @lim::integer) AS d (id, org_id, class_id, kind);

-- A due survey locked for its step, with its class's title ('' without a
-- class) and its owner (the class's, or a global survey's own).
-- name: LockDueSurvey :one
SELECT sqlc.embed(s), coalesce(c.title, '')::text AS class_title, coalesce(c.owner_id, s.owner_id)::uuid AS owner_id
FROM surveys s
LEFT JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id
WHERE s.id = @id AND s.org_id = @org_id
FOR UPDATE OF s;

-- The closing date passed: closed once (nothing when closed meanwhile).
-- name: CloseDueSurvey :execrows
UPDATE surveys SET status = 'closed', closed_at = @now::timestamptz, close_notified_at = @now::timestamptz, updated_at = now()
WHERE id = @id AND org_id = @org_id AND status = 'open' AND closes_at <= @now::timestamptz;

-- name: MarkSurveyOpenNotified :exec
UPDATE surveys SET open_notified_at = @now::timestamptz WHERE id = @id AND org_id = @org_id AND open_notified_at IS NULL;

-- name: MarkSurveyReminded :exec
UPDATE surveys SET reminded_at = @now::timestamptz WHERE id = @id AND org_id = @org_id AND reminded_at IS NULL;

-- The accounts the reminder goes to: SurveyTargetAccounts less the members
-- who answered.
-- name: SurveyReminderAccounts :many
SELECT m.account_id
FROM class_members m
JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active' AND a.status = 'active'
  AND (cardinality(@group_ids::uuid[]) = 0 OR EXISTS (
    SELECT 1 FROM member_groups g WHERE g.member_id = m.id AND g.org_id = m.org_id AND g.group_id = ANY (@group_ids::uuid[])))
  AND NOT EXISTS (SELECT 1 FROM survey_respondents x WHERE x.survey_id = @survey_id AND x.member_id = m.id AND x.org_id = m.org_id)
ORDER BY m.account_id
LIMIT 2000;

-- ---- The export (SV-T05s): the professor's, on the class checked with classes.Owned ----

-- The answers of the given responses to the given questions; lim is the
-- most rows they can have (responses times the questions' rows), so the
-- LIMIT never cuts.
-- name: SurveyExportAnswers :many
SELECT response_id, question_id, item, value_text, coalesce(value_number::text, '')::text AS value_number,
       coalesce(to_char(value_date, 'YYYY-MM-DD'), '')::text AS value_date, coalesce(to_char(value_time, 'HH24:MI'), '')::text AS value_time,
       coalesce(to_char(value_datetime, 'YYYY-MM-DD"T"HH24:MI'), '')::text AS value_datetime,
       value_bool, value_choices, value_other
FROM survey_answers
WHERE response_id = ANY (@response_ids::uuid[]) AND question_id = ANY (@question_ids::uuid[]) AND survey_id = @survey_id AND org_id = @org_id
ORDER BY response_id, question_id, item
LIMIT @lim;

-- The identity columns of an identified export: the member's confirmed
-- institutional ID and group names (members of the class only).
-- name: SurveyExportMembers :many
SELECT m.id AS member_id,
       (SELECT p.institutional_id FROM student_profiles p
        WHERE p.account_id = m.account_id AND p.org_id = m.org_id AND p.institutional_id_confirmed_at IS NOT NULL) AS institutional_id,
       coalesce((SELECT string_agg(g.name, ', ' ORDER BY g.kind, g.name) FROM member_groups mg
                 JOIN class_groups g ON g.id = mg.group_id AND g.org_id = mg.org_id
                 WHERE mg.member_id = m.id AND mg.org_id = m.org_id), '')::text AS group_names
FROM class_members m
WHERE m.id = ANY (@member_ids::uuid[]) AND m.class_id = @class_id AND m.org_id = @org_id
LIMIT 2000;

-- name: ListSurveyRecipes :many
SELECT id, name, recipe, created_at, updated_at FROM survey_recipes
WHERE survey_id = @survey_id AND org_id = @org_id
ORDER BY name, id
LIMIT 100;

-- name: GetSurveyRecipe :one
SELECT id, name, recipe, created_at, updated_at FROM survey_recipes
WHERE id = @id AND survey_id = @survey_id AND org_id = @org_id;

-- The survey row is locked by the caller: the count and the name hold.
-- name: CountSurveyRecipes :one
SELECT count(*) AS n, count(*) FILTER (WHERE name = @name::text AND id <> @except_id::uuid) AS taken
FROM survey_recipes WHERE survey_id = @survey_id AND org_id = @org_id;

-- name: CreateSurveyRecipe :one
INSERT INTO survey_recipes (id, survey_id, org_id, class_id, name, recipe)
VALUES (@id, @survey_id, @org_id, (SELECT sv.class_id FROM surveys sv WHERE sv.id = @survey_id AND sv.org_id = @org_id), @name, @recipe)
RETURNING id, name, recipe, created_at, updated_at;

-- name: UpdateSurveyRecipe :one
UPDATE survey_recipes SET name = @name, recipe = @recipe, updated_at = now()
WHERE id = @id AND survey_id = @survey_id AND org_id = @org_id
RETURNING id, name, recipe, created_at, updated_at;

-- name: DeleteSurveyRecipe :execrows
DELETE FROM survey_recipes WHERE id = @id AND survey_id = @survey_id AND org_id = @org_id;

-- A recipe of any survey the caller owns in the org, in either scope: of a
-- class they own, or a global survey of theirs (to reuse on another survey).
-- name: OwnedSurveyRecipe :one
SELECT r.id, r.name, r.recipe FROM survey_recipes r
JOIN surveys s ON s.id = r.survey_id AND s.org_id = r.org_id
LEFT JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id
WHERE r.id = @id AND r.org_id = @org_id
  AND (c.owner_id = @owner_id::uuid OR (s.class_id IS NULL AND s.scope = 'global' AND s.owner_id = @owner_id::uuid));

-- The caller's recipes across the surveys they own in the org (their
-- classes' and their global ones, class_id and class_title null), newest
-- first.
-- name: MySurveyRecipes :many
SELECT r.id, r.name, r.survey_id, s.title AS survey_title, s.class_id, c.title AS class_title, r.updated_at
FROM survey_recipes r
JOIN surveys s ON s.id = r.survey_id AND s.org_id = r.org_id
LEFT JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id
WHERE r.org_id = @org_id
  AND (c.owner_id = @owner_id::uuid OR (s.class_id IS NULL AND s.scope = 'global' AND s.owner_id = @owner_id::uuid))
ORDER BY r.updated_at DESC, r.id
LIMIT 200;
