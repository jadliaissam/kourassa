-- AI grading suggestions (M9-T05a). Spec: docs/specs/ai.md ("Grading
-- suggestions"). Every query runs in the professor's org scope and names
-- the class's owner.

-- What a suggestion on an assignment reads: the assignment (its statement,
-- points, rubric), the active student's latest submission (none: rev null),
-- the student's identity for the pseudonymizer (never sent; a deleted
-- student's "former" member, on a disabled account, is not one: no row, M9-T08a),
-- the class's AI language and whether the class (or its org) is archived or its owner no longer an
-- active member of the org.
-- name: SuggestAssignmentTarget :one
SELECT a.title, s.body_md, a.max_points::float8 AS max_points, s.rubric,
       x.rev AS submission_rev, coalesce(x.text_md, '')::text AS text_md,
       acc.display_name, acc.display_name_ar, acc.email, p.institutional_id, p.institutional_email,
       c.ai_language, (c.archived_at IS NOT NULL OR o.archived_at IS NOT NULL)::boolean AS archived,
       EXISTS (SELECT 1 FROM org_memberships om WHERE om.org_id = c.org_id AND om.professor_id = c.owner_id AND om.status = 'active')::boolean AS owner_active
FROM assignments s
JOIN assessments a ON a.id = s.assessment_id AND a.org_id = s.org_id
JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id
JOIN orgs o ON o.id = c.org_id
JOIN class_members m ON m.id = @member_id AND m.class_id = s.class_id AND m.org_id = s.org_id AND m.status = 'active'
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id AND acc.status <> 'disabled'
LEFT JOIN student_profiles p ON p.account_id = acc.id AND p.org_id = m.org_id
LEFT JOIN assignment_submissions x ON x.assessment_id = s.assessment_id AND x.member_id = m.id AND x.org_id = s.org_id
WHERE s.assessment_id = @assessment_id AND s.class_id = @class_id AND s.org_id = @org_id AND c.owner_id = @owner_id;

-- What a suggestion on an attempt's answer reads: the attempt's state, the
-- question as the attempt froze it and its points there, the answer, the
-- active student's identity (never sent; not a "former" member's, as above),
-- the class's AI language and state. The question's rubric is the bank's (QuestionRubricForGrade).
-- name: SuggestAnswerTarget :one
SELECT t.state, t.member_id, aq.points::float8 AS points, aq.snapshot, ans.answer,
       acc.display_name, acc.display_name_ar, acc.email, p.institutional_id, p.institutional_email,
       c.ai_language, (c.archived_at IS NOT NULL OR o.archived_at IS NOT NULL)::boolean AS archived,
       EXISTS (SELECT 1 FROM org_memberships om WHERE om.org_id = c.org_id AND om.professor_id = c.owner_id AND om.status = 'active')::boolean AS owner_active
FROM attempts t
JOIN assessments a ON a.id = t.assessment_id AND a.org_id = t.org_id AND a.kind = 'quiz'
JOIN classes c ON c.id = a.class_id AND c.org_id = a.org_id
JOIN orgs o ON o.id = c.org_id
JOIN attempt_questions aq ON aq.attempt_id = t.id AND aq.org_id = t.org_id AND aq.question_id = @question_id
JOIN class_members m ON m.id = t.member_id AND m.org_id = t.org_id AND m.status = 'active'
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id AND acc.status <> 'disabled'
LEFT JOIN student_profiles p ON p.account_id = acc.id AND p.org_id = m.org_id
LEFT JOIN attempt_answers ans ON ans.attempt_id = t.id AND ans.question_id = aq.question_id AND ans.org_id = t.org_id
WHERE t.id = @attempt_id AND t.assessment_id = @quiz_id AND a.class_id = @class_id AND t.org_id = @org_id AND c.owner_id = @owner_id;

-- name: InsertAISuggestion :exec
INSERT INTO ai_suggestions (request_id, org_id, class_id, owner_id, assessment_id, member_id, target, attempt_id, question_id, language)
VALUES (@request_id, @org_id, @class_id, @owner_id, @assessment_id, @member_id, @target, sqlc.narg(attempt_id), sqlc.narg(question_id), @language);

-- name: GetAISuggestion :one
SELECT * FROM ai_suggestions WHERE request_id = @request_id AND owner_id = @owner_id AND org_id = @org_id;

-- The worker's result, in the settling transaction. No row: the suggestion
-- went with its assessment, member or attempt during the call.
-- name: SetAISuggestionResult :execrows
UPDATE ai_suggestions
SET submission_rev = sqlc.narg(submission_rev), max_points = sqlc.narg(max_points),
    rubric_source_id = sqlc.narg(rubric_source_id), rubric_attached_at = sqlc.narg(rubric_attached_at),
    points = sqlc.narg(points), criteria = sqlc.narg(criteria), dropped = @dropped, comment = sqlc.narg(comment)
WHERE request_id = @request_id AND owner_id = @owner_id AND org_id = @org_id;

-- An assignment's live suggestions: each student's latest, with its
-- request's state.
-- name: ListAssignmentAISuggestions :many
SELECT DISTINCT ON (s.member_id) s.*, r.provider, r.status, r.error_code, r.provider_code, r.finished_at
FROM ai_suggestions s JOIN ai_requests r ON r.id = s.request_id AND r.owner_id = s.owner_id
WHERE s.assessment_id = @assessment_id AND s.class_id = @class_id AND s.org_id = @org_id AND s.owner_id = @owner_id
  AND s.target = 'assignment' AND s.expires_at > now()
ORDER BY s.member_id, s.created_at DESC, s.request_id
LIMIT 5000;

-- A quiz question's live suggestions: each attempt's latest, with its
-- request's state.
-- name: ListAnswerAISuggestions :many
SELECT DISTINCT ON (s.attempt_id) s.*, r.provider, r.status, r.error_code, r.provider_code, r.finished_at
FROM ai_suggestions s JOIN ai_requests r ON r.id = s.request_id AND r.owner_id = s.owner_id
WHERE s.assessment_id = @quiz_id AND s.question_id = @question_id AND s.class_id = @class_id AND s.org_id = @org_id AND s.owner_id = @owner_id
  AND s.target = 'answer' AND s.expires_at > now()
ORDER BY s.attempt_id, s.created_at DESC, s.request_id
LIMIT 20000;

-- name: PurgeAISuggestions :one
-- scope-exempt: the sweeper's purge across orgs (a definer returning a count).
SELECT app_purge_ai_suggestions(@now::timestamptz)::integer AS purged;
