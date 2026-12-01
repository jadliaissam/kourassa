-- Quizzes (M3-T05). Every query names org_id; the class is checked as the
-- actor's own before (classes.Owned / classes.Locked).

-- A class's quizzes, newest first, with their number of questions.
-- name: ListQuizzes :many
SELECT a.id, a.title, a.category_id, a.max_points::float8 AS max_points, a.opens_at, a.closes_at, a.time_limit_s, a.max_attempts,
       a.state, a.updated_at,
       a.scoring_policy, a.score_rounding::float8 AS score_rounding, a.grades_published_at,
       -- What an attempt holds: the items plus what each draw picks (M10-T01a).
       ((SELECT count(*) FROM assessment_items i WHERE i.assessment_id = a.id AND i.org_id = a.org_id)
        + (SELECT coalesce(sum(p.pick_count), 0) FROM assessment_pools p WHERE p.assessment_id = a.id AND p.org_id = a.org_id))::integer AS questions
FROM assessments a
WHERE a.class_id = @class_id AND a.org_id = @org_id AND a.kind = 'quiz'
ORDER BY a.created_at DESC, a.id DESC
LIMIT 200;

-- name: CountQuizzes :one
SELECT count(*)::integer FROM assessments WHERE class_id = @class_id AND org_id = @org_id AND kind = 'quiz';

-- Whether the class has a quiz (its course link is then fixed: quizzes are
-- built from the course's bank). A manual column of the gradebook holds no
-- question and fixes nothing.
-- name: ClassHasAssessments :one
SELECT EXISTS (SELECT 1 FROM assessments WHERE class_id = @class_id AND org_id = @org_id AND kind = 'quiz');

-- name: GetQuiz :one
SELECT id, org_id, class_id, category_id, title, max_points::float8 AS max_points, opens_at, closes_at, time_limit_s, max_attempts,
       scoring_policy, navigation, shuffle_questions, shuffle_choices, state, published_at, created_at, updated_at,
       score_rounding::float8 AS score_rounding, review_mode, show_rubric
FROM assessments
WHERE id = @id AND class_id = @class_id AND org_id = @org_id AND kind = 'quiz';

-- name: LockQuiz :one
SELECT id FROM assessments WHERE id = @id AND class_id = @class_id AND org_id = @org_id AND kind = 'quiz' FOR UPDATE;

-- name: CreateQuiz :exec
INSERT INTO assessments (id, org_id, class_id, kind, title) VALUES (@id, @org_id, @class_id, 'quiz', @title);

-- name: UpdateQuizSettings :exec
UPDATE assessments SET title = @title, category_id = sqlc.narg(category_id), opens_at = sqlc.narg(opens_at), closes_at = sqlc.narg(closes_at),
  time_limit_s = sqlc.narg(time_limit_s), max_attempts = @max_attempts, scoring_policy = @scoring_policy, navigation = @navigation,
  shuffle_questions = @shuffle_questions, shuffle_choices = @shuffle_choices, score_rounding = (@score_rounding::float8)::numeric(3,2), updated_at = now()
WHERE id = @id AND class_id = @class_id AND org_id = @org_id;

-- name: SetQuizState :exec
UPDATE assessments SET state = @state, published_at = sqlc.narg(published_at), closes_at = coalesce(sqlc.narg(closes_at), closes_at), updated_at = now()
WHERE id = @id AND class_id = @class_id AND org_id = @org_id;

-- name: DeleteQuiz :execrows
DELETE FROM assessments WHERE id = @id AND class_id = @class_id AND org_id = @org_id AND kind = 'quiz';

-- The class has a category with this id.
-- name: GradeCategoryExists :one
SELECT EXISTS (SELECT 1 FROM grade_categories WHERE id = @id AND class_id = @class_id AND org_id = @org_id);

-- Whether assessments use the category (it cannot be deleted then).
-- name: GradeCategoryInUse :one
SELECT EXISTS (SELECT 1 FROM assessments WHERE category_id = @category_id AND class_id = @class_id AND org_id = @org_id);

-- A quiz's questions in order, with what the builder shows of each (the
-- start of its prompt; no choices, no key). The questions are the actor's
-- (owner RLS backs the owner_id filter).
-- name: ListQuizItems :many
SELECT i.question_id, i.points::float8 AS points, i.position, q.kind, left(q.prompt_md, 300)::text AS excerpt, q.tags,
       (q.rubric IS NOT NULL)::boolean AS has_rubric
FROM assessment_items i
JOIN questions q ON q.id = i.question_id AND q.owner_id = @owner_id
WHERE i.assessment_id = @assessment_id AND i.org_id = @org_id
ORDER BY i.position, i.question_id
LIMIT 200;

-- The questions a quiz has now, in its items and as a draw's candidates (a
-- retired one stays where it is, M3-T05a).
-- name: QuizItemIDs :many
SELECT i.question_id FROM assessment_items i WHERE i.assessment_id = @assessment_id AND i.org_id = @org_id
UNION
SELECT c.question_id FROM assessment_pool_questions c
JOIN assessment_pools p ON p.id = c.pool_id AND p.org_id = c.org_id
WHERE p.assessment_id = @assessment_id AND p.org_id = @org_id;

-- Takes one question out of a quiz: its position back, for closing the gap.
-- name: RemoveQuizItem :one
DELETE FROM assessment_items WHERE assessment_id = @assessment_id AND org_id = @org_id AND question_id = @question_id
RETURNING position;

-- The draw that has the question as a candidate in this quiz, with how many
-- candidates it holds and what it draws (M10-T01b): no row when it is not one.
-- name: QuizCandidateDraw :one
SELECT p.id, p.pick_count, (SELECT count(*) FROM assessment_pool_questions x WHERE x.pool_id = p.id AND x.org_id = p.org_id)::integer AS candidates
FROM assessment_pool_questions c
JOIN assessment_pools p ON p.id = c.pool_id AND p.org_id = c.org_id
WHERE p.assessment_id = @assessment_id AND p.org_id = @org_id AND c.question_id = @question_id;

-- Takes a candidate out of a draw (the draw's other candidates keep their order).
-- name: RemoveQuizCandidate :execrows
DELETE FROM assessment_pool_questions WHERE pool_id = @pool_id AND org_id = @org_id AND question_id = @question_id;

-- name: CloseQuizItemGap :exec
UPDATE assessment_items SET position = position - 1
WHERE assessment_id = @assessment_id AND org_id = @org_id AND position > @position;

-- name: DeleteQuizItems :exec
DELETE FROM assessment_items WHERE assessment_id = @assessment_id AND org_id = @org_id;

-- The layout's positions are one sequence over the items and the draws: a
-- gap closed in one closes in the other.
-- name: CloseQuizPoolGap :exec
UPDATE assessment_pools SET position = position - 1
WHERE assessment_id = @assessment_id AND org_id = @org_id AND position > @position;

-- A quiz's draws in order (the candidates are listed apart).
-- name: ListQuizPools :many
SELECT id, title, pick_count, points::float8 AS points, position
FROM assessment_pools
WHERE assessment_id = @assessment_id AND org_id = @org_id
ORDER BY position, id
LIMIT 20;

-- The candidates of a quiz's draws, as the builder shows an item (the
-- professor's own questions; no choices, no key).
-- name: ListQuizPoolQuestions :many
SELECT c.pool_id, c.question_id, q.kind, left(q.prompt_md, 300)::text AS excerpt, q.tags, (q.rubric IS NOT NULL)::boolean AS has_rubric
FROM assessment_pool_questions c
JOIN assessment_pools p ON p.id = c.pool_id AND p.org_id = c.org_id
JOIN questions q ON q.id = c.question_id AND q.owner_id = @owner_id
WHERE p.assessment_id = @assessment_id AND p.org_id = @org_id AND c.org_id = @org_id
ORDER BY p.position, p.id, c.position, c.question_id
LIMIT 4000;

-- name: DeleteQuizPools :exec
DELETE FROM assessment_pools WHERE assessment_id = @assessment_id AND org_id = @org_id;

-- The draws in the order given (position = index in the layout, given
-- per draw). Their candidates come after, in one insert.
-- name: InsertQuizPools :exec
INSERT INTO assessment_pools (id, assessment_id, org_id, class_id, title, pick_count, points, position)
SELECT x.id, @assessment_id, @org_id, @class_id, x.title, x.pick_count, x.points::numeric(6,2), x.position
FROM (
  SELECT a.id, b.title, c.pick_count, d.points, e.position
  FROM unnest(@ids::uuid[]) WITH ORDINALITY AS a (id, ord)
  JOIN unnest(@titles::text[]) WITH ORDINALITY AS b (title, ord) ON b.ord = a.ord
  JOIN unnest(@pick_counts::integer[]) WITH ORDINALITY AS c (pick_count, ord) ON c.ord = a.ord
  JOIN unnest(@points::float8[]) WITH ORDINALITY AS d (points, ord) ON d.ord = a.ord
  JOIN unnest(@positions::integer[]) WITH ORDINALITY AS e (position, ord) ON e.ord = a.ord
) x;

-- The candidates (pool_ids[k] takes question_ids[k] at positions[k]); only
-- questions of the course and the owner are taken (the caller compares the
-- count); a retired one only where it already was.
-- name: InsertQuizPoolQuestions :execrows
INSERT INTO assessment_pool_questions (pool_id, org_id, question_id, position)
SELECT x.pool_id, @org_id, q.id, x.position
FROM (
  SELECT a.pool_id, b.question_id, c.position
  FROM unnest(@pool_ids::uuid[]) WITH ORDINALITY AS a (pool_id, ord)
  JOIN unnest(@question_ids::uuid[]) WITH ORDINALITY AS b (question_id, ord) ON b.ord = a.ord
  JOIN unnest(@positions::integer[]) WITH ORDINALITY AS c (position, ord) ON c.ord = a.ord
) x
JOIN questions q ON q.id = x.question_id AND q.course_id = @course_id AND q.owner_id = @owner_id
  AND (q.retired_at IS NULL OR q.id = ANY(@kept_ids::uuid[]));

-- Draws whose candidates are fewer than what they draw (a publish refuses).
-- name: CountShortQuizPools :one
SELECT count(*)::integer FROM assessment_pools p
WHERE p.assessment_id = @assessment_id AND p.org_id = @org_id
  AND p.pick_count > (SELECT count(*) FROM assessment_pool_questions c WHERE c.pool_id = p.id AND c.org_id = p.org_id);

-- What the layout holds: items and draws (a publish needs one).
-- name: CountQuizSlots :one
SELECT ((SELECT count(*) FROM assessment_items i WHERE i.assessment_id = @assessment_id AND i.org_id = @org_id)
      + (SELECT count(*) FROM assessment_pools p WHERE p.assessment_id = @assessment_id AND p.org_id = @org_id))::integer;

-- The given questions, in the given order, each with its points; only those
-- of the course and of the owner are taken (the caller compares the count).
-- name: InsertQuizItems :execrows
INSERT INTO assessment_items (assessment_id, org_id, class_id, question_id, points, position)
SELECT @assessment_id, @org_id, @class_id, q.id, p.points::numeric(6,2), n.position
FROM unnest(@question_ids::uuid[]) WITH ORDINALITY AS x (question_id, ord)
JOIN unnest(@points::float8[]) WITH ORDINALITY AS p (points, ord) ON p.ord = x.ord
-- The place in the layout (draws take positions too, M10-T01a).
JOIN unnest(@positions::integer[]) WITH ORDINALITY AS n (position, ord) ON n.ord = x.ord
JOIN questions q ON q.id = x.question_id AND q.course_id = @course_id AND q.owner_id = @owner_id
  -- A retired question stays in a quiz that has it, and joins no other (M3-T05a).
  AND (q.retired_at IS NULL OR q.id = ANY(@kept_ids::uuid[]));

-- name: SetQuizMaxPoints :exec
UPDATE assessments a SET max_points = coalesce((SELECT sum(i.points) FROM assessment_items i WHERE i.assessment_id = a.id AND i.org_id = a.org_id), 0)
    + coalesce((SELECT sum(p.pick_count * p.points) FROM assessment_pools p WHERE p.assessment_id = a.id AND p.org_id = a.org_id), 0),
  updated_at = now()
WHERE a.id = @id AND a.class_id = @class_id AND a.org_id = @org_id;


-- A quiz's extensions with the students' names.
-- name: ListQuizExtensions :many
SELECT e.member_id, e.extension_s, e.updated_at, app_name(acc.display_name, acc.display_name_ar) AS display_name
FROM assessment_extensions e
JOIN class_members m ON m.id = e.member_id AND m.org_id = e.org_id
JOIN accounts acc ON acc.id = m.account_id
WHERE e.assessment_id = @assessment_id AND e.org_id = @org_id AND m.org_id = @org_id
ORDER BY lower(app_name(acc.display_name, acc.display_name_ar)), e.member_id
LIMIT 500;

-- An active member of the class.
-- name: ActiveClassMember :one
SELECT EXISTS (SELECT 1 FROM class_members WHERE id = @id AND class_id = @class_id AND org_id = @org_id AND status = 'active');

-- name: UpsertQuizExtension :exec
INSERT INTO assessment_extensions (assessment_id, org_id, class_id, member_id, extension_s, updated_by)
VALUES (@assessment_id, @org_id, @class_id, @member_id, @extension_s, @updated_by)
ON CONFLICT (assessment_id, member_id) DO UPDATE SET extension_s = excluded.extension_s, updated_by = excluded.updated_by, updated_at = now();

-- name: DeleteQuizExtension :execrows
DELETE FROM assessment_extensions WHERE assessment_id = @assessment_id AND org_id = @org_id AND member_id = @member_id;

-- The deadline of the quiz's attempts in progress (one member's, or all),
-- computed again from the quiz as it is now (M3-T06): min(started_at + time
-- limit, closes_at) + the attempt's extension. Run when the close moves, when
-- the quiz is closed by hand, and when an extension changes. Never at or
-- before the start (the table's CHECK): an attempt cut by a close is over.
-- Returns the attempts it moved, their members and new deadlines, with their
-- students' accounts (told on their user topic; the staff channel, M3-T11).
-- name: RecomputeAttemptDeadlines :many
UPDATE attempts t SET deadline_at = greatest(
    CASE WHEN a.time_limit_s IS NULL THEN a.closes_at
         ELSE least(t.started_at + a.time_limit_s * interval '1 second', a.closes_at) END
    + t.extension_s * interval '1 second',
    t.started_at + interval '1 second')
FROM assessments a
WHERE a.id = t.assessment_id AND a.org_id = t.org_id
  AND t.assessment_id = @assessment_id AND t.org_id = @org_id AND t.state = 'in_progress'
  AND (sqlc.narg(member_id)::uuid IS NULL OR t.member_id = sqlc.narg(member_id)::uuid)
RETURNING t.id, t.member_id, t.deadline_at, (SELECT m.account_id FROM class_members m WHERE m.id = t.member_id AND m.org_id = t.org_id) AS account_id;

-- A member's extension reaches their attempt in progress.
-- name: SetAttemptExtension :exec
UPDATE attempts SET extension_s = @extension_s
WHERE assessment_id = @assessment_id AND org_id = @org_id AND member_id = @member_id AND state = 'in_progress';

-- Open-quiz badges (M3-T10).
-- name: DueQuizWindows :many
-- scope-exempt: the sweeper's lookup across orgs (a definer returning ids only).
SELECT d.id::uuid AS id, d.org_id::uuid AS org_id, d.class_id::uuid AS class_id, d.event::text AS event
FROM app_due_quiz_windows(@now::timestamptz, @lim::integer) AS d (id, org_id, class_id, event);

-- Records an announcement: only a change (the sweeper and a hand action
-- never announce the same news twice), and only while it is true as the row
-- stands now (a sweeper run listed it before a reschedule or a return to
-- draft committed: nothing). 'none' (a return to draft) always applies.
-- Returns whether it changed.
-- name: AnnounceQuizWindow :execrows
UPDATE assessments SET window_announced = @event
WHERE id = @id AND org_id = @org_id AND window_announced <> @event
  AND (@event::text = 'none'
    OR (@event::text = 'opened' AND window_announced = 'none' AND state IN ('scheduled', 'open')
        AND opens_at <= @now::timestamptz AND closes_at > @now::timestamptz)
    OR (@event::text = 'closed' AND state <> 'draft' AND (state = 'closed' OR closes_at <= @now::timestamptz)));

-- The extension of a student's attempt still running (M3-T11: a closed quiz
-- still takes a longer extension for them); no row without one.
-- name: RunningAttemptExtension :one
SELECT extension_s FROM attempts WHERE assessment_id = @assessment_id AND org_id = @org_id AND member_id = @member_id AND state = 'in_progress' AND deadline_at > @now;

-- A deactivated professor's open quizzes (M3-T19b).
-- name: QuizzesOfInactiveOwners :many
-- scope-exempt: the sweeper's lookup across orgs (a definer returning ids only).
SELECT d.id::uuid AS id, d.org_id::uuid AS org_id, d.class_id::uuid AS class_id
FROM app_quizzes_of_inactive_owners(@now::timestamptz, @lim::integer) AS d (id, org_id, class_id);

-- Quiz review modes (M5-T06): what students see once the review is open,
-- and whether the essay and code answers' rubric detail is shown. Any state.
-- name: SetQuizReview :execrows
UPDATE assessments SET review_mode = @review_mode, show_rubric = @show_rubric
WHERE id = @id AND class_id = @class_id AND org_id = @org_id AND kind = 'quiz'
  AND (review_mode <> @review_mode OR show_rubric <> @show_rubric);

-- A quiz's labels for its notifications (M7-T01c): its title and its
-- class's.
-- name: QuizNotice :one
SELECT a.title, c.title AS class_title
FROM assessments a
JOIN classes c ON c.id = a.class_id AND c.org_id = @org_id
WHERE a.id = @id AND a.org_id = @org_id;

-- A member's extension of a quiz before a change (M7-T01c: only a new
-- length notifies); no row without one.
-- name: QuizExtensionOf :one
SELECT extension_s FROM assessment_extensions WHERE assessment_id = @assessment_id AND member_id = @member_id AND org_id = @org_id;

-- The account an extension tells (M7-T01c): an active student of the class
-- whose account is active; no row otherwise.
-- name: QuizExtensionAccount :one
SELECT m.account_id
FROM class_members m
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id AND acc.status = 'active'
WHERE m.id = @member_id AND m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active';

-- The class's quizzes' attempts, per student and published quiz: how many
-- are submitted (submitted, grading or scored) and the scored ones in order
-- (points earned and each attempt's own total), for the list's stats (UX8-T01s).
-- name: QuizListAttempts :many
SELECT t.assessment_id, t.member_id,
       count(*) FILTER (WHERE t.state IN ('submitted', 'grading', 'scored'))::integer AS submitted,
       coalesce(array_agg(coalesce(t.score, 0)::float8 ORDER BY t.attempt_no) FILTER (WHERE t.state = 'scored'), '{}')::float8[] AS scores,
       coalesce(array_agg(p.total ORDER BY t.attempt_no) FILTER (WHERE t.state = 'scored'), '{}')::float8[] AS totals
FROM assessments a
JOIN attempts t ON t.assessment_id = a.id AND t.org_id = a.org_id
JOIN class_members m ON m.id = t.member_id AND m.org_id = t.org_id AND m.status = 'active'
LEFT JOIN LATERAL (
  SELECT coalesce(sum(q.points), 0)::float8 AS total FROM attempt_questions q
  WHERE q.attempt_id = t.id AND q.org_id = t.org_id AND t.state = 'scored') p ON true
WHERE a.class_id = @class_id AND a.org_id = @org_id AND a.kind = 'quiz' AND a.state <> 'draft' AND a.id = ANY(@ids::uuid[])
GROUP BY t.assessment_id, t.member_id
LIMIT 100000;

-- The essay and code answers waiting for the professor's grade, per quiz:
-- those of the active students' attempts in grading with no grade yet.
-- name: QuizListGrading :many
SELECT t.assessment_id, count(*)::integer AS to_grade
FROM assessments a
JOIN attempts t ON t.assessment_id = a.id AND t.org_id = a.org_id AND t.state = 'grading'
JOIN class_members m ON m.id = t.member_id AND m.org_id = t.org_id AND m.status = 'active'
JOIN attempt_questions aq ON aq.attempt_id = t.id AND aq.org_id = t.org_id AND aq.snapshot ->> 'kind' IN ('essay', 'code')
LEFT JOIN answer_grades g ON g.attempt_id = t.id AND g.question_id = aq.question_id AND g.org_id = t.org_id
WHERE a.class_id = @class_id AND a.org_id = @org_id AND a.kind = 'quiz' AND a.state <> 'draft' AND a.id = ANY(@ids::uuid[]) AND g.attempt_id IS NULL
GROUP BY t.assessment_id
LIMIT 200;

-- The class's active students.
-- name: QuizListStudents :one
SELECT count(*)::integer FROM class_members WHERE class_id = @class_id AND org_id = @org_id AND status = 'active';

-- The class's active students, each with their submitted attempts of one
-- quiz in order (none: one row with no attempt), for its results.
-- name: QuizResultsRows :many
SELECT m.id AS member_id, app_name(acc.display_name, acc.display_name_ar) AS display_name, t.id AS attempt_id,
       coalesce(t.attempt_no, 0)::integer AS attempt_no,
       coalesce(t.state, '')::text AS state,
       t.started_at, t.deadline_at, t.submitted_at,
       coalesce(t.score, 0)::float8 AS score,
       coalesce(p.total, 0)::float8 AS total
FROM class_members m
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id
LEFT JOIN attempts t ON t.member_id = m.id AND t.org_id = m.org_id AND t.assessment_id = @quiz_id AND t.state <> 'in_progress'
LEFT JOIN LATERAL (
  SELECT sum(q.points)::float8 AS total FROM attempt_questions q
  WHERE q.attempt_id = t.id AND q.org_id = t.org_id) p ON true
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active'
ORDER BY lower(app_name(acc.display_name, acc.display_name_ar)), m.id, t.attempt_no
LIMIT 20000;

-- The grading's part of the questions of attempts (kind, data and key; the
-- prompt and the notes of an essay or a code question stay) with the saved
-- answer (none: null; an essay's or a code answer's text is not sent), to
-- grade each question's success.
-- name: QuizResultsAnswers :many
SELECT aq.attempt_id, aq.question_id, aq.position, aq.points::float8 AS points,
       jsonb_build_object('kind', aq.snapshot -> 'kind',
                          'data', CASE WHEN aq.snapshot ->> 'kind' IN ('essay', 'code') THEN '{}'::jsonb ELSE aq.snapshot -> 'data' END,
                          'key', CASE WHEN aq.snapshot ->> 'kind' IN ('essay', 'code') THEN '{}'::jsonb ELSE aq.snapshot -> 'key' END)::jsonb AS snapshot,
       CASE WHEN aq.snapshot ->> 'kind' IN ('essay', 'code') AND ans.answer IS NOT NULL THEN '1'::jsonb ELSE ans.answer END::jsonb AS answer
FROM attempt_questions aq
LEFT JOIN attempt_answers ans ON ans.attempt_id = aq.attempt_id AND ans.question_id = aq.question_id AND ans.org_id = aq.org_id
WHERE aq.attempt_id = ANY(@ids::uuid[]) AND aq.org_id = @org_id
ORDER BY aq.attempt_id, aq.position
LIMIT 200000;

-- The quiz's overrides of the gradebook (a grade on 20 in place of the
-- result, or an excusal), for its results.
-- name: QuizResultsOverrides :many
SELECT member_id, coalesce(value, 0)::float8 AS value, excused
FROM grade_overrides
WHERE assessment_id = @quiz_id AND class_id = @class_id AND org_id = @org_id;
