-- Chat read marks (M8-T05a, M8 decision 9). One row per channel and
-- reader: the largest message id the reader has seen (last_read_id),
-- advanced by PUT /app/chat/channels/{id}/read, never moved back. The
-- unread counts (others' live messages above it) are computed from it on
-- read; nothing else about unread, typing or presence is stored.
-- Spec: docs/specs/chat.md ("Unread, typing, presence (M8-T05a)").
--
-- RLS: the standard org policy; the reader and channel filters are in
-- internal/chat's queries. class_id is the channel's (the composite key to
-- chat_channels keeps the row in its channel's class and org, and the class
-- purge's census finds it).
--
-- last_read_id has no foreign key: it is a cursor in the channel's ids
-- (the API checks it is a message of the channel when it is set), and
-- messages are never deleted alone (tombstones keep their row; whole
-- channels go, and their reads with them).
--
-- Data rights, by cascade only (app_purge_class and app_purge_student are
-- unchanged; referential actions are not subject to row security):
--   * a class purge takes the reads with its channels;
--   * a deleted student's reads go with her account (account_id), and the
--     reads of her DM channel (the professor's too) with the channel.
--
-- Additive: a new table; older binaries never read it.

-- +goose Up
CREATE TABLE chat_reads (
  channel_id   uuid NOT NULL,
  account_id   uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  org_id       uuid NOT NULL,
  class_id     uuid NOT NULL,
  last_read_id uuid NOT NULL,
  updated_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (channel_id, account_id),
  FOREIGN KEY (channel_id, class_id, org_id) REFERENCES chat_channels (id, class_id, org_id) ON DELETE CASCADE
);
-- An account's deletion (the cascade).
CREATE INDEX chat_reads_account_idx ON chat_reads (account_id);
-- The class purge's census (the cascade itself goes through the channels).
CREATE INDEX chat_reads_class_idx ON chat_reads (class_id);
SELECT app_enable_org_rls('chat_reads');
GRANT SELECT ON chat_reads TO kourassa_app;
GRANT INSERT (channel_id, account_id, org_id, class_id, last_read_id, updated_at) ON chat_reads TO kourassa_app;
GRANT UPDATE (last_read_id, updated_at) ON chat_reads TO kourassa_app;

-- +goose Down
DROP TABLE chat_reads;
