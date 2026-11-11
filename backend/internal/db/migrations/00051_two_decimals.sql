-- Rounding (owner, Round 103): "rounding should be two decimals unless the
-- professor decides on another rounding strategy for that quiz".
--   - A class's final grade is rounded to two decimals by default
--     (final_rounding 0); 0.25, 0.5 or 1 stay a professor's choice.
--     Classes still on the old untouched default (0.25, never set by a
--     professor: the grading screen is new) move to two decimals.
--   - A quiz has its own rounding of its score (score_rounding), two
--     decimals by default; M3-T09 applies it.

-- +goose Up
ALTER TABLE classes ALTER COLUMN grading_config SET DEFAULT '{"scale": 20, "pass_mark": 10, "rattrapage_rule": "best_of_two", "final_rounding": 0}';
UPDATE classes SET grading_config = jsonb_set(grading_config, '{final_rounding}', '0')
WHERE grading_config = '{"scale": 20, "pass_mark": 10, "rattrapage_rule": "best_of_two", "final_rounding": 0.25}'::jsonb;

ALTER TABLE assessments ADD COLUMN score_rounding numeric(3,2) NOT NULL DEFAULT 0 CHECK (score_rounding IN (0, 0.25, 0.5, 1));
GRANT UPDATE (score_rounding) ON assessments TO kourassa_app;

-- +goose Down
REVOKE UPDATE (score_rounding) ON assessments FROM kourassa_app;
ALTER TABLE assessments DROP COLUMN score_rounding;
ALTER TABLE classes ALTER COLUMN grading_config SET DEFAULT '{"scale": 20, "pass_mark": 10, "rattrapage_rule": "best_of_two", "final_rounding": 0.25}';
