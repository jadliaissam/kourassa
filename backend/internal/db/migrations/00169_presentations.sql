-- Student presentations (PR-T01s, docs/plans/PRESENTATIONS.md; spec
-- docs/specs/presentations.md). A class's professor creates presentations,
-- assigns active students to each (a group), defines its mark categories
-- (name, maximum) and marks each assigned student per category; the marks
-- are hidden from the students until published. Every assigned student sets
-- the status and uploads resources (the file pipeline, purpose
-- presentation_resource).
--
-- presentations: one per presentation of a class (title required; an
-- optional date, duration and room). status starts in_progress; cancelled
-- and excused carry a motif (1 to 500 characters), the other statuses none.
-- uploads_reopened: the professor reopened the uploads of a closed status
-- (done, cancelled, excused); any status change clears it.
-- marks_published_at: the students see their marks from then on.
-- presentation_assignees: the group (active members of the class).
-- presentation_categories: the criteria (at most 20), each with a maximum.
-- presentation_marks: one mark per category and assigned student; goes with
-- the category, the assignment (unassigning drops the marks) and the member.
-- presentation_resources: the uploaded files; member_id the uploading
-- student (NULL: the professor). file_id is NO ACTION: whoever deletes a
-- file deletes its resource first (the student purge does).
--
-- Org RLS on every table; ownership (the class's owner, the assigned
-- member) is in the queries. Everything goes with the class (cascade), and
-- the assignments, marks and resources of a member with the member (the
-- member delete, M10-T07c1). The student purge keeps assignments and marks
-- with the "former" member, clears the motifs of her presentations and
-- deletes her resources with her files; the merge moves them with the
-- membership (no change to app_merge_students). The file cleanup and the
-- member delete check the new file reference (00153's bodies plus one line).
--
-- Additive: five new tables and function bodies; older binaries never read
-- the tables.

-- +goose Up
CREATE TABLE presentations (
  id                 uuid PRIMARY KEY,
  org_id             uuid NOT NULL,
  class_id           uuid NOT NULL,
  title              text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
  description        text NOT NULL DEFAULT '' CHECK (length(description) <= 5000),
  scheduled_at       timestamptz,
  duration_minutes   smallint CHECK (duration_minutes BETWEEN 1 AND 600),
  room               text CHECK (length(room) BETWEEN 1 AND 120),
  status             text NOT NULL DEFAULT 'in_progress'
                     CHECK (status IN ('in_progress', 'ready_to_present', 'done', 'cancelled', 'excused')),
  status_motif       text CHECK (length(status_motif) BETWEEN 1 AND 500),
  status_changed_at  timestamptz NOT NULL DEFAULT now(),
  uploads_reopened   boolean NOT NULL DEFAULT false,
  marks_published_at timestamptz,
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT presentations_motif_check CHECK ((status IN ('cancelled', 'excused')) = (status_motif IS NOT NULL)),
  UNIQUE (id, class_id, org_id),
  FOREIGN KEY (class_id, org_id) REFERENCES classes (id, org_id) ON DELETE CASCADE
);
-- The class's list and the professor's calendar (by date), the class's cascade.
CREATE INDEX presentations_class_idx ON presentations (class_id, scheduled_at);
SELECT app_enable_org_rls('presentations');
GRANT SELECT, INSERT, DELETE ON presentations TO kourassa_app;
GRANT UPDATE (title, description, scheduled_at, duration_minutes, room, status, status_motif, status_changed_at,
  uploads_reopened, marks_published_at, updated_at) ON presentations TO kourassa_app;

CREATE TABLE presentation_assignees (
  presentation_id uuid NOT NULL,
  member_id       uuid NOT NULL,
  org_id          uuid NOT NULL,
  class_id        uuid NOT NULL,
  created_at      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (presentation_id, member_id),
  FOREIGN KEY (presentation_id, class_id, org_id) REFERENCES presentations (id, class_id, org_id) ON DELETE CASCADE,
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id) ON DELETE CASCADE
);
-- The student's reads (list, calendar) and the member's cascade.
CREATE INDEX presentation_assignees_member_idx ON presentation_assignees (member_id);
SELECT app_enable_org_rls('presentation_assignees');
GRANT SELECT, INSERT, DELETE ON presentation_assignees TO kourassa_app;

CREATE TABLE presentation_categories (
  id              uuid PRIMARY KEY,
  presentation_id uuid NOT NULL,
  org_id          uuid NOT NULL,
  class_id        uuid NOT NULL,
  name            text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
  max_points      numeric(6, 2) NOT NULL CHECK (max_points > 0 AND max_points <= 1000),
  position        smallint NOT NULL CHECK (position BETWEEN 0 AND 19),
  UNIQUE (id, presentation_id),
  FOREIGN KEY (presentation_id, class_id, org_id) REFERENCES presentations (id, class_id, org_id) ON DELETE CASCADE
);
CREATE INDEX presentation_categories_presentation_idx ON presentation_categories (presentation_id, position);
SELECT app_enable_org_rls('presentation_categories');
GRANT SELECT, INSERT, DELETE ON presentation_categories TO kourassa_app;
GRANT UPDATE (name, max_points, position) ON presentation_categories TO kourassa_app;

CREATE TABLE presentation_marks (
  category_id     uuid NOT NULL,
  member_id       uuid NOT NULL,
  presentation_id uuid NOT NULL,
  org_id          uuid NOT NULL,
  class_id        uuid NOT NULL,
  value           numeric(6, 2) NOT NULL CHECK (value >= 0),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (category_id, member_id),
  FOREIGN KEY (category_id, presentation_id) REFERENCES presentation_categories (id, presentation_id) ON DELETE CASCADE,
  FOREIGN KEY (presentation_id, member_id) REFERENCES presentation_assignees (presentation_id, member_id) ON DELETE CASCADE,
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id) ON DELETE CASCADE
);
CREATE INDEX presentation_marks_presentation_idx ON presentation_marks (presentation_id, member_id);
CREATE INDEX presentation_marks_member_idx ON presentation_marks (member_id);
SELECT app_enable_org_rls('presentation_marks');
GRANT SELECT, INSERT, DELETE ON presentation_marks TO kourassa_app;
GRANT UPDATE (value, updated_at) ON presentation_marks TO kourassa_app;

CREATE TABLE presentation_resources (
  id              uuid PRIMARY KEY,
  presentation_id uuid NOT NULL,
  org_id          uuid NOT NULL,
  class_id        uuid NOT NULL,
  file_id         uuid NOT NULL UNIQUE REFERENCES files (id),
  member_id       uuid,
  created_at      timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (presentation_id, class_id, org_id) REFERENCES presentations (id, class_id, org_id) ON DELETE CASCADE,
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id) ON DELETE CASCADE
);
CREATE INDEX presentation_resources_presentation_idx ON presentation_resources (presentation_id, created_at);
CREATE INDEX presentation_resources_member_idx ON presentation_resources (member_id) WHERE member_id IS NOT NULL;
SELECT app_enable_org_rls('presentation_resources');
-- Never updated: a removal deletes the row (the file goes with the cleanup).
GRANT SELECT, INSERT, DELETE ON presentation_resources TO kourassa_app;

-- The purges, the member delete and the merge (definers) run as the table
-- owner under FORCE RLS (00031, 00061, 00113, 00114).
CREATE POLICY purge_class ON presentations TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_student ON presentations TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON presentation_assignees TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_student ON presentation_assignees TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON presentation_assignees TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON presentation_categories TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON presentation_marks TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON presentation_marks TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_class ON presentation_resources TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_student ON presentation_resources TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON presentation_resources TO CURRENT_USER USING (true) WITH CHECK (true);

-- Every file reference is checked by the cleanup (M3-T19e) and the member
-- delete (M10-T07c1); 00153's bodies plus presentation_resources.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_unreferenced_org_files(p_before timestamptz, p_limit integer)
RETURNS TABLE (id uuid, org_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT f.id, f.org_id FROM files f
  WHERE f.org_id IS NOT NULL AND f.created_at < least(p_before, now())
    AND NOT EXISTS (SELECT 1 FROM orgs x WHERE x.logo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM orgs x WHERE x.banner_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM courses x WHERE x.logo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM courses x WHERE x.banner_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM classes x WHERE x.logo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM classes x WHERE x.banner_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM accounts x WHERE x.photo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM roster_imports x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM absence_justifications x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM feedback x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM course_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM lab_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM lab_exercises x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM lab_revision_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM assignment_revision_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM chat_messages x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM project_report_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM phd_yearly_report_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM presentation_resources x WHERE x.file_id = f.id)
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
    OR EXISTS (SELECT 1 FROM orgs x WHERE x.banner_file_id = p_file)
    OR EXISTS (SELECT 1 FROM courses x WHERE x.logo_file_id = p_file)
    OR EXISTS (SELECT 1 FROM courses x WHERE x.banner_file_id = p_file)
    OR EXISTS (SELECT 1 FROM classes x WHERE x.logo_file_id = p_file)
    OR EXISTS (SELECT 1 FROM classes x WHERE x.banner_file_id = p_file)
    OR EXISTS (SELECT 1 FROM accounts x WHERE x.photo_file_id = p_file)
    OR EXISTS (SELECT 1 FROM roster_imports x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM absence_justifications x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM feedback x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM course_files x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM lab_files x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM lab_exercises x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM lab_revision_files x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM assignment_revision_files x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM chat_messages x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM project_report_files x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM phd_yearly_report_files x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM presentation_resources x WHERE x.file_id = p_file) THEN
    RETURN NULL;
  END IF;
  DELETE FROM files WHERE id = p_file;
  RETURN v_key;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_member_delete_files(p_org uuid, p_class uuid, p_member uuid, p_account uuid)
RETURNS uuid[]
LANGUAGE sql STABLE SET search_path = pg_catalog, public, pg_temp AS $$
  WITH gone_msgs AS (
    SELECT x.id, x.file_id FROM chat_messages x JOIN chat_channels ch ON ch.id = x.channel_id AND ch.org_id = x.org_id
    WHERE x.org_id = p_org AND x.class_id = p_class AND x.file_id IS NOT NULL
      AND ((ch.kind = 'dm' AND ch.member_id = p_member) OR (ch.kind = 'class' AND x.sender_id = p_account))
  ), candidates AS (
    SELECT j.file_id AS id FROM absence_justifications j
    WHERE j.org_id = p_org AND j.class_id = p_class AND j.member_id = p_member AND j.file_id IS NOT NULL
    UNION
    SELECT rf.file_id FROM lab_revision_files rf
    JOIN lab_revisions r ON r.id = rf.revision_id AND r.org_id = rf.org_id
    JOIN lab_submissions s ON s.id = r.submission_id AND s.org_id = r.org_id
    WHERE s.org_id = p_org AND s.class_id = p_class AND s.member_id = p_member
    UNION
    SELECT af.file_id FROM assignment_revision_files af
    JOIN assignment_revisions r ON r.id = af.revision_id AND r.org_id = af.org_id
    JOIN assignment_submissions s ON s.id = r.submission_id AND s.org_id = r.org_id
    WHERE s.org_id = p_org AND s.class_id = p_class AND s.member_id = p_member
    UNION
    SELECT g.file_id FROM gone_msgs g
    UNION
    SELECT pr.file_id FROM presentation_resources pr
    WHERE pr.org_id = p_org AND pr.class_id = p_class AND pr.member_id = p_member
  )
  SELECT coalesce(array_agg(f.id ORDER BY f.id), '{}')
  FROM files f JOIN candidates c ON c.id = f.id
  WHERE f.org_id = p_org
    AND NOT EXISTS (SELECT 1 FROM absence_justifications x WHERE x.file_id = f.id AND x.member_id <> p_member)
    AND NOT EXISTS (SELECT 1 FROM lab_revision_files x
                    JOIN lab_revisions r ON r.id = x.revision_id AND r.org_id = x.org_id
                    JOIN lab_submissions s ON s.id = r.submission_id AND s.org_id = r.org_id
                    WHERE x.file_id = f.id AND s.member_id <> p_member)
    AND NOT EXISTS (SELECT 1 FROM assignment_revision_files x
                    JOIN assignment_revisions r ON r.id = x.revision_id AND r.org_id = x.org_id
                    JOIN assignment_submissions s ON s.id = r.submission_id AND s.org_id = r.org_id
                    WHERE x.file_id = f.id AND s.member_id <> p_member)
    AND NOT EXISTS (SELECT 1 FROM chat_messages x WHERE x.file_id = f.id AND x.id NOT IN (SELECT g.id FROM gone_msgs g))
    AND NOT EXISTS (SELECT 1 FROM orgs x WHERE x.logo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM orgs x WHERE x.banner_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM courses x WHERE x.logo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM courses x WHERE x.banner_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM classes x WHERE x.logo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM classes x WHERE x.banner_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM accounts x WHERE x.photo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM roster_imports x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM feedback x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM course_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM lab_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM lab_exercises x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM project_report_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM phd_yearly_report_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM presentation_resources x WHERE x.file_id = f.id AND x.member_id IS DISTINCT FROM p_member)
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_delete_class_member(p_org uuid, p_class uuid, p_member uuid, p_actor uuid)
RETURNS jsonb
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  v_account uuid;
  v_status  text;
  v_counts  jsonb;
  v_files   uuid[];
  v_keys    jsonb;
  v_n       bigint;
BEGIN
  PERFORM 1 FROM classes c WHERE c.id = p_class AND c.org_id = p_org AND c.owner_id = p_actor;
  IF NOT FOUND THEN
    RETURN jsonb_build_object('error', 'not_found');
  END IF;
  SELECT m.account_id, m.status INTO v_account, v_status FROM class_members m
  WHERE m.id = p_member AND m.org_id = p_org AND m.class_id = p_class
  FOR UPDATE;
  IF NOT FOUND THEN
    RETURN jsonb_build_object('error', 'not_found');
  END IF;

  v_counts := app_member_delete_counts(p_org, p_class, p_member, v_account);
  v_files := app_member_delete_files(p_org, p_class, p_member, v_account);

  UPDATE files f SET ref_count = greatest(f.ref_count - j.n, 0)
  FROM (SELECT x.file_id, count(*) AS n FROM absence_justifications x
        WHERE x.org_id = p_org AND x.class_id = p_class AND x.member_id = p_member AND x.file_id IS NOT NULL
        GROUP BY x.file_id) j
  WHERE f.id = j.file_id AND f.org_id = p_org;
  DELETE FROM absence_justifications WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  DELETE FROM attendance_records WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  DELETE FROM participation_marks WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  DELETE FROM attempts WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  DELETE FROM grade_overrides WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  DELETE FROM grades WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  DELETE FROM lab_submissions WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  DELETE FROM assignment_submissions WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  DELETE FROM assignment_feedback WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  UPDATE roster_entries SET claimed_by = NULL, updated_at = now()
  WHERE org_id = p_org AND class_id = p_class AND claimed_by = p_member;

  UPDATE chat_messages x SET body = '', file_id = NULL, deleted_at = now(), deleted_by = p_actor
  FROM chat_channels ch
  WHERE x.org_id = p_org AND x.class_id = p_class AND x.sender_id = v_account AND x.deleted_at IS NULL
    AND ch.id = x.channel_id AND ch.org_id = x.org_id AND ch.kind = 'class';
  DELETE FROM chat_reads WHERE org_id = p_org AND class_id = p_class AND account_id = v_account;
  DELETE FROM chat_reports WHERE org_id = p_org AND class_id = p_class AND (reporter_id = v_account OR author_id = v_account);
  DELETE FROM chat_reactions WHERE org_id = p_org AND class_id = p_class AND account_id = v_account;
  DELETE FROM notifications WHERE org_id = p_org AND class_id = p_class AND account_id = v_account;

  DELETE FROM class_members WHERE id = p_member AND org_id = p_org AND class_id = p_class;
  GET DIAGNOSTICS v_n = ROW_COUNT;
  IF v_n <> 1 THEN
    RAISE EXCEPTION 'member delete: % memberships deleted', v_n;
  END IF;

  WITH gone AS (
    DELETE FROM files f
    WHERE f.id = ANY (v_files) AND f.org_id = p_org
      AND NOT EXISTS (SELECT 1 FROM absence_justifications x WHERE x.file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM lab_revision_files x WHERE x.file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM assignment_revision_files x WHERE x.file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM chat_messages x WHERE x.file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM orgs x WHERE x.logo_file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM orgs x WHERE x.banner_file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM courses x WHERE x.logo_file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM courses x WHERE x.banner_file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM classes x WHERE x.logo_file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM classes x WHERE x.banner_file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM accounts x WHERE x.photo_file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM roster_imports x WHERE x.file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM feedback x WHERE x.file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM course_files x WHERE x.file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM lab_files x WHERE x.file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM lab_exercises x WHERE x.file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM project_report_files x WHERE x.file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM phd_yearly_report_files x WHERE x.file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM presentation_resources x WHERE x.file_id = f.id)
    RETURNING f.object_key
  )
  SELECT coalesce(jsonb_agg(g.object_key ORDER BY g.object_key), '[]') INTO v_keys FROM gone g;
  v_counts := jsonb_set(v_counts, '{files}', to_jsonb(jsonb_array_length(v_keys)));

  INSERT INTO audit_log (id, org_id, actor_id, action, target_type, target_id, meta)
  VALUES (gen_random_uuid(), p_org, p_actor, 'class.member_deleted', 'class', p_class,
          jsonb_build_object('member', p_member, 'account', v_account, 'status', v_status, 'counts', v_counts));

  RETURN jsonb_build_object('counts', v_counts, 'account_id', v_account, 'status', v_status, 'object_keys', v_keys);
END
$$;
-- +goose StatementEnd

-- The student purge (00157's body plus the presentation steps).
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

-- +goose Down
-- 00153's and 00157's bodies, then the tables.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_unreferenced_org_files(p_before timestamptz, p_limit integer)
RETURNS TABLE (id uuid, org_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT f.id, f.org_id FROM files f
  WHERE f.org_id IS NOT NULL AND f.created_at < least(p_before, now())
    AND NOT EXISTS (SELECT 1 FROM orgs x WHERE x.logo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM orgs x WHERE x.banner_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM courses x WHERE x.logo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM courses x WHERE x.banner_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM classes x WHERE x.logo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM classes x WHERE x.banner_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM accounts x WHERE x.photo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM roster_imports x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM absence_justifications x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM feedback x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM course_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM lab_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM lab_exercises x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM lab_revision_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM assignment_revision_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM chat_messages x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM project_report_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM phd_yearly_report_files x WHERE x.file_id = f.id)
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
    OR EXISTS (SELECT 1 FROM orgs x WHERE x.banner_file_id = p_file)
    OR EXISTS (SELECT 1 FROM courses x WHERE x.logo_file_id = p_file)
    OR EXISTS (SELECT 1 FROM courses x WHERE x.banner_file_id = p_file)
    OR EXISTS (SELECT 1 FROM classes x WHERE x.logo_file_id = p_file)
    OR EXISTS (SELECT 1 FROM classes x WHERE x.banner_file_id = p_file)
    OR EXISTS (SELECT 1 FROM accounts x WHERE x.photo_file_id = p_file)
    OR EXISTS (SELECT 1 FROM roster_imports x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM absence_justifications x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM feedback x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM course_files x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM lab_files x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM lab_exercises x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM lab_revision_files x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM assignment_revision_files x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM chat_messages x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM project_report_files x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM phd_yearly_report_files x WHERE x.file_id = p_file) THEN
    RETURN NULL;
  END IF;
  DELETE FROM files WHERE id = p_file;
  RETURN v_key;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_member_delete_files(p_org uuid, p_class uuid, p_member uuid, p_account uuid)
RETURNS uuid[]
LANGUAGE sql STABLE SET search_path = pg_catalog, public, pg_temp AS $$
  WITH gone_msgs AS (
    SELECT x.id, x.file_id FROM chat_messages x JOIN chat_channels ch ON ch.id = x.channel_id AND ch.org_id = x.org_id
    WHERE x.org_id = p_org AND x.class_id = p_class AND x.file_id IS NOT NULL
      AND ((ch.kind = 'dm' AND ch.member_id = p_member) OR (ch.kind = 'class' AND x.sender_id = p_account))
  ), candidates AS (
    SELECT j.file_id AS id FROM absence_justifications j
    WHERE j.org_id = p_org AND j.class_id = p_class AND j.member_id = p_member AND j.file_id IS NOT NULL
    UNION
    SELECT rf.file_id FROM lab_revision_files rf
    JOIN lab_revisions r ON r.id = rf.revision_id AND r.org_id = rf.org_id
    JOIN lab_submissions s ON s.id = r.submission_id AND s.org_id = r.org_id
    WHERE s.org_id = p_org AND s.class_id = p_class AND s.member_id = p_member
    UNION
    SELECT af.file_id FROM assignment_revision_files af
    JOIN assignment_revisions r ON r.id = af.revision_id AND r.org_id = af.org_id
    JOIN assignment_submissions s ON s.id = r.submission_id AND s.org_id = r.org_id
    WHERE s.org_id = p_org AND s.class_id = p_class AND s.member_id = p_member
    UNION
    SELECT g.file_id FROM gone_msgs g
  )
  SELECT coalesce(array_agg(f.id ORDER BY f.id), '{}')
  FROM files f JOIN candidates c ON c.id = f.id
  WHERE f.org_id = p_org
    AND NOT EXISTS (SELECT 1 FROM absence_justifications x WHERE x.file_id = f.id AND x.member_id <> p_member)
    AND NOT EXISTS (SELECT 1 FROM lab_revision_files x
                    JOIN lab_revisions r ON r.id = x.revision_id AND r.org_id = x.org_id
                    JOIN lab_submissions s ON s.id = r.submission_id AND s.org_id = r.org_id
                    WHERE x.file_id = f.id AND s.member_id <> p_member)
    AND NOT EXISTS (SELECT 1 FROM assignment_revision_files x
                    JOIN assignment_revisions r ON r.id = x.revision_id AND r.org_id = x.org_id
                    JOIN assignment_submissions s ON s.id = r.submission_id AND s.org_id = r.org_id
                    WHERE x.file_id = f.id AND s.member_id <> p_member)
    AND NOT EXISTS (SELECT 1 FROM chat_messages x WHERE x.file_id = f.id AND x.id NOT IN (SELECT g.id FROM gone_msgs g))
    AND NOT EXISTS (SELECT 1 FROM orgs x WHERE x.logo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM orgs x WHERE x.banner_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM courses x WHERE x.logo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM courses x WHERE x.banner_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM classes x WHERE x.logo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM classes x WHERE x.banner_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM accounts x WHERE x.photo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM roster_imports x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM feedback x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM course_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM lab_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM lab_exercises x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM project_report_files x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM phd_yearly_report_files x WHERE x.file_id = f.id)
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_delete_class_member(p_org uuid, p_class uuid, p_member uuid, p_actor uuid)
RETURNS jsonb
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  v_account uuid;
  v_status  text;
  v_counts  jsonb;
  v_files   uuid[];
  v_keys    jsonb;
  v_n       bigint;
BEGIN
  PERFORM 1 FROM classes c WHERE c.id = p_class AND c.org_id = p_org AND c.owner_id = p_actor;
  IF NOT FOUND THEN
    RETURN jsonb_build_object('error', 'not_found');
  END IF;
  SELECT m.account_id, m.status INTO v_account, v_status FROM class_members m
  WHERE m.id = p_member AND m.org_id = p_org AND m.class_id = p_class
  FOR UPDATE;
  IF NOT FOUND THEN
    RETURN jsonb_build_object('error', 'not_found');
  END IF;

  v_counts := app_member_delete_counts(p_org, p_class, p_member, v_account);
  v_files := app_member_delete_files(p_org, p_class, p_member, v_account);

  UPDATE files f SET ref_count = greatest(f.ref_count - j.n, 0)
  FROM (SELECT x.file_id, count(*) AS n FROM absence_justifications x
        WHERE x.org_id = p_org AND x.class_id = p_class AND x.member_id = p_member AND x.file_id IS NOT NULL
        GROUP BY x.file_id) j
  WHERE f.id = j.file_id AND f.org_id = p_org;
  DELETE FROM absence_justifications WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  DELETE FROM attendance_records WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  DELETE FROM participation_marks WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  DELETE FROM attempts WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  DELETE FROM grade_overrides WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  DELETE FROM grades WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  DELETE FROM lab_submissions WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  DELETE FROM assignment_submissions WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  DELETE FROM assignment_feedback WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  UPDATE roster_entries SET claimed_by = NULL, updated_at = now()
  WHERE org_id = p_org AND class_id = p_class AND claimed_by = p_member;

  UPDATE chat_messages x SET body = '', file_id = NULL, deleted_at = now(), deleted_by = p_actor
  FROM chat_channels ch
  WHERE x.org_id = p_org AND x.class_id = p_class AND x.sender_id = v_account AND x.deleted_at IS NULL
    AND ch.id = x.channel_id AND ch.org_id = x.org_id AND ch.kind = 'class';
  DELETE FROM chat_reads WHERE org_id = p_org AND class_id = p_class AND account_id = v_account;
  DELETE FROM chat_reports WHERE org_id = p_org AND class_id = p_class AND (reporter_id = v_account OR author_id = v_account);
  DELETE FROM chat_reactions WHERE org_id = p_org AND class_id = p_class AND account_id = v_account;
  DELETE FROM notifications WHERE org_id = p_org AND class_id = p_class AND account_id = v_account;

  DELETE FROM class_members WHERE id = p_member AND org_id = p_org AND class_id = p_class;
  GET DIAGNOSTICS v_n = ROW_COUNT;
  IF v_n <> 1 THEN
    RAISE EXCEPTION 'member delete: % memberships deleted', v_n;
  END IF;

  WITH gone AS (
    DELETE FROM files f
    WHERE f.id = ANY (v_files) AND f.org_id = p_org
      AND NOT EXISTS (SELECT 1 FROM absence_justifications x WHERE x.file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM lab_revision_files x WHERE x.file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM assignment_revision_files x WHERE x.file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM chat_messages x WHERE x.file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM orgs x WHERE x.logo_file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM orgs x WHERE x.banner_file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM courses x WHERE x.logo_file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM courses x WHERE x.banner_file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM classes x WHERE x.logo_file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM classes x WHERE x.banner_file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM accounts x WHERE x.photo_file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM roster_imports x WHERE x.file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM feedback x WHERE x.file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM course_files x WHERE x.file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM lab_files x WHERE x.file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM lab_exercises x WHERE x.file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM project_report_files x WHERE x.file_id = f.id)
      AND NOT EXISTS (SELECT 1 FROM phd_yearly_report_files x WHERE x.file_id = f.id)
    RETURNING f.object_key
  )
  SELECT coalesce(jsonb_agg(g.object_key ORDER BY g.object_key), '[]') INTO v_keys FROM gone g;
  v_counts := jsonb_set(v_counts, '{files}', to_jsonb(jsonb_array_length(v_keys)));

  INSERT INTO audit_log (id, org_id, actor_id, action, target_type, target_id, meta)
  VALUES (gen_random_uuid(), p_org, p_actor, 'class.member_deleted', 'class', p_class,
          jsonb_build_object('member', p_member, 'account', v_account, 'status', v_status, 'counts', v_counts));

  RETURN jsonb_build_object('counts', v_counts, 'account_id', v_account, 'status', v_status, 'object_keys', v_keys);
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

DROP TABLE presentation_resources;
DROP TABLE presentation_marks;
DROP TABLE presentation_categories;
DROP TABLE presentation_assignees;
DROP TABLE presentations;
