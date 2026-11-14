-- Per-student extensions of an assignment (M5-T02c): the class's owner
-- extends an assignment for one student until a date. Until then that
-- student's saves are taken although the due date has passed for everyone
-- else, and their empty cell of the gradebook is not missing yet. One per
-- assignment and member, deleted with its assignment (its column's cascade)
-- or its member (the class's purge; a pending member's deletion by the
-- student's purge). The student's deletion keeps it with the "former"
-- member, like a lab's reopen (a disabled account never saves).
-- app_purge_student and app_purge_class are unchanged. Spec:
-- docs/specs/assignments.md (Per-student extensions). Additive.

-- +goose Up
CREATE TABLE assignment_extensions (
  assessment_id uuid NOT NULL,
  member_id     uuid NOT NULL,
  org_id        uuid NOT NULL,
  class_id      uuid NOT NULL,
  -- Saves are taken before this instant (or the due date, the later one).
  until         timestamptz NOT NULL,
  -- The professor who granted it (an account id; the audit log has the rest).
  granted_by    uuid NOT NULL,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (assessment_id, member_id),
  FOREIGN KEY (assessment_id) REFERENCES assignments (assessment_id) ON DELETE CASCADE,
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id) ON DELETE CASCADE
);
CREATE INDEX assignment_extensions_member_idx ON assignment_extensions (member_id);
-- The gradebook reads a class's extensions.
CREATE INDEX assignment_extensions_class_idx ON assignment_extensions (class_id);
SELECT app_enable_org_rls('assignment_extensions');
GRANT SELECT, INSERT, DELETE ON assignment_extensions TO kourassa_app;
GRANT UPDATE (until, granted_by, updated_at) ON assignment_extensions TO kourassa_app;

-- The purges (definers) reach the table through the cascades: the class's
-- (its assignments and members), the student's (a pending member it deletes).
CREATE POLICY purge_class ON assignment_extensions TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_student ON assignment_extensions TO CURRENT_USER USING (true) WITH CHECK (true);

-- +goose Down
DROP POLICY purge_student ON assignment_extensions;
DROP POLICY purge_class ON assignment_extensions;
DROP TABLE assignment_extensions;
