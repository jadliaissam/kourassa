-- Numeric and short-text questions (M3-T02): two more kinds of the bank.
--   numeric     data {}; answer_key {"number": n, "tolerance": t} (t >= 0;
--               0 = exact).
--   short_text  data {}; answer_key {"accepted": ["…", …]}: an answer is
--               right when it equals one of them once both are normalized
--               (docs/specs/questions.md, Normalization).

-- +goose Up
ALTER TABLE questions DROP CONSTRAINT questions_kind_check;
ALTER TABLE questions ADD CONSTRAINT questions_kind_check CHECK (kind IN ('single', 'multiple', 'true_false', 'numeric', 'short_text'));

-- +goose Down
DELETE FROM questions WHERE kind IN ('numeric', 'short_text');
ALTER TABLE questions DROP CONSTRAINT questions_kind_check;
ALTER TABLE questions ADD CONSTRAINT questions_kind_check CHECK (kind IN ('single', 'multiple', 'true_false'));
