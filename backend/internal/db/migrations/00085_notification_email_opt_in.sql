-- Every notification email behind a switch, all off by default (owner,
-- 2026-11-15; M7-T01d3). Two more categories: a student's join decisions
-- (join_decisions) and a professor's notice before an archived class is
-- purged (purge_notices); a justification decision follows the student's
-- absence switch. app_email_default now says off for every category.
-- Spec: docs/specs/notifications.md (Email).
--
-- Widens a check and replaces a function: the old binary only writes
-- categories the new check still allows. Additive.

-- +goose Up
ALTER TABLE notification_prefs DROP CONSTRAINT notification_prefs_category_check;
ALTER TABLE notification_prefs ADD CONSTRAINT notification_prefs_category_check
  CHECK (category IN ('announcements', 'grades', 'absence', 'activity', 'join_requests', 'join_decisions', 'purge_notices'));

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_email_default(p_category text) RETURNS boolean
LANGUAGE sql IMMUTABLE SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT false
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_email_default(p_category text) RETURNS boolean
LANGUAGE sql IMMUTABLE SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT p_category IN ('announcements', 'grades', 'absence')
$$;
-- +goose StatementEnd
DELETE FROM notification_prefs WHERE category IN ('join_decisions', 'purge_notices');
ALTER TABLE notification_prefs DROP CONSTRAINT notification_prefs_category_check;
ALTER TABLE notification_prefs ADD CONSTRAINT notification_prefs_category_check
  CHECK (category IN ('announcements', 'grades', 'absence', 'activity', 'join_requests'));
