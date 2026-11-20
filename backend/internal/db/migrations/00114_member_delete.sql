-- Deleting a student from a class permanently (M10-T07c1). Spec:
-- docs/specs/class-members.md, "Deleting a student from a class
-- permanently (M10-T07c)", decisions 1-9.
--
-- The class's owner deletes one membership and every record hanging on it
-- (attendance, participation, justifications, attempts, grades and
-- overrides, lab and assignment submissions, feedback; the cascades take
-- extensions, progress, groups, the note, absence alerts, AI suggestions
-- and the DM channel). The account, its profile and its other classes stay.
-- Its other traces in the class go too: its messages in the class channel
-- become tombstones, its read marks, reports and notifications of the class
-- are deleted. Files referenced only by what goes are deleted with their
-- rows; the caller queues a files.delete_object job per returned key in
-- the same transaction (the class purge's pattern, 00061), so an object
-- leaves the bucket exactly when its row commits.
--
-- Functions:
--   app_member_delete_files(org, class, member, account) -> uuid[]
--   app_member_delete_counts(org, class, member, account) -> jsonb
--     invoker helpers, no grant (they run inside the definers only), so the
--     preview's numbers are the delete's.
--   app_member_deletion_preview(org, class, member, actor) -> jsonb  (definer)
--   app_delete_class_member(org, class, member, actor) -> jsonb (definer)
--
-- Additive: functions and owner-role policies only, no table change. The
-- policies (TO CURRENT_USER, never kourassa_app) keep the definers working
-- if the owner is ever a plain role under the forced RLS, as 00031 does for
-- the purge.

-- +goose Up

-- The files that go with the membership (decision 3): those referenced by
-- a record that is deleted (a justification, a lab or assignment revision's
-- file, an attachment of a DM message or of the student's message in the
-- class channel, which becomes a tombstone) and by nothing that stays. A
-- reference that stays is any other row of a table pointing at files.
-- +goose StatementBegin
CREATE FUNCTION app_member_delete_files(p_org uuid, p_class uuid, p_member uuid, p_account uuid)
RETURNS uuid[]
LANGUAGE sql STABLE SET search_path = pg_catalog, public, pg_temp AS $$
  WITH gone_msgs AS (
    -- The DM channel's messages (deleted) and the student's messages in the
    -- class channel (tombstoned): either way their file goes.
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
    -- Rows that stay: of another member, or of another table.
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
REVOKE ALL ON FUNCTION app_member_delete_files(uuid, uuid, uuid, uuid) FROM PUBLIC;

-- What goes, per kind, with the merge preview's names (00113): grades are
-- the grades and the overrides; submissions the assignment submissions;
-- lab_answers the lab submissions; chat_messages the DM channel's messages
-- (both sides) plus the student's live messages in the class channel (the
-- ones that become tombstones); files the file rows that go.
-- +goose StatementBegin
CREATE FUNCTION app_member_delete_counts(p_org uuid, p_class uuid, p_member uuid, p_account uuid)
RETURNS jsonb
LANGUAGE sql STABLE SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT jsonb_build_object(
    'attendance', (SELECT count(*) FROM attendance_records x WHERE x.org_id = p_org AND x.class_id = p_class AND x.member_id = p_member),
    'participation', (SELECT count(*) FROM participation_marks x WHERE x.org_id = p_org AND x.class_id = p_class AND x.member_id = p_member),
    'justifications', (SELECT count(*) FROM absence_justifications x WHERE x.org_id = p_org AND x.class_id = p_class AND x.member_id = p_member),
    'attempts', (SELECT count(*) FROM attempts x WHERE x.org_id = p_org AND x.class_id = p_class AND x.member_id = p_member),
    'grades', (SELECT count(*) FROM grades x WHERE x.org_id = p_org AND x.class_id = p_class AND x.member_id = p_member)
            + (SELECT count(*) FROM grade_overrides x WHERE x.org_id = p_org AND x.class_id = p_class AND x.member_id = p_member),
    'submissions', (SELECT count(*) FROM assignment_submissions x WHERE x.org_id = p_org AND x.class_id = p_class AND x.member_id = p_member),
    'lab_answers', (SELECT count(*) FROM lab_submissions x WHERE x.org_id = p_org AND x.class_id = p_class AND x.member_id = p_member),
    'chat_messages', (SELECT count(*) FROM chat_messages x JOIN chat_channels ch ON ch.id = x.channel_id AND ch.org_id = x.org_id
                      WHERE x.org_id = p_org AND x.class_id = p_class
                        AND ((ch.kind = 'dm' AND ch.member_id = p_member)
                          OR (ch.kind = 'class' AND x.sender_id = p_account AND x.deleted_at IS NULL))),
    'files', cardinality(app_member_delete_files(p_org, p_class, p_member, p_account)))
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_member_delete_counts(uuid, uuid, uuid, uuid) FROM PUBLIC;

-- The preview: reads only, no lock. {error: not_found} for a class that is
-- not p_actor's or a member not in the class and org, otherwise {counts}.
-- Like the delete, it checks the owner itself: it bypasses RLS, so no
-- caller can read another professor's member through it.
-- +goose StatementBegin
CREATE FUNCTION app_member_deletion_preview(p_org uuid, p_class uuid, p_member uuid, p_actor uuid)
RETURNS jsonb
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  v_account uuid;
BEGIN
  PERFORM 1 FROM classes c WHERE c.id = p_class AND c.org_id = p_org AND c.owner_id = p_actor;
  IF NOT FOUND THEN
    RETURN jsonb_build_object('error', 'not_found');
  END IF;
  SELECT m.account_id INTO v_account FROM class_members m
  WHERE m.id = p_member AND m.org_id = p_org AND m.class_id = p_class;
  IF NOT FOUND THEN
    RETURN jsonb_build_object('error', 'not_found');
  END IF;
  RETURN jsonb_build_object('counts', app_member_delete_counts(p_org, p_class, p_member, v_account));
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_member_deletion_preview(uuid, uuid, uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_member_deletion_preview(uuid, uuid, uuid, uuid) TO kourassa_app;

-- The delete (decision 7). The caller has locked the class (its own,
-- writable) and checked the confirmation and the re-authentication.
-- Returns {error: not_found} without writing anything, or {counts,
-- account_id, status, object_keys}: object_keys are the deleted files'
-- objects, for the caller's files.delete_object jobs in this transaction.
-- +goose StatementBegin
CREATE FUNCTION app_delete_class_member(p_org uuid, p_class uuid, p_member uuid, p_actor uuid)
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
  -- The class must be the actor's (the handler checked it under RLS; this
  -- definer bypasses RLS, so it checks again).
  PERFORM 1 FROM classes c WHERE c.id = p_class AND c.org_id = p_org AND c.owner_id = p_actor;
  IF NOT FOUND THEN
    RETURN jsonb_build_object('error', 'not_found');
  END IF;
  -- The membership, locked: a record written for it (its foreign key takes
  -- a key-share lock) waits, then fails on the deleted row; one written
  -- before is waited for and deleted with the rest. A transaction taking
  -- the member's rows in another order can deadlock with this one;
  -- Postgres aborts one side (40P01) and the handler retries the delete's
  -- whole transaction, then answers 409 member_busy.
  SELECT m.account_id, m.status INTO v_account, v_status FROM class_members m
  WHERE m.id = p_member AND m.org_id = p_org AND m.class_id = p_class
  FOR UPDATE;
  IF NOT FOUND THEN
    RETURN jsonb_build_object('error', 'not_found');
  END IF;

  -- The preview's numbers, read under the lock, before anything goes.
  v_counts := app_member_delete_counts(p_org, p_class, p_member, v_account);
  v_files := app_member_delete_files(p_org, p_class, p_member, v_account);

  -- Decision 1, children before parents (the foreign keys without a
  -- cascade). A justification's file took a reference when it was
  -- attached (M1-T21): give it back, so a file kept for another reference
  -- counts right.
  UPDATE files f SET ref_count = greatest(f.ref_count - j.n, 0)
  FROM (SELECT x.file_id, count(*) AS n FROM absence_justifications x
        WHERE x.org_id = p_org AND x.class_id = p_class AND x.member_id = p_member AND x.file_id IS NOT NULL
        GROUP BY x.file_id) j
  WHERE f.id = j.file_id AND f.org_id = p_org;
  DELETE FROM absence_justifications WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  DELETE FROM attendance_records WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  DELETE FROM participation_marks WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  -- Attempts take their questions, answers, essay and rubric grades and AI
  -- suggestions.
  DELETE FROM attempts WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  DELETE FROM grade_overrides WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  DELETE FROM grades WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  -- Submissions take their revisions, revision files and (labs) feedback.
  DELETE FROM lab_submissions WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  DELETE FROM assignment_submissions WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  DELETE FROM assignment_feedback WHERE org_id = p_org AND class_id = p_class AND member_id = p_member;
  -- The roster entry goes back to unclaimed (M1-T09's release).
  UPDATE roster_entries SET claimed_by = NULL, updated_at = now()
  WHERE org_id = p_org AND class_id = p_class AND claimed_by = p_member;

  -- Decision 2, the account's other traces in the class. Its messages in
  -- the class channel become tombstones (the body and the file go; the
  -- trigger of 00093 gives the file's reference back); deleted by the
  -- class's owner, so they read "supprimé par l'enseignant". A message
  -- already deleted keeps its tombstone as it is.
  UPDATE chat_messages x SET body = '', file_id = NULL, deleted_at = now(), deleted_by = p_actor
  FROM chat_channels ch
  WHERE x.org_id = p_org AND x.class_id = p_class AND x.sender_id = v_account AND x.deleted_at IS NULL
    AND ch.id = x.channel_id AND ch.org_id = x.org_id AND ch.kind = 'class';
  DELETE FROM chat_reads WHERE org_id = p_org AND class_id = p_class AND account_id = v_account;
  DELETE FROM chat_reports WHERE org_id = p_org AND class_id = p_class AND reporter_id = v_account;
  DELETE FROM notifications WHERE org_id = p_org AND class_id = p_class AND account_id = v_account;

  -- The membership: groups, note, extensions, progress, absence alerts, AI
  -- suggestions and the DM channel (its messages, reads and reports; the
  -- trigger releases their files) cascade.
  DELETE FROM class_members WHERE id = p_member AND org_id = p_org AND class_id = p_class;
  GET DIAGNOSTICS v_n = ROW_COUNT;
  IF v_n <> 1 THEN
    RAISE EXCEPTION 'member delete: % memberships deleted', v_n;
  END IF;

  -- Decision 3: the files nothing points to any more. Checked again here
  -- against every table referencing files, as the class purge does, so a
  -- reference added meanwhile keeps its file (the counts then say what
  -- really went).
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

  -- Decision 9: ids and numbers only, no name.
  INSERT INTO audit_log (id, org_id, actor_id, action, target_type, target_id, meta)
  VALUES (gen_random_uuid(), p_org, p_actor, 'class.member_deleted', 'class', p_class,
          jsonb_build_object('member', p_member, 'account', v_account, 'status', v_status, 'counts', v_counts));

  RETURN jsonb_build_object('counts', v_counts, 'account_id', v_account, 'status', v_status, 'object_keys', v_keys);
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_delete_class_member(uuid, uuid, uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_delete_class_member(uuid, uuid, uuid, uuid) TO kourassa_app;

-- The definers work as the table owner (FORCE RLS on these tables); like
-- purge_student (00031), these keep them working if the owner is ever a
-- plain role. They never apply to kourassa_app.
CREATE POLICY member_delete ON class_members TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON absence_justifications TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON attendance_records TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON participation_marks TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON attempts TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON attempt_questions TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON attempt_answers TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON answer_grades TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON ai_suggestions TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON grade_overrides TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON grades TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON lab_submissions TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON lab_revisions TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON lab_revision_files TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON lab_feedback TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON assignment_submissions TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON assignment_revisions TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON assignment_revision_files TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON assignment_feedback TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON roster_entries TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON chat_channels TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON chat_messages TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON chat_reads TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON chat_reports TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON notifications TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON member_groups TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON member_notes TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON item_progress TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON absence_alerts TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON assessment_extensions TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON assignment_extensions TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON lab_extensions TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON files TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY member_delete ON audit_log FOR INSERT TO CURRENT_USER WITH CHECK (true);
CREATE POLICY member_delete ON classes FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY member_delete ON accounts FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY member_delete ON orgs FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY member_delete ON roster_imports FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY member_delete ON feedback FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY member_delete ON course_files FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY member_delete ON lab_files FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY member_delete ON lab_exercises FOR SELECT TO CURRENT_USER USING (true);

-- +goose Down
DROP POLICY member_delete ON lab_exercises;
DROP POLICY member_delete ON lab_files;
DROP POLICY member_delete ON course_files;
DROP POLICY member_delete ON feedback;
DROP POLICY member_delete ON roster_imports;
DROP POLICY member_delete ON orgs;
DROP POLICY member_delete ON accounts;
DROP POLICY member_delete ON classes;
DROP POLICY member_delete ON audit_log;
DROP POLICY member_delete ON files;
DROP POLICY member_delete ON lab_extensions;
DROP POLICY member_delete ON assignment_extensions;
DROP POLICY member_delete ON assessment_extensions;
DROP POLICY member_delete ON absence_alerts;
DROP POLICY member_delete ON item_progress;
DROP POLICY member_delete ON member_notes;
DROP POLICY member_delete ON member_groups;
DROP POLICY member_delete ON notifications;
DROP POLICY member_delete ON chat_reports;
DROP POLICY member_delete ON chat_reads;
DROP POLICY member_delete ON chat_messages;
DROP POLICY member_delete ON chat_channels;
DROP POLICY member_delete ON roster_entries;
DROP POLICY member_delete ON assignment_feedback;
DROP POLICY member_delete ON assignment_revision_files;
DROP POLICY member_delete ON assignment_revisions;
DROP POLICY member_delete ON assignment_submissions;
DROP POLICY member_delete ON lab_feedback;
DROP POLICY member_delete ON lab_revision_files;
DROP POLICY member_delete ON lab_revisions;
DROP POLICY member_delete ON lab_submissions;
DROP POLICY member_delete ON grades;
DROP POLICY member_delete ON grade_overrides;
DROP POLICY member_delete ON ai_suggestions;
DROP POLICY member_delete ON answer_grades;
DROP POLICY member_delete ON attempt_answers;
DROP POLICY member_delete ON attempt_questions;
DROP POLICY member_delete ON attempts;
DROP POLICY member_delete ON participation_marks;
DROP POLICY member_delete ON attendance_records;
DROP POLICY member_delete ON absence_justifications;
DROP POLICY member_delete ON class_members;
DROP FUNCTION app_delete_class_member(uuid, uuid, uuid, uuid);
DROP FUNCTION app_member_deletion_preview(uuid, uuid, uuid, uuid);
DROP FUNCTION app_member_delete_counts(uuid, uuid, uuid, uuid);
DROP FUNCTION app_member_delete_files(uuid, uuid, uuid, uuid);
