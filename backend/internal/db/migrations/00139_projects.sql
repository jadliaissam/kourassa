-- Projects and internships (M12-T01a). Spec: docs/specs/projects.md "Model,
-- links, access (M12-T01a)".
--
-- projects: org-scoped (org RLS), owned by its supervisor (a professor active
-- in the org), with optional semester (ON DELETE SET NULL on semester_id),
-- kind ('pfe' | 'internship' | 'project'), state ('active' | 'completed' |
-- 'archived'), company/external supervisor metadata, and start/end dates.
--
-- project_students: links 0..6 active students of the same org to a project.
-- Cascades on project delete; account_id is NO ACTION so student purge and
-- merge explicitly handle links (purge moves to "Ancien étudiant #N", merge
-- deduplicates and moves to the kept account).
--
-- Additive: new tables, partial index on accounts for active-student org
-- lookup, and updated app_merge_students / app_purge_student bodies.

-- +goose Up
CREATE TABLE projects (
  id                  uuid PRIMARY KEY,
  org_id              uuid NOT NULL REFERENCES orgs (id),
  supervisor_id       uuid NOT NULL REFERENCES accounts (id),
  semester_id         uuid,
  title               text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
  kind                text NOT NULL CHECK (kind IN ('pfe', 'internship', 'project')),
  state               text NOT NULL DEFAULT 'active' CHECK (state IN ('active', 'completed', 'archived')),
  description_md      text NOT NULL DEFAULT '' CHECK (length(description_md) <= 50000),
  company_name        text NOT NULL DEFAULT '' CHECK (length(company_name) <= 200),
  external_supervisor text NOT NULL DEFAULT '' CHECK (length(external_supervisor) <= 200),
  starts_on           date,
  ends_on             date,
  archived_at         timestamptz,
  created_at          timestamptz NOT NULL DEFAULT now(),
  updated_at          timestamptz NOT NULL DEFAULT now(),
  CHECK (starts_on IS NULL OR ends_on IS NULL OR starts_on <= ends_on),
  CHECK ((state = 'archived') = (archived_at IS NOT NULL)),
  CONSTRAINT projects_semester_fkey FOREIGN KEY (semester_id, org_id) REFERENCES semesters (id, org_id) ON DELETE SET NULL (semester_id),
  UNIQUE (id, org_id)
);
CREATE INDEX projects_supervisor_idx ON projects (org_id, supervisor_id, created_at DESC, id DESC);
CREATE INDEX projects_semester_idx ON projects (semester_id) WHERE semester_id IS NOT NULL;
SELECT app_enable_org_rls('projects');
-- No org_id or supervisor_id change.
GRANT SELECT, INSERT, DELETE ON projects TO kourassa_app;
GRANT UPDATE (semester_id, title, kind, state, description_md, company_name, external_supervisor, starts_on, ends_on, archived_at, updated_at)
  ON projects TO kourassa_app;

CREATE TABLE project_students (
  project_id uuid NOT NULL,
  org_id     uuid NOT NULL,
  account_id uuid NOT NULL REFERENCES accounts (id),
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (project_id, account_id),
  FOREIGN KEY (project_id, org_id) REFERENCES projects (id, org_id) ON DELETE CASCADE
);
CREATE INDEX project_students_account_idx ON project_students (org_id, account_id, created_at DESC, project_id DESC);
SELECT app_enable_org_rls('project_students');
GRANT SELECT, INSERT, DELETE ON project_students TO kourassa_app;

-- Active student lookup in an org (GET /app/projects/students).
CREATE INDEX accounts_org_active_students_idx
  ON accounts (org_id, lower(display_name), id)
  WHERE org_id IS NOT NULL AND kind = 'student' AND status = 'active';

-- The purge and merge definers run as the table owner under FORCE RLS (00031, 00113).
CREATE POLICY purge_student ON project_students TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY merge_students ON project_students TO CURRENT_USER USING (true) WITH CHECK (true);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_merge_students(p_org uuid, p_keep uuid, p_absorb uuid, p_actor uuid)
RETURNS jsonb
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  v_plan   jsonb;
  v_drop   uuid[];
  v_counts jsonb;
  v_photo  uuid;
  v_n      bigint;
BEGIN
  IF p_keep = p_absorb THEN
    RETURN jsonb_build_object('error', 'same_account');
  END IF;
  PERFORM 1 FROM accounts a
  WHERE a.id IN (p_keep, p_absorb) AND a.org_id = p_org AND a.kind = 'student'
  ORDER BY a.id FOR UPDATE;
  PERFORM 1 FROM class_members m
  WHERE m.org_id = p_org AND m.account_id IN (p_keep, p_absorb)
  ORDER BY m.id FOR UPDATE;

  v_plan := app_student_merge_plan(p_org, p_keep, p_absorb);
  IF v_plan ? 'error' THEN
    RETURN v_plan;
  END IF;
  IF jsonb_array_length(v_plan->'conflicts') > 0 THEN
    RETURN jsonb_build_object('error', 'merge_conflict', 'conflicts', v_plan->'conflicts');
  END IF;

  SELECT coalesce(array_agg((d->>'member_id')::uuid), '{}') INTO v_drop
  FROM jsonb_array_elements(v_plan->'dropped_requests') d;
  UPDATE roster_entries r SET claimed_by = NULL, updated_at = now()
  WHERE r.org_id = p_org AND r.claimed_by = ANY (v_drop);
  DELETE FROM class_members m
  WHERE m.org_id = p_org AND m.id = ANY (v_drop) AND m.account_id IN (p_keep, p_absorb) AND m.status IN ('pending', 'rejected');
  GET DIAGNOSTICS v_n = ROW_COUNT;
  IF v_n <> cardinality(v_drop) THEN
    RAISE EXCEPTION 'student merge: % of % requests dropped', v_n, cardinality(v_drop);
  END IF;

  v_counts := v_plan->'counts';

  UPDATE class_members SET account_id = p_keep, updated_at = now()
  WHERE org_id = p_org AND account_id = p_absorb;
  GET DIAGNOSTICS v_n = ROW_COUNT;
  IF v_n <> (v_counts->>'memberships')::bigint THEN
    RAISE EXCEPTION 'student merge: % memberships moved, % planned', v_n, v_counts->>'memberships';
  END IF;

  SELECT a.photo_file_id INTO v_photo FROM accounts a WHERE a.id = p_absorb;
  IF v_photo IS NOT NULL THEN
    UPDATE accounts SET photo_file_id = NULL WHERE id = p_absorb;
    UPDATE files SET ref_count = greatest(ref_count - 1, 0) WHERE id = v_photo;
  END IF;
  UPDATE files SET owner_id = p_keep WHERE owner_id = p_absorb;

  UPDATE chat_messages x SET client_id = x.id::text
  WHERE x.sender_id = p_absorb
    AND EXISTS (SELECT 1 FROM chat_messages k WHERE k.sender_id = p_keep AND k.client_id = x.client_id);
  UPDATE chat_messages SET sender_id = p_keep WHERE sender_id = p_absorb;
  UPDATE chat_messages SET deleted_by = p_keep WHERE deleted_by = p_absorb;
  DELETE FROM chat_reads x WHERE x.account_id = p_absorb
    AND EXISTS (SELECT 1 FROM chat_reads k WHERE k.account_id = p_keep AND k.channel_id = x.channel_id);
  UPDATE chat_reads SET account_id = p_keep WHERE account_id = p_absorb;
  DELETE FROM chat_reports x WHERE x.reporter_id = p_absorb
    AND EXISTS (SELECT 1 FROM chat_reports k WHERE k.reporter_id = p_keep AND k.message_id = x.message_id);
  UPDATE chat_reports SET reporter_id = p_keep WHERE reporter_id = p_absorb;
  UPDATE chat_reports SET author_id = p_keep WHERE author_id = p_absorb;
  DELETE FROM chat_reactions x WHERE x.account_id = p_absorb
    AND EXISTS (SELECT 1 FROM chat_reactions k WHERE k.account_id = p_keep AND k.message_id = x.message_id AND k.emoji = x.emoji);
  UPDATE chat_reactions SET account_id = p_keep WHERE account_id = p_absorb;
  UPDATE notifications SET account_id = p_keep WHERE account_id = p_absorb;
  UPDATE absence_alerts SET account_id = p_keep WHERE account_id = p_absorb;
  UPDATE feedback SET account_id = p_keep WHERE account_id = p_absorb;

  -- Projects (M12-T01a): keep the kept account's link when both share a project, move the rest.
  DELETE FROM project_students x WHERE x.org_id = p_org AND x.account_id = p_absorb
    AND EXISTS (SELECT 1 FROM project_students k WHERE k.org_id = p_org AND k.project_id = x.project_id AND k.account_id = p_keep);
  UPDATE project_students SET account_id = p_keep WHERE org_id = p_org AND account_id = p_absorb;

  DELETE FROM jobs WHERE kind = 'send_email' AND lower(payload->>'to') IN (
    (SELECT lower(a.email) FROM accounts a WHERE a.id = p_absorb
     UNION SELECT lower(p.institutional_email) FROM student_profiles p WHERE p.account_id = p_absorb AND p.institutional_email IS NOT NULL
     UNION SELECT lower(c.email) FROM institutional_email_codes c WHERE c.account_id = p_absorb)
    EXCEPT
    (SELECT lower(a.email) FROM accounts a WHERE a.id = p_keep
     UNION SELECT lower(p.institutional_email) FROM student_profiles p WHERE p.account_id = p_keep AND p.institutional_email IS NOT NULL
     UNION SELECT lower(c.email) FROM institutional_email_codes c WHERE c.account_id = p_keep));
  DELETE FROM events WHERE topic = 'user:' || p_absorb;
  DELETE FROM topic_seq WHERE topic = 'user:' || p_absorb;
  DELETE FROM impersonations WHERE account_id = p_absorb;
  DELETE FROM accounts WHERE id = p_absorb;

  INSERT INTO audit_log (id, org_id, actor_id, action, target_type, target_id, meta)
  VALUES (gen_random_uuid(), p_org, p_actor, 'student.merged', 'account', p_keep,
          jsonb_build_object('absorbed', p_absorb, 'counts', v_counts, 'dropped', cardinality(v_drop)));

  RETURN jsonb_build_object('counts', v_counts,
    'classes', (SELECT coalesce(jsonb_agg(jsonb_build_object('id', c->'id', 'status', c->'status')), '[]')
                FROM jsonb_array_elements(v_plan->'classes') c));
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

  PERFORM pg_advisory_xact_lock(hashtext('former-students:' || v_org));
  SELECT count(*) + 1 INTO v_n FROM accounts
  WHERE org_id = v_org AND kind = 'student' AND email LIKE 'former-%@deleted.invalid';
  INSERT INTO accounts (id, kind, org_id, email, display_name, status)
  VALUES (v_tomb, 'student', v_org, 'former-' || v_tomb || '@deleted.invalid', 'Ancien étudiant #' || v_n, 'disabled');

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

  -- Projects (M12-T01a): keep project participation under the anonymous "former" account.
  UPDATE project_students SET account_id = v_tomb WHERE org_id = v_org AND account_id = p_account;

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
  INSERT INTO accounts (id, kind, org_id, email, display_name, status)
  VALUES (v_tomb, 'student', v_org, 'former-' || v_tomb || '@deleted.invalid', 'Ancien étudiant #' || v_n, 'disabled');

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
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_merge_students(p_org uuid, p_keep uuid, p_absorb uuid, p_actor uuid)
RETURNS jsonb
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  v_plan   jsonb;
  v_drop   uuid[];
  v_counts jsonb;
  v_photo  uuid;
  v_n      bigint;
BEGIN
  IF p_keep = p_absorb THEN
    RETURN jsonb_build_object('error', 'same_account');
  END IF;
  PERFORM 1 FROM accounts a
  WHERE a.id IN (p_keep, p_absorb) AND a.org_id = p_org AND a.kind = 'student'
  ORDER BY a.id FOR UPDATE;
  PERFORM 1 FROM class_members m
  WHERE m.org_id = p_org AND m.account_id IN (p_keep, p_absorb)
  ORDER BY m.id FOR UPDATE;

  v_plan := app_student_merge_plan(p_org, p_keep, p_absorb);
  IF v_plan ? 'error' THEN
    RETURN v_plan;
  END IF;
  IF jsonb_array_length(v_plan->'conflicts') > 0 THEN
    RETURN jsonb_build_object('error', 'merge_conflict', 'conflicts', v_plan->'conflicts');
  END IF;

  SELECT coalesce(array_agg((d->>'member_id')::uuid), '{}') INTO v_drop
  FROM jsonb_array_elements(v_plan->'dropped_requests') d;
  UPDATE roster_entries r SET claimed_by = NULL, updated_at = now()
  WHERE r.org_id = p_org AND r.claimed_by = ANY (v_drop);
  DELETE FROM class_members m
  WHERE m.org_id = p_org AND m.id = ANY (v_drop) AND m.account_id IN (p_keep, p_absorb) AND m.status IN ('pending', 'rejected');
  GET DIAGNOSTICS v_n = ROW_COUNT;
  IF v_n <> cardinality(v_drop) THEN
    RAISE EXCEPTION 'student merge: % of % requests dropped', v_n, cardinality(v_drop);
  END IF;

  v_counts := v_plan->'counts';

  UPDATE class_members SET account_id = p_keep, updated_at = now()
  WHERE org_id = p_org AND account_id = p_absorb;
  GET DIAGNOSTICS v_n = ROW_COUNT;
  IF v_n <> (v_counts->>'memberships')::bigint THEN
    RAISE EXCEPTION 'student merge: % memberships moved, % planned', v_n, v_counts->>'memberships';
  END IF;

  SELECT a.photo_file_id INTO v_photo FROM accounts a WHERE a.id = p_absorb;
  IF v_photo IS NOT NULL THEN
    UPDATE accounts SET photo_file_id = NULL WHERE id = p_absorb;
    UPDATE files SET ref_count = greatest(ref_count - 1, 0) WHERE id = v_photo;
  END IF;
  UPDATE files SET owner_id = p_keep WHERE owner_id = p_absorb;

  UPDATE chat_messages x SET client_id = x.id::text
  WHERE x.sender_id = p_absorb
    AND EXISTS (SELECT 1 FROM chat_messages k WHERE k.sender_id = p_keep AND k.client_id = x.client_id);
  UPDATE chat_messages SET sender_id = p_keep WHERE sender_id = p_absorb;
  UPDATE chat_messages SET deleted_by = p_keep WHERE deleted_by = p_absorb;
  DELETE FROM chat_reads x WHERE x.account_id = p_absorb
    AND EXISTS (SELECT 1 FROM chat_reads k WHERE k.account_id = p_keep AND k.channel_id = x.channel_id);
  UPDATE chat_reads SET account_id = p_keep WHERE account_id = p_absorb;
  DELETE FROM chat_reports x WHERE x.reporter_id = p_absorb
    AND EXISTS (SELECT 1 FROM chat_reports k WHERE k.reporter_id = p_keep AND k.message_id = x.message_id);
  UPDATE chat_reports SET reporter_id = p_keep WHERE reporter_id = p_absorb;
  UPDATE chat_reports SET author_id = p_keep WHERE author_id = p_absorb;
  DELETE FROM chat_reactions x WHERE x.account_id = p_absorb
    AND EXISTS (SELECT 1 FROM chat_reactions k WHERE k.account_id = p_keep AND k.message_id = x.message_id AND k.emoji = x.emoji);
  UPDATE chat_reactions SET account_id = p_keep WHERE account_id = p_absorb;
  UPDATE notifications SET account_id = p_keep WHERE account_id = p_absorb;
  UPDATE absence_alerts SET account_id = p_keep WHERE account_id = p_absorb;
  UPDATE feedback SET account_id = p_keep WHERE account_id = p_absorb;

  DELETE FROM jobs WHERE kind = 'send_email' AND lower(payload->>'to') IN (
    (SELECT lower(a.email) FROM accounts a WHERE a.id = p_absorb
     UNION SELECT lower(p.institutional_email) FROM student_profiles p WHERE p.account_id = p_absorb AND p.institutional_email IS NOT NULL
     UNION SELECT lower(c.email) FROM institutional_email_codes c WHERE c.account_id = p_absorb)
    EXCEPT
    (SELECT lower(a.email) FROM accounts a WHERE a.id = p_keep
     UNION SELECT lower(p.institutional_email) FROM student_profiles p WHERE p.account_id = p_keep AND p.institutional_email IS NOT NULL
     UNION SELECT lower(c.email) FROM institutional_email_codes c WHERE c.account_id = p_keep));
  DELETE FROM events WHERE topic = 'user:' || p_absorb;
  DELETE FROM topic_seq WHERE topic = 'user:' || p_absorb;
  DELETE FROM impersonations WHERE account_id = p_absorb;
  DELETE FROM accounts WHERE id = p_absorb;

  INSERT INTO audit_log (id, org_id, actor_id, action, target_type, target_id, meta)
  VALUES (gen_random_uuid(), p_org, p_actor, 'student.merged', 'account', p_keep,
          jsonb_build_object('absorbed', p_absorb, 'counts', v_counts, 'dropped', cardinality(v_drop)));

  RETURN jsonb_build_object('counts', v_counts,
    'classes', (SELECT coalesce(jsonb_agg(jsonb_build_object('id', c->'id', 'status', c->'status')), '[]')
                FROM jsonb_array_elements(v_plan->'classes') c));
END
$$;
-- +goose StatementEnd
DROP POLICY merge_students ON project_students;
DROP POLICY purge_student ON project_students;
DROP INDEX accounts_org_active_students_idx;
DROP TABLE project_students;
DROP TABLE projects;
