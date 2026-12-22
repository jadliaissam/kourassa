# Kourassa Android app

Native Kotlin and Compose app (`online.kourassa.app`). Spec: `docs/specs/mobile.md`; release note: `docs/releases/android-1.0.md`.

## Build

CI builds it (`.github/workflows/android.yml`); there is no local build here. Each run uploads `kourassa-<version>-apk`. A push to `main` with a new `version.properties` publishes the GitHub Release `android-v<version>`.

## Release settings

- Secrets: `ANDROID_KEYSTORE_BASE64`, `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS`, `ANDROID_KEY_PASSWORD` (release signing) and `GOOGLE_SERVICES_JSON_BASE64` (Firebase: push, Remote Config). Without them the build is debug-signed, without push.
- Google web client id (the server's `GOOGLE_CLIENT_ID`): `kourassa.googleServerClientId` in `gradle.properties`, else the repository variable `GOOGLE_SERVER_CLIENT_ID`. Without it the Google button is hidden.
- Release key fingerprints (registered on `online.kourassa.app` in Firebase and the Android OAuth client):
  - SHA-1 `B7:8B:C0:CA:47:13:A2:61:F5:B8:B1:84:19:A6:DF:71:85:2D:70:C1`
  - SHA-256 `AF:49:C4:1D:ED:71:69:B5:E8:72:48:22:BA:75:B6:2E:61:01:F4:EF:FE:D3:0E:1E:04:95:3F:46:41:D9:1C:92`
- Server: `ANDROID_CERT_SHA256` (the SHA-256 above, for app links), `GOOGLE_ANDROID_CLIENT_IDS` (native Google sign-in), `FCM_CREDENTIALS_JSON` (push).

The keystore never goes in the repository (`*.jks` is ignored). Losing it blocks every future update.
