-- The professor's private note on a student of a class (M1-T20): at most
-- 2000 characters, one per class member, never in a student API.
-- Spec: docs/specs/class-members.md.

-- +goose Up
CREATE TABLE member_notes (
  member_id  uuid PRIMARY KEY,
  org_id     uuid NOT NULL,
  class_id   uuid NOT NULL,
  body       text NOT NULL CHECK (length(body) BETWEEN 1 AND 2000),
  updated_by uuid NOT NULL REFERENCES accounts (id),
  updated_at timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id) ON DELETE CASCADE
);
SELECT app_enable_org_rls('member_notes');
GRANT SELECT, INSERT, DELETE ON member_notes TO kourassa_app;
GRANT UPDATE (body, updated_by, updated_at) ON member_notes TO kourassa_app;

-- +goose Down
DROP TABLE member_notes;
