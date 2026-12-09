-- Student data export (M1-T23a): the student's own data in their org. Every
-- query carries the org and the account; lists are bounded (the caller asks
-- for one row more to tell a cut list).

-- name: ExportAccount :one
SELECT a.email, a.email_verified_at, a.display_name, a.display_name_ar, a.first_name, a.last_name, a.first_name_ar, a.last_name_ar, a.locale, a.theme, a.phone, a.photo_file_id, a.created_at, a.last_seen_at,
       o.name AS org_name, o.timezone AS org_timezone,
       p.institutional_id, p.institutional_id_confirmed_at, p.institutional_email, p.institutional_email_verified_at
FROM accounts a
JOIN orgs o ON o.id = a.org_id
LEFT JOIN student_profiles p ON p.account_id = a.id AND p.org_id = a.org_id
WHERE a.id = @account_id AND a.org_id = @org_id AND a.kind = 'student';

-- name: ExportClasses :many
SELECT c.title, prof.display_name AS professor_name, m.status, m.joined_at, m.leaderboard_optin,
       coalesce((SELECT string_agg(g.name, ', ' ORDER BY g.kind, g.name)
                 FROM member_groups mg JOIN class_groups g ON g.id = mg.group_id AND g.org_id = mg.org_id
                 WHERE mg.member_id = m.id AND mg.org_id = m.org_id), '')::text AS groups
FROM class_members m
JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id
-- Not an org filter: a professor's account is global (org_id NULL).
JOIN accounts prof ON prof.id = c.owner_id AND prof.org_id IS NULL
WHERE m.org_id = @org_id AND m.account_id = @account_id
ORDER BY m.joined_at, m.id
LIMIT @lim;

-- name: ExportAttendance :many
SELECT c.title AS class_title, s.opened_at, coalesce(g.name, '')::text AS group_name, r.status, r.checked_in_at, r.source,
       r.correction_reason, coalesce(host(r.check_in_ip), '')::text AS check_in_ip, r.check_in_user_agent,
       (s.status = 'cancelled')::boolean AS session_cancelled
FROM attendance_records r
JOIN class_members m ON m.id = r.member_id AND m.org_id = r.org_id
JOIN attendance_sessions s ON s.id = r.session_id AND s.org_id = r.org_id
JOIN classes c ON c.id = r.class_id AND c.org_id = r.org_id
LEFT JOIN class_groups g ON g.id = s.group_id AND g.org_id = s.org_id
WHERE r.org_id = @org_id AND m.account_id = @account_id
ORDER BY s.opened_at, s.id
LIMIT @lim;

-- name: ExportJustifications :many
SELECT c.title AS class_title, s.opened_at, j.note, f.name AS file_name, j.status, j.created_at, j.decided_at, j.decision_note
FROM absence_justifications j
JOIN class_members m ON m.id = j.member_id AND m.org_id = j.org_id
JOIN attendance_sessions s ON s.id = j.session_id AND s.org_id = j.org_id
JOIN classes c ON c.id = j.class_id AND c.org_id = j.org_id
LEFT JOIN files f ON f.id = j.file_id AND f.org_id = j.org_id
WHERE j.org_id = @org_id AND m.account_id = @account_id
ORDER BY j.created_at, j.id
LIMIT @lim;

-- Quizzes and grades (M3-T19a). A score, a grade or an override is in the
-- export only once its column's grades are published: a draft is the
-- professor's until then, as in the app.

-- name: ExportAttempts :many
SELECT c.title AS class_title, a.title AS quiz_title, t.attempt_no, t.started_at, t.submitted_at, t.state,
       (a.grades_published_at IS NOT NULL AND t.state = 'scored')::boolean AS released,
       (CASE WHEN a.grades_published_at IS NOT NULL AND t.state = 'scored' THEN coalesce(t.score, 0) ELSE 0 END)::float8 AS score,
       (SELECT coalesce(sum(q.points), 0) FROM attempt_questions q WHERE q.attempt_id = t.id AND q.org_id = t.org_id)::float8 AS max_points
FROM attempts t
JOIN class_members m ON m.id = t.member_id AND m.org_id = t.org_id
JOIN assessments a ON a.id = t.assessment_id AND a.org_id = t.org_id
JOIN classes c ON c.id = t.class_id AND c.org_id = t.org_id
WHERE t.org_id = @org_id AND m.account_id = @account_id
ORDER BY t.started_at, t.id
LIMIT @lim;

-- The student's own saved answers, by attempt and question order.
-- name: ExportAnswers :many
SELECT c.title AS class_title, a.title AS quiz_title, t.attempt_no, (q.position + 1)::integer AS question, w.answer::text AS answer, w.saved_at
FROM attempt_answers w
JOIN attempts t ON t.id = w.attempt_id AND t.org_id = w.org_id
JOIN attempt_questions q ON q.attempt_id = w.attempt_id AND q.question_id = w.question_id AND q.org_id = w.org_id
JOIN class_members m ON m.id = t.member_id AND m.org_id = t.org_id
JOIN assessments a ON a.id = t.assessment_id AND a.org_id = t.org_id
JOIN classes c ON c.id = t.class_id AND c.org_id = t.org_id
WHERE w.org_id = @org_id AND m.account_id = @account_id
ORDER BY t.started_at, t.id, q.position
LIMIT @lim;

-- The grades entered for the student and the overrides, of published
-- columns: `value` in the column's points for a manual column, on 20 for a
-- quiz's override (0 with `excused`). Never an override's reason (the
-- professor's).
-- name: ExportGrades :many
SELECT x.class_title, x.column_title, x.kind, x.source, x.value, x.max_points, x.excused, x.updated_at, x.published_at
FROM (
  SELECT c.title AS class_title, a.title AS column_title, a.kind, 'grade'::text AS source, g.value::float8 AS value,
         a.max_points::float8 AS max_points, false AS excused, g.updated_at, a.grades_published_at AS published_at, a.id AS aid
  FROM grades g
  JOIN class_members m ON m.id = g.member_id AND m.org_id = g.org_id
  JOIN assessments a ON a.id = g.assessment_id AND a.org_id = g.org_id AND a.grades_published_at IS NOT NULL
  JOIN classes c ON c.id = g.class_id AND c.org_id = g.org_id
  WHERE g.org_id = @org_id AND m.account_id = @account_id
  UNION ALL
  SELECT c.title, a.title, a.kind, 'override'::text, coalesce(o.value, 0)::float8,
         (CASE WHEN a.kind = 'quiz' THEN 20 ELSE a.max_points END)::float8, o.excused, o.updated_at, a.grades_published_at, a.id
  FROM grade_overrides o
  JOIN class_members m ON m.id = o.member_id AND m.org_id = o.org_id
  JOIN assessments a ON a.id = o.assessment_id AND a.org_id = o.org_id AND a.grades_published_at IS NOT NULL
  JOIN classes c ON c.id = o.class_id AND c.org_id = o.org_id
  WHERE o.org_id = @org_id AND m.account_id = @account_id
) x
ORDER BY x.published_at, x.aid, x.source
LIMIT @lim;

-- Account deletion (M1-T23b). No route asks for one while the data
-- requests are withdrawn (DR-T03s); one already pending keeps these rules.

-- A login during the 7 days cancels; after them (the purge starts a minute
-- later, and deletes the files first) it no longer can, and the login fails.
-- A deletion the staff scheduled (DR-T01s, deletion_source 'staff') is
-- never cancelled here; no route schedules or cancels one any more
-- (DR-T03s).
-- name: CancelStudentDeletion :execrows
UPDATE accounts SET status = 'active', deletion_requested_at = NULL
WHERE id = @id AND org_id = @org_id AND kind = 'student' AND status = 'pending_deletion'
  AND deletion_source IS NULL AND deletion_requested_at > now() - interval '7 days';

-- name: DueStudentDeletions :many
SELECT d.id::uuid AS id, d.org_id::uuid AS org_id
FROM app_due_student_deletions(@lim::integer) AS d (id, org_id);

-- The objects to remove from storage before the purge.
-- name: StudentFileKeys :many
SELECT object_key FROM files WHERE owner_id = @account_id AND org_id = @org_id;

-- name: PurgeStudent :one
SELECT coalesce(app_purge_student(@account_id::uuid), '00000000-0000-0000-0000-000000000000'::uuid)::uuid AS former;

-- Labs (M4-T09a): every revision of the student's lab answers, in their
-- order, with the names of its files and the professor's mark (OK / to
-- redo, and its comment, which the student sees) on the revision it was
-- given on. The exercise is numbered by its place in the lab, as the app
-- numbers it.
-- name: ExportLabAnswers :many
SELECT c.title AS class_title, l.title AS lab_title, (e.position + 1)::integer AS exercise, e.title AS exercise_title,
       r.rev, r.text_md, r.created_at,
       coalesce((SELECT string_agg(f.name, '; ' ORDER BY rf.position) FROM lab_revision_files rf
                 JOIN files f ON f.id = rf.file_id AND f.org_id = rf.org_id
                 WHERE rf.revision_id = r.id AND rf.org_id = r.org_id), '')::text AS files,
       fb.status AS feedback_status, fb.comment AS feedback_comment
FROM lab_revisions r
JOIN lab_submissions s ON s.id = r.submission_id AND s.org_id = r.org_id
JOIN class_members m ON m.id = s.member_id AND m.org_id = s.org_id
JOIN lab_exercises e ON e.id = s.exercise_id AND e.org_id = s.org_id
JOIN labs l ON l.id = s.lab_id AND l.org_id = s.org_id
JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id
LEFT JOIN lab_feedback fb ON fb.submission_id = s.id AND fb.org_id = s.org_id AND fb.rev = r.rev
WHERE r.org_id = @org_id AND m.account_id = @account_id
ORDER BY c.title, c.id, l.created_at, l.id, e.position, r.rev
LIMIT @lim;

-- The labs reopened for the student (M4-T06), until when.
-- name: ExportLabReopens :many
SELECT c.title AS class_title, l.title AS lab_title, x.until, x.updated_at
FROM lab_extensions x
JOIN class_members m ON m.id = x.member_id AND m.org_id = x.org_id
JOIN labs l ON l.id = x.lab_id AND l.org_id = x.org_id
JOIN classes c ON c.id = x.class_id AND c.org_id = x.org_id
WHERE x.org_id = @org_id AND m.account_id = @account_id
ORDER BY c.title, c.id, l.created_at, l.id
LIMIT @lim;

-- Essay and code grades (M5-T07a): the professor's grade of each of the
-- student's essay and code answers (the points and the comment: the
-- student's personal data, the access right) once the quiz is closed for
-- everyone and its grades are published, whatever its review mode
-- (app_quiz_closed_for_all, 00081: essay and code have no key; the caller's
-- clock capped at the database's), on a submitted attempt. The rubric's
-- scores and snapshot only with "Montrer la grille", the snapshot read
-- through app_export_rubrics (questions are the professor's; an active
-- member only). Never the grading notes.
-- name: ExportAnswerGrades :many
WITH rb AS MATERIALIZED (
  SELECT x.id AS quiz_id, d.question_id, d.rubric
  FROM (SELECT DISTINCT a.id, a.org_id
        FROM attempts t
        JOIN class_members m ON m.id = t.member_id AND m.org_id = t.org_id
        JOIN assessments a ON a.id = t.assessment_id AND a.org_id = t.org_id AND a.show_rubric
        WHERE t.org_id = @org_id AND m.account_id = @account_id) x,
       LATERAL app_export_rubrics(x.id, x.org_id, @account_id::uuid, @now::timestamptz) AS d (question_id, rubric)
)
SELECT c.title AS class_title, a.title AS quiz_title, t.attempt_no, (q.position + 1)::integer AS question,
       g.points::float8 AS points, q.points::float8 AS max_points, g.comment,
       (CASE WHEN a.show_rubric THEN g.rubric_scores END)::jsonb AS rubric_scores,
       (CASE WHEN a.show_rubric THEN rb.rubric END)::jsonb AS rubric
FROM answer_grades g
JOIN attempts t ON t.id = g.attempt_id AND t.org_id = g.org_id AND t.state IN ('submitted', 'grading', 'scored')
JOIN attempt_questions q ON q.attempt_id = g.attempt_id AND q.question_id = g.question_id AND q.org_id = g.org_id
JOIN class_members m ON m.id = t.member_id AND m.org_id = t.org_id
JOIN assessments a ON a.id = t.assessment_id AND a.org_id = t.org_id
JOIN classes c ON c.id = t.class_id AND c.org_id = t.org_id
LEFT JOIN rb ON rb.quiz_id = a.id AND rb.question_id = g.question_id
WHERE g.org_id = @org_id AND m.account_id = @account_id
  AND app_quiz_closed_for_all(a.id, a.org_id, @now::timestamptz)
ORDER BY t.started_at, t.id, q.position
LIMIT @lim;

-- Assignments (M5-T07a): every revision of the student's submissions, in
-- order, with the names of its files (the labs' rule: no bytes, no links).
-- name: ExportAssignmentRevisions :many
SELECT c.title AS class_title, a.title AS assignment_title, r.rev, r.text_md, r.created_at,
       coalesce((SELECT string_agg(f.name, '; ' ORDER BY rf.position) FROM assignment_revision_files rf
                 JOIN files f ON f.id = rf.file_id AND f.org_id = rf.org_id
                 WHERE rf.revision_id = r.id AND rf.org_id = r.org_id), '')::text AS files
FROM assignment_revisions r
JOIN assignment_submissions s ON s.id = r.submission_id AND s.org_id = r.org_id
JOIN class_members m ON m.id = s.member_id AND m.org_id = s.org_id
JOIN assessments a ON a.id = s.assessment_id AND a.org_id = s.org_id
JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id
WHERE r.org_id = @org_id AND m.account_id = @account_id
ORDER BY c.title, c.id, a.closes_at, a.id, r.rev
LIMIT @lim;

-- Each revision's files: name, type, size and upload time (never the bytes:
-- the student downloads them through the app).
-- name: ExportAssignmentFiles :many
SELECT c.title AS class_title, a.title AS assignment_title, r.rev, (rf.position + 1)::integer AS position,
       f.name, f.mime, f.size, f.uploaded_at
FROM assignment_revision_files rf
JOIN assignment_revisions r ON r.id = rf.revision_id AND r.org_id = rf.org_id
JOIN assignment_submissions s ON s.id = r.submission_id AND s.org_id = r.org_id
JOIN files f ON f.id = rf.file_id AND f.org_id = rf.org_id
JOIN class_members m ON m.id = s.member_id AND m.org_id = s.org_id
JOIN assessments a ON a.id = s.assessment_id AND a.org_id = s.org_id
JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id
WHERE rf.org_id = @org_id AND m.account_id = @account_id
ORDER BY c.title, c.id, a.closes_at, a.id, r.rev, rf.position
LIMIT @lim;

-- The professor's feedback on the student's assignments, as the student's
-- Grades show it (M5-T05): published columns only; the overall comment;
-- the rubric's scores and snapshot only with "Montrer la grille" and a
-- cell that is not overridden or excused (the detail would contradict the
-- grade). The grade itself is in ExportGrades (the assignment's column).
-- name: ExportAssignmentFeedback :many
SELECT c.title AS class_title, a.title AS assignment_title, f.comment, a.max_points::float8 AS max_points, a.grades_published_at AS published_at,
       (CASE WHEN a.show_rubric AND o.member_id IS NULL THEN f.rubric_scores END)::jsonb AS rubric_scores,
       (CASE WHEN a.show_rubric AND o.member_id IS NULL THEN s.rubric END)::jsonb AS rubric
FROM assignment_feedback f
JOIN class_members m ON m.id = f.member_id AND m.org_id = f.org_id
JOIN assessments a ON a.id = f.assessment_id AND a.org_id = f.org_id AND a.grades_published_at IS NOT NULL
JOIN assignments s ON s.assessment_id = f.assessment_id AND s.org_id = f.org_id
JOIN classes c ON c.id = f.class_id AND c.org_id = f.org_id
LEFT JOIN grade_overrides o ON o.assessment_id = f.assessment_id AND o.member_id = f.member_id AND o.org_id = f.org_id
WHERE f.org_id = @org_id AND m.account_id = @account_id
ORDER BY a.grades_published_at, a.id
LIMIT @lim;

-- The assignments extended for the student (M5-T02c), until when.
-- name: ExportAssignmentExtensions :many
SELECT c.title AS class_title, a.title AS assignment_title, x.until, x.updated_at
FROM assignment_extensions x
JOIN class_members m ON m.id = x.member_id AND m.org_id = x.org_id
JOIN assessments a ON a.id = x.assessment_id AND a.org_id = x.org_id
JOIN classes c ON c.id = x.class_id AND c.org_id = x.org_id
WHERE x.org_id = @org_id AND m.account_id = @account_id
ORDER BY c.title, c.id, a.closes_at, a.id
LIMIT @lim;

-- M7 (M7-T08a). The student's notifications in this org (the bell's rows,
-- kept 90 days): the class's current title (empty without a class), the
-- kind, the item's title the bell names (the payload's label, the same keys
-- as notify's email item: never an id, a name or a token), when written and
-- read. RLS backs it (own rows in the scoped org).
-- name: ExportNotifications :many
SELECT coalesce(c.title, '')::text AS class_title, n.kind,
       coalesce(n.payload->>'quiz_title', n.payload->>'lab_title', n.payload->>'section_title',
                n.payload->>'assignment_title', n.payload->>'announcement_title',
                n.payload->>'milestone_title', n.payload->>'meeting_title', n.payload->>'project_title',
                n.payload->>'stage_title', n.payload->>'deliverable_title', n.payload->>'year_label', n.payload->>'phd_title',
                n.payload->>'presentation_title', '')::text AS item,
       n.created_at, n.read_at
FROM notifications n
LEFT JOIN classes c ON c.id = n.class_id AND c.org_id = n.org_id
WHERE n.org_id = @org_id AND n.account_id = @account_id
ORDER BY n.created_at, n.id
LIMIT @lim;

-- The student's email switches, as stored (a category without a row is
-- its default: off, app_email_default). Per account, not per org (a
-- student account belongs to one org).
-- name: ExportNotificationPrefs :many
SELECT category, email, updated_at
FROM notification_prefs
WHERE account_id = @account_id
ORDER BY category
LIMIT @lim;

-- The absence alerts reached by the student (M7-T07a): one row per class
-- and level (warning, limit) while it holds; when it was reached.
-- name: ExportAbsenceAlerts :many
SELECT c.title AS class_title, x.level, x.at
FROM absence_alerts x
JOIN classes c ON c.id = x.class_id AND c.org_id = x.org_id
WHERE x.org_id = @org_id AND x.account_id = @account_id
ORDER BY x.at, c.id, x.level
LIMIT @lim;

-- M8 (M8-T06a, decision 11). The student's own chat messages in this org:
-- the class's current title, the channel's kind (class or dm), when sent,
-- the body and the attached file's name; a deleted message (by her or by
-- the class's owner) with its cleared body and no file, and who deleted it
-- as a kind (author or professor), never an id or a name. Only rows she
-- sent: never another person's message (the professor's in her DM
-- included). RLS backs it (the scoped org).
-- PX-T01s: a project channel (M12-T06a) has no class (class_id NULL), so
-- the channel names its class or its project (their current titles, the
-- other one empty) through LEFT JOINs on the channel: her project messages
-- are listed too, whether or not she is still linked to the project. The
-- project's owner is its supervisor ("professor" when he deleted it).
-- The channel is read per message by its key (LATERAL ... OFFSET 0 keeps
-- it a lookup, never a scan of the org's channels, classes or projects).
-- name: ExportChatMessages :many
SELECT ch.class_title, ch.project_title, ch.channel_kind, m.created_at,
       (CASE WHEN m.deleted_at IS NULL THEN m.body ELSE '' END)::text AS body,
       (CASE WHEN m.deleted_at IS NULL THEN coalesce(f.name, '') ELSE '' END)::text AS file_name,
       m.deleted_at,
       (CASE WHEN m.deleted_at IS NULL THEN '' WHEN m.deleted_by = m.sender_id THEN 'author' ELSE 'professor' END)::text AS deleted_by
FROM chat_messages m
JOIN LATERAL (
  SELECT coalesce(c.title, '')::text AS class_title, coalesce(p.title, '')::text AS project_title, x.kind AS channel_kind
  FROM chat_channels x
  LEFT JOIN classes c ON c.id = x.class_id AND c.org_id = x.org_id
  LEFT JOIN projects p ON p.id = x.project_id AND p.org_id = x.org_id
  WHERE x.id = m.channel_id AND x.org_id = m.org_id
  OFFSET 0) ch ON true
LEFT JOIN files f ON f.id = m.file_id AND f.org_id = m.org_id
WHERE m.org_id = @org_id AND m.sender_id = @account_id
ORDER BY m.created_at, m.id
LIMIT @lim;

-- UX3-T01s. The emoji the student reacted with: the class's title, the
-- channel's kind, the emoji and when; never the message nor its author.
-- PX-T01s: named like the messages (class or project, LEFT JOINs on the
-- channel). A project message takes no reaction today (409
-- not_class_channel; chat_reactions.class_id is NOT NULL), so the project
-- is empty until a later task allows them.
-- name: ExportChatReactions :many
SELECT ch.class_title, ch.project_title, ch.channel_kind, r.emoji, r.created_at
FROM chat_reactions r
JOIN LATERAL (
  SELECT coalesce(c.title, '')::text AS class_title, coalesce(p.title, '')::text AS project_title, x.kind AS channel_kind
  FROM chat_channels x
  LEFT JOIN classes c ON c.id = x.class_id AND c.org_id = x.org_id
  LEFT JOIN projects p ON p.id = x.project_id AND p.org_id = x.org_id
  WHERE x.id = r.channel_id AND x.org_id = r.org_id
  OFFSET 0) ch ON true
WHERE r.org_id = @org_id AND r.account_id = @account_id
ORDER BY r.created_at, r.message_id, r.emoji
LIMIT @lim;

-- M10 (M10-T08a). The course items the student marked done in her classes
-- (which open a section released after an item, M10-T06): the class's and
-- the item's current titles, when. Course items are the professor's, so a
-- definer reads them for the transaction's own account (00115). No id.
-- name: ExportItemProgress :many
SELECT d.class_title::text AS class_title, d.item_title::text AS item_title, d.done_at::timestamptz AS done_at
FROM app_export_item_progress(@org_id::uuid, @account_id::uuid, @lim::integer) AS d (class_title, item_title, done_at);

-- M11 (M11-T04a). The badges of her memberships in this org (her own rows,
-- member_badges_own): the class's current title, the badge's key, when
-- earned. Never an id.
-- name: ExportBadges :many
SELECT c.title AS class_title, b.badge, b.earned_at
FROM member_badges b
JOIN class_members m ON m.id = b.member_id AND m.class_id = b.class_id AND m.org_id = b.org_id
JOIN classes c ON c.id = b.class_id AND c.org_id = b.org_id
WHERE m.org_id = @org_id AND m.account_id = @account_id
ORDER BY b.earned_at, c.id, b.badge
LIMIT @lim;

-- The professor's annotations on the student's submitted PDFs (UX9-T04s),
-- as the student reads them: published assignments only.
-- name: ExportAssignmentAnnotations :many
SELECT c.title AS class_title, a.title AS assignment_title, r.rev, f.name AS file_name, n.page,
       n.x::float8 AS x, n.y::float8 AS y, n.w::float8 AS w, n.h::float8 AS h, n.body, n.created_at, n.updated_at
FROM class_members m
JOIN assignment_submissions s ON s.member_id = m.id AND s.org_id = m.org_id
JOIN assessments a ON a.id = s.assessment_id AND a.org_id = s.org_id AND a.grades_published_at IS NOT NULL
JOIN assignment_revisions r ON r.submission_id = s.id AND r.org_id = s.org_id
JOIN assignment_annotations n ON n.revision_id = r.id AND n.org_id = r.org_id
JOIN files f ON f.id = n.file_id AND f.org_id = n.org_id
JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id
WHERE m.org_id = @org_id AND m.account_id = @account_id
ORDER BY c.title, c.id, a.closes_at, a.id, r.rev, f.name, n.page, n.y, n.x, n.id
LIMIT @lim;

-- The student's help requests in live labs (UX10-T02s): the exercise
-- numbered by its place in the lab (0: none named).
-- name: ExportLabHelp :many
SELECT c.title AS class_title, l.title AS lab_title, coalesce(e.position + 1, 0)::integer AS exercise, h.note, h.state, h.closed_reason,
       h.created_at, h.taken_at, h.closed_at
FROM class_members m
JOIN lab_help_requests h ON h.member_id = m.id AND h.org_id = m.org_id
JOIN labs l ON l.id = h.lab_id AND l.org_id = h.org_id
JOIN classes c ON c.id = h.class_id AND c.org_id = h.org_id
LEFT JOIN lab_exercises e ON e.id = h.exercise_id AND e.org_id = h.org_id
WHERE m.org_id = @org_id AND m.account_id = @account_id
ORDER BY c.title, c.id, l.created_at, l.id, h.created_at, h.id
LIMIT @lim;

-- M12 (M12-T07a). Projects / internships the student is linked to, their
-- meetings, and their report versions with file names and supervisor feedback.
-- Never a teammate's name or id, nor another project's data.
-- name: ExportProjects :many
SELECT p.title, p.kind, p.state, sup.display_name AS supervisor_name,
       p.company_name, p.starts_on, p.ends_on, ps.created_at AS linked_at
FROM project_students ps
JOIN projects p ON p.id = ps.project_id AND p.org_id = ps.org_id
-- Not an org filter: a professor's account is global (org_id NULL).
JOIN accounts sup ON sup.id = p.supervisor_id AND sup.org_id IS NULL
WHERE ps.org_id = @org_id AND ps.account_id = @account_id
ORDER BY ps.created_at, p.id
LIMIT @lim;

-- name: ExportProjectMeetings :many
SELECT p.title AS project_title, pm.title AS meeting_title, pm.scheduled_at,
       pm.location, pm.state, pm.agenda_md, pm.minutes_md
FROM project_students ps
JOIN projects p ON p.id = ps.project_id AND p.org_id = ps.org_id
JOIN project_meetings pm ON pm.project_id = p.id AND pm.org_id = p.org_id
WHERE ps.org_id = @org_id AND ps.account_id = @account_id
ORDER BY pm.scheduled_at, pm.id
LIMIT @lim;

-- PX-T01s. The milestones of her linked projects (the supervisor's plan of
-- her work, as phd_stages for a thesis, M13-T06a): project title, place,
-- title, description, status, deadline, completion. In projects.csv order
-- (link date), then the plan's order. Never created_by.
-- name: ExportProjectMilestones :many
SELECT p.title AS project_title, ms.position, ms.title, ms.description_md, ms.status,
       ms.due_at, ms.completed_at
FROM project_students ps
JOIN projects p ON p.id = ps.project_id AND p.org_id = ps.org_id
JOIN project_milestones ms ON ms.project_id = p.id AND ms.org_id = p.org_id
WHERE ps.org_id = @org_id AND ps.account_id = @account_id
ORDER BY ps.created_at, p.id, ms.position, ms.id
LIMIT @lim;

-- name: ExportProjectReports :many
SELECT p.title AS project_title, r.rev,
       (r.submitted_by = @account_id)::boolean AS submitted_by_me,
       r.note_md,
       coalesce((SELECT string_agg(f.name, '; ' ORDER BY rf.position)
                 FROM project_report_files rf
                 JOIN files f ON f.id = rf.file_id AND f.org_id = rf.org_id
                 WHERE rf.report_id = r.id AND rf.org_id = r.org_id), '')::text AS files,
       coalesce((SELECT string_agg(
                   CASE WHEN fb.comment_md = '' THEN fb.status ELSE fb.status || ': ' || fb.comment_md END,
                   E'\n' ORDER BY fb.created_at, fb.id)
                 FROM project_report_feedback fb
                 WHERE fb.report_id = r.id AND fb.org_id = r.org_id), '')::text AS feedback,
       r.created_at
FROM project_students ps
JOIN projects p ON p.id = ps.project_id AND p.org_id = ps.org_id
JOIN project_reports r ON r.project_id = p.id AND r.org_id = p.org_id
WHERE ps.org_id = @org_id AND ps.account_id = @account_id
ORDER BY p.title, p.id, r.rev
LIMIT @lim;

-- M13 (M13-T06a). The student's PhD records, their thesis stages, yearly
-- progress reports (with file names and the supervisor's review),
-- publications and conferences, and the comments she wrote. Never an id,
-- another person's comment, a co-supervisor's email, nor another student's
-- record. Every list reads through phd_records_student_idx.

-- name: ExportPhdRecords :many
SELECT r.title, sup.display_name AS supervisor_name,
       coalesce((SELECT string_agg(ca.display_name, '; ' ORDER BY cs.added_at, cs.professor_id)
                 FROM phd_cosupervisors cs
                 -- Not an org filter: a professor's account is global (org_id NULL).
                 JOIN accounts ca ON ca.id = cs.professor_id AND ca.org_id IS NULL
                 WHERE cs.phd_id = r.id AND cs.org_id = r.org_id), '')::text AS cosupervisors,
       r.laboratory, r.specialty, r.enrollment_year, r.state, r.started_on, r.defended_on,
       r.abstract_md, r.created_at
FROM phd_records r
-- Not an org filter: a professor's account is global (org_id NULL).
JOIN accounts sup ON sup.id = r.supervisor_id AND sup.org_id IS NULL
WHERE r.org_id = @org_id AND r.student_id = @account_id
ORDER BY r.created_at, r.id
LIMIT @lim;

-- name: ExportPhdStages :many
SELECT r.title AS phd_title, s.position, s.title, s.description_md, s.status,
       s.due_on, s.completed_at
FROM phd_records r
JOIN phd_stages s ON s.phd_id = r.id AND s.org_id = r.org_id
WHERE r.org_id = @org_id AND r.student_id = @account_id
ORDER BY r.created_at, r.id, s.position, s.id
LIMIT @lim;

-- name: ExportPhdYearlyReports :many
SELECT r.title AS phd_title, y.year_label, y.summary_md,
       coalesce((SELECT string_agg(f.name, '; ' ORDER BY yf.position, f.id)
                 FROM phd_yearly_report_files yf
                 JOIN files f ON f.id = yf.file_id AND f.org_id = yf.org_id
                 WHERE yf.report_id = y.id AND yf.org_id = y.org_id), '')::text AS files,
       y.state, y.reviewer_note_md, y.reviewed_at, y.created_at, y.updated_at
FROM phd_records r
JOIN phd_yearly_reports y ON y.phd_id = r.id AND y.org_id = r.org_id
WHERE r.org_id = @org_id AND r.student_id = @account_id
ORDER BY r.created_at, r.id, y.year_label
LIMIT @lim;

-- name: ExportPhdDeliverables :many
SELECT r.title AS phd_title, d.kind, d.title, d.venue, d.year, d.status,
       d.doi_or_url, d.authors_text, d.notes_md, d.created_by_role,
       d.created_at, d.updated_at
FROM phd_records r
JOIN phd_deliverables d ON d.phd_id = r.id AND d.org_id = r.org_id
WHERE r.org_id = @org_id AND r.student_id = @account_id
ORDER BY r.created_at, r.id, d.created_at, d.id
LIMIT @lim;

-- Her own comments only (author_id): a supervisor's or co-supervisor's
-- comment is theirs (as chat messages). The target is named by its title
-- (stage, deliverable) or academic year (report), never by id.
-- name: ExportPhdComments :many
SELECT r.title AS phd_title, c.target_kind,
       coalesce(CASE c.target_kind
                  WHEN 'stage' THEN (SELECT s.title FROM phd_stages s
                                     WHERE s.id = c.target_id AND s.org_id = c.org_id AND s.phd_id = c.phd_id)
                  WHEN 'report' THEN (SELECT y.year_label FROM phd_yearly_reports y
                                      WHERE y.id = c.target_id AND y.org_id = c.org_id AND y.phd_id = c.phd_id)
                  WHEN 'publication' THEN (SELECT d.title FROM phd_deliverables d
                                           WHERE d.id = c.target_id AND d.org_id = c.org_id AND d.phd_id = c.phd_id)
                END, '')::text AS target,
       c.body_md, c.created_at
FROM phd_records r
JOIN phd_comments c ON c.phd_id = r.id AND c.org_id = r.org_id
WHERE r.org_id = @org_id AND r.student_id = @account_id AND c.author_id = @account_id
ORDER BY c.created_at, c.id
LIMIT @lim;

-- Presentations (PR-T01s). The presentations the student is (or was, as a
-- removed member) assigned to, with the status and its motif, and the names
-- of the resources she uploaded (never a classmate's).
-- name: ExportPresentations :many
SELECT c.title AS class_title, p.title, p.scheduled_at, p.duration_minutes, p.room, p.status, p.status_motif, p.status_changed_at,
       coalesce((SELECT string_agg(f.name, ', ' ORDER BY r.created_at, r.id)
                 FROM presentation_resources r JOIN files f ON f.id = r.file_id AND f.org_id = r.org_id
                 WHERE r.presentation_id = p.id AND r.org_id = p.org_id AND r.member_id = m.id), '')::text AS files
FROM class_members m
JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id
JOIN presentation_assignees pa ON pa.member_id = m.id AND pa.org_id = m.org_id
JOIN presentations p ON p.id = pa.presentation_id AND p.org_id = pa.org_id
WHERE m.org_id = @org_id AND m.account_id = @account_id
ORDER BY p.scheduled_at NULLS LAST, c.title, p.title, p.id
LIMIT @lim;

-- Her marks of the presentations whose marks are published (never before).
-- name: ExportPresentationMarks :many
SELECT c.title AS class_title, p.title AS presentation_title, pc.name AS category, mk.value::float8 AS value,
       pc.max_points::float8 AS max_points, p.marks_published_at::timestamptz AS published_at
FROM class_members m
JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id
JOIN presentation_marks mk ON mk.member_id = m.id AND mk.org_id = m.org_id
JOIN presentation_categories pc ON pc.id = mk.category_id AND pc.org_id = mk.org_id
JOIN presentations p ON p.id = mk.presentation_id AND p.org_id = mk.org_id AND p.marks_published_at IS NOT NULL
WHERE m.org_id = @org_id AND m.account_id = @account_id
ORDER BY c.title, p.title, p.id, pc.position, pc.id
LIMIT @lim;

-- Surveys (SV-T02s): her identified responses, one row per answer (an
-- anonymous response keeps no link to her, so it cannot be in her export).
-- name: ExportSurveyAnswers :many
SELECT c.title AS class_title, s.title AS survey_title, r.id AS response_id, r.submitted_at, r.updated_at, q.key, q.label, a.item,
       coalesce(a.value_text, a.value_number::text, to_char(a.value_date, 'YYYY-MM-DD'), to_char(a.value_time, 'HH24:MI'),
                to_char(a.value_datetime, 'YYYY-MM-DD"T"HH24:MI'), a.value_bool::text, array_to_string(a.value_choices, ', '), '')::text AS value,
       coalesce(a.value_other, '')::text AS other
FROM class_members m
JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id
JOIN survey_responses r ON r.member_id = m.id AND r.org_id = m.org_id
JOIN surveys s ON s.id = r.survey_id AND s.org_id = r.org_id
JOIN survey_answers a ON a.response_id = r.id AND a.org_id = r.org_id
JOIN survey_questions q ON q.id = a.question_id AND q.org_id = a.org_id
WHERE m.org_id = @org_id AND m.account_id = @account_id
ORDER BY r.submitted_at, r.id, q.position, a.item
LIMIT @lim;

-- The surveys she answered and how often, anonymous ones included (whether
-- she answered is hers; what she answered there is not linked to her).
-- name: ExportSurveyParticipation :many
SELECT c.title AS class_title, s.title AS survey_title, s.anonymous, x.submitted_count
FROM class_members m
JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id
JOIN survey_respondents x ON x.member_id = m.id AND x.org_id = m.org_id
JOIN surveys s ON s.id = x.survey_id AND s.org_id = x.org_id
WHERE m.org_id = @org_id AND m.account_id = @account_id
ORDER BY c.title, s.title, s.id
LIMIT @lim;

-- Her saved drafts, anonymous surveys' included (a draft is always hers).
-- name: ExportSurveyDrafts :many
SELECT c.title AS class_title, s.title AS survey_title, s.anonymous, d.updated_at, d.answers
FROM class_members m
JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id
JOIN survey_drafts d ON d.member_id = m.id AND d.org_id = m.org_id
JOIN surveys s ON s.id = d.survey_id AND s.org_id = d.org_id
WHERE m.org_id = @org_id AND m.account_id = @account_id
ORDER BY c.title, s.title, s.id
LIMIT @lim;
