-- MCP connector's endpoint (MCP-T02, docs/specs/mcp.md "Rate limiting"):
-- the per-professor quota counters (mcp_usage), the daily usage
-- (mcp_usage_daily), the admin's alerts (mcp_alerts), the sessions of
-- 2025-11-25 clients (mcp_sessions, a platform table) and the exports
-- (mcp_files). Every window comes from the database's clock; the day is
-- Africa/Casablanca's.

-- Takes one call of the minute quota when the sliding window (this minute
-- plus the previous one weighted by the part of it still in the last 60 s)
-- stays within lim: no row when refused. Concurrent calls serialise on the
-- counter's row.
-- name: McpTakeMinute :one
WITH w AS (
  SELECT date_trunc('minute', now()) AS cur,
         (extract(epoch FROM now() - date_trunc('minute', now())) / 60)::float8 AS elapsed
), p AS (
  SELECT coalesce((SELECT u.count FROM mcp_usage u, w
    WHERE u.account_id = @account_id AND u.bucket = 'minute' AND u.window_start = w.cur - interval '1 minute'), 0)::float8 AS n
)
INSERT INTO mcp_usage AS m (account_id, bucket, window_start, count)
SELECT @account_id, 'minute', w.cur, 1 FROM w, p
WHERE floor(p.n * (1 - w.elapsed)) + 1 <= @lim::integer
ON CONFLICT (account_id, bucket, window_start) DO UPDATE SET count = m.count + 1
WHERE (SELECT floor(p.n * (1 - w.elapsed)) FROM w, p) + m.count + 1 <= @lim::integer
RETURNING m.count, (SELECT floor(p.n * (1 - w.elapsed)) FROM w, p)::integer AS carried;

-- Takes one call of a fixed-window quota (bucket day: the Casablanca day;
-- writes_hour: the hour; protocol: the minute) when it stays within lim: no
-- row when refused.
-- name: McpTakeWindow :one
INSERT INTO mcp_usage (account_id, bucket, window_start, count)
SELECT @account_id, @bucket::text,
  CASE @bucket::text
    WHEN 'day' THEN (date_trunc('day', now() AT TIME ZONE 'Africa/Casablanca') AT TIME ZONE 'Africa/Casablanca')
    WHEN 'writes_hour' THEN date_trunc('hour', now())
    ELSE date_trunc('minute', now()) END, 1
WHERE @lim::integer >= 1
ON CONFLICT (account_id, bucket, window_start) DO UPDATE SET count = mcp_usage.count + 1
WHERE mcp_usage.count < @lim::integer
RETURNING mcp_usage.count, mcp_usage.window_start;

-- The quota windows as of now: the minute's count and the previous minute's
-- carried part, the day's and the hour's writes, with their starts and the
-- seconds left in each (RateLimit headers, retry hints, alerts).
-- name: McpQuotaState :one
WITH w AS (
  SELECT date_trunc('minute', now()) AS minute_start,
         (date_trunc('day', now() AT TIME ZONE 'Africa/Casablanca') AT TIME ZONE 'Africa/Casablanca') AS day_start,
         date_trunc('hour', now()) AS hour_start,
         (extract(epoch FROM now() - date_trunc('minute', now())) / 60)::float8 AS elapsed
)
SELECT w.minute_start::timestamptz AS minute_start, w.day_start::timestamptz AS day_start, w.hour_start::timestamptz AS hour_start,
  coalesce((SELECT u.count FROM mcp_usage u WHERE u.account_id = @account_id AND u.bucket = 'minute' AND u.window_start = w.minute_start), 0)::integer AS minute_count,
  floor(coalesce((SELECT u.count FROM mcp_usage u WHERE u.account_id = @account_id AND u.bucket = 'minute' AND u.window_start = w.minute_start - interval '1 minute'), 0) * (1 - w.elapsed))::integer AS minute_carried,
  coalesce((SELECT u.count FROM mcp_usage u WHERE u.account_id = @account_id AND u.bucket = 'day' AND u.window_start = w.day_start), 0)::integer AS day_count,
  coalesce((SELECT u.count FROM mcp_usage u WHERE u.account_id = @account_id AND u.bucket = 'writes_hour' AND u.window_start = w.hour_start), 0)::integer AS writes_count,
  ceil(extract(epoch FROM w.minute_start + interval '1 minute' - now()))::integer AS minute_left_s,
  ceil(extract(epoch FROM (date_trunc('day', now() AT TIME ZONE 'Africa/Casablanca') + interval '1 day') AT TIME ZONE 'Africa/Casablanca' - now()))::integer AS day_left_s,
  ceil(extract(epoch FROM w.hour_start + interval '1 hour' - now()))::integer AS hour_left_s
FROM w;

-- Records the first refusal of a window (bucket limited_minute,
-- limited_day or limited_writes, window_start the refused window): a row
-- only the first time, which throttles the mcp.rate_limited audit.
-- name: McpMarkLimited :one
INSERT INTO mcp_usage (account_id, bucket, window_start, count)
VALUES (@account_id, @bucket, @window_start, 1)
ON CONFLICT (account_id, bucket, window_start) DO NOTHING
RETURNING window_start;

-- One call in the day's usage (Casablanca day), counted by tool.
-- name: AddMcpUsageDaily :exec
INSERT INTO mcp_usage_daily (account_id, org_id, day, provider_id, tool, calls, writes, errors, refused)
VALUES (@account_id, @org_id, (now() AT TIME ZONE 'Africa/Casablanca')::date, @provider_id, @tool,
  @calls::integer, @writes::integer, @errors::integer, @refused::integer)
ON CONFLICT (account_id, org_id, day, provider_id, tool) DO UPDATE SET
  calls = mcp_usage_daily.calls + excluded.calls, writes = mcp_usage_daily.writes + excluded.writes,
  errors = mcp_usage_daily.errors + excluded.errors, refused = mcp_usage_daily.refused + excluded.refused;

-- One call in the hour's usage (UTC hour), for the admin's load chart.
-- name: AddMcpUsageHourly :exec
INSERT INTO mcp_usage_hourly (account_id, org_id, provider_id, hour, calls, writes, errors, refused)
VALUES (@account_id, @org_id, @provider_id, date_trunc('hour', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC',
  @calls::integer, @writes::integer, @errors::integer, @refused::integer)
ON CONFLICT (account_id, org_id, provider_id, hour) DO UPDATE SET
  calls = mcp_usage_hourly.calls + excluded.calls, writes = mcp_usage_hourly.writes + excluded.writes,
  errors = mcp_usage_hourly.errors + excluded.errors, refused = mcp_usage_hourly.refused + excluded.refused;

-- The professor's name for the admin's alert email (their own account).
-- name: McpProfessorName :one
-- scope-exempt: the professor's own global account (id; RLS accounts own row)
SELECT display_name, display_name_ar FROM accounts WHERE id = @account_id;

-- An alert for the admin, once per professor, kind, limit and window: the
-- unique key (mcp_alerts_throttle_key) throttles. A professor may insert but
-- not read alerts, so ON CONFLICT (which reads the conflicting row) is not
-- available: the caller runs it in a savepoint and ignores the unique
-- violation.
-- name: InsertMcpAlert :exec
INSERT INTO mcp_alerts (id, account_id, kind, limit_name, limit_value, window_start)
VALUES (@id, @account_id, @kind, @limit_name, @limit_value, @window_start);

-- name: CreateMcpSession :exec
INSERT INTO mcp_sessions (id, grant_id, protocol_version, client_info) VALUES (@id, @grant_id, @protocol_version, @client_info);

-- Keeps the grant's newest sessions only (lim), deleting the older ones.
-- name: CapMcpSessions :execrows
DELETE FROM mcp_sessions m WHERE m.grant_id = @grant_id::uuid AND m.id NOT IN (
  SELECT s.id FROM mcp_sessions s WHERE s.grant_id = @grant_id::uuid ORDER BY s.created_at DESC, s.id DESC LIMIT @lim::integer);

-- A session of the grant (another grant's id finds nothing).
-- name: GetMcpSession :one
SELECT * FROM mcp_sessions WHERE id = @id AND grant_id = @grant_id;

-- At most once a minute.
-- name: TouchMcpSession :exec
UPDATE mcp_sessions SET last_seen_at = now()
WHERE id = @id AND grant_id = @grant_id AND last_seen_at < now() - interval '1 minute';

-- name: DeleteMcpSession :execrows
DELETE FROM mcp_sessions WHERE id = @id AND grant_id = @grant_id;

-- name: CreateMcpFile :one
INSERT INTO mcp_files (id, token_hash, grant_id, account_id, org_id, tool, filename, content_type, body, expires_at)
VALUES (@id, @token_hash, @grant_id, @account_id, @org_id, @tool, @filename, @content_type, @body, now() + make_interval(secs => @ttl_s::integer))
RETURNING id, expires_at;

-- Takes a file once: the grant's, not used, not expired. The row goes with
-- its read, so the body is kept no longer than it is needed.
-- name: TakeMcpFile :one
DELETE FROM mcp_files
WHERE token_hash = @token_hash AND grant_id = @grant_id AND account_id = @account_id AND org_id = @org_id
  AND used_at IS NULL AND expires_at > now()
RETURNING filename, content_type, body;

-- The housekeeping's bounded batch of expired exports (sweeper task mcp.prune).
-- name: PruneMcpFiles :one
-- scope-exempt: the sweeper's TTL across accounts (a definer, bounded batch)
SELECT app_prune_mcp_files(@lim::integer)::integer;

-- name: CreateMcpConfirmation :one
INSERT INTO mcp_confirmations (id, token_hash, grant_id, account_id, org_id, tool, args_sha256, channel, preview, expires_at)
VALUES (@id, @token_hash, @grant_id, @account_id, @org_id, @tool, @args_sha256, @channel, @preview,
  now() + make_interval(secs => @ttl_s::integer))
RETURNING expires_at;

-- Uses a confirmation once: the grant's own, not used yet (another grant's,
-- an unknown or a used token finds nothing). The caller checks the rest
-- (live, tool, arguments, channel): the token is spent either way.
-- name: UseMcpConfirmation :one
UPDATE mcp_confirmations SET used_at = now()
WHERE token_hash = @token_hash AND grant_id = @grant_id AND account_id = @account_id AND org_id = @org_id
  AND used_at IS NULL
RETURNING tool, args_sha256, channel, (expires_at > now())::boolean AS live, preview;

-- The housekeeping's bounded batch of expired confirmations (sweeper task mcp.prune).
-- name: PruneMcpConfirmations :one
-- scope-exempt: the sweeper's TTL across accounts (a definer, bounded batch)
SELECT app_prune_mcp_confirmations(@lim::integer)::integer;

-- MCP tasks (MCP-T07): long tool calls answered with a task handle.

-- Serialises one professor's task creations, so parallel calls cannot pass
-- the running-tasks bound together.
-- name: LockMcpTasks :exec
SELECT pg_advisory_xact_lock(hashtextextended('mcp_tasks:' || sqlc.arg(account_id)::uuid::text, 0));

-- The professor's tasks still working, every grant and org together (the
-- bound is per professor).
-- name: CountWorkingMcpTasks :one
-- scope-exempt: the professor's own tasks in every org (account RLS, account_id)
SELECT count(*)::integer FROM mcp_tasks WHERE account_id = @account_id AND status = 'working';

-- name: CreateMcpTask :one
INSERT INTO mcp_tasks (id, grant_id, account_id, org_id, client_id, protocol_version, tool, args, args_sha256, locale, progress, ttl_ms, expires_at)
VALUES (@id, @grant_id, @account_id, @org_id, @client_id, @protocol_version, @tool, @args, @args_sha256, @locale, @progress, sqlc.arg(ttl_ms)::integer,
  now() + sqlc.arg(ttl_ms)::integer * interval '1 millisecond')
RETURNING *;

-- A task as its grant sees it: another grant's, or one past its ttl, is
-- not found.
-- name: GetMcpTask :one
SELECT * FROM mcp_tasks
WHERE id = @id AND grant_id = @grant_id AND account_id = @account_id AND org_id = @org_id AND expires_at > now();

-- The grant's live tasks, newest first, keyset paged.
-- name: ListMcpTasks :many
SELECT * FROM mcp_tasks
WHERE grant_id = @grant_id AND account_id = @account_id AND org_id = @org_id AND expires_at > now()
  AND (sqlc.narg(before_at)::timestamptz IS NULL OR created_at < sqlc.narg(before_at)::timestamptz
       OR (created_at = sqlc.narg(before_at)::timestamptz AND id < sqlc.narg(before_id)::uuid))
ORDER BY created_at DESC, id DESC
LIMIT @lim::integer;

-- Cancels a working task of the grant that has not reached its
-- irreversible write; no row otherwise (the caller reads why).
-- name: CancelMcpTask :one
UPDATE mcp_tasks SET status = 'cancelled', status_message = 'The task was cancelled by request.', args = '{}', updated_at = now()
WHERE id = @id AND grant_id = @grant_id AND account_id = @account_id AND org_id = @org_id
  AND expires_at > now() AND status = 'working' AND cancellable
RETURNING *;

-- The job's look at its task before it starts it.
-- name: PeekMcpTask :one
SELECT * FROM mcp_tasks WHERE id = @id AND account_id = @account_id AND org_id = @org_id;

-- The professor's tasks running now (started, still working), other than
-- this one: a run waits while MaxRunningPerProfessor run.
-- name: CountStartedMcpTasks :one
-- scope-exempt: the professor's own tasks in every org (account RLS, account_id)
SELECT count(*)::integer FROM mcp_tasks
WHERE account_id = @account_id AND status = 'working' AND runs > 0 AND id <> @id;

-- The job's start: the task, if still working, with its run counted; the
-- grant's validity is checked by the caller (oauth.GrantRefusal).
-- name: StartMcpTask :one
UPDATE mcp_tasks t SET runs = t.runs + 1, updated_at = now()
WHERE t.id = @id AND t.account_id = @account_id AND t.org_id = @org_id AND t.status = 'working'
RETURNING t.*;

-- The job's view of its task now (cancelled meanwhile?).
-- name: McpTaskStatus :one
SELECT status FROM mcp_tasks WHERE id = @id AND account_id = @account_id AND org_id = @org_id;

-- name: SetMcpTaskProgress :execrows
UPDATE mcp_tasks SET progress = @progress, updated_at = now()
WHERE id = @id AND account_id = @account_id AND org_id = @org_id AND status = 'working';

-- Right before an irreversible write: from now on a cancel is refused. No
-- row when the task is no longer working (cancelled meanwhile).
-- name: SealMcpTask :execrows
UPDATE mcp_tasks SET cancellable = false, updated_at = now()
WHERE id = @id AND account_id = @account_id AND org_id = @org_id AND status = 'working';

-- Settles a working task: completed with its result, or failed with its
-- JSON-RPC error; its arguments go. A task cancelled or failed meanwhile
-- keeps its state.
-- name: SettleMcpTask :execrows
UPDATE mcp_tasks SET status = @status, status_message = sqlc.narg(status_message), result = sqlc.narg(result), error = sqlc.narg(error),
  args = '{}', updated_at = now()
WHERE id = @id AND account_id = @account_id AND org_id = @org_id AND status = 'working';

-- The housekeeping's bounded batch: tasks working past p_stale_s fail,
-- tasks past their ttl go (sweeper task mcp.prune).
-- name: PruneMcpTasks :one
-- scope-exempt: the sweeper's TTL across accounts (a definer, bounded batch)
SELECT app_prune_mcp_tasks(@lim::integer, @stale_s::integer, @unstarted_s::integer)::integer;

-- roster_import's inline drafts left unused (sweeper task mcp.prune).
-- name: PruneRosterDrafts :one
-- scope-exempt: the sweeper's TTL across orgs (a definer, bounded batch)
SELECT app_prune_roster_drafts(@lim::integer, @age_s::integer)::integer;
