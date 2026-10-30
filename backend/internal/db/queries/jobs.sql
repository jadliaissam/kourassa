-- jobs is a platform table without RLS (migration 00005), so these queries
-- need no org scope; the worker runs under an empty db.Scope. Enqueue runs
-- inside the caller's transaction, so the job exists only if that commits.
-- name: EnqueueJob :exec
INSERT INTO jobs (id, kind, payload, run_at, max_attempts)
VALUES (@id, @kind, @payload, @run_at, @max_attempts);

-- Claims one job: a queued job that is due, or a running one whose lease
-- expired (its worker died). Only the given kinds, so a binary never takes a
-- job it has no handler for (a newer deploy may enqueue kinds an older one
-- does not know). attempts counts claims, so a job that keeps killing its
-- worker runs out of attempts. SKIP LOCKED lets concurrent workers pass over
-- rows another one is claiming.
-- name: ClaimJob :one
WITH due AS (
  SELECT id FROM jobs
  WHERE kind = ANY(@kinds::text[]) AND attempts < max_attempts
    AND ((state = 'queued' AND run_at <= @now) OR (state = 'running' AND locked_until <= @now))
  ORDER BY run_at, id
  LIMIT 1
  FOR UPDATE SKIP LOCKED
)
UPDATE jobs SET state = 'running', attempts = attempts + 1, locked_until = @lease_until,
                locked_by = @worker, updated_at = @now
FROM due
WHERE jobs.id = due.id
RETURNING jobs.id, jobs.kind, jobs.payload, jobs.attempts, jobs.max_attempts;

-- The four ways a claimed job ends (Complete, Retry, Bury, Release) are all
-- guarded by attempts: when the lease expired and another worker claimed the
-- job again, attempts moved on and the late worker's result is ignored.
-- name: CompleteJob :execrows
DELETE FROM jobs WHERE id = @id AND state = 'running' AND attempts = @attempts;

-- name: RetryJob :execrows
UPDATE jobs SET state = 'queued', run_at = @run_at, locked_until = NULL, locked_by = NULL,
                last_error = @last_error, updated_at = @now
WHERE id = @id AND state = 'running' AND attempts = @attempts;

-- name: BuryJob :execrows
UPDATE jobs SET state = 'dead', locked_until = NULL, locked_by = NULL,
                last_error = @last_error, updated_at = @now
WHERE id = @id AND state = 'running' AND attempts = @attempts;

-- Shutdown interrupted the handler: give the attempt back.
-- name: ReleaseJob :execrows
UPDATE jobs SET state = 'queued', run_at = @now, attempts = attempts - 1, locked_until = NULL,
                locked_by = NULL, updated_at = @now
WHERE id = @id AND state = 'running' AND attempts = @attempts;

-- A worker died during the last allowed attempt: nothing will claim the job
-- again, so mark it dead for inspection.
-- name: BuryExpiredJobs :execrows
UPDATE jobs SET state = 'dead', locked_until = NULL, locked_by = NULL,
                last_error = 'lease expired during the last attempt', updated_at = @now
WHERE state = 'running' AND locked_until <= @now AND attempts >= max_attempts;

-- name: PruneDeadJobs :execrows
DELETE FROM jobs WHERE state = 'dead' AND updated_at < @before;
