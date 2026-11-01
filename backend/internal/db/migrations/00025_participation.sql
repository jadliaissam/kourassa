-- Participation marks (M1-T16): a professor's +1 or −1 for a student of the
-- class, with an optional quick tag and note, given from the live roster
-- (with the session) or from the student's page (without). Professor-only:
-- never in a student API. Undo and delete remove the row (audited).
-- Spec: docs/specs/participation.md.

-- +goose Up
CREATE TABLE participation_marks (
  id          uuid PRIMARY KEY,
  org_id      uuid NOT NULL,
  class_id    uuid NOT NULL,
  member_id   uuid NOT NULL,
  session_id  uuid,
  value       smallint NOT NULL CHECK (value IN (-1, 1)),
  tag         text CHECK (tag IS NULL OR (value = 1 AND tag IN ('answer', 'question', 'help', 'board'))
                      OR (value = -1 AND tag IN ('chatter', 'phone', 'unprepared', 'disruption'))),
  note        text CHECK (length(note) BETWEEN 1 AND 200),
  created_by  uuid NOT NULL REFERENCES accounts (id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (class_id, org_id) REFERENCES classes (id, org_id),
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id),
  -- An opened session (never planned, so never deleted: the API checks it).
  FOREIGN KEY (session_id, class_id, org_id) REFERENCES attendance_sessions (id, class_id, org_id)
);
CREATE INDEX participation_marks_member_idx ON participation_marks (member_id, created_at DESC, id DESC);
CREATE INDEX participation_marks_class_idx ON participation_marks (class_id, created_at DESC);
CREATE INDEX participation_marks_session_idx ON participation_marks (session_id) WHERE session_id IS NOT NULL;

SELECT app_enable_org_rls('participation_marks');
-- A mark never changes: given, then perhaps deleted.
GRANT SELECT, INSERT, DELETE ON participation_marks TO kourassa_app;

-- +goose Down
DROP TABLE participation_marks;
