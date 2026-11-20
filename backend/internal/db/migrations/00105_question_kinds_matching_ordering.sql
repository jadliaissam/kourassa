-- Matching and ordering questions (M10-T02a): the ninth and tenth kinds of
-- the bank, auto-graded with partial credit.
--   data        matching {"premises": [{id, text}], "responses": [{id, text}],
--               "partial_credit": bool}; ordering {"items": [{id, text}],
--               "partial_credit": bool}
--   answer_key  matching {"pairs": {premise_id: response_id}}; ordering
--               {"order": [item_id, ...]} (the right order); never sent to a
--               student.
-- docs/specs/questions.md (Matching and ordering). Additive: no row changes.

-- +goose Up
ALTER TABLE questions DROP CONSTRAINT questions_kind_check;
ALTER TABLE questions ADD CONSTRAINT questions_kind_check
  CHECK (kind IN ('single', 'multiple', 'true_false', 'numeric', 'short_text', 'word_bag', 'essay', 'code', 'matching', 'ordering'));

-- +goose Down
DELETE FROM questions WHERE kind IN ('matching', 'ordering');
ALTER TABLE questions DROP CONSTRAINT questions_kind_check;
ALTER TABLE questions ADD CONSTRAINT questions_kind_check
  CHECK (kind IN ('single', 'multiple', 'true_false', 'numeric', 'short_text', 'word_bag', 'essay', 'code'));
