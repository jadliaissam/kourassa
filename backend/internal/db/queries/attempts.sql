-- Quiz attempts (M3-T06). Every query names org_id.

-- What a student's start rests on: the quiz (shared lock: the professor's
-- changes to it wait for the start to commit), the class's and org's
-- read-only state, the owner's status, the student's membership and
-- extension.
-- name: AttemptContext :one
SELECT a.id, a.class_id, a.state, a.opens_at, a.closes_at, a.time_limit_s, a.max_attempts, a.navigation,
       a.shuffle_questions, a.shuffle_choices, a.title,
       c.archived_at AS class_archived_at, o.archived_at AS org_archived_at,
       (CASE WHEN acc.status <> 'active' THEN acc.status WHEN om.status IS DISTINCT FROM 'active' THEN 'disabled' ELSE 'active' END)::text AS owner_status,
       m.id AS member_id, coalesce(m.status, '')::text AS member_status,
       coalesce(e.extension_s, 0)::integer AS extension_s
FROM assessments a
JOIN classes c ON c.id = a.class_id AND c.org_id = a.org_id
JOIN orgs o ON o.id = a.org_id
-- Not an org filter: a professor's account is global (org_id NULL), readable from any scope.
JOIN accounts acc ON acc.id = c.owner_id AND acc.org_id IS NULL
LEFT JOIN org_memberships om ON om.org_id = a.org_id AND om.professor_id = c.owner_id
LEFT JOIN class_members m ON m.class_id = a.class_id AND m.org_id = a.org_id AND m.account_id = @account_id
LEFT JOIN assessment_extensions e ON e.assessment_id = a.id AND e.org_id = a.org_id AND e.member_id = m.id
WHERE a.id = @id AND a.class_id = @class_id AND a.org_id = @org_id AND a.kind = 'quiz'
FOR SHARE OF a;

-- Serializes one student's starts on one quiz.
-- name: LockAttemptStart :exec
SELECT pg_advisory_xact_lock(hashtextextended(@lock_key::text, 0));

-- name: MemberAttempts :many
SELECT id, attempt_no, state, deadline_at FROM attempts
WHERE assessment_id = @assessment_id AND member_id = @member_id AND org_id = @org_id
ORDER BY attempt_no;

-- An attempt left in progress past its deadline is submitted as it stood
-- (M3-T09 scores it).
-- name: SubmitExpiredAttempt :exec
UPDATE attempts SET state = 'submitted', submitted_at = deadline_at
WHERE id = @id AND org_id = @org_id AND state = 'in_progress' AND deadline_at <= @now;

-- name: CreateAttempt :exec
INSERT INTO attempts (id, org_id, class_id, assessment_id, member_id, attempt_no, started_at, deadline_at, extension_s, device_log)
VALUES (@id, @org_id, @class_id, @assessment_id, @member_id, @attempt_no, @started_at, @deadline_at, @extension_s, @device_log);

-- name: SnapshotQuestions :many
SELECT d.question_id::uuid AS question_id, d.points::float8 AS points, d.item_position::integer AS item_position, d.kind::text AS kind,
       d.prompt_md::text AS prompt_md, d.data::jsonb AS data, d.answer_key::jsonb AS answer_key
FROM app_attempt_questions(@quiz_id::uuid, @org_id::uuid, @account_id::uuid)
  AS d (question_id, points, item_position, kind, prompt_md, data, answer_key);

-- The candidates of the quiz's draws, with their draw (M10-T01a).
-- name: SnapshotPoolQuestions :many
SELECT d.pool_id::uuid AS pool_id, d.pool_position::integer AS pool_position, d.pick_count::integer AS pick_count, d.points::float8 AS points,
       d.question_id::uuid AS question_id, d.kind::text AS kind, d.prompt_md::text AS prompt_md, d.data::jsonb AS data, d.answer_key::jsonb AS answer_key
FROM app_attempt_pool_questions(@quiz_id::uuid, @org_id::uuid, @account_id::uuid)
  AS d (pool_id, pool_position, pick_count, points, question_id, kind, prompt_md, data, answer_key);

-- How many draws the quiz has: a start compares it with the draws that have
-- candidates, so a draw with none is not skipped silently (M10-T01b). Org RLS
-- scopes the read; only the count leaves.
-- name: CountQuizPoolsForStart :one
SELECT count(*)::integer FROM assessment_pools p WHERE p.assessment_id = @quiz_id AND p.org_id = @org_id;

-- pool_ids[k] is the draw of question k, or the nil UUID for a hand-picked one.
-- name: InsertAttemptQuestions :exec
INSERT INTO attempt_questions (attempt_id, org_id, position, question_id, points, snapshot, pool_id)
SELECT @attempt_id, @org_id, (x.ord - 1)::integer, x.question_id, p.points::numeric(6,2), s.snapshot,
       nullif(l.pool_id, '00000000-0000-0000-0000-000000000000'::uuid)
FROM unnest(@question_ids::uuid[]) WITH ORDINALITY AS x (question_id, ord)
JOIN unnest(@points::float8[]) WITH ORDINALITY AS p (points, ord) ON p.ord = x.ord
JOIN unnest(@snapshots::jsonb[]) WITH ORDINALITY AS s (snapshot, ord) ON s.ord = x.ord
JOIN unnest(@pool_ids::uuid[]) WITH ORDINALITY AS l (pool_id, ord) ON l.ord = x.ord;

-- A student's attempt: their own only (through their membership).
-- name: GetMyAttempt :one
SELECT t.id, t.class_id, t.assessment_id, t.attempt_no, t.started_at, t.deadline_at, t.state, t.submitted_at, t.device_log,
       a.title, a.navigation, a.max_attempts
FROM attempts t
JOIN class_members m ON m.id = t.member_id AND m.org_id = t.org_id AND m.account_id = @account_id
JOIN assessments a ON a.id = t.assessment_id AND a.org_id = t.org_id
WHERE t.id = @id AND t.org_id = @org_id;

-- name: AttemptQuestions :many
SELECT position, question_id, points::float8 AS points, snapshot FROM attempt_questions
WHERE attempt_id = @attempt_id AND org_id = @org_id
ORDER BY position
LIMIT 100;

-- The professor's read of an attempt: each question with its draw's title when
-- it was drawn (M10-T01c; NULL: hand-picked; '' a draw without a title).
-- name: ReviewAttemptQuestions :many
SELECT aq.position, aq.question_id, aq.points::float8 AS points, aq.snapshot, p.title AS pool_title
FROM attempt_questions aq
LEFT JOIN assessment_pools p ON p.id = aq.pool_id AND p.org_id = aq.org_id
WHERE aq.attempt_id = @attempt_id AND aq.org_id = @org_id
ORDER BY aq.position
LIMIT 100;

-- name: SetAttemptDeviceLog :exec
UPDATE attempts SET device_log = @device_log WHERE id = @id AND org_id = @org_id;

-- The class's quizzes a student may take or will soon (M3-T07): published,
-- before the close plus the student's extension, or with an attempt of
-- theirs still running (a hand close leaves it its extension); with
-- the questions, the attempts used and the one in progress. An active
-- member of the class only (no row otherwise).
-- name: MyClassQuizzes :many
SELECT a.id, a.title, a.opens_at, a.closes_at, a.time_limit_s, a.max_attempts,
       coalesce(e.extension_s, 0)::integer AS extension_s,
       ((SELECT count(*) FROM assessment_items i WHERE i.assessment_id = a.id AND i.org_id = a.org_id)
        + (SELECT coalesce(sum(pl.pick_count), 0) FROM assessment_pools pl WHERE pl.assessment_id = a.id AND pl.org_id = a.org_id))::integer AS questions,
       (SELECT count(*) FROM attempts t WHERE t.assessment_id = a.id AND t.org_id = a.org_id AND t.member_id = m.id)::integer AS attempts_used,
       p.id AS attempt_id, p.deadline_at AS attempt_deadline_at
FROM class_members m
JOIN assessments a ON a.class_id = m.class_id AND a.org_id = m.org_id AND a.kind = 'quiz'
LEFT JOIN assessment_extensions e ON e.assessment_id = a.id AND e.org_id = a.org_id AND e.member_id = m.id
LEFT JOIN attempts p ON p.assessment_id = a.id AND p.org_id = a.org_id AND p.member_id = m.id AND p.state = 'in_progress' AND p.deadline_at > @now
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.account_id = @account_id AND m.status = 'active'
  AND a.opens_at IS NOT NULL AND a.closes_at IS NOT NULL
  -- Closed by hand too while the student's extension runs (they may still start, M3-T06; the class list's badge says so, M3-T10).
  AND ((a.state <> 'draft' AND a.closes_at + make_interval(secs => coalesce(e.extension_s, 0)) > @now)
    OR (a.state <> 'draft' AND p.id IS NOT NULL))
ORDER BY a.opens_at, a.id
LIMIT 50;

-- The attempt a save or a submit acts on: the student's own (through their
-- membership), locked so a save and a submit never cross.
-- name: LockMyAttempt :one
SELECT t.id, t.class_id, t.assessment_id, t.state, t.deadline_at, a.navigation
FROM attempts t
JOIN class_members m ON m.id = t.member_id AND m.org_id = t.org_id AND m.account_id = @account_id AND m.status = 'active'
JOIN assessments a ON a.id = t.assessment_id AND a.org_id = t.org_id
WHERE t.id = @id AND t.org_id = @org_id
FOR UPDATE OF t;

-- name: AttemptQuestion :one
SELECT position, snapshot FROM attempt_questions
WHERE attempt_id = @attempt_id AND org_id = @org_id AND question_id = @question_id;

-- The latest position answered (sequential navigation: no going back).
-- name: LastAnsweredPosition :one
SELECT coalesce(max(q.position), -1)::integer AS position
FROM attempt_answers s
JOIN attempt_questions q ON q.attempt_id = s.attempt_id AND q.question_id = s.question_id AND q.org_id = s.org_id
WHERE s.attempt_id = @attempt_id AND s.org_id = @org_id;

-- A save: kept only when its rev is above the stored one. Returns the
-- stored rev either way.
-- name: SaveAnswer :one
WITH up AS (
  INSERT INTO attempt_answers (attempt_id, org_id, question_id, rev, answer, saved_at)
  VALUES (@attempt_id, @org_id, @question_id, @rev, @answer, @now)
  ON CONFLICT (attempt_id, question_id) DO UPDATE SET rev = excluded.rev, answer = excluded.answer, saved_at = excluded.saved_at
  WHERE attempt_answers.rev < excluded.rev
  RETURNING rev
)
SELECT rev::bigint AS rev FROM up
UNION ALL
SELECT s.rev FROM attempt_answers s
WHERE s.attempt_id = @attempt_id AND s.org_id = @org_id AND s.question_id = @question_id AND NOT EXISTS (SELECT 1 FROM up)
LIMIT 1;

-- name: AttemptAnswers :many
SELECT question_id, rev, answer FROM attempt_answers
WHERE attempt_id = @attempt_id AND org_id = @org_id
ORDER BY question_id;

-- name: SubmitAttempt :exec
UPDATE attempts SET state = 'submitted', submitted_at = least(@now::timestamptz, deadline_at)
WHERE id = @id AND org_id = @org_id AND state = 'in_progress';

-- name: DueAttempts :many
-- scope-exempt: the sweeper's lookup across orgs (a definer returning ids and orgs only).
SELECT d.id::uuid AS id, d.org_id::uuid AS org_id FROM app_due_attempts(@now::timestamptz, @lim::integer) AS d (id, org_id);

-- The attempts of a batch to score, locked; one a save holds is skipped
-- (the next run takes it).
-- name: LockAttemptsToScore :many
SELECT t.id, t.deadline_at, t.assessment_id, t.member_id, t.attempt_no, t.submitted_at, m.account_id
FROM attempts t
JOIN class_members m ON m.id = t.member_id AND m.org_id = t.org_id
WHERE t.id = ANY(@ids::uuid[]) AND t.org_id = @org_id
  AND ((t.state = 'in_progress' AND t.deadline_at <= @now) OR t.state = 'submitted')
ORDER BY t.id
FOR UPDATE OF t SKIP LOCKED;

-- name: ScoringQuestions :many
SELECT attempt_id, question_id, points::float8 AS points, snapshot FROM attempt_questions
WHERE attempt_id = ANY(@ids::uuid[]) AND org_id = @org_id;

-- name: ScoringAnswers :many
SELECT attempt_id, question_id, answer FROM attempt_answers
WHERE attempt_id = ANY(@ids::uuid[]) AND org_id = @org_id;

-- A scored attempt: submitted (at its deadline when it ran out) with its
-- points; one with an essay or a code question (grading[k], M5-T01b) is
-- scored on its other questions and waits for the professor (grading).
-- name: ScoreAttempts :exec
UPDATE attempts t SET state = CASE WHEN x.grading THEN 'grading' ELSE 'scored' END,
  submitted_at = coalesce(t.submitted_at, least(@now::timestamptz, t.deadline_at)), score = x.score::numeric(7,2)
FROM (SELECT i.id, p.score, g.grading FROM unnest(@ids::uuid[]) WITH ORDINALITY AS i (id, ord)
      JOIN unnest(@scores::float8[]) WITH ORDINALITY AS p (score, ord) ON p.ord = i.ord
      JOIN unnest(@grading::boolean[]) WITH ORDINALITY AS g (grading, ord) ON g.ord = i.ord) AS x
WHERE t.id = x.id AND t.org_id = @org_id AND t.state IN ('in_progress', 'submitted');

-- An attempt waiting for the professor (grading, M5-T01b) is listed too,
-- without its points (the caller counts it apart).
-- A student's results in a class (M3-T09): per quiz with a scored attempt,
-- each scored attempt's points over its own total, in order; when the quiz's
-- grades were published (M3-T16; null: a draft, no score for the student),
-- and the quiz's policy and rounding.
-- name: MyQuizResults :many
SELECT a.id AS quiz_id, a.title, a.scoring_policy, a.score_rounding::float8 AS score_rounding, a.grades_published_at,
       t.attempt_no, t.score::float8 AS score, t.submitted_at, (t.state = 'grading')::boolean AS grading,
       (SELECT coalesce(sum(q.points), 0) FROM attempt_questions q WHERE q.attempt_id = t.id AND q.org_id = t.org_id)::float8 AS max_points
FROM class_members m
JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id
JOIN assessments a ON a.class_id = m.class_id AND a.org_id = m.org_id AND a.kind = 'quiz'
JOIN attempts t ON t.assessment_id = a.id AND t.org_id = a.org_id AND t.member_id = m.id AND t.state IN ('scored', 'grading')
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.account_id = @account_id AND m.status = 'active'
ORDER BY a.opens_at, a.id, t.attempt_no
-- 10 attempts at most per quiz: 200 quizzes, never a quiz cut in two below that.
LIMIT 2000;

-- Live progress (M3-T11): the quiz of a class the account owns (the socket's
-- attach checks it).
-- name: OwnedQuiz :one
SELECT a.id, a.class_id FROM assessments a
JOIN classes c ON c.id = a.class_id AND c.org_id = a.org_id
WHERE a.id = @id AND a.org_id = @org_id AND c.owner_id = @owner_id AND a.kind = 'quiz';

-- The class's active students and their latest attempt at the quiz (the one
-- in progress, else the last): its state, how many questions it has and
-- how many are answered; the student's extension.
-- name: QuizProgress :many
SELECT m.id AS member_id, app_name(acc.display_name, acc.display_name_ar) AS display_name,
       coalesce(e.extension_s, 0)::integer AS extension_s,
       t.id AS attempt_id, t.attempt_no, t.state, t.started_at, t.deadline_at, t.submitted_at,
       (SELECT count(*) FROM attempt_answers s WHERE s.attempt_id = t.id AND s.org_id = t.org_id AND s.answer <> 'null'::jsonb)::integer AS answered,
       (SELECT count(*) FROM attempt_questions q WHERE q.attempt_id = t.id AND q.org_id = t.org_id)::integer AS questions,
       (SELECT count(*) FROM attempts x WHERE x.assessment_id = @quiz_id AND x.org_id = m.org_id AND x.member_id = m.id)::integer AS attempts_used
FROM class_members m
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id
LEFT JOIN assessment_extensions e ON e.assessment_id = @quiz_id AND e.org_id = m.org_id AND e.member_id = m.id
LEFT JOIN attempts t ON t.org_id = m.org_id AND t.id = (
  SELECT y.id FROM attempts y
  WHERE y.assessment_id = @quiz_id AND y.org_id = m.org_id AND y.member_id = m.id
  ORDER BY (y.state = 'in_progress') DESC, y.attempt_no DESC
  LIMIT 1)
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active'
ORDER BY lower(app_name(acc.display_name, acc.display_name_ar)), m.id
LIMIT 2000;

-- One attempt's row of the live progress, for the staff channel.
-- name: AttemptProgress :one
SELECT t.member_id, t.assessment_id, t.id AS attempt_id, t.attempt_no, t.state, t.started_at, t.deadline_at, t.submitted_at,
       (SELECT count(*) FROM attempt_answers s WHERE s.attempt_id = t.id AND s.org_id = t.org_id AND s.answer <> 'null'::jsonb)::integer AS answered,
       (SELECT count(*) FROM attempt_questions q WHERE q.attempt_id = t.id AND q.org_id = t.org_id)::integer AS questions
FROM attempts t WHERE t.id = @id AND t.org_id = @org_id;

-- The professor's overrides of the student's quiz cells in a class, for the
-- quizzes whose grades are published (M3-T16; owner, 2026-11-12: the student
-- sees their own result and the override): a value on 20, or an excusal.
-- Never the reason, which is the professor's note.
-- name: MyQuizOverrides :many
SELECT a.id AS quiz_id, a.title, a.scoring_policy, coalesce(o.value, 0)::float8 AS value, o.excused
FROM class_members m
JOIN assessments a ON a.class_id = m.class_id AND a.org_id = m.org_id AND a.kind = 'quiz' AND a.state <> 'draft'
  AND a.grades_published_at IS NOT NULL
JOIN grade_overrides o ON o.assessment_id = a.id AND o.member_id = m.id AND o.org_id = m.org_id
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.account_id = @account_id AND m.status = 'active'
ORDER BY a.opens_at, a.id
LIMIT 200;

-- Grading essay and code answers (M5-T01c). An attempt of the quiz, with
-- its student's name, for the class's owner (the caller checks the quiz).
-- name: ProfessorAttempt :one
SELECT t.id, t.member_id, t.attempt_no, t.state, t.started_at, t.submitted_at, coalesce(t.score, 0)::float8 AS score, app_name(acc.display_name, acc.display_name_ar) AS display_name, m.account_id
FROM attempts t
JOIN class_members m ON m.id = t.member_id AND m.org_id = t.org_id
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = t.org_id
WHERE t.id = @id AND t.assessment_id = @quiz_id AND t.org_id = @org_id;

-- The attempt's row, locked for a grade.
-- name: LockAttemptForGrade :one
SELECT state FROM attempts WHERE id = @id AND assessment_id = @quiz_id AND org_id = @org_id FOR UPDATE;

-- A question's grade lock (M5-T03b), by question id alone: a grade's write
-- holds it shared, so grades run side by side; detaching or replacing the
-- question's rubric (LockQuestionGrades) takes it exclusive, waits for the
-- grades in flight, then sees them. An advisory lock rather than the
-- question's row: the row is owner-RLS, and the lock must hold whoever
-- grades, whether or not their scope can see the question.
-- name: LockQuestionForGrade :exec
SELECT pg_advisory_xact_lock_shared(hashtextextended('question-grades:' || (@question_id::uuid)::text, 0));

-- name: LockQuestionGrades :exec
SELECT pg_advisory_xact_lock(hashtextextended('question-grades:' || (@question_id::uuid)::text, 0));

-- name: AnswerGrades :many
SELECT question_id, points::float8 AS points, comment, rubric_scores, updated_at FROM answer_grades
WHERE attempt_id = @attempt_id AND org_id = @org_id;

-- A grade replaces the previous one whole: plain points leave no rubric
-- scores (M5-T04a).
-- name: SetAnswerGrade :exec
INSERT INTO answer_grades (attempt_id, question_id, org_id, class_id, points, comment, rubric_scores, graded_by)
VALUES (@attempt_id, @question_id, @org_id, @class_id, (@points::float8)::numeric(6,2), @comment, sqlc.narg(rubric_scores), @graded_by)
ON CONFLICT (attempt_id, question_id) DO UPDATE SET points = EXCLUDED.points, comment = EXCLUDED.comment, rubric_scores = EXCLUDED.rubric_scores,
  graded_by = EXCLUDED.graded_by, updated_at = now();

-- The attempt's score and state once a grade changed: scored when each
-- essay and code answer is graded, else still grading.
-- name: SetGradedAttempt :exec
UPDATE attempts SET state = @state, score = (@score::float8)::numeric(7,2)
WHERE id = @id AND org_id = @org_id AND state IN ('grading', 'scored');

-- A member's latest attempt at a quiz (the progress panel's row).
-- name: LatestAttemptID :one
SELECT id FROM attempts WHERE assessment_id = @quiz_id AND member_id = @member_id AND org_id = @org_id
ORDER BY attempt_no DESC LIMIT 1;

-- Rubric grades (M5-T04a).

-- A question's rubric snapshot, read by its owner (the class's) when grading.
-- name: QuestionRubricForGrade :one
SELECT rubric FROM questions WHERE id = @id AND owner_id = @owner_id;

-- The question as the quiz's latest attempt froze it (the queue's header).
-- name: QuizQuestionSnapshot :one
SELECT aq.snapshot FROM attempt_questions aq
JOIN attempts t ON t.id = aq.attempt_id AND t.org_id = aq.org_id
WHERE t.assessment_id = @quiz_id AND t.org_id = @org_id AND aq.question_id = @question_id AND aq.org_id = @org_id
ORDER BY t.started_at DESC, t.id DESC
LIMIT 1;

-- The question as the quiz's item, or as a candidate of one of its draws (no
-- attempt holds it yet).
-- name: QuizItemQuestion :one
SELECT q.kind, q.prompt_md, q.data FROM questions q
WHERE q.id = @question_id AND q.owner_id = @owner_id
  AND (EXISTS (SELECT 1 FROM assessment_items i WHERE i.assessment_id = @quiz_id AND i.question_id = q.id AND i.org_id = @org_id)
    OR EXISTS (SELECT 1 FROM assessment_pool_questions c JOIN assessment_pools p ON p.id = c.pool_id AND p.org_id = c.org_id
               WHERE p.assessment_id = @quiz_id AND c.question_id = q.id AND p.org_id = @org_id));

-- The grading queue of one question of a quiz: every submitted attempt
-- (grading or scored) of an active student that holds it, by the
-- student's name, then attempt (2,000 students × 10 attempts at most).
-- name: QuestionGradingQueue :many
SELECT t.id AS attempt_id, t.member_id, t.attempt_no, t.state, t.submitted_at, app_name(acc.display_name, acc.display_name_ar) AS display_name,
       aq.points::float8 AS points, (aq.snapshot ->> 'kind')::text AS kind,
       ans.answer,
       (g.attempt_id IS NOT NULL)::boolean AS graded, coalesce(g.points, 0)::float8 AS grade_points, g.comment AS grade_comment, g.rubric_scores, g.updated_at AS graded_at,
       (t.attempt_no = (SELECT max(y.attempt_no) FROM attempts y WHERE y.assessment_id = t.assessment_id AND y.member_id = t.member_id AND y.org_id = t.org_id))::boolean AS latest
FROM attempts t
JOIN attempt_questions aq ON aq.attempt_id = t.id AND aq.org_id = t.org_id AND aq.question_id = @question_id
JOIN class_members m ON m.id = t.member_id AND m.org_id = t.org_id AND m.status = 'active'
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = t.org_id
LEFT JOIN attempt_answers ans ON ans.attempt_id = t.id AND ans.question_id = aq.question_id AND ans.org_id = t.org_id
LEFT JOIN answer_grades g ON g.attempt_id = t.id AND g.question_id = aq.question_id AND g.org_id = t.org_id
WHERE t.assessment_id = @quiz_id AND t.org_id = @org_id AND t.state IN ('grading', 'scored')
ORDER BY lower(app_name(acc.display_name, acc.display_name_ar)), t.member_id, t.attempt_no
LIMIT 20000;

-- Quiz review modes (M5-T06). The class's quizzes whose review is open at
-- @now (app_quiz_review_open: the one definition, shared with the image
-- definer), with what the review shows.
-- name: OpenQuizReviews :many
SELECT a.id, a.title, a.review_mode, a.show_rubric FROM assessments a
WHERE a.class_id = @class_id AND a.org_id = @org_id AND a.kind = 'quiz' AND a.review_mode <> 'score'
  AND app_quiz_review_open(a.id, a.org_id, @now::timestamptz)
ORDER BY a.id
LIMIT 200;

-- The student's own submitted attempts of a quiz of the class (an active
-- member), the latest first, with their total points.
-- name: MyReviewAttempts :many
SELECT t.id, t.attempt_no, t.state, t.submitted_at, coalesce(t.score, 0)::float8 AS score,
       (SELECT coalesce(sum(q.points), 0) FROM attempt_questions q WHERE q.attempt_id = t.id AND q.org_id = t.org_id)::float8 AS max_points
FROM class_members m
JOIN attempts t ON t.member_id = m.id AND t.org_id = m.org_id AND t.class_id = m.class_id
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.account_id = @account_id AND m.status = 'active'
  AND t.assessment_id = @quiz_id AND t.state IN ('submitted', 'scored', 'grading')
ORDER BY t.attempt_no DESC
LIMIT 10;

-- The questions of those attempts, each attempt's own copy in its order.
-- name: ReviewQuestions :many
SELECT attempt_id, position, question_id, points::float8 AS points, snapshot FROM attempt_questions
WHERE attempt_id = ANY(@ids::uuid[]) AND org_id = @org_id
ORDER BY attempt_id, position
LIMIT 1000;

-- The grades of their essay and code answers.
-- name: ReviewGrades :many
SELECT attempt_id, question_id, points::float8 AS points, comment, rubric_scores FROM answer_grades
WHERE attempt_id = ANY(@ids::uuid[]) AND org_id = @org_id
LIMIT 1000;

-- The rubric snapshots of their essay and code questions, while the review
-- is open and the professor shows the rubric (a definer: questions are the
-- professor's).
-- name: ReviewRubrics :many
SELECT d.question_id::uuid AS question_id, d.rubric::jsonb AS rubric
FROM app_review_rubrics(@quiz_id::uuid, @org_id::uuid, @account_id::uuid, @now::timestamptz) AS d (question_id, rubric);
