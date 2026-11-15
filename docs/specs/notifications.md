# Notifications (M7-T01)

Plan: `docs/plans/M7.md` (decisions 1, 2, 3, 5; task M7-T01). Code: `backend/internal/notify` (`notify.go`: the producers' helpers; `routes.go`: the bell's routes and the prune), migrations `00082_notifications.sql`, `00083_notification_producers.sql`, `00084_notification_prefs.sql`, queries `internal/db/queries/notifications.sql`. Producers: `internal/grading/publish.go`, `internal/classes/join.go` (T01a); `internal/quizzes/windows.go` and `quizzes.go`, `internal/labs/opened.go`, `labs.go`, `extensions.go`, `feedback.go`, `internal/attendance/attendance.go` (a session's opening), `internal/materials/materials.go`, `internal/assignments/extensions.go` (T01c).

T01a is the server core; T01b the bell in the header (below); T01c the remaining producers; T01d the email preferences, split into T01d1 (server: preferences, routes, the emails; below) and T01d2 (the settings screens).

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

## Kinds and payloads (v1.4)
The payload holds ids and short labels taken at write time; never a grade, a score, a name of another student or free text. The web builds the sentence (fr/ar) from `kind` + payload and links from the ids.

| Kind | To | Payload | Written by |
|---|---|---|---|
| `grades.published` | each active student a publication tells (one per publication action, not per column; the manual publish and the automatic release `grading.publish_due`) | `{class, class_title, publication, columns}` (`columns`: how many) | `grading.publish` |
| `join.requested` | the class's owner, once per request (asking again after a rejection is a new request; an automatic join is not a request) | `{class, class_title, member}` | `classes.join` |
| `join.approved`, `join.rejected` | each decided student whose account is active (one suspended or pending deletion is decided and emailed as before, with no bell) | `{class, class_title}` | `classes.decide` |

| `quiz.opened` | the class's active students, once per publication: when the window is announced opened (`window_announced`; by hand at a publish already open, or the sweeper `quizzes.announce_windows` at `opens_at`). A close moved (`reannounce`) does not notify again | `{class, class_title, quiz, quiz_title}` | `quizzes.announce` |
| `lab.opened` | the class's active students (a live lab whose session has a group: that group), **once** per lab (`labs.opened_notified_at`, claimed by `ClaimLabOpening`): when they first see it open: opened by hand (a normal lab with no opening date or one past; a live lab whose session is open), its date moved into the past, its opening date coming (sweeper `labs.announce_openings`, 30 s), or its session opening (`attendance.open`) | `{class, class_title, lab, lab_title}` | `labs.NotifyOpened` |
| `content.released` | the class's active students, one per release action of a section or chapter that they see now (a chapter under a hidden section tells nothing: the section's release tells later); by hand or the sweeper `materials.release_due` | `{class, class_title, section, section_title}` | `materials.notifyReleased` |
| `quiz.extension` | the student (active member, active account), when the extra time is set to a new non-zero length on a published quiz; a removal tells nothing | `{class, class_title, quiz, quiz_title, minutes}` | `quizzes.setExtension` |
| `assignment.extension` | the student (active account), when granted or moved on an assignment they see (open, past its opening); a removal tells nothing | `{class, class_title, assignment, assignment_title, until}` | `assignments.setExtension` |
| `lab.extension` | the student (active account), when a reopen is granted or moved on a lab they see now; a removal tells nothing | `{class, class_title, lab, lab_title, until}` | `labs.setExtension` |
| `lab.feedback` | the submission's student (active member, active account, still in a live lab's session group), when a mark is given, its status changes or it marks a newer answer; a comment-only edit, a removal tell nothing; never the mark nor the comment | `{class, class_title, lab, lab_title, exercise, exercise_title}` | `labs.setFeedback` |

All carry `class_id`. T02 adds `announcement.*`; T07 the absence alerts.

**Decided (T01c, by the implementer):** a lab is told once in its life (reopening a closed lab, or a draft → open → draft → open round, does not tell again), and the labs already visible before migration 00083 count as told (no burst of old news). A quiz is told once per publication (unpublish and publish again tells again, as its window is announced again). Removals and shortened extensions that end the student's access tell through the existing `*.extension` stored events only, with no bell row. The sweepers (`uuid.Nil` actor) look across orgs only through definers that return ids (`app_due_lab_openings`) or labels plus a visibility flag (`app_release_notice`, since `course_sections` has owner RLS and the sweeper has no account).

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
  - `quiz.opened`, `quiz.extension`, `content.released`, `assignment.extension` (student): `/home/classes/{class}`;
  - `lab.opened`, `lab.extension`, `lab.feedback` (student): `/home/classes/{class}/labs/{lab}` (the class without a lab id);
  - `join.rejected` and any kind the web does not know: no link, only marked read. An unknown kind reads "Du nouveau en {class}" or "Nouvelle notification", so T02/T07 kinds show before the web learns them.
  - The T01c sentences carry the thing's title (`{item}`: quiz, lab, section or assignment title), isolated like the class's.
- **"Tout marquer comme lu"** (`POST …/read-all`) while something is unread.
- **Live:** `notification.created` and `notification.read` invalidate `['notifications']` (the count; an open list refetches, a closed one is marked stale). Another tab's reads clear the badge.
- **Impersonation** (`impersonator_id`): the list shows with a "Lecture seule" line; no mark-all, and opening an item navigates without any `POST`.
- **Org switch:** the queries sit outside `['me']`, so `switchOrg` (and `switchIdentity`) drops them and the bell reads the new org.
- **Keyboard:** the button toggles the panel (`aria-expanded`, `aria-controls`); the panel takes the focus; Tab and ArrowUp/Down, Home, End reach the items; Escape closes and returns the focus to the button; a click or focus outside closes.
- **Test ids:** `{shell}-topbar-bell` (+ `-badge`, `-panel`, `-panel-title`, `-mark-all`, `-read-only`, `-list`, `-item-{id}` with `data-kind` and `data-unread`, its `-text`, `-time`, `-dot`, `-more`, `-loading`, `-error`, `-retry`, `-empty`).
- Tests: `web/src/app/notification-kinds.test.ts` (the T01c kinds: fr/ar sentences with the item, icons, student links, none for a professor); `web/src/app/NotificationBell.test.tsx` (badge and 99+, each kind in fr and ar, mark read and navigate per kind, more, mark all, impersonation posts nothing, live events, org switch, keyboard, error and empty, no admin bell). Checked live on the local stack (a student's badge updated on a real publication, phone fr/ar and the professor's desktop popover).

## Email (T01d1)
Code: `internal/notify/email.go` (categories, the emails), `prefs.go` (routes); template `internal/mailer/templates/notification/` (fr/ar).

**Categories** (`notification_prefs.category`), each a per-account email switch, **all off by default** (owner, 2026-11-15, M7-T01d3; ROADMAP §2.9 rule 12); the bell always gets everything:

| Category | Emails | Who sets it |
|---|---|---|
| `announcements` | `announcement.*` (T02) | students |
| `grades` | `grades.published` (the org's `grade_email_enabled` still wins) | students |
| `absence` | `absence.*` (T07); for a student also the justification decisions (`justification_approved`/`_rejected`) | students, professors |
| `activity` | `quiz.opened`, `lab.opened`, `content.released`, `quiz.extension`, `assignment.extension`, `lab.extension`, `lab.feedback` | students |
| `join_decisions` | `join.approved`/`join.rejected` (templates `join_approved`/`join_rejected`) | students |
| `join_requests` | `join.requested` | professors |

Not notifications, never opt-out: invite, password reset, email verification and institutional-email codes, the account-deletion confirmation, the notice before an archived class is purged (`class_purge_notice`, always to an active owner: a warning before data is lost; owner, 2026-11-15, M7-T01d3a; 00085's check still allows `purge_notices`, unused, for a later contract step); the contact and feedback forms go to the platform inbox. The platform admin has no category. T01d4 adds the professor's per-class switches for the student categories.

**Data:** (00084; 00085 widens the check and makes `app_email_default` false for all) `notification_prefs(account_id → accounts ON DELETE CASCADE, category, email, updated_at)`, PK `(account_id, category)`; a missing row is the default (`app_email_default(category)` in the database, `notify.DefaultEmail` in Go; a test keeps them equal). RLS: own rows only (`account_id = app_account_id()`), select/insert/update `email`; no delete; plus `prefs_lookup` for the table's owner, so the definer still reads the switches if the owner is ever a plain role (as `read_only_lookup`, 00030). Per account, not per org: a student account belongs to one org; a professor's switches cover all their orgs.

**Sending:** `notify.Accounts`/`ClassStudents` queue the email of the kinds of `activity`, `join_requests` (and later `announcements`, `absence`) in the action's transaction, after the rows: `EmailRecipients` (the definer `app_email_wanted(ids, category)` returns which recipients want it, ids only; joined with `accounts` under the caller's RLS for the address and language, active accounts only), then `EnqueueEmails`, one `send_email` job per recipient in one statement (the recipients looked up in chunks of 2,000, the definer's bound) (payloads checked by `mailer.Check`, the same check as `mailer.Enqueue`). A 300-student fan-out is three statements (insert, recipients, jobs). `grades.published` keeps its own template (`grading.publish`), now filtered by `notify.EmailWanted(…, grades)` after the org's switch; `grade_publications.emails` counts what was sent.

**The email** (`notification`, data `{kind, class, item, url}`): one sentence per kind (fr/ar, the recipient's language), the class and item titles (as stored, cut to 120 runes), a button to the same place as the bell: the student's class (`/home/classes/{class}`) or lab (`…/labs/{lab}`); the join request to `/workspace/{org of the notification}/classes/{class}`, whatever org the professor has active. Never a grade, a date, the feedback's mark or comment, or another student's name. The footer says the email follows the person's notification preferences. Links use `PUBLIC_BASE_URL` (`notify.SetBaseURL` at startup).

**API** (`authz.Self`, own account, `Cache-Control: no-store`; not audited, a preference on one's own data):

| Route | |
|---|---|
| `GET /app/notifications/prefs` | `{prefs: [{category, email, default}]}`, the account's categories in display order (student: announcements, grades, absence, activity; professor: join_requests, absence; admin: `[]`) |
| `PUT /app/notifications/prefs` | `{category, email}` → the same answer; a category the account does not have (or the admin) `400 bad_category`; `email` missing `400 bad_email`; under impersonation `403 read_only_impersonation` |

**Data rights:** a deletion removes the preferences (cascade, `internal/attendance/deletion_test.go`); the student's export gains them in T08 (decision 11).

**Tests:** `internal/notify/email_test.go` (the routes: categories per kind, defaults, set, one row per category, bad category/email, impersonation reads and never writes, RLS own rows; the defaults equal in Go and SQL; the emails: activity only for those who turned it on, active accounts, the recipient's language, the data and link, both languages render with the item and the escaped class; grades and join decisions not sent here; the join request off by default then on, linking into the org), `notify_test.go` (300 students: 300 notifications and 300 emails in three statements), `internal/grading/publish_test.go` (grades email off or never set: the bell and the event, no email), `internal/classes/join_test.go` (join decisions on: emailed; left off: none), `internal/attendance/justifications_test.go` (absence on: emailed; turned off: none), `internal/attendance/purge_test.go` (the purge notice sent with no preference row), `e2e/tests/gradebook.spec.ts` (the student turns grades on in "Me", then gets the email), `internal/db/scopelint_test.go` (account-scoped tables). The screens (T01d2): `web/src/app/EmailPrefs.test.tsx` (a student's four switches and a professor's two from the server, a change saved, the admin's section absent and never fetched, read-only under impersonation, a refused save restored with a toast, an older slower answer never undoing a newer switch).

**The screens (T01d2):** `web/src/app/EmailPrefs.tsx` on `/account` (the student's "Me" tab, the professor's account page from the user menu): one switch (`role="switch"` checkbox, label + hint, fr/ar `emailPrefs.*`) per category in the server's order; a change is optimistic, only the latest answer is applied and the list is read again once it settles; an error restores the server's value with a toast. Under impersonation the switches are disabled with a read-only hint. The platform admin has no section. testids `account-email-prefs[-title|-hint|-list|-loading|-error]`, `account-email-pref-{category}[-row|-label|-hint]`.

## Open
- **A withdrawn publication** (`gradebook/unpublish`) leaves its earlier `grades.published` row in place. T01b links that kind to the class's grades page, never to a column, so the link still holds.
- **Data rights:** notifications enter the student's export in T08 (decision 11). A deletion and a class purge already remove them (cascade).
- **Other orgs (decided in T01b):** no hint for unread notifications in a professor's other orgs. It needs a cross-org count, which RLS (one org per transaction) does not give for free; the bell refetches after a switch. Revisit if professors ask.
- **T01c review risks (accepted):** `app_release_notice` is not tied to `app_org_id()` (server-only caller, as `app_section_visible`); after downtime a normal lab past both its opening and due dates may be told "ouvert" just before `labs.close_due` closes it; `lab.opened` is a one-time fan-out (students who join later are not told); `content.released` notifies on each hide → show round.
- **T01d1 review risks (accepted):** `app_email_wanted` reveals, for an account id a server caller passes, whether a category is on (ids are UUIDv7, server-only callers); `notify.SetBaseURL` is process state (links fall back to `http://localhost:5173` if `PUBLIC_BASE_URL` is unset); professors see an `absence` switch before T07 produces any, students `announcements` before T02; with everything off by default (owner's rule) students who never open "Me" get no grade or join-decision email (the bell still tells them); a title over 120 runes is cut mid-word in the email as in the bell.
- **T02** adds a producer-level fan-out test (an announcement to a group reaches only that group's active students), on top of `ClassStudents`' own tests.

## Tests
`internal/notify/notify_test.go`: own-only (another's id 404 through `RunIDOR`, the list never shows another's or another org's), the admin's empty answers, impersonation (reads, marks refused, nothing changed), keyset paging (ties on `created_at`), the limits, the capped count, read and read-all with their `notification.read`, the class fan-out (active students only, the group, the actor excluded, an account pending deletion excluded, another class untouched), 300 students in one statement and the `*` fallback, the payload bounds (a 204-rune `<&`-heavy title cut to 120 runes and stored; the worst case under the bound accepted by the table), the prune (90 days, the clamp, batches), RLS (own rows only, `read_at` only, no `created_at`/`read_at` on insert, insert in the scoped org only). `internal/db/rls_test.go`: the cross-tenant case. Cascades: `internal/attendance/purge_test.go` (a class purge removes its notifications), `internal/attendance/deletion_test.go` (a student deletion removes theirs). Producers: `internal/grading/publish_test.go` (each told student: one notification and one `notification.created` per publication, the payload without a score; the automatic release), `internal/classes/join_test.go` (the owner per request, not on an automatic join; each decision's student, active accounts only; never the actor). T01c (helpers in `internal/notify/notifytest`): `internal/quizzes/notify_test.go` (opened at a publish already open and by the sweeper, once, run twice; never the professor, a pending or removed member or a disabled account; a moved close, a close and a return to draft nothing; republished: told at its opening; the extension: granted or changed once each, the same length, a removal, a draft's and a disabled account's nothing), `internal/labs/notify_test.go` (a normal lab: a draft nothing, opened with no date at once, with a future date by the sweeper at the date, a date moved into the past at once, never again, a closed lab never; a live lab: nothing while its session is planned, the session's opening tells its group once per lab with one event, opened during an open session at once; the extension and the feedback: once per change, the same again and a removal nothing, a disabled account nothing, never the mark or comment; the feedback: a comment-only edit nothing, a student out of the live lab's group nothing), `internal/materials/notify_test.go` (a section at once with its chapters as one, a chapter under a hidden section nothing, a chapter of a visible section one, the sweeper once, the same release again nothing, hide then release a new one; never another class of the course), `internal/assignments/notify_test.go` (granted and moved once each, the same date and a removal nothing, a disabled account and an assignment not open yet nothing, never the professor).
