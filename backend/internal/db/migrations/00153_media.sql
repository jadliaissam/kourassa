-- Logos and banners for orgs, courses and classes (MD-T01s).
-- Plan: docs/plans/MEDIA.md; spec: docs/specs/files.md "Logos and banners".
--
-- Five new image slots beside orgs.logo_file_id: orgs.banner_file_id,
-- courses.logo_file_id, courses.banner_file_id, classes.logo_file_id,
-- classes.banner_file_id. Each is a nullable foreign key to files (added
-- NOT VALID, then validated) with a partial index (the cleanup's look-ups).
--
-- Additive: new columns, constraints, indexes, column grants, one new
-- definer (app_member_class_media), and new bodies for
-- app_unreferenced_org_files, app_delete_unreferenced_file, app_member_delete_files
-- and app_delete_class_member (the five
-- references), app_unconfirmed_course_files (course media uploads never
-- set), app_class_by_join_code and app_invite_by_token (the media ids, as
-- trailing columns: a caller naming the old columns still works). Also, a
-- plan fix of DR-T01s: student_data_requests_org_idx is recreated partial.

-- +goose Up
ALTER TABLE orgs ADD COLUMN banner_file_id uuid;
ALTER TABLE courses ADD COLUMN logo_file_id uuid, ADD COLUMN banner_file_id uuid;
ALTER TABLE classes ADD COLUMN logo_file_id uuid, ADD COLUMN banner_file_id uuid;

ALTER TABLE orgs ADD CONSTRAINT orgs_banner_file_id_fkey FOREIGN KEY (banner_file_id) REFERENCES files (id) NOT VALID;
ALTER TABLE courses ADD CONSTRAINT courses_logo_file_id_fkey FOREIGN KEY (logo_file_id) REFERENCES files (id) NOT VALID;
ALTER TABLE courses ADD CONSTRAINT courses_banner_file_id_fkey FOREIGN KEY (banner_file_id) REFERENCES files (id) NOT VALID;
ALTER TABLE classes ADD CONSTRAINT classes_logo_file_id_fkey FOREIGN KEY (logo_file_id) REFERENCES files (id) NOT VALID;
ALTER TABLE classes ADD CONSTRAINT classes_banner_file_id_fkey FOREIGN KEY (banner_file_id) REFERENCES files (id) NOT VALID;
ALTER TABLE orgs VALIDATE CONSTRAINT orgs_banner_file_id_fkey;
ALTER TABLE courses VALIDATE CONSTRAINT courses_logo_file_id_fkey;
ALTER TABLE courses VALIDATE CONSTRAINT courses_banner_file_id_fkey;
ALTER TABLE classes VALIDATE CONSTRAINT classes_logo_file_id_fkey;
ALTER TABLE classes VALIDATE CONSTRAINT classes_banner_file_id_fkey;

CREATE INDEX orgs_banner_file_idx ON orgs (banner_file_id) WHERE banner_file_id IS NOT NULL;
CREATE INDEX courses_logo_file_idx ON courses (logo_file_id) WHERE logo_file_id IS NOT NULL;
CREATE INDEX courses_banner_file_idx ON courses (banner_file_id) WHERE banner_file_id IS NOT NULL;
CREATE INDEX classes_logo_file_idx ON classes (logo_file_id) WHERE logo_file_id IS NOT NULL;
CREATE INDEX classes_banner_file_idx ON classes (banner_file_id) WHERE banner_file_id IS NOT NULL;

-- orgs already has a table-wide UPDATE grant (00002).
GRANT UPDATE (logo_file_id, banner_file_id) ON courses TO kourassa_app;
GRANT UPDATE (logo_file_id, banner_file_id) ON classes TO kourassa_app;
-- A logo's or banner's row moves from its upload key to the checked copy the
-- server wrote at the file's own key (files.AdoptMedia). kourassa_app has no
-- UPDATE on object_key: this definer moves only a media file of the caller's
-- scope (the active org's, or the professor's own) from exactly
-- '<own key>.upload' to '<own key>', and returns the upload key (NULL when
-- there is nothing to move).
-- +goose StatementBegin
CREATE FUNCTION app_adopt_media_file(p_file uuid)
RETURNS text
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  v_from text;
  v_to   text;
BEGIN
  SELECT f.object_key,
         CASE WHEN f.org_id IS NOT NULL THEN 'orgs/' || f.org_id || '/' || f.id ELSE 'professors/' || f.owner_id || '/' || f.id END
  INTO v_from, v_to FROM files f
  WHERE f.id = p_file
    AND f.purpose IN ('org_logo', 'org_banner', 'course_logo', 'course_banner', 'class_logo', 'class_banner')
    AND ((f.org_id IS NOT NULL AND f.org_id = app_org_id()) OR (f.org_id IS NULL AND f.owner_id = app_account_id()))
  FOR UPDATE;
  IF NOT FOUND OR v_from <> v_to || '.upload' THEN
    RETURN NULL;
  END IF;
  UPDATE files SET object_key = v_to WHERE id = p_file;
  RETURN v_from;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_adopt_media_file(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_adopt_media_file(uuid) TO kourassa_app;

-- DR-T01s plan fix (not media): the org's all-states request list keeps its
-- index, now partial on a predicate only that query names (created_at <
-- 'infinity', always true), so the one-state list can never take it and
-- filter the org's other requests; it has (org_id, state, created_at, id).
DROP INDEX student_data_requests_org_idx;
CREATE INDEX student_data_requests_org_idx ON student_data_requests (org_id, created_at DESC, id DESC)
  WHERE created_at < 'infinity'::timestamptz;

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

-- A course logo or banner upload signed and never set on a course goes like
-- a course file never confirmed (courses.clean_orphan_files).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_unconfirmed_course_files(p_before timestamptz, p_limit integer)
RETURNS TABLE (owner_id uuid, file_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT f.owner_id, f.id FROM files f
  WHERE f.org_id IS NULL AND f.purpose IN ('course_file', 'course_logo', 'course_banner') AND f.created_at < p_before
    AND NOT EXISTS (SELECT 1 FROM course_files cf WHERE cf.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM courses x WHERE x.logo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM courses x WHERE x.banner_file_id = f.id)
  ORDER BY f.created_at
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd

-- The course media of the account's pending or active classes in p_org
-- (courses are owner-RLS: a student reads them only through this). Rows
-- only for a course with a logo or a banner; ids only, no other column.
-- The syllabus_lookup policy (00034) lets the owner read courses.
-- +goose StatementBegin
CREATE FUNCTION app_member_class_media(p_org uuid, p_account uuid)
RETURNS TABLE (class_id uuid, course_owner_id uuid, course_logo_file_id uuid, course_banner_file_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT c.id, co.owner_id, co.logo_file_id, co.banner_file_id
  FROM class_members m
  JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id
  JOIN courses co ON co.id = c.course_id
  WHERE m.org_id = p_org AND m.account_id = p_account AND m.status IN ('pending', 'active')
    AND (co.logo_file_id IS NOT NULL OR co.banner_file_id IS NOT NULL)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_member_class_media(uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_member_class_media(uuid, uuid) TO kourassa_app;

-- The join and signup pages: the org's logo and the banners of the class,
-- its course and its org (the API picks class -> course -> org).
DROP FUNCTION app_class_by_join_code(text);
-- +goose StatementBegin
CREATE FUNCTION app_class_by_join_code(p_code text)
RETURNS TABLE (class_id uuid, org_id uuid, class_title text, org_name text, professor_name text,
               org_logo_file_id uuid, org_banner_file_id uuid, class_banner_file_id uuid,
               course_owner_id uuid, course_banner_file_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT c.id, c.org_id, c.title, o.name, a.display_name,
         o.logo_file_id, o.banner_file_id, c.banner_file_id, co.owner_id, co.banner_file_id
  FROM classes c
  JOIN orgs o ON o.id = c.org_id
  JOIN accounts a ON a.id = c.owner_id
  JOIN courses co ON co.id = c.course_id
  WHERE c.join_code = upper(p_code) AND c.join_enabled AND c.archived_at IS NULL AND o.archived_at IS NULL
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_class_by_join_code(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_class_by_join_code(text) TO kourassa_app;

-- The invite page: the org's logo and banner.
DROP FUNCTION app_invite_by_token(bytea);
-- +goose StatementBegin
CREATE FUNCTION app_invite_by_token(p_hash bytea)
RETURNS TABLE (id uuid, org_id uuid, email text, locale text, expires_at timestamptz,
               accepted_at timestamptz, revoked_at timestamptz, org_name text, org_archived boolean,
               org_logo_file_id uuid, org_banner_file_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT i.id, i.org_id, i.email, i.locale, i.expires_at, i.accepted_at, i.revoked_at,
         o.name, o.archived_at IS NOT NULL, o.logo_file_id, o.banner_file_id
  FROM invites i JOIN orgs o ON o.id = i.org_id
  WHERE i.token_hash = p_hash
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_invite_by_token(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_invite_by_token(bytea) TO kourassa_app;

-- The class member delete (M10-T07c1) checks every file reference too.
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


-- +goose Down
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


DROP FUNCTION app_invite_by_token(bytea);
-- +goose StatementBegin
CREATE FUNCTION app_invite_by_token(p_hash bytea)
RETURNS TABLE (id uuid, org_id uuid, email text, locale text, expires_at timestamptz,
               accepted_at timestamptz, revoked_at timestamptz, org_name text, org_archived boolean)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT i.id, i.org_id, i.email, i.locale, i.expires_at, i.accepted_at, i.revoked_at,
         o.name, o.archived_at IS NOT NULL
  FROM invites i JOIN orgs o ON o.id = i.org_id
  WHERE i.token_hash = p_hash
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_invite_by_token(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_invite_by_token(bytea) TO kourassa_app;

DROP FUNCTION app_class_by_join_code(text);
-- +goose StatementBegin
CREATE FUNCTION app_class_by_join_code(p_code text)
RETURNS TABLE (class_id uuid, org_id uuid, class_title text, org_name text, professor_name text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT c.id, c.org_id, c.title, o.name, a.display_name
  FROM classes c
  JOIN orgs o ON o.id = c.org_id
  JOIN accounts a ON a.id = c.owner_id
  WHERE c.join_code = upper(p_code) AND c.join_enabled AND c.archived_at IS NULL AND o.archived_at IS NULL
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_class_by_join_code(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_class_by_join_code(text) TO kourassa_app;

DROP FUNCTION app_member_class_media(uuid, uuid);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_unconfirmed_course_files(p_before timestamptz, p_limit integer)
RETURNS TABLE (owner_id uuid, file_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT f.owner_id, f.id FROM files f
  WHERE f.org_id IS NULL AND f.purpose = 'course_file' AND f.created_at < p_before
    AND NOT EXISTS (SELECT 1 FROM course_files cf WHERE cf.file_id = f.id)
  ORDER BY f.created_at
  LIMIT least(greatest(p_limit, 0), 1000)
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

DROP INDEX student_data_requests_org_idx;
CREATE INDEX student_data_requests_org_idx ON student_data_requests (org_id, created_at DESC, id DESC);
DROP FUNCTION app_adopt_media_file(uuid);
REVOKE UPDATE (logo_file_id, banner_file_id) ON classes FROM kourassa_app;
REVOKE UPDATE (logo_file_id, banner_file_id) ON courses FROM kourassa_app;
DROP INDEX classes_banner_file_idx;
DROP INDEX classes_logo_file_idx;
DROP INDEX courses_banner_file_idx;
DROP INDEX courses_logo_file_idx;
DROP INDEX orgs_banner_file_idx;
ALTER TABLE classes DROP COLUMN banner_file_id, DROP COLUMN logo_file_id;
ALTER TABLE courses DROP COLUMN banner_file_id, DROP COLUMN logo_file_id;
ALTER TABLE orgs DROP COLUMN banner_file_id;
