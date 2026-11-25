-- Project meetings with agenda and minutes (M12-T03a). Spec: docs/specs/projects.md "Meetings (M12-T03a)".
--
-- project_meetings: meetings with scheduled timestamp, optional location,
-- agenda, minutes, and lifecycle state ('scheduled', 'held', 'cancelled').
-- Org-scoped (org RLS), cascading on project deletion. created_by references
-- the professor account (NO ACTION; not_student in student merge/purge).
--
-- Additive: new table and indexes only.

-- +goose Up
CREATE TABLE project_meetings (
  id           uuid PRIMARY KEY,
  org_id       uuid NOT NULL,
  project_id   uuid NOT NULL,
  title        text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
  scheduled_at timestamptz NOT NULL,
  location     text NOT NULL DEFAULT '' CHECK (length(location) <= 200),
  agenda_md    text NOT NULL DEFAULT '' CHECK (length(agenda_md) <= 10000),
  minutes_md   text NOT NULL DEFAULT '' CHECK (length(minutes_md) <= 20000),
  state        text NOT NULL DEFAULT 'scheduled' CHECK (state IN ('scheduled', 'held', 'cancelled')),
  created_by   uuid NOT NULL REFERENCES accounts (id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (project_id, org_id) REFERENCES projects (id, org_id) ON DELETE CASCADE
);
CREATE INDEX project_meetings_project_idx ON project_meetings (project_id, scheduled_at DESC, id DESC);
SELECT app_enable_org_rls('project_meetings');
-- No org_id, project_id, or created_by change.
GRANT SELECT, INSERT, DELETE ON project_meetings TO kourassa_app;
GRANT UPDATE (title, scheduled_at, location, agenda_md, minutes_md, state, updated_at)
  ON project_meetings TO kourassa_app;

-- +goose Down
DROP TABLE project_meetings;
