-- The student's feedback view (M5-T05). Once an assignment's grades are
-- published, its student reads their overall comment beside the grade; the
-- rubric's detail (each criterion's level, points and comment) only when
-- the professor turns on "Montrer la grille" for that assessment
-- (show_rubric, off by default: Round 21). On assessments, so a quiz's
-- review (M5-T06) can use the same setting. Spec: docs/specs/rubrics.md
-- (The student's feedback). Additive.

-- +goose Up
ALTER TABLE assessments ADD COLUMN show_rubric boolean NOT NULL DEFAULT false;
GRANT UPDATE (show_rubric) ON assessments TO kourassa_app;

-- +goose Down
REVOKE UPDATE (show_rubric) ON assessments FROM kourassa_app;
ALTER TABLE assessments DROP COLUMN show_rubric;
