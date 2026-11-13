-- Essay and code questions (M5-T01a): the seventh and eighth kinds of the
-- bank, answered with a text typed in the editor and graded by the
-- professor (never auto-graded; code is never run).
--   data        essay {"max_words": n} (left out: no limit); code
--               {"language": "python" | …} (for its highlighting)
--   answer_key  {"guidance": "…"}: the professor's grading notes (left out:
--               none); never sent to a student.
-- docs/specs/questions.md (Essay and code). Additive.

-- +goose Up
ALTER TABLE questions DROP CONSTRAINT questions_kind_check;
ALTER TABLE questions ADD CONSTRAINT questions_kind_check
  CHECK (kind IN ('single', 'multiple', 'true_false', 'numeric', 'short_text', 'word_bag', 'essay', 'code'));

-- +goose Down
DELETE FROM questions WHERE kind IN ('essay', 'code');
ALTER TABLE questions DROP CONSTRAINT questions_kind_check;
ALTER TABLE questions ADD CONSTRAINT questions_kind_check CHECK (kind IN ('single', 'multiple', 'true_false', 'numeric', 'short_text', 'word_bag'));
