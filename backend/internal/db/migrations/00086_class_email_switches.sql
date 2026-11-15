-- The professor's per-class switches for the notification emails to the
-- class's students (owner, 2026-11-15; M7-T01d4; ROADMAP §2.9 rule 12): a
-- student is emailed about a class event only when the class's switch for
-- the category is on and the student's own (notification_prefs) is on
-- (grades: and the org's grade_email_enabled). All off by default. The
-- professor's own categories (join_requests, a professor's absence) stay
-- per account. Reuses the classes' org RLS; the owner filter is in the
-- route's query. Spec: docs/specs/notifications.md (Email).
--
-- Additive: new columns with a default; the old binary never reads them.

-- +goose Up
ALTER TABLE classes
  ADD COLUMN email_announcements  boolean NOT NULL DEFAULT false,
  ADD COLUMN email_grades         boolean NOT NULL DEFAULT false,
  ADD COLUMN email_absence        boolean NOT NULL DEFAULT false,
  ADD COLUMN email_activity       boolean NOT NULL DEFAULT false,
  ADD COLUMN email_join_decisions boolean NOT NULL DEFAULT false;
GRANT UPDATE (email_announcements, email_grades, email_absence, email_activity, email_join_decisions) ON classes TO kourassa_app;

-- +goose Down
REVOKE UPDATE (email_announcements, email_grades, email_absence, email_activity, email_join_decisions) ON classes FROM kourassa_app;
ALTER TABLE classes
  DROP COLUMN email_announcements,
  DROP COLUMN email_grades,
  DROP COLUMN email_absence,
  DROP COLUMN email_activity,
  DROP COLUMN email_join_decisions;
