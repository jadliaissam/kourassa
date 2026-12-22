# Authentication and sessions

Code: `backend/internal/auth`. Tenancy side (which role runs the queries, RLS on
`accounts`): [`db-tenancy.md`](db-tenancy.md).

## Endpoints

| Route | Behaviour |
|---|---|
| `POST /app/auth/login` `{email, password}` | `200 {"account": {...}}` and the session cookie. `401 invalid_credentials` for an unknown email, a wrong password, an account without a password and a disabled account alike. `429 rate_limited` with `Retry-After`. `400 bad_request` unless the body is one `application/json` object (max 64 KiB, no unknown fields). |
| `POST /app/auth/logout` | `204`, the session row is deleted and the cookie cleared (both names during the rename's rollout, M8-T09), with `Clear-Site-Data: "storage"` (`web-app.md`). Harmless without a session. Other devices keep theirs. During an impersonation it also ends the admin's parked session ([`impersonation.md`](impersonation.md)). |
| `GET /app/me` | `200 {"account": {id, kind, email, display_name, display_name_ar, first_name, last_name, first_name_ar, last_name_ar, locale, theme, active_org_id, impersonator_id}}`, `401 unauthenticated` without a valid session. `display_name` is the Latin-script name, `display_name_ar` the Arabic-script one or null (N-T01s, `docs/plans/NAMES.md`): the own account carries both stored names, and so does every account answer (login, signup, the org switch, impersonation). `first_name`, `last_name`, `first_name_ar`, `last_name_ar` are the name parts (NM-T01s), each null when unset: an account from before them has its full names only (no split is guessed in the database; the web proposes one from the full name for the holder to confirm), and a pair that no longer composes its full name (a row changed by an older binary after a rollback) is answered as null. `impersonator_id` is null outside an impersonation. `active_org_timezone` (M7-T09) is the active org's IANA zone, read whatever the org's state (archived too), null without an active org; every account answer (login, signup, the org switch, impersonation) carries it. `active_org_logo_url` and `active_org_banner_url` (MD-T01s) likewise: the active org's media as hour-bucketed presigned GETs, `null` when unset, without an active org or without storage (`files.md` "Logos and banners"). |
| `POST /app/auth/reauth`, `POST /app/auth/impersonation/stop` | Re-authentication and the end of an impersonation: [`impersonation.md`](impersonation.md). |

Routes are registered through `authz.Registry` (see [`authz.md`](authz.md)),
which wraps them in `Service.RequireSession`; handlers read the actor with
`auth.ActorFrom(ctx)`. `Actor.Scope()` is the `db.Scope` for
`db.InTx`. Login looks up global accounts first, then students ("Student accounts").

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
- `POST /public/students/signup {code, first_name, last_name, first_name_ar?, last_name_ar?, email, password, locale}` (an older client: `name`, `name_ar?` instead of the parts) → `201 {account}` and a session: a student account in the code's org, not verified, with a 6-digit code and a link emailed. Errors: `404 invalid_code`, `400 invalid_name`, `name_not_latin` (`name`, the Latin-script name), `invalid_name_ar`, `name_ar_not_arabic` (`name_ar`, the optional Arabic-script name; `""` or absent: none), by package `names` (`docs/specs/profiles.md`); with the parts, the part codes of `profiles.md` "Name parts", `invalid_email`, `weak_password` (the professors' rules), `409 email_taken` (the address has an account, of any kind in any institution, which is never said: log in, or use another address; decided by the unique index, so two sign-ups at once give one account and one `409`). `409 account_prepared` instead when the address is an unclaimed prepared account of the code's own institution (`docs/specs/roster.md` "Accounts for the list's remaining students"): the student uses "Mot de passe oublié" on it. Audited `student.signed_up` (meta: the class). **Known exception to no-enumeration:** `409 email_taken` tells that an address has an account somewhere on the platform; it needs an open join code and is limited per IP (the signup signs the student in at once, so the answer cannot be blind).
- **Verification:** `email_verifications(account_id, code_hash, token_hash, attempts, expires_at, used_at)`, a platform table without RLS like `password_resets`. A code and a link work 30 minutes; a new one spends the old; 5 wrong codes spend the code, and 20 wrong codes in 24 hours (across resends) lock code entry for the day (`429 verify_locked`; the link still works), so guessing a code for someone else's address stays impractical. A completed password reset also marks the address verified (the link came to it). A link for a disabled account does not verify it. `POST /app/me/email/verify {code}` (Self; spaces ignored) → `200 {account}`; `400 wrong_code`, `410 verify_expired`. `POST /public/email/verify {token}` (the link `/verify-email#<token>`, any browser, no session) → `204`; `404 verify_not_found`, `410 verify_expired`. `POST /app/me/email/resend` → `204`, `429` within a minute (`Retry-After`), `409 already_verified`. Audited `auth.email_verified`. `/app/me` carries `email_verified`; a verified address is required to join a class (enforced by the join flow, M1-T05). Old codes are pruned a day after expiry with the expired sessions.
- **Login:** `POST /app/auth/login {email, password}`. An address with a global account (professor, admin) logs in as before. Without one, its student account (`app_student_logins(email)`, SECURITY DEFINER: id, org, org name, hash, status) is checked: a session in its org, else `401 invalid_credentials` after at least the hashing work of an unknown address. An account of an archived org is not found. The institution picker (`choose_org`, `org_id`) is gone (A-T01s).
- **Password reset:** `/public/password/forgot` sends a link to the active student account of an address without a global account (per account cooldown); the reset reads the account in its own scope. A student frozen for her own deletion gets a link and the reset cancels the deletion (`data-rights.md`, M1-T23b); one whose deletion the platform admin scheduled (DR-T01s) gets none, an earlier link answers `404 reset_not_found`, and her login fails like a wrong password (audit `auth.login_failed` reason `deletion_scheduled`): `app_student_logins` answers her status as `deletion_scheduled` (`data-rights.md` "Staff requests (DR-T01s)"). No route asks for a deletion any more (withdrawn, DR-T03s); these rules stay for a deletion already pending.
- **Web:** `/join?code=` shows the class (title, professor, institution) and, to a visitor, "Créer un compte" (`/signup?code=`) and "J'ai déjà un compte" (`/login?returnTo=/join?code=…`); a signed-in unverified student is sent to verify. `/signup` shows the class and the form, then `/verify-email?returnTo=/join?code=…`: the code (inputmode numeric, one-time-code), "Renvoyer un code", errors in fr and ar; with `#token` the page confirms the link. `/home` reminds an unverified student.
- **Tests:** `internal/auth/students_test.go` (lookup; signup, cookie, verify email in the account's locale; taken address; wrong then right code; login; one account per address across kinds and orgs, two sign-ups at once; resend throttle and new code, old link spent, five wrong codes, link without a session and twice, unknown link, expired code; signup refusals, closed or archived class, per-IP limit; a student's password reset), `auth_test.go` `TestLoginStudent`, `reset_test.go` (a student's address gets its link), `web/src/pages/StudentPages.test.tsx`, `e2e/tests/students.spec.ts` (mail catcher: join link → signup → code from the email → signed out → login).

## Google sign-in (M0-T15, G-T01s, G-T02s)

Code: `internal/auth/google.go`, `internal/invites/google.go`; fake provider `internal/auth/googlefake` (and `cmd/fakegoogle`). Libraries `golang.org/x/oauth2` and `github.com/coreos/go-oidc/v3`. `accounts.google_sub` is unique across all accounts (migration `00155_google_students.sql`, which also adds `app_student_by_google_sub` and `app_email_has_open_invite`, SECURITY DEFINER); no Google token is stored.

**On or off.** On only when `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET` are both set (a `CHANGE_ME` value counts as unset). Off: the start, callback, link, re-authentication and unlink routes are not registered. The redirect URI is `PUBLIC_BASE_URL/app/auth/google/callback`. `GOOGLE_ISSUER_URL` replaces Google by a fake provider: a loopback http(s) origin, refused unless `COOKIE_SECURE=false`.

| Route (Public) | Behaviour |
|---|---|
| `GET /public/auth/providers` | Always registered: `200 {"google": bool, "google_native": bool}`. |
| `POST /app/auth/google/start` `{return_to?, invite_token?, join_code?, locale?}` | `200 {"url"}` (the page then navigates there) and the flow cookie. JSON and the Origin check, so another site cannot start a flow. `400 bad_request` for an over-long invite token; `429 rate_limited` (`LOGIN_RATE_PER_MIN` per client IP). A `return_to` that is not a safe same-origin path is dropped. |
| `GET /app/auth/google/callback` | Always a `303` to a path of the site: success (with the session cookie) or an error code. Never a token, a Google value or a detail. |

**Native sign-in (Android app).** Google refuses its web sign-in inside a WebView, so the Android app (`mobile/`, a Capacitor shell around the site) asks Google's own account chooser (plugin `@capgo/capacitor-social-login`, Credential Manager) for an ID token. On only when `GOOGLE_ANDROID_CLIENT_ID` (the Android OAuth client, optional) is set beside the web client; `google_native` is then true. Off: the two routes are not registered.

| Route (Public) | Behaviour |
|---|---|
| `POST /app/auth/google/native/start` | Same body, limit and flow cookie as the web start. `200 {"nonce", "client_id"}`: the nonce the plugin must put in the ID token, and the web client id (the token's audience). |
| `POST /app/auth/google/native` `{id_token}` | The callback's work for that token, from the flow cookie of the start. Always `200 {"redirect": path}`: the landing path, or the page that shows the refusal (`/login?google_error=<code>`, same codes as the web flow), with the session cookie on a success. A flow made for a link or a re-authentication is refused (`google_failed`); so is a missing or expired cookie, a token over 8 KiB and any verification failure. |

The token is verified as in the web flow (signature, issuer, audience = the web client, expiry, nonce) except that `azp` may also be the Android client; the web callback still refuses it. Link and re-authentication stay web flows, so they do not work inside the app yet.

**Flow.** Authorization code with `state`, `nonce` and PKCE (S256), scopes `openid email profile`, `prompt=select_account`. They are bound to the browser by the cookie `__Host-kourassa_google` (`kourassa_google` with `COOKIE_SECURE=false`; `HttpOnly`, `SameSite=Lax`, 10 minutes), which also carries the return path, the invite token (never in a URL), the join code and locale, and for a link or a re-authentication the purpose and the id of the session that asked. The cookie is cleared by a callback whose `state` matches; a wrong `state` leaves it. The ID token is verified: signature (the provider's keys, RS256), issuer, audience, `azp` when present, expiry, nonce, a non-empty `sub`. The web nginx writes no access log for the callback; its `error_log` can still record the request line on an upstream error (accepted: the code is single-use and PKCE-bound).

**Sign-in** (no invite token): the account with this `google_sub` (any kind); else, only for a **verified** email, the account with that address, which is linked then, provided Google is authoritative for the address (domain `gmail.com` or `googlemail.com`, or an `hd` claim equal to the email's domain, case aside; else `google_email_not_authoritative` and nothing is linked: link from the account page). The link is written once (`google_sub`, audit `auth.google_linked`, in the institution for a student) and announced by the email `google_linked` (fr, ar; link to `/account`); the account is recognised by `google_sub` afterwards, whatever the Google email becomes. The admin signs in by password only. Refusals as for a password: a disabled account or a staff-scheduled deletion gets no session; a student's own pending deletion is cancelled by signing in (`student.deletion_cancelled`). A student of an archived institution is not found (`google_no_account`). The callback shares the login's per-IP limit. Success: audit `auth.login` meta `method: google`; lands on the return path, else `/join?code=` with a join code (students), `/home` (students) or `/workspace`. Refusals are audited `auth.login_failed` `{reason, method: google}`.

**Unconfirmed address.** A student's account whose address was never confirmed may have been opened by someone else: when Google links it at sign-in, or from a signed-in session with an authoritative identity (that session stays), its password is removed, every session ends, open verification codes and reset links are spent, and the address is marked verified (audit `auth.account_claimed`). Likewise a password reset of a never-confirmed account removes its `google_sub`.

**Student sign-up.** An address with no account (and a verified Google email):
1. An open professor invitation for it (not accepted, revoked or expired; institution not archived; `app_email_has_open_invite` folds case with `lower()`, wider than ASCII, so it fails closed: accepted): `google_invite_pending`, no account.
2. No `join_code`: `google_need_class_link`.
3. Else the password sign-up's checks (`google_invalid_code` unless the class and institution accept the code; the sign-up per-IP limit; one account per address, a race is `google_account_changed`). The student has no password, the name from Google (else the local part; when it is a valid Arabic-script name it also fills `display_name_ar`, N-T01s, until the confirmation form of `docs/plans/NAMES.md` decision 14) and the `locale` of the start request; nothing else is asked, so the web has no form to complete. The address is verified when Google is authoritative for it; else the account is unverified, gets the usual verification email and lands on `/verify-email?returnTo=<target>`. Audit `student.signed_up` `{class, method: google}`. The class join itself stays the join page's.

**Signed-in routes** (`Self`; refused during an impersonation; the admin gets `403 google_password_only` from the two starts):

| Route | Behaviour |
|---|---|
| `POST /app/me/google/link` `{return_to?}` | `200 {url}` and the flow cookie; `429` (per account). The callback needs the same live session (else `google_failed`), a verified Google email equal to the account's (`google_unverified_email`, `google_email_mismatch`; no `hd` asked) and an identity no other account holds (`google_account_mismatch`). The request carries `login_hint` (the account email). Links and emails; when Google is authoritative the address is verified, and a never-confirmed student account is claimed ("Unconfirmed address"). Lands on `return_to` (else `/account`) with `?google=linked`; no new session. |
| `POST /app/me/google/reauth` `{return_to?}` | Only without a password (`400 has_password`) and linked (`400 not_linked`). The callback needs the same session and the account's own `google_sub` (else `google_account_mismatch`, audit `auth.reauth_failed` method google); then the session is re-authenticated (`auth.reauthenticated` method google; valid 5 minutes). Lands with `?google=reauthenticated`. The request carries `login_hint` and `max_age=0`; an `auth_time` older than those 5 minutes is refused (`google_failed`). Google does not guarantee `auth_time`, so without it this proves the browser's Google session, not a freshly typed Google password. |
| `DELETE /app/me/google` | `204` (also when not linked); `409 no_password` without a password. Audit `auth.google_unlinked`. Sessions stay. |

**Password of a Google-only account:** `POST /app/me/password` `{new_password}` after a re-authentication with Google, which it spends (`403 reauth_required`); other sessions end; `200 {sessions_ended}`, audit `auth.password_set`. The reset link also works.

`/app/me` and every account answer carry `has_password` and `google_linked`.

**Merge and purge** delete the absorbed or purged account row, and with it the Google link; the tombstone has none.

**Invitation acceptance** (`invite_token`): the Google email must be verified and equal the invited one (ASCII case aside). A new address gets a professor account with no password (email verified, `google_sub` set, name from Google, else the local part, and the Arabic-script name when Google's is a valid one, as for students; the invite's language). An existing professor gets the membership (as with `/public/invites/accept`) and is linked. The invitation token proves the address, so no `hd` is asked here. Both are signed in with the invite's org active and land on the return path, else `/workspace`. Audit `invite.accepted` meta `via: google`. The professor may set a password later (below, or the reset link). An existing professor is told of the link by email.

**Errors.** Redirect to `/login?google_error=<code>` (with `returnTo` when there was one), `/invite?google_error=<code>` for an invitation (the web keeps the invite token itself, G-T03), or the return path (else `/account`) with `google_error` for a link or a re-authentication.

| Code | Meaning |
|---|---|
| `google_failed` | Missing or expired flow, wrong state, exchange or token verification failed, internal error. |
| `google_cancelled` | The person refused at Google. |
| `google_rate_limited` | Too many attempts from this address. |
| `google_unverified_email` | Google has not verified the email. |
| `google_no_account` | A student of an archived institution. |
| `google_need_class_link` | Unknown address and no join code: ask for the class link. |
| `google_invalid_code` | The join code opens no class. |
| `google_invite_pending` | The address has an open professor invitation: use the invite link. |
| `google_account_changed` | The address got an account at the same moment: try again. |
| `google_password_only` | The platform admin. |
| `google_account_disabled` | Sign-in: the account is not active. |
| `google_email_not_authoritative` | Sign-in: an account not linked yet, and an address Google does not run (neither Gmail nor the `hd` domain). |
| `google_account_mismatch` | The account is linked to another Google identity, or this identity to another account. |
| `google_email_mismatch` | Invitation or link: the Google email is not the invited one, or the account's. |
| `invite_not_found` | Invitation: unknown link. |
| `invite_used` | Invitation: already accepted. |
| `invite_revoked` | Invitation: revoked or replaced. |
| `invite_expired` | Invitation: expired. |
| `invite_org_archived` | Invitation: the institution is archived. |
| `not_a_professor` | Invitation: the address belongs to a student or the admin. |
| `account_disabled` | Invitation: the professor's account is not active. |
| `account_changed` | Invitation: the address got an account at the same moment; open the link again. |

Tests: `internal/auth/google_test.go`, `internal/auth/google_students_test.go`, `internal/auth/google_native_test.go`, `internal/invites/google_test.go`.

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
| `POST /app/admin/professors/{accountId}/password-reset` (Platform) | `202`: the admin sends a reset link to an active professor; audit `auth.password_reset_sent`. Same rules as `POST /app/admin/accounts/{accountId}/password-reset` ("Login emails"): one a minute per account (`429`), refused for an account linked to Google (`409 google_account`). |

- Table `password_resets` (migration 00008, platform table, no RLS like `sessions`): SHA-256 of a 256-bit token, 30-minute expiry (`ResetTTL`), single use, `requested_by` (the admin, or NULL). Rows are deleted a day after expiry by the hourly session purge.
- Email `password_reset` (fr/ar): link `PUBLIC_BASE_URL/reset#<token>` (fragment, never in a log).
- Both public endpoints share a limit of 5 requests per minute per client IP (`RESET_RATE_PER_MIN`). The forgot answer never comes before 250 ms (`ForgotMinDuration`), so a known address cannot be told from an unknown one by timing.
- Students: see "Password reset" under the student accounts above.

## Login emails (admin-managed, 2026-12-12)

Code: `internal/auth/login_emails.go`, migration `00175`. The platform admin manages the addresses of a professor's or a student's account (any other kind is `404`); the account keeps one **primary address** (`accounts.email`, the signup address), which nothing removes.

- **Primary address.** The admin can change it or send it a reset link only when the account does not sign in with Google (`google_sub` set: `409 google_account`). A change ends every session and impersonation of the account, spends its open reset links and email verifications, marks the new address unverified, mails the old address a notice (`email_changed`) and, with `send_reset`, mails a reset link to the new one. Reset links: one a minute per account (`ResetCooldown`, `429`).
- **Login emails** (table `account_emails`, platform table without RLS like `password_resets`): up to 5 per account (`MaxLoginEmails`, `409 too_many_emails`), added by the admin, or from an official list when a professor confirms a match (below; `created_by` is then the professor), also for a Google account. Each signs in with **its own password** (never the address as a password, never the account's primary password). A new one has none: a link mailed to it (`login_email_added`, 72 hours) sets the first password, which also proves the address belongs to the holder (`verified_at`). Later links are ordinary reset links (`password_reset`, 30 minutes), sent by `/public/password/forgot` with the address or by the admin. Setting or resetting a login email's password ends that address's sessions only.
- **From an official list** (2026-12-16): when a professor confirms a roster match, the entry's email is added the same way (`AttachLoginEmail`, same limit and uniqueness), with **no email sent**, and as a **proposal** (`account_email_proposals`, migration 00185): the professor writes the list, so the address does not sign in, and `/public/password/forgot` sends it nothing (`app_login_email` skips it), until the student accepts it on the account page (`POST /app/me/emails/{emailId}/accept`). Refusing is the ordinary removal. Once accepted, the student sets the first password with "forgot password" (`forgotLoginEmail` mails the `login_email_added` link while the address has none). `LoginEmail.pending` marks a proposal, on the account page and the admin's view. See `docs/specs/roster.md` "Matching". The `login_email_added` email no longer names an administrator ("Cette adresse a été ajoutée à votre compte").
- **Uniqueness.** An address is one login across primary addresses and login emails, case-insensitive (`account_emails_email_key` on `lower(email)`, and triggers on `accounts` and `account_emails` that raise `23505` under an advisory lock on the address, so two writers cannot race); an address with an open invite is also taken (`409 email_taken`). Invites, student signup and Google sign-in treat a login email as an existing account.
- **Login.** `POST /app/auth/login` tries global accounts, then students, then login emails (`app_login_email`, SECURITY DEFINER): the account must be active; an unknown address or one without a password spends the same hash work and fails like a wrong password (audit `auth.login_failed`, meta `method: login_email`). The session records the address (`sessions.login_email_id`; removing the address ends its sessions).
- **The holder** sees the addresses on `/account` (security), changes a login email's password (the current one required, with the re-authentication limit and lock of `POST /app/me/password`) and removes one; the primary address has no remove action.
- **Merge and deletion.** A merged-away student's login emails go with the absorbed account; a purge deletes them with the account.

| Route | Behaviour |
|---|---|
| `GET /app/admin/accounts/{accountId}/logins` (Platform) | `200 {account: {id, kind, org_id, email, email_verified, status, google_linked, has_password}, emails: [LoginEmail]}`; `LoginEmail` is `{id, email, verified, has_password, created_at, verified_at}`. |
| `PUT /app/admin/accounts/{accountId}/email` `{email, send_reset?}` (Platform) | `200` as above. `400 invalid_email`, `400 same_email`, `409 email_taken`, `409 google_account`, `409 account_disabled`. Audit `account.email_changed` `{sessions_ended, reset_sent}`. |
| `POST /app/admin/accounts/{accountId}/password-reset` (Platform) | `202`. `409 google_account`, `409 account_disabled`, `429`. Audit `auth.password_reset_sent`. |
| `POST /app/admin/accounts/{accountId}/emails` `{email}` (Platform) | `201` as the `GET`, the link mailed. `400 invalid_email`, `409 email_taken`, `409 too_many_emails`, `409 account_disabled`. Audit `account.login_email_added`. |
| `DELETE /app/admin/accounts/{accountId}/emails/{emailId}` (Platform) | `200` as the `GET`. Audit `account.login_email_removed`. |
| `POST /app/admin/accounts/{accountId}/emails/{emailId}/password-reset` (Platform) | `202`: the first-password link while none is set, else a reset link; one a minute per address (`429`). `409 email_pending` for an address from an official list the student has not accepted. |
| `GET /app/me/emails` (Self) | `200 {primary, google_linked, emails: [LoginEmail]}`. |
| `POST /app/me/emails/{emailId}/password` `{current_password, new_password}` (Self) | `200 {sessions_ended}`: that address's other sessions end. `403 wrong_password`, `401 reauth_locked`, `409 password_not_set`, `409 password_changed`, `400 invalid_password`. Audit `auth.login_email_password_changed`. |
| `DELETE /app/me/emails/{emailId}` (Self) | `204`. Audit `account.login_email_removed`. The primary address has no id here (`404`). Also refuses a proposal. |
| `POST /app/me/emails/{emailId}/accept` (Self) | `204`: a proposed address (from an official list) signs in from now on. `404` when it is not the account's or not proposed. Audit `account.login_email_accepted`. |

Audit meta holds ids and counts only, never an address. Web: the professor page and the org's "Adresses de connexion des étudiants" page (`/admin/orgs/{id}/student-logins`) show the admin card; `/account` shows the holder's list when there is a login email. Tests: `internal/auth/login_emails_test.go`, `web/src/pages/LoginEmails.test.tsx`.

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
`auth.reauth_failed`, `auth.password_set`, `auth.login_email_password_changed`, `account.email_changed`, `account.login_email_added`, `account.login_email_removed`, `account.login_email_accepted`, `auth.google_linked`, `auth.google_unlinked`, `auth.account_claimed` and `auth.admin_seeded`, all with `org_id` NULL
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
| `POST /app/me/password` `{current_password, new_password}` | The current password is checked; a wrong one is a failed re-authentication, as `POST /app/auth/reauth`: `403 wrong_password` and audited `auth.reauth_failed`, and the `MaxReauthFailures`-th (5) within the window ends the session (`401 reauth_locked`, audited). Attempts share the re-authentication limit per account (`reauth:<id>`, `LOGIN_RATE_PER_MIN`, `429`). An account without a password sets its first one ("Google sign-in"); the new one follows the password rule (`400 invalid_password`, 10–256). The write is guarded by the hash the current password was checked against (`409 password_changed` if a reset landed meanwhile). The account's other sessions end, the impersonations it started and an admin's impersonations of it stop (audited `impersonation.stopped`, via `password_changed`); this session stays, with the same token. `200 {sessions_ended}`. Audit `auth.password_changed` `{sessions_ended}`. A student's accounts in other institutions (same address) keep their own passwords. |
| `PUT /app/me/preferences` `{locale?, theme?}` | Saves `accounts.locale` (`fr`, `ar`) and `accounts.theme` (`system`, `light`, `dark`) and sets `prefs_saved_at` (migration 00024); a field left out keeps its value (`400 invalid_locale`, `invalid_theme`). `200 {account}` as `/app/me`, which also says `prefs_saved` (false until the first save: the device's choice then wins and is saved). The login and `/app/me` answer with them, and the web app applies them at sign-in (`docs/specs/web-app.md`). |
| `PUT /app/me/name` `{first_name?, last_name?, first_name_ar?, last_name_ar?}` (older clients: `{display_name, display_name_ar?}`) | Professors only (UX12-T07s), refused under impersonation. With the parts: a pair none of whose keys is sent is kept; the Latin pair needs both; the Arabic pair is both or neither (`""` or `null` for both clears the Arabic name); the full names are composed. Without them: `display_name` is checked only when it differs, `display_name_ar` absent keeps, `""` or `null` clears; a full name they change drops its parts. Rules and codes: `profiles.md` "Name parts". `200 {account}`; audited `auth.name_changed` `{fields}` (the changed columns among `display_name`, `display_name_ar`, `first_name`, `last_name`, `first_name_ar`, `last_name_ar`; never values); an unchanged save writes nothing. |
| `PUT /app/me/pinned-sections` `{sections: [4 ids]}` | Professors only. Saves `accounts.pinned_class_sections` (migration 00122): exactly four distinct class-section ids (the class tabs except `settings`), else `400 invalid_sections`; does not touch `prefs_saved_at`. `200 {account}` as `/app/me`, whose `pinned_sections` is null until chosen (the web then shows the default four). Impersonation and students get `403`. See `class-overview.md`. |

Tests: `internal/auth/account_test.go` (`TestChangePassword`: wrong, short and missing current; after an outside change; the other sessions, the fixture's included, end and this one stays; old and new passwords; audit; impersonation and anonymous refused. `TestPasswordChangeLockout`: the 5th wrong current password ends the session, 4 failures audited, the password unchanged. `TestPreferences`: set on one device, the next login elsewhere answers with them; invalid values; a professor; an impersonation refused); `web/src/pages/AccountSecurity.test.tsx`.

**One account per email (A-T01s), archived institutions.** Intended: a student of an archived institution keeps the address. They cannot sign in or reset, and the address cannot be used to sign up elsewhere or to invite a professor.
