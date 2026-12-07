# Professor invites (M0-T12)

Code: `backend/internal/invites`, migration `00007_invites.sql`, queries `internal/db/queries/invites.sql`, email template `internal/mailer/templates/invite/`; web `web/src/admin/invites-api.ts`, `web/src/pages/InvitesPage.tsx`. Accepting an invite (account creation, membership) is M0-T13.

## Data
- `invites(id, org_id, email, locale, token_hash, expires_at, accepted_at, revoked_at, invited_by, replaces, created_at)`; standard org RLS. The admin works in a scope set to the org in the URL (like academic years).
- The link token is 256 random bits (base64url); only its SHA-256 is stored. Links expire after 7 days (`invites.TTL`).
- At most one **open** invite (neither accepted nor revoked) per org and address (`invites_open_email_key`, case-insensitive). An expired open invite is replaced when the address is invited again.
- The person opening a link has no session: `app_invite_by_token(p_hash)` is a `SECURITY DEFINER` function (`search_path = pg_catalog, public, pg_temp`) that returns that one invite and its org's name; `EXECUTE` is granted to `kourassa_app` only. It runs as the table owner, which a superuser is anyway; the `invite_token_lookup` policy (`FOR SELECT TO` the migrating role) keeps it working if the owner is ever a plain role, since FORCE RLS applies to the owner.

## API
| Route | Access | Behaviour |
|---|---|---|
| `GET /app/admin/orgs/{orgId}/invites?status=open\|all` | Platform | Newest first, at most 200. `status` per row: `pending`, `expired`, `accepted`, `revoked`. No token is ever returned. |
| `POST …/invites` `{email, locale?}` | Platform | `201`. Sends the email (job queued in the same transaction). Language: the professor's own if they have an account, else `locale`, else the org's default. |
| `POST …/invites/{id}/resend` | Platform | Revokes the invite and creates a new one with a new token (`replaces` = old id), sends the email again: **the old link stops working**. |
| `POST …/invites/{id}/revoke` | Platform | Revokes; the link stops working. |
| `POST /public/invites/lookup` `{token}` | Public | `200 {invite: {org_name, email, locale, expires_at, org_logo_url, org_banner_url}}` (the media URLs since MD-T01s, `null` when unset; [`files.md`](files.md) "Logos and banners"); `404 invite_not_found`; `410 invite_expired`, `invite_revoked`, `invite_used`, `invite_org_archived`. `no-store`. At most 30 lookups per minute per client IP by default (`INVITE_LOOKUP_RATE_PER_MIN`, 1–10000, M8-T06b; `scripts/e2e-local.sh` sets 1000 for the suite's many invites from one IP) (`429 rate_limited`). Proxied by nginx and Vite under `/public/` (`scripts/smoke.sh` checks it). |
| `/invite` page (MD-T03) | Shows `org_banner_url` and `org_logo_url` above the form; a failed re-read of the lookup keeps the form. |

Errors on create: `400 invalid_email` (a plain address), `400 invalid_locale`, `409 already_member` (an active member of this org), `409 not_a_professor` (the address is the platform admin's, or a student's in any institution, which is never said: the person needs another address; A-T01s, one account per email, checked for students through `app_email_is_student(email)`, SECURITY DEFINER, yes or no only), `409 account_disabled` (a professor account that is not active), `409 invite_pending` (a live open invite exists: resend it), `409 org_archived`. Resend runs the same account checks and picks the account's current language. Resend/revoke of an accepted or revoked invite: `409 invite_closed`.

Audit: `invite.created` (meta `existing_account`, `replaces` when an expired invite was replaced), `invite.resent` (meta `replaces`), `invite.revoked`. No address in meta.

## Email
Template `invite` (fr/ar, HTML + text): org name, an "Accepter l'invitation" button to `PUBLIC_BASE_URL/invite#<token>` (the token is in the fragment, so it never reaches an access log or a `Referer`; the page posts it to the lookup), the expiry (org time zone, `dd/mm/yyyy HH:MM`). `PUBLIC_BASE_URL` must be the public https origin when `MAILER=smtp`. The mailer now refuses to enqueue a template whose `mailer.RequiredData` keys are missing, so no email can go out with `<no value>`. The token sits in the job payload until the email is sent (jobs are deleted when done; a dead job keeps it until `PruneDead` removes it).

## Web (owner navigation rule)
Org page → "Professeurs invités" → `/admin/orgs/$orgId/invites`: filter open/all, invite dialog (the org's default language preselected) → the list without filters; per open row: Resend (stays), Revoke with confirmation → the list without filters.

## Production check
There is no Playwright journey that creates invites: each one sends a real email through the production SMTP account, after every deploy and nightly. The flow is covered by the Go tests (email queued, link states, resend/revoke) and Vitest; delivery was checked by hand once (see ROADMAP M0-T12).

## Acceptance (M0-T13)
`POST /public/invites/accept {token, first_name?, last_name?, first_name_ar?, last_name_ar?, password?}` (an older client: `display_name?`, `display_name_ar?` instead of the parts) (Public, rate-limited with the lookup: one `INVITE_LOOKUP_RATE_PER_MIN` budget per IP, 30/min by default). The lookup also returns `has_account` (the address already has a global account).
- A first read-only lookup gives the org and whether a password is needed; a new password is hashed **outside** the transaction (argon2id is slow on purpose).
- The write transaction runs in the invite's org scope (`Role: professor`, no account): it looks the token up again, locks the row with `GetInviteForUpdate` and re-derives the status, then:
  - **no account:** creates a professor account (`email_verified_at` = now: the link reached the inbox; names per package `names` (`docs/specs/profiles.md`, N-T01s): `display_name` Latin-script, required, `400 invalid_display_name` when empty, over 200 code points or with a hidden character, `name_not_latin`; `display_name_ar` optional, `invalid_name_ar`, `name_ar_not_arabic`; with the parts (NM-T01s) the account stores `first_name`, `last_name` and the optional Arabic pair with the composed full names, errors per part as in `profiles.md` "Name parts" (`invalid_display_name` stays the single field's code); password per `auth.ValidatePassword`), adds the membership, signs the professor in with that org active (`StartSessionInOrg`, session cookie) → `{result: "signed_in", org_id}`;
  - **existing professor:** never touches the account (no password is set over it); adds the membership or re-activates a disabled one (upsert) → `{result: "sign_in", org_id}`; they sign in as usual;
  - non-professor or disabled account (a student who signed up after the invite included) → `409 not_a_professor` / `account_disabled`; an account that appeared or vanished between the two looks → `409 account_changed`;
  - marks the invite accepted; audit `invite.accepted` (meta: account id, `new_account`).
- Errors of the link itself are those of the lookup (`404`, `410 invite_expired|invite_revoked|invite_used|invite_org_archived`).

Web: `/invite#<token>` (public) reads the token from the fragment, adopts the invite's language when the visitor has not chosen one, then shows a name + password form (new address) or a "Rejoindre" button (existing account). After accepting, a new professor lands in `/workspace/<org>` signed in; an existing one goes there if already signed in as that address, else to `/login?returnTo=/workspace/<org>`.

## Testing with a mail catcher
`MAILER=dir` with `MAILER_DIR=<dir>` writes each email as a JSON file (mode 0600) instead of sending it: for development and the end-to-end tests only. `e2e/tests/invite-accept.spec.ts` (accept, join a second org, switch) reads the invite links from it and runs only when `E2E_MAIL_DIR` points at that directory; against production (real SMTP) it is skipped, and the acceptance is checked by hand with a real mailbox.

## Notes kept from M0-T12 for the acceptance
- Call `invites.Lookup(ctx, tx, token, now)` inside the acceptance's write transaction, then lock the row with `GetInviteForUpdate` in the scope of the returned org and re-derive its status there; a lookup's result is valid only for its own transaction.
- Accepting for an existing professor adds the membership, or re-activates a `disabled` one (an upsert on `(org_id, professor_id)`), and sets `accepted_at`. Rate-limit the acceptance POST like the lookup.

