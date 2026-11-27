# Authentication and sessions

Code: `backend/internal/auth`. Tenancy side (which role runs the queries, RLS on
`accounts`): [`db-tenancy.md`](db-tenancy.md).

## Endpoints

| Route | Behaviour |
|---|---|
| `POST /app/auth/login` `{email, password}` | `200 {"account": {...}}` and the session cookie. `401 invalid_credentials` for an unknown email, a wrong password, an account without a password and a disabled account alike. `429 rate_limited` with `Retry-After`. `400 bad_request` unless the body is one `application/json` object (max 64 KiB, no unknown fields). |
| `POST /app/auth/logout` | `204`, the session row is deleted and the cookie cleared (both names during the rename's rollout, M8-T09), with `Clear-Site-Data: "cache", "storage"` (`web-app.md`). Harmless without a session. Other devices keep theirs. During an impersonation it also ends the admin's parked session ([`impersonation.md`](impersonation.md)). |
| `GET /app/me` | `200 {"account": {id, kind, email, display_name, locale, theme, active_org_id, impersonator_id}}`, `401 unauthenticated` without a valid session. `impersonator_id` is null outside an impersonation. `active_org_timezone` (M7-T09) is the active org's IANA zone, read whatever the org's state (archived too), null without an active org; every account answer (login, signup, the org switch, impersonation) carries it. `active_org_logo_url` and `active_org_banner_url` (MD-T01s) likewise: the active org's media as hour-bucketed presigned GETs, `null` when unset, without an active org or without storage (`files.md` "Logos and banners"). |
| `POST /app/auth/reauth`, `POST /app/auth/impersonation/stop` | Re-authentication and the end of an impersonation: [`impersonation.md`](impersonation.md). |

Routes are registered through `authz.Registry` (see [`authz.md`](authz.md)),
which wraps them in `Service.RequireSession`; handlers read the actor with
`auth.ActorFrom(ctx)`. `Actor.Scope()` is the `db.Scope` for
`db.InTx`. Only professors and platform admins can log in so far (the lookup
is `accounts` with `org_id IS NULL`); student login arrives with M1-T04.

## Sessions

- The token is 256 random bits, base64url, set in the cookie
  `__Host-kourassa_session` (`HttpOnly`, `SameSite=Lax`, `Path=/`, no `Domain`,
  `Secure`), or `kourassa_session` without `Secure` when `COOKIE_SECURE=false`
  (below). Only its SHA-256 is stored (`sessions.token_hash`),
  so a database read does not yield usable sessions.
- **Sliding expiry:** `SESSION_TTL` (168 h) for professors and students,
  counted from the last use: a request extends the session and reissues the
  cookie, at most once a minute. The platform admin does **not** slide:
  `ADMIN_SESSION_TTL` (12 h) runs from login, so a stolen admin cookie dies
  after 12 h however it is used. Both TTLs must be at least 2 minutes.
- Resolving a session is one transaction (session by token hash, then the
  account under that account's scope, then the touch).
- A session whose account is no longer `active` is rejected on the next
  request. Logout deletes the row by token hash whatever the account's state, so
  re-enabling an account never revives a session that was logged out. Expired rows are removed by the sweeper (M0-T09).
- Each request re-checks that a professor is still an active member of the
  session's org; if not, the actor has no org (as before the org switcher).
- `sessions.active_org_id` starts as a student's org, or a professor's only
  active membership; a professor with several (or none) starts without one and
  picks through the org switcher (M0-T13).
- CSRF: `SameSite=Lax` keeps the cookie off cross-site POSTs, and JSON
  endpoints reject any other content type.

### Session cookie (M8-T09)
- **Name:** `__Host-kourassa_session` (`security/security` §1.3). The prefix makes a browser accept the cookie only with `Secure`, `Path=/` and no `Domain`, so a sibling subdomain of the host (CapRover's `*.captain-3.duckdns.org`) or a network attacker cannot plant or overwrite it.
- **Plain http:** a browser refuses a `__Host-` cookie without `Secure`, so the name follows `COOKIE_SECURE`: on (production, the default) the session is set under `__Host-kourassa_session`; off (`make dev`, `make e2e-local`, the stack smoke over http, the load tests) under `kourassa_session`, as before. Reading: with `COOKIE_SECURE` on, `__Host-kourassa_session` only (since M9-T01c); over plain http, `kourassa_session` then `__Host-kourassa_session`. Over http the plain `clearCookie` cannot remove a `__Host-` cookie (a dead one left on `localhost` by a run with `COOKIE_SECURE` on), so it must not shadow the live plain one; once the browser signs in again, the plain cookie wins (`TestPlainCookieWinsOverHTTP`). `auth.Service.SessionToken(r)` is the one reader (`RequireSession`, the WebSocket hub, impersonation start); only logout reads the names directly, to end every session the request carries. Chromium takes a `Secure` cookie from `http://localhost`, so `E2E_COOKIE_SECURE=true make e2e-local` runs the suite under the production name. The load tests (`scripts/loadtest/*/main.go`) make their sessions in the database, not by a login, so they send the token under both names and work whatever `COOKIE_SECURE` is.
- **Rollout (done):** for v1.5 a production request carrying only the old `kourassa_session` was still served and moved to the new name, so the rename signed nobody out. **M9-T01c (2026-11-19) ended it:** with `COOKIE_SECURE` on, only `__Host-kourassa_session` is read; the old name is neither read, re-issued nor expired (a leftover cookie is ignored and expires by itself), so a device not used since v1.5 signs in again. Logout still ends a session presented under either name. In code the plain-http name is `PlainCookieName`.
- **Not renamed:** the admin's parked impersonation cookie `kourassa_admin_session` (`Path=/app/auth/`, which `__Host-` forbids; it lives at most the admin session's 12 h).
- **Tests:** `auth_test.go` `TestSessionCookieIsHostPrefixed`, `TestOldSessionCookieNameNotReadInProduction` (the old name is 401 and not re-issued, the new name wins over the old, logout with the old name), `TestCookieSecureFlagFollowsConfig` (plain-http name), `TestPlainCookieWinsOverHTTP` (a dead `__Host-` cookie over http does not lock out), `server/impersonation_test.go` `TestImpersonationUnderTheHostCookie` (the old name refused, start and stop under the new name), `realtime/hub_test.go` `TestUpgrade` (the socket with the plain name).

## Student accounts (M1-T04a)
Owner rule (Round 87): students sign up and log in with only an email and a password; linking Google (and adding a password to a Google account) comes with M1-T04b and links to the same account. Round 88: signup starts from a class's join link or code, which fixes the org; no institution list is public.
- **One account per email (A-T01s, migration `00154_one_account_per_email.sql`):** an address belongs to exactly one account (platform admin, professor or student) across all institutions, in any letter case (unique index `accounts_email_key` on `lower(email)`); a student account belongs to one institution. A professor who is also a student, or a student who changes institution, uses another address. The migration fails on a database with duplicates: reset it first.
- **Code:** `backend/internal/auth/students.go`, migration `00021_student_accounts.sql`, queries `students.sql`, email template `verify_email` (fr, ar); web `web/src/pages/StudentPages.tsx` (`/join`, `/signup?code=`, `/verify-email`), `web/src/auth/student-api.ts`, the login picker in `LoginPage.tsx`, the reminder on `/home`.
- `POST /public/classes/lookup {code}` → `{class: {class_title, org_name, professor_name}}` for a class whose joining is open (class and org not archived), else `404 invalid_code`. Through `app_class_by_join_code(code)` (SECURITY DEFINER): no session, no org scope.
- `POST /public/students/signup {code, name, email, password, locale}` → `201 {account}` and a session: a student account in the code's org, not verified, with a 6-digit code and a link emailed. Errors: `404 invalid_code`, `400 invalid_name` (1–200 characters, spaces collapsed), `invalid_email`, `weak_password` (the professors' rules), `409 email_taken` (the address has an account, of any kind in any institution, which is never said: log in, or use another address; decided by the unique index, so two sign-ups at once give one account and one `409`). Audited `student.signed_up` (meta: the class). **Known exception to no-enumeration:** `409 email_taken` tells that an address has an account somewhere on the platform; it needs an open join code and is limited per IP (the signup signs the student in at once, so the answer cannot be blind).
- **Verification:** `email_verifications(account_id, code_hash, token_hash, attempts, expires_at, used_at)`, a platform table without RLS like `password_resets`. A code and a link work 30 minutes; a new one spends the old; 5 wrong codes spend the code, and 20 wrong codes in 24 hours (across resends) lock code entry for the day (`429 verify_locked`; the link still works), so guessing a code for someone else's address stays impractical. A completed password reset also marks the address verified (the link came to it). A link for a disabled account does not verify it. `POST /app/me/email/verify {code}` (Self; spaces ignored) → `200 {account}`; `400 wrong_code`, `410 verify_expired`. `POST /public/email/verify {token}` (the link `/verify-email#<token>`, any browser, no session) → `204`; `404 verify_not_found`, `410 verify_expired`. `POST /app/me/email/resend` → `204`, `429` within a minute (`Retry-After`), `409 already_verified`. Audited `auth.email_verified`. `/app/me` carries `email_verified`; a verified address is required to join a class (enforced by the join flow, M1-T05). Old codes are pruned a day after expiry with the expired sessions.
- **Login:** `POST /app/auth/login {email, password}`. An address with a global account (professor, admin) logs in as before. Without one, its student account (`app_student_logins(email)`, SECURITY DEFINER: id, org, org name, hash, status) is checked: a session in its org, else `401 invalid_credentials` after at least the hashing work of an unknown address. An account of an archived org is not found. The institution picker (`choose_org`, `org_id`) is gone (A-T01s).
- **Password reset:** `/public/password/forgot` sends a link to the active student account of an address without a global account (per account cooldown); the reset reads the account in its own scope. A student frozen for her own deletion gets a link and the reset cancels the deletion (`data-rights.md`, M1-T23b); one whose deletion the platform admin scheduled (DR-T01s) gets none, an earlier link answers `404 reset_not_found`, and her login fails like a wrong password (audit `auth.login_failed` reason `deletion_scheduled`): `app_student_logins` answers her status as `deletion_scheduled` (`data-rights.md` "Staff requests (DR-T01s)"). No route asks for a deletion any more (withdrawn, DR-T03s); these rules stay for a deletion already pending.
- **Web:** `/join?code=` shows the class (title, professor, institution) and, to a visitor, "Créer un compte" (`/signup?code=`) and "J'ai déjà un compte" (`/login?returnTo=/join?code=…`); a signed-in unverified student is sent to verify. `/signup` shows the class and the form, then `/verify-email?returnTo=/join?code=…`: the code (inputmode numeric, one-time-code), "Renvoyer un code", errors in fr and ar; with `#token` the page confirms the link. `/home` reminds an unverified student.
- **Tests:** `internal/auth/students_test.go` (lookup; signup, cookie, verify email in the account's locale; taken address; wrong then right code; login; one account per address across kinds and orgs, two sign-ups at once; resend throttle and new code, old link spent, five wrong codes, link without a session and twice, unknown link, expired code; signup refusals, closed or archived class, per-IP limit; a student's password reset), `auth_test.go` `TestLoginStudent`, `reset_test.go` (a student's address gets its link), `web/src/pages/StudentPages.test.tsx`, `e2e/tests/students.spec.ts` (mail catcher: join link → signup → code from the email → signed out → login).

## Org switcher (M0-T13)

| Route | Behaviour |
|---|---|
| `GET /app/me/orgs` (Professor) | `{orgs: [{id, name, slug, timezone, logo_url}]}` (`logo_url` MD-T01s, `null` when none): the professor's **active** memberships in orgs that are not archived, by name (at most 100). |
| `POST /app/me/active-org` `{org_id}` (Professor) | Sets `sessions.active_org_id` after checking an active membership and that the org is not archived; `404 not_found` otherwise (another org's id is not confirmed). Answers like `GET /app/me`. Refused while impersonating (a write). |

- A login starts in the professor's only active org; with several (or none) the session has no active org until one is chosen.
- `StartSessionInOrg` starts a session in a given org when the professor is an active member of it (invite acceptance lands there).
- Every request still re-checks the membership of the session's org (`Resolve`), so a removed professor loses the org scope at once.
- Web: `/workspace` picks the active org (or the only one; with several and none chosen, a picker; with none, an explanation); `/workspace/$orgId` switches the session when it is not the active org (a deep link into another org of the professor), and a refused switch is the not-found page. The switcher (a select in the sidebar footer) shows only with two or more orgs; switching drops every cached query except `me`.

## Password reset (M0-T14)

| Route | Behaviour |
|---|---|
| `POST /public/password/forgot` `{email}` | Always `202` with no body, whether or not the address has an account (no enumeration). An email goes only to an **active global** account (professors, the admin), in its language, at most once per minute per account (`ResetCooldown`). Audit `auth.password_reset_requested`. |
| `POST /public/password/reset` `{token, password}` | `204`: the password is replaced, every open reset link of the account is spent, and **every session of the account ends** (including impersonations); audit `auth.password_reset` (meta `sessions_ended`). `404 reset_not_found`, `410 reset_expired`, `410 reset_used`, `400 invalid_password`. The link is checked before the slow hash and again under a lock. |
| `POST /app/admin/professors/{accountId}/password-reset` (Platform) | `202`: the admin sends a reset link to an active professor (no cooldown); audit `auth.password_reset_sent`. The console button comes with the professor list (M0-T16). |

- Table `password_resets` (migration 00008, platform table, no RLS like `sessions`): SHA-256 of a 256-bit token, 30-minute expiry (`ResetTTL`), single use, `requested_by` (the admin, or NULL). Rows are deleted a day after expiry by the hourly session purge.
- Email `password_reset` (fr/ar): link `PUBLIC_BASE_URL/reset#<token>` (fragment, never in a log).
- Both public endpoints share a limit of 5 requests per minute per client IP (`RESET_RATE_PER_MIN`). The forgot answer never comes before 250 ms (`ForgotMinDuration`), so a known address cannot be told from an unknown one by timing.
- Students: see "Password reset" under the student accounts above.

## Devices (M0-T14)

| Route | Behaviour |
|---|---|
| `GET /app/me/sessions` (Self) | `{sessions: [{id, current, user_agent, ip, created_at, last_used_at}]}`: the account's live sessions, most recent first, at most 50; impersonation sessions are not listed. |
| `DELETE /app/me/sessions/{id}` (Self) | `204`: ends one other session (`400 current_session` for this one: use logout; another account's id is `404`). Audit `auth.session_revoked`. |
| `POST /app/me/sessions/revoke-others` (Self) | `{revoked: n}`: every other session ends. Audit `auth.sessions_revoked` (meta `count`). |

Writes are refused while impersonating; an impersonating admin can read the professor's device list (User-Agents and IPs), an audited read like the rest of the impersonation. A password reset and "sign out other devices" also end the impersonation sessions the account itself started (an admin's). Web: `/account` (any signed-in account, reached from the email in the sidebar) lists the devices (browser and system from the User-Agent, last activity, IP) with "Déconnecter" and "Déconnecter les autres appareils"; `/forgot` and `/reset#<token>` are public, and the login page links to `/forgot` and confirms a reset.

## Passwords

argon2id, 64 MiB, 2 passes, 1 lane, 16-byte salt, PHC string in
`accounts.password_hash`. Parameters are read from the stored hash, so raising
them later keeps old passwords valid (with a rehash on login, not done yet).
At most `ARGON2_CONCURRENCY` (2) hashes run at once; others wait, bounded by
the request context. A login for an unknown email still spends one hash, so
timing does not reveal which emails exist. New passwords: 10 to 256 bytes
(`auth.ValidatePassword`).

## Rate limit and client IP

Login attempts, successful or not, are limited per client IP (IPv6: per /64) to
`LOGIN_RATE_PER_MIN` (10) in a sliding minute, in process memory (lost on
restart). The client IP is the socket peer, or `X-Real-IP` when
`TRUST_PROXY_HEADERS=true`: the web nginx sets that header from the real client
address, so enable it only when the API is reachable solely through that proxy.
Unset, every user behind the proxy shares one bucket.

## Audit

`auth.login`, `auth.logout`, `auth.login_failed` (meta `{reason}`: `unknown_account`,
`no_password`, `bad_hash`, `bad_password`, `inactive`, `deletion_scheduled`), `auth.reauthenticated`,
`auth.reauth_failed` and `auth.admin_seeded`, all with `org_id` NULL
(`impersonation.*` rows carry the org). A failed attempt is audited even if the client disconnects mid-request. Meta holds IDs and codes only: never the email tried, the
password or the IP.

## Seeding the platform admin

`SEED_ADMIN_EMAIL` and `SEED_ADMIN_PASSWORD` (both or neither): at startup, and
with `kourassa seed-admin`, an account of kind `platform_admin` is created if
none has that email; a student's address is an error (use another one). An existing account is never touched, so a changed
password in the environment does not reset anything. Password: at least 10
characters.

## Account and security (M1-T07b)
Code: `internal/auth/account.go`. Both routes are `Self` (every account kind); an impersonation is refused (read-only).
| Route | Behaviour |
|---|---|
| `POST /app/me/password` `{current_password, new_password}` | The current password is checked; a wrong one is a failed re-authentication, as `POST /app/auth/reauth`: `403 wrong_password` and audited `auth.reauth_failed`, and the `MaxReauthFailures`-th (5) within the window ends the session (`401 reauth_locked`, audited). Attempts share the re-authentication limit per account (`reauth:<id>`, `LOGIN_RATE_PER_MIN`, `429`). `400 no_password` for an account without one; the new one follows the password rule (`400 invalid_password`, 10–256). The write is guarded by the hash the current password was checked against (`409 password_changed` if a reset landed meanwhile). The account's other sessions end, the impersonations it started and an admin's impersonations of it stop (audited `impersonation.stopped`, via `password_changed`); this session stays, with the same token. `200 {sessions_ended}`. Audit `auth.password_changed` `{sessions_ended}`. A student's accounts in other institutions (same address) keep their own passwords. |
| `PUT /app/me/preferences` `{locale?, theme?}` | Saves `accounts.locale` (`fr`, `ar`) and `accounts.theme` (`system`, `light`, `dark`) and sets `prefs_saved_at` (migration 00024); a field left out keeps its value (`400 invalid_locale`, `invalid_theme`). `200 {account}` as `/app/me`, which also says `prefs_saved` (false until the first save: the device's choice then wins and is saved). The login and `/app/me` answer with them, and the web app applies them at sign-in (`docs/specs/web-app.md`). |
| `PUT /app/me/pinned-sections` `{sections: [4 ids]}` | Professors only. Saves `accounts.pinned_class_sections` (migration 00122): exactly four distinct class-section ids (the class tabs except `settings`), else `400 invalid_sections`; does not touch `prefs_saved_at`. `200 {account}` as `/app/me`, whose `pinned_sections` is null until chosen (the web then shows the default four). Impersonation and students get `403`. See `class-overview.md`. |

Tests: `internal/auth/account_test.go` (`TestChangePassword`: wrong, short and missing current; after an outside change; the other sessions, the fixture's included, end and this one stays; old and new passwords; audit; impersonation and anonymous refused. `TestPasswordChangeLockout`: the 5th wrong current password ends the session, 4 failures audited, the password unchanged. `TestPreferences`: set on one device, the next login elsewhere answers with them; invalid values; a professor; an impersonation refused); `web/src/pages/AccountSecurity.test.tsx`.

**One account per email (A-T01s), archived institutions.** Intended: a student of an archived institution keeps the address. They cannot sign in or reset, and the address cannot be used to sign up elsewhere or to invite a professor.
