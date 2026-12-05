-- The professor's manual close of an assignment (owner request 2026-12-05).
-- Spec: docs/specs/assignments.md "Manual close".
--
-- assignments.closed_at: when the class's owner closed the assignment by
-- hand (NULL: never). The close also moves the column's due date
-- (assessments.closes_at) to that instant when it was still ahead, so the
-- gradebook, the stats, the calendar and the student's page read it as past
-- due. closed_at is what ends late work under the class's late-penalty
-- rule (UX9-T01s): a closed assignment takes a save only inside the
-- student's own running extension.
--
-- RLS: the table's org policy is unchanged. Additive: one nullable column;
-- an older binary never reads it.

-- +goose Up
ALTER TABLE assignments ADD COLUMN closed_at timestamptz;
GRANT UPDATE (closed_at) ON assignments TO kourassa_app;

-- +goose Down
REVOKE UPDATE (closed_at) ON assignments FROM kourassa_app;
ALTER TABLE assignments DROP COLUMN closed_at;
