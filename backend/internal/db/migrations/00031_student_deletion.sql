-- Student account deletion (M1-T23b). A student asks; the account is
-- pending_deletion (frozen: no session, logging in cancels) for 7 days; then
-- the sweeper purges it through app_purge_student, one SECURITY DEFINER
-- function, so the request role gains no write on these tables. Spec:
-- docs/specs/data-rights.md. Additive: older binaries never call these.

-- +goose Up
-- The sweeper's batch: students whose 7 days are over, and one minute (a
-- login cancels until the 7 days, so none can once the purge starts),
-- across orgs (ids and orgs only).
-- +goose StatementBegin
CREATE FUNCTION app_due_student_deletions(p_limit integer)
RETURNS TABLE (id uuid, org_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT a.id, a.org_id FROM accounts a
  WHERE a.kind = 'student' AND a.status = 'pending_deletion' AND a.deletion_requested_at <= now() - interval '7 days 1 minute'
  ORDER BY a.deletion_requested_at
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_due_student_deletions(integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_due_student_deletions(integer) TO kourassa_app;

-- app_purge_student deletes a due student's personal data, in one
-- transaction; it returns the "Former student" account their memberships now
-- point to, or NULL when the account is not (or no longer) due: a login that
-- cancelled first wins. The 7 days are checked here, on the database's
-- clock. The caller removes the files' objects from storage first.
--   - A new account per student, "Ancien étudiant #n" (n per org; disabled,
--     no password, email at deleted.invalid), takes over their memberships:
--     records, groups and marks stay, so class stats are unchanged.
--   - Free text about them goes: the professor's private note, the
--     correction reasons, the check-in IP, browser and device, the marks'
--     notes, the justifications (with their files), the roster claim.
--   - Their files, queued emails, user: events, impersonations and the
--     account go (sessions, profile, codes, reviews, resets cascade).
-- +goose StatementBegin
CREATE FUNCTION app_purge_student(p_account uuid)
RETURNS uuid
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  v_org   uuid;
  v_email text;
  v_tomb  uuid := gen_random_uuid();
  v_n     bigint;
BEGIN
  SELECT a.org_id, a.email INTO v_org, v_email FROM accounts a
  WHERE a.id = p_account AND a.kind = 'student' AND a.status = 'pending_deletion'
    AND a.deletion_requested_at <= now() - interval '7 days 1 minute'
  FOR UPDATE;
  IF NOT FOUND THEN
    RETURN NULL;
  END IF;

  -- One number per org, under a lock of the org's numbering: two purges at
  -- once never share it (an advisory lock: the org row stays free).
  PERFORM pg_advisory_xact_lock(hashtext('former-students:' || v_org));
  SELECT count(*) + 1 INTO v_n FROM accounts
  WHERE org_id = v_org AND kind = 'student' AND email LIKE 'former-%@deleted.invalid';
  INSERT INTO accounts (id, kind, org_id, email, display_name, status)
  VALUES (v_tomb, 'student', v_org, 'former-' || v_tomb || '@deleted.invalid', 'Ancien étudiant #' || v_n, 'disabled');

  -- A pending or rejected request is no member: it goes (its groups and
  -- note cascade), rather than reach the professor's queue as a "former"
  -- student. Such a row holds no record, mark or justification.
  UPDATE roster_entries r SET claimed_by = NULL, updated_at = now() FROM class_members m
  WHERE m.org_id = v_org AND m.account_id = p_account AND m.status IN ('pending', 'rejected')
    AND r.claimed_by = m.id AND r.org_id = v_org;
  DELETE FROM class_members m
  WHERE m.org_id = v_org AND m.account_id = p_account AND m.status IN ('pending', 'rejected')
    AND NOT EXISTS (SELECT 1 FROM attendance_records x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM participation_marks x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM absence_justifications x WHERE x.member_id = m.id AND x.org_id = v_org);

  UPDATE class_members SET account_id = v_tomb, professor_note = NULL, updated_at = now()
  WHERE org_id = v_org AND account_id = p_account;

  DELETE FROM member_notes n USING class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND n.member_id = m.id AND n.org_id = v_org;
  UPDATE roster_entries r SET claimed_by = NULL, updated_at = now() FROM class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND r.claimed_by = m.id AND r.org_id = v_org;
  UPDATE attendance_records r SET check_in_ip = NULL, check_in_user_agent = NULL, check_in_device = NULL, correction_reason = NULL
  FROM class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND r.member_id = m.id AND r.org_id = v_org;
  UPDATE participation_marks p SET note = NULL FROM class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND p.member_id = m.id AND p.org_id = v_org;
  DELETE FROM absence_justifications j USING class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND j.member_id = m.id AND j.org_id = v_org;

  UPDATE accounts SET photo_file_id = NULL WHERE id = p_account;
  DELETE FROM files WHERE owner_id = p_account;

  -- Queued emails to any of their addresses: the account's, the
  -- institutional one, a code's (before the cascade takes them).
  DELETE FROM jobs WHERE kind = 'send_email' AND lower(payload->>'to') IN (
    SELECT lower(v_email)
    UNION SELECT lower(institutional_email) FROM student_profiles WHERE account_id = p_account AND institutional_email IS NOT NULL
    UNION SELECT lower(email) FROM institutional_email_codes WHERE account_id = p_account);
  DELETE FROM events WHERE topic = 'user:' || p_account;
  DELETE FROM topic_seq WHERE topic = 'user:' || p_account;
  DELETE FROM impersonations WHERE account_id = p_account;
  DELETE FROM accounts WHERE id = p_account;

  -- IDs and numbers only: the account is gone, the "former" one stays.
  INSERT INTO audit_log (id, org_id, action, target_type, target_id, meta)
  VALUES (gen_random_uuid(), v_org, 'student.deleted', 'account', v_tomb, jsonb_build_object('former', v_n));
  RETURN v_tomb;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_purge_student(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_purge_student(uuid) TO kourassa_app;

-- The definer works as the table owner (FORCE RLS on these tables); like
-- check_in_lookup (00019), these keep it working if the owner is ever a
-- plain role. They never apply to kourassa_app.
CREATE POLICY purge_student ON accounts TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_student ON class_members TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_student ON member_notes TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_student ON roster_entries TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_student ON attendance_records TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_student ON participation_marks TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_student ON absence_justifications TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_student ON files TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_student ON impersonations TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_student ON member_groups TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_student ON student_profiles FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY purge_student ON institutional_email_codes FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY purge_student ON audit_log FOR INSERT TO CURRENT_USER WITH CHECK (true);

-- +goose Down
DROP POLICY purge_student ON audit_log;
DROP POLICY purge_student ON institutional_email_codes;
DROP POLICY purge_student ON student_profiles;
DROP POLICY purge_student ON member_groups;
DROP POLICY purge_student ON impersonations;
DROP POLICY purge_student ON files;
DROP POLICY purge_student ON absence_justifications;
DROP POLICY purge_student ON participation_marks;
DROP POLICY purge_student ON attendance_records;
DROP POLICY purge_student ON roster_entries;
DROP POLICY purge_student ON member_notes;
DROP POLICY purge_student ON class_members;
DROP POLICY purge_student ON accounts;
DROP FUNCTION app_purge_student(uuid);
DROP FUNCTION app_due_student_deletions(integer);
