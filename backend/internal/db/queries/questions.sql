-- Question bank (M3-T01). Owner RLS backs the owner_id filter every query
-- carries.

-- The bank's list, newest first (keyset on id), without the choices or the
-- key: the start of each prompt only. tag (whatever the case) and kind
-- narrow it; a bank holds 2,000 questions at most, so the tag needs no index.
-- name: ListQuestions :many
SELECT id, kind, left(prompt_md, 300)::text AS excerpt, default_points, tags, updated_at
FROM questions
WHERE course_id = @course_id AND owner_id = @owner_id
  AND (sqlc.narg(tag)::text IS NULL OR EXISTS (SELECT 1 FROM unnest(tags) AS t (tag) WHERE lower(t.tag) = lower(sqlc.narg(tag)::text)))
  AND (sqlc.narg(kind)::text IS NULL OR kind = sqlc.narg(kind)::text)
  AND (sqlc.narg(before_id)::uuid IS NULL OR id < sqlc.narg(before_id)::uuid)
ORDER BY id DESC
LIMIT @lim;

-- The bank's tags, for the filter: each once whatever the case.
-- name: QuestionTags :many
SELECT DISTINCT ON (lower(t.tag)) t.tag::text AS tag
FROM questions q CROSS JOIN LATERAL unnest(q.tags) AS t (tag)
WHERE q.course_id = @course_id AND q.owner_id = @owner_id
ORDER BY lower(t.tag), t.tag
LIMIT 500;

-- name: CountQuestions :one
SELECT count(*)::integer FROM questions WHERE course_id = @course_id AND owner_id = @owner_id;

-- name: GetQuestion :one
SELECT * FROM questions WHERE id = @id AND course_id = @course_id AND owner_id = @owner_id;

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
