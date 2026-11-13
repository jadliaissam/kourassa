-- Normal labs close at their due date (M4-T02a): the sweeper task
-- labs.close_due lists, through this definer (ids, orgs and classes only),
-- the open normal labs whose closes_at has passed, then closes each in its
-- org's scope. Spec: docs/specs/labs.md (Students). Additive.

-- +goose Up
CREATE INDEX labs_due_idx ON labs (closes_at) WHERE state = 'open' AND kind = 'normal' AND closes_at IS NOT NULL;

-- +goose StatementBegin
CREATE FUNCTION app_due_labs(p_now timestamptz, p_limit integer)
RETURNS TABLE (id uuid, org_id uuid, class_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT l.id, l.org_id, l.class_id FROM labs l
  WHERE l.state = 'open' AND l.kind = 'normal' AND l.closes_at IS NOT NULL
    -- p_now is the caller's clock (tests move it), never more than a minute ahead of the database's.
    AND l.closes_at <= least(p_now, now() + interval '1 minute')
  ORDER BY l.closes_at
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_due_labs(timestamptz, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_due_labs(timestamptz, integer) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_due_labs(timestamptz, integer);
DROP INDEX labs_due_idx;
