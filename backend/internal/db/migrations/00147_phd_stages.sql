-- Thesis stages for PhD supervision (M13-T02a).
-- Spec: docs/specs/phd.md "Thesis stages (M13-T02a)".
--
-- phd_stages: ordered thesis stages with optional calendar due dates per PhD
-- record. Org-scoped (org RLS), cascading on PhD record deletion. created_by
-- references the supervisor account (NO ACTION; not_student in student
-- merge/purge).
--
-- Additive: new table and index only.

-- +goose Up
CREATE TABLE phd_stages (
  id             uuid PRIMARY KEY,
  org_id         uuid NOT NULL,
  phd_id         uuid NOT NULL,
  title          text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
  description_md text NOT NULL DEFAULT '' CHECK (length(description_md) <= 10000),
  status         text NOT NULL DEFAULT 'todo' CHECK (status IN ('todo', 'in_progress', 'done')),
  due_on         date,
  position       integer NOT NULL CHECK (position >= 0),
  completed_at   timestamptz,
  created_by     uuid NOT NULL REFERENCES accounts (id),
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  CHECK ((status = 'done') = (completed_at IS NOT NULL)),
  FOREIGN KEY (phd_id, org_id) REFERENCES phd_records (id, org_id) ON DELETE CASCADE
);
CREATE INDEX phd_stages_phd_idx ON phd_stages (phd_id, position, id);
SELECT app_enable_org_rls('phd_stages');
-- No org_id, phd_id, or created_by change by kourassa_app.
GRANT SELECT, INSERT, DELETE ON phd_stages TO kourassa_app;
GRANT UPDATE (title, description_md, status, due_on, position, completed_at, updated_at)
  ON phd_stages TO kourassa_app;

-- +goose Down
DROP TABLE phd_stages;
