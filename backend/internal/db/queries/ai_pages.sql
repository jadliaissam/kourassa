-- Page content generation (AI-T02s; docs/specs/ai.md "Page content
-- generation"). Every query runs in the professor's scope (owner RLS).

-- A page of the caller's own course (a collaborator's, a link or another
-- course's item: no row).
-- name: GetOwnPage :one
SELECT id, section_id FROM course_items
WHERE id = @id AND course_id = @course_id AND owner_id = @owner_id AND kind = 'page';

-- name: InsertAIPageGeneration :exec
INSERT INTO ai_page_generations (request_id, owner_id, course_id, item_id, prompt)
VALUES (@request_id, @owner_id, @course_id, @item_id, sqlc.narg(prompt));

-- name: GetAIPageGeneration :one
SELECT * FROM ai_page_generations WHERE request_id = @request_id AND owner_id = @owner_id;

-- What the model reads about the page: the course's title and language, the
-- page's title, its section's title and, for a chapter, its parent's.
-- name: PageGenContext :one
SELECT c.title AS course_title, c.language, i.title AS page_title, s.title AS section_title, p.title AS parent_title
FROM course_items i
JOIN courses c ON c.id = i.course_id AND c.owner_id = i.owner_id
JOIN course_sections s ON s.id = i.section_id AND s.owner_id = i.owner_id
LEFT JOIN course_sections p ON p.id = s.parent_id AND p.owner_id = s.owner_id
WHERE i.id = @item_id AND i.course_id = @course_id AND i.owner_id = @owner_id AND i.kind = 'page';

-- The titles of the course's other pages, in outline order (a section's
-- pages, then its chapters' in order).
-- name: PageGenTitles :many
SELECT i.title
FROM course_items i
JOIN course_sections s ON s.id = i.section_id AND s.owner_id = i.owner_id
LEFT JOIN course_sections p ON p.id = s.parent_id AND p.owner_id = s.owner_id
WHERE i.course_id = @course_id AND i.owner_id = @owner_id AND i.kind = 'page' AND i.id <> @item_id
ORDER BY coalesce(p.position, s.position), coalesce(p.id, s.id), s.parent_id IS NOT NULL, s.position, s.id, i.position, i.id
LIMIT 1000;

-- The result, kept with the prompt cleared; no row: the page went.
-- name: SetAIPageGenerationResult :execrows
UPDATE ai_page_generations SET markdown = @markdown, prompt = NULL WHERE request_id = @request_id AND owner_id = @owner_id;

-- The run settled (failed or canceled) or was canceled: the prompt goes.
-- name: ClearAIPagePrompt :exec
UPDATE ai_page_generations SET prompt = NULL WHERE request_id = @request_id AND owner_id = @owner_id AND prompt IS NOT NULL;

-- A done page request's text, while it is kept.
-- name: GetAIPageResult :one
SELECT markdown FROM ai_page_generations
WHERE request_id = @request_id AND owner_id = @owner_id AND expires_at > now() AND markdown IS NOT NULL;

-- name: PurgeAIPageGenerations :one
SELECT app_purge_ai_page_generations(@now::timestamptz)::integer AS purged;
