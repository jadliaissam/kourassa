-- An attempt waiting for the professor (M5-T01b): one with an essay or a
-- code question is scored on its other questions at submit and its state is
-- 'grading' until the professor has graded each essay and code answer
-- (M5-T01c), then 'scored'. The sweeper (app_due_attempts) picks
-- 'submitted' attempts only, so a grading one is never scored again by it;
-- the gradebook and the publication treat it as not scored (pending).
-- docs/specs/attempts.md (Essay and code answers). Additive.

-- +goose Up
ALTER TABLE attempts DROP CONSTRAINT attempts_state_check;
ALTER TABLE attempts ADD CONSTRAINT attempts_state_check CHECK (state IN ('in_progress', 'submitted', 'grading', 'scored'));

-- +goose Down
UPDATE attempts SET state = 'scored' WHERE state = 'grading';
ALTER TABLE attempts DROP CONSTRAINT attempts_state_check;
ALTER TABLE attempts ADD CONSTRAINT attempts_state_check CHECK (state IN ('in_progress', 'submitted', 'scored'));
