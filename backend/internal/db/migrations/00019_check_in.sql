-- Check-in (M1-T11). A student checks in with the projector's rotating
-- token (QR deep link) or typed code; a token scanned before login becomes a
-- 3-minute ticket redeemed after it. Each check-in keeps advisory notes (the
-- client's IP and user agent) for the professor's flags (M1-T17).
-- Spec: docs/specs/attendance.md.

-- +goose Up
ALTER TABLE attendance_records
  ADD COLUMN check_in_ip         inet,
  ADD COLUMN check_in_user_agent text CHECK (length(check_in_user_agent) <= 300);

-- The pre-login ticket is issued without a session, so without an org
-- scope: app_check_in_session() returns what verifying a token needs (the
-- secret, the class's QR step and the end) for one open session, by its id.
-- The session's id is in the QR code; the token is what proves presence.
-- +goose StatementBegin
CREATE FUNCTION app_check_in_session(p_id uuid)
RETURNS TABLE (org_id uuid, ends_at timestamptz, secret bytea, qr_step_seconds integer)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT s.org_id, s.ends_at, s.secret, c.qr_step_seconds
  FROM attendance_sessions s
  JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id
  WHERE s.id = p_id AND s.status = 'open'
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_check_in_session(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_check_in_session(uuid) TO kourassa_app;

-- The definer reads classes as the table owner; like attendance_due_lookup
-- (00018), this policy keeps it working if the owner is ever a plain role.
CREATE POLICY check_in_lookup ON classes FOR SELECT TO CURRENT_USER USING (true);

-- +goose Down
DROP POLICY check_in_lookup ON classes;
DROP FUNCTION app_check_in_session(uuid);
ALTER TABLE attendance_records DROP COLUMN check_in_user_agent, DROP COLUMN check_in_ip;
