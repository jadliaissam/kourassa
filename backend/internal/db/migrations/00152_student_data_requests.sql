-- Student data export and deletion by staff (DR-T01s). Spec:
-- docs/specs/data-rights.md "Staff requests (DR-T01s)"; plan
-- docs/plans/DATA-REQUESTS.md.
--
-- student_data_requests: a professor asks the platform admin to export or
-- delete the data of a student of theirs; the admin approves (by doing it)
-- or rejects. Org RLS plus a restrictive policy: a professor's scope sees
-- only the rows they asked, the platform admin's scope the org's, a
-- student's none. The student's account deletion cascades them (the reason
-- goes with her), the merge's deletion of the absorbed account too.
--
-- accounts.deletion_source: 'staff' when the admin scheduled the deletion,
-- 'staff_over_self' when the admin took over the student's own pending
-- deletion (NULL is the student's own, every row before this). Neither a
-- login nor a password reset cancels a staff deletion (either value):
-- CancelStudentDeletion skips it, and app_student_logins answers its status
-- as 'deletion_scheduled' (which no login or reset accepts, older binaries
-- included). The admin's cancel of a 'staff_over_self' deletion gives back
-- the student's own (source NULL, same date). A trigger clears the source
-- whenever the status leaves pending_deletion, whoever writes it.
--
-- app_schedule_staff_deletion / app_cancel_staff_deletion: the admin's
-- scope may update only global account rows (00004), so the two status
-- changes are SECURITY DEFINER functions that check the caller's role and
-- org themselves.
--
-- Additive: a new table, a nullable column with its check and trigger, two
-- new functions, and app_student_logins' body (same signature) changed.
-- Down restores it.

-- +goose Up
ALTER TABLE accounts ADD COLUMN deletion_source text;
ALTER TABLE accounts ADD CONSTRAINT accounts_deletion_source_check
  CHECK (deletion_source IS NULL OR (deletion_source IN ('staff', 'staff_over_self') AND status = 'pending_deletion'));

-- +goose StatementBegin
CREATE FUNCTION app_clear_deletion_source() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, public, pg_temp AS $$
BEGIN
  NEW.deletion_source := NULL;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER accounts_clear_deletion_source BEFORE UPDATE OF status ON accounts
  FOR EACH ROW WHEN (NEW.status IS DISTINCT FROM 'pending_deletion' AND NEW.deletion_source IS NOT NULL)
  EXECUTE FUNCTION app_clear_deletion_source();

CREATE TABLE student_data_requests (
  id            uuid PRIMARY KEY,
  org_id        uuid NOT NULL REFERENCES orgs (id),
  student_id    uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  requested_by  uuid NOT NULL REFERENCES accounts (id),
  kind          text NOT NULL CHECK (kind IN ('export', 'deletion')),
  reason        text NOT NULL CHECK (length(reason) BETWEEN 1 AND 500),
  state         text NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'withdrawn', 'rejected', 'approved', 'cancelled')),
  decided_by    uuid REFERENCES accounts (id),
  decision_note text CHECK (decision_note IS NULL OR length(decision_note) BETWEEN 1 AND 500),
  decided_at    timestamptz,
  cancelled_at  timestamptz,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  CHECK ((state = 'open') = (decided_at IS NULL)),
  CHECK ((state IN ('rejected', 'approved', 'cancelled')) = (decided_by IS NOT NULL)),
  CHECK ((state = 'cancelled') = (cancelled_at IS NOT NULL)),
  CHECK (state <> 'cancelled' OR kind = 'deletion'),
  CHECK (decision_note IS NULL OR state = 'rejected')
);
CREATE UNIQUE INDEX student_data_requests_open_key ON student_data_requests (student_id, kind) WHERE state = 'open';
CREATE INDEX student_data_requests_org_idx ON student_data_requests (org_id, created_at DESC, id DESC);
CREATE INDEX student_data_requests_org_state_idx ON student_data_requests (org_id, state, created_at DESC, id DESC);
CREATE INDEX student_data_requests_requester_idx ON student_data_requests (requested_by, org_id, created_at DESC, id DESC);
CREATE INDEX student_data_requests_student_idx ON student_data_requests (student_id, created_at DESC, id DESC);
CREATE INDEX student_data_requests_decider_idx ON student_data_requests (decided_by) WHERE decided_by IS NOT NULL;
SELECT app_enable_org_rls('student_data_requests');
CREATE POLICY own_requests ON student_data_requests AS RESTRICTIVE TO kourassa_app
  USING (app_role() = 'platform_admin' OR (app_role() = 'professor' AND requested_by = app_account_id()))
  WITH CHECK (app_role() = 'platform_admin' OR (app_role() = 'professor' AND requested_by = app_account_id()));
GRANT SELECT, INSERT ON student_data_requests TO kourassa_app;
GRANT UPDATE (state, decided_by, decision_note, decided_at, cancelled_at, updated_at) ON student_data_requests TO kourassa_app;

-- A staff deletion answers 'deletion_scheduled': no login and no reset
-- takes it (they accept 'active' and 'pending_deletion' only).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_student_logins(p_email text)
RETURNS TABLE (id uuid, org_id uuid, org_name text, password_hash text, status text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT a.id, a.org_id, o.name, a.password_hash,
         CASE WHEN a.status = 'pending_deletion' AND a.deletion_source IS NOT NULL THEN 'deletion_scheduled' ELSE a.status END
  FROM accounts a
  JOIN orgs o ON o.id = a.org_id
  WHERE a.kind = 'student' AND lower(a.email) = lower(p_email) AND o.archived_at IS NULL
  ORDER BY o.name, a.id
  LIMIT 5
$$;
-- +goose StatementEnd

-- app_schedule_staff_deletion freezes a student of p_org for deletion on the
-- admin's behalf: {requested_at, previous} ('active', or 'self' when it
-- takes over her own pending deletion, keeping its date), or {error}:
-- not_found, account_not_active, deletion_scheduled, deletion_due.
-- +goose StatementBegin
CREATE FUNCTION app_schedule_staff_deletion(p_org uuid, p_student uuid)
RETURNS jsonb
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  v_status text;
  v_source text;
  v_at     timestamptz;
BEGIN
  IF app_role() IS DISTINCT FROM 'platform_admin' OR app_org_id() IS DISTINCT FROM p_org THEN
    RAISE EXCEPTION 'app_schedule_staff_deletion: the platform admin in the org''s scope only';
  END IF;
  SELECT a.status, a.deletion_source, a.deletion_requested_at INTO v_status, v_source, v_at
  FROM accounts a WHERE a.id = p_student AND a.org_id = p_org AND a.kind = 'student'
  FOR UPDATE;
  IF NOT FOUND THEN
    RETURN jsonb_build_object('error', 'not_found');
  END IF;
  IF v_status = 'pending_deletion' THEN
    IF v_source IS NOT NULL THEN
      RETURN jsonb_build_object('error', 'deletion_scheduled');
    END IF;
    IF v_at IS NULL OR v_at <= now() - interval '7 days' THEN
      RETURN jsonb_build_object('error', 'deletion_due');
    END IF;
    UPDATE accounts SET deletion_source = 'staff_over_self' WHERE id = p_student;
    RETURN jsonb_build_object('requested_at', v_at, 'previous', 'self');
  END IF;
  IF v_status <> 'active' THEN
    RETURN jsonb_build_object('error', 'account_not_active');
  END IF;
  UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now(), deletion_source = 'staff'
  WHERE id = p_student
  RETURNING deletion_requested_at INTO v_at;
  RETURN jsonb_build_object('requested_at', v_at, 'previous', 'active');
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_schedule_staff_deletion(uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_schedule_staff_deletion(uuid, uuid) TO kourassa_app;

-- app_cancel_staff_deletion gives back a student whose staff deletion is
-- within its 7 days: 'active' (the account is active again), 'self' (a
-- takeover: her own deletion is pending again, on its date), or an error
-- code: not_found, no_deletion, not_staff_deletion, deletion_due.
-- +goose StatementBegin
CREATE FUNCTION app_cancel_staff_deletion(p_org uuid, p_student uuid)
RETURNS text
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  v_status text;
  v_source text;
  v_at     timestamptz;
BEGIN
  IF app_role() IS DISTINCT FROM 'platform_admin' OR app_org_id() IS DISTINCT FROM p_org THEN
    RAISE EXCEPTION 'app_cancel_staff_deletion: the platform admin in the org''s scope only';
  END IF;
  SELECT a.status, a.deletion_source, a.deletion_requested_at INTO v_status, v_source, v_at
  FROM accounts a WHERE a.id = p_student AND a.org_id = p_org AND a.kind = 'student'
  FOR UPDATE;
  IF NOT FOUND THEN
    RETURN 'not_found';
  END IF;
  IF v_status <> 'pending_deletion' THEN
    RETURN 'no_deletion';
  END IF;
  IF v_source IS NULL THEN
    RETURN 'not_staff_deletion';
  END IF;
  IF v_at IS NULL OR v_at <= now() - interval '7 days' THEN
    RETURN 'deletion_due';
  END IF;
  IF v_source = 'staff_over_self' THEN
    UPDATE accounts SET deletion_source = NULL WHERE id = p_student;
    RETURN 'self';
  END IF;
  UPDATE accounts SET status = 'active', deletion_requested_at = NULL, deletion_source = NULL WHERE id = p_student;
  RETURN 'active';
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_cancel_staff_deletion(uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_cancel_staff_deletion(uuid, uuid) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_cancel_staff_deletion(uuid, uuid);
DROP FUNCTION app_schedule_staff_deletion(uuid, uuid);
DROP TRIGGER accounts_clear_deletion_source ON accounts;
DROP FUNCTION app_clear_deletion_source();
DROP TRIGGER accounts_clear_deletion_source ON accounts;
DROP FUNCTION app_clear_deletion_source();
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_student_logins(p_email text)
RETURNS TABLE (id uuid, org_id uuid, org_name text, password_hash text, status text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT a.id, a.org_id, o.name, a.password_hash, a.status
  FROM accounts a
  JOIN orgs o ON o.id = a.org_id
  WHERE a.kind = 'student' AND lower(a.email) = lower(p_email) AND o.archived_at IS NULL
  ORDER BY o.name, a.id
  LIMIT 5
$$;
-- +goose StatementEnd
DROP TABLE student_data_requests;
ALTER TABLE accounts DROP COLUMN deletion_source;
