-- The notification center (M7-T01a, docs/specs/notifications.md).

-- One notification per account, in one statement: the accounts a producer
-- chose (a class's owner, the students a publication told). ids pairs each
-- account with its row id. No RETURNING: the rows belong to others, and the
-- select policy shows a person only their own.
-- name: InsertNotifications :exec
INSERT INTO notifications (id, account_id, org_id, class_id, kind, payload)
SELECT (@ids::uuid[])[g.i], (@account_ids::uuid[])[g.i], @org_id::uuid, sqlc.narg(class_id)::uuid, @kind::text, @payload::jsonb
FROM generate_subscripts(@account_ids::uuid[], 1) AS g (i);

-- A class-wide fan-out in one statement: one notification for each active
-- student of the class whose account is active (in the group, when one is
-- given), never the account that acted. Returns the recipients (from the
-- members read, not from the inserted rows), in account order, for their
-- notification.created events.
-- name: NotifyClassStudents :many
WITH r AS (
  SELECT m.account_id
  FROM class_members m
  JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id AND acc.status = 'active'
  WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active'
    AND m.account_id <> @except_account::uuid
    AND (sqlc.narg(group_id)::uuid IS NULL OR EXISTS (
      SELECT 1 FROM member_groups g WHERE g.member_id = m.id AND g.group_id = sqlc.narg(group_id)::uuid AND g.org_id = m.org_id))
), ins AS (
  INSERT INTO notifications (id, account_id, org_id, class_id, kind, payload)
  SELECT app_uuid_v7(), r.account_id, @org_id::uuid, @class_id::uuid, @kind::text, @payload::jsonb FROM r
)
SELECT r.account_id FROM r ORDER BY r.account_id;

-- The bell's list, newest first; keyset on (created_at, id).
-- name: ListNotifications :many
SELECT id, kind, class_id, payload, created_at, read_at FROM notifications
WHERE account_id = @account_id AND org_id = @org_id
  AND (sqlc.narg(before_id)::uuid IS NULL OR (created_at, id) < (sqlc.narg(before_at)::timestamptz, sqlc.narg(before_id)::uuid))
ORDER BY created_at DESC, id DESC
LIMIT @lim;

-- The unread count, capped: counting stops at @cap.
-- name: CountUnreadNotifications :one
SELECT count(*)::integer FROM (
  SELECT 1 FROM notifications
  WHERE account_id = @account_id AND org_id = @org_id AND read_at IS NULL
  LIMIT @cap
) AS u;

-- name: MarkNotificationRead :execrows
UPDATE notifications SET read_at = now()
WHERE id = @id AND account_id = @account_id AND org_id = @org_id AND read_at IS NULL;

-- name: NotificationExists :one
SELECT EXISTS (SELECT 1 FROM notifications WHERE id = @id AND account_id = @account_id AND org_id = @org_id);

-- name: MarkAllNotificationsRead :execrows
UPDATE notifications SET read_at = now()
WHERE account_id = @account_id AND org_id = @org_id AND read_at IS NULL;

-- name: PruneNotifications :one
-- scope-exempt: the sweeper's TTL across orgs (a definer, bounded batch)
SELECT app_prune_notifications(@before::timestamptz, @lim::integer)::integer;
