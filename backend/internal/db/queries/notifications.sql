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

-- The account's own email preferences (M7-T01d1): a row per category it
-- changed; a missing one is the category's default.
-- name: ListNotificationPrefs :many
SELECT category, email FROM notification_prefs WHERE account_id = @account_id ORDER BY category;

-- name: SetNotificationPref :exec
INSERT INTO notification_prefs (account_id, category, email) VALUES (@account_id, @category, @email)
ON CONFLICT (account_id, category) DO UPDATE SET email = EXCLUDED.email, updated_at = now();

-- The recipients of a notification who want its email (their switch for
-- the category, else its default; SECURITY DEFINER, migration 00084), with
-- the address and language; active accounts only. With a class
-- (M7-T01d4), none unless the class's switch for the category is on (read
-- once, under the caller's org RLS: a class it cannot see sends nothing).
-- name: EmailRecipients :many
-- scope-exempt: the accounts are the notification's recipients (read under the caller's RLS); the definer returns ids only.
SELECT acc.id, acc.email, acc.locale
FROM app_email_wanted(@account_ids::uuid[], @category::text) AS w (account_id)
JOIN accounts acc ON acc.id = w.account_id AND acc.status = 'active'
WHERE sqlc.narg(class_id)::uuid IS NULL OR EXISTS (
  SELECT 1 FROM classes c WHERE c.id = sqlc.narg(class_id)::uuid AND CASE @category::text
    WHEN 'announcements' THEN c.email_announcements
    WHEN 'grades' THEN c.email_grades
    WHEN 'absence' THEN c.email_absence
    WHEN 'activity' THEN c.email_activity
    WHEN 'join_decisions' THEN c.email_join_decisions
    ELSE false END)
ORDER BY acc.id;

-- Which of the accounts want the category's email (ids only).
-- name: EmailWanted :many
-- scope-exempt: a definer over the caller's own recipients; ids only.
SELECT w.account_id::uuid AS account_id FROM app_email_wanted(@account_ids::uuid[], @category::text) AS w (account_id);

-- The notification emails: one send_email job per recipient, in one
-- statement (the payloads built and checked by mailer.Build).
-- name: EnqueueEmails :exec
-- scope-exempt: the jobs table has no org.
INSERT INTO jobs (id, kind, payload, run_at, max_attempts)
SELECT unnest(@ids::uuid[]), 'send_email', unnest(@payloads::text[])::jsonb, now(), @max_attempts::integer;

-- One notification per item, in one statement, each with its own payload
-- (absence alerts, M7-T07a: a count per student). ids, account_ids and
-- payloads are parallel; an account may repeat (the professor told about
-- several students).
-- name: InsertNotificationsEach :exec
INSERT INTO notifications (id, account_id, org_id, class_id, kind, payload)
SELECT (@ids::uuid[])[g.i], (@account_ids::uuid[])[g.i], @org_id::uuid, sqlc.narg(class_id)::uuid, @kind::text, (@payloads::text[])[g.i]::jsonb
FROM generate_subscripts(@account_ids::uuid[], 1) AS g (i);
