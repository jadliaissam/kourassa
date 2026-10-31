-- Professors' feedback (M1-T24): the page and app version they were on,
-- their text and an optional screenshot (a feedback_screenshot file),
-- emailed to the platform admins and listed for them with a "handled"
-- toggle. Org-scoped (org RLS); the platform admin reads every org's
-- (ROADMAP 2.3 lists feedback among the admin's tables) and marks one
-- handled in the row's org scope. Spec: docs/specs/feedback.md.

-- +goose Up
CREATE TABLE feedback (
  id         uuid PRIMARY KEY,
  org_id     uuid NOT NULL REFERENCES orgs (id),
  account_id uuid NOT NULL REFERENCES accounts (id),
  page       text NOT NULL CHECK (length(page) BETWEEN 1 AND 500),
  app_sha    text NOT NULL CHECK (length(app_sha) <= 64),
  body       text NOT NULL CHECK (length(body) BETWEEN 1 AND 4000),
  file_id    uuid REFERENCES files (id),
  created_at timestamptz NOT NULL DEFAULT now(),
  handled_at timestamptz,
  handled_by uuid REFERENCES accounts (id),
  CHECK ((handled_at IS NULL) = (handled_by IS NULL))
);
-- The admin list, newest first, open ones apart.
CREATE INDEX feedback_created_idx ON feedback (created_at DESC, id DESC);
CREATE INDEX feedback_open_idx ON feedback (created_at DESC, id DESC) WHERE handled_at IS NULL;

SELECT app_enable_org_rls('feedback');
CREATE POLICY feedback_admin_read ON feedback FOR SELECT TO kourassa_app
  USING (app_role() = 'platform_admin');
-- Within the org, a row is its author's or the platform admin's: students
-- and other professors neither read nor write it (the routes already say so;
-- RLS backs them). Only the platform admin changes the handled state.
CREATE POLICY feedback_own ON feedback AS RESTRICTIVE TO kourassa_app
  USING (account_id = app_account_id() OR app_role() = 'platform_admin')
  WITH CHECK (account_id = app_account_id() OR app_role() = 'platform_admin');
CREATE POLICY feedback_handled_admin ON feedback AS RESTRICTIVE FOR UPDATE TO kourassa_app
  USING (app_role() = 'platform_admin');

-- Never deleted by requests; only the handled state changes.
GRANT SELECT, INSERT ON feedback TO kourassa_app;
GRANT UPDATE (handled_at, handled_by) ON feedback TO kourassa_app;

-- +goose Down
DROP TABLE feedback;
