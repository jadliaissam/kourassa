-- Attendance automation (UX5-T01s). Spec: docs/specs/attendance.md
-- ("Automation (UX5-T01s)").
--
-- classes.attendance_auto_open: the owner's switch (default off): the sweeper
-- opens the class's planned sessions at their start. Set by PUT
-- /app/classes/{id}/attendance-settings only (the owner; audited
-- class.attendance_settings_changed).
--
-- attendance_sessions.auto_opened_at: when the sweeper opened the session
-- (information only). to_verify_at: when the sweeper closed it, in a writable
-- class, with nobody checked in (no present or late record); verified_at: when
-- the professor confirmed it (the verify route, a mark, a correction). A
-- session is "to verify" while to_verify_at IS NOT NULL AND verified_at IS NULL.
-- No backfill: sessions closed before this migration are never flagged.
--
-- No personal data: timestamps and a boolean about a session or a class.
-- Additive: a constant default (no table rewrite), nullable columns, two
-- partial indexes (IF NOT EXISTS, so they can be built CONCURRENTLY by hand
-- first, as 00126) and one SECURITY DEFINER function; older binaries never read
-- or write the new columns. The auto-open index is built before any ALTER and
-- ALTER TABLE classes comes after the attendance_sessions changes (only a
-- function, which locks no table, follows), so its ACCESS EXCLUSIVE lock is
-- held briefly.

-- +goose Up
-- The auto-open sweep: planned sessions whose start has come. A session is at
-- most 480 minutes long (a CHECK on its slot, validMinutes on a hand-made
-- one), so a candidate started within the last 8 hours: an index range on
-- planned_for, however many stale or future planned sessions exist.
CREATE INDEX IF NOT EXISTS attendance_sessions_auto_open_idx ON attendance_sessions (planned_for) WHERE status = 'planned';

ALTER TABLE attendance_sessions
  ADD COLUMN auto_opened_at timestamptz,
  ADD COLUMN to_verify_at   timestamptz,
  ADD COLUMN verified_at    timestamptz;
GRANT UPDATE (auto_opened_at, to_verify_at, verified_at) ON attendance_sessions TO kourassa_app;

-- The "to verify" filter of the past sessions and its count.
CREATE INDEX IF NOT EXISTS attendance_sessions_to_verify_idx ON attendance_sessions (class_id, opened_at DESC, id DESC)
  WHERE status = 'closed' AND to_verify_at IS NOT NULL AND verified_at IS NULL;

ALTER TABLE classes ADD COLUMN attendance_auto_open boolean NOT NULL DEFAULT false;
GRANT UPDATE (attendance_auto_open) ON classes TO kourassa_app;

-- Planned sessions of auto-open classes due to open at p_now (never more than a
-- minute ahead of the database's clock, as app_due_attendance_sessions), across
-- orgs, ids and orgs only. Writable classes only: class and org not archived,
-- owner and owner's membership active (the predicate of 00030, inverted).
-- +goose StatementBegin
CREATE FUNCTION app_auto_open_attendance_sessions(p_now timestamptz, p_limit integer)
RETURNS TABLE (id uuid, org_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT s.id, s.org_id
  FROM attendance_sessions s
  JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id
  JOIN orgs o ON o.id = s.org_id
  JOIN accounts a ON a.id = c.owner_id
  JOIN org_memberships m ON m.org_id = s.org_id AND m.professor_id = c.owner_id
  WHERE s.status = 'planned'
    AND s.planned_for <= least(p_now, now() + interval '1 minute')
    AND s.planned_for > least(p_now, now() + interval '1 minute') - interval '8 hours'
    AND s.ends_at > least(p_now, now() + interval '1 minute')
    AND c.attendance_auto_open AND c.archived_at IS NULL AND o.archived_at IS NULL
    AND a.status = 'active' AND m.status = 'active'
    -- A group (or the whole class) already running a session keeps it: the
    -- one-open index (00018) would refuse a second one.
    AND NOT EXISTS (SELECT 1 FROM attendance_sessions x
                    WHERE x.class_id = s.class_id AND x.status = 'open' AND x.group_id IS NOT DISTINCT FROM s.group_id)
  ORDER BY s.planned_for, s.id
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_auto_open_attendance_sessions(timestamptz, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_auto_open_attendance_sessions(timestamptz, integer) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_auto_open_attendance_sessions(timestamptz, integer);
DROP INDEX attendance_sessions_to_verify_idx;
DROP INDEX attendance_sessions_auto_open_idx;
REVOKE UPDATE (auto_opened_at, to_verify_at, verified_at) ON attendance_sessions FROM kourassa_app;
ALTER TABLE attendance_sessions DROP COLUMN verified_at, DROP COLUMN to_verify_at, DROP COLUMN auto_opened_at;
REVOKE UPDATE (attendance_auto_open) ON classes FROM kourassa_app;
ALTER TABLE classes DROP COLUMN attendance_auto_open;
