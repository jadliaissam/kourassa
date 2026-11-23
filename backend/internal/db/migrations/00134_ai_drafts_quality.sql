-- AI drafts quality (UX7-T05s). Spec: docs/specs/ai.md "Drafts quality
-- (UX7-T05s)".
--
-- ai_question_drafts gets a status computed when the draft is stored
-- (ready, review, duplicate, off_source), the automatic checks behind it (a
-- jsonb array of {code, level, detail?}, 12 entries at most) and the course
-- page whose Markdown held the cited quote (source_item_id, not a foreign
-- key: a page deleted later only loses the link). Drafts made before this
-- migration were never checked: they are 'review' with no checks, so a bulk
-- accept of the ready ones never takes them.
--
-- ai_generations gets replaces_draft_id: a regeneration of one draft (the new
-- draft replaces that one when the request settles). A partial index finds
-- the regeneration in flight of a draft.
--
-- Additive: new defaulted or nullable columns, indexes. Owner RLS is
-- unchanged (the rows are the same tables'); the purge needs no change.

-- +goose Up
ALTER TABLE ai_question_drafts
  ADD COLUMN status         text  NOT NULL DEFAULT 'review' CHECK (status IN ('ready', 'review', 'duplicate', 'off_source')),
  ADD COLUMN checks         jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(checks) = 'array' AND jsonb_array_length(checks) <= 12),
  ADD COLUMN source_item_id uuid;
-- The list and the counts of a course's live drafts by status.
CREATE INDEX ai_question_drafts_status_idx ON ai_question_drafts (course_id, status, created_at DESC, position);

ALTER TABLE ai_generations ADD COLUMN replaces_draft_id uuid;
CREATE INDEX ai_generations_replaces_idx ON ai_generations (replaces_draft_id) WHERE replaces_draft_id IS NOT NULL;

-- +goose Down
DROP INDEX ai_generations_replaces_idx;
ALTER TABLE ai_generations DROP COLUMN replaces_draft_id;
DROP INDEX ai_question_drafts_status_idx;
ALTER TABLE ai_question_drafts DROP COLUMN source_item_id, DROP COLUMN checks, DROP COLUMN status;
