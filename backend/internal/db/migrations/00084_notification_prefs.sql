-- Email preferences of the notifications (M7-T01d1). The bell always gets
-- everything; email is a per-account switch per category. A missing row
-- means the category's default (app_email_default): announcements, grades
-- and absence alerts on; activity and join requests off. Spec:
-- docs/specs/notifications.md (Email).
--
-- RLS: an account reads and writes its own rows only. The producers ask
-- through app_email_wanted (a definer) which of their recipients want an
-- email for a category: it returns account ids only, never the rows.
-- A deleted account takes its rows with it (ON DELETE CASCADE).
-- Additive.

-- +goose Up
CREATE TABLE notification_prefs (
  account_id uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  category   text NOT NULL CHECK (category IN ('announcements', 'grades', 'absence', 'activity', 'join_requests')),
  email      boolean NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (account_id, category)
);

ALTER TABLE notification_prefs ENABLE ROW LEVEL SECURITY;
ALTER TABLE notification_prefs FORCE ROW LEVEL SECURITY;
CREATE POLICY notification_prefs_own ON notification_prefs TO kourassa_app
  USING (account_id = app_account_id())
  WITH CHECK (account_id = app_account_id());
-- The definer app_email_wanted reads the table as its owner (FORCE RLS);
-- like read_only_lookup (00030), this keeps it working if the owner is ever
-- a plain role (otherwise every switch would silently read as its default).
CREATE POLICY prefs_lookup ON notification_prefs FOR SELECT TO CURRENT_USER USING (true);
GRANT SELECT, INSERT ON notification_prefs TO kourassa_app;
GRANT UPDATE (email, updated_at) ON notification_prefs TO kourassa_app;

-- The default of a category when the account has no row.
-- +goose StatementBegin
CREATE FUNCTION app_email_default(p_category text) RETURNS boolean
LANGUAGE sql IMMUTABLE SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT p_category IN ('announcements', 'grades', 'absence')
$$;
-- +goose StatementEnd

-- Which of p_accounts (at most 2,000 read; notify sends in chunks) want an
-- email for p_category:
-- their row's switch, else the default. Ids only, sorted.
-- +goose StatementBegin
CREATE FUNCTION app_email_wanted(p_accounts uuid[], p_category text)
RETURNS TABLE (account_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT DISTINCT a.id FROM unnest(p_accounts[1:2000]) AS a (id)
  LEFT JOIN notification_prefs p ON p.account_id = a.id AND p.category = p_category
  WHERE a.id IS NOT NULL AND coalesce(p.email, app_email_default(p_category))
  ORDER BY a.id
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_email_wanted(uuid[], text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_email_wanted(uuid[], text) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_email_wanted(uuid[], text);
DROP FUNCTION app_email_default(text);
DROP TABLE notification_prefs;
