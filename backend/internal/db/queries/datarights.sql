-- Student data export (M1-T23a): the student's own data in their org. Every
-- query carries the org and the account; lists are bounded (the caller asks
-- for one row more to tell a cut list).

-- name: ExportAccount :one
SELECT a.email, a.email_verified_at, a.display_name, a.locale, a.theme, a.phone, a.photo_file_id, a.created_at, a.last_seen_at,
       o.name AS org_name, o.timezone AS org_timezone,
       p.institutional_id, p.institutional_id_confirmed_at, p.institutional_email, p.institutional_email_verified_at
FROM accounts a
JOIN orgs o ON o.id = a.org_id
LEFT JOIN student_profiles p ON p.account_id = a.id AND p.org_id = a.org_id
WHERE a.id = @account_id AND a.org_id = @org_id AND a.kind = 'student';

-- name: ExportClasses :many
SELECT c.title, prof.display_name AS professor_name, m.status, m.joined_at,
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
       r.correction_reason, coalesce(host(r.check_in_ip), '')::text AS check_in_ip, r.check_in_user_agent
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

-- Account deletion (M1-T23b).

-- The student asks: frozen for 7 days (no session; logging in cancels).
-- name: RequestStudentDeletion :one
UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now()
WHERE id = @id AND org_id = @org_id AND kind = 'student' AND status = 'active'
RETURNING deletion_requested_at;

-- A login during the 7 days cancels; after them (the purge starts a minute
-- later, and deletes the files first) it no longer can, and the login fails.
-- name: CancelStudentDeletion :execrows
UPDATE accounts SET status = 'active', deletion_requested_at = NULL
WHERE id = @id AND org_id = @org_id AND kind = 'student' AND status = 'pending_deletion'
  AND deletion_requested_at > now() - interval '7 days';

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
