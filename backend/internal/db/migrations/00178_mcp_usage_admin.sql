-- MCP connector, admin usage dashboard and alerts (MCP-T03,
-- docs/specs/mcp.md "Usage dashboard and alerts").
--
-- mcp_usage_hourly: calls per professor, org, provider and UTC hour, for
-- the dashboard's load chart; upserted with mcp_usage_daily on each call,
-- kept 14 days. Account RLS like mcp_usage_daily (the professor's own
-- rows, plus the platform admin).
--
-- mcp_settings: one switch per alert kind besides the master switch
-- (alerts_enabled) and the reached email (alert_email): the console
-- warning, the weekly "refused on 3 of 7 days" email and the capacity
-- email. global_capacity_per_day NULL now means "the sum of the effective
-- daily quotas of the professors with an active grant", and only once at
-- least 5 professors are connected (0, no alert, before that).
--
-- Definers for the sweeper (no request scope reads every professor's
-- usage): app_mcp_alert_repeated (weekly) and app_mcp_alert_capacity
-- (hourly) record their alert rows and return the new ones, whose emails
-- the caller queues in the same transaction. app_prune_mcp now also sweeps
-- hourly rows after 14 days, daily rows and alerts after 13 months.
-- Additive.

-- +goose Up
CREATE TABLE mcp_usage_hourly (
  account_id  uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  org_id      uuid NOT NULL REFERENCES orgs (id),
  provider_id uuid NOT NULL,
  hour        timestamptz NOT NULL,
  calls       integer NOT NULL DEFAULT 0 CHECK (calls >= 0),
  writes      integer NOT NULL DEFAULT 0 CHECK (writes >= 0),
  errors      integer NOT NULL DEFAULT 0 CHECK (errors >= 0),
  refused     integer NOT NULL DEFAULT 0 CHECK (refused >= 0),
  PRIMARY KEY (account_id, org_id, provider_id, hour)
);
CREATE INDEX mcp_usage_hourly_hour_idx ON mcp_usage_hourly (hour);
ALTER TABLE mcp_usage_hourly ENABLE ROW LEVEL SECURITY;
ALTER TABLE mcp_usage_hourly FORCE ROW LEVEL SECURITY;
CREATE POLICY mcp_usage_hourly_own ON mcp_usage_hourly TO kourassa_app
  USING (account_id = app_account_id())
  WITH CHECK (account_id = app_account_id());
CREATE POLICY mcp_usage_hourly_admin ON mcp_usage_hourly TO kourassa_app
  USING (app_role() = 'platform_admin')
  WITH CHECK (app_role() = 'platform_admin');
GRANT SELECT, INSERT, UPDATE, DELETE ON mcp_usage_hourly TO kourassa_app;

CREATE INDEX mcp_usage_daily_account_day_idx ON mcp_usage_daily (account_id, day);
CREATE INDEX mcp_alerts_unread_idx ON mcp_alerts (created_at) WHERE read_at IS NULL;

ALTER TABLE mcp_settings
  ADD COLUMN alert_warning        boolean NOT NULL DEFAULT true,
  ADD COLUMN alert_repeated_email boolean NOT NULL DEFAULT true,
  ADD COLUMN alert_capacity_email boolean NOT NULL DEFAULT true;

-- The capacity the global alert compares today's calls with: the admin's
-- figure, else the sum of the effective daily quotas of the active
-- professors who have an active grant and whose override does not turn
-- MCP off. 0 when nobody is connected.
-- +goose StatementBegin
CREATE FUNCTION app_mcp_capacity() RETURNS integer
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT coalesce(s.global_capacity_per_day, (
    SELECT CASE WHEN count(*) < 5 THEN 0
      ELSE least(coalesce(sum(coalesce(o.calls_per_day, s.calls_per_day)), 0), 2000000000)::integer END
    FROM accounts a
    LEFT JOIN mcp_limit_overrides o ON o.account_id = a.id
    WHERE a.kind = 'professor' AND a.status = 'active' AND a.org_id IS NULL
      AND coalesce(o.enabled, true)
      AND EXISTS (SELECT 1 FROM mcp_grants g WHERE g.account_id = a.id AND g.revoked_at IS NULL)))
  FROM mcp_settings s
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_mcp_capacity() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_mcp_capacity() TO kourassa_app;

-- The weekly suggestion: from Monday 08:00 (Africa/Casablanca), each
-- professor refused on at least 3 distinct days of the previous week
-- (Monday to Sunday, Casablanca days, any limit) gets one "repeated" alert
-- for this week (window_start: this Monday 00:00 Casablanca; limit_value:
-- the professor's effective daily quota). Nothing before Monday 08:00 or
-- with the alerts off. Returns the alerts it created (at most p_limit; the
-- rest on the next run), week_start being the Monday of the week checked.
-- +goose StatementBegin
CREATE FUNCTION app_mcp_alert_repeated(p_now timestamptz, p_limit integer)
RETURNS TABLE (alert_id uuid, account_id uuid, display_name text, display_name_ar text, refused_days integer, week_start date)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  st mcp_settings;
  wk date := date_trunc('week', p_now AT TIME ZONE 'Africa/Casablanca')::date;
  wk_start timestamptz := wk::timestamp AT TIME ZONE 'Africa/Casablanca';
BEGIN
  SELECT * INTO st FROM mcp_settings;
  IF NOT st.alerts_enabled OR p_now < wk_start + interval '8 hours' THEN
    RETURN;
  END IF;
  RETURN QUERY
  WITH due AS (
    SELECT u.account_id, count(DISTINCT u.day)::integer AS days
    FROM mcp_usage_daily u
    WHERE u.day >= wk - 7 AND u.day < wk AND u.refused > 0
      AND NOT EXISTS (SELECT 1 FROM mcp_alerts x WHERE x.account_id = u.account_id AND x.kind = 'repeated'
        AND x.limit_name = 'day' AND x.window_start = wk_start)
    GROUP BY u.account_id
    HAVING count(DISTINCT u.day) >= 3
    ORDER BY u.account_id
    LIMIT least(greatest(p_limit, 0), 1000)
  ), ins AS (
    INSERT INTO mcp_alerts (id, account_id, kind, limit_name, limit_value, window_start)
    SELECT gen_random_uuid(), d.account_id, 'repeated', 'day',
      coalesce((SELECT o.calls_per_day FROM mcp_limit_overrides o WHERE o.account_id = d.account_id), st.calls_per_day), wk_start
    FROM due d
    ON CONFLICT ON CONSTRAINT mcp_alerts_throttle_key DO NOTHING
    RETURNING mcp_alerts.id, mcp_alerts.account_id
  )
  SELECT i.id, i.account_id, a.display_name, a.display_name_ar, d.days, wk - 7
  FROM ins i JOIN due d ON d.account_id = i.account_id JOIN accounts a ON a.id = i.account_id;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_mcp_alert_repeated(timestamptz, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_mcp_alert_repeated(timestamptz, integer) TO kourassa_app;

-- The global capacity alert: today's counted calls (Casablanca day, calls
-- less refusals, every professor) at or over the warning percent of
-- app_mcp_capacity() record one global alert per Casablanca day (account_id
-- NULL, window_start: the day's start). Returns the alert when it is new, with the
-- figures; nothing with the alerts off or a capacity of 0.
-- +goose StatementBegin
CREATE FUNCTION app_mcp_alert_capacity(p_now timestamptz)
RETURNS TABLE (alert_id uuid, capacity integer, used integer, warn_percent integer, window_start timestamptz)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  st mcp_settings;
  cap integer := app_mcp_capacity();
  n bigint;
  hr timestamptz := date_trunc('day', p_now AT TIME ZONE 'Africa/Casablanca') AT TIME ZONE 'Africa/Casablanca';
BEGIN
  SELECT * INTO st FROM mcp_settings;
  IF NOT st.alerts_enabled OR coalesce(cap, 0) <= 0 THEN
    RETURN;
  END IF;
  SELECT coalesce(sum(u.calls - u.refused), 0) INTO n FROM mcp_usage_daily u
  WHERE u.day = (p_now AT TIME ZONE 'Africa/Casablanca')::date;
  IF n * 100 < cap::bigint * st.alert_warn_percent THEN
    RETURN;
  END IF;
  RETURN QUERY
  INSERT INTO mcp_alerts AS x (id, account_id, kind, limit_name, limit_value, window_start)
  VALUES (gen_random_uuid(), NULL, 'global_capacity', 'capacity_day', cap, hr)
  ON CONFLICT ON CONSTRAINT mcp_alerts_throttle_key DO NOTHING
  RETURNING x.id, cap, least(n, 2000000000)::integer, st.alert_warn_percent, hr;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_mcp_alert_capacity(timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_mcp_alert_capacity(timestamptz) TO kourassa_app;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_prune_mcp(p_limit integer) RETURNS integer
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  lim integer := least(greatest(p_limit, 0), 10000);
  total integer := 0;
  n integer;
BEGIN
  DELETE FROM oauth_auth_requests WHERE id IN (
    SELECT id FROM oauth_auth_requests WHERE expires_at < now() ORDER BY expires_at LIMIT lim);
  GET DIAGNOSTICS n = ROW_COUNT; total := total + n;
  -- Codes stay an hour past their 60 s, so a replay is still recognised.
  DELETE FROM oauth_codes WHERE code_hash IN (
    SELECT code_hash FROM oauth_codes WHERE expires_at < now() - interval '1 hour' ORDER BY expires_at LIMIT lim);
  GET DIAGNOSTICS n = ROW_COUNT; total := total + n;
  -- Rotated and revoked refresh tokens stay until their family's absolute
  -- limit, so a reuse is still recognised.
  DELETE FROM oauth_tokens WHERE id IN (
    SELECT id FROM oauth_tokens WHERE absolute_expires_at < now() ORDER BY absolute_expires_at LIMIT lim);
  GET DIAGNOSTICS n = ROW_COUNT; total := total + n;
  DELETE FROM mcp_sessions WHERE id IN (
    SELECT id FROM mcp_sessions WHERE last_seen_at < now() - interval '24 hours' ORDER BY last_seen_at LIMIT lim);
  GET DIAGNOSTICS n = ROW_COUNT; total := total + n;
  DELETE FROM mcp_usage WHERE (account_id, bucket, window_start) IN (
    SELECT account_id, bucket, window_start FROM mcp_usage WHERE window_start < now() - interval '2 days'
    ORDER BY window_start LIMIT lim);
  GET DIAGNOSTICS n = ROW_COUNT; total := total + n;
  -- Usage history: hours after 14 days, days and alerts after 13 months.
  DELETE FROM mcp_usage_hourly WHERE (account_id, org_id, provider_id, hour) IN (
    SELECT account_id, org_id, provider_id, hour FROM mcp_usage_hourly WHERE hour < now() - interval '14 days'
    ORDER BY hour LIMIT lim);
  GET DIAGNOSTICS n = ROW_COUNT; total := total + n;
  DELETE FROM mcp_usage_daily WHERE (account_id, org_id, day, provider_id, tool) IN (
    SELECT account_id, org_id, day, provider_id, tool FROM mcp_usage_daily
    WHERE day < ((now() AT TIME ZONE 'Africa/Casablanca') - interval '13 months')::date
    ORDER BY day LIMIT lim);
  GET DIAGNOSTICS n = ROW_COUNT; total := total + n;
  DELETE FROM mcp_alerts WHERE id IN (
    SELECT id FROM mcp_alerts WHERE created_at < now() - interval '13 months' ORDER BY created_at LIMIT lim);
  GET DIAGNOSTICS n = ROW_COUNT; total := total + n;
  -- Revoked grants after 13 months (the audit rows stay); their codes,
  -- tokens and sessions go with them.
  DELETE FROM mcp_grants WHERE id IN (
    SELECT id FROM mcp_grants WHERE revoked_at < now() - interval '13 months' ORDER BY revoked_at LIMIT lim);
  GET DIAGNOSTICS n = ROW_COUNT; total := total + n;
  -- Clients no grant names: a DCR registration 30 days old, a cached CIMD
  -- document unused for 30 days.
  DELETE FROM oauth_clients WHERE client_id IN (
    SELECT c.client_id FROM oauth_clients c
    WHERE CASE c.kind
        WHEN 'dcr' THEN c.created_at < now() - interval '30 days'
        ELSE coalesce(c.last_used_at, c.fetched_at, c.created_at) < now() - interval '30 days' END
      AND NOT EXISTS (SELECT 1 FROM mcp_grants g WHERE g.client_id = c.client_id)
    ORDER BY c.created_at LIMIT lim);
  GET DIAGNOSTICS n = ROW_COUNT; total := total + n;
  RETURN total;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_prune_mcp(p_limit integer) RETURNS integer
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  lim integer := least(greatest(p_limit, 0), 10000);
  total integer := 0;
  n integer;
BEGIN
  DELETE FROM oauth_auth_requests WHERE id IN (
    SELECT id FROM oauth_auth_requests WHERE expires_at < now() ORDER BY expires_at LIMIT lim);
  GET DIAGNOSTICS n = ROW_COUNT; total := total + n;
  DELETE FROM oauth_codes WHERE code_hash IN (
    SELECT code_hash FROM oauth_codes WHERE expires_at < now() - interval '1 hour' ORDER BY expires_at LIMIT lim);
  GET DIAGNOSTICS n = ROW_COUNT; total := total + n;
  DELETE FROM oauth_tokens WHERE id IN (
    SELECT id FROM oauth_tokens WHERE absolute_expires_at < now() ORDER BY absolute_expires_at LIMIT lim);
  GET DIAGNOSTICS n = ROW_COUNT; total := total + n;
  DELETE FROM mcp_sessions WHERE id IN (
    SELECT id FROM mcp_sessions WHERE last_seen_at < now() - interval '24 hours' ORDER BY last_seen_at LIMIT lim);
  GET DIAGNOSTICS n = ROW_COUNT; total := total + n;
  DELETE FROM mcp_usage WHERE (account_id, bucket, window_start) IN (
    SELECT account_id, bucket, window_start FROM mcp_usage WHERE window_start < now() - interval '2 days'
    ORDER BY window_start LIMIT lim);
  GET DIAGNOSTICS n = ROW_COUNT; total := total + n;
  DELETE FROM mcp_grants WHERE id IN (
    SELECT id FROM mcp_grants WHERE revoked_at < now() - interval '13 months' ORDER BY revoked_at LIMIT lim);
  GET DIAGNOSTICS n = ROW_COUNT; total := total + n;
  DELETE FROM oauth_clients WHERE client_id IN (
    SELECT c.client_id FROM oauth_clients c
    WHERE CASE c.kind
        WHEN 'dcr' THEN c.created_at < now() - interval '30 days'
        ELSE coalesce(c.last_used_at, c.fetched_at, c.created_at) < now() - interval '30 days' END
      AND NOT EXISTS (SELECT 1 FROM mcp_grants g WHERE g.client_id = c.client_id)
    ORDER BY c.created_at LIMIT lim);
  GET DIAGNOSTICS n = ROW_COUNT; total := total + n;
  RETURN total;
END
$$;
-- +goose StatementEnd
DROP FUNCTION app_mcp_alert_capacity(timestamptz);
DROP FUNCTION app_mcp_alert_repeated(timestamptz, integer);
DROP FUNCTION app_mcp_capacity();
ALTER TABLE mcp_settings DROP COLUMN alert_capacity_email, DROP COLUMN alert_repeated_email, DROP COLUMN alert_warning;
DROP INDEX mcp_alerts_unread_idx;
DROP INDEX mcp_usage_daily_account_day_idx;
DROP TABLE mcp_usage_hourly;
