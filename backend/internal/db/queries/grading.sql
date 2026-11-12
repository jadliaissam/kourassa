-- Grade categories and the class grading rules (M3-T04). Every query names
-- org_id; the class is checked as the actor's own before (classes.Owned).

-- name: ListGradeCategories :many
SELECT id, name, weight::float8 AS weight, position, updated_at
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
INSERT INTO grade_categories (id, org_id, class_id, name, weight, position)
VALUES (@id, @org_id, @class_id, @name, (@weight::float8)::numeric(6,2), @position);

-- name: UpdateGradeCategory :execrows
UPDATE grade_categories SET name = @name, weight = (@weight::float8)::numeric(6,2), updated_at = now()
WHERE id = @id AND class_id = @class_id AND org_id = @org_id
  AND (name <> @name OR weight <> (@weight::float8)::numeric(6,2));

-- name: GetGradeCategoryForUpdate :one
SELECT id, name, weight::float8 AS weight, position FROM grade_categories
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
-- name: GradebookColumns :many
SELECT a.id, a.kind, a.title, a.category_id, a.max_points::float8 AS max_points, a.state, a.opens_at, a.closes_at,
       a.scoring_policy, a.score_rounding::float8 AS score_rounding, a.created_at, a.replaces_assessment_id
FROM assessments a
WHERE a.class_id = @class_id AND a.org_id = @org_id AND (a.kind = 'manual' OR a.state <> 'draft')
ORDER BY a.created_at, a.id
LIMIT 500;

-- The class's active students, by name, each with their groups (the grid's
-- group filter, M3-T14).
-- name: GradebookStudents :many
SELECT m.id, acc.display_name,
       coalesce((SELECT array_agg(g.group_id ORDER BY g.group_id) FROM member_groups g
                 WHERE g.member_id = m.id AND g.org_id = m.org_id), '{}')::uuid[] AS group_ids
FROM class_members m
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active'
ORDER BY lower(acc.display_name), m.id
LIMIT 2000;

-- One row per student and published quiz with an attempt: the scored
-- attempts in order (points earned, and each attempt's own total), and
-- whether one is still in progress or waits for its score. Through the
-- class's quizzes, so the attempts' own index serves it.
-- name: GradebookAttempts :many
SELECT t.member_id, t.assessment_id,
       coalesce(array_agg(coalesce(t.score, 0)::float8 ORDER BY t.attempt_no) FILTER (WHERE t.state = 'scored'), '{}')::float8[] AS scores,
       coalesce(array_agg(p.total ORDER BY t.attempt_no) FILTER (WHERE t.state = 'scored'), '{}')::float8[] AS totals,
       coalesce(bool_or(t.state <> 'scored'), false)::boolean AS unfinished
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
-- name: LockGradebookColumn :one
SELECT id, kind, title, category_id, max_points::float8 AS max_points, state, closes_at, replaces_assessment_id
FROM assessments
WHERE id = @id AND class_id = @class_id AND org_id = @org_id AND (kind = 'manual' OR state <> 'draft')
FOR UPDATE;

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
            WHERE o.assessment_id = @assessment_id AND o.org_id = @org_id), 0))::float8 AS value;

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
