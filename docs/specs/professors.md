# Professor accounts and the audit log (M0-T16)

Code: `backend/internal/professors` (directory, status, audit view), auth's admin reset (`docs/specs/auth.md`), migration `00009_admin_reads.sql`; web `web/src/admin/professors-api.ts`, `web/src/pages/ProfessorsPages.tsx`, `AuditPage.tsx`.

## API (all `authz.Platform`)
| Route | Behaviour |
|---|---|
| `GET /app/admin/professors?q=&status=all\|active\|disabled&cursor=&limit=` | Global professor accounts, keyset on `(lower(email), id)`, 50 per page; `q` is a case-insensitive substring of the email or of either name version (`display_name`, `display_name_ar`; N-T03s) (LIKE wildcards escaped; at most 100 characters). Each professor (list and page) has `alt_name`: the name version not shown in the request's language, or `null`. |
| `GET /app/admin/professors/{id}` | `{professor, orgs, invites}`: memberships with org name/archived and membership status; open invites for the professor's address in every org (expired ones flagged). |
| `POST …/{id}/deactivate` | Status `disabled`; **every session of the professor ends at once** (and impersonations they started); login is refused for a disabled account (`auth`), and so is any surviving request. Audit `professor.deactivated` (meta `sessions_ended`). Their open quizzes close within 5 s (M3-T19b, `docs/specs/quizzes.md`, A deactivated professor). Idempotent: one conditional update, so concurrent requests change and audit once. A session start re-reads the status under a share lock, so a login (or invite acceptance) that verified the password before the deactivation committed starts no session. `409 pending_deletion` for an account being deleted. |
| `POST …/{id}/reactivate` | Status `active` (ended sessions stay ended). Audit `professor.reactivated`. `409 pending_deletion` likewise. |
| `GET /app/admin/audit?org=&actor=<email>&action=<prefix>&from=&to=&cursor=&limit=` | Newest first, keyset on `(at, id)`, 50 per page; `from`/`to` are RFC 3339 instants (`to` exclusive); `action` is a prefix (`invite.` matches every invite action); an unknown actor email gives an empty page. Each entry carries the org name and the actor's email/name when the actor is a global account. |

The admin reads invites across orgs through the `invites_admin_read` policy (ROADMAP 2.3 lists invites among the admin's tables); invite writes stay in the URL-org scope of the invite routes. `audit_log_actor_at_idx` serves the actor filter.

## Web
- Admin navigation: Accueil · Établissements · **Professeurs** · **Journal**.
- `/admin/professors`: search (submitted) and status filter in the URL (`?q=&status=`), "Afficher plus".
- `/admin/professors/$professorId`: status badge; "Envoyer un lien de réinitialisation" (active accounts); "Désactiver" with a confirmation, or "Réactiver" — the page stays (an edit, owner rule); orgs table; pending invites with "Renvoyer" (the org's invite resend; disabled with the account).
- `/admin/audit`: filters (org, actor email, action family, from/to days in the app's time zone, the one the rows are shown in, the "to" day included), table (date, action, org, actor, target and meta compacted), "Afficher plus".
- Class read-only effects of a disabled professor are wired in M1-T22.
