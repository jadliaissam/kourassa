-- The platform admin's MCP usage dashboard and alerts (MCP-T03,
-- docs/specs/mcp.md "Usage dashboard and alerts"). Every query runs in the
-- platform admin's scope and reads every professor's rows through the
-- tables' admin clause; days are Africa/Casablanca days, hours UTC hours.

-- name: McpUsageTotals :one
-- scope-exempt: the platform admin's totals across professors (admin clause)
SELECT coalesce(sum(calls), 0)::bigint AS calls, coalesce(sum(writes), 0)::bigint AS writes,
  coalesce(sum(errors), 0)::bigint AS errors, coalesce(sum(refused), 0)::bigint AS refused,
  count(DISTINCT account_id) FILTER (WHERE calls > 0)::integer AS active_professors
FROM mcp_usage_daily
WHERE day BETWEEN @from_day::date AND @to_day::date;

-- name: McpConnectedCounts :one
-- scope-exempt: the platform admin counts every active grant (admin clause)
SELECT count(DISTINCT account_id)::integer AS professors, count(*)::integer AS grants
FROM mcp_grants WHERE revoked_at IS NULL;

-- name: McpUsageHourlySeries :many
-- scope-exempt: the platform admin's load chart across professors (admin clause)
SELECT hour, sum(calls)::bigint AS calls, sum(writes)::bigint AS writes, sum(errors)::bigint AS errors, sum(refused)::bigint AS refused
FROM mcp_usage_hourly
WHERE hour >= @from_at::timestamptz AND hour < @to_at::timestamptz
GROUP BY hour
ORDER BY hour
LIMIT 800;

-- name: McpUsageDailySeries :many
-- scope-exempt: the platform admin's daily series across professors, or one professor's (admin clause)
SELECT day, sum(calls)::bigint AS calls, sum(writes)::bigint AS writes, sum(errors)::bigint AS errors, sum(refused)::bigint AS refused
FROM mcp_usage_daily
WHERE day BETWEEN @from_day::date AND @to_day::date
  AND (sqlc.narg(account_id)::uuid IS NULL OR account_id = sqlc.narg(account_id)::uuid)
GROUP BY day
ORDER BY day
LIMIT 400;

-- name: McpUsageByProvider :many
-- scope-exempt: the platform admin's split by provider across professors (admin clause)
SELECT u.provider_id, p.name AS provider_name, sum(u.calls)::bigint AS calls, sum(u.writes)::bigint AS writes,
  sum(u.errors)::bigint AS errors, sum(u.refused)::bigint AS refused, count(DISTINCT u.account_id)::integer AS professors
FROM mcp_usage_daily u
LEFT JOIN mcp_providers p ON p.id = u.provider_id
WHERE u.day BETWEEN @from_day::date AND @to_day::date
GROUP BY u.provider_id, p.name
ORDER BY sum(u.calls) DESC, u.provider_id
LIMIT 100;

-- The professors table: every professor with an active grant or usage in
-- the range, by load (today's counted calls as a share of the effective
-- daily quota, in basis points), then today's calls, then id (all
-- descending; the keyset is the three). calls_today and writes_hour are the
-- quota counters (refused calls are not counted there); refused_today and
-- calls_range come from the daily usage (refused calls included in calls).
-- name: McpUsageProfessors :many
-- scope-exempt: the platform admin's table across professors (admin clause)
WITH st AS (
  SELECT * FROM mcp_settings WHERE id
), w AS (
  SELECT (now() AT TIME ZONE 'Africa/Casablanca')::date AS today,
    (date_trunc('day', now() AT TIME ZONE 'Africa/Casablanca') AT TIME ZONE 'Africa/Casablanca') AS day_start,
    date_trunc('hour', now()) AS hour_start
), pro AS (
  SELECT g.account_id FROM mcp_grants g WHERE g.revoked_at IS NULL
  UNION
  SELECT u.account_id FROM mcp_usage_daily u WHERE u.day BETWEEN @from_day::date AND @to_day::date
), r AS (
  SELECT a.id, app_name(a.display_name, a.display_name_ar) AS name,
    coalesce(app_alt_name(a.display_name, a.display_name_ar), '')::text AS alt_name, a.email,
    coalesce((SELECT m.count FROM mcp_usage m WHERE m.account_id = a.id AND m.bucket = 'day' AND m.window_start = w.day_start), 0)::integer AS calls_today,
    coalesce((SELECT m.count FROM mcp_usage m WHERE m.account_id = a.id AND m.bucket = 'writes_hour' AND m.window_start = w.hour_start), 0)::integer AS writes_hour,
    coalesce((SELECT sum(u.refused) FROM mcp_usage_daily u WHERE u.account_id = a.id AND u.day = w.today), 0)::integer AS refused_today,
    coalesce((SELECT sum(u.calls) FROM mcp_usage_daily u WHERE u.account_id = a.id
      AND u.day BETWEEN @from_day::date AND @to_day::date), 0)::bigint AS calls_range,
    lc.last_call_at,
    coalesce(o.calls_per_day, st.calls_per_day)::integer AS eff_day
  FROM pro
  JOIN accounts a ON a.id = pro.account_id AND a.kind = 'professor' AND a.org_id IS NULL
  CROSS JOIN st CROSS JOIN w
  LEFT JOIN mcp_limit_overrides o ON o.account_id = a.id
  LEFT JOIN LATERAL (SELECT g.last_used_at AS last_call_at FROM mcp_grants g WHERE g.account_id = a.id
    ORDER BY g.last_used_at DESC NULLS LAST LIMIT 1) lc ON true
), k AS (
  SELECT r.*, (CASE WHEN r.eff_day > 0 THEN r.calls_today::bigint * 10000 / r.eff_day
    WHEN r.calls_today > 0 OR r.refused_today > 0 THEN 10000 ELSE 0 END)::bigint AS load_bp
  FROM r
)
SELECT k.id, k.name, k.alt_name, k.email, k.calls_today, k.writes_hour, k.refused_today, k.calls_range, k.last_call_at, k.load_bp
FROM k
WHERE sqlc.narg(after_id)::uuid IS NULL
  OR (k.load_bp, k.calls_today, k.id) < (sqlc.narg(after_load)::bigint, sqlc.narg(after_calls)::integer, sqlc.narg(after_id)::uuid)
ORDER BY k.load_bp DESC, k.calls_today DESC, k.id DESC
LIMIT @lim;

-- The orgs and providers of a page of professors: their active grants'
-- orgs and providers, and the orgs of their usage in the range.
-- name: McpProfessorsOrgs :many
-- scope-exempt: the platform admin reads the professors' grants and usage across orgs (admin clause)
SELECT x.account_id, x.org_id, o.name AS org_name FROM (
  SELECT g.account_id, g.org_id FROM mcp_grants g WHERE g.account_id = ANY(@ids::uuid[]) AND g.revoked_at IS NULL
  UNION
  SELECT u.account_id, u.org_id FROM mcp_usage_daily u WHERE u.account_id = ANY(@ids::uuid[])
    AND u.day BETWEEN @from_day::date AND @to_day::date
) x JOIN orgs o ON o.id = x.org_id
ORDER BY x.account_id, lower(o.name), o.id
LIMIT 2000;

-- name: McpProfessorsProviders :many
-- scope-exempt: the platform admin reads the professors' active grants (admin clause)
SELECT DISTINCT g.account_id, p.id AS provider_id, p.name AS provider_name
FROM mcp_grants g JOIN mcp_providers p ON p.id = g.provider_id
WHERE g.account_id = ANY(@ids::uuid[]) AND g.revoked_at IS NULL
ORDER BY g.account_id, p.name, p.id
LIMIT 2000;

-- name: McpProfessorToday :one
-- scope-exempt: the platform admin reads one professor's counters (account_id; admin clause)
WITH w AS (
  SELECT (now() AT TIME ZONE 'Africa/Casablanca')::date AS today,
    (date_trunc('day', now() AT TIME ZONE 'Africa/Casablanca') AT TIME ZONE 'Africa/Casablanca') AS day_start,
    date_trunc('hour', now()) AS hour_start
)
SELECT
  coalesce((SELECT m.count FROM mcp_usage m WHERE m.account_id = @account_id AND m.bucket = 'day' AND m.window_start = w.day_start), 0)::integer AS calls_today,
  coalesce((SELECT m.count FROM mcp_usage m WHERE m.account_id = @account_id AND m.bucket = 'writes_hour' AND m.window_start = w.hour_start), 0)::integer AS writes_hour,
  coalesce((SELECT sum(u.refused) FROM mcp_usage_daily u WHERE u.account_id = @account_id AND u.day = w.today), 0)::integer AS refused_today
FROM w;

-- name: McpProfessorTools :many
-- scope-exempt: the platform admin reads one professor's usage across orgs (account_id; admin clause)
SELECT tool, sum(calls)::bigint AS calls, sum(writes)::bigint AS writes, sum(errors)::bigint AS errors, sum(refused)::bigint AS refused
FROM mcp_usage_daily
WHERE account_id = @account_id AND day BETWEEN @from_day::date AND @to_day::date
GROUP BY tool
ORDER BY sum(calls) DESC, tool
LIMIT 100;

-- Every grant of the professor, revoked ones included, newest first.
-- name: McpProfessorGrants :many
-- scope-exempt: the platform admin reads one professor's grants across orgs (account_id; admin clause)
SELECT g.id, g.org_id, g.provider_id, g.scopes, g.created_at, g.last_used_at, g.revoked_at, g.revoked_reason,
  c.name AS client_name, c.kind AS client_kind, o.name AS org_name, p.name AS provider_name, p.logo_url AS provider_logo_url,
  (c.kind = 'cimd' AND EXISTS (SELECT 1 FROM mcp_provider_matches m WHERE m.provider_id = g.provider_id
    AND m.match_kind = 'cimd_host' AND m.match_value = lower(substring(c.client_id FROM '^https://([^/:?#]+)'))))::boolean AS client_verified
FROM mcp_grants g
JOIN oauth_clients c ON c.client_id = g.client_id
JOIN orgs o ON o.id = g.org_id
JOIN mcp_providers p ON p.id = g.provider_id
WHERE g.account_id = @account_id
ORDER BY (g.revoked_at IS NULL) DESC, g.created_at DESC, g.id
LIMIT 100;

-- The console's alerts, newest first (keyset created_at, id), unread only
-- or all; the professor's name for a professor's alert.
-- name: ListMcpAlerts :many
-- scope-exempt: the platform admin's alerts across professors (admin-only table)
SELECT x.id, x.account_id, x.kind, x.limit_name, x.limit_value, x.window_start, x.created_at, x.read_at,
  coalesce(app_name(a.display_name, a.display_name_ar), '')::text AS professor_name,
  coalesce(app_alt_name(a.display_name, a.display_name_ar), '')::text AS professor_alt_name
FROM mcp_alerts x
LEFT JOIN accounts a ON a.id = x.account_id
WHERE (NOT @unread::boolean OR x.read_at IS NULL)
  AND (sqlc.narg(after_id)::uuid IS NULL OR (x.created_at, x.id) < (sqlc.narg(after_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY x.created_at DESC, x.id DESC
LIMIT @lim;

-- name: MarkMcpAlertsRead :execrows
-- scope-exempt: the platform admin's alerts (admin-only table)
UPDATE mcp_alerts SET read_at = now() WHERE id = ANY(@ids::uuid[]) AND read_at IS NULL;

-- name: MarkAllMcpAlertsRead :execrows
-- scope-exempt: the platform admin's alerts (admin-only table)
UPDATE mcp_alerts SET read_at = now() WHERE read_at IS NULL;

-- name: CountUnreadMcpAlerts :one
-- scope-exempt: the platform admin's alerts (admin-only table)
SELECT count(*)::integer FROM mcp_alerts WHERE read_at IS NULL;

-- The sweeper's weekly suggestion (definer, bounded).
-- name: McpAlertRepeated :many
-- scope-exempt: the sweeper reads every professor's daily usage (a definer, bounded)
SELECT r.alert_id::uuid AS alert_id, r.account_id::uuid AS account_id, r.display_name::text AS display_name,
  coalesce(r.display_name_ar, '')::text AS display_name_ar, r.refused_days::integer AS refused_days, r.week_start::date AS week_start
FROM app_mcp_alert_repeated(@now::timestamptz, @lim::integer) r;

-- The sweeper's capacity check (definer).
-- name: McpAlertCapacity :many
-- scope-exempt: the sweeper reads every professor's daily usage (a definer)
SELECT r.alert_id::uuid AS alert_id, r.capacity::integer AS capacity, r.used::integer AS used,
  r.warn_percent::integer AS warn_percent, r.window_start::timestamptz AS window_start
FROM app_mcp_alert_capacity(@now::timestamptz) r;

-- name: McpCapacity :one
-- scope-exempt: the capacity figure across professors (a definer)
SELECT coalesce(app_mcp_capacity(), 0)::integer;

-- name: ListMcpLimitOverrides :many
SELECT * FROM mcp_limit_overrides WHERE account_id = ANY(@account_ids::uuid[]) LIMIT 500;

-- A professor's names as the admin's directory shows them.
-- name: McpAdminProfessor :one
SELECT id, email, app_name(display_name, display_name_ar) AS name,
  coalesce(app_alt_name(display_name, display_name_ar), '')::text AS alt_name
FROM accounts WHERE id = @id AND org_id IS NULL AND kind = 'professor';
