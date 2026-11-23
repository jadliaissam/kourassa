-- AI for cloze, essay and code (UX7-T06s). Spec: docs/specs/ai.md "AI for
-- cloze, essay and code (UX7-T06s)".
--
-- A generation may now ask for cloze, essay and code questions besides the
-- five kinds it asked for: ai_generations.kinds may hold up to eight kinds
-- and ai_question_drafts.kind may be one of the eight. Drafts of the new
-- kinds keep the bank's own data and answer_key (cloze blanks; essay
-- max_words and guidance; code language and guidance), so no column is
-- added. Additive: the two CHECKs are widened, no row changes, no new query
-- or index.

-- +goose Up
ALTER TABLE ai_generations DROP CONSTRAINT ai_generations_kinds_check;
ALTER TABLE ai_generations ADD CONSTRAINT ai_generations_kinds_check
  CHECK (cardinality(kinds) BETWEEN 1 AND 8
    AND kinds <@ ARRAY['single', 'multiple', 'true_false', 'numeric', 'short_text', 'cloze', 'essay', 'code']::text[]);
ALTER TABLE ai_question_drafts DROP CONSTRAINT ai_question_drafts_kind_check;
ALTER TABLE ai_question_drafts ADD CONSTRAINT ai_question_drafts_kind_check
  CHECK (kind IN ('single', 'multiple', 'true_false', 'numeric', 'short_text', 'cloze', 'essay', 'code'));

-- +goose Down
DELETE FROM ai_question_drafts WHERE kind IN ('cloze', 'essay', 'code');
DELETE FROM ai_generations WHERE kinds && ARRAY['cloze', 'essay', 'code']::text[];
ALTER TABLE ai_question_drafts DROP CONSTRAINT ai_question_drafts_kind_check;
ALTER TABLE ai_question_drafts ADD CONSTRAINT ai_question_drafts_kind_check
  CHECK (kind IN ('single', 'multiple', 'true_false', 'numeric', 'short_text'));
ALTER TABLE ai_generations DROP CONSTRAINT ai_generations_kinds_check;
ALTER TABLE ai_generations ADD CONSTRAINT ai_generations_kinds_check
  CHECK (cardinality(kinds) BETWEEN 1 AND 5
    AND kinds <@ ARRAY['single', 'multiple', 'true_false', 'numeric', 'short_text']::text[]);
