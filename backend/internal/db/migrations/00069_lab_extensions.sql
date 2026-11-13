-- Per-student reopen (M4-T06): the class's owner reopens a lab (live or
-- normal, usually closed or past its due date) for one student until a date.
-- Until then that student's saves are taken although the lab is closed for
-- everyone else, and a live lab's presence rule is lifted for them (an
-- excused absence). One per lab and member, deleted with its lab or its
-- member (the class's purge; a pending member's deletion by the student's
-- purge). The student's deletion keeps it with the "former" member, like
-- their attendance (a disabled account never saves). app_purge_student is
-- unchanged. Spec: docs/specs/labs.md (Per-student reopen). Additive.

-- +goose Up
CREATE TABLE lab_extensions (
  lab_id     uuid NOT NULL,
  member_id  uuid NOT NULL,
  org_id     uuid NOT NULL,
  class_id   uuid NOT NULL,
  -- Saves are taken before this instant.
  until      timestamptz NOT NULL,
  -- The professor who granted it (an account id; the audit log has the rest).
  granted_by uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (lab_id, member_id),
  FOREIGN KEY (lab_id, class_id, org_id) REFERENCES labs (id, class_id, org_id) ON DELETE CASCADE,
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id) ON DELETE CASCADE
);
CREATE INDEX lab_extensions_member_idx ON lab_extensions (member_id);
SELECT app_enable_org_rls('lab_extensions');
GRANT SELECT, INSERT, DELETE ON lab_extensions TO kourassa_app;
GRANT UPDATE (until, granted_by, updated_at) ON lab_extensions TO kourassa_app;

-- The purges (definers) reach the table through the cascades: the class's
-- (its labs and members), the student's (a pending member it deletes).
CREATE POLICY purge_class ON lab_extensions TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_student ON lab_extensions TO CURRENT_USER USING (true) WITH CHECK (true);

-- +goose Down
DROP POLICY purge_student ON lab_extensions;
DROP POLICY purge_class ON lab_extensions;
DROP TABLE lab_extensions;
