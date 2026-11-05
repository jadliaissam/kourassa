-- Archive + deactivation effects (M1-T22): the open sessions of read-only
-- classes (archived class or org, owner disabled, or the owner's membership
-- in the org disabled; the predicate of classes.ReadOnlyReason), across
-- orgs, for the sweeper to close at once. Additive: the due-session
-- function (00018) is unchanged, so an older binary keeps working.

-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION app_read_only_open_sessions(p_limit integer)
RETURNS TABLE (id uuid, org_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT s.id, s.org_id
  FROM attendance_sessions s
  JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id
  JOIN orgs o ON o.id = s.org_id
  JOIN accounts a ON a.id = c.owner_id
  LEFT JOIN org_memberships m ON m.org_id = s.org_id AND m.professor_id = c.owner_id
  WHERE s.status = 'open'
    AND (c.archived_at IS NOT NULL OR o.archived_at IS NOT NULL OR a.status <> 'active' OR m.status IS DISTINCT FROM 'active')
  ORDER BY s.ends_at
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_read_only_open_sessions(integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_read_only_open_sessions(integer) TO kourassa_app;

-- The definer reads accounts and memberships as the table owner (both FORCE
-- RLS); like check_in_lookup (00019), these keep it working if the owner is
-- ever a plain role.
CREATE POLICY read_only_lookup ON accounts FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY read_only_lookup ON org_memberships FOR SELECT TO CURRENT_USER USING (true);

-- +goose Down
DROP POLICY read_only_lookup ON org_memberships;
DROP POLICY read_only_lookup ON accounts;
DROP FUNCTION app_read_only_open_sessions(integer);
