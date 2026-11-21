-- Chat reactions, replies, pins and accepted answers (UX3-T01s). Spec:
-- docs/specs/chat.md ("Reactions, replies, pins, answers (UX3-T01s)").
--
--   * chat_messages.reply_to_id: the message a message answers, in the same
--     channel (the handler checks it; a channel's messages are only ever
--     deleted together, so the foreign key's SET NULL is the safety net).
--   * chat_reactions: one row per (message, account, emoji); toggled by the
--     account itself. The set of emoji is the handler's (a static list).
--   * chat_pins: a message the class's owner pinned in the class channel
--     (never in a DM); at most MaxPins per channel (the handler, under the
--     channel's lock).
--   * chat_answers: the reply the owner marked as the answer to a question
--     (a message), at most one per question (the primary key), a message
--     answering one question (unique); class channel only.
--
-- RLS: the standard org policy on each table; ownership (the class's owner
-- for pins and answers, the reactor for a reaction) and the audience are in
-- internal/chat's queries, as for the neighbouring chat tables.
--
-- Data rights:
--   * a message's tombstone (the sender's delete, the owner's moderation
--     delete, and app_purge_student's UPDATE) deletes its reactions, its pin
--     and every answer link it is part of, by the trigger below (an invoker
--     trigger: the request role has DELETE, the purge's definer role the
--     purge_student policies);
--   * a class purge and a DM's deletion take everything through the channel
--     (the cascade, then the messages');
--   * a deleted student's own reactions go with her account (account_id's
--     cascade); the reactions on her messages went with their tombstones.
--   * a class member's permanent deletion (00114, redefined below) deletes
--     her reactions in the class, on any message;
--   * a student merge (00113, redefined below) moves the absorbed account's
--     reactions to the kept account (a duplicate of the kept account's own
--     is dropped).
--
-- Additive: a nullable column, three tables, a trigger, new versions of two
-- functions (00114's and 00113's bodies plus one step each). Older binaries never
-- read or write them. Down drops them.

-- +goose Up
ALTER TABLE chat_messages ADD COLUMN reply_to_id uuid REFERENCES chat_messages (id) ON DELETE SET NULL CHECK (reply_to_id IS NULL OR reply_to_id <> id);
-- The foreign key's SET NULL (a channel's cascade) and the replies' look-up.
CREATE INDEX chat_messages_reply_idx ON chat_messages (reply_to_id) WHERE reply_to_id IS NOT NULL;
GRANT INSERT (reply_to_id) ON chat_messages TO kourassa_app;

CREATE TABLE chat_reactions (
  message_id uuid NOT NULL REFERENCES chat_messages (id) ON DELETE CASCADE,
  account_id uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  emoji      text NOT NULL CHECK (length(emoji) BETWEEN 1 AND 16),
  org_id     uuid NOT NULL,
  class_id   uuid NOT NULL,
  channel_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (message_id, account_id, emoji),
  FOREIGN KEY (channel_id, class_id, org_id) REFERENCES chat_channels (id, class_id, org_id) ON DELETE CASCADE
);
-- An account's deletion (the cascade), a channel's cascade, the class purge's census.
CREATE INDEX chat_reactions_account_idx ON chat_reactions (account_id);
CREATE INDEX chat_reactions_channel_idx ON chat_reactions (channel_id);
CREATE INDEX chat_reactions_class_idx ON chat_reactions (class_id);
SELECT app_enable_org_rls('chat_reactions');
GRANT SELECT, DELETE ON chat_reactions TO kourassa_app;
GRANT INSERT (message_id, account_id, emoji, org_id, class_id, channel_id) ON chat_reactions TO kourassa_app;

CREATE TABLE chat_pins (
  message_id uuid PRIMARY KEY REFERENCES chat_messages (id) ON DELETE CASCADE,
  org_id     uuid NOT NULL,
  class_id   uuid NOT NULL,
  channel_id uuid NOT NULL,
  pinned_by  uuid REFERENCES accounts (id) ON DELETE SET NULL,
  pinned_at  timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (channel_id, class_id, org_id) REFERENCES chat_channels (id, class_id, org_id) ON DELETE CASCADE
);
-- The channel's pins, newest first (and the channel's cascade).
CREATE INDEX chat_pins_channel_idx ON chat_pins (channel_id, pinned_at DESC);
CREATE INDEX chat_pins_class_idx ON chat_pins (class_id);
CREATE INDEX chat_pins_by_idx ON chat_pins (pinned_by) WHERE pinned_by IS NOT NULL;
SELECT app_enable_org_rls('chat_pins');
GRANT SELECT, DELETE ON chat_pins TO kourassa_app;
GRANT INSERT (message_id, org_id, class_id, channel_id, pinned_by, pinned_at) ON chat_pins TO kourassa_app;

CREATE TABLE chat_answers (
  question_id uuid PRIMARY KEY REFERENCES chat_messages (id) ON DELETE CASCADE,
  message_id  uuid NOT NULL UNIQUE REFERENCES chat_messages (id) ON DELETE CASCADE,
  org_id      uuid NOT NULL,
  class_id    uuid NOT NULL,
  channel_id  uuid NOT NULL,
  marked_by   uuid REFERENCES accounts (id) ON DELETE SET NULL,
  marked_at   timestamptz NOT NULL DEFAULT now(),
  CHECK (question_id <> message_id),
  FOREIGN KEY (channel_id, class_id, org_id) REFERENCES chat_channels (id, class_id, org_id) ON DELETE CASCADE
);
CREATE INDEX chat_answers_channel_idx ON chat_answers (channel_id);
CREATE INDEX chat_answers_class_idx ON chat_answers (class_id);
CREATE INDEX chat_answers_by_idx ON chat_answers (marked_by) WHERE marked_by IS NOT NULL;
SELECT app_enable_org_rls('chat_answers');
GRANT SELECT, DELETE ON chat_answers TO kourassa_app;
GRANT INSERT (question_id, message_id, org_id, class_id, channel_id, marked_by, marked_at) ON chat_answers TO kourassa_app;

-- The purge's definer (app_purge_student, the table owner under the forced
-- RLS) reaches the tables through the tombstone trigger.
CREATE POLICY purge_student ON chat_reactions TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_student ON chat_pins TO CURRENT_USER USING (true) WITH CHECK (true);
CREATE POLICY purge_student ON chat_answers TO CURRENT_USER USING (true) WITH CHECK (true);

-- A message that becomes a tombstone loses its reactions, its pin and its
-- answer links (as the question, or as the answer).
-- +goose StatementBegin
CREATE FUNCTION app_chat_clear_extras()
RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, public, pg_temp AS $$
BEGIN
  DELETE FROM chat_reactions WHERE message_id = OLD.id;
  DELETE FROM chat_pins WHERE message_id = OLD.id;
  DELETE FROM chat_answers WHERE question_id = OLD.id OR message_id = OLD.id;
  RETURN NULL;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER chat_messages_clear_extras AFTER UPDATE OF deleted_at ON chat_messages
  FOR EACH ROW WHEN (OLD.deleted_at IS NULL AND NEW.deleted_at IS NOT NULL)
  EXECUTE FUNCTION app_chat_clear_extras();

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
DROP TRIGGER chat_messages_clear_extras ON chat_messages;
DROP FUNCTION app_chat_clear_extras();
DROP TABLE chat_answers;
DROP TABLE chat_pins;
DROP TABLE chat_reactions;
REVOKE INSERT (reply_to_id) ON chat_messages FROM kourassa_app;
DROP INDEX chat_messages_reply_idx;
ALTER TABLE chat_messages DROP COLUMN reply_to_id;
