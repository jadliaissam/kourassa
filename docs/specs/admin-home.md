# Admin home (M0-T23)

Code: `backend/internal/adminhome` (route, cache, `Notify`), queries in `internal/db/queries/admin_home.sql`; web `web/src/pages/AdminHomePage.tsx`, `web/src/admin/home-api.ts`.

## Route
`GET /app/admin/home` (Platform, read-only transaction, `Cache-Control: no-store`):

| Part | Content | Freshness |
|---|---|---|
| `system.revision`, `system.ws_connections` | The API's sha, open sockets (`Hub.Connections`) | Live |
| `system.backup` | `null` until backups exist (M0-T22 deferred by the owner, Round 78); then `{at, bytes}` | — |
| `system.storage` | DB size (`pg_database_size`), uploaded files (count, bytes), top 5 orgs and top 5 professors by bytes, `measured_at` | Cached `CacheTTL` (60 s) per process; one measurement at a time, outside the lock |
| `onboarding` | Open invites (neither accepted nor revoked) of active orgs: `pending` and `expired` counts, and the first 10, expired first then newest | Live |
| `activity` | Active orgs, active professors, professors seen in the last 7 days (`last_seen_at`, set at sign-in), invites of active orgs accepted in the last 7 days | Live |
| `activity` (M1-T26) | `classes` (not archived, in active orgs), `students` (active accounts of active orgs), `sessions_this_week` (opened in the last 7 days), `professors_without_class` (active professors with no class in use). Read through `app_admin_activity` (SECURITY DEFINER, numbers only, migration 00033): the admin's scope reads no org's rows. | On load (no push: a check-in or a class write would have to emit to the admins) |
| `activity` (M3-T21) | `quizzes_open` (published quizzes open now, in active orgs), `attempts_this_week` (quiz attempts started in the last 7 days), `grade_publications_this_week` (publications, manual or automatic, in the last 7 days). Read through `app_admin_quiz_activity` (SECURITY DEFINER, numbers only, migration 00063). | On load |
| `audit` | The 8 newest audit entries (same shape as `GET /app/admin/audit`) | Live |

Counts and names of orgs and professors only; no student data. Only the costly aggregates are cached: the counters are cheap indexed counts, and a refetch after `admin.home_changed` must see the change that caused it.

## Live refresh
`adminhome.Notify(ctx, tx, kind)` emits the stored event `admin.home_changed` `{kind}` on the `user:` topic of every active platform admin, inside the transaction that makes the change, last, topics in sorted order (realtime.md). Callers: invite create, resend, revoke (`kind: invite`) and accept (`invite`); professor deactivate and reactivate (`professor`). Org create/archive and sign-ins (`last_seen_at`, "seen this week") do not notify (the org transactions do not expose the `pgx.Tx`; a sign-in is too frequent to be worth an event); the page refetches when opened. Notify must be its transaction's only emitter: an M1 transaction that also emits other topics takes all of them in one sorted pass. M1 adds classes and students.

The web registers `admin.home_changed` → invalidate `['admin','home']` (`home-api.ts`), so an open admin home refetches; the socket's resume/refetch rules cover reconnects.

## Web
Activity tiles; "Santé du système" (backup badge "Pas encore configurées" while `backup` is null, DB size, real-time connections, stored files, web/API shas, when sizes were measured); storage per org and professor; pending invites with one-click resend (`POST …/invites/{id}/resend`, then the home refetches) and a link to the org's invites; recent activity with a link to the full audit log. Every element has a `data-testid`; fr/ar strings.

## Tests
- `internal/adminhome/adminhome_test.go` (`TestM1Counters` also covers the quiz counters: an open quiz counted, a closed, a later and a draft one not; an attempt and a publication this week counted, older ones not): access (admin only; professor, student, impersonation 403; anonymous 401), contents (counts, archived orgs excluded, expired first, storage tops, uploads that never arrived ignored), recent audit (8, newest first, org name), storage cached for the TTL while counters stay live, `Notify` (every active admin, sorted, none for a disabled admin, none on a refused write).
- `internal/invites/invites_test.go`: acceptance emits `admin.home_changed` on the admin's topic.
- `web/src/pages/AdminHomePage.test.tsx`: render, resend and refetch, live refetch on the event through the mock socket, empty and error states.
- `e2e/tests/admin-home.spec.ts` (deployed site): the page renders. `e2e/tests/invite-accept.spec.ts` (mail catcher): an admin home left open counts the acceptance without a reload.
