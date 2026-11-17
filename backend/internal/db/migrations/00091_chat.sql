-- Class chat (M8-T01a). A class has one class channel (its owner and its
-- active students); a DM channel (kind 'dm', one per class member) is
-- reserved in the schema here and built by M8-T02. A channel is created by
-- the owner's chat settings (INSERT ... ON CONFLICT DO NOTHING). A message
-- is plain text written by an account into a channel; (sender_id,
-- client_id) makes a resend idempotent. Deleting a message keeps a
-- tombstone (deleted_at, deleted_by, the body emptied). classes
-- .chat_class_enabled is the owner's switch, off by default.
-- Spec: docs/specs/chat.md.
--
-- Ordering: a message's id is a UUIDv7 made by the server after it locks
-- its channel row (last_message_id), never below the channel's last id, so
-- within a channel ids grow in commit order and the keyset ?after= never
-- skips a message committed late.
--
-- RLS: the standard org policy; the owner and member filters are in the
-- routes' queries. A class purge takes the channels with the class and the
-- members (ON DELETE CASCADE), and the messages with their channel. A
-- student's deletion (app_purge_student deletes the account last) takes
-- their messages (sender_id ON DELETE CASCADE) until M8-T06 turns that into
-- a "former student" tombstone; deleted_by is set to NULL. file_id is
-- reserved for the attachments (M8-T03 adds its foreign key and grant).
--
-- Additive: a column with a default and two tables; older binaries never
-- read them.

-- +goose Up
ALTER TABLE classes ADD COLUMN chat_class_enabled boolean NOT NULL DEFAULT false;
GRANT UPDATE (chat_class_enabled) ON classes TO kourassa_app;

CREATE TABLE chat_channels (
  id              uuid PRIMARY KEY,
  org_id          uuid NOT NULL,
  class_id        uuid NOT NULL,
  kind            text NOT NULL CHECK (kind IN ('class', 'dm')),
  member_id       uuid,
  last_message_id uuid,
  created_at      timestamptz NOT NULL DEFAULT now(),
  CHECK ((kind = 'class') = (member_id IS NULL)),
  UNIQUE (id, class_id, org_id),
  FOREIGN KEY (class_id, org_id) REFERENCES classes (id, org_id) ON DELETE CASCADE,
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id) ON DELETE CASCADE
);
-- One class channel per class (and the class purge's cascade).
CREATE UNIQUE INDEX chat_channels_class_key ON chat_channels (class_id) WHERE kind = 'class';
-- One DM channel per member (and the member's cascade).
CREATE UNIQUE INDEX chat_channels_dm_key ON chat_channels (member_id) WHERE kind = 'dm';
-- The class purge's cascade over the DM channels.
CREATE INDEX chat_channels_class_idx ON chat_channels (class_id);
SELECT app_enable_org_rls('chat_channels');
GRANT SELECT ON chat_channels TO kourassa_app;
GRANT INSERT (id, org_id, class_id, kind, member_id) ON chat_channels TO kourassa_app;
-- The send's channel lock and its last id.
GRANT UPDATE (last_message_id) ON chat_channels TO kourassa_app;

CREATE TABLE chat_messages (
  id         uuid PRIMARY KEY,
  org_id     uuid NOT NULL,
  class_id   uuid NOT NULL,
  channel_id uuid NOT NULL,
  sender_id  uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  client_id  text NOT NULL CHECK (length(client_id) BETWEEN 1 AND 64),
  body       text NOT NULL CHECK (length(body) <= 2000),
  file_id    uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz,
  deleted_by uuid REFERENCES accounts (id) ON DELETE SET NULL,
  UNIQUE (sender_id, client_id),
  -- A live message has a text (or, from M8-T03, a file); a tombstone has
  -- neither.
  CHECK (CASE WHEN deleted_at IS NULL THEN body <> '' OR file_id IS NOT NULL ELSE body = '' AND file_id IS NULL END),
  FOREIGN KEY (channel_id, class_id, org_id) REFERENCES chat_channels (id, class_id, org_id) ON DELETE CASCADE
);
-- The keyset pages of a channel (and the channel's cascade).
CREATE INDEX chat_messages_channel_idx ON chat_messages (channel_id, id);
-- An account's deletion (deleted_by's SET NULL).
CREATE INDEX chat_messages_deleted_by_idx ON chat_messages (deleted_by) WHERE deleted_by IS NOT NULL;
SELECT app_enable_org_rls('chat_messages');
GRANT SELECT ON chat_messages TO kourassa_app;
GRANT INSERT (id, org_id, class_id, channel_id, sender_id, client_id, body) ON chat_messages TO kourassa_app;
-- The tombstone only.
GRANT UPDATE (body, deleted_at, deleted_by) ON chat_messages TO kourassa_app;

-- +goose Down
DROP TABLE chat_messages;
DROP TABLE chat_channels;
REVOKE UPDATE (chat_class_enabled) ON classes FROM kourassa_app;
ALTER TABLE classes DROP COLUMN chat_class_enabled;
