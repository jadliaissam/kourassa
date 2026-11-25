-- Project milestones (M12-T02a). Spec: docs/specs/projects.md "Milestones (M12-T02a)".
--
-- project_milestones: ordered milestones with optional deadlines per project.
-- Org-scoped (org RLS), cascading on project deletion. created_by references
-- the professor account (NO ACTION; not_student in student merge/purge).
--
-- Additive: new table and indexes only.

-- +goose Up
CREATE TABLE project_milestones (
  id             uuid PRIMARY KEY,
  org_id         uuid NOT NULL,
  project_id     uuid NOT NULL,
  title          text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
  description_md text NOT NULL DEFAULT '' CHECK (length(description_md) <= 10000),
  due_at         timestamptz,
  position       integer NOT NULL CHECK (position >= 0),
  status         text NOT NULL DEFAULT 'todo' CHECK (status IN ('todo', 'in_progress', 'done')),
  completed_at   timestamptz,
  created_by     uuid NOT NULL REFERENCES accounts (id),
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  CHECK ((status = 'done') = (completed_at IS NOT NULL)),
  FOREIGN KEY (project_id, org_id) REFERENCES projects (id, org_id) ON DELETE CASCADE
);
CREATE INDEX project_milestones_project_idx ON project_milestones (project_id, position, id);
SELECT app_enable_org_rls('project_milestones');
-- No org_id, project_id, or created_by change.
GRANT SELECT, INSERT, DELETE ON project_milestones TO kourassa_app;
GRANT UPDATE (title, description_md, due_at, position, status, completed_at, updated_at)
  ON project_milestones TO kourassa_app;

-- +goose Down
DROP TABLE project_milestones;
