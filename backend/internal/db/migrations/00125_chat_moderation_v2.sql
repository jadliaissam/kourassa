-- Moderation v2 (UX3-T04s). Spec: docs/specs/chat.md ("Moderation v2
-- (UX3-T04s)").
--
--   * class_members.chat_muted_until: the end of a mute. A member is muted
--     while chat_muted_at is set and chat_muted_until is NULL (no end) or in
--     the future. Expiry is a comparison at every check; nothing sweeps it.
--   * chat_reports.kind: the reason enum (disrespectful, spam, cheating,
--     personal_data, other); NULL on the reports made before, read as
--     "other". The existing "reason" column stays the free details.
--   * chat_reports.author_id: the sender of the reported message, copied at
--     report time so the author's history, stats and the recent decisions
--     read by index (backfilled below). ON DELETE SET NULL.
--   * chat_reports.decision / warned / mute_until: what the owner decided
--     (delete, mute, warn, dismiss), whether the author was also warned by
--     DM, and the end of the mute decided. handled_at / handled_by (00094)
--     say when and who; a handled report with no decision (the old "handled"
--     button) reads as dismiss.
--
-- Data rights (the T01s pattern):
--   * a class purge takes the reports (the class's cascade);
--   * a deleted student (app_purge_student, redefined below): the details the
--     reporters wrote about her are cleared and author_id goes NULL with her
--     account (the reports stay on the tombstones, unlinked, as reports
--     others made always did);
--   * member delete (app_delete_class_member, redefined below) deletes the
--     reports about her messages in the class;
--   * merge (app_merge_students, redefined below) moves author_id to the kept
--     account;
--   * the warning DM lives in her DM channel and goes with it;
--   * chat_muted_until is on the membership row and goes with it.
-- Not exported to the student (the owner's moderation records, as reports
-- and mute never were).
--
-- Indexes (each with its query in the spec):
--   chat_reports_author_idx   (author_id, class_id, id DESC): the author's
--       history, her stats, and the author_id foreign key's cascade.
--   chat_reports_decided_idx  (class_id, handled_at DESC, id DESC) WHERE
--       handled_at IS NOT NULL: the recent decisions' keyset.
--   chat_reports_open_idx     (class_id, id DESC) INCLUDE (org_id) WHERE
--       handled_at IS NULL: the open list's keyset and the open count
--       (index-only: the row-level-security filter on org_id is answered from
--       the index).
--   chat_reports_handled_idx  (class_id, id DESC) INCLUDE (org_id) WHERE
--       handled_at IS NOT NULL: the handled list's keyset and the handled
--       count (index-only).
--       (00094's chat_reports_class_idx on the expression handled_at IS NULL
--       is never chosen: the planner rewrites the comparison it is matched
--       against; it stays for the class's cascade.)
--   chat_messages_author_idx  (sender_id, channel_id, created_at) INCLUDE
--       (org_id): the author's message count in the semester, index-only (the
--       row-level-security filter on org_id is answered from the index).
--
-- Additive: nullable columns, a column with a default, indexes, new
-- versions of three functions (00123's and 00119's bodies plus one step each). The
-- indexes are CREATE INDEX IF NOT EXISTS: on a large live table create them
-- first with CONCURRENTLY (same names) and this does nothing.

-- +goose Up
ALTER TABLE class_members ADD COLUMN chat_muted_until timestamptz CHECK (chat_muted_until IS NULL OR chat_muted_at IS NOT NULL);
GRANT UPDATE (chat_muted_until) ON class_members TO kourassa_app;

ALTER TABLE chat_reports
  ADD COLUMN kind text CHECK (kind IS NULL OR kind IN ('disrespectful', 'spam', 'cheating', 'personal_data', 'other')),
  ADD COLUMN author_id uuid REFERENCES accounts (id) ON DELETE SET NULL,
  ADD COLUMN decision text CHECK (decision IS NULL OR decision IN ('delete', 'mute', 'warn', 'dismiss')),
  ADD COLUMN warned boolean NOT NULL DEFAULT false,
  ADD COLUMN mute_until timestamptz,
  ADD CONSTRAINT chat_reports_decision_handled CHECK (decision IS NULL OR handled_at IS NOT NULL),
  ADD CONSTRAINT chat_reports_mute_until_mute CHECK (mute_until IS NULL OR decision = 'mute');
GRANT INSERT (kind, author_id) ON chat_reports TO kourassa_app;
GRANT UPDATE (decision, warned, mute_until) ON chat_reports TO kourassa_app;

-- The owner's policy on the table is for the request role only; the
-- migration role reaches the rows through the data-rights policies (00113,
-- 00114, 00091).
UPDATE chat_reports r SET author_id = m.sender_id FROM chat_messages m WHERE m.id = r.message_id AND m.sender_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS chat_reports_author_idx ON chat_reports (author_id, class_id, id DESC) WHERE author_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS chat_reports_decided_idx ON chat_reports (class_id, handled_at DESC, id DESC) WHERE handled_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS chat_reports_open_idx ON chat_reports (class_id, id DESC) INCLUDE (org_id) WHERE handled_at IS NULL;
CREATE INDEX IF NOT EXISTS chat_reports_handled_idx ON chat_reports (class_id, id DESC) INCLUDE (org_id) WHERE handled_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS chat_messages_author_idx ON chat_messages (sender_id, channel_id, created_at) INCLUDE (org_id) WHERE sender_id IS NOT NULL;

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
  -- Reports about her messages (UX3-T04s: their author, kind and decision are her data).
  DELETE FROM chat_reports WHERE org_id = p_org AND class_id = p_class AND (reporter_id = v_account OR author_id = v_account);
  -- Her reactions in the class (UX3-T01s): on her own and on others' messages.
  DELETE FROM chat_reactions WHERE org_id = p_org AND class_id = p_class AND account_id = v_account;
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
  -- The reports about the absorbed account's messages (UX3-T04s) now name the kept account.
  UPDATE chat_reports SET author_id = p_keep WHERE author_id = p_absorb;
  -- Reactions (UX3-T01s): the kept account's own on the same message and emoji stay.
  DELETE FROM chat_reactions x WHERE x.account_id = p_absorb
    AND EXISTS (SELECT 1 FROM chat_reactions k WHERE k.account_id = p_keep AND k.message_id = x.message_id AND k.emoji = x.emoji);
  UPDATE chat_reactions SET account_id = p_keep WHERE account_id = p_absorb;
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
  -- Reports about her messages (UX3-T04s): what the reporters wrote about her
  -- goes; the row stays, unlinked by the account's deletion (author_id SET NULL).
  UPDATE chat_reports SET reason = NULL WHERE author_id = p_account AND org_id = v_org;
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

-- +goose Down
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
  -- Her reactions in the class (UX3-T01s): on her own and on others' messages.
  DELETE FROM chat_reactions WHERE org_id = p_org AND class_id = p_class AND account_id = v_account;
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
  -- Reactions (UX3-T01s): the kept account's own on the same message and emoji stay.
  DELETE FROM chat_reactions x WHERE x.account_id = p_absorb
    AND EXISTS (SELECT 1 FROM chat_reactions k WHERE k.account_id = p_keep AND k.message_id = x.message_id AND k.emoji = x.emoji);
  UPDATE chat_reactions SET account_id = p_keep WHERE account_id = p_absorb;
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
DROP INDEX IF EXISTS chat_messages_author_idx;
DROP INDEX IF EXISTS chat_reports_handled_idx;
DROP INDEX IF EXISTS chat_reports_open_idx;
DROP INDEX IF EXISTS chat_reports_decided_idx;
DROP INDEX IF EXISTS chat_reports_author_idx;
REVOKE UPDATE (decision, warned, mute_until) ON chat_reports FROM kourassa_app;
REVOKE INSERT (kind, author_id) ON chat_reports FROM kourassa_app;
ALTER TABLE chat_reports DROP CONSTRAINT chat_reports_mute_until_mute, DROP CONSTRAINT chat_reports_decision_handled,
  DROP COLUMN mute_until, DROP COLUMN warned, DROP COLUMN decision, DROP COLUMN author_id, DROP COLUMN kind;
REVOKE UPDATE (chat_muted_until) ON class_members FROM kourassa_app;
ALTER TABLE class_members DROP COLUMN chat_muted_until;
