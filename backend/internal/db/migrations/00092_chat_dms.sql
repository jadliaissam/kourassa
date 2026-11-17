-- Professor-student DMs (M8-T02a). classes.chat_dm_enabled is the owner's
-- second switch, off by default (M8 decision 2). A DM channel is a
-- chat_channels row of kind 'dm' (00091: one per class member, unique on
-- member_id), made on first use by the student or the class's owner. The
-- index serves the owner's list of a class's DMs that have a message,
-- newest last message first (keyset on last_message_id).
-- Spec: docs/specs/chat.md ("DMs (M8-T02a)").
--
-- RLS: unchanged (classes and chat_channels already have the org policy).
-- Data rights: unchanged (00091's app_purge_student already drops a
-- deleted student's DM channels with their messages).
--
-- Additive: a column with a default and an index; older binaries never
-- read them.

-- +goose Up
ALTER TABLE classes ADD COLUMN chat_dm_enabled boolean NOT NULL DEFAULT false;
GRANT UPDATE (chat_dm_enabled) ON classes TO kourassa_app;

CREATE INDEX chat_channels_dm_list_idx ON chat_channels (class_id, last_message_id DESC)
  WHERE kind = 'dm' AND last_message_id IS NOT NULL;

-- +goose Down
DROP INDEX chat_channels_dm_list_idx;
REVOKE UPDATE (chat_dm_enabled) ON classes FROM kourassa_app;
ALTER TABLE classes DROP COLUMN chat_dm_enabled;
