-- The admin home's M1 counters (M1-T26): classes, students, sessions this
-- week, professors without a class, across orgs. Numbers only, through one
-- SECURITY DEFINER function: the platform admin's scope reads no org's
-- rows. The definer reads classes, attendance_sessions and accounts as the
-- table owner (policies check_in_lookup 00019, attendance_due_lookup 00018,
-- read_only_lookup 00030). Additive.

-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION app_admin_activity(p_since timestamptz)
RETURNS TABLE (classes bigint, students bigint, sessions_week bigint, professors_without_class bigint)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT
    (SELECT count(*) FROM classes c JOIN orgs o ON o.id = c.org_id
      WHERE c.archived_at IS NULL AND o.archived_at IS NULL),
    (SELECT count(*) FROM accounts a JOIN orgs o ON o.id = a.org_id
      WHERE a.kind = 'student' AND a.status = 'active' AND o.archived_at IS NULL),
    (SELECT count(*) FROM attendance_sessions s WHERE s.opened_at >= p_since),
    (SELECT count(*) FROM accounts p
      WHERE p.kind = 'professor' AND p.status = 'active' AND p.org_id IS NULL
        AND NOT EXISTS (SELECT 1 FROM classes c WHERE c.owner_id = p.id AND c.archived_at IS NULL))
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_admin_activity(timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_admin_activity(timestamptz) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_admin_activity(timestamptz);
