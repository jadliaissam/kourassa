-- The Android app (docs/specs/mobile.md "Install prompt"): when the account
-- said it has the app (the web's "I already have it", or a sign-in from the
-- app). Set, the web stops showing the download card to that account. NULL:
-- not said (every account before this). RLS is the account table's
-- (account_update: the account itself); additive, older binaries never read
-- the column. Down drops it.

-- +goose Up
ALTER TABLE accounts ADD COLUMN app_installed_at timestamptz;
GRANT UPDATE (app_installed_at) ON accounts TO kourassa_app;

-- +goose Down
REVOKE UPDATE (app_installed_at) ON accounts FROM kourassa_app;
ALTER TABLE accounts DROP COLUMN app_installed_at;
