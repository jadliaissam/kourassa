-- Merging duplicate student accounts (M10-T07a). Spec:
-- docs/specs/student-merge.md (decisions 1-7, "Server (T07a)").
--
-- The platform admin keeps one student account of an org and absorbs the
-- other: the absorbed account's memberships move to the kept one (every
-- record of a class references the membership, so they follow unedited),
-- the few rows that reference the account itself move or go, and the
-- absorbed account is deleted in the same transaction (the purge's account
-- steps, no "former" account).
--
-- Functions:
--   app_student_merge_preview(org, keep, absorb) -> jsonb   (definer, EXECUTE to kourassa_app)
--   app_merge_students(org, keep, absorb, actor) -> jsonb   (definer, EXECUTE to kourassa_app)
-- and three helpers both use, so the preview's numbers are the merge's
-- (invoker functions, no grant: they run inside the definers only):
--   app_member_holds_record(member, org) -> boolean: the purge's definition
--     of a request "holding a record" (00102).
--   app_student_merge_counts(org, absorb, members[], dropped[]) -> jsonb
--   app_student_merge_plan(org, keep, absorb) -> jsonb: the checks, the
--     classes that move, the requests dropped, the conflicts, the counts.
--
-- Additive: functions and owner-role policies only, no table change. The
-- policies (TO CURRENT_USER, never kourassa_app) keep the definers working
-- if the owner is ever a plain role under the forced RLS, as 00031 does for
-- the purge.

-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION app_member_holds_record(p_member uuid, p_org uuid)
RETURNS boolean
LANGUAGE sql STABLE SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT EXISTS (SELECT 1 FROM attendance_records x WHERE x.member_id = p_member AND x.org_id = p_org)
      OR EXISTS (SELECT 1 FROM participation_marks x WHERE x.member_id = p_member AND x.org_id = p_org)
      OR EXISTS (SELECT 1 FROM absence_justifications x WHERE x.member_id = p_member AND x.org_id = p_org)
      OR EXISTS (SELECT 1 FROM attempts x WHERE x.member_id = p_member AND x.org_id = p_org)
      OR EXISTS (SELECT 1 FROM grades x WHERE x.member_id = p_member AND x.org_id = p_org)
      OR EXISTS (SELECT 1 FROM grade_overrides x WHERE x.member_id = p_member AND x.org_id = p_org)
      OR EXISTS (SELECT 1 FROM lab_submissions x WHERE x.member_id = p_member AND x.org_id = p_org)
      OR EXISTS (SELECT 1 FROM assignment_submissions x WHERE x.member_id = p_member AND x.org_id = p_org)
      OR EXISTS (SELECT 1 FROM assignment_feedback x WHERE x.member_id = p_member AND x.org_id = p_org)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_member_holds_record(uuid, uuid) FROM PUBLIC;

-- What moves, per kind of the preview: the records of the memberships that
-- move, and the absorbed account's own messages, notifications and files
-- (its photo aside: released, not kept). The counts are those after
-- decision 2's drops: a dropped request's DM channel goes with its
-- messages, so those are not counted (p_dropped: the dropped members).
-- +goose StatementBegin
CREATE FUNCTION app_student_merge_counts(p_org uuid, p_absorb uuid, p_members uuid[], p_dropped uuid[])
RETURNS jsonb
LANGUAGE sql STABLE SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT jsonb_build_object(
    'memberships', coalesce(cardinality(p_members), 0),
    'attendance', (SELECT count(*) FROM attendance_records x WHERE x.org_id = p_org AND x.member_id = ANY (p_members)),
    'participation', (SELECT count(*) FROM participation_marks x WHERE x.org_id = p_org AND x.member_id = ANY (p_members)),
    'justifications', (SELECT count(*) FROM absence_justifications x WHERE x.org_id = p_org AND x.member_id = ANY (p_members)),
    'attempts', (SELECT count(*) FROM attempts x WHERE x.org_id = p_org AND x.member_id = ANY (p_members)),
    'grades', (SELECT count(*) FROM grades x WHERE x.org_id = p_org AND x.member_id = ANY (p_members))
            + (SELECT count(*) FROM grade_overrides x WHERE x.org_id = p_org AND x.member_id = ANY (p_members)),
    'submissions', (SELECT count(*) FROM assignment_submissions x WHERE x.org_id = p_org AND x.member_id = ANY (p_members)),
    'lab_answers', (SELECT count(*) FROM lab_submissions x WHERE x.org_id = p_org AND x.member_id = ANY (p_members)),
    'chat_messages', (SELECT count(*) FROM chat_messages x WHERE x.sender_id = p_absorb
                       AND NOT EXISTS (SELECT 1 FROM chat_channels ch WHERE ch.id = x.channel_id AND ch.kind = 'dm' AND ch.member_id = ANY (p_dropped))),
    'notifications', (SELECT count(*) FROM notifications x WHERE x.account_id = p_absorb),
    'files', (SELECT count(*) FROM files f WHERE f.owner_id = p_absorb
               AND f.id IS DISTINCT FROM (SELECT a.photo_file_id FROM accounts a WHERE a.id = p_absorb)))
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_student_merge_counts(uuid, uuid, uuid[], uuid[]) FROM PUBLIC;

-- The plan: {error} when decision 1 refuses, otherwise {classes, counts,
-- dropped_requests, conflicts}. A class where both accounts hold a row is
-- a conflict unless one row is a request (pending or rejected) holding no
-- record: that row is dropped (the absorbed one's when both are such).
-- +goose StatementBegin
CREATE FUNCTION app_student_merge_plan(p_org uuid, p_keep uuid, p_absorb uuid)
RETURNS jsonb
LANGUAGE plpgsql STABLE SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  v_keep_status   text;
  v_absorb_status text;
  v_conflicts     jsonb;
  v_dropped       jsonb;
  v_classes       jsonb;
  v_moving        uuid[];
BEGIN
  IF p_keep = p_absorb THEN
    RETURN jsonb_build_object('error', 'same_account');
  END IF;
  SELECT a.status INTO v_keep_status FROM accounts a
  WHERE a.id = p_keep AND a.org_id = p_org AND a.kind = 'student' AND a.email NOT LIKE 'former-%@deleted.invalid';
  IF NOT FOUND THEN
    RETURN jsonb_build_object('error', 'not_found');
  END IF;
  SELECT a.status INTO v_absorb_status FROM accounts a
  WHERE a.id = p_absorb AND a.org_id = p_org AND a.kind = 'student' AND a.email NOT LIKE 'former-%@deleted.invalid';
  IF NOT FOUND THEN
    RETURN jsonb_build_object('error', 'not_found');
  END IF;
  IF v_keep_status = 'pending_deletion' OR v_absorb_status = 'pending_deletion' THEN
    RETURN jsonb_build_object('error', 'pending_deletion');
  END IF;
  IF v_keep_status <> 'active' THEN
    RETURN jsonb_build_object('error', 'account_not_active');
  END IF;

  WITH pairs AS (
    SELECT am.class_id, c.title, km.id AS k_id, km.status AS k_status, am.id AS a_id, am.status AS a_status,
           (am.status IN ('pending', 'rejected') AND NOT app_member_holds_record(am.id, p_org)) AS a_drop,
           (km.status IN ('pending', 'rejected') AND NOT app_member_holds_record(km.id, p_org)) AS k_drop
    FROM class_members am
    JOIN class_members km ON km.class_id = am.class_id AND km.org_id = p_org AND km.account_id = p_keep
    JOIN classes c ON c.id = am.class_id AND c.org_id = p_org
    WHERE am.org_id = p_org AND am.account_id = p_absorb
  )
  SELECT
    coalesce(jsonb_agg(jsonb_build_object('class_id', p.class_id, 'title', p.title, 'keep_status', p.k_status, 'absorb_status', p.a_status)
                       ORDER BY p.title, p.class_id) FILTER (WHERE NOT p.a_drop AND NOT p.k_drop), '[]'),
    coalesce(jsonb_agg(jsonb_build_object('class_id', p.class_id, 'title', p.title,
                         'side', CASE WHEN p.a_drop THEN 'absorb' ELSE 'keep' END,
                         'member_id', CASE WHEN p.a_drop THEN p.a_id ELSE p.k_id END)
                       ORDER BY p.title, p.class_id) FILTER (WHERE p.a_drop OR p.k_drop), '[]')
  INTO v_conflicts, v_dropped
  FROM pairs p;

  -- The absorbed account's rows that move: all but its dropped requests.
  SELECT coalesce(jsonb_agg(jsonb_build_object('id', m.class_id, 'title', c.title, 'status', m.status, 'member_id', m.id) ORDER BY c.title, m.class_id), '[]'),
         coalesce(array_agg(m.id), '{}')
  INTO v_classes, v_moving
  FROM class_members m JOIN classes c ON c.id = m.class_id AND c.org_id = p_org
  WHERE m.org_id = p_org AND m.account_id = p_absorb
    AND NOT EXISTS (SELECT 1 FROM jsonb_array_elements(v_dropped) d WHERE (d->>'member_id')::uuid = m.id);

  RETURN jsonb_build_object('classes', v_classes, 'dropped_requests', v_dropped, 'conflicts', v_conflicts,
                            'counts', app_student_merge_counts(p_org, p_absorb, v_moving,
                              ARRAY(SELECT (d->>'member_id')::uuid FROM jsonb_array_elements(v_dropped) d)));
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_student_merge_plan(uuid, uuid, uuid) FROM PUBLIC;

-- The preview: reads only, no lock.
-- +goose StatementBegin
CREATE FUNCTION app_student_merge_preview(p_org uuid, p_keep uuid, p_absorb uuid)
RETURNS jsonb
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT app_student_merge_plan(p_org, p_keep, p_absorb)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_student_merge_preview(uuid, uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_student_merge_preview(uuid, uuid, uuid) TO kourassa_app;

-- The merge. Returns {error[, conflicts]} without writing anything, or
-- {counts, classes} (classes: [{id, status}], the moved memberships, for
-- the caller's membership.changed events in the same transaction).
-- +goose StatementBegin
CREATE FUNCTION app_merge_students(p_org uuid, p_keep uuid, p_absorb uuid, p_actor uuid)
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
  -- Both accounts, in id order (two merges at once never deadlock), then
  -- their memberships, so the plan holds. A join (its membership's foreign
  -- key) or a record written for a membership waits, then sees the merge.
  -- A transaction that takes these rows in the other order can deadlock
  -- with the merge instead: the absorbed student's deletion request (its
  -- session row, then the account; the account's deletion here cascades to
  -- that session), or a professor's decision on a request (the membership,
  -- then a notification needing the account's key). Postgres aborts one
  -- side (40P01); the Go handler retries the merge's whole transaction a
  -- few times, then answers 409 merge_busy.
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

  -- Decision 2: the requests that hold no record go (roster claim
  -- released; groups, note, extensions and DM channel cascade, as the purge).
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

  -- The counts are the plan's (the preview's): taken as after the drops.
  v_counts := v_plan->'counts';

  -- The one update every class record follows.
  UPDATE class_members SET account_id = p_keep, updated_at = now()
  WHERE org_id = p_org AND account_id = p_absorb;
  GET DIAGNOSTICS v_n = ROW_COUNT;
  IF v_n <> (v_counts->>'memberships')::bigint THEN
    RAISE EXCEPTION 'student merge: % memberships moved, % planned', v_n, v_counts->>'memberships';
  END IF;

  -- Decision 3, the account's own rows. The photo is released (the sweep
  -- removes it after its grace, as a replaced photo); then every file of
  -- the account changes owner (a file row cannot outlive its owner).
  SELECT a.photo_file_id INTO v_photo FROM accounts a WHERE a.id = p_absorb;
  IF v_photo IS NOT NULL THEN
    UPDATE accounts SET photo_file_id = NULL WHERE id = p_absorb;
    UPDATE files SET ref_count = greatest(ref_count - 1, 0) WHERE id = v_photo;
  END IF;
  UPDATE files SET owner_id = p_keep WHERE owner_id = p_absorb;

  -- Messages: a client id is the sender's idempotency key, unique per
  -- sender; one the kept account already used (never in practice: the web
  -- sends random ids) becomes the message's own id, so the move cannot fail.
  UPDATE chat_messages x SET client_id = x.id::text
  WHERE x.sender_id = p_absorb
    AND EXISTS (SELECT 1 FROM chat_messages k WHERE k.sender_id = p_keep AND k.client_id = x.client_id);
  UPDATE chat_messages SET sender_id = p_keep WHERE sender_id = p_absorb;
  UPDATE chat_messages SET deleted_by = p_keep WHERE deleted_by = p_absorb;
  -- A read mark or a report both accounts hold on one channel or message
  -- (only possible through a dropped request's class): the kept one stays.
  DELETE FROM chat_reads x WHERE x.account_id = p_absorb
    AND EXISTS (SELECT 1 FROM chat_reads k WHERE k.account_id = p_keep AND k.channel_id = x.channel_id);
  UPDATE chat_reads SET account_id = p_keep WHERE account_id = p_absorb;
  DELETE FROM chat_reports x WHERE x.reporter_id = p_absorb
    AND EXISTS (SELECT 1 FROM chat_reports k WHERE k.reporter_id = p_keep AND k.message_id = x.message_id);
  UPDATE chat_reports SET reporter_id = p_keep WHERE reporter_id = p_absorb;
  UPDATE notifications SET account_id = p_keep WHERE account_id = p_absorb;
  UPDATE absence_alerts SET account_id = p_keep WHERE account_id = p_absorb;
  UPDATE feedback SET account_id = p_keep WHERE account_id = p_absorb;

  -- Decision 4, the purge's account steps. Queued emails to the absorbed
  -- account's addresses go, except an address the kept account also uses
  -- (one student: often the same institutional address).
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
  -- Sessions, profile, codes, reviews, verifications, resets, preferences,
  -- feed and socket dedupe cascade. A column this merge does not move (a
  -- professor's) still holding the id fails here, and everything rolls back.
  DELETE FROM accounts WHERE id = p_absorb;

  -- Decision 7: ids and numbers only.
  INSERT INTO audit_log (id, org_id, actor_id, action, target_type, target_id, meta)
  VALUES (gen_random_uuid(), p_org, p_actor, 'student.merged', 'account', p_keep,
          jsonb_build_object('absorbed', p_absorb, 'counts', v_counts, 'dropped', cardinality(v_drop)));

  RETURN jsonb_build_object('counts', v_counts,
    'classes', (SELECT coalesce(jsonb_agg(jsonb_build_object('id', c->'id', 'status', c->'status')), '[]')
                FROM jsonb_array_elements(v_plan->'classes') c));
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_merge_students(uuid, uuid, uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_merge_students(uuid, uuid, uuid, uuid) TO kourassa_app;

-- The definers work as the table owner (FORCE RLS on these tables); like
-- purge_student (00031), these keep them working if the owner is ever a
-- plain role. They never apply to kourassa_app.
CREATE POLICY merge_students ON accounts TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY merge_students ON class_members TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY merge_students ON roster_entries TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY merge_students ON files TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY merge_students ON chat_messages TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY merge_students ON chat_reads TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY merge_students ON chat_reports TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY merge_students ON notifications TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY merge_students ON absence_alerts TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY merge_students ON feedback TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY merge_students ON impersonations TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY merge_students ON audit_log FOR INSERT TO CURRENT_USER WITH CHECK (true);
CREATE POLICY merge_students ON classes FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY merge_students ON student_profiles FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY merge_students ON institutional_email_codes FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY merge_students ON attendance_records FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY merge_students ON participation_marks FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY merge_students ON absence_justifications FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY merge_students ON attempts FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY merge_students ON grades FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY merge_students ON grade_overrides FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY merge_students ON lab_submissions FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY merge_students ON assignment_submissions FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY merge_students ON assignment_feedback FOR SELECT TO CURRENT_USER USING (true);

-- +goose Down
DROP POLICY merge_students ON assignment_feedback;
DROP POLICY merge_students ON assignment_submissions;
DROP POLICY merge_students ON lab_submissions;
DROP POLICY merge_students ON grade_overrides;
DROP POLICY merge_students ON grades;
DROP POLICY merge_students ON attempts;
DROP POLICY merge_students ON absence_justifications;
DROP POLICY merge_students ON participation_marks;
DROP POLICY merge_students ON attendance_records;
DROP POLICY merge_students ON institutional_email_codes;
DROP POLICY merge_students ON student_profiles;
DROP POLICY merge_students ON classes;
DROP POLICY merge_students ON audit_log;
DROP POLICY merge_students ON impersonations;
DROP POLICY merge_students ON feedback;
DROP POLICY merge_students ON absence_alerts;
DROP POLICY merge_students ON notifications;
DROP POLICY merge_students ON chat_reports;
DROP POLICY merge_students ON chat_reads;
DROP POLICY merge_students ON chat_messages;
DROP POLICY merge_students ON files;
DROP POLICY merge_students ON roster_entries;
DROP POLICY merge_students ON class_members;
DROP POLICY merge_students ON accounts;
DROP FUNCTION app_merge_students(uuid, uuid, uuid, uuid);
DROP FUNCTION app_student_merge_preview(uuid, uuid, uuid);
DROP FUNCTION app_student_merge_plan(uuid, uuid, uuid);
DROP FUNCTION app_student_merge_counts(uuid, uuid, uuid[], uuid[]);
DROP FUNCTION app_member_holds_record(uuid, uuid);
