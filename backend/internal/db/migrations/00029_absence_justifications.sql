-- Absence justifications (M1-T21): a student justifies their own absent or
-- late record (a file and/or a note); the class's professor approves (the
-- record becomes excused) or rejects; the student is emailed. One pending
-- per record; a rejected one can be followed by a new one.
-- Spec: docs/specs/attendance.md.

-- +goose Up
CREATE TABLE absence_justifications (
  id             uuid PRIMARY KEY,
  org_id         uuid NOT NULL,
  class_id       uuid NOT NULL,
  session_id     uuid NOT NULL,
  member_id      uuid NOT NULL,
  file_id        uuid REFERENCES files (id),
  note           text CHECK (length(note) BETWEEN 1 AND 1000),
  status         text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected')),
  decided_by     uuid REFERENCES accounts (id),
  decided_at     timestamptz,
  decision_note  text CHECK (length(decision_note) BETWEEN 1 AND 500),
  created_at     timestamptz NOT NULL DEFAULT now(),
  CHECK (file_id IS NOT NULL OR note IS NOT NULL),
  CHECK ((status = 'pending') = (decided_at IS NULL)),
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id),
  FOREIGN KEY (session_id, class_id, org_id) REFERENCES attendance_sessions (id, class_id, org_id),
  FOREIGN KEY (session_id, member_id) REFERENCES attendance_records (session_id, member_id)
);
CREATE UNIQUE INDEX absence_justifications_one_pending ON absence_justifications (session_id, member_id) WHERE status = 'pending';
CREATE INDEX absence_justifications_class_idx ON absence_justifications (class_id, status, created_at DESC);
CREATE INDEX absence_justifications_member_idx ON absence_justifications (member_id, created_at DESC);
CREATE INDEX absence_justifications_file_idx ON absence_justifications (file_id) WHERE file_id IS NOT NULL;

SELECT app_enable_org_rls('absence_justifications');
GRANT SELECT, INSERT ON absence_justifications TO kourassa_app;
GRANT UPDATE (status, decided_by, decided_at, decision_note) ON absence_justifications TO kourassa_app;

-- +goose Down
DROP TABLE absence_justifications;
