-- Word-bag fill-in-the-blank questions (M3-T03): the sixth kind of the bank.
--   prompt_md   the text with a numbered marker per blank: [[1]], [[2]], …
--               (the right words are not in it).
--   data        {"blanks": n, "words": [{"id", "text"}]}: the bag, the right
--               words and the distractors together, in an order that says
--               nothing (by text).
--   answer_key  {"blanks": [word id, …]}: the right word of each blank.
-- docs/specs/questions.md (Word bag).

-- +goose Up
ALTER TABLE questions DROP CONSTRAINT questions_kind_check;
ALTER TABLE questions ADD CONSTRAINT questions_kind_check CHECK (kind IN ('single', 'multiple', 'true_false', 'numeric', 'short_text', 'word_bag'));

-- +goose Down
DELETE FROM questions WHERE kind = 'word_bag';
ALTER TABLE questions DROP CONSTRAINT questions_kind_check;
ALTER TABLE questions ADD CONSTRAINT questions_kind_check CHECK (kind IN ('single', 'multiple', 'true_false', 'numeric', 'short_text'));
