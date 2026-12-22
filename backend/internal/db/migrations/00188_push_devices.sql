-- Push notifications to the Android app (docs/specs/mobile.md).
--
-- push_devices: platform table without RLS, like account_emails: one row per
-- app installation's FCM token, owned by the account signed in on it. Only
-- the account's own routes (Self) and the push job read or write it; a token
-- moves to the account that registers it last (a shared phone).
--
-- The push job is queued by notify.Tell in the producer's transaction
-- (EnqueuePush), only for recipients that have a device.

-- +goose Up
CREATE TABLE push_devices (
  token        text PRIMARY KEY CHECK (length(token) BETWEEN 1 AND 4096),
  account_id   uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  platform     text NOT NULL CHECK (platform IN ('android')),
  app_version  text NOT NULL DEFAULT '' CHECK (length(app_version) <= 32),
  locale       text NOT NULL DEFAULT 'fr' CHECK (locale IN ('fr', 'ar')),
  created_at   timestamptz NOT NULL DEFAULT now(),
  last_seen_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX push_devices_account_idx ON push_devices (account_id, last_seen_at DESC);
GRANT SELECT, INSERT, UPDATE, DELETE ON push_devices TO kourassa_app;

-- +goose Down
DROP TABLE push_devices;
