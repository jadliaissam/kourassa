-- The language and theme saved on the account (M1-T07b): prefs_saved_at is
-- when the account last saved them. NULL (every account before this, and a
-- new one until its first save) means the device's own choice wins at
-- sign-in and is saved then, so nobody's theme is reset to the column
-- default. Spec: docs/specs/auth.md.

-- +goose Up
ALTER TABLE accounts ADD COLUMN prefs_saved_at timestamptz;
GRANT UPDATE (prefs_saved_at) ON accounts TO kourassa_app;

-- +goose Down
REVOKE UPDATE (prefs_saved_at) ON accounts FROM kourassa_app;
ALTER TABLE accounts DROP COLUMN prefs_saved_at;
