-- Scoring (M3-T09): attempts left in progress past their deadline are
-- submitted as they stood and scored by the sweeper (attempts.submit_due,
-- every second); a submitted attempt not scored yet (the start's own
-- submit of an expired attempt) is scored on its next run. The sweeper has
-- no org scope until it knows the attempt's org: app_due_attempts returns
-- only ids and orgs, and each batch is scored in its org's scope. It reads
-- attempts through attempt_image_lookup (00052).

-- +goose Up
CREATE INDEX attempts_submitted_idx ON attempts (submitted_at) WHERE state = 'submitted';

-- +goose StatementBegin
CREATE FUNCTION app_due_attempts(p_now timestamptz, p_limit integer)
RETURNS TABLE (id uuid, org_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  (SELECT t.id, t.org_id FROM attempts t
   -- p_now is the caller's clock (tests move it), never more than a minute
   -- ahead of the database's.
   WHERE t.state = 'in_progress' AND t.deadline_at <= least(p_now, now() + interval '1 minute')
   ORDER BY t.deadline_at
   LIMIT least(greatest(p_limit, 0), 2000))
  UNION ALL
  (SELECT t.id, t.org_id FROM attempts t
   WHERE t.state = 'submitted'
   ORDER BY t.submitted_at
   LIMIT least(greatest(p_limit, 0), 2000))
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_due_attempts(timestamptz, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_due_attempts(timestamptz, integer) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_due_attempts(timestamptz, integer);
DROP INDEX attempts_submitted_idx;
