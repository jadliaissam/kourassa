-- Attendance sessions and records (M1-T10). Org-scoped (org RLS). A session
-- takes attendance for one group of a class (or the whole class when group_id
-- is NULL): started now, or planned for a date and time and opened by the
-- professor. Closing it, by hand or by the sweeper at ends_at, writes an
-- absent record for every active member of the group without one. The
-- check-in (M1-T11) writes the present and late records against secret.
-- Spec: docs/specs/attendance.md.

-- +goose Up
-- A session's group must be a group of its class (composite FK below).
ALTER TABLE class_groups ADD CONSTRAINT class_groups_id_class_org_key UNIQUE (id, class_id, org_id);

CREATE TABLE attendance_sessions (
  id                 uuid PRIMARY KEY,
  org_id             uuid NOT NULL,
  class_id           uuid NOT NULL,
  group_id           uuid,
  status             text NOT NULL CHECK (status IN ('planned', 'open', 'closed')),
  planned_for        timestamptz,
  opened_at          timestamptz,
  ends_at            timestamptz NOT NULL,
  late_after_minutes integer NOT NULL CHECK (late_after_minutes BETWEEN 0 AND 120),
  -- The check-in tokens' HMAC key (M1-T11); never leaves the server.
  secret             bytea NOT NULL CHECK (length(secret) = 32),
  created_by         uuid NOT NULL REFERENCES accounts (id),
  closed_by          uuid REFERENCES accounts (id), -- NULL: closed by the sweeper at ends_at
  closed_at          timestamptz,
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (class_id, org_id) REFERENCES classes (id, org_id),
  -- A group with sessions cannot be deleted (409 group_has_sessions).
  FOREIGN KEY (group_id, class_id, org_id) REFERENCES class_groups (id, class_id, org_id),
  UNIQUE (id, class_id, org_id),
  CHECK (status <> 'planned' OR (planned_for IS NOT NULL AND opened_at IS NULL)),
  CHECK (status = 'planned' OR opened_at IS NOT NULL),
  CHECK ((status = 'closed') = (closed_at IS NOT NULL)),
  CHECK (ends_at > coalesce(opened_at, planned_for))
);
-- One open session per group of a class (and one for the whole class).
CREATE UNIQUE INDEX attendance_sessions_one_open ON attendance_sessions (class_id, group_id) NULLS NOT DISTINCT WHERE status = 'open';
-- The sweeper's due sessions.
CREATE INDEX attendance_sessions_due_idx ON attendance_sessions (ends_at) WHERE status = 'open';
CREATE INDEX attendance_sessions_class_idx ON attendance_sessions (class_id, created_at DESC);
CREATE INDEX attendance_sessions_group_idx ON attendance_sessions (group_id) WHERE group_id IS NOT NULL;

CREATE TABLE attendance_records (
  session_id        uuid NOT NULL,
  member_id         uuid NOT NULL,
  class_id          uuid NOT NULL,
  org_id            uuid NOT NULL,
  status            text NOT NULL CHECK (status IN ('present', 'late', 'absent', 'excused')),
  checked_in_at     timestamptz,
  source            text NOT NULL CHECK (source IN ('qr', 'code', 'manual', 'auto_close')),
  corrected_by      uuid REFERENCES accounts (id),
  correction_reason text CHECK (length(correction_reason) BETWEEN 1 AND 500),
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (session_id, member_id),
  FOREIGN KEY (session_id, class_id, org_id) REFERENCES attendance_sessions (id, class_id, org_id),
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id)
);
CREATE INDEX attendance_records_member_idx ON attendance_records (member_id);

SELECT app_enable_org_rls('attendance_sessions');
SELECT app_enable_org_rls('attendance_records');

-- Only a planned session is deleted (the query says so); org_id, class_id,
-- secret and created_by never change.
GRANT SELECT, INSERT, DELETE ON attendance_sessions TO kourassa_app;
GRANT UPDATE (group_id, status, planned_for, opened_at, ends_at, late_after_minutes, closed_by, closed_at, updated_at)
  ON attendance_sessions TO kourassa_app;
-- Records are never deleted: a correction (M1-T17) is an update.
GRANT SELECT, INSERT ON attendance_records TO kourassa_app;
GRANT UPDATE (status, checked_in_at, source, corrected_by, correction_reason, updated_at) ON attendance_records TO kourassa_app;

-- The sweeper's auto-close runs without an org scope until it knows the
-- session's org: app_due_attendance_sessions() returns only the ids and orgs
-- of open sessions past their end, and each is closed in its org's scope.
-- The definer runs as the table owner; like invite_token_lookup (00007),
-- this policy keeps it working if the owner is ever a plain role.
CREATE POLICY attendance_due_lookup ON attendance_sessions FOR SELECT TO CURRENT_USER USING (true);

-- +goose StatementBegin
CREATE FUNCTION app_due_attendance_sessions(p_now timestamptz, p_limit integer)
RETURNS TABLE (id uuid, org_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT s.id, s.org_id FROM attendance_sessions s
  -- p_now is the caller's clock (tests move it) but never more than a minute
  -- ahead of the database's: the function lists only sessions that are due.
  WHERE s.status = 'open' AND s.ends_at <= least(p_now, now() + interval '1 minute')
  ORDER BY s.ends_at
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_due_attendance_sessions(timestamptz, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_due_attendance_sessions(timestamptz, integer) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_due_attendance_sessions(timestamptz, integer);
DROP TABLE attendance_records;
DROP TABLE attendance_sessions;
ALTER TABLE class_groups DROP CONSTRAINT class_groups_id_class_org_key;
