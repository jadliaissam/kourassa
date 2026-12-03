-- Classes (M1-T02): org-scoped; every query names org_id and the owner.

-- name: CreateClass :one
INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code, join_enabled, join_auto_approve,
                     projector_show_names, default_session_minutes, default_late_after_minutes, qr_step_seconds, grade_release,
                     allocated_cours_minutes, allocated_td_minutes, allocated_tp_minutes)
VALUES (@id, @org_id, @course_id, @semester_id, @owner_id, @title, @join_code, @join_enabled, @join_auto_approve,
        @projector_show_names, @default_session_minutes, @default_late_after_minutes, @qr_step_seconds, @grade_release,
        sqlc.narg(allocated_cours_minutes)::integer, sqlc.narg(allocated_td_minutes)::integer, sqlc.narg(allocated_tp_minutes)::integer)
RETURNING *;

-- name: GetClass :one
SELECT * FROM classes WHERE id = @id AND org_id = @org_id AND owner_id = @owner_id;

-- name: GetClassForUpdate :one
SELECT * FROM classes WHERE id = @id AND org_id = @org_id AND owner_id = @owner_id FOR NO KEY UPDATE;

-- The owner's classes in the org with their course and semester, newest
-- first; keyset on (created_at, id).
-- name: ListClasses :many
SELECT c.*, co.title AS course_title, s.label AS semester_label,
       co.owner_id AS course_owner_id, co.logo_file_id AS course_logo_file_id, co.banner_file_id AS course_banner_file_id
FROM classes c
JOIN courses co ON co.id = c.course_id
JOIN semesters s ON s.id = c.semester_id AND s.org_id = c.org_id
WHERE c.org_id = @org_id AND c.owner_id = @owner_id
  AND (sqlc.narg(before_id)::uuid IS NULL OR (c.created_at, c.id) < (sqlc.narg(before_at)::timestamptz, sqlc.narg(before_id)::uuid))
ORDER BY c.created_at DESC, c.id DESC
LIMIT @lim;

-- name: UpdateClass :one
UPDATE classes SET course_id = @course_id, semester_id = @semester_id, title = @title, join_enabled = @join_enabled,
  join_auto_approve = @join_auto_approve, projector_show_names = @projector_show_names,
  default_session_minutes = @default_session_minutes, default_late_after_minutes = @default_late_after_minutes,
  qr_step_seconds = @qr_step_seconds, grade_release = @grade_release,
  allocated_cours_minutes = sqlc.narg(allocated_cours_minutes)::integer, allocated_td_minutes = sqlc.narg(allocated_td_minutes)::integer,
  allocated_tp_minutes = sqlc.narg(allocated_tp_minutes)::integer, updated_at = now()
WHERE id = @id AND org_id = @org_id AND owner_id = @owner_id
RETURNING *;

-- The professor's switches for the notification emails to the class's
-- students (M7-T01d4).
-- name: SetClassEmail :one
UPDATE classes SET email_announcements = @email_announcements, email_grades = @email_grades, email_absence = @email_absence,
  email_activity = @email_activity, email_join_decisions = @email_join_decisions, updated_at = now()
WHERE id = @id AND org_id = @org_id AND owner_id = @owner_id
RETURNING *;

-- The class's AI settings (M9-T07).
-- name: SetClassAI :one
UPDATE classes SET ai_language = @ai_language, updated_at = now()
WHERE id = @id AND org_id = @org_id AND owner_id = @owner_id
RETURNING *;

-- The class's attendance automation switch (UX5-T01s).
-- name: SetClassAttendanceAutoOpen :one
UPDATE classes SET attendance_auto_open = @attendance_auto_open, updated_at = now()
WHERE id = @id AND org_id = @org_id AND owner_id = @owner_id
RETURNING *;

-- A new code starts its own count and date (UX2-T01s).
-- name: SetClassJoinCode :one
UPDATE classes SET join_code = @join_code, join_code_created_at = now(), join_code_uses = 0, updated_at = now()
WHERE id = @id AND org_id = @org_id AND owner_id = @owner_id
RETURNING *;

-- name: GetSemesterInOrg :one
SELECT * FROM semesters WHERE id = @id AND org_id = @org_id;

-- Archive (purge a year later, M3-T19) or unarchive the owner's class (M1-T22).
-- name: SetClassArchived :one
UPDATE classes SET archived_at = CASE WHEN @archive::boolean THEN now() END,
  purge_at = CASE WHEN @archive::boolean THEN now() + interval '1 year' END, purge_notice_at = NULL, updated_at = now()
WHERE id = @id AND org_id = @org_id AND owner_id = @owner_id
RETURNING *;

-- The purge of archived classes (M3-T19c).
-- name: ClassesDuePurgeNotice :many
-- scope-exempt: the sweeper's lookup across orgs (a definer returning ids only).
SELECT d.id::uuid AS id, d.org_id::uuid AS org_id FROM app_classes_due_purge_notice(@lim::integer) AS d (id, org_id);

-- name: ClassesDuePurge :many
-- scope-exempt: the sweeper's lookup across orgs (a definer returning ids only).
SELECT d.id::uuid AS id, d.org_id::uuid AS org_id FROM app_classes_due_purge(@lim::integer) AS d (id, org_id);

-- The notice, once per archiving: what the email needs (the owner's
-- address, language and status, the class's title, and the day it will
-- really be purged: purge_at, or 30 days from now when sooner). Nothing when
-- unarchived or noticed meanwhile.
-- name: MarkClassPurgeNotice :one
-- scope-exempt: the class is filtered by org; its owner's account is global (org_id NULL).
UPDATE classes c SET purge_notice_at = now()
FROM accounts o, orgs g
WHERE c.id = @id AND c.org_id = @org_id AND c.archived_at IS NOT NULL
  AND (c.purge_notice_at IS NULL OR c.purge_notice_at < c.archived_at)
  AND c.purge_at <= now() + interval '30 days'
  AND o.id = c.owner_id AND g.id = c.org_id
RETURNING c.title, greatest(c.purge_at, now() + interval '30 days')::timestamptz AS purge_on, c.owner_id, o.email AS owner_email,
  o.locale AS owner_locale, o.status AS owner_status, g.timezone AS org_timezone;

-- name: PurgeClass :many
SELECT p.purged::boolean AS purged, coalesce(p.object_key, '')::text AS object_key FROM app_purge_class(@id::uuid, @org_id::uuid) AS p (purged, object_key);

-- A group with timetable slots is not deleted (M7-T06a: 409 group_has_slots).
-- name: GroupHasTimetableSlots :one
SELECT EXISTS (SELECT 1 FROM timetable_slots WHERE group_id = @group_id AND class_id = @class_id AND org_id = @org_id)::boolean;

-- A class's logo or banner (MD-T01s): slot is 'logo' or 'banner', the other
-- slot is kept; a null file_id empties it. The caller holds the row lock.
-- name: SetClassMedia :one
UPDATE classes SET
  logo_file_id = CASE WHEN @slot::text = 'logo' THEN sqlc.narg(file_id)::uuid ELSE logo_file_id END,
  banner_file_id = CASE WHEN @slot::text = 'banner' THEN sqlc.narg(file_id)::uuid ELSE banner_file_id END
WHERE id = @id AND org_id = @org_id AND owner_id = @owner_id
RETURNING *;

-- Reusing an archived class (UX12-T03s, docs/specs/classes.md "Reuse"): the
-- new class takes the body's settings (over the source's) and copies the
-- source's other class settings; never its members, sessions, work, grades
-- or chat. The source is the actor's own (owner filter), checked and locked
-- before (GetClassForUpdate).
-- name: CloneClass :one
INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code, join_enabled, join_auto_approve,
                     projector_show_names, default_session_minutes, default_late_after_minutes, qr_step_seconds, grade_release,
                     allocated_cours_minutes, allocated_td_minutes, allocated_tp_minutes,
                     grading_config, email_announcements, email_grades, email_absence, email_activity, email_join_decisions,
                     absence_limit, chat_class_enabled, chat_dm_enabled, ai_language, attendance_auto_open, notify_on_release,
                     late_penalty_unit, late_penalty_amount, late_penalty_period, late_penalty_cap)
SELECT @id, s.org_id, @course_id, @semester_id, s.owner_id, @title, @join_code, @join_enabled, @join_auto_approve,
       @projector_show_names, @default_session_minutes, @default_late_after_minutes, @qr_step_seconds, @grade_release,
       sqlc.narg(allocated_cours_minutes)::integer, sqlc.narg(allocated_td_minutes)::integer, sqlc.narg(allocated_tp_minutes)::integer,
       s.grading_config, s.email_announcements, s.email_grades, s.email_absence, s.email_activity, s.email_join_decisions,
       s.absence_limit, s.chat_class_enabled, s.chat_dm_enabled, s.ai_language, s.attendance_auto_open, s.notify_on_release,
       s.late_penalty_unit, s.late_penalty_amount, s.late_penalty_period, s.late_penalty_cap
FROM classes s
WHERE s.id = @source_id AND s.org_id = @org_id AND s.owner_id = @owner_id
RETURNING *;

-- The source's groups (names and kinds, no member).
-- name: CloneClassGroups :execrows
INSERT INTO class_groups (id, org_id, class_id, kind, name)
SELECT gen_random_uuid(), g.org_id, @class_id, g.kind, g.name
FROM class_groups g
WHERE g.class_id = @source_id AND g.org_id = @org_id;

-- The source's grade categories (name, weight, order, dropped lowest).
-- name: CloneClassGradeCategories :execrows
INSERT INTO grade_categories (id, org_id, class_id, name, weight, position, drop_lowest)
SELECT gen_random_uuid(), c.org_id, @class_id, c.name, c.weight, c.position, c.drop_lowest
FROM grade_categories c
WHERE c.class_id = @source_id AND c.org_id = @org_id;

-- The source's engagement settings (switches and rules), when it has a row.
-- name: CloneClassEngagement :execrows
INSERT INTO class_engagement (class_id, org_id, enabled, leaderboard, rules, updated_by)
SELECT @class_id, e.org_id, e.enabled, e.leaderboard, e.rules, @owner_id
FROM class_engagement e
WHERE e.class_id = @source_id AND e.org_id = @org_id;

-- The owner's AI instructions for the source class, when set.
-- name: CloneClassAIPrompt :execrows
INSERT INTO class_ai_prompts (class_id, owner_id, prompt)
SELECT @class_id, p.owner_id, p.prompt
FROM class_ai_prompts p
WHERE p.class_id = @source_id AND p.owner_id = @owner_id;

-- The source's at-risk settings (switch and rules), when it has a row.
-- name: CloneClassRisk :execrows
INSERT INTO class_risk (class_id, org_id, enabled, rules, updated_by)
SELECT @class_id, r.org_id, r.enabled, r.rules, @owner_id
FROM class_risk r
WHERE r.class_id = @source_id AND r.org_id = @org_id;
