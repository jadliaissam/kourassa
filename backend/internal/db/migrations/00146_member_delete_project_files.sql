-- Member delete: also check project_report_files (00142) before deleting
-- files so app_delete_class_member never deletes a file still referenced by
-- a project report submission (TestMemberDeleteCoversEveryReference).

-- +goose Up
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
