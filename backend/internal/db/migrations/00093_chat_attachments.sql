-- Chat attachments (M8-T03a, M8 decision 7). A message may carry one file
-- (chat_messages.file_id, reserved by 00091): an org file of purpose
-- chat_attachment, uploaded by the sender, referenced by at most one message
-- (the unique index). The send takes the file's ref_count in its
-- transaction (the API); every way a message lets its file go releases it
-- here, by trigger: a tombstone clears file_id (own delete, the student's
-- deletion in app_purge_student), and a deleted message (a class purge's or
-- a DM's cascade) takes its reference with it. The unreferenced-file
-- sweeper (00062, last 00074) learns the new reference, so it never takes
-- an attached file and removes a released one after its grace.
-- Spec: docs/specs/chat.md ("Attachments (M8-T03a)"), docs/specs/files.md.
--
-- RLS: unchanged (chat_messages has the org policy; the trigger runs as
-- the writer: a request in the message's org, or a purge's definer, whose
-- role has the purge policies on files and chat_messages).
--
-- Additive: a foreign key and an index on a column that is always NULL
-- until this release, a grant, a trigger, new versions of two functions.
-- Older binaries never write file_id.
--
-- Rollout: an older binary's own delete (its tombstone leaves file_id) of
-- a message with a file fails the table's check (a tombstone has no file):
-- deploys must not run the old and new versions side by side.
--
-- Down refuses while any message holds a file: the older sweep functions
-- would delete attached files, and the older tombstone would fail the
-- check. Clear those messages' files first (a decision, not a rollback).

-- +goose Up
ALTER TABLE chat_messages ADD CONSTRAINT chat_messages_file_id_fkey FOREIGN KEY (file_id) REFERENCES files (id);
-- One message per file, and the sweeper's and the foreign key's look-ups.
CREATE UNIQUE INDEX chat_messages_file_key ON chat_messages (file_id) WHERE file_id IS NOT NULL;
GRANT INSERT (file_id) ON chat_messages TO kourassa_app;
GRANT UPDATE (file_id) ON chat_messages TO kourassa_app;

-- +goose StatementBegin
CREATE FUNCTION app_chat_release_file()
RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, public, pg_temp AS $$
BEGIN
  UPDATE files SET ref_count = ref_count - 1
  WHERE id = OLD.file_id AND org_id = OLD.org_id AND ref_count > 0;
  RETURN NULL;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER chat_messages_release_file AFTER UPDATE OF file_id ON chat_messages
  FOR EACH ROW WHEN (OLD.file_id IS NOT NULL AND OLD.file_id IS DISTINCT FROM NEW.file_id)
  EXECUTE FUNCTION app_chat_release_file();
CREATE TRIGGER chat_messages_release_file_on_delete AFTER DELETE ON chat_messages
  FOR EACH ROW WHEN (OLD.file_id IS NOT NULL)
  EXECUTE FUNCTION app_chat_release_file();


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
    OR EXISTS (SELECT 1 FROM chat_messages x WHERE x.file_id = p_file) THEN
    RETURN NULL;
  END IF;
  DELETE FROM files WHERE id = p_file;
  RETURN v_key;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM chat_messages WHERE file_id IS NOT NULL) THEN
    RAISE EXCEPTION '00093 down: chat messages hold files (the older sweep would delete them and the older tombstone fails the check)';
  END IF;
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
DROP TRIGGER chat_messages_release_file_on_delete ON chat_messages;
DROP TRIGGER chat_messages_release_file ON chat_messages;
DROP FUNCTION app_chat_release_file();
REVOKE UPDATE (file_id) ON chat_messages FROM kourassa_app;
REVOKE INSERT (file_id) ON chat_messages FROM kourassa_app;
DROP INDEX chat_messages_file_key;
ALTER TABLE chat_messages DROP CONSTRAINT chat_messages_file_id_fkey;
