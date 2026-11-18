-- Chat moderation (M8-T04a, M8 decision 8). The class's owner mutes a
-- student in the class channel (class_members.chat_muted_at: set while
-- muted; the DM to the professor is unaffected), and a student reports a
-- class-channel message (chat_reports: once per message and reporter, an
-- optional reason, handled by the owner). The owner's deletion of any
-- message needs no schema: the tombstone of 00091 (deleted_by) says who.
-- Spec: docs/specs/chat.md ("Moderation (M8-T04a)").
--
-- RLS: chat_reports has the standard org policy; the owner and reporter
-- filters are in internal/chat's queries.
--
-- Data rights, by cascade only (app_purge_class and app_purge_student are
-- unchanged; referential actions are not subject to row security):
--   * a class purge takes its reports (the class's cascade, and the
--     messages' cascade);
--   * a deleted student's reports go with her account (reporter_id);
--     reports others made about her messages stay, pointing to the
--     tombstones (the text is already gone; the reporter's reason is the
--     reporter's);
--   * a professor's account gone clears handled_by.
-- A muted member keeps chat_muted_at when she moves to the "former"
-- account (harmless: a disabled account never sends).
--
-- Additive: a nullable column and a new table; older binaries never read
-- them.

-- +goose Up
ALTER TABLE class_members ADD COLUMN chat_muted_at timestamptz;
GRANT UPDATE (chat_muted_at) ON class_members TO kourassa_app;

CREATE TABLE chat_reports (
  id          uuid PRIMARY KEY,
  org_id      uuid NOT NULL,
  class_id    uuid NOT NULL,
  message_id  uuid NOT NULL REFERENCES chat_messages (id) ON DELETE CASCADE,
  reporter_id uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  -- Trimmed by the API; NULL when none was given.
  reason      text CHECK (reason IS NULL OR (reason <> '' AND length(reason) <= 300)),
  created_at  timestamptz NOT NULL DEFAULT now(),
  handled_at  timestamptz,
  handled_by  uuid REFERENCES accounts (id) ON DELETE SET NULL,
  -- Once per message and reporter.
  UNIQUE (message_id, reporter_id),
  CHECK (handled_by IS NULL OR handled_at IS NOT NULL),
  FOREIGN KEY (class_id, org_id) REFERENCES classes (id, org_id) ON DELETE CASCADE
);
-- The owner's list of a class's open or handled reports, newest first
-- (keyset on id, a UUIDv7), and the class purge's cascade.
CREATE INDEX chat_reports_class_idx ON chat_reports (class_id, (handled_at IS NULL), id);
-- An account's deletion (both cascades).
CREATE INDEX chat_reports_reporter_idx ON chat_reports (reporter_id);
CREATE INDEX chat_reports_handled_by_idx ON chat_reports (handled_by) WHERE handled_by IS NOT NULL;
SELECT app_enable_org_rls('chat_reports');
GRANT SELECT ON chat_reports TO kourassa_app;
GRANT INSERT (id, org_id, class_id, message_id, reporter_id, reason) ON chat_reports TO kourassa_app;
GRANT UPDATE (handled_at, handled_by) ON chat_reports TO kourassa_app;

-- +goose Down
DROP TABLE chat_reports;
REVOKE UPDATE (chat_muted_at) ON class_members FROM kourassa_app;
ALTER TABLE class_members DROP COLUMN chat_muted_at;
