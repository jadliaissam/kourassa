-- The professor's AI instructions (M9-T09s): the professor, class and
-- section prompts, and the section generation's drafts. Owner RLS backs the
-- owner_id filter every query carries.

-- name: GetProfessorAIPrompt :one
SELECT prompt FROM professor_ai_settings WHERE owner_id = @owner_id;

-- name: SetProfessorAIPrompt :exec
INSERT INTO professor_ai_settings (owner_id, prompt) VALUES (@owner_id, @prompt)
ON CONFLICT (owner_id) DO UPDATE SET prompt = excluded.prompt, updated_at = now()
WHERE professor_ai_settings.prompt IS DISTINCT FROM excluded.prompt;

-- name: DeleteProfessorAIPrompt :exec
DELETE FROM professor_ai_settings WHERE owner_id = @owner_id;

-- name: GetClassAIPrompt :one
SELECT prompt FROM class_ai_prompts WHERE class_id = @class_id AND owner_id = @owner_id;

-- name: SetClassAIPrompt :exec
INSERT INTO class_ai_prompts (class_id, owner_id, prompt) VALUES (@class_id, @owner_id, @prompt)
ON CONFLICT (class_id, owner_id) DO UPDATE SET prompt = excluded.prompt, updated_at = now()
WHERE class_ai_prompts.prompt IS DISTINCT FROM excluded.prompt;

-- name: DeleteClassAIPrompt :exec
DELETE FROM class_ai_prompts WHERE class_id = @class_id AND owner_id = @owner_id;

-- A section (or chapter) of the professor's own course, with its prompt
-- ('' when none).
-- name: GetOwnSectionPrompt :one
SELECT s.id, s.title, coalesce(p.prompt, '')::text AS ai_prompt FROM course_sections s
LEFT JOIN course_section_ai_prompts p ON p.section_id = s.id AND p.owner_id = s.owner_id
WHERE s.id = @id AND s.course_id = @course_id AND s.owner_id = @owner_id;

-- name: SetSectionPrompt :exec
INSERT INTO course_section_ai_prompts (section_id, course_id, owner_id, prompt) VALUES (@section_id, @course_id, @owner_id, @prompt)
ON CONFLICT (section_id) DO UPDATE SET prompt = excluded.prompt, updated_at = now()
WHERE course_section_ai_prompts.prompt IS DISTINCT FROM excluded.prompt;

-- name: DeleteSectionPrompt :exec
DELETE FROM course_section_ai_prompts WHERE section_id = @section_id AND owner_id = @owner_id;

-- The whole course as the section generation reads it: the course, then
-- its outline (sections then chapters, in order) and its items. A page's
-- body is read cut at @cut characters (the prompt shares that bound).
-- name: SectionGenCourse :one
SELECT id, title, syllabus_md FROM courses WHERE id = @id AND owner_id = @owner_id;

-- name: SectionGenItems :many
SELECT i.section_id, i.kind, i.title, CASE WHEN i.kind = 'page' THEN left(i.body_md, @cut::integer) ELSE '' END::text AS body_md
FROM course_items i
WHERE i.course_id = @course_id AND i.owner_id = @owner_id
ORDER BY i.section_id, i.position, i.id
LIMIT 10000;

-- name: InsertAISectionDraft :exec
INSERT INTO ai_section_drafts (request_id, owner_id, course_id, section_id, class_id, language)
VALUES (@request_id, @owner_id, @course_id, @section_id, @class_id, @language);

-- name: GetAISectionDraft :one
SELECT * FROM ai_section_drafts WHERE request_id = @request_id AND owner_id = @owner_id;

-- name: SetAISectionDraftResult :execrows
UPDATE ai_section_drafts SET markdown = @markdown WHERE request_id = @request_id AND owner_id = @owner_id;

-- A section's generations of the last 7 days, newest first, with their
-- request's state.
-- name: ListAISectionDrafts :many
SELECT d.request_id, d.class_id, d.language, d.markdown, d.created_at, d.expires_at,
       r.provider, r.status, r.error_code, r.provider_code, r.tokens_in, r.tokens_out, r.finished_at
FROM ai_section_drafts d
JOIN ai_requests r ON r.id = d.request_id AND r.owner_id = d.owner_id
WHERE d.section_id = @section_id AND d.course_id = @course_id AND d.owner_id = @owner_id AND d.expires_at > now()
ORDER BY d.created_at DESC, d.request_id
LIMIT 10;

-- name: PurgeAISectionDrafts :one
SELECT app_purge_ai_section_drafts(@now::timestamptz)::integer AS purged;
