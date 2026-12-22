-- Push devices of the Android app (migration 00188, docs/specs/mobile.md).

-- name: UpsertPushDevice :exec
INSERT INTO push_devices (token, account_id, platform, app_version, locale, last_seen_at)
VALUES (@token, @account_id, @platform, @app_version, @locale, @now)
ON CONFLICT (token) DO UPDATE
SET account_id = EXCLUDED.account_id, platform = EXCLUDED.platform, app_version = EXCLUDED.app_version,
    locale = EXCLUDED.locale, last_seen_at = EXCLUDED.last_seen_at,
    created_at = CASE WHEN push_devices.account_id = EXCLUDED.account_id THEN push_devices.created_at ELSE EXCLUDED.last_seen_at END;

-- name: TrimPushDevices :exec
-- Keeps an account's newest @keep devices.
DELETE FROM push_devices p
WHERE p.account_id = @account_id::uuid AND p.token NOT IN (
  SELECT d.token FROM push_devices d WHERE d.account_id = @account_id::uuid ORDER BY d.last_seen_at DESC LIMIT @keep::int
);

-- name: DeletePushDevice :execrows
DELETE FROM push_devices WHERE token = @token AND account_id = @account_id;

-- name: DeletePushToken :exec
DELETE FROM push_devices WHERE token = @token;

-- name: PushDevicesOf :many
SELECT token, account_id, locale FROM push_devices
WHERE account_id = ANY(@accounts::uuid[])
ORDER BY account_id, last_seen_at DESC;

-- name: EnqueuePush :exec
-- One push.notify job for the recipients that have a device; none otherwise.
INSERT INTO jobs (id, kind, payload, run_at, max_attempts)
SELECT app_uuid_v7(), 'push.notify',
       jsonb_build_object('kind', @kind::text, 'accounts', jsonb_agg(DISTINCT d.account_id)), now(), 3
FROM push_devices d
WHERE d.account_id = ANY(@accounts::uuid[])
HAVING count(*) > 0;
