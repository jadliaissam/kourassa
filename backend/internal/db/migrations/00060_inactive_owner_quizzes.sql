-- A deactivated professor's open quizzes close (M3-T19b). The sweeper task
-- quizzes.close_inactive_owners lists, through this definer (ids, orgs and
-- classes only), the quizzes open now in classes whose owner is not active
-- (disabled, or being deleted), then closes each in its org's scope as a
-- close by hand does: the attempts in progress end now (or after their
-- extension) and are submitted by attempts.submit_due. Spec:
-- docs/specs/quizzes.md (A deactivated professor). Additive.

-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION app_quizzes_of_inactive_owners(p_now timestamptz, p_limit integer)
RETURNS TABLE (id uuid, org_id uuid, class_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT a.id, a.org_id, a.class_id
  FROM assessments a
  JOIN classes c ON c.id = a.class_id AND c.org_id = a.org_id
  JOIN accounts o ON o.id = c.owner_id
  WHERE a.kind = 'quiz' AND a.state IN ('scheduled', 'open') AND a.window_announced <> 'closed'
    AND o.status <> 'active'
    -- p_now is the caller's clock (tests move it), never more than a minute ahead of the database's.
    AND a.opens_at <= least(p_now, now() + interval '1 minute')
    AND a.closes_at > least(p_now, now() + interval '1 minute')
  ORDER BY a.closes_at
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_quizzes_of_inactive_owners(timestamptz, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_quizzes_of_inactive_owners(timestamptz, integer) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_quizzes_of_inactive_owners(timestamptz, integer);
