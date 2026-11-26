-- Session cancellation (H-T01s). Spec: docs/specs/attendance.md
-- ("Cancellation (H-T01s)"), plan docs/plans/HOURS.md.
--
-- The class's owner cancels a planned or open session before its end, with a
-- reason (1 to 500 characters), for good: status 'cancelled', cancelled_at,
-- cancelled_by (the owner) and cancel_reason. opened_at, planned_for and
-- ends_at stay as they were; closed_at stays NULL; the session's records are
-- kept and count nowhere. The reason is the professor's text about a session,
-- never shown to students.
--
-- Additive for the schema: three nullable columns, the status CHECK widened
-- and the "opened" CHECK relaxed for a planned session cancelled (opened_at
-- NULL); older binaries never write 'cancelled'. Their reads are not all safe:
-- some filter on status <> 'planned' (the grid, live-lab visibility, the
-- overview's numbering, participation) or not at all (engagement, badges, the
-- member page, risk activity), so they would count a cancelled session. A
-- binary rollback needs this migration's down first. app_admin_activity stops
-- counting a cancelled session as held this week.

-- +goose Up
ALTER TABLE attendance_sessions
  ADD COLUMN cancelled_at  timestamptz,
  ADD COLUMN cancelled_by  uuid REFERENCES accounts (id),
  ADD COLUMN cancel_reason text CHECK (char_length(cancel_reason) BETWEEN 1 AND 500);

ALTER TABLE attendance_sessions DROP CONSTRAINT attendance_sessions_status_check;
ALTER TABLE attendance_sessions ADD CONSTRAINT attendance_sessions_status_check
  CHECK (status IN ('planned', 'open', 'closed', 'cancelled'));
-- 00018's unnamed CHECK (status = 'planned' OR opened_at IS NOT NULL).
ALTER TABLE attendance_sessions DROP CONSTRAINT attendance_sessions_check1;
ALTER TABLE attendance_sessions ADD CONSTRAINT attendance_sessions_opened_check
  CHECK (status IN ('planned', 'cancelled') OR opened_at IS NOT NULL);
ALTER TABLE attendance_sessions ADD CONSTRAINT attendance_sessions_cancelled_check
  CHECK ((status = 'cancelled') = (cancelled_at IS NOT NULL AND cancelled_by IS NOT NULL AND cancel_reason IS NOT NULL));

GRANT UPDATE (cancelled_at, cancelled_by, cancel_reason) ON attendance_sessions TO kourassa_app;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_admin_activity(p_since timestamptz)
RETURNS TABLE (classes bigint, students bigint, sessions_week bigint, professors_without_class bigint)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT
    (SELECT count(*) FROM classes c JOIN orgs o ON o.id = c.org_id
      WHERE c.archived_at IS NULL AND o.archived_at IS NULL),
    (SELECT count(*) FROM accounts a JOIN orgs o ON o.id = a.org_id
      WHERE a.kind = 'student' AND a.status = 'active' AND o.archived_at IS NULL),
    -- A cancelled session (H-T01s) was not held.
    (SELECT count(*) FROM attendance_sessions s WHERE s.opened_at >= p_since AND s.status <> 'cancelled'),
    (SELECT count(*) FROM accounts p
      WHERE p.kind = 'professor' AND p.status = 'active' AND p.org_id IS NULL
        AND NOT EXISTS (SELECT 1 FROM classes c WHERE c.owner_id = p.id AND c.archived_at IS NULL))
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_admin_activity(p_since timestamptz)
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
REVOKE UPDATE (cancelled_at, cancelled_by, cancel_reason) ON attendance_sessions FROM kourassa_app;
ALTER TABLE attendance_sessions DROP CONSTRAINT attendance_sessions_cancelled_check;
ALTER TABLE attendance_sessions DROP CONSTRAINT attendance_sessions_opened_check;
-- Cancelled sessions (accepted for a rollback): an opened one becomes closed
-- (at the cancel, by its author), a never-opened one planned again.
UPDATE attendance_sessions SET status = 'closed', closed_at = cancelled_at, closed_by = cancelled_by
WHERE status = 'cancelled' AND opened_at IS NOT NULL;
UPDATE attendance_sessions SET status = 'planned' WHERE status = 'cancelled';
ALTER TABLE attendance_sessions DROP CONSTRAINT attendance_sessions_status_check;
ALTER TABLE attendance_sessions ADD CONSTRAINT attendance_sessions_status_check
  CHECK (status IN ('planned', 'open', 'closed'));
ALTER TABLE attendance_sessions ADD CONSTRAINT attendance_sessions_check1
  CHECK (status = 'planned' OR opened_at IS NOT NULL);
ALTER TABLE attendance_sessions DROP COLUMN cancel_reason, DROP COLUMN cancelled_by, DROP COLUMN cancelled_at;
