-- Feedback on project report versions (M12-T05a).
-- Spec: docs/specs/projects.md "Report feedback (M12-T05a)".
--
-- project_report_feedback: immutable supervisor feedback entries on a specific
-- report version, org-scoped (org RLS), cascading on report/project deletion.
-- author_id references accounts (id) (NO ACTION; professor-only).
--
-- Additive: new table, indexes, RLS policy.

-- +goose Up
CREATE TABLE project_report_feedback (
  id         uuid PRIMARY KEY,
  org_id     uuid NOT NULL,
  project_id uuid NOT NULL,
  report_id  uuid NOT NULL,
  author_id  uuid NOT NULL REFERENCES accounts (id),
  status     text NOT NULL CHECK (status IN ('approved', 'needs_revision', 'commented')),
  comment_md text NOT NULL DEFAULT '' CHECK (length(comment_md) <= 10000),
  created_at timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (report_id, project_id, org_id) REFERENCES project_reports (id, project_id, org_id) ON DELETE CASCADE
);
CREATE INDEX project_report_feedback_report_created_idx ON project_report_feedback (report_id, created_at DESC, id DESC);
CREATE INDEX project_report_feedback_project_created_idx ON project_report_feedback (project_id, created_at DESC);
SELECT app_enable_org_rls('project_report_feedback');
-- Immutable feedback entries: no UPDATE or DELETE for kourassa_app.
GRANT SELECT, INSERT ON project_report_feedback TO kourassa_app;

-- +goose Down
DROP TABLE project_report_feedback;
