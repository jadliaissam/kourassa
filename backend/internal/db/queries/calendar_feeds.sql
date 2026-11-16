-- The account's own iCal feed (M7-T05b, docs/specs/calendar.md): at most
-- one row, RLS calendar_feeds_own. The token lookup of the public route,
-- without a scope, is the definer app_calendar_feed_account (00088).

-- name: GetCalendarFeed :one
SELECT created_at FROM calendar_feeds WHERE account_id = @account_id;

-- name: DeleteCalendarFeed :execrows
DELETE FROM calendar_feeds WHERE account_id = @account_id;

-- name: CreateCalendarFeed :one
INSERT INTO calendar_feeds (account_id, token_hash, created_at) VALUES (@account_id, @token_hash, @created_at)
ON CONFLICT (account_id) DO UPDATE SET token_hash = EXCLUDED.token_hash, created_at = EXCLUDED.created_at
RETURNING created_at;
