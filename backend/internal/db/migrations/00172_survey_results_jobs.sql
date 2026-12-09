-- Survey results, data rights and jobs (SV-T02s, docs/plans/SURVEYS.md;
-- spec docs/specs/surveys.md).
--
-- app_due_surveys: the sweeper's look-up across orgs (ids only) of the
-- surveys with a timed step due: 'open' (an open signin or both survey whose
-- opening came and whose students were not told yet), 'remind' (reminder_hours
-- before closes_at, once) and 'close' (an open survey whose closes_at passed:
-- closed, its professor told with the response count). The first two only in
-- a class and org not archived.
-- Two partial indexes keep the look-up small.
-- app_purge_student: 00169's body plus one step: the student's survey drafts
-- go (her identified responses and respondent counts stay with the "former"
-- member).
--
-- Additive: one function, two indexes, one function body; older binaries
-- never call the function.

-- +goose Up
CREATE INDEX surveys_open_due_idx ON surveys (closes_at) WHERE status = 'open';
CREATE INDEX surveys_opening_idx ON surveys (opens_at) WHERE status = 'open' AND open_notified_at IS NULL;

-- +goose StatementBegin
CREATE FUNCTION app_due_surveys(p_now timestamptz, p_limit integer)
RETURNS TABLE (id uuid, org_id uuid, class_id uuid, kind text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  -- p_now is the caller's clock (tests move it), never more than a minute ahead of the database's.
  WITH t AS (SELECT least(p_now, now() + interval '1 minute') AS now)
  (SELECT s.id, s.org_id, s.class_id, 'close'::text FROM surveys s, t
   WHERE s.status = 'open' AND s.closes_at <= t.now
   ORDER BY s.closes_at
   LIMIT least(greatest(p_limit, 0), 1000))
  UNION ALL
  (SELECT s.id, s.org_id, s.class_id, 'open'::text FROM surveys s
   JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id AND c.archived_at IS NULL
   JOIN orgs o ON o.id = s.org_id AND o.archived_at IS NULL, t
   WHERE s.status = 'open' AND s.open_notified_at IS NULL AND s.access IN ('signin', 'both')
     AND (s.opens_at IS NULL OR s.opens_at <= t.now) AND (s.closes_at IS NULL OR s.closes_at > t.now)
   ORDER BY s.opens_at NULLS FIRST
   LIMIT least(greatest(p_limit, 0), 1000))
  UNION ALL
  (SELECT s.id, s.org_id, s.class_id, 'remind'::text FROM surveys s
   JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id AND c.archived_at IS NULL
   JOIN orgs o ON o.id = s.org_id AND o.archived_at IS NULL, t
   WHERE s.status = 'open' AND s.reminded_at IS NULL AND s.reminder_hours IS NOT NULL AND s.access IN ('signin', 'both')
     AND s.closes_at > t.now AND s.closes_at - make_interval(hours => s.reminder_hours) <= t.now
     AND (s.opens_at IS NULL OR s.opens_at <= t.now)
   ORDER BY s.closes_at
   LIMIT least(greatest(p_limit, 0), 1000))
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_due_surveys(timestamptz, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_due_surveys(timestamptz, integer) TO kourassa_app;

-- The student purge (00169's body plus the survey drafts).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_purge_student(p_account uuid)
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

  PERFORM pg_advisory_xact_lock(hashtext('former-students:' || v_org));
  SELECT count(*) + 1 INTO v_n FROM accounts
  WHERE org_id = v_org AND kind = 'student' AND email LIKE 'former-%@deleted.invalid';
  INSERT INTO accounts (id, kind, org_id, email, display_name, display_name_ar, status)
  VALUES (v_tomb, 'student', v_org, 'former-' || v_tomb || '@deleted.invalid', 'Ancien étudiant #' || v_n, 'طالب سابق #' || v_n, 'disabled');

  UPDATE roster_entries r SET claimed_by = NULL, updated_at = now() FROM class_members m
  WHERE m.org_id = v_org AND m.account_id = p_account AND m.status IN ('pending', 'rejected')
    AND r.claimed_by = m.id AND r.org_id = v_org;
  DELETE FROM class_members m
  WHERE m.org_id = v_org AND m.account_id = p_account AND m.status IN ('pending', 'rejected')
    AND NOT EXISTS (SELECT 1 FROM attendance_records x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM participation_marks x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM absence_justifications x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM attempts x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM grades x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM grade_overrides x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM lab_submissions x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM assignment_submissions x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM assignment_feedback x WHERE x.member_id = m.id AND x.org_id = v_org);

  UPDATE class_members SET account_id = v_tomb, professor_note = NULL, leaderboard_optin = false, updated_at = now()
  WHERE org_id = v_org AND account_id = p_account;

  -- Projects (M12-T01a, M12-T04a): keep project participation and report submissions under the anonymous "former" account.
  UPDATE project_students SET account_id = v_tomb WHERE org_id = v_org AND account_id = p_account;
  UPDATE project_reports SET submitted_by = v_tomb WHERE org_id = v_org AND submitted_by = p_account;

  -- PhD (M13-T01a): keep PhD records and comments under the anonymous "former" account.
  UPDATE phd_records SET student_id = v_tomb, updated_at = now() WHERE org_id = v_org AND student_id = p_account;
  UPDATE phd_comments SET author_id = v_tomb WHERE org_id = v_org AND author_id = p_account;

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

  UPDATE attempts t SET device_log = '[]' FROM class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND t.member_id = m.id AND t.org_id = v_org AND t.device_log <> '[]';
  UPDATE grade_overrides o SET reason = '-' FROM class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND o.member_id = m.id AND o.org_id = v_org;
  -- Presentations (PR-T01s): her assignments and marks stay with the "former" member; the
  -- cancelled or excused motif of a presentation she is assigned to is cleared.
  UPDATE presentations p SET status_motif = '-' FROM presentation_assignees pa, class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND pa.member_id = m.id AND pa.org_id = v_org
    AND p.id = pa.presentation_id AND p.org_id = v_org AND p.status_motif IS NOT NULL AND p.status_motif <> '-';
  -- Surveys (SV-T02s): her drafts (never submitted; on any survey, anonymous ones
  -- included) go; her identified responses and her respondent counts stay with the
  -- "former" member, like her grades.
  DELETE FROM survey_drafts d USING class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND d.member_id = m.id AND d.org_id = v_org;

  UPDATE lab_feedback fb SET comment = '' FROM lab_submissions s, class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND s.member_id = m.id AND s.org_id = v_org
    AND fb.submission_id = s.id AND fb.org_id = v_org AND fb.comment <> '';

  UPDATE answer_grades g SET comment = '' FROM attempts t, class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND t.member_id = m.id AND t.org_id = v_org
    AND g.attempt_id = t.id AND g.org_id = v_org AND g.comment <> '';

  UPDATE answer_grades g SET rubric_scores = app_rubric_scores_without_comments(g.rubric_scores) FROM attempts t, class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND t.member_id = m.id AND t.org_id = v_org
    AND g.attempt_id = t.id AND g.org_id = v_org AND g.rubric_scores IS NOT NULL;
  UPDATE assignment_feedback fb SET comment = '', rubric_scores = app_rubric_scores_without_comments(fb.rubric_scores) FROM class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND fb.member_id = m.id AND fb.org_id = v_org;
  DELETE FROM assignment_feedback fb USING class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND fb.member_id = m.id AND fb.org_id = v_org
    AND fb.comment = '' AND fb.rubric_scores IS NULL;

  DELETE FROM ai_suggestions s USING class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND s.member_id = m.id AND s.org_id = v_org;

  DELETE FROM member_badges b USING class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND b.member_id = m.id AND b.org_id = v_org;
  DELETE FROM member_flag_snoozes z USING class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND z.member_id = m.id AND z.org_id = v_org;

  UPDATE chat_messages SET body = '', file_id = NULL, deleted_at = coalesce(deleted_at, now()), deleted_by = NULL
  WHERE sender_id = p_account AND org_id = v_org;
  UPDATE chat_reports SET reason = NULL WHERE author_id = p_account AND org_id = v_org;
  DELETE FROM chat_channels ch USING class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND ch.member_id = m.id AND ch.kind = 'dm' AND ch.org_id = v_org;

  UPDATE accounts SET photo_file_id = NULL WHERE id = p_account;
  DELETE FROM lab_revision_files rf USING files f
  WHERE f.owner_id = p_account AND rf.file_id = f.id AND rf.org_id = v_org;
  DELETE FROM assignment_revision_files af USING files f
  WHERE f.owner_id = p_account AND af.file_id = f.id AND af.org_id = v_org;
  DELETE FROM project_report_files prf USING files f
  WHERE f.owner_id = p_account AND prf.file_id = f.id AND prf.org_id = v_org;
  -- PhD yearly reports (M13-T03a): the reports stay under the tombstone; the student's attached files go.
  DELETE FROM phd_yearly_report_files yrf USING files f
  WHERE f.owner_id = p_account AND yrf.file_id = f.id AND yrf.org_id = v_org;
  -- Presentations (PR-T01s): the resources she uploaded go with their files.
  DELETE FROM presentation_resources pr USING files f
  WHERE f.owner_id = p_account AND pr.file_id = f.id AND pr.org_id = v_org;
  DELETE FROM files WHERE owner_id = p_account;

  DELETE FROM jobs WHERE kind = 'send_email' AND lower(payload->>'to') IN (
    SELECT lower(v_email)
    UNION SELECT lower(institutional_email) FROM student_profiles WHERE account_id = p_account AND institutional_email IS NOT NULL
    UNION SELECT lower(email) FROM institutional_email_codes WHERE account_id = p_account);
  DELETE FROM events WHERE topic = 'user:' || p_account;
  DELETE FROM topic_seq WHERE topic = 'user:' || p_account;
  DELETE FROM impersonations WHERE account_id = p_account;
  DELETE FROM accounts WHERE id = p_account;

  INSERT INTO audit_log (id, org_id, action, target_type, target_id, meta)
  VALUES (gen_random_uuid(), v_org, 'student.deleted', 'account', v_tomb, jsonb_build_object('former', v_n));
  RETURN v_tomb;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- 00169's body.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_purge_student(p_account uuid)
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

  PERFORM pg_advisory_xact_lock(hashtext('former-students:' || v_org));
  SELECT count(*) + 1 INTO v_n FROM accounts
  WHERE org_id = v_org AND kind = 'student' AND email LIKE 'former-%@deleted.invalid';
  INSERT INTO accounts (id, kind, org_id, email, display_name, display_name_ar, status)
  VALUES (v_tomb, 'student', v_org, 'former-' || v_tomb || '@deleted.invalid', 'Ancien étudiant #' || v_n, 'طالب سابق #' || v_n, 'disabled');

  UPDATE roster_entries r SET claimed_by = NULL, updated_at = now() FROM class_members m
  WHERE m.org_id = v_org AND m.account_id = p_account AND m.status IN ('pending', 'rejected')
    AND r.claimed_by = m.id AND r.org_id = v_org;
  DELETE FROM class_members m
  WHERE m.org_id = v_org AND m.account_id = p_account AND m.status IN ('pending', 'rejected')
    AND NOT EXISTS (SELECT 1 FROM attendance_records x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM participation_marks x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM absence_justifications x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM attempts x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM grades x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM grade_overrides x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM lab_submissions x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM assignment_submissions x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM assignment_feedback x WHERE x.member_id = m.id AND x.org_id = v_org);

  UPDATE class_members SET account_id = v_tomb, professor_note = NULL, leaderboard_optin = false, updated_at = now()
  WHERE org_id = v_org AND account_id = p_account;

  -- Projects (M12-T01a, M12-T04a): keep project participation and report submissions under the anonymous "former" account.
  UPDATE project_students SET account_id = v_tomb WHERE org_id = v_org AND account_id = p_account;
  UPDATE project_reports SET submitted_by = v_tomb WHERE org_id = v_org AND submitted_by = p_account;

  -- PhD (M13-T01a): keep PhD records and comments under the anonymous "former" account.
  UPDATE phd_records SET student_id = v_tomb, updated_at = now() WHERE org_id = v_org AND student_id = p_account;
  UPDATE phd_comments SET author_id = v_tomb WHERE org_id = v_org AND author_id = p_account;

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

  UPDATE attempts t SET device_log = '[]' FROM class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND t.member_id = m.id AND t.org_id = v_org AND t.device_log <> '[]';
  UPDATE grade_overrides o SET reason = '-' FROM class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND o.member_id = m.id AND o.org_id = v_org;
  -- Presentations (PR-T01s): her assignments and marks stay with the "former" member; the
  -- cancelled or excused motif of a presentation she is assigned to is cleared.
  UPDATE presentations p SET status_motif = '-' FROM presentation_assignees pa, class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND pa.member_id = m.id AND pa.org_id = v_org
    AND p.id = pa.presentation_id AND p.org_id = v_org AND p.status_motif IS NOT NULL AND p.status_motif <> '-';

  UPDATE lab_feedback fb SET comment = '' FROM lab_submissions s, class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND s.member_id = m.id AND s.org_id = v_org
    AND fb.submission_id = s.id AND fb.org_id = v_org AND fb.comment <> '';

  UPDATE answer_grades g SET comment = '' FROM attempts t, class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND t.member_id = m.id AND t.org_id = v_org
    AND g.attempt_id = t.id AND g.org_id = v_org AND g.comment <> '';

  UPDATE answer_grades g SET rubric_scores = app_rubric_scores_without_comments(g.rubric_scores) FROM attempts t, class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND t.member_id = m.id AND t.org_id = v_org
    AND g.attempt_id = t.id AND g.org_id = v_org AND g.rubric_scores IS NOT NULL;
  UPDATE assignment_feedback fb SET comment = '', rubric_scores = app_rubric_scores_without_comments(fb.rubric_scores) FROM class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND fb.member_id = m.id AND fb.org_id = v_org;
  DELETE FROM assignment_feedback fb USING class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND fb.member_id = m.id AND fb.org_id = v_org
    AND fb.comment = '' AND fb.rubric_scores IS NULL;

  DELETE FROM ai_suggestions s USING class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND s.member_id = m.id AND s.org_id = v_org;

  DELETE FROM member_badges b USING class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND b.member_id = m.id AND b.org_id = v_org;
  DELETE FROM member_flag_snoozes z USING class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND z.member_id = m.id AND z.org_id = v_org;

  UPDATE chat_messages SET body = '', file_id = NULL, deleted_at = coalesce(deleted_at, now()), deleted_by = NULL
  WHERE sender_id = p_account AND org_id = v_org;
  UPDATE chat_reports SET reason = NULL WHERE author_id = p_account AND org_id = v_org;
  DELETE FROM chat_channels ch USING class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND ch.member_id = m.id AND ch.kind = 'dm' AND ch.org_id = v_org;

  UPDATE accounts SET photo_file_id = NULL WHERE id = p_account;
  DELETE FROM lab_revision_files rf USING files f
  WHERE f.owner_id = p_account AND rf.file_id = f.id AND rf.org_id = v_org;
  DELETE FROM assignment_revision_files af USING files f
  WHERE f.owner_id = p_account AND af.file_id = f.id AND af.org_id = v_org;
  DELETE FROM project_report_files prf USING files f
  WHERE f.owner_id = p_account AND prf.file_id = f.id AND prf.org_id = v_org;
  -- PhD yearly reports (M13-T03a): the reports stay under the tombstone; the student's attached files go.
  DELETE FROM phd_yearly_report_files yrf USING files f
  WHERE f.owner_id = p_account AND yrf.file_id = f.id AND yrf.org_id = v_org;
  -- Presentations (PR-T01s): the resources she uploaded go with their files.
  DELETE FROM presentation_resources pr USING files f
  WHERE f.owner_id = p_account AND pr.file_id = f.id AND pr.org_id = v_org;
  DELETE FROM files WHERE owner_id = p_account;

  DELETE FROM jobs WHERE kind = 'send_email' AND lower(payload->>'to') IN (
    SELECT lower(v_email)
    UNION SELECT lower(institutional_email) FROM student_profiles WHERE account_id = p_account AND institutional_email IS NOT NULL
    UNION SELECT lower(email) FROM institutional_email_codes WHERE account_id = p_account);
  DELETE FROM events WHERE topic = 'user:' || p_account;
  DELETE FROM topic_seq WHERE topic = 'user:' || p_account;
  DELETE FROM impersonations WHERE account_id = p_account;
  DELETE FROM accounts WHERE id = p_account;

  INSERT INTO audit_log (id, org_id, action, target_type, target_id, meta)
  VALUES (gen_random_uuid(), v_org, 'student.deleted', 'account', v_tomb, jsonb_build_object('former', v_n));
  RETURN v_tomb;
END
$$;
-- +goose StatementEnd

DROP FUNCTION app_due_surveys(timestamptz, integer);
DROP INDEX surveys_opening_idx;
DROP INDEX surveys_open_due_idx;
