-- Rubrics (M5-T03a): professor-owned; every query names owner_id.

-- Serializes one professor's rubric creations (the count below holds).
-- name: LockRubricCreate :exec
SELECT pg_advisory_xact_lock(hashtextextended(@lock_key::text, 0));

-- name: CountRubrics :one
SELECT count(*)::integer FROM rubrics WHERE owner_id = @owner_id;

-- name: CreateRubric :one
INSERT INTO rubrics (id, owner_id, title, description, criteria)
VALUES (@id, @owner_id, @title, @description, @criteria)
RETURNING *;

-- name: GetRubric :one
SELECT * FROM rubrics WHERE id = @id AND owner_id = @owner_id;

-- name: GetRubricForUpdate :one
SELECT * FROM rubrics WHERE id = @id AND owner_id = @owner_id FOR NO KEY UPDATE;

-- The whole library (at most 200), most recently updated first.
-- name: ListRubrics :many
SELECT * FROM rubrics WHERE owner_id = @owner_id
ORDER BY updated_at DESC, id DESC;

-- name: UpdateRubric :one
UPDATE rubrics SET title = @title, description = @description, criteria = @criteria, rev = rev + 1, updated_at = now()
WHERE id = @id AND owner_id = @owner_id
RETURNING *;

-- name: DeleteRubric :execrows
DELETE FROM rubrics WHERE id = @id AND owner_id = @owner_id;

-- Where the library's rubrics are attached (UX12-T05s): snapshots whose
-- source_id names one of the owner's rubrics. Each query returns at most
-- three uses per rubric (the latest attached) with the rubric's count, in
-- one statement for the whole library (the list). Assignments: the owner's
-- classes of the active org (org RLS); questions: the owner's banks.
-- Partial indexes on (org_id | owner_id, rubric->>'source_id'), 00165.
-- name: RubricAssignmentUses :many
SELECT x.rubric_id, x.id, x.title, x.class_id, x.class_title, x.uses::integer AS uses FROM (
  SELECT r.id AS rubric_id, s.assessment_id AS id, a.title, c.id AS class_id, c.title AS class_title,
         count(*) OVER (PARTITION BY r.id) AS uses,
         row_number() OVER (PARTITION BY r.id ORDER BY (s.rubric->>'attached_at')::timestamptz DESC, s.assessment_id) AS n
  FROM rubrics r
  JOIN assignments s ON s.org_id = @org_id AND s.rubric IS NOT NULL AND (s.rubric->>'source_id') = r.id::text
  JOIN assessments a ON a.id = s.assessment_id AND a.org_id = s.org_id
  JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id AND c.owner_id = @owner_id
  WHERE r.owner_id = @owner_id
) x WHERE x.n <= 3
ORDER BY x.rubric_id, x.n;

-- name: RubricQuestionUses :many
SELECT x.rubric_id, x.id, x.prompt, x.course_id, x.course_title, x.uses::integer AS uses FROM (
  SELECT r.id AS rubric_id, q.id, left(q.prompt_md, 300)::text AS prompt, c.id AS course_id, c.title AS course_title,
         count(*) OVER (PARTITION BY r.id) AS uses,
         row_number() OVER (PARTITION BY r.id ORDER BY (q.rubric->>'attached_at')::timestamptz DESC, q.id) AS n
  FROM rubrics r
  JOIN questions q ON q.owner_id = @owner_id AND q.rubric IS NOT NULL AND (q.rubric->>'source_id') = r.id::text
  JOIN courses c ON c.id = q.course_id AND c.owner_id = @owner_id
  WHERE r.owner_id = @owner_id
) x WHERE x.n <= 3
ORDER BY x.rubric_id, x.n;

-- Every use of one rubric (at most 200 of each kind): whether the snapshot
-- holds the library rubric's content now (same) and whether the item is
-- graded (its rubric then kept).
-- name: RubricAssignmentUsesOf :many
SELECT s.assessment_id AS id, a.title, c.id AS class_id, c.title AS class_title, (c.archived_at IS NOT NULL)::boolean AS archived,
       (s.rubric->>'attached_at')::timestamptz AS attached_at,
       (s.rubric->>'title' = r.title AND s.rubric->>'description' = r.description AND s.rubric->'criteria' = r.criteria)::boolean AS same,
       (EXISTS (SELECT 1 FROM grades g WHERE g.assessment_id = s.assessment_id AND g.org_id = s.org_id)
     OR EXISTS (SELECT 1 FROM grade_overrides o WHERE o.assessment_id = s.assessment_id AND o.org_id = s.org_id))::boolean AS graded
FROM rubrics r
JOIN assignments s ON s.org_id = @org_id AND s.rubric IS NOT NULL AND (s.rubric->>'source_id') = r.id::text
JOIN assessments a ON a.id = s.assessment_id AND a.org_id = s.org_id
JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id AND c.owner_id = @owner_id
WHERE r.id = @rubric_id AND r.owner_id = @owner_id
ORDER BY (s.rubric->>'attached_at')::timestamptz DESC, s.assessment_id
LIMIT 200;

-- name: RubricQuestionUsesOf :many
SELECT q.id, left(q.prompt_md, 300)::text AS prompt, c.id AS course_id, c.title AS course_title, (q.retired_at IS NOT NULL)::boolean AS retired,
       (q.rubric->>'attached_at')::timestamptz AS attached_at,
       (q.rubric->>'title' = r.title AND q.rubric->>'description' = r.description AND q.rubric->'criteria' = r.criteria)::boolean AS same,
       app_question_graded(q.id, @owner_id)::boolean AS graded
FROM rubrics r
JOIN questions q ON q.owner_id = @owner_id AND q.rubric IS NOT NULL AND (q.rubric->>'source_id') = r.id::text
JOIN courses c ON c.id = q.course_id AND c.owner_id = @owner_id
WHERE r.id = @rubric_id AND r.owner_id = @owner_id
ORDER BY (q.rubric->>'attached_at')::timestamptz DESC, q.id
LIMIT 200;

-- Importing from a course (UX12-T05s): the rubrics attached to the
-- course's live essay and code questions, one per distinct content, at most
-- 100. The caller checked its access (the owner, or a copy or edit share);
-- owner_id is the course's owner (the collaborator policies back it).
-- name: CourseRubrics :many
SELECT y.question_id, y.rubric FROM (
  SELECT DISTINCT ON (q.rubric->'title', q.rubric->'description', q.rubric->'criteria') q.id AS question_id, q.rubric, (q.rubric->>'attached_at')::timestamptz AS attached_at
  FROM questions q
  WHERE q.course_id = @course_id AND q.owner_id = @owner_id AND q.rubric IS NOT NULL AND q.retired_at IS NULL
  ORDER BY q.rubric->'title', q.rubric->'description', q.rubric->'criteria', (q.rubric->>'attached_at')::timestamptz DESC, q.id
) y
ORDER BY y.attached_at DESC, y.question_id
LIMIT 100;

-- name: CourseQuestionRubric :one
SELECT rubric FROM questions
WHERE id = @id AND course_id = @course_id AND owner_id = @owner_id AND rubric IS NOT NULL AND retired_at IS NULL;
