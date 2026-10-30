# Read-only impersonation (M0-T20)

Code: `backend/internal/auth/impersonation.go` (reauth, start, stop), the guard in `internal/authz` (`docs/specs/authz.md`), migration `00012_impersonations.sql`; web `web/src/auth/impersonation-api.ts`, `web/src/app/ImpersonationBanner.tsx`, the professor page (`web/src/pages/ProfessorsPages.tsx`). Tests: `internal/server/impersonation_test.go` (the suite), `internal/realtime/hub_test.go` (`TestImpersonationRefusesEveryWriteType`), `internal/authz/authz_test.go` (`TestReadThatWritesRefusedDuringImpersonation`), `web/src/pages/Impersonation.test.tsx`, `e2e/tests/impersonation.spec.ts`.

Impersonation is the platform admin's only way to see academic data (ROADMAP 2.3): the admin acts as one professor in one org, read-only, with a reason, after re-authenticating, under a banner, audited at start and stop.

## API
| Route | Behaviour |
|---|---|
| `POST /app/auth/reauth` `{password}` (Self) | The signed-in account confirms its password: `sessions.reauthenticated_at = now`, audit `auth.reauthenticated` (meta `session`, `method`). `204`; `403 wrong_password` (audited `auth.reauth_failed`; not 401, the session is fine); `400 no_password` for an account without one; the login rate limit, keyed by account. Refused while impersonating (a write). |
| `POST /app/admin/impersonations` `{account_id, org_id, reason}` (Platform) | Needs a re-authentication of **this session within the last 5 minutes** (`auth.ReauthWindow`, Round 66) and spends it, else `403 reauth_required`. Reason: trimmed, 1–500 characters, no control characters (`400 invalid_reason`). Target: an active professor (`409 account_disabled`) with an active membership in an org that is not archived (`404 not_found` otherwise, students and admins included). Creates an impersonation session (`account_id` = the professor, `impersonator_id` = the admin, `active_org_id` = the org) ending with the admin's own session, an `impersonations` row (holds the reason) and audit `impersonation.started` (org set, actor the admin, target the professor, meta `impersonation`, `session`). Answers `200 {account}` like `GET /app/me`, with `impersonator_id` set. A refusal rolls back, so the re-authentication is not spent. |
| `POST /app/auth/impersonation/stop` (Self, the only route on the impersonation write allow-list) | Ends the impersonation session, audit `impersonation.stopped` (meta `session`, `via: "stop"`), and restores the admin's own session: `200 {account}` (the admin), or `204` when that session is gone (sign in again). `409 not_impersonating` outside an impersonation. |
| `GET /app/me` | `impersonator_id` (null outside an impersonation): the web app shows the banner. |

**Cookies.** Start replaces `kourassa_session` with the impersonation token and parks the admin's own token in `kourassa_admin_session` (httpOnly, `SameSite=Strict`, `Path=/app/auth/`, so only stop and logout receive it). Stop puts it back if it still resolves to the same admin's live session; a parked token of anyone else is ignored. **Logout** during an impersonation ends both sessions; the impersonation end is audited `impersonation.stopped` with `via: "logout"` (actor the admin, not the professor).

**Lifetime.** The impersonation session expires with the admin's session (12 h fixed) and never slides. It also ends when the admin's sessions end ("sign out other devices", a password reset of the admin) and when the professor is deactivated or resets their password (M0-T16/T14 queries already cover `impersonator_id`). It is not listed among the professor's devices.

**Google re-authentication (M0-T15).** `auth.Service.MarkReauthenticated(ctx, actor, "google")` is the hook: the Google callback calls it after an OIDC round trip with `prompt=login` / a fresh `auth_time`, then the start route works unchanged.

## Enforcement
- **Academic reads only inside impersonation.** Academic routes are `authz.Academic`/`Professor`/`Student`, which the `platform_admin` kind never passes (403 before the handler); the impersonation session acts as the professor kind, in the org's scope with the professor's role (never `platform_admin`), so it reads exactly what the professor reads.
- **Writes.** `authz.Guard` refuses every mutating REST route and every WS message type with `Write` for an impersonating actor (`403 read_only_impersonation`), except those registered with `AllowDuringImpersonation()` / `ImpersonationWrite` (stop only). `authz.Authorize` refuses `Create/Update/Delete` too.
- **Reads that write.** The actor's scope opens a `READ ONLY` transaction; a write Postgres refuses there (SQLSTATE 25006) is logged as an error and answered `403 read_only_impersonation` by both `httpx.Handle` and the WS dispatcher, never a 500 or an executed write.
- The support session's own records (the session row, the audit rows) are written in the admin's scope (`platform_admin`, the impersonated org), never the impersonation's.

## Data
- `sessions.reauthenticated_at timestamptz` (nullable): last re-authentication on the session; spent by a start.
- `impersonations(id, admin_id, account_id, org_id, session_id, reason ≤ 500, started_at)`: no foreign keys (kept like the audit log), RLS `admin_only` (`app_role() = 'platform_admin'`), insert and select only. The reason is free text typed by the admin, which `audit_log.meta` must not hold; audit rows point to this row.

## Web
- Professor page (`/admin/professors/$professorId`): "Consulter son espace" on each active membership in an org that is not archived (active professors only). The dialog asks the reason (hint: kept with the audit log) and the admin's password; it calls reauth then start and opens `/workspace/$orgId`. Errors: wrong password, re-authentication needed, invalid reason, unavailable target.
- Banner (`impersonation-banner`, root layout above every page, sticky, warning colors, `role="status"`): "Lecture seule. Vous consultez l'espace de <name>" and "Revenir à mon compte", which stops and opens the professor's admin page (login when the admin session is gone).
- A refused write shows "Lecture seule : rien ne peut être modifié pendant une consultation." (`errors.readOnlyImpersonation`). The audit filter has the family "Consultations en lecture seule" (`impersonation.`).
- Identity switches (login, logout, start, stop) drop every cached query but update `/me` in place, so the banner, mounted across the switch, follows it.

## Not in M0
- Impersonating students (M1, with student accounts); the start route accepts professors only.
- Showing the reason in the audit view (it is in `impersonations`, readable by the admin role).
- Notifying the impersonated account, auto-expiry shorter than the admin session (Round 19: not selected).
