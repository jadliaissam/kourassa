-- Class chat (M8-T01a, docs/specs/chat.md).

-- The class as the chat sees it, for an account that is its owner or one of
-- its active members (no row otherwise): the switch, what makes it
-- read-only, and its class channel (null until first turned on).
-- name: ChatClass :one
SELECT c.id, c.org_id, c.owner_id, c.chat_class_enabled, (c.owner_id = @account_id)::boolean AS is_owner,
       c.archived_at AS class_archived_at, o.archived_at AS org_archived_at,
       (CASE WHEN ow.status <> 'active' THEN ow.status WHEN om.status IS DISTINCT FROM 'active' THEN 'disabled' ELSE 'active' END)::text AS owner_status,
       ch.id AS channel_id
FROM classes c
JOIN orgs o ON o.id = c.org_id
-- Not an org filter: a professor's account is global (org_id NULL), readable from any scope.
JOIN accounts ow ON ow.id = c.owner_id AND ow.org_id IS NULL
LEFT JOIN org_memberships om ON om.org_id = c.org_id AND om.professor_id = c.owner_id
LEFT JOIN chat_channels ch ON ch.class_id = c.id AND ch.org_id = c.org_id AND ch.kind = 'class'
WHERE c.id = @id AND c.org_id = @org_id
  AND (c.owner_id = @account_id OR EXISTS (
    SELECT 1 FROM class_members m
    WHERE m.class_id = c.id AND m.org_id = @org_id AND m.account_id = @account_id AND m.status = 'active'));

-- A channel and its class, for an account that is the class's owner or one
-- of its active members (no row otherwise).
-- name: ChatChannel :one
SELECT ch.id, ch.kind, ch.class_id, c.chat_class_enabled, (c.owner_id = @account_id)::boolean AS is_owner,
       c.archived_at AS class_archived_at, o.archived_at AS org_archived_at,
       (CASE WHEN ow.status <> 'active' THEN ow.status WHEN om.status IS DISTINCT FROM 'active' THEN 'disabled' ELSE 'active' END)::text AS owner_status
FROM chat_channels ch
JOIN classes c ON c.id = ch.class_id AND c.org_id = ch.org_id
JOIN orgs o ON o.id = ch.org_id
-- Not an org filter: a professor's account is global (org_id NULL), readable from any scope.
JOIN accounts ow ON ow.id = c.owner_id AND ow.org_id IS NULL
LEFT JOIN org_memberships om ON om.org_id = ch.org_id AND om.professor_id = c.owner_id
WHERE ch.id = @id AND ch.org_id = @org_id AND c.org_id = @org_id
  AND (c.owner_id = @account_id OR EXISTS (
    SELECT 1 FROM class_members m
    WHERE m.class_id = ch.class_id AND m.org_id = @org_id AND m.account_id = @account_id AND m.status = 'active'));

-- The owner's switch.
-- name: SetClassChat :exec
UPDATE classes SET chat_class_enabled = @enabled, updated_at = now()
WHERE id = @id AND org_id = @org_id AND owner_id = @owner_id;

-- The class channel, made when the switch is first turned on.
-- name: EnsureClassChannel :exec
INSERT INTO chat_channels (id, org_id, class_id, kind) VALUES (@id, @org_id, @class_id, 'class')
ON CONFLICT (class_id) WHERE kind = 'class' DO NOTHING;

-- A write's first lock: the channel's class, shared (the switch, an
-- archive and every membership change lock the class row first, so they
-- wait for the write, or the write sees them). Before the channel's lock:
-- the class purge and the switch lock the class first too, so the order is
-- always class, then channel, then message (no deadlock cycle).
-- name: ShareChatClass :exec
SELECT 1 FROM classes c JOIN chat_channels ch ON ch.class_id = c.id AND ch.org_id = c.org_id
WHERE ch.id = @id AND ch.org_id = @org_id AND c.org_id = @org_id
FOR SHARE OF c;

-- A write's channel (a send, a delete), after ShareChatClass: the same
-- access as ChatChannel, the channel locked (writes to one channel run one
-- at a time, and read its last message id), and the writer's name and kind
-- for the reply.
-- Every insert into chat_messages must run after this lock and advance
-- the channel's last_message_id (SetChatChannelLast): the keyset ?after=
-- relies on ids growing in commit order per channel.
-- name: ChatWriteTarget :one
SELECT ch.id, ch.kind, ch.class_id, ch.last_message_id, c.chat_class_enabled, (c.owner_id = @account_id)::boolean AS is_owner,
       c.archived_at AS class_archived_at, o.archived_at AS org_archived_at,
       (CASE WHEN ow.status <> 'active' THEN ow.status WHEN om.status IS DISTINCT FROM 'active' THEN 'disabled' ELSE 'active' END)::text AS owner_status,
       me.display_name AS my_name, me.kind AS my_kind
FROM chat_channels ch
JOIN classes c ON c.id = ch.class_id AND c.org_id = ch.org_id
JOIN orgs o ON o.id = ch.org_id
-- Not an org filter: a professor's account is global (org_id NULL), readable from any scope.
JOIN accounts ow ON ow.id = c.owner_id AND ow.org_id IS NULL
LEFT JOIN org_memberships om ON om.org_id = ch.org_id AND om.professor_id = c.owner_id
JOIN accounts me ON me.id = @account_id AND (me.org_id IS NULL OR me.org_id = ch.org_id)
WHERE ch.id = @id AND ch.org_id = @org_id AND c.org_id = @org_id
  AND (c.owner_id = @account_id OR EXISTS (
    SELECT 1 FROM class_members m
    WHERE m.class_id = ch.class_id AND m.org_id = @org_id AND m.account_id = @account_id AND m.status = 'active'))
FOR NO KEY UPDATE OF ch;

-- name: SetChatChannelLast :exec
UPDATE chat_channels SET last_message_id = @last_id WHERE id = @id AND org_id = @org_id;

-- A new message (after ChatWriteTarget's lock; see there); no row when
-- (sender_id, client_id) exists.
-- name: InsertChatMessage :one
INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body)
VALUES (@id, @org_id, @class_id, @channel_id, @sender_id, @client_id, @body)
ON CONFLICT (sender_id, client_id) DO NOTHING
RETURNING created_at;

-- The sender's message with that client id (a resend).
-- name: ChatMessageByClientID :one
SELECT id, channel_id FROM chat_messages WHERE sender_id = @sender_id AND client_id = @client_id AND org_id = @org_id;

-- One message as the channel shows it (a null sender: a deleted account).
-- name: GetChatMessage :one
SELECT m.id, m.channel_id, m.sender_id, a.display_name AS sender_name, a.kind AS sender_kind, m.body, m.created_at, m.deleted_at, m.deleted_by
FROM chat_messages m
LEFT JOIN accounts a ON a.id = m.sender_id AND (a.org_id IS NULL OR a.org_id = m.org_id)
WHERE m.id = @id AND m.org_id = @org_id;

-- A channel's page before a message, newest first (the newest page when
-- before is null; the bound keeps it an index range).
-- name: ChatMessagesBefore :many
SELECT m.id, m.channel_id, m.sender_id, a.display_name AS sender_name, a.kind AS sender_kind, m.body, m.created_at, m.deleted_at, m.deleted_by
FROM chat_messages m
LEFT JOIN accounts a ON a.id = m.sender_id AND (a.org_id IS NULL OR a.org_id = m.org_id)
WHERE m.channel_id = @channel_id AND m.org_id = @org_id
  AND m.id < coalesce(sqlc.narg(before)::uuid, 'ffffffff-ffff-ffff-ffff-ffffffffffff'::uuid)
ORDER BY m.id DESC
LIMIT @lim;

-- A channel's page after a message (oldest first).
-- name: ChatMessagesAfter :many
SELECT m.id, m.channel_id, m.sender_id, a.display_name AS sender_name, a.kind AS sender_kind, m.body, m.created_at, m.deleted_at, m.deleted_by
FROM chat_messages m
LEFT JOIN accounts a ON a.id = m.sender_id AND (a.org_id IS NULL OR a.org_id = m.org_id)
WHERE m.channel_id = @channel_id AND m.org_id = @org_id AND m.id > @after::uuid
ORDER BY m.id
LIMIT @lim;

-- A message's channel (a delete reads it before taking the channel's lock).
-- name: ChatMessageChannel :one
SELECT channel_id FROM chat_messages WHERE id = @id AND org_id = @org_id;

-- A message locked for its deletion.
-- name: LockChatMessage :one
SELECT id, channel_id, class_id, sender_id, deleted_at FROM chat_messages
WHERE id = @id AND org_id = @org_id
FOR NO KEY UPDATE;

-- The tombstone: the text goes, who and when stay.
-- name: TombstoneChatMessage :exec
UPDATE chat_messages SET body = '', deleted_at = @now::timestamptz, deleted_by = @by::uuid
WHERE id = @id AND org_id = @org_id AND deleted_at IS NULL;
