-- Question bank (M3-T01). Owner RLS backs the owner_id filter every query
-- carries.

-- The bank's list, newest first (keyset on id), without the choices or the
-- key: the start of each prompt only. tag (whatever the case), untagged, kind
-- and unused (no quiz or draw uses it: UX7-T01s) narrow it; a bank holds 2,000
-- active questions at most, so the tag needs no index.
-- name: ListQuestions :many
-- copied_from_*: the course a copy came from (M3-T12), while its source
-- question is still there and the caller sees it: the professor's own, or
-- one of a course shared with the caller (M10-T04b).
SELECT q.id, q.kind, left(q.prompt_md, 300)::text AS excerpt, q.default_points, q.tags, q.updated_at, q.retired_at,
       c.id AS copied_from_course_id, c.title AS copied_from_course_title
FROM questions q
LEFT JOIN questions s ON s.id = q.copied_from AND (s.owner_id = @owner_id OR s.course_id IN (SELECT app_shared_courses(false)))
LEFT JOIN courses c ON c.id = s.course_id AND c.owner_id = s.owner_id
WHERE q.course_id = @course_id AND q.owner_id = @owner_id AND (q.retired_at IS NOT NULL) = @retired::boolean
  AND (sqlc.narg(tag)::text IS NULL OR EXISTS (SELECT 1 FROM unnest(q.tags) AS t (tag) WHERE lower(t.tag) = lower(sqlc.narg(tag)::text)))
  AND (NOT @untagged::boolean OR cardinality(q.tags) = 0)
  AND (NOT @unused::boolean OR q.id NOT IN (SELECT u.question_id FROM app_question_use_stats(@course_id) AS u (question_id, quizzes, last_used_at)))
  AND (sqlc.narg(kind)::text IS NULL OR q.kind = sqlc.narg(kind)::text)
  AND (sqlc.narg(before_id)::uuid IS NULL OR q.id < sqlc.narg(before_id)::uuid)
ORDER BY q.id DESC
LIMIT @lim;

-- The bank's tags with their counts, for the filter chips: each once whatever
-- the case (the smallest spelling shown), by name. The counts are the whole
-- status's (active or retired), whatever the list's filters.
-- name: QuestionTagCounts :many
SELECT min(t.tag)::text AS tag, count(*)::integer AS n
FROM questions q CROSS JOIN LATERAL unnest(q.tags) AS t (tag)
WHERE q.course_id = @course_id AND q.owner_id = @owner_id AND (q.retired_at IS NOT NULL) = @retired::boolean
GROUP BY lower(t.tag)
ORDER BY lower(t.tag), min(t.tag)
LIMIT 500;

-- The uses of the course's questions (UX7-T01s): for each one that a quiz or a
-- draw holds, the number of quizzes and the latest one's date. A question
-- absent from the result is never used.
-- name: QuestionUseStats :many
SELECT d.question_id::uuid AS question_id, d.quizzes::integer AS quizzes, d.last_used_at::timestamptz AS last_used_at
FROM app_question_use_stats(@course_id::uuid) AS d (question_id, quizzes, last_used_at);

-- The bank's counts for the sidebar: per kind, untagged, never used, of the
-- same status as the list. One row per kind present; the caller sums the
-- untagged and never-used columns for the totals.
-- name: QuestionKindCounts :many
SELECT q.kind, count(*)::integer AS n,
       count(*) FILTER (WHERE cardinality(q.tags) = 0)::integer AS untagged,
       count(*) FILTER (WHERE q.id NOT IN (SELECT u.question_id FROM app_question_use_stats(@course_id) AS u (question_id, quizzes, last_used_at)))::integer AS unused
FROM questions q
WHERE q.course_id = @course_id AND q.owner_id = @owner_id AND (q.retired_at IS NOT NULL) = @retired::boolean
GROUP BY q.kind
ORDER BY q.kind;

-- The bank's size: its active questions (the cap) and all of them.
-- name: CountQuestions :one
SELECT count(*) FILTER (WHERE retired_at IS NULL)::integer AS active, count(*)::integer AS total
FROM questions WHERE course_id = @course_id AND owner_id = @owner_id;

-- Retires or restores a question: a row back means it changed.
-- name: SetQuestionRetired :execrows
UPDATE questions SET retired_at = CASE WHEN @retire::boolean THEN now() END, updated_at = now()
WHERE id = @id AND course_id = @course_id AND owner_id = @owner_id AND (retired_at IS NOT NULL) <> @retire::boolean;

-- The quizzes using a question, in any of the owner's orgs (SECURITY
-- DEFINER, migration 00049).
-- name: QuestionUses :many
SELECT d.quiz_id::uuid AS quiz_id, d.class_id::uuid AS class_id, d.org_id::uuid AS org_id, d.title::text AS title,
       d.class_title::text AS class_title, d.opened::boolean AS opened
FROM app_question_quizzes(@question_id::uuid, @owner_id::uuid, @now::timestamptz)
  AS d (quiz_id, class_id, org_id, title, class_title, opened);

-- name: GetQuestion :one
SELECT * FROM questions WHERE id = @id AND course_id = @course_id AND owner_id = @owner_id;

-- The course a copied question came from (M3-T12): no row once its source
-- question or course is gone, or no longer shared with the caller (a copy
-- from a shared course, M10-T04b).
-- name: QuestionSourceCourse :one
SELECT c.id, c.title FROM questions s
JOIN courses c ON c.id = s.course_id AND c.owner_id = s.owner_id
WHERE s.id = @id AND (s.owner_id = @owner_id OR s.course_id IN (SELECT app_shared_courses(false)));

-- name: GetQuestionForUpdate :one
SELECT * FROM questions WHERE id = @id AND course_id = @course_id AND owner_id = @owner_id FOR UPDATE;

-- name: CreateQuestion :one
INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, data, answer_key, default_points, tags)
VALUES (@id, @course_id, @owner_id, @kind, @prompt_md, @data, @answer_key, @default_points, @tags)
RETURNING *;

-- name: UpdateQuestion :one
UPDATE questions SET prompt_md = @prompt_md, data = @data, answer_key = @answer_key, default_points = @default_points, tags = @tags, updated_at = now()
WHERE id = @id AND course_id = @course_id AND owner_id = @owner_id
RETURNING *;

-- name: DeleteQuestion :execrows
DELETE FROM questions WHERE id = @id AND course_id = @course_id AND owner_id = @owner_id;

-- Attaching a rubric to an essay or code question (M5-T03b): its snapshot
-- (NULL: none).
-- name: SetQuestionRubric :one
UPDATE questions SET rubric = sqlc.narg(rubric), updated_at = now()
WHERE id = @id AND course_id = @course_id AND owner_id = @owner_id
RETURNING *;

-- Whether any answer to the question is graded, in any of the owner's
-- classes and orgs (SECURITY DEFINER, migration 00077).
-- name: QuestionGraded :one
SELECT app_question_graded(@question_id::uuid, @owner_id::uuid)::boolean AS graded;
