-- Professor management and the audit log view (ROADMAP M0-T16).
--
-- The platform admin reads invites across orgs (a professor's pending
-- invites on the professor page). ROADMAP 2.3 lists invites among the
-- admin's tables; writes stay in the URL-org scope of the invite routes.
-- The audit view filters by actor, hence the index.

-- +goose Up
CREATE POLICY invites_admin_read ON invites FOR SELECT TO kourassa_app
  USING (app_role() = 'platform_admin');

CREATE INDEX audit_log_actor_at_idx ON audit_log (actor_id, at DESC, id DESC);

-- +goose Down
DROP INDEX audit_log_actor_at_idx;
DROP POLICY invites_admin_read ON invites;
