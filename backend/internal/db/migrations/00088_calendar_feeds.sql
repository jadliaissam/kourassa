-- The iCal feed (M7-T05b): one secret feed per account, created only when
-- the account asks for one. Only the SHA-256 of the token is kept (the URL
-- is shown once, when created or regenerated). Regenerating replaces the
-- row (the old URL stops at once); turning the feed off deletes it. Spec:
-- docs/specs/calendar.md (T05b).
--
-- RLS: an account reads and writes its own row only. The public route
-- GET /cal/{token}.ics has no session and no scope (the token is the
-- credential), so it finds the account through app_calendar_feed_account
-- (a definer, like app_invite_by_token, 00007): by the hash, the active
-- account's id, kind, org and language only, never the row. A deleted
-- account takes its row with it (ON DELETE CASCADE; the student purge
-- deletes the account). Additive.

-- +goose Up
CREATE TABLE calendar_feeds (
  account_id uuid PRIMARY KEY REFERENCES accounts (id) ON DELETE CASCADE,
  token_hash bytea NOT NULL UNIQUE CHECK (length(token_hash) = 32),
  created_at timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE calendar_feeds ENABLE ROW LEVEL SECURITY;
ALTER TABLE calendar_feeds FORCE ROW LEVEL SECURITY;
CREATE POLICY calendar_feeds_own ON calendar_feeds TO kourassa_app
  USING (account_id = app_account_id())
  WITH CHECK (account_id = app_account_id());
-- The definer reads the table as its owner (FORCE RLS); like
-- invite_token_lookup (00007), this keeps it working if the owner is ever a
-- plain role.
CREATE POLICY feed_token_lookup ON calendar_feeds FOR SELECT TO CURRENT_USER USING (true);
GRANT SELECT, INSERT, DELETE ON calendar_feeds TO kourassa_app;
GRANT UPDATE (token_hash, created_at) ON calendar_feeds TO kourassa_app;

-- The account a feed token's hash belongs to, when it is active: its id,
-- kind, org (a student's; NULL for a professor) and language (the feed's
-- labels). Nothing for an unknown hash or an account disabled or frozen
-- for deletion.
-- +goose StatementBegin
CREATE FUNCTION app_calendar_feed_account(p_hash bytea)
RETURNS TABLE (account_id uuid, kind text, org_id uuid, locale text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT a.id, a.kind, a.org_id, a.locale
  FROM calendar_feeds f JOIN accounts a ON a.id = f.account_id
  WHERE f.token_hash = p_hash AND a.status = 'active'
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_calendar_feed_account(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_calendar_feed_account(bytea) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_calendar_feed_account(bytea);
DROP TABLE calendar_feeds;
