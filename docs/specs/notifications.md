# Notifications (M7-T01)

Plan: `docs/plans/M7.md` (decisions 1, 2, 3, 5; task M7-T01). Code: `backend/internal/notify` (`notify.go`: the producers' helpers; `routes.go`: the bell's routes and the prune), migration `00082_notifications.sql`, queries `internal/db/queries/notifications.sql`. Producers so far: `internal/grading/publish.go`, `internal/classes/join.go`.

T01a is the server core; T01b the bell in the header (below); T01c the remaining producers, T01d the email preferences.

## Decided (M7-T01a, by the implementer; the controller may overturn)
- **Per active org.** A person's bell shows the notifications written in their active org (`org_id = app_org_id()` with `account_id = app_account_id()`). A professor in several orgs sees another org's notifications after switching to it: the links point into that org, and RLS stays one org per transaction.
- **The platform admin has none.** The routes are `Self`, so the admin is served, with empty answers (`[]`, `0`; marking `404`/`0`) and no database read. Nothing ever notifies a platform admin.
- **Impersonation reads, never marks.** The `GET`s show the impersonated account's bell (read-only transaction). The two `POST`s are writes: `403 read_only_impersonation` from the registry's guard, as every write under impersonation; nothing is marked read.
- **A second event, `notification.read`**, on the reader's own `user:` topic when a mark changes something, so the account's other tabs refresh their count (T01b).
- **Ids made in the database for the fan-out:** `app_uuid_v7()` (Postgres 17 has no `uuidv7()`), the same layout as `db.NewID`, so ids still sort by creation.

## Data
`notifications(id, account_id → accounts ON DELETE CASCADE, org_id → orgs, class_id NULL, kind, payload jsonb, created_at, read_at NULL)`, `(class_id, org_id) → classes ON DELETE CASCADE` (a class purge and a student deletion take their rows with them). `kind` is dotted lowercase (≤ 64); `payload` is a JSON object of at most 2 KB of jsonb text (the table's check). `notify` encodes it without HTML escaping, cuts every string in it (a label) to 120 runes (`notify.MaxLabel`) and refuses more than 1,536 bytes, a margin under the table's measure (jsonb's text adds a space after each `:` and `,`). A long title therefore never makes a payload fail the check and abort the action that notifies.

Indexes: `(account_id, org_id, created_at DESC, id DESC)` (the list), `(account_id, org_id) WHERE read_at IS NULL` (the count, mark all), `(created_at)` (the prune), `(class_id)` (the cascade).

Only server code writes rows (the producers through `internal/notify`). RLS (explicit policies): **select** and **update** one's own rows in the scoped org; **insert** any account's row in the scoped org (the services write for the class's students or its owner, under the org's context; the sweeper's scope is the org with no account); **no delete** for the request role. Column grants: insert names only `id, account_id, org_id, class_id, kind, payload` (`created_at` and `read_at` keep their defaults); update changes only `read_at`. No `RETURNING` on the inserts: the rows are other people's.

## Kinds and payloads (v1.4 so far)
The payload holds ids and short labels taken at write time; never a grade, a score, a name of another student or free text. The web builds the sentence (fr/ar) from `kind` + payload and links from the ids.

| Kind | To | Payload | Written by |
|---|---|---|---|
| `grades.published` | each active student a publication tells (one per publication action, not per column; the manual publish and the automatic release `grading.publish_due`) | `{class, class_title, publication, columns}` (`columns`: how many) | `grading.publish` |
| `join.requested` | the class's owner, once per request (asking again after a rejection is a new request; an automatic join is not a request) | `{class, class_title, member}` | `classes.join` |
| `join.approved`, `join.rejected` | each decided student whose account is active (one suspended or pending deletion is decided and emailed as before, with no bell) | `{class, class_title}` | `classes.decide` |

All carry `class_id`. T01c adds the quiz/lab opened, content released, extensions and lab feedback kinds; T02 `announcement.*`; T07 the absence alerts.

## Writing (`notify`)
In the action's transaction, two steps:
1. `notify.Accounts(ctx, q, org, class, accounts, kind, payload, except)` (one `INSERT … SELECT` over `unnest`; duplicates and `except` dropped; at most 2,000) or `notify.ClassStudents(ctx, q, org, class, group, kind, payload, except)`: one `INSERT … SELECT` over the class's **active** members whose account is **active** (in `group` when given), never `except` (the actor; `uuid.Nil` for the sweeper). Pending, rejected and removed members get nothing. Both return the recipients, sorted.
2. `notify.Tell(ctx, q, recipients, kind)`: `notification.created` (`{kind}`) on each recipient's `user:{id}` topic through `realtime.EmitEach` (a fixed number of statements). **Last in the transaction**, and with the transaction's other events in sorted topic order: right after an `EmitEach` over the same recipients (grades), or per topic inside the sorted `Emit` loop (join).

A 300-student fan-out is one insert and two statements of events; its NOTIFY falls back to `*` (over 7,900 bytes, `realtime.md`).

## API
Any signed-in account (`authz.Self`), on its own notifications in its active org. `Cache-Control: no-store`.

| Route | |
|---|---|
| `GET /app/notifications?before=&limit=` | `{notifications: [{id, kind, class_id, payload, created_at, read_at}], next}`, newest first, keyset on `(created_at, id)`; `limit` 1–50 (default 20; else `400 bad_limit`); `before` is the previous page's `next` (`400 bad_cursor`); `next` is `""` at the end |
| `GET /app/notifications/unread-count` | `{unread}`, exact up to 100 (100 means "100 or more"; the bell shows "99+") |
| `POST /app/notifications/{id}/read` | `{marked: 1}`, or `0` when already read; another person's, another org's or an unknown id `404 not_found` |
| `POST /app/notifications/read-all` | `{marked: n}` |

Marking read is not audited (a preference-like action on one's own data, `audit.md`).

## Retention
Sweeper task `notifications.prune` (hourly): `app_prune_notifications(before, limit)` (a definer) deletes rows older than 90 days, 5,000 per statement, up to 20 statements per run. The function never deletes a row younger than 90 days, whatever `before` the caller passes.

## The bell (T01b)
Code: `web/src/app/NotificationBell.tsx` (the button and panel), `notification-kinds.ts` (icon, sentence and link per kind), `notifications-api.ts` (queries, marks, live events); mounted by `SignedInShell` in `-topbar-actions` for students and professors, never for the platform admin (no request either).
- **Badge:** `GET …/unread-count`; nothing at 0, the number up to 99, then "99+". The button's name carries the count ("Notifications, 3 non lues", "plus de 99" at 100; Arabic plural forms).
- **Panel:** a non-modal `role="dialog"`; a popover at the bell from 640 px, a full-width sheet under the header on phones (it scrolls inside, under the banner when impersonating). The list loads when the panel opens (`useInfiniteQuery`, 20, "Voir plus" with `next`); loading, error with retry, empty state. Each item: icon per kind, the sentence (fr/ar, the class title isolated with FSI/PDI), `fmt.relative` time, unread styling and a "Non lue" dot.
- **Opening an item** marks it read (`POST …/{id}/read`, unread only) and goes to its place, by the account's kind:
  - `grades.published` (student): `/home/grades#grades-class-{class}` (the class's section of the Grades tab, scrolled to; never a column);
  - `join.requested` (professor): `/workspace/{active org}/classes/{class}` (the Overview holds the join queue);
  - `join.approved` (student): `/home/classes/{class}`;
  - `join.rejected` and any kind the web does not know: no link, only marked read. An unknown kind reads "Du nouveau en {class}" or "Nouvelle notification", so T01c/T02/T07 kinds show before the web learns them.
- **"Tout marquer comme lu"** (`POST …/read-all`) while something is unread.
- **Live:** `notification.created` and `notification.read` invalidate `['notifications']` (the count; an open list refetches, a closed one is marked stale). Another tab's reads clear the badge.
- **Impersonation** (`impersonator_id`): the list shows with a "Lecture seule" line; no mark-all, and opening an item navigates without any `POST`.
- **Org switch:** the queries sit outside `['me']`, so `switchOrg` (and `switchIdentity`) drops them and the bell reads the new org.
- **Keyboard:** the button toggles the panel (`aria-expanded`, `aria-controls`); the panel takes the focus; Tab and ArrowUp/Down, Home, End reach the items; Escape closes and returns the focus to the button; a click or focus outside closes.
- **Test ids:** `{shell}-topbar-bell` (+ `-badge`, `-panel`, `-panel-title`, `-mark-all`, `-read-only`, `-list`, `-item-{id}` with `data-kind` and `data-unread`, its `-text`, `-time`, `-dot`, `-more`, `-loading`, `-error`, `-retry`, `-empty`).
- Tests: `web/src/app/NotificationBell.test.tsx` (badge and 99+, each kind in fr and ar, mark read and navigate per kind, more, mark all, impersonation posts nothing, live events, org switch, keyboard, error and empty, no admin bell). Checked live on the local stack (a student's badge updated on a real publication, phone fr/ar and the professor's desktop popover).

## Open
- **A withdrawn publication** (`gradebook/unpublish`) leaves its earlier `grades.published` row in place. T01b links that kind to the class's grades page, never to a column, so the link still holds.
- **Data rights:** notifications enter the student's export in T08 (decision 11). A deletion and a class purge already remove them (cascade).
- **Other orgs (decided in T01b):** no hint for unread notifications in a professor's other orgs. It needs a cross-org count, which RLS (one org per transaction) does not give for free; the bell refetches after a switch. Revisit if professors ask.
- **T02** adds a producer-level fan-out test (an announcement to a group reaches only that group's active students), on top of `ClassStudents`' own tests.

## Tests
`internal/notify/notify_test.go`: own-only (another's id 404 through `RunIDOR`, the list never shows another's or another org's), the admin's empty answers, impersonation (reads, marks refused, nothing changed), keyset paging (ties on `created_at`), the limits, the capped count, read and read-all with their `notification.read`, the class fan-out (active students only, the group, the actor excluded, an account pending deletion excluded, another class untouched), 300 students in one statement and the `*` fallback, the payload bounds (a 204-rune `<&`-heavy title cut to 120 runes and stored; the worst case under the bound accepted by the table), the prune (90 days, the clamp, batches), RLS (own rows only, `read_at` only, no `created_at`/`read_at` on insert, insert in the scoped org only). `internal/db/rls_test.go`: the cross-tenant case. Cascades: `internal/attendance/purge_test.go` (a class purge removes its notifications), `internal/attendance/deletion_test.go` (a student deletion removes theirs). Producers: `internal/grading/publish_test.go` (each told student: one notification and one `notification.created` per publication, the payload without a score; the automatic release), `internal/classes/join_test.go` (the owner per request, not on an automatic join; each decision's student, active accounts only; never the actor). `internal/server/server_test.go`: the routes' access classes.
