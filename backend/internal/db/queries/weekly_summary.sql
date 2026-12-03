-- The weekly summary email (UX12-T07s, docs/specs/notifications.md
-- "Weekly summary").

-- The (org, professor) pairs due at now, across orgs (a definer: ids and
-- the week's Monday only), keyset after (after_org, after_account).
-- name: WeeklySummaryDue :many
SELECT d.org_id::uuid AS org_id, d.account_id::uuid AS account_id, d.week_start::date AS week_start
FROM app_weekly_summary_due(@now::timestamptz, sqlc.narg(after_org)::uuid, sqlc.narg(after_account)::uuid, @lim::integer)
  AS d (org_id, account_id, week_start);

-- The claim, in the transaction that queues the email: the marker moves to
-- this week only from an earlier one. No row: already sent (or being sent
-- by another instance, which holds the row until it commits).
-- name: ClaimWeeklySummary :one
INSERT INTO weekly_summary_sends (org_id, account_id, week_start)
VALUES (@org_id, @account_id, @week_start)
ON CONFLICT (org_id, account_id) DO UPDATE SET week_start = EXCLUDED.week_start, sent_at = now()
WHERE weekly_summary_sends.week_start < EXCLUDED.week_start
RETURNING week_start;

-- The owner's active classes in the org (the summary's ClassesSummaryCounts
-- order and bound), for their titles.
-- name: WeeklySummaryClasses :many
SELECT c.id, c.title FROM classes c
WHERE c.org_id = @org_id AND c.owner_id = @owner_id AND c.archived_at IS NULL
ORDER BY c.created_at DESC, c.id DESC
LIMIT 200;
