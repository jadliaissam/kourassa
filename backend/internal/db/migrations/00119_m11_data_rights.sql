-- M11 data rights (M11-T04a). Spec: docs/specs/data-rights.md ("M11
-- (M11-T04a)"), docs/specs/engagement.md, docs/specs/early-warning.md.
--
-- A student's deletion: app_purge_student keeps a membership that holds
-- records with the "former" account, so the cascades of member_badges and
-- member_flag_snoozes never fire on it. It now deletes the "former" members'
-- badges and the professor's risk snoozes (with their notes), and clears the
-- leaderboard opt-in as it moves the memberships. The member delete and the
-- class purge already take both tables (cascade, 00117 and 00118).
--
-- A removal: the opt-in is consent to appear on the class's leaderboard; a
-- member who leaves the active status (removed, rejected, pending) loses it.
-- No path re-admits a removed member today (classes/join.go answers 409
-- member_removed), so this protects in depth: a re-admission added later
-- would not list the student again without a new opt-in.
-- A BEFORE trigger on the status and the opt-in (every path: the
-- professor's removal, the join decisions, an owner's or a definer's write
-- of the opt-in) clears it on a row that is not active; it only changes
-- NEW, so the guard of 00117 still decides who may write the column, and a
-- student opting in on her own active row is untouched. Existing rows are cleared
-- the same way (non-active memberships and the "former" members), and the
-- "former" members' badges and snoozes already in the table are deleted.
--
-- Additive: replaces one function (grants kept by CREATE OR REPLACE), adds a
-- trigger, its function and two owner-role policies. The down migration
-- restores the 00102 body and drops the rest; the clearing of existing
-- opt-ins, badges and snoozes is not undone (consent and data removed).

-- +goose Up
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
    AND NOT EXISTS (SELECT 1 FROM absence_justifications x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM attempts x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM grades x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM grade_overrides x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM lab_submissions x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM assignment_submissions x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM assignment_feedback x WHERE x.member_id = m.id AND x.org_id = v_org);

  -- The leaderboard opt-in (M11-T04a) is her consent: the "former" member
  -- holds none.
  UPDATE class_members SET account_id = v_tomb, professor_note = NULL, leaderboard_optin = false, updated_at = now()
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

  -- Quizzes and grades (M3-T19a): the attempts, their answers and scores,
  -- the grades and the overrides stay with the "former" member, so the
  -- gradebook and its numbers are unchanged. What identifies the student or
  -- was written about them goes: the devices of each attempt, and the
  -- reason of each override (a dash: the column refuses an empty one).
  UPDATE attempts t SET device_log = '[]' FROM class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND t.member_id = m.id AND t.org_id = v_org AND t.device_log <> '[]';
  UPDATE grade_overrides o SET reason = '-' FROM class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND o.member_id = m.id AND o.org_id = v_org;

  -- Lab feedback (M4-T05): the professor's mark stays with the "former"
  -- member's answer; the comment written about it goes (like an override's
  -- reason).
  UPDATE lab_feedback fb SET comment = '' FROM lab_submissions s, class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND s.member_id = m.id AND s.org_id = v_org
    AND fb.submission_id = s.id AND fb.org_id = v_org AND fb.comment <> '';

  -- Essay and code grades (M5-T01c): the points stay with the "former"
  -- member's attempt; the comment written about the answer goes.
  UPDATE answer_grades g SET comment = '' FROM attempts t, class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND t.member_id = m.id AND t.org_id = v_org
    AND g.attempt_id = t.id AND g.org_id = v_org AND g.comment <> '';

  -- Rubric grades and feedback (M5-T04a): the points and the levels chosen
  -- stay; what was written about the student goes: an answer grade's rubric
  -- comments, an assignment's overall comment and its rubric comments.
  UPDATE answer_grades g SET rubric_scores = app_rubric_scores_without_comments(g.rubric_scores) FROM attempts t, class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND t.member_id = m.id AND t.org_id = v_org
    AND g.attempt_id = t.id AND g.org_id = v_org AND g.rubric_scores IS NOT NULL;
  UPDATE assignment_feedback fb SET comment = '', rubric_scores = app_rubric_scores_without_comments(fb.rubric_scores) FROM class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND fb.member_id = m.id AND fb.org_id = v_org;
  -- A row left with nothing (a comment without scores) goes.
  DELETE FROM assignment_feedback fb USING class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND fb.member_id = m.id AND fb.org_id = v_org
    AND fb.comment = '' AND fb.rubric_scores IS NULL;

  -- AI grading suggestions (M9-T08a, decision 12): drafts for the professor
  -- about her work (the comments, the levels, the points): deleted, not
  -- kept with the "former" member. Their ai_requests stay (ids, tokens).
  DELETE FROM ai_suggestions s USING class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND s.member_id = m.id AND s.org_id = v_org;

  -- Engagement (M11-T04a): her badges are about her, not records of the
  -- class (points are derived, never stored): deleted. The professor's risk
  -- snoozes on her flags, with their notes about her: deleted.
  DELETE FROM member_badges b USING class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND b.member_id = m.id AND b.org_id = v_org;
  DELETE FROM member_flag_snoozes z USING class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND z.member_id = m.id AND z.org_id = v_org;

  -- Chat (M8-T01a, decision 11): her messages stay as tombstones, the text
  -- (and, from M8-T03, the file) cleared; the account's deletion below sets
  -- their sender_id (and a deleted_by of hers) to NULL ("compte supprimé").
  -- Her DM channels (one per membership, M8-T02) go with their messages.
  UPDATE chat_messages SET body = '', file_id = NULL, deleted_at = coalesce(deleted_at, now()), deleted_by = NULL
  WHERE sender_id = p_account AND org_id = v_org;
  DELETE FROM chat_channels ch USING class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND ch.member_id = m.id AND ch.kind = 'dm' AND ch.org_id = v_org;

  UPDATE accounts SET photo_file_id = NULL WHERE id = p_account;
  -- Lab answers (M4-T02b): the text stays with the "former" member, like a
  -- quiz's answers; the files they sent go, with their objects.
  DELETE FROM lab_revision_files rf USING files f
  WHERE f.owner_id = p_account AND rf.file_id = f.id AND rf.org_id = v_org;
  -- Assignment submissions (M5-T02a): the same, the text stays, the files go.
  DELETE FROM assignment_revision_files af USING files f
  WHERE f.owner_id = p_account AND af.file_id = f.id AND af.org_id = v_org;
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

-- The purge works as the table owner under the forced RLS (00031).
CREATE POLICY purge_student ON member_badges TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_student ON member_flag_snoozes TO CURRENT_USER USING (true) WITH CHECK (true);

-- +goose StatementBegin
CREATE FUNCTION app_leaderboard_optin_reset() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.status IS DISTINCT FROM 'active' THEN
    NEW.leaderboard_optin := false;
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER class_members_leaderboard_optin_reset BEFORE INSERT OR UPDATE OF status, leaderboard_optin ON class_members
  FOR EACH ROW EXECUTE FUNCTION app_leaderboard_optin_reset();

-- Existing rows (as the owner: the guard of 00117 admits it).
UPDATE class_members SET leaderboard_optin = false
WHERE leaderboard_optin AND status <> 'active';
UPDATE class_members m SET leaderboard_optin = false FROM accounts a
WHERE m.leaderboard_optin AND a.id = m.account_id AND a.kind = 'student' AND a.email LIKE 'former-%@deleted.invalid';
DELETE FROM member_badges b USING class_members m, accounts a
WHERE b.member_id = m.id AND a.id = m.account_id AND a.kind = 'student' AND a.email LIKE 'former-%@deleted.invalid';
DELETE FROM member_flag_snoozes z USING class_members m, accounts a
WHERE z.member_id = m.id AND a.id = m.account_id AND a.kind = 'student' AND a.email LIKE 'former-%@deleted.invalid';

-- +goose Down
DROP TRIGGER class_members_leaderboard_optin_reset ON class_members;
DROP FUNCTION app_leaderboard_optin_reset();
DROP POLICY purge_student ON member_flag_snoozes;
DROP POLICY purge_student ON member_badges;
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
    AND NOT EXISTS (SELECT 1 FROM absence_justifications x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM attempts x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM grades x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM grade_overrides x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM lab_submissions x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM assignment_submissions x WHERE x.member_id = m.id AND x.org_id = v_org)
    AND NOT EXISTS (SELECT 1 FROM assignment_feedback x WHERE x.member_id = m.id AND x.org_id = v_org);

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

  -- Quizzes and grades (M3-T19a): the attempts, their answers and scores,
  -- the grades and the overrides stay with the "former" member, so the
  -- gradebook and its numbers are unchanged. What identifies the student or
  -- was written about them goes: the devices of each attempt, and the
  -- reason of each override (a dash: the column refuses an empty one).
  UPDATE attempts t SET device_log = '[]' FROM class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND t.member_id = m.id AND t.org_id = v_org AND t.device_log <> '[]';
  UPDATE grade_overrides o SET reason = '-' FROM class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND o.member_id = m.id AND o.org_id = v_org;

  -- Lab feedback (M4-T05): the professor's mark stays with the "former"
  -- member's answer; the comment written about it goes (like an override's
  -- reason).
  UPDATE lab_feedback fb SET comment = '' FROM lab_submissions s, class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND s.member_id = m.id AND s.org_id = v_org
    AND fb.submission_id = s.id AND fb.org_id = v_org AND fb.comment <> '';

  -- Essay and code grades (M5-T01c): the points stay with the "former"
  -- member's attempt; the comment written about the answer goes.
  UPDATE answer_grades g SET comment = '' FROM attempts t, class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND t.member_id = m.id AND t.org_id = v_org
    AND g.attempt_id = t.id AND g.org_id = v_org AND g.comment <> '';

  -- Rubric grades and feedback (M5-T04a): the points and the levels chosen
  -- stay; what was written about the student goes: an answer grade's rubric
  -- comments, an assignment's overall comment and its rubric comments.
  UPDATE answer_grades g SET rubric_scores = app_rubric_scores_without_comments(g.rubric_scores) FROM attempts t, class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND t.member_id = m.id AND t.org_id = v_org
    AND g.attempt_id = t.id AND g.org_id = v_org AND g.rubric_scores IS NOT NULL;
  UPDATE assignment_feedback fb SET comment = '', rubric_scores = app_rubric_scores_without_comments(fb.rubric_scores) FROM class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND fb.member_id = m.id AND fb.org_id = v_org;
  -- A row left with nothing (a comment without scores) goes.
  DELETE FROM assignment_feedback fb USING class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND fb.member_id = m.id AND fb.org_id = v_org
    AND fb.comment = '' AND fb.rubric_scores IS NULL;

  -- AI grading suggestions (M9-T08a, decision 12): drafts for the professor
  -- about her work (the comments, the levels, the points): deleted, not
  -- kept with the "former" member. Their ai_requests stay (ids, tokens).
  DELETE FROM ai_suggestions s USING class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND s.member_id = m.id AND s.org_id = v_org;

  -- Chat (M8-T01a, decision 11): her messages stay as tombstones, the text
  -- (and, from M8-T03, the file) cleared; the account's deletion below sets
  -- their sender_id (and a deleted_by of hers) to NULL ("compte supprimé").
  -- Her DM channels (one per membership, M8-T02) go with their messages.
  UPDATE chat_messages SET body = '', file_id = NULL, deleted_at = coalesce(deleted_at, now()), deleted_by = NULL
  WHERE sender_id = p_account AND org_id = v_org;
  DELETE FROM chat_channels ch USING class_members m
  WHERE m.org_id = v_org AND m.account_id = v_tomb AND ch.member_id = m.id AND ch.kind = 'dm' AND ch.org_id = v_org;

  UPDATE accounts SET photo_file_id = NULL WHERE id = p_account;
  -- Lab answers (M4-T02b): the text stays with the "former" member, like a
  -- quiz's answers; the files they sent go, with their objects.
  DELETE FROM lab_revision_files rf USING files f
  WHERE f.owner_id = p_account AND rf.file_id = f.id AND rf.org_id = v_org;
  -- Assignment submissions (M5-T02a): the same, the text stays, the files go.
  DELETE FROM assignment_revision_files af USING files f
  WHERE f.owner_id = p_account AND af.file_id = f.id AND af.org_id = v_org;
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
