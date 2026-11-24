-- Assignment stats, reminders and the late penalty (UX9-T01s). Spec:
-- docs/specs/assignments.md "Stats, reminders and the late penalty
-- (UX9-T01s)".
--
-- 1. The class's late-penalty rule: four nullable columns on classes, all
--    NULL (no rule, the default: late work is refused unless the student is
--    extended) or all set: unit (points or percent of the assignment's
--    points), amount per started period (hour or day) of lateness, and a cap
--    on the deduction (same unit). With a rule, late work is taken and its
--    grade is the professor's minus the rule's deduction.
-- 2. assignment_feedback keeps the penalty applied to a grade written
--    through the assignment's grading route: points_before (the grade the
--    professor gave) and late_penalty (the rule's deduction then, in points);
--    the cell holds max(0, points_before - late_penalty). Both NULL: no
--    penalty (a grade typed in the gradebook clears them).
-- 3. student_reminders gains assessment_id: a reminder about an assignment
--    ("Relancer", one per student and assignment per rolling 24 hours; NULL:
--    the student profile's reminder, as before). It goes with its assignment
--    (ON DELETE CASCADE) and keeps the member's cascade. The index serves the
--    per-assignment lookups and the cascade.
--
-- RLS: the tables' org policies are unchanged. Additive: nullable columns
-- and an index; older binaries never read them (an old binary inserts
-- reminders with assessment_id NULL, the profile's).

-- +goose Up
ALTER TABLE classes
  ADD COLUMN late_penalty_unit text CHECK (late_penalty_unit IN ('points', 'percent')),
  ADD COLUMN late_penalty_amount numeric(6,2) CHECK (late_penalty_amount > 0 AND late_penalty_amount <= 1000),
  ADD COLUMN late_penalty_period text CHECK (late_penalty_period IN ('hour', 'day')),
  ADD COLUMN late_penalty_cap numeric(6,2) CHECK (late_penalty_cap > 0 AND late_penalty_cap <= 1000),
  ADD CONSTRAINT classes_late_penalty_check CHECK (
    (late_penalty_unit IS NULL AND late_penalty_amount IS NULL AND late_penalty_period IS NULL AND late_penalty_cap IS NULL)
    OR (late_penalty_unit IS NOT NULL AND late_penalty_amount IS NOT NULL AND late_penalty_period IS NOT NULL AND late_penalty_cap IS NOT NULL
        AND late_penalty_cap >= late_penalty_amount
        AND (late_penalty_unit = 'points' OR late_penalty_cap <= 100)));
GRANT UPDATE (late_penalty_unit, late_penalty_amount, late_penalty_period, late_penalty_cap) ON classes TO kourassa_app;

ALTER TABLE assignment_feedback
  ADD COLUMN points_before numeric(7,3),
  ADD COLUMN late_penalty numeric(7,3);
-- NOT VALID then VALIDATE (the 00133 pattern): assignment_feedback grows with
-- students x assignments, and an inline CHECK scans it under ACCESS EXCLUSIVE.
ALTER TABLE assignment_feedback
  ADD CONSTRAINT assignment_feedback_points_before_check CHECK (points_before >= 0) NOT VALID,
  ADD CONSTRAINT assignment_feedback_late_penalty_check CHECK (late_penalty > 0) NOT VALID,
  ADD CONSTRAINT assignment_feedback_late_penalty_pair_check CHECK ((points_before IS NULL) = (late_penalty IS NULL)) NOT VALID;
ALTER TABLE assignment_feedback VALIDATE CONSTRAINT assignment_feedback_points_before_check;
ALTER TABLE assignment_feedback VALIDATE CONSTRAINT assignment_feedback_late_penalty_check;
ALTER TABLE assignment_feedback VALIDATE CONSTRAINT assignment_feedback_late_penalty_pair_check;
GRANT UPDATE (points_before, late_penalty) ON assignment_feedback TO kourassa_app;

ALTER TABLE student_reminders ADD COLUMN assessment_id uuid REFERENCES assignments (assessment_id) ON DELETE CASCADE;
CREATE INDEX student_reminders_assignment_idx ON student_reminders (assessment_id, member_id, sent_at DESC) WHERE assessment_id IS NOT NULL;

-- +goose Down
DROP INDEX student_reminders_assignment_idx;
ALTER TABLE student_reminders DROP COLUMN assessment_id;
REVOKE UPDATE (points_before, late_penalty) ON assignment_feedback FROM kourassa_app;
ALTER TABLE assignment_feedback DROP CONSTRAINT assignment_feedback_late_penalty_pair_check,
  DROP COLUMN late_penalty, DROP COLUMN points_before;
REVOKE UPDATE (late_penalty_unit, late_penalty_amount, late_penalty_period, late_penalty_cap) ON classes FROM kourassa_app;
ALTER TABLE classes DROP CONSTRAINT classes_late_penalty_check,
  DROP COLUMN late_penalty_cap, DROP COLUMN late_penalty_period, DROP COLUMN late_penalty_amount, DROP COLUMN late_penalty_unit;
