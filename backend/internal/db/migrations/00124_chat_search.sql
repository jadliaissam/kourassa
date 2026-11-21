-- Chat search, jump to a message, shared files (UX3-T03s). Spec:
-- docs/specs/chat.md ("Search, jump, shared files (UX3-T03s)"). Indexes only:
-- no column, no table, no extension, no stored data beyond the indexes
-- themselves (data rights: a message's tombstone, the purge and the deletions
-- that remove or blank a row maintain every index below with it).
--
-- The search reads each channel's newest messages by the existing
-- chat_messages_channel_idx (channel_id, id) (00091) and folds only those; no
-- trigram index: the requests run under RLS, where app_fold(body) LIKE cannot
-- use one (the operator is not leakproof), so it would serve nothing.
--
--   chat_messages_channel_file_idx  (channel_id, id DESC) live messages with a
--                                   file: the shared-files list's keyset and the
--                                   file search's walk of a channel's newest
--                                   attachments.
--   chat_messages_sender_channel_idx (sender_id, channel_id) live messages: the
--                                   people scope's "wrote a message in a channel
--                                   I read" check, one probe per readable channel
--                                   (a heavy sender's rows are never walked).
-- Reviewed and kept as they are (UX3-T01s tables): chat_reactions (primary
-- key (message_id, account_id, emoji) serves the page's reactions and the
-- reactor's own row; _account_idx, _channel_idx, _class_idx serve the cascades
-- and the purge), chat_messages_reply_idx (a reply's parent look-ups and the
-- foreign key), chat_pins (primary key, (channel_id, pinned_at DESC) the pins
-- list and the pin count), chat_answers (question_id primary key, message_id
-- unique, channel_id). Nothing was missing.
-- The indexes are plain CREATE INDEX IF NOT EXISTS (the migration runs in a
-- transaction): on a large live table, create them first by hand with CREATE
-- INDEX CONCURRENTLY IF NOT EXISTS (same names and definitions) and the
-- migration then does nothing.
-- Additive. Down drops the indexes.

-- +goose Up
CREATE INDEX IF NOT EXISTS chat_messages_channel_file_idx ON chat_messages (channel_id, id DESC) WHERE file_id IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS chat_messages_sender_channel_idx ON chat_messages (sender_id, channel_id) WHERE deleted_at IS NULL AND sender_id IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS chat_messages_sender_channel_idx;
DROP INDEX IF EXISTS chat_messages_channel_file_idx;
