-- File-submission assignments (M5-T02a): an assignment is a manual column
-- of the gradebook (its title, points, category and due date) with its
-- instructions, opening date and state. The class's owner only, or a
-- student of the class for what they see (the API checks; RLS keeps the org).

-- name: ListAssignments :many
SELECT a.id, a.title, a.category_id, a.max_points::float8 AS max_points, a.closes_at, a.grades_published_at,
       s.state, s.opens_at, s.closed_at, s.updated_at,
       (SELECT count(*) FROM assignment_submissions x WHERE x.assessment_id = a.id AND x.org_id = a.org_id)::integer AS submissions
FROM assignments s
JOIN assessments a ON a.id = s.assessment_id AND a.org_id = s.org_id
WHERE s.class_id = @class_id AND s.org_id = @org_id
ORDER BY a.closes_at NULLS LAST, a.created_at, a.id
LIMIT 200;

-- name: GetAssignment :one
SELECT a.id, a.title, a.category_id, a.max_points::float8 AS max_points, a.closes_at, a.grades_published_at,
       s.state, s.opens_at, s.closed_at, s.body_md, s.created_at, s.updated_at, s.rubric, a.show_rubric,
       (SELECT count(*) FROM assignment_submissions x WHERE x.assessment_id = a.id AND x.org_id = a.org_id)::integer AS submissions
FROM assignments s
JOIN assessments a ON a.id = s.assessment_id AND a.org_id = s.org_id
WHERE s.assessment_id = @id AND s.class_id = @class_id AND s.org_id = @org_id;

-- name: LockAssignment :one
SELECT state FROM assignments WHERE assessment_id = @id AND class_id = @class_id AND org_id = @org_id FOR UPDATE;

-- name: CreateAssignment :exec
INSERT INTO assignments (assessment_id, org_id, class_id, body_md, opens_at) VALUES (@assessment_id, @org_id, @class_id, @body_md, sqlc.narg(opens_at));

-- name: UpdateAssignment :exec
UPDATE assignments SET body_md = @body_md, opens_at = sqlc.narg(opens_at), updated_at = now()
WHERE assessment_id = @id AND class_id = @class_id AND org_id = @org_id;

-- name: OpenAssignment :execrows
UPDATE assignments SET state = 'open', updated_at = now()
WHERE assessment_id = @id AND class_id = @class_id AND org_id = @org_id AND state = 'draft';

-- The professor's manual close (owner 2026-12-05): an open assignment not
-- closed yet records when; the caller moves the column's due date.
-- name: CloseAssignment :execrows
UPDATE assignments SET closed_at = @now::timestamptz, updated_at = now()
WHERE assessment_id = @id AND class_id = @class_id AND org_id = @org_id AND state = 'open' AND closed_at IS NULL;

-- A due date moved ahead again reopens a closed assignment.
-- name: ReopenAssignment :execrows
UPDATE assignments SET closed_at = NULL, updated_at = now()
WHERE assessment_id = @id AND class_id = @class_id AND org_id = @org_id AND closed_at IS NOT NULL;

-- A draft assignment goes with its column (the cascade).
-- name: DeleteAssignmentColumn :execrows
DELETE FROM assessments a USING assignments s
WHERE a.id = @id AND a.class_id = @class_id AND a.org_id = @org_id AND s.assessment_id = a.id AND s.org_id = a.org_id
  AND NOT EXISTS (SELECT 1 FROM assignment_submissions x WHERE x.assessment_id = a.id AND x.org_id = a.org_id);

-- What a student sees: the open assignments of a class they are an active
-- member of, once their opening has passed, with their own submission.
-- name: MyAssignments :many
SELECT a.id, a.title, a.max_points::float8 AS max_points, a.closes_at, s.opens_at, s.body_md,
       x.id AS submission_id, x.rev, x.updated_at AS submitted_at, e.until AS extension_until,
       -- The class's late-penalty rule (UX9-T01s; all NULL: none).
       c.late_penalty_unit, coalesce(c.late_penalty_amount, 0)::float8 AS late_penalty_amount, c.late_penalty_period, coalesce(c.late_penalty_cap, 0)::float8 AS late_penalty_cap
FROM assignments s
JOIN assessments a ON a.id = s.assessment_id AND a.org_id = s.org_id
JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id
JOIN class_members m ON m.class_id = s.class_id AND m.org_id = s.org_id AND m.account_id = @account_id AND m.status = 'active'
LEFT JOIN assignment_submissions x ON x.assessment_id = s.assessment_id AND x.member_id = m.id AND x.org_id = s.org_id
-- The student's extension (M5-T02c) while it runs past the due date.
LEFT JOIN assignment_extensions e ON e.assessment_id = s.assessment_id AND e.member_id = m.id AND e.org_id = s.org_id
  AND e.until > @now::timestamptz AND e.until > a.closes_at
WHERE s.class_id = @class_id AND s.org_id = @org_id AND s.state = 'open' AND (s.opens_at IS NULL OR s.opens_at <= @now::timestamptz)
ORDER BY a.closes_at NULLS LAST, a.created_at, a.id
LIMIT 200;

-- A student's save: the assignment under a shared lock (saves run side by
-- side; a change of its column waits), with what decides a save.
-- name: AssignmentSaveContext :one
SELECT s.state, s.opens_at, a.closes_at, s.closed_at,
       c.archived_at AS class_archived_at, o.archived_at AS org_archived_at,
       (CASE WHEN acc.status <> 'active' THEN acc.status WHEN om.status IS DISTINCT FROM 'active' THEN 'disabled' ELSE 'active' END)::text AS owner_status,
       -- The class's late-penalty rule (UX9-T01s): with one, late work is taken.
       (c.late_penalty_unit IS NOT NULL)::boolean AS late_accepted
FROM assignments s
JOIN assessments a ON a.id = s.assessment_id AND a.org_id = s.org_id
JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id
JOIN orgs o ON o.id = s.org_id
-- Not an org filter: a professor's account is global (org_id NULL), readable from any scope.
JOIN accounts acc ON acc.id = c.owner_id AND acc.org_id IS NULL
LEFT JOIN org_memberships om ON om.org_id = s.org_id AND om.professor_id = c.owner_id
WHERE s.assessment_id = @id AND s.class_id = @class_id AND s.org_id = @org_id
FOR SHARE OF s;

-- name: LockAssignmentSubmission :one
SELECT id, rev, text_md FROM assignment_submissions WHERE assessment_id = @assessment_id AND member_id = @member_id AND org_id = @org_id FOR UPDATE;

-- name: AssignmentCellGraded :one
SELECT EXISTS (SELECT 1 FROM grades WHERE assessment_id = @assessment_id AND member_id = @member_id AND org_id = @org_id);

-- name: CreateAssignmentSubmission :execrows
INSERT INTO assignment_submissions (id, org_id, class_id, assessment_id, member_id, rev, text_md)
VALUES (@id, @org_id, @class_id, @assessment_id, @member_id, 1, @text_md)
ON CONFLICT (assessment_id, member_id) DO NOTHING;

-- name: UpdateAssignmentSubmission :exec
UPDATE assignment_submissions SET rev = @rev, text_md = @text_md, updated_at = now() WHERE id = @id AND org_id = @org_id;

-- name: CreateAssignmentRevision :exec
INSERT INTO assignment_revisions (id, org_id, class_id, submission_id, rev, text_md) VALUES (@id, @org_id, @class_id, @submission_id, @rev, @text_md);

-- name: AddAssignmentRevisionFile :exec
INSERT INTO assignment_revision_files (revision_id, file_id, org_id, class_id, position) VALUES (@revision_id, @file_id, @org_id, @class_id, @position);

-- The latest revision's files of a submission, in order.
-- name: AssignmentSubmissionFiles :many
SELECT f.id, f.name, f.mime, f.size FROM assignment_submissions x
JOIN assignment_revisions r ON r.submission_id = x.id AND r.rev = x.rev AND r.org_id = x.org_id
JOIN assignment_revision_files rf ON rf.revision_id = r.id AND rf.org_id = r.org_id
JOIN files f ON f.id = rf.file_id AND f.org_id = rf.org_id
WHERE x.id = @submission_id AND x.org_id = @org_id
ORDER BY rf.position;

-- The professor's list: each active student of the class with their
-- submission (none: null), by name.
-- name: AssignmentSubmissions :many
SELECT m.id AS member_id, app_name(acc.display_name, acc.display_name_ar) AS display_name, x.id AS submission_id, x.rev, x.updated_at, e.until AS extension_until,
       rm.at AS reminded_at
FROM class_members m
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id
LEFT JOIN assignment_submissions x ON x.assessment_id = @assessment_id AND x.member_id = m.id AND x.org_id = m.org_id
LEFT JOIN assignment_extensions e ON e.assessment_id = @assessment_id AND e.member_id = m.id AND e.org_id = m.org_id
-- The student's last reminder about the assignment (UX9-T01s; student_reminders_assignment_idx).
LEFT JOIN LATERAL (SELECT max(r.sent_at) AS at FROM student_reminders r
                   WHERE r.assessment_id = @assessment_id AND r.member_id = m.id AND r.org_id = m.org_id) rm ON true
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active'
ORDER BY lower(app_name(acc.display_name, acc.display_name_ar)), m.id
LIMIT 2000;

-- name: AssignmentSubmissionOf :one
SELECT x.id, x.member_id, x.rev, x.text_md, x.updated_at, app_name(acc.display_name, acc.display_name_ar) AS display_name
FROM assignment_submissions x
JOIN class_members m ON m.id = x.member_id AND m.org_id = x.org_id
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = x.org_id
WHERE x.id = @id AND x.assessment_id = @assessment_id AND x.org_id = @org_id;

-- name: AssignmentRevisions :many
SELECT r.id, r.rev, r.text_md, r.created_at,
       coalesce((SELECT jsonb_agg(jsonb_build_object('id', f.id, 'name', f.name, 'mime', f.mime, 'size', f.size) ORDER BY rf.position)
                 FROM assignment_revision_files rf JOIN files f ON f.id = rf.file_id AND f.org_id = rf.org_id
                 WHERE rf.revision_id = r.id AND rf.org_id = r.org_id), '[]')::jsonb AS files
FROM assignment_revisions r
WHERE r.submission_id = @submission_id AND r.org_id = @org_id
ORDER BY r.rev DESC
LIMIT 500;

-- A submission file the class's owner may read (files.HandleDownload).
-- name: AssignmentFileReader :one
SELECT EXISTS (
  SELECT 1 FROM assignment_revision_files rf
  JOIN assignment_revisions r ON r.id = rf.revision_id AND r.org_id = rf.org_id
  JOIN classes c ON c.id = rf.class_id AND c.org_id = rf.org_id
  WHERE rf.file_id = @file_id AND rf.org_id = @org_id AND c.owner_id = @account_id)::boolean;

-- name: MyAssignmentSubmissionID :one
SELECT id FROM assignment_submissions WHERE assessment_id = @assessment_id AND member_id = @member_id AND org_id = @org_id;

-- Per-student extensions (M5-T02c). The class and the assignment are locked
-- by the caller (a save holds the assignment shared: it reads the extension
-- before or after a change).

-- An active student of the class, with their account and whether they are
-- told (an account not disabled).
-- name: AssignmentExtensionMember :one
SELECT m.account_id, (acc.status <> 'disabled')::boolean AS notify,
       -- The bell (M7-T01c): an active account that sees the assignment now
       -- (open, past its opening date).
       (acc.status = 'active' AND EXISTS (
         SELECT 1 FROM assignments s WHERE s.assessment_id = @assessment_id AND s.org_id = @org_id AND s.state = 'open'
           AND (s.opens_at IS NULL OR s.opens_at <= now())))::boolean AS bell
FROM class_members m
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id
WHERE m.id = @member_id AND m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active';

-- A member's extension, with their account and whether they are told (an
-- active member of an account not disabled).
-- name: GetAssignmentExtension :one
SELECT e.until, m.account_id, (m.status = 'active' AND acc.status <> 'disabled')::boolean AS notify
FROM assignment_extensions e
JOIN class_members m ON m.id = e.member_id AND m.org_id = e.org_id
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id
WHERE e.assessment_id = @assessment_id AND e.member_id = @member_id AND e.class_id = @class_id AND e.org_id = @org_id;

-- The save's check: the student's extension of the assignment.
-- name: MyAssignmentExtension :one
SELECT until FROM assignment_extensions WHERE assessment_id = @assessment_id AND member_id = @member_id AND org_id = @org_id;

-- name: SetAssignmentExtension :exec
INSERT INTO assignment_extensions (assessment_id, member_id, org_id, class_id, until, granted_by)
VALUES (@assessment_id, @member_id, @org_id, @class_id, @until, @granted_by)
ON CONFLICT (assessment_id, member_id) DO UPDATE SET until = EXCLUDED.until, granted_by = EXCLUDED.granted_by, updated_at = now();

-- name: DeleteAssignmentExtension :execrows
DELETE FROM assignment_extensions WHERE assessment_id = @assessment_id AND member_id = @member_id AND class_id = @class_id AND org_id = @org_id;

-- Attaching a rubric (M5-T03b): the assignment's snapshot (NULL: none).
-- name: SetAssignmentRubric :exec
UPDATE assignments SET rubric = sqlc.narg(rubric), updated_at = now()
WHERE assessment_id = @id AND class_id = @class_id AND org_id = @org_id;

-- Whether the assignment's column holds a grade or an override for any
-- student: its rubric is then kept (detach and replace refused).
-- name: AssignmentGraded :one
SELECT (EXISTS (SELECT 1 FROM grades g WHERE g.assessment_id = @id AND g.org_id = @org_id)
     OR EXISTS (SELECT 1 FROM grade_overrides o WHERE o.assessment_id = @id AND o.org_id = @org_id))::boolean AS graded;

-- Rubric grades and feedback (M5-T04a). The class, the column and the
-- assignment are locked by the caller (the gradebook's cell writes take the
-- class's lock first).

-- An active student's cell of the assignment's column: its value and
-- whether an override covers it.
-- name: AssignmentCell :one
SELECT (g.member_id IS NOT NULL)::boolean AS graded, coalesce(g.value, 0)::float8 AS value, (o.member_id IS NOT NULL)::boolean AS overridden,
       -- The late penalty's facts (UX9-T01s): the latest save and the extension.
       x.updated_at AS submitted_at, e.until AS extension_until
FROM class_members m
LEFT JOIN grades g ON g.assessment_id = @assessment_id AND g.member_id = m.id AND g.org_id = m.org_id
LEFT JOIN grade_overrides o ON o.assessment_id = @assessment_id AND o.member_id = m.id AND o.org_id = m.org_id
LEFT JOIN assignment_submissions x ON x.assessment_id = @assessment_id AND x.member_id = m.id AND x.org_id = m.org_id
LEFT JOIN assignment_extensions e ON e.assessment_id = @assessment_id AND e.member_id = m.id AND e.org_id = m.org_id
WHERE m.id = @member_id AND m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active';

-- name: GetAssignmentFeedback :one
SELECT comment, rubric_scores, updated_at FROM assignment_feedback
WHERE assessment_id = @assessment_id AND member_id = @member_id AND org_id = @org_id;

-- Writes a student's feedback; no row when nothing of it changes.
-- name: SetAssignmentFeedback :execrows
-- The late penalty (UX9-T01s): points_before and late_penalty both set or both NULL.
INSERT INTO assignment_feedback (assessment_id, member_id, org_id, class_id, comment, rubric_scores, updated_by, points_before, late_penalty)
VALUES (@assessment_id, @member_id, @org_id, @class_id, @comment, sqlc.narg(rubric_scores), @updated_by,
        (sqlc.narg(points_before)::float8)::numeric(7,3), (sqlc.narg(late_penalty)::float8)::numeric(7,3))
ON CONFLICT (assessment_id, member_id) DO UPDATE SET comment = excluded.comment, rubric_scores = excluded.rubric_scores,
  points_before = excluded.points_before, late_penalty = excluded.late_penalty,
  updated_by = excluded.updated_by, updated_at = now()
WHERE (assignment_feedback.comment, assignment_feedback.rubric_scores, assignment_feedback.points_before, assignment_feedback.late_penalty)
  IS DISTINCT FROM (excluded.comment, excluded.rubric_scores, excluded.points_before, excluded.late_penalty);

-- name: DeleteAssignmentFeedback :execrows
DELETE FROM assignment_feedback WHERE assessment_id = @assessment_id AND member_id = @member_id AND org_id = @org_id;

-- A grade typed in the gradebook over an assignment's cell: the rubric's
-- scores no longer make it, nor a late penalty (UX9-T01s: the typed value is
-- the grade); the comment stays; a row left with nothing goes,
-- DeleteBlankAssignmentFeedback.
-- name: DropAssignmentRubricScores :exec
UPDATE assignment_feedback SET rubric_scores = NULL, points_before = NULL, late_penalty = NULL, updated_by = @updated_by, updated_at = now()
WHERE assessment_id = @assessment_id AND member_id = @member_id AND org_id = @org_id AND (rubric_scores IS NOT NULL OR late_penalty IS NOT NULL);

-- name: DeleteBlankAssignmentFeedback :exec
DELETE FROM assignment_feedback
WHERE assessment_id = @assessment_id AND member_id = @member_id AND org_id = @org_id AND comment = '' AND rubric_scores IS NULL AND late_penalty IS NULL;

-- The column's points changed: its rubric-graded cells, with the
-- assignment's snapshot, to compute them again (capped at the new points).
-- name: AssignmentRubricGrades :many
SELECT fb.member_id, fb.rubric_scores, s.rubric,
       -- The late penalty applied (UX9-T01s; 0: none), kept on the new total.
       coalesce(fb.late_penalty, 0)::float8 AS late_penalty
FROM assignment_feedback fb
JOIN assignments s ON s.assessment_id = fb.assessment_id AND s.org_id = fb.org_id
WHERE fb.assessment_id = @assessment_id AND fb.org_id = @org_id AND fb.rubric_scores IS NOT NULL;

-- The grade before a late penalty, once the rubric's total moved (UX9-T01s).
-- name: SetAssignmentPointsBefore :exec
UPDATE assignment_feedback SET points_before = (@points_before::float8)::numeric(7,3)
WHERE assessment_id = @assessment_id AND member_id = @member_id AND org_id = @org_id AND late_penalty IS NOT NULL;

-- name: SetRubricGradeValue :execrows
UPDATE grades SET value = (@value::float8)::numeric(7,3), updated_by = @updated_by, updated_at = now()
WHERE assessment_id = @assessment_id AND member_id = @member_id AND org_id = @org_id AND value IS DISTINCT FROM (@value::float8)::numeric(7,3);

-- The grading queue: each active student of the class by name, with their
-- submission's latest revision, extension, cell, override and feedback.
-- name: AssignmentGradingQueue :many
SELECT m.id AS member_id, app_name(acc.display_name, acc.display_name_ar) AS display_name,
       x.id AS submission_id, x.rev, x.text_md, x.updated_at AS submitted_at,
       e.until AS extension_until,
       (g.member_id IS NOT NULL)::boolean AS graded, coalesce(g.value, 0)::float8 AS value, g.updated_at AS graded_at,
       (o.member_id IS NOT NULL)::boolean AS overridden, (o.value IS NOT NULL)::boolean AS has_override_value,
       coalesce(o.value, 0)::float8 AS override_value, coalesce(o.excused, false)::boolean AS override_excused,
       fb.comment, fb.rubric_scores, fb.updated_at AS feedback_at,
       -- The late penalty applied (UX9-T01s; 0: none) and the grade before it.
       coalesce(fb.late_penalty, 0)::float8 AS late_penalty, coalesce(fb.points_before, 0)::float8 AS points_before
FROM class_members m
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id
LEFT JOIN assignment_submissions x ON x.assessment_id = @assessment_id AND x.member_id = m.id AND x.org_id = m.org_id
LEFT JOIN assignment_extensions e ON e.assessment_id = @assessment_id AND e.member_id = m.id AND e.org_id = m.org_id
LEFT JOIN grades g ON g.assessment_id = @assessment_id AND g.member_id = m.id AND g.org_id = m.org_id
LEFT JOIN grade_overrides o ON o.assessment_id = @assessment_id AND o.member_id = m.id AND o.org_id = m.org_id
LEFT JOIN assignment_feedback fb ON fb.assessment_id = @assessment_id AND fb.member_id = m.id AND fb.org_id = m.org_id
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active'
ORDER BY lower(app_name(acc.display_name, acc.display_name_ar)), m.id
LIMIT 2000;

-- One student's row of the queue (the answer of a grade's write): the same
-- columns as AssignmentGradingQueue.
-- name: AssignmentGradingRow :one
SELECT m.id AS member_id, app_name(acc.display_name, acc.display_name_ar) AS display_name,
       x.id AS submission_id, x.rev, x.text_md, x.updated_at AS submitted_at,
       e.until AS extension_until,
       (g.member_id IS NOT NULL)::boolean AS graded, coalesce(g.value, 0)::float8 AS value, g.updated_at AS graded_at,
       (o.member_id IS NOT NULL)::boolean AS overridden, (o.value IS NOT NULL)::boolean AS has_override_value,
       coalesce(o.value, 0)::float8 AS override_value, coalesce(o.excused, false)::boolean AS override_excused,
       fb.comment, fb.rubric_scores, fb.updated_at AS feedback_at,
       -- The late penalty applied (UX9-T01s; 0: none) and the grade before it.
       coalesce(fb.late_penalty, 0)::float8 AS late_penalty, coalesce(fb.points_before, 0)::float8 AS points_before
FROM class_members m
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id
LEFT JOIN assignment_submissions x ON x.assessment_id = @assessment_id AND x.member_id = m.id AND x.org_id = m.org_id
LEFT JOIN assignment_extensions e ON e.assessment_id = @assessment_id AND e.member_id = m.id AND e.org_id = m.org_id
LEFT JOIN grades g ON g.assessment_id = @assessment_id AND g.member_id = m.id AND g.org_id = m.org_id
LEFT JOIN grade_overrides o ON o.assessment_id = @assessment_id AND o.member_id = m.id AND o.org_id = m.org_id
LEFT JOIN assignment_feedback fb ON fb.assessment_id = @assessment_id AND fb.member_id = m.id AND fb.org_id = m.org_id
WHERE m.id = @member_id AND m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active';

-- The queue's ungraded: active students who submitted, without a value or an override.
-- name: AssignmentUngraded :one
SELECT count(*)::integer FROM class_members m
JOIN assignment_submissions x ON x.assessment_id = @assessment_id AND x.member_id = m.id AND x.org_id = m.org_id
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active'
  AND NOT EXISTS (SELECT 1 FROM grades g WHERE g.assessment_id = @assessment_id AND g.member_id = m.id AND g.org_id = m.org_id)
  AND NOT EXISTS (SELECT 1 FROM grade_overrides o WHERE o.assessment_id = @assessment_id AND o.member_id = m.id AND o.org_id = m.org_id);

-- The latest revision's files of the active students' submissions to the
-- assignment (one member's: member_id set), in order.
-- name: AssignmentLatestFiles :many
SELECT x.member_id, f.id, f.name, f.mime, f.size FROM assignment_submissions x
JOIN class_members m ON m.id = x.member_id AND m.org_id = x.org_id AND m.status = 'active'
JOIN assignment_revisions r ON r.submission_id = x.id AND r.rev = x.rev AND r.org_id = x.org_id
JOIN assignment_revision_files rf ON rf.revision_id = r.id AND rf.org_id = r.org_id
JOIN files f ON f.id = rf.file_id AND f.org_id = rf.org_id
WHERE x.assessment_id = @assessment_id AND x.class_id = @class_id AND x.org_id = @org_id
  AND (sqlc.narg(member_id)::uuid IS NULL OR x.member_id = sqlc.narg(member_id)::uuid)
ORDER BY x.member_id, rf.position
LIMIT 10000;

-- "Montrer la grille" (M5-T05): whether the assignment's students see their
-- rubric's detail once its grades are published. No row when unchanged.
-- name: SetAssignmentShowRubric :execrows
UPDATE assessments SET show_rubric = @show_rubric
WHERE id = @id AND class_id = @class_id AND org_id = @org_id AND show_rubric IS DISTINCT FROM @show_rubric;

-- Stats (UX9-T01s). The class's active students who submitted to, or were
-- extended on, the given assignments of the class: the latest save, the
-- extension, the cell and the override (the stats are computed in Go).
-- Through each table's (assessment_id, member_id) key.
-- name: AssignmentStatsRows :many
SELECT k.assessment_id, k.member_id, x.updated_at AS submitted_at, e.until AS extension_until,
       (g.member_id IS NOT NULL)::boolean AS graded, coalesce(g.value, 0)::float8 AS value,
       (o.member_id IS NOT NULL)::boolean AS overridden, (o.value IS NOT NULL)::boolean AS has_override_value,
       coalesce(o.value, 0)::float8 AS override_value, coalesce(o.excused, false)::boolean AS override_excused
FROM (SELECT sx.assessment_id, sx.member_id FROM assignment_submissions sx WHERE sx.assessment_id = ANY(@ids::uuid[]) AND sx.org_id = @org_id
      UNION
      SELECT se.assessment_id, se.member_id FROM assignment_extensions se WHERE se.assessment_id = ANY(@ids::uuid[]) AND se.org_id = @org_id) k
JOIN class_members m ON m.id = k.member_id AND m.org_id = @org_id AND m.class_id = @class_id AND m.status = 'active'
LEFT JOIN assignment_submissions x ON x.assessment_id = k.assessment_id AND x.member_id = k.member_id AND x.org_id = @org_id
LEFT JOIN assignment_extensions e ON e.assessment_id = k.assessment_id AND e.member_id = k.member_id AND e.org_id = @org_id
LEFT JOIN grades g ON g.assessment_id = k.assessment_id AND g.member_id = k.member_id AND g.org_id = @org_id
LEFT JOIN grade_overrides o ON o.assessment_id = k.assessment_id AND o.member_id = k.member_id AND o.org_id = @org_id
LIMIT 200000;

-- The class's active students.
-- name: AssignmentStudents :one
SELECT count(*)::integer FROM class_members WHERE class_id = @class_id AND org_id = @org_id AND status = 'active';

-- Reminders (UX9-T01s). The student to remind about the assignment (the
-- class, the column and the assignment are locked by the caller): an active
-- member, their account, whether they submitted and their last reminder
-- about it (student_reminders_assignment_idx).
-- name: AssignmentReminderTarget :one
SELECT m.account_id, acc.status AS account_status,
       EXISTS (SELECT 1 FROM assignment_submissions x WHERE x.assessment_id = @assessment_id AND x.member_id = m.id AND x.org_id = m.org_id)::boolean AS submitted,
       (SELECT max(r.sent_at) FROM student_reminders r WHERE r.assessment_id = @assessment_id AND r.member_id = m.id AND r.org_id = m.org_id) AS last_at
FROM class_members m
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id
WHERE m.id = @member_id AND m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active';

-- name: AssignmentReminderInsert :exec
INSERT INTO student_reminders (id, org_id, class_id, member_id, sent_by, sent_at, assessment_id)
VALUES (@id, @org_id, @class_id, @member_id, @sent_by, @sent_at::timestamptz, @assessment_id);

-- The class's late-penalty rule (UX9-T01s): all four set, or all NULL.
-- name: SetClassLatePenalty :one
UPDATE classes SET late_penalty_unit = sqlc.narg(unit), late_penalty_amount = (sqlc.narg(amount)::float8)::numeric(6,2),
  late_penalty_period = sqlc.narg(period), late_penalty_cap = (sqlc.narg(cap)::float8)::numeric(6,2), updated_at = now()
WHERE id = @id AND org_id = @org_id AND owner_id = @owner_id
RETURNING *;

-- The professor's reminder allowance is read under this lock, the one the
-- student profile's reminder takes (internal/students).
-- name: LockProfessorReminders :exec
-- scope-exempt: an advisory lock keyed on the professor's id, reads no table
SELECT pg_advisory_xact_lock(hashtextextended('student_reminders:' || @account_id::text, 0));

-- PDF annotations (UX9-T04s, D11): page-anchored comments on a revision's
-- PDF. The anchor is numeric(5,4) fractions of the page, read as float8.
-- The class is locked by a writer, the submission checked by the caller.

-- A revision of the submission, by number.
-- name: AssignmentRevisionOf :one
SELECT id FROM assignment_revisions WHERE submission_id = @submission_id AND rev = @rev AND org_id = @org_id;

-- A file of the revision, with its type.
-- name: AssignmentRevisionFile :one
SELECT rf.class_id, f.mime FROM assignment_revision_files rf
JOIN files f ON f.id = rf.file_id AND f.org_id = rf.org_id
WHERE rf.revision_id = @revision_id AND rf.file_id = @file_id AND rf.org_id = @org_id;

-- name: CountAssignmentAnnotations :one
SELECT count(*)::int AS n FROM assignment_annotations WHERE revision_id = @revision_id AND org_id = @org_id;

-- The revision's annotations, by file, page and position on the page.
-- name: AssignmentAnnotations :many
SELECT n.id, n.file_id, n.page, n.x::float8 AS x, n.y::float8 AS y, n.w::float8 AS w, n.h::float8 AS h, n.body, n.created_at, n.updated_at
FROM assignment_annotations n
JOIN assignment_revision_files rf ON rf.revision_id = n.revision_id AND rf.file_id = n.file_id AND rf.org_id = n.org_id
WHERE n.revision_id = @revision_id AND n.org_id = @org_id
ORDER BY rf.position, n.page, n.y, n.x, n.created_at, n.id
LIMIT 500;

-- name: CreateAssignmentAnnotation :one
INSERT INTO assignment_annotations (id, org_id, class_id, revision_id, file_id, page, x, y, w, h, body, author_id)
VALUES (@id, @org_id, @class_id, @revision_id, @file_id, @page,
        (@x::float8)::numeric(5,4), (@y::float8)::numeric(5,4), (@w::float8)::numeric(5,4), (@h::float8)::numeric(5,4), @body, @author_id)
RETURNING id, file_id, page, x::float8 AS x, y::float8 AS y, w::float8 AS w, h::float8 AS h, body, created_at, updated_at;

-- An annotation of the submission, locked, with its revision's number.
-- name: LockAssignmentAnnotation :one
SELECT n.id, n.file_id, n.page, n.x::float8 AS x, n.y::float8 AS y, n.w::float8 AS w, n.h::float8 AS h, n.body, n.created_at, n.updated_at, r.rev
FROM assignment_annotations n
JOIN assignment_revisions r ON r.id = n.revision_id AND r.org_id = n.org_id
WHERE n.id = @id AND r.submission_id = @submission_id AND n.org_id = @org_id
FOR UPDATE OF n;

-- name: UpdateAssignmentAnnotation :one
UPDATE assignment_annotations SET page = @page, x = (@x::float8)::numeric(5,4), y = (@y::float8)::numeric(5,4),
  w = (@w::float8)::numeric(5,4), h = (@h::float8)::numeric(5,4), body = @body, updated_at = now()
WHERE id = @id AND org_id = @org_id
RETURNING id, file_id, page, x::float8 AS x, y::float8 AS y, w::float8 AS w, h::float8 AS h, body, created_at, updated_at;

-- name: DeleteAssignmentAnnotation :execrows
DELETE FROM assignment_annotations WHERE id = @id AND org_id = @org_id;

-- The student's submission to an open assignment of the class, its latest
-- revision and whether the assignment's grades are published (the
-- annotations are read only then).
-- name: MyAnnotatedSubmission :one
SELECT x.id, x.rev, (a.grades_published_at IS NOT NULL)::boolean AS published
FROM assessments a
JOIN assignments g ON g.assessment_id = a.id AND g.org_id = a.org_id AND g.state = 'open'
JOIN class_members m ON m.class_id = a.class_id AND m.org_id = a.org_id AND m.account_id = @account_id AND m.status = 'active'
JOIN assignment_submissions x ON x.assessment_id = a.id AND x.member_id = m.id AND x.org_id = a.org_id
WHERE a.id = @assessment_id AND a.class_id = @class_id AND a.org_id = @org_id;
