-- Quiz import between a professor's classes (M3-T12). Both classes are the
-- caller's in the request's org; the caller holds the target class's row
-- lock, then both courses' (in id order), then the source quizzes'.

-- The picked quizzes of the source class, locked (shared) in id order: they
-- and their items hold still while they are copied.
-- name: LockImportQuizzes :many
SELECT id, created_at FROM assessments
WHERE id = ANY(@ids::uuid[]) AND class_id = @class_id AND org_id = @org_id AND kind = 'quiz'
ORDER BY id
FOR SHARE;

-- The items of those quizzes, in their order, with whether their question
-- is retired and the question it was copied from.
-- name: ImportSourceItems :many
SELECT i.assessment_id, i.question_id, (q.retired_at IS NOT NULL)::boolean AS retired, q.copied_from
FROM assessment_items i
JOIN questions q ON q.id = i.question_id AND q.owner_id = @owner_id
WHERE i.assessment_id = ANY(@quiz_ids::uuid[]) AND i.org_id = @org_id
ORDER BY i.assessment_id, i.position, i.question_id;

-- The target course's question standing for each source question, by
-- origin (the question a copy was first made from: copied_from, or the
-- question itself): the origin when it is of the target course (a copy
-- brought back home), or the target's copy of that origin, through whatever
-- courses the source came. One per source question: an active one first,
-- then the origin, then the oldest. Two equi-joins (no OR): the origin by
-- primary key, the copies by a hash over the target course's questions.
-- name: ImportQuestionMatches :many
SELECT DISTINCT ON (m.source_id) m.source_id::uuid AS source_id, m.target_id::uuid AS target_id, m.retired::boolean AS retired
FROM (
  SELECT s.id AS source_id, t.id AS target_id, t.retired_at IS NOT NULL AS retired, 1 AS pref
  FROM questions s JOIN questions t ON t.copied_from = coalesce(s.copied_from, s.id) AND t.course_id = @course_id AND t.owner_id = @owner_id
  WHERE s.id = ANY(@ids::uuid[]) AND s.owner_id = @owner_id
  UNION ALL
  SELECT s.id, t.id, t.retired_at IS NOT NULL, 0
  FROM questions s JOIN questions t ON t.id = coalesce(s.copied_from, s.id) AND t.course_id = @course_id AND t.owner_id = @owner_id
  WHERE s.id = ANY(@ids::uuid[]) AND s.owner_id = @owner_id
) m
ORDER BY m.source_id, m.retired, m.pref, m.target_id;

-- The source course's files the copied prompts show (/app/files/{id}): the
-- candidates come from those prompts alone, then must be the course's files.
-- name: ImportQuestionFiles :many
WITH used AS (
  SELECT DISTINCT m[1]::uuid AS id FROM questions q,
    regexp_matches(q.prompt_md, '/app/files/([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})', 'g') AS m
  WHERE q.id = ANY(@ids::uuid[]) AND q.course_id = @course_id AND q.owner_id = @owner_id
)
SELECT cf.file_id FROM course_files cf JOIN used u ON u.id = cf.file_id
WHERE cf.course_id = @course_id AND cf.owner_id = @owner_id
ORDER BY cf.file_id;

-- Copies source questions into the target course: dst[k] copies src[k]
-- (kind, prompt, data, key with their choice and word ids, points, tags,
-- and its rubric's snapshot, M5-T03b); copied_from names the origin (src[k]'s
-- own copied_from, or src[k]), so a chain of courses never copies a question
-- twice into one.
-- name: ImportCopyQuestions :execrows
INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, data, answer_key, default_points, tags, copied_from, rubric)
SELECT (@dst::uuid[])[m.k], @target_id, @owner_id, q.kind, q.prompt_md, q.data, q.answer_key, q.default_points, q.tags, coalesce(q.copied_from, q.id), q.rubric
FROM unnest(@src::uuid[]) WITH ORDINALITY AS m (src, k)
JOIN questions q ON q.id = m.src AND q.course_id = @source_id AND q.owner_id = @owner_id;

-- New drafts copying the source quizzes: dst[k] copies src[k]'s title and
-- rules, its review mode and "Montrer la grille" (M5-T06); no window, no
-- category.
-- name: ImportQuizzes :execrows
INSERT INTO assessments (id, org_id, class_id, kind, title, time_limit_s, max_attempts, scoring_policy, navigation,
                         shuffle_questions, shuffle_choices, score_rounding, review_mode, show_rubric)
SELECT (@dst::uuid[])[m.k], @org_id, @class_id, 'quiz', a.title, a.time_limit_s, a.max_attempts, a.scoring_policy, a.navigation,
       a.shuffle_questions, a.shuffle_choices, a.score_rounding, a.review_mode, a.show_rubric
FROM unnest(@src::uuid[]) WITH ORDINALITY AS m (src, k)
JOIN assessments a ON a.id = m.src AND a.class_id = @source_class_id AND a.org_id = @org_id AND a.kind = 'quiz';

-- The layout of the new quizzes, items and draws in one sequence: each
-- source item whose question has a target (src_questions[k] ->
-- dst_questions[k]) and each draw (all of them, even one left short), in
-- their source positions, renumbered from 0 per quiz (the positions closed
-- up). The target question is of the class's course and active (a retired
-- question joins no other quiz). ImportQuizItems and ImportQuizPools both
-- number this same sequence.
-- name: ImportQuizItems :execrows
INSERT INTO assessment_items (assessment_id, org_id, class_id, question_id, points, position)
SELECT (@dst_quizzes::uuid[])[s.qk], @org_id, @class_id, s.target_id, s.points, s.pos
FROM (
  SELECT x.qk, x.target_id, x.points, (row_number() OVER (PARTITION BY x.qk ORDER BY x.position, x.kind, x.slot_id) - 1)::integer AS pos, x.kind
  FROM (
    SELECT qm.k AS qk, t.id AS target_id, i.points, i.position, 0 AS kind, i.question_id AS slot_id
    FROM assessment_items i
    JOIN unnest(@src_quizzes::uuid[]) WITH ORDINALITY AS qm (src, k) ON qm.src = i.assessment_id
    JOIN unnest(@src_questions::uuid[]) WITH ORDINALITY AS mm (src, k) ON mm.src = i.question_id
    JOIN questions t ON t.id = (@dst_questions::uuid[])[mm.k] AND t.course_id = @course_id AND t.owner_id = @owner_id AND t.retired_at IS NULL
    WHERE i.assessment_id = ANY(@src_quizzes::uuid[]) AND i.org_id = @org_id
    UNION ALL
    SELECT qm.k, NULL::uuid, NULL::numeric, p.position, 1, p.id
    FROM assessment_pools p
    JOIN unnest(@src_quizzes::uuid[]) WITH ORDINALITY AS qm (src, k) ON qm.src = p.assessment_id
    WHERE p.org_id = @org_id
  ) x
) s
WHERE s.kind = 0;

-- The draws of the source quizzes, in their order (20 per quiz at most).
-- name: ImportSourcePools :many
SELECT p.id, p.assessment_id, p.pick_count
FROM assessment_pools p
WHERE p.assessment_id = ANY(@quiz_ids::uuid[]) AND p.org_id = @org_id
ORDER BY p.assessment_id, p.position, p.id;

-- Their candidates, with whether the question is retired and the question
-- it was copied from.
-- name: ImportSourcePoolQuestions :many
SELECT c.pool_id, c.question_id, (q.retired_at IS NOT NULL)::boolean AS retired, q.copied_from
FROM assessment_pool_questions c
JOIN assessment_pools p ON p.id = c.pool_id AND p.org_id = c.org_id
JOIN questions q ON q.id = c.question_id AND q.owner_id = @owner_id
WHERE p.assessment_id = ANY(@quiz_ids::uuid[]) AND p.org_id = @org_id
ORDER BY c.pool_id, c.position, c.question_id;

-- The draws of the new quizzes (src_pools[k] -> dst_pools[k], in
-- the quiz mapping src_quizzes[k] -> dst_quizzes[k]) with their title, pick count
-- and points, at their place in the layout ImportQuizItems numbers.
-- name: ImportQuizPools :execrows
INSERT INTO assessment_pools (id, assessment_id, org_id, class_id, title, pick_count, points, position)
SELECT (@dst_pools::uuid[])[s.pk], (@dst_quizzes::uuid[])[s.qk], @org_id, @class_id, s.title, s.pick_count, s.points, s.pos
FROM (
  SELECT x.pk, x.qk, x.title, x.pick_count, x.points, x.kind,
         (row_number() OVER (PARTITION BY x.qk ORDER BY x.position, x.kind, x.slot_id) - 1)::integer AS pos
  FROM (
    SELECT pm.k AS pk, qm.k AS qk, p.title, p.pick_count, p.points, p.position, 1 AS kind, p.id AS slot_id
    FROM assessment_pools p
    JOIN unnest(@src_pools::uuid[]) WITH ORDINALITY AS pm (src, k) ON pm.src = p.id
    JOIN unnest(@src_quizzes::uuid[]) WITH ORDINALITY AS qm (src, k) ON qm.src = p.assessment_id
    WHERE p.org_id = @org_id
    UNION ALL
    SELECT NULL::bigint, qm.k, NULL, NULL::integer, NULL::numeric, i.position, 0, i.question_id
    FROM assessment_items i
    JOIN unnest(@src_quizzes::uuid[]) WITH ORDINALITY AS qm (src, k) ON qm.src = i.assessment_id
    JOIN unnest(@src_questions::uuid[]) WITH ORDINALITY AS mm (src, k) ON mm.src = i.question_id
    JOIN questions t ON t.id = (@dst_questions::uuid[])[mm.k] AND t.course_id = @course_id AND t.owner_id = @owner_id AND t.retired_at IS NULL
    WHERE i.org_id = @org_id
  ) x
) s
WHERE s.kind = 1;

-- The candidates of the new draws: each source candidate whose question has
-- a target goes to its draw's copy (src_pools[k] -> dst_pools[k]), in its
-- order. The target is of the class's course and active.
-- name: ImportQuizPoolQuestions :execrows
INSERT INTO assessment_pool_questions (pool_id, org_id, question_id, position)
SELECT (@dst_pools::uuid[])[pm.k], @org_id, t.id,
       (row_number() OVER (PARTITION BY pm.k ORDER BY c.position, c.question_id) - 1)::integer
FROM assessment_pool_questions c
JOIN unnest(@src_pools::uuid[]) WITH ORDINALITY AS pm (src, k) ON pm.src = c.pool_id
JOIN unnest(@src_questions::uuid[]) WITH ORDINALITY AS mm (src, k) ON mm.src = c.question_id
JOIN questions t ON t.id = (@dst_questions::uuid[])[mm.k] AND t.course_id = @course_id AND t.owner_id = @owner_id AND t.retired_at IS NULL
WHERE c.org_id = @org_id;

-- The new quizzes' max_points: their items' points plus what their draws
-- hold (pick count times points).
-- name: SetImportedMaxPoints :exec
UPDATE assessments a SET max_points = coalesce((SELECT sum(i.points) FROM assessment_items i WHERE i.assessment_id = a.id AND i.org_id = a.org_id), 0)
    + coalesce((SELECT sum(p.pick_count * p.points) FROM assessment_pools p WHERE p.assessment_id = a.id AND p.org_id = a.org_id), 0)
WHERE a.id = ANY(@ids::uuid[]) AND a.class_id = @class_id AND a.org_id = @org_id;
