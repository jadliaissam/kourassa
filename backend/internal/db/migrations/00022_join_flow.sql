-- The join flow (M1-T05): a student asks to join a class with its code; the
-- membership is pending (or active when the class approves automatically)
-- until the professor approves or rejects it. A rejected student may ask
-- again; a removed one may not. Spec: docs/specs/class-members.md.

-- +goose Up
ALTER TABLE class_members DROP CONSTRAINT class_members_status_check;
ALTER TABLE class_members ADD CONSTRAINT class_members_status_check CHECK (status IN ('pending', 'active', 'removed', 'rejected'));

-- A student writes only their own membership (the join route); the org
-- policy alone would let a student's scope write a classmate's row.
CREATE POLICY class_members_student_own ON class_members AS RESTRICTIVE FOR INSERT TO kourassa_app
  WITH CHECK (app_role() IS DISTINCT FROM 'student' OR account_id = app_account_id());
CREATE POLICY class_members_student_own_update ON class_members AS RESTRICTIVE FOR UPDATE TO kourassa_app
  USING (app_role() IS DISTINCT FROM 'student' OR account_id = app_account_id())
  WITH CHECK (app_role() IS DISTINCT FROM 'student' OR account_id = app_account_id());

-- Asking again (after a rejection) dates the request anew.
GRANT UPDATE (joined_at) ON class_members TO kourassa_app;

-- The professor's queue: a class's pending requests.
CREATE INDEX class_members_pending_idx ON class_members (class_id, joined_at) WHERE status = 'pending';

-- +goose Down
-- Rejected requests become removed, so those students cannot ask again
-- (accepted for a rollback).
REVOKE UPDATE (joined_at) ON class_members FROM kourassa_app;
DROP INDEX class_members_pending_idx;
DROP POLICY class_members_student_own_update ON class_members;
DROP POLICY class_members_student_own ON class_members;
UPDATE class_members SET status = 'removed' WHERE status = 'rejected';
ALTER TABLE class_members DROP CONSTRAINT class_members_status_check;
ALTER TABLE class_members ADD CONSTRAINT class_members_status_check CHECK (status IN ('pending', 'active', 'removed'));
