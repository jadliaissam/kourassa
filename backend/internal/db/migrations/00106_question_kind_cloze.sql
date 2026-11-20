-- Cloze questions (M10-T03a): the eleventh kind of the bank, auto-graded,
-- blanks typed or picked from a list, written {{…}} in the prompt.
--   prompt_md   the prompt with numbered markers {{1}} … {{n}}
--   data        {"cloze": [{"kind": "text"} | {"kind": "list", "options":
--               [{id, text}]}], "partial_credit": bool}
--   answer_key  {"cloze": [{"accepted": [...]} | {"correct": option_id}]};
--               never sent to a student.
-- docs/specs/questions.md (Cloze). Additive: no row changes. The list
-- restates every kind (matching and ordering came with 00105).

-- +goose Up
ALTER TABLE questions DROP CONSTRAINT questions_kind_check;
ALTER TABLE questions ADD CONSTRAINT questions_kind_check
  CHECK (kind IN ('single', 'multiple', 'true_false', 'numeric', 'short_text', 'word_bag', 'essay', 'code', 'matching', 'ordering', 'cloze'));

-- +goose Down
DELETE FROM questions WHERE kind = 'cloze';
ALTER TABLE questions DROP CONSTRAINT questions_kind_check;
ALTER TABLE questions ADD CONSTRAINT questions_kind_check
  CHECK (kind IN ('single', 'multiple', 'true_false', 'numeric', 'short_text', 'word_bag', 'essay', 'code', 'matching', 'ordering'));
