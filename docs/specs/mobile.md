# Mobile app (Android)

The Kourassa Android app: Kotlin and Jetpack Compose on the smsgate app's
stack, the same Go API and the same WebSocket as the web, and every web
feature for students, professors and the platform admin. Product spec and
roadmap (milestones MA0 to MA10, decisions D1 to D15): the owner's validated
document "Spec: Kourassa Android app" (2026-12-21). Code: `android/`.

## Server side (MA0, v2.27.0)

### Native Google sign-in

The web's Google flow is a browser redirect. The app instead gets a Google ID
token from Android's Credential Manager ("Sign in with Google") and posts it.

| Route | Behaviour |
|---|---|
| `GET /public/auth/providers` | Adds `google_native`: true when the routes below are registered. |
| `POST /public/auth/google/nonce` (Public) | `200 {nonce}`: valid 10 minutes, accepted once. Stateless until used: 8 bytes of expiry and 16 random bytes, then an HMAC-SHA-256 keyed from `GOOGLE_CLIENT_SECRET`. Limited by `GOOGLE_START_RATE_PER_MIN` per IP. |
| `POST /app/auth/google/native` (Public) `{id_token, nonce, invite_token?, join_code?, locale?}` | Verifies the token like the callback (signature with Google's keys, issuer, audience = `GOOGLE_CLIENT_ID`, expiry), plus: its `azp` is one of `GOOGLE_ANDROID_CLIENT_IDS`, its `nonce` claim equals `nonce`, and that nonce is a valid unspent one. Then the web callback's rules unchanged (`googleLogin`, or `googleInvite` with an invite token): `200 {account}` and the session cookie; a refusal is `403` with the web's `google_*` code; a bad token or nonce `401 google_failed`. Shares the login's per-IP failure limit. |

Registered only when Google is on and `GOOGLE_ANDROID_CLIENT_IDS` is set. The
Android OAuth client is created in the same Google Cloud project as the web
client (package `online.kourassa.app` and the release key's SHA-1); the app
requests tokens for the web client id (`serverClientId`).

The app keeps the web's session: OkHttp stores the session cookie (encrypted
on the phone), and requests without an `Origin` header pass the API's origin
check, so REST and `/app/ws` work unchanged.

### Push notifications

`push_devices(token PK, account_id → accounts ON DELETE CASCADE, platform,
app_version, locale, created_at, last_seen_at)`, migration `00188`: a platform
table without RLS (like `account_emails`), read and written only through the
account's own routes and the push job. A student purge and a merge drop the
rows with the account.

| Route | Behaviour |
|---|---|
| `PUT /app/me/push-device` (Self) `{token, platform: "android", app_version?, locale?}` | `204`. The token moves to the account that registers it last; an account keeps its 10 newest devices. `400` for an empty, long or non-ASCII token or another platform. Refused under impersonation. |
| `DELETE /app/me/push-device` (Self) `{token}` | `204`; removes the token only if it is this account's. |
| `GET /public/app/android` (Public) | `{min_version, download_url, push, google_native}` (cacheable 5 minutes). |

`notify.Tell` (every producer's last step) queues one `push.notify` job
(query `EnqueuePush`, in the producer's transaction, 3 attempts) for the
recipients that have a device, and nothing otherwise. The job sends one FCM
HTTP v1 data message per device, `{type: "notification", kind}` with high
priority and a day to live: never a name, a grade or a text. The app reads the
bell (`GET /app/notifications`) over HTTPS to show it. A token FCM rejects
(404, `UNREGISTERED`) is deleted; the job retries only when no device could be
reached for another reason.

Settings: `FCM_CREDENTIALS_JSON` or `FCM_CREDENTIALS_FILE` (both empty: no
push; the job then completes without sending), `FCM_ENDPOINT`,
`PUSH_TIMEOUT`, `PUSH_KINDS` (`all`, `none`, or a list of kinds).

### App version

`ANDROID_MIN_VERSION` (default `0.0.0`): an older app asks to update.
`ANDROID_DOWNLOAD_URL` (default
`https://github.com/jadliaissam/kourassa/releases/latest/download/kourassa.apk`):
the APK of the latest GitHub release.

### Tests

`internal/auth/google_native_test.go` (sign-in and link, nonce spent once,
nonce mismatch, foreign `azp`, forged and expired nonces, refusals, off
without an Android client), `internal/push/push_test.go` (device routes,
moving and trimming, impersonation, the public settings, `Tell` queues only
for devices and the job drops invalid tokens, `PUSH_KINDS`),
`internal/push/fcm_test.go` (request shape, token errors).
