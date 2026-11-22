-- Student reminders (UX4-T05s, docs/specs/student-profile.md). One row per
-- reminder a professor sent to a student of a class from the student's profile:
-- the base of the once-a-day rule per student (a rolling 24 hours) and of the
-- professor's daily allowance. Ids only, no text, no personal data.
-- Org RLS. Additive. The member's composite key cascades like every record of
-- a membership (a member's deletion, a class purge and a merge follow it). A row
-- matters for 24 hours only. sent_by is a professor.

-- +goose Up
CREATE TABLE student_reminders (
  id        uuid PRIMARY KEY,
  org_id    uuid NOT NULL,
  class_id  uuid NOT NULL,
  member_id uuid NOT NULL,
  sent_by   uuid NOT NULL REFERENCES accounts (id),
  sent_at   timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id) ON DELETE CASCADE
);
-- The last reminder of a student; the professor's last day.
CREATE INDEX student_reminders_member_idx ON student_reminders (member_id, sent_at DESC);
CREATE INDEX student_reminders_sender_idx ON student_reminders (sent_by, org_id, sent_at);

SELECT app_enable_org_rls('student_reminders');
GRANT SELECT, INSERT ON student_reminders TO kourassa_app;

-- +goose Down
DROP TABLE student_reminders;
