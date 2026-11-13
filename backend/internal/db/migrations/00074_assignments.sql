-- File-submission assignments (M5-T02a). An assignment is a manual column
-- of the gradebook (assessments of kind 'manual': its title, points,
-- category and due date, closes_at, which must be set) with what makes it an
-- assignment: instructions, an optional opening date, draft or open. Its
-- grades are the column's (the gradebook, M5-T02b grades from the
-- submissions). A student's submission: text and up to 5 files, each save a
-- revision (the labs' pattern, M4-T02b), until the due date.
--   assignments                 one per column, deleted with it
--   assignment_submissions      one per student and assignment
--   assignment_revisions        every save, written once
--   assignment_revision_files   each revision's files (0 to 4 positions)
-- The class's purge takes them through the column's cascade (its files with
-- them, when nothing else uses them); a student's deletion keeps the text
-- with the "former" member and deletes the files; the unreferenced-file
-- cleanup keeps a file a revision names (the four functions replaced: same
-- names and signatures). Spec: docs/specs/assignments.md. Additive.

-- +goose Up
CREATE TABLE assignments (
  assessment_id uuid PRIMARY KEY,
  org_id        uuid NOT NULL,
  class_id      uuid NOT NULL,
  body_md       text NOT NULL DEFAULT '' CHECK (length(body_md) <= 100000),
  opens_at      timestamptz,
  state         text NOT NULL DEFAULT 'draft' CHECK (state IN ('draft', 'open')),
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (assessment_id, class_id, org_id) REFERENCES assessments (id, class_id, org_id) ON DELETE CASCADE
);
SELECT app_enable_org_rls('assignments');
GRANT SELECT, INSERT ON assignments TO kourassa_app;
GRANT UPDATE (body_md, opens_at, state, updated_at) ON assignments TO kourassa_app;

CREATE TABLE assignment_submissions (
  id            uuid PRIMARY KEY,
  org_id        uuid NOT NULL,
  class_id      uuid NOT NULL,
  assessment_id uuid NOT NULL,
  member_id     uuid NOT NULL,
  -- The latest revision's number and text (its files: assignment_revision_files).
  rev           integer NOT NULL CHECK (rev >= 1),
  text_md       text NOT NULL DEFAULT '' CHECK (length(text_md) <= 50000),
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (assessment_id, member_id),
  UNIQUE (id, class_id, org_id),
  FOREIGN KEY (assessment_id) REFERENCES assignments (assessment_id) ON DELETE CASCADE,
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id)
);
CREATE INDEX assignment_submissions_member_idx ON assignment_submissions (member_id);
SELECT app_enable_org_rls('assignment_submissions');
GRANT SELECT, INSERT ON assignment_submissions TO kourassa_app;
GRANT UPDATE (rev, text_md, updated_at) ON assignment_submissions TO kourassa_app;

CREATE TABLE assignment_revisions (
  id            uuid PRIMARY KEY,
  org_id        uuid NOT NULL,
  class_id      uuid NOT NULL,
  submission_id uuid NOT NULL,
  rev           integer NOT NULL CHECK (rev >= 1),
  text_md       text NOT NULL DEFAULT '' CHECK (length(text_md) <= 50000),
  created_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (submission_id, rev),
  UNIQUE (id, class_id, org_id),
  FOREIGN KEY (submission_id, class_id, org_id) REFERENCES assignment_submissions (id, class_id, org_id) ON DELETE CASCADE
);
SELECT app_enable_org_rls('assignment_revisions');
GRANT SELECT, INSERT ON assignment_revisions TO kourassa_app;

CREATE TABLE assignment_revision_files (
  revision_id uuid NOT NULL,
  file_id     uuid NOT NULL REFERENCES files (id),
  org_id      uuid NOT NULL,
  class_id    uuid NOT NULL,
  position    integer NOT NULL CHECK (position BETWEEN 0 AND 4),
  PRIMARY KEY (revision_id, file_id),
  FOREIGN KEY (revision_id, class_id, org_id) REFERENCES assignment_revisions (id, class_id, org_id) ON DELETE CASCADE
);
CREATE INDEX assignment_revision_files_file_idx ON assignment_revision_files (file_id);
SELECT app_enable_org_rls('assignment_revision_files');
GRANT SELECT, INSERT ON assignment_revision_files TO kourassa_app;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_purge_class(p_class uuid, p_org uuid)
RETURNS TABLE (purged boolean, object_key text)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  v_files uuid[];
BEGIN
  PERFORM 1 FROM classes c
  WHERE c.id = p_class AND c.org_id = p_org AND c.archived_at IS NOT NULL
    AND c.purge_at <= now() AND c.purge_notice_at >= c.archived_at AND c.purge_notice_at <= now() - interval '30 days'
  FOR UPDATE;
  IF NOT FOUND THEN
    RETURN;
  END IF;

  SELECT coalesce(array_agg(DISTINCT f), '{}') INTO v_files FROM (
    SELECT j.file_id AS f FROM absence_justifications j WHERE j.class_id = p_class AND j.org_id = p_org AND j.file_id IS NOT NULL
    UNION SELECT r.file_id FROM roster_imports r WHERE r.class_id = p_class AND r.org_id = p_org AND r.file_id IS NOT NULL
    UNION SELECT lf.file_id FROM lab_files lf WHERE lf.class_id = p_class AND lf.org_id = p_org
    UNION SELECT le.file_id FROM lab_exercises le WHERE le.class_id = p_class AND le.org_id = p_org AND le.file_id IS NOT NULL
    UNION SELECT rf.file_id FROM lab_revision_files rf WHERE rf.class_id = p_class AND rf.org_id = p_org
    UNION SELECT af.file_id FROM assignment_revision_files af WHERE af.class_id = p_class AND af.org_id = p_org) x;

  -- Children before parents (the foreign keys without a cascade).
  DELETE FROM absence_justifications WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM participation_marks WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM attendance_records WHERE class_id = p_class AND org_id = p_org;
  -- Attempts take their questions and answers; assessments their items,
  -- extensions, grades, overrides and, an assignment's (M5-T02a), its
  -- submissions with their revisions and files.
  DELETE FROM attempts WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM grade_overrides WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM grades WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM assessments WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM grade_categories WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM grade_publications WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM roster_entries WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM roster_imports WHERE class_id = p_class AND org_id = p_org;
  -- Labs (M4-T01a) point to sessions: before them (exercises cascade).
  DELETE FROM labs WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM attendance_sessions WHERE class_id = p_class AND org_id = p_org;
  -- Members take their groups, notes, progress and extensions.
  DELETE FROM class_members WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM class_groups WHERE class_id = p_class AND org_id = p_org;
  -- The class takes its sections' releases.
  DELETE FROM classes WHERE id = p_class AND org_id = p_org;

  -- Its stored events: the class topic (sessions and quizzes push on the
  -- staff channels, never stored; a student's user: events stay theirs).
  DELETE FROM events WHERE topic = 'class:' || p_class;
  DELETE FROM topic_seq WHERE topic = 'class:' || p_class;

  RETURN QUERY SELECT true, NULL::text;
  -- Its files, when nothing else points to them.
  RETURN QUERY
  DELETE FROM files f
  WHERE f.id = ANY (v_files) AND f.org_id = p_org
    AND NOT EXISTS (SELECT 1 FROM absence_justifications x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM roster_imports x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM feedback x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM course_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM orgs x WHERE x.logo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM accounts x WHERE x.photo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM lab_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM lab_exercises x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM lab_revision_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM assignment_revision_files x WHERE x.file_id = f.id)
  RETURNING true, f.object_key;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_unreferenced_org_files(p_before timestamptz, p_limit integer)
RETURNS TABLE (id uuid, org_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT f.id, f.org_id FROM files f
  WHERE f.org_id IS NOT NULL AND f.created_at < least(p_before, now())
    AND NOT EXISTS (SELECT 1 FROM orgs x WHERE x.logo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM accounts x WHERE x.photo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM roster_imports x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM absence_justifications x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM feedback x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM course_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM lab_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM lab_exercises x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM lab_revision_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM assignment_revision_files x WHERE x.file_id = f.id)
  ORDER BY f.created_at
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_delete_unreferenced_file(p_file uuid, p_org uuid, p_before timestamptz)
RETURNS text
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  v_key text;
BEGIN
  SELECT f.object_key INTO v_key FROM files f
  WHERE f.id = p_file AND f.org_id = p_org AND f.created_at < least(p_before, now())
  FOR UPDATE;
  IF NOT FOUND
    OR EXISTS (SELECT 1 FROM orgs x WHERE x.logo_file_id = p_file)
    OR EXISTS (SELECT 1 FROM accounts x WHERE x.photo_file_id = p_file)
    OR EXISTS (SELECT 1 FROM roster_imports x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM absence_justifications x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM feedback x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM course_files x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM lab_files x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM lab_exercises x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM lab_revision_files x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM assignment_revision_files x WHERE x.file_id = p_file) THEN
    RETURN NULL;
  END IF;
  DELETE FROM files WHERE id = p_file;
  RETURN v_key;
END
$$;
-- +goose StatementEnd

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
    AND NOT EXISTS (SELECT 1 FROM assignment_submissions x WHERE x.member_id = m.id AND x.org_id = v_org);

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

-- The purges (definers) reach the tables.
CREATE POLICY purge_class ON assignments TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON assignment_submissions TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON assignment_revisions TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON assignment_revision_files TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_student ON assignment_submissions FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY purge_student ON assignment_revision_files TO CURRENT_USER USING (true) WITH CHECK (true);

-- +goose Down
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
    AND NOT EXISTS (SELECT 1 FROM lab_submissions x WHERE x.member_id = m.id AND x.org_id = v_org);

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

  UPDATE accounts SET photo_file_id = NULL WHERE id = p_account;
  -- Lab answers (M4-T02b): the text stays with the "former" member, like a
  -- quiz's answers; the files they sent go, with their objects.
  DELETE FROM lab_revision_files rf USING files f
  WHERE f.owner_id = p_account AND rf.file_id = f.id AND rf.org_id = v_org;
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

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_delete_unreferenced_file(p_file uuid, p_org uuid, p_before timestamptz)
RETURNS text
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  v_key text;
BEGIN
  SELECT f.object_key INTO v_key FROM files f
  WHERE f.id = p_file AND f.org_id = p_org AND f.created_at < least(p_before, now())
  FOR UPDATE;
  IF NOT FOUND
    OR EXISTS (SELECT 1 FROM orgs x WHERE x.logo_file_id = p_file)
    OR EXISTS (SELECT 1 FROM accounts x WHERE x.photo_file_id = p_file)
    OR EXISTS (SELECT 1 FROM roster_imports x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM absence_justifications x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM feedback x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM course_files x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM lab_files x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM lab_exercises x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM lab_revision_files x WHERE x.file_id = p_file) THEN
    RETURN NULL;
  END IF;
  DELETE FROM files WHERE id = p_file;
  RETURN v_key;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_unreferenced_org_files(p_before timestamptz, p_limit integer)
RETURNS TABLE (id uuid, org_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT f.id, f.org_id FROM files f
  WHERE f.org_id IS NOT NULL AND f.created_at < least(p_before, now())
    AND NOT EXISTS (SELECT 1 FROM orgs x WHERE x.logo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM accounts x WHERE x.photo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM roster_imports x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM absence_justifications x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM feedback x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM course_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM lab_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM lab_exercises x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM lab_revision_files x WHERE x.file_id = f.id)
  ORDER BY f.created_at
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_purge_class(p_class uuid, p_org uuid)
RETURNS TABLE (purged boolean, object_key text)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  v_files uuid[];
BEGIN
  PERFORM 1 FROM classes c
  WHERE c.id = p_class AND c.org_id = p_org AND c.archived_at IS NOT NULL
    AND c.purge_at <= now() AND c.purge_notice_at >= c.archived_at AND c.purge_notice_at <= now() - interval '30 days'
  FOR UPDATE;
  IF NOT FOUND THEN
    RETURN;
  END IF;

  SELECT coalesce(array_agg(DISTINCT f), '{}') INTO v_files FROM (
    SELECT j.file_id AS f FROM absence_justifications j WHERE j.class_id = p_class AND j.org_id = p_org AND j.file_id IS NOT NULL
    UNION SELECT r.file_id FROM roster_imports r WHERE r.class_id = p_class AND r.org_id = p_org AND r.file_id IS NOT NULL
    UNION SELECT lf.file_id FROM lab_files lf WHERE lf.class_id = p_class AND lf.org_id = p_org
    UNION SELECT le.file_id FROM lab_exercises le WHERE le.class_id = p_class AND le.org_id = p_org AND le.file_id IS NOT NULL
    UNION SELECT rf.file_id FROM lab_revision_files rf WHERE rf.class_id = p_class AND rf.org_id = p_org) x;

  -- Children before parents (the foreign keys without a cascade).
  DELETE FROM absence_justifications WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM participation_marks WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM attendance_records WHERE class_id = p_class AND org_id = p_org;
  -- Attempts take their questions and answers; assessments their items,
  -- extensions, grades and overrides.
  DELETE FROM attempts WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM grade_overrides WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM grades WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM assessments WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM grade_categories WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM grade_publications WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM roster_entries WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM roster_imports WHERE class_id = p_class AND org_id = p_org;
  -- Labs (M4-T01a) point to sessions: before them (exercises cascade).
  DELETE FROM labs WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM attendance_sessions WHERE class_id = p_class AND org_id = p_org;
  -- Members take their groups, notes, progress and extensions.
  DELETE FROM class_members WHERE class_id = p_class AND org_id = p_org;
  DELETE FROM class_groups WHERE class_id = p_class AND org_id = p_org;
  -- The class takes its sections' releases.
  DELETE FROM classes WHERE id = p_class AND org_id = p_org;

  -- Its stored events: the class topic (sessions and quizzes push on the
  -- staff channels, never stored; a student's user: events stay theirs).
  DELETE FROM events WHERE topic = 'class:' || p_class;
  DELETE FROM topic_seq WHERE topic = 'class:' || p_class;

  RETURN QUERY SELECT true, NULL::text;
  -- Its files, when nothing else points to them.
  RETURN QUERY
  DELETE FROM files f
  WHERE f.id = ANY (v_files) AND f.org_id = p_org
    AND NOT EXISTS (SELECT 1 FROM absence_justifications x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM roster_imports x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM feedback x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM course_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM orgs x WHERE x.logo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM accounts x WHERE x.photo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM lab_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM lab_exercises x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM lab_revision_files x WHERE x.file_id = f.id)
  RETURNING true, f.object_key;
END
$$;
-- +goose StatementEnd

DROP TABLE assignment_revision_files;
DROP TABLE assignment_revisions;
DROP TABLE assignment_submissions;
DROP TABLE assignments;
