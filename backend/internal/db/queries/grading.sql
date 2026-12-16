-- Grade categories and the class grading rules (M3-T04). Every query names
-- org_id; the class is checked as the actor's own before (classes.Owned).

-- name: ListGradeCategories :many
SELECT id, name, weight::float8 AS weight, position, drop_lowest, updated_at
FROM grade_categories
WHERE class_id = @class_id AND org_id = @org_id
ORDER BY position, id
LIMIT 50;

-- name: CountGradeCategories :one
SELECT count(*)::integer FROM grade_categories WHERE class_id = @class_id AND org_id = @org_id;

-- name: GradeCategoryIDs :many
SELECT id FROM grade_categories WHERE class_id = @class_id AND org_id = @org_id ORDER BY position, id;

-- Another category of the class with this name, whatever the case.
-- name: GradeCategoryNameTaken :one
SELECT EXISTS (
  SELECT 1 FROM grade_categories
  WHERE class_id = @class_id AND org_id = @org_id AND lower(name) = lower(@name::text) AND id <> @except_id);

-- name: CreateGradeCategory :exec
INSERT INTO grade_categories (id, org_id, class_id, name, weight, position, drop_lowest)
VALUES (@id, @org_id, @class_id, @name, (@weight::float8)::numeric(6,2), @position, @drop_lowest);

-- The columns of a category (a rattrapage has none: it follows its exam).
-- name: CountCategoryColumns :one
SELECT count(*)::integer FROM assessments WHERE category_id = @category_id AND class_id = @class_id AND org_id = @org_id;

-- name: UpdateGradeCategory :execrows
UPDATE grade_categories SET name = @name, weight = (@weight::float8)::numeric(6,2), drop_lowest = @drop_lowest, updated_at = now()
WHERE id = @id AND class_id = @class_id AND org_id = @org_id
  AND (name <> @name OR weight <> (@weight::float8)::numeric(6,2) OR drop_lowest <> @drop_lowest);

-- name: GetGradeCategoryForUpdate :one
SELECT id, name, weight::float8 AS weight, position, drop_lowest FROM grade_categories
WHERE id = @id AND class_id = @class_id AND org_id = @org_id FOR UPDATE;

-- name: ReorderGradeCategories :execrows
UPDATE grade_categories g SET position = o.ord - 1, updated_at = now()
FROM unnest(@ids::uuid[]) WITH ORDINALITY AS o (id, ord)
WHERE g.id = o.id AND g.class_id = @class_id AND g.org_id = @org_id AND g.position <> o.ord - 1;

-- name: DeleteGradeCategory :execrows
DELETE FROM grade_categories WHERE id = @id AND class_id = @class_id AND org_id = @org_id;

-- name: CloseGradeCategoryGap :exec
UPDATE grade_categories SET position = position - 1
WHERE class_id = @class_id AND org_id = @org_id AND position > @position;

-- The class's grading rules (M3-T04): the owner's class.
-- name: SetClassGrading :one
UPDATE classes SET grade_release = @grade_release, grading_config = @grading_config, updated_at = now()
WHERE id = @id AND org_id = @org_id AND owner_id = @owner_id
RETURNING *;

-- The gradebook (M3-T13): a class's columns, students and cells, each in one
-- query whatever their numbers (docs/specs/gradebook.md). The class is
-- checked as the actor's own before (classes.Owned).

-- The columns: the published quizzes and the manual columns, by creation
-- (the engine orders them by category). 200 quizzes at most per class.
-- A lab's column (M4-T07) takes its date from the lab (LoadBook, labDue):
-- the lab's state, kind, due date and close, and a live lab's session's
-- status and end. written_exam: the column is a written exam (WE-T01).
-- presentation: presentations feed the column (PR-T05).
-- name: GradebookColumns :many
SELECT a.id, a.kind, a.title, a.category_id, a.max_points::float8 AS max_points, a.state, a.opens_at, a.closes_at,
       a.scoring_policy, a.score_rounding::float8 AS score_rounding, a.created_at, a.replaces_assessment_id, a.grades_published_at,
       a.grades_final_at, a.excluded_from_average, a.lab_id, l.state AS lab_state, l.kind AS lab_kind, l.closes_at AS lab_closes_at, l.closed_at AS lab_closed_at,
       s.status AS session_status, s.ends_at AS session_ends_at,
       EXISTS (SELECT 1 FROM written_exams w WHERE w.assessment_id = a.id AND w.org_id = a.org_id) AS written_exam,
       EXISTS (SELECT 1 FROM presentations p WHERE p.assessment_id = a.id AND p.org_id = a.org_id) AS presentation
FROM assessments a
LEFT JOIN labs l ON l.id = a.lab_id AND l.org_id = a.org_id
LEFT JOIN attendance_sessions s ON s.id = l.session_id AND s.org_id = l.org_id
WHERE a.class_id = @class_id AND a.org_id = @org_id AND (a.kind = 'manual' OR a.state <> 'draft')
ORDER BY a.created_at, a.id
LIMIT 500;

-- The class's active students, by name, each with their groups (the grid's
-- group filter, M3-T14).
-- name: GradebookStudents :many
SELECT m.id, app_name(acc.display_name, acc.display_name_ar) AS display_name,
       coalesce((SELECT array_agg(g.group_id ORDER BY g.group_id) FROM member_groups g
                 WHERE g.member_id = m.id AND g.org_id = m.org_id), '{}')::uuid[] AS group_ids
FROM class_members m
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active'
ORDER BY lower(app_name(acc.display_name, acc.display_name_ar)), m.id
LIMIT 2000;

-- One row per student and published quiz with an attempt: the scored
-- attempts in order (points earned, and each attempt's own total), and
-- whether one is still in progress or waits for its score. Through the
-- class's quizzes, so the attempts' own index serves it.
-- name: GradebookAttempts :many
SELECT t.member_id, t.assessment_id,
       coalesce(array_agg(coalesce(t.score, 0)::float8 ORDER BY t.attempt_no) FILTER (WHERE t.state = 'scored'), '{}')::float8[] AS scores,
       coalesce(array_agg(p.total ORDER BY t.attempt_no) FILTER (WHERE t.state = 'scored'), '{}')::float8[] AS totals,
       coalesce(bool_or(t.state <> 'scored'), false)::boolean AS unfinished,
       -- Submitted, waiting for the professor's grade of an essay or code answer (M5-T01b).
       coalesce(bool_or(t.state = 'grading'), false)::boolean AS grading
FROM assessments a
JOIN attempts t ON t.assessment_id = a.id AND t.org_id = a.org_id
JOIN class_members m ON m.id = t.member_id AND m.org_id = t.org_id AND m.status = 'active'
LEFT JOIN LATERAL (
  SELECT coalesce(sum(q.points), 0)::float8 AS total FROM attempt_questions q
  WHERE q.attempt_id = t.id AND q.org_id = t.org_id AND t.state = 'scored') p ON true
WHERE a.class_id = @class_id AND a.org_id = @org_id AND a.kind = 'quiz' AND a.state <> 'draft'
GROUP BY t.member_id, t.assessment_id;

-- The students' extra time on the class's quizzes.
-- name: GradebookExtensions :many
SELECT e.assessment_id, e.member_id, e.extension_s
FROM assessments a
JOIN assessment_extensions e ON e.assessment_id = a.id AND e.org_id = a.org_id
WHERE a.class_id = @class_id AND a.org_id = @org_id AND a.kind = 'quiz' AND a.state <> 'draft';

-- The manual columns' cells, in each column's points. One row per column and
-- member at most (the key).
-- name: GradebookGrades :many
SELECT assessment_id, member_id, value::float8 AS value
FROM grades
WHERE class_id = @class_id AND org_id = @org_id;

-- The presentation columns' sources (PR-T05): one row per presentation
-- that feeds a column and student assigned to it, with the presentation's
-- status, its categories (how many, and the sum of their maximums) and the
-- student's marks (how many, and their sum). 200 presentations of 20
-- students at most per class.
-- name: GradebookPresentationMarks :many
SELECT p.assessment_id::uuid AS assessment_id, p.id AS presentation_id, p.status, pa.member_id,
       coalesce(c.n, 0)::integer AS categories, coalesce(c.max_total, 0)::float8 AS max_total,
       count(pm.value)::integer AS marked, coalesce(sum(pm.value), 0)::float8 AS total
FROM presentations p
JOIN presentation_assignees pa ON pa.presentation_id = p.id AND pa.org_id = p.org_id
LEFT JOIN LATERAL (
  SELECT count(*) AS n, sum(pc.max_points) AS max_total FROM presentation_categories pc
  WHERE pc.presentation_id = p.id AND pc.org_id = p.org_id) c ON true
LEFT JOIN presentation_marks pm ON pm.presentation_id = p.id AND pm.member_id = pa.member_id AND pm.org_id = p.org_id
WHERE p.class_id = @class_id AND p.org_id = @org_id AND p.assessment_id IS NOT NULL
GROUP BY p.assessment_id, p.id, p.status, pa.member_id, c.n, c.max_total;

-- The overridden cells: a value (0 here for an excusal, which has none) or
-- an excusal, with its reason.
-- name: GradebookOverrides :many
SELECT assessment_id, member_id, coalesce(value, 0)::float8 AS value, excused, reason
FROM grade_overrides
WHERE class_id = @class_id AND org_id = @org_id;

-- The gradebook's writes (M3-T14): manual columns, their cells, and the
-- overrides of any cell. The class is locked as the actor's own before
-- (classes.Locked).

-- name: CountManualColumns :one
SELECT count(*)::integer FROM assessments WHERE class_id = @class_id AND org_id = @org_id AND kind = 'manual';

-- A manual column: no window and no questions; it stays in the stored state
-- 'draft' (the gradebook lists manual columns whatever their state).
-- closes_at is the date from which its empty cells count as 0.
-- name: CreateManualColumn :exec
INSERT INTO assessments (id, org_id, class_id, kind, title, category_id, max_points, closes_at, replaces_assessment_id)
VALUES (@id, @org_id, @class_id, 'manual', @title, sqlc.narg(category_id), (@max_points::float8)::numeric(7,2), sqlc.narg(closes_at),
        sqlc.narg(replaces_assessment_id));

-- Whether a column has its rattrapage (M3-T15): one at most, and the column
-- is not deleted before it.
-- name: ColumnHasRattrapage :one
SELECT EXISTS (SELECT 1 FROM assessments WHERE replaces_assessment_id = @assessment_id AND class_id = @class_id AND org_id = @org_id);

-- A column of the gradebook (a manual column, or a published quiz), locked.
-- presentation: presentations feed it (PR-T05).
-- name: LockGradebookColumn :one
SELECT a.id, a.kind, a.title, a.category_id, a.max_points::float8 AS max_points, a.state, a.closes_at, a.replaces_assessment_id, a.lab_id,
       a.excluded_from_average,
       EXISTS (SELECT 1 FROM presentations p WHERE p.assessment_id = a.id AND p.org_id = a.org_id) AS presentation
FROM assessments a
WHERE a.id = @id AND a.class_id = @class_id AND a.org_id = @org_id AND (a.kind = 'manual' OR a.state <> 'draft')
FOR UPDATE OF a;

-- name: UpdateManualColumn :exec
UPDATE assessments SET title = @title, category_id = sqlc.narg(category_id), max_points = (@max_points::float8)::numeric(7,2),
  closes_at = sqlc.narg(closes_at), updated_at = now()
WHERE id = @id AND class_id = @class_id AND org_id = @org_id AND kind = 'manual';

-- Its grades and overrides go with it (ON DELETE CASCADE).
-- name: DeleteManualColumn :execrows
DELETE FROM assessments WHERE id = @id AND class_id = @class_id AND org_id = @org_id AND kind = 'manual';

-- The highest entry of a column among the class's active students, grades
-- and overrides' values (0 without any): its points cannot go under it. A
-- removed member's entry is not listed and cannot be changed: it does not
-- hold the column (the engine never reads it).
-- name: MaxColumnEntry :one
SELECT greatest(
  coalesce((SELECT max(g.value) FROM grades g
            JOIN class_members m ON m.id = g.member_id AND m.org_id = g.org_id AND m.status = 'active'
            WHERE g.assessment_id = @assessment_id AND g.org_id = @org_id), 0),
  coalesce((SELECT max(o.value) FROM grade_overrides o
            JOIN class_members m ON m.id = o.member_id AND m.org_id = o.org_id AND m.status = 'active'
            WHERE o.assessment_id = @assessment_id AND o.org_id = @org_id), 0),
  -- An assignment's grade before its late penalty (UX9-T01s); a rubric's is computed again.
  coalesce((SELECT max(fb.points_before) FROM assignment_feedback fb
            JOIN class_members m ON m.id = fb.member_id AND m.org_id = fb.org_id AND m.status = 'active'
            WHERE fb.assessment_id = @assessment_id AND fb.org_id = @org_id AND fb.rubric_scores IS NULL), 0))::float8 AS value;

-- Writes a manual cell; no row when the value is the one stored.
-- name: UpsertGrade :execrows
INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by)
VALUES (@assessment_id, @member_id, @org_id, @class_id, (@value::float8)::numeric(7,3), @updated_by)
ON CONFLICT (assessment_id, member_id) DO UPDATE SET value = excluded.value, updated_by = excluded.updated_by, updated_at = now()
WHERE grades.value IS DISTINCT FROM excluded.value;

-- name: DeleteGrade :execrows
DELETE FROM grades WHERE assessment_id = @assessment_id AND member_id = @member_id AND org_id = @org_id;

-- Writes a cell's override; no row when nothing of it changes.
-- name: UpsertGradeOverride :execrows
INSERT INTO grade_overrides (assessment_id, member_id, org_id, class_id, value, excused, reason, updated_by)
VALUES (@assessment_id, @member_id, @org_id, @class_id, (sqlc.narg(value)::float8)::numeric(7,3), @excused, @reason, @updated_by)
ON CONFLICT (assessment_id, member_id) DO UPDATE SET value = excluded.value, excused = excluded.excused, reason = excluded.reason,
  updated_by = excluded.updated_by, updated_at = now()
WHERE (grade_overrides.value, grade_overrides.excused, grade_overrides.reason) IS DISTINCT FROM (excluded.value, excluded.excused, excluded.reason);

-- name: DeleteGradeOverride :execrows
DELETE FROM grade_overrides WHERE assessment_id = @assessment_id AND member_id = @member_id AND org_id = @org_id;

-- Publishing (M3-T16). The class is locked as the actor's own before, or
-- read in its org's scope by the automatic release.

-- Publishes the given columns of the class's gradebook that are not
-- published yet (a manual column, or a quiz out of draft): the ones it did.
-- name: PublishGrades :many
UPDATE assessments SET grades_published_at = @now, grades_withheld = false, grades_auto_at = NULL
WHERE id = ANY(@ids::uuid[]) AND class_id = @class_id AND org_id = @org_id AND grades_published_at IS NULL
  AND (kind = 'manual' OR state <> 'draft')
RETURNING id;

-- Withdraws the publication of the given columns (owner, 2026-11-12): drafts
-- again, held back from the automatic release. The ones it withdrew.
-- name: UnpublishGrades :many
UPDATE assessments SET grades_published_at = NULL, grades_withheld = true, grades_auto_at = NULL
WHERE id = ANY(@ids::uuid[]) AND class_id = @class_id AND org_id = @org_id AND grades_published_at IS NOT NULL
RETURNING id;

-- Final grades (GF-T01), apart from their publication. Marks the given
-- columns of the class's gradebook final (counted in its averages and its
-- final) where they are not yet: the ones it did.
-- name: FinalizeGrades :many
UPDATE assessments SET grades_final_at = @now
WHERE id = ANY(@ids::uuid[]) AND class_id = @class_id AND org_id = @org_id AND grades_final_at IS NULL
  AND (kind = 'manual' OR state <> 'draft')
RETURNING id;

-- Takes the given columns back to provisional (counted in nothing): the
-- ones it did.
-- name: UnfinalizeGrades :many
UPDATE assessments SET grades_final_at = NULL
WHERE id = ANY(@ids::uuid[]) AND class_id = @class_id AND org_id = @org_id AND grades_final_at IS NOT NULL
RETURNING id;

-- The gradebook's columns not final yet.
-- name: ProvisionalColumnIDs :many
SELECT id FROM assessments
WHERE class_id = @class_id AND org_id = @org_id AND grades_final_at IS NULL AND (kind = 'manual' OR state <> 'draft')
ORDER BY created_at, id
LIMIT 600;

-- The gradebook's columns not published yet.
-- name: UnpublishedColumnIDs :many
SELECT id FROM assessments
WHERE class_id = @class_id AND org_id = @org_id AND grades_published_at IS NULL AND (kind = 'manual' OR state <> 'draft')
ORDER BY created_at, id
LIMIT 600;

-- How many of the given ids are columns of the class's gradebook.
-- name: CountGradebookColumns :one
SELECT count(*)::integer FROM assessments
WHERE id = ANY(@ids::uuid[]) AND class_id = @class_id AND org_id = @org_id AND (kind = 'manual' OR state <> 'draft');

-- name: InsertGradePublication :exec
INSERT INTO grade_publications (id, org_id, class_id, assessment_ids, published_by, students, emails)
VALUES (@id, @org_id, @class_id, @assessment_ids, sqlc.narg(published_by), @students, @emails);

-- The accounts of the given active members of the class: who a publication
-- tells, with the address and the language of their email.
-- name: PublicationRecipients :many
SELECT m.id AS member_id, acc.id AS account_id, acc.email, acc.locale
FROM class_members m
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id AND acc.status = 'active'
WHERE m.id = ANY(@member_ids::uuid[]) AND m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active'
ORDER BY acc.id
LIMIT 2000;

-- Whether the org sends the grade email, and the class's teacher by name.
-- name: PublicationContext :one
-- scope-exempt: the class is filtered by org_id; the org is the class's, and the owner is a professor (a global account).
SELECT o.grade_email_enabled, acc.display_name AS professor, acc.display_name_ar AS professor_ar
FROM classes c
JOIN orgs o ON o.id = c.org_id
JOIN accounts acc ON acc.id = c.owner_id
WHERE c.id = @class_id AND c.org_id = @org_id;

-- The automatic release (sweeper): the classes with a quiz to release.
-- name: DueGradePublications :many
-- scope-exempt: the sweeper's lookup across orgs (a definer returning ids only).
SELECT d.org_id::uuid AS org_id, d.class_id::uuid AS class_id
FROM app_due_grade_publications(@now::timestamptz, @lim::integer) AS d (org_id, class_id);

-- A class in auto mode, for the automatic release, locked: its row as the
-- sweeper's org scope reads it (no owner here).
-- name: AutoReleaseClass :one
SELECT * FROM classes WHERE id = @id AND org_id = @org_id AND grade_release = 'auto' AND archived_at IS NULL FOR UPDATE;

-- Its quizzes to release: closed, every extension over, every attempt
-- scored, not published, and not withdrawn by the professor.
-- name: AutoReleaseQuizIDs :many
SELECT a.id FROM assessments a
WHERE a.class_id = @class_id AND a.org_id = @org_id AND a.kind = 'quiz' AND a.state <> 'draft' AND a.grades_published_at IS NULL
  AND NOT a.grades_withheld
  AND (a.state = 'closed' OR a.closes_at <= @now::timestamptz)
  AND NOT EXISTS (SELECT 1 FROM attempts t WHERE t.assessment_id = a.id AND t.org_id = a.org_id AND t.state <> 'scored')
  -- A student with extra time may still start until the close plus their
  -- extension (a quiz closed by hand takes no new start).
  AND NOT EXISTS (SELECT 1 FROM assessment_extensions e WHERE e.assessment_id = a.id AND e.org_id = a.org_id AND a.state <> 'closed'
                  AND a.closes_at + e.extension_s * interval '1 second' > @now::timestamptz)
ORDER BY a.created_at, a.id
LIMIT 600;

-- Gradebook rules (UX11-T01s). Leaves a column of the class's gradebook
-- out of the averages, or brings it back; no row when it is so already.
-- name: SetColumnExcluded :execrows
UPDATE assessments SET excluded_from_average = @excluded, updated_at = now()
WHERE id = @id AND class_id = @class_id AND org_id = @org_id AND (kind = 'manual' OR state <> 'draft')
  AND excluded_from_average IS DISTINCT FROM @excluded;

-- Arms the automatic release's check of a draft manual column (not a
-- rattrapage, not withdrawn) at @at. The caller checked the class is in
-- auto mode.
-- name: ArmAutoRelease :exec
UPDATE assessments SET grades_auto_at = @at
WHERE id = @id AND org_id = @org_id AND kind = 'manual' AND replaces_assessment_id IS NULL
  AND grades_published_at IS NULL AND NOT grades_withheld;

-- Arms every such column of a class switched to auto mode (100 manual
-- columns at most per class).
-- name: ArmClassAutoRelease :exec
UPDATE assessments SET grades_auto_at = @at
WHERE class_id = @class_id AND org_id = @org_id AND kind = 'manual' AND replaces_assessment_id IS NULL
  AND grades_published_at IS NULL AND NOT grades_withheld;

-- Disarms a class switched to manual mode.
-- name: DisarmClassAutoRelease :exec
UPDATE assessments SET grades_auto_at = NULL
WHERE class_id = @class_id AND org_id = @org_id AND grades_auto_at IS NOT NULL;

-- The class's armed columns due at @now, for the automatic release (the
-- class row is locked first).
-- name: ArmedColumnIDs :many
SELECT a.id FROM assessments a
WHERE a.class_id = @class_id AND a.org_id = @org_id AND a.kind = 'manual' AND a.grades_auto_at <= @now::timestamptz
  AND a.grades_published_at IS NULL AND NOT a.grades_withheld
ORDER BY a.created_at, a.id
LIMIT 600;

-- After its check: the column's next check (its date to come), or none.
-- name: SetGradesAutoAt :exec
UPDATE assessments SET grades_auto_at = sqlc.narg(at)
WHERE id = @id AND org_id = @org_id;

-- The student's grades (M3-T17): the class of an active member, with their
-- member id. Anyone else gets no row.
-- name: MyGradesClass :one
SELECT sqlc.embed(c), m.id AS member_id
FROM class_members m
JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.account_id = @account_id AND m.status = 'active';

-- The professor's page for one student (M3-T17): the member of the class,
-- whatever their status.
-- name: GradesMember :one
SELECT m.id, m.status FROM class_members m
WHERE m.id = @member_id AND m.class_id = @class_id AND m.org_id = @org_id;

-- The member's attempts at the class's quizzes, by quiz then number: the
-- times, the score in points (0 until scored) over the attempt's own total,
-- and the device log. 10 attempts at most per quiz, 200 quizzes.
-- name: MemberQuizAttempts :many
SELECT t.id, t.assessment_id, a.title, t.attempt_no, t.state, t.started_at, t.submitted_at, coalesce(t.score, 0)::float8 AS score,
       (SELECT coalesce(sum(q.points), 0) FROM attempt_questions q WHERE q.attempt_id = t.id AND q.org_id = t.org_id)::float8 AS total,
       t.device_log
FROM attempts t
JOIN assessments a ON a.id = t.assessment_id AND a.org_id = t.org_id AND a.kind = 'quiz'
WHERE t.member_id = @member_id AND t.class_id = @class_id AND t.org_id = @org_id
ORDER BY a.opens_at, a.id, t.attempt_no
LIMIT 2000;

-- The gradebook export (M3-T22): the active members' confirmed institutional IDs.
-- name: GradebookStudentIDs :many
SELECT m.id AS member_id, p.institutional_id
FROM class_members m
JOIN student_profiles p ON p.account_id = m.account_id AND p.org_id = m.org_id
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active' AND p.institutional_id IS NOT NULL
  -- Confirmed only: a student may type any number, unconfirmed (M3-T22 review).
  AND p.institutional_id_confirmed_at IS NOT NULL;

-- The export's second name column (docs/plans/NAMES.md decision 7): the
-- version the export's language does not show (app_alt_name in the
-- export's app.locale), for the students who have an Arabic name.
-- name: GradebookAltNames :many
SELECT m.id AS member_id, coalesce(app_alt_name(acc.display_name, acc.display_name_ar), '')::text AS alt_name
FROM class_members m
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active' AND acc.display_name_ar IS NOT NULL;

-- Assignments (M5-T02a): whether a manual column is an assignment's, and
-- whether students submitted to it.
-- name: IsAssignment :one
SELECT EXISTS (SELECT 1 FROM assignments WHERE assessment_id = @assessment_id AND org_id = @org_id)::boolean;

-- name: AssignmentHasSubmissions :one
SELECT EXISTS (SELECT 1 FROM assignment_submissions WHERE assessment_id = @assessment_id AND org_id = @org_id)::boolean;

-- An assignment's row, locked (M5-T02a): a change of its column waits for
-- the student saves in flight (they share it); no row for another column.
-- name: LockAssignmentOfColumn :one
SELECT state FROM assignments WHERE assessment_id = @assessment_id AND org_id = @org_id FOR UPDATE;

-- The cells of assignments' columns whose student submitted (M5-T02b): an
-- empty one waits for its grade (pending), it is not missing.
-- name: GradebookSubmissions :many
-- Through the class's columns (their index, then the submissions' unique one).
SELECT x.assessment_id, x.member_id FROM assignment_submissions x
JOIN assessments a ON a.id = x.assessment_id AND a.org_id = x.org_id
WHERE a.class_id = @class_id AND a.org_id = @org_id;

-- The students' extensions of the class's assignments (M5-T02c): until
-- then an empty cell is not missing.
-- name: GradebookAssignmentExtensions :many
SELECT assessment_id, member_id, until FROM assignment_extensions
WHERE class_id = @class_id AND org_id = @org_id;

-- The student's feedback on the class's published assignments (M5-T05):
-- the overall comment and the rubric's scores beside each of their cells,
-- with the assignment's snapshot only where its students are shown the
-- rubric (show_rubric). A draft column gives nothing.
-- name: MyAssignmentFeedback :many
SELECT f.assessment_id, f.comment, a.show_rubric,
       -- The late penalty applied to the grade (UX9-T01s; 0: none).
       coalesce(f.late_penalty, 0)::float8 AS late_penalty,
       (CASE WHEN a.show_rubric THEN f.rubric_scores END)::jsonb AS rubric_scores,
       (CASE WHEN a.show_rubric THEN s.rubric END)::jsonb AS rubric
FROM assignment_feedback f
JOIN assessments a ON a.id = f.assessment_id AND a.org_id = f.org_id
JOIN assignments s ON s.assessment_id = f.assessment_id AND s.org_id = f.org_id
WHERE f.member_id = @member_id AND f.class_id = @class_id AND f.org_id = @org_id
  AND a.class_id = @class_id AND a.grades_published_at IS NOT NULL;
