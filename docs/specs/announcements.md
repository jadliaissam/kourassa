# Announcements (M7-T02)

Plan: `docs/plans/M7.md` (decision 6, decision 11; task M7-T02). Code: `backend/internal/announcements` (`announcements.go`: the professor's routes; `student.go`: the student's read; `publish.go`: the publication and the sweeper), migration `00087_announcements.sql`, queries `internal/db/queries/announcements.sql`. The notification: `docs/specs/notifications.md` (kind `announcement.published`, category `announcements`).

T02a is the server (this page); T02b the screens (the professor's and the student's "Annonces" tabs, the bell's sentence and link).

## Decided (M7-T02a, by the implementer; the controller may overturn)
- **`publish_at` is the org's wall clock** (`YYYY-MM-DDTHH:MM`, as labs, quizzes and assignments), `""` = now. A time in the current minute is now (published at once). An earlier minute is `400 publish_at_past`: the professor meant a schedule, so it is not silently published. Exception (review): the stored date sent back unchanged (its minute, as a form shows it) is kept as stored, even past, and is not a change (not in the audit's `changed`): a scheduled one saved after its date came (before the sweeper's next run) is published at once.
- **A published announcement keeps its group and date.** Its title and text can change (marked `edited_at`, never notified again); another group or another `publish_at` is `409 announcement_published` (`""` or its own date is no change, so a form opened before the sweeper published it still saves its text). Changing the audience after students were told would tell some and silently hide it from others.
- **The professor's list leaves the deleted out.** A deleted announcement stays as a row (`deleted_at`) for the audit trail and is shown to no one; there is no undelete.
- **An archived class publishes nothing.** It takes no new announcement and no change (`409 class_read_only`), and the sweeper leaves its due ones scheduled; if the class is unarchived, they are published at the sweeper's next run.
- **A group with an announcement not deleted is not deleted** (`DELETE /app/classes/{id}/groups/{groupId}`: `409 group_has_announcements`, review; like `group_has_sessions`): the professor deletes the announcement first. The foreign key still cascades, so a soft-deleted announcement goes with its group, and the class's purge (which deletes the groups, then the class) needs no change.
- **Stale publication (controller, review):** an announcement published more than 24 hours after its `publish_at` (`announcements.StaleAfter`: its class unarchived, a long downtime) is published (the students' list, the class's event) but notifies no one: no bell row, no email.
- **No get-one route.** The list carries the whole text (bounded pages), which is all the T02b screens need.
- **Events say "read again", nothing more.** A group's announcement is told on the whole class's topic (`{announcement}` only); the student's list decides who sees it. A scheduled announcement's changes and deletion emit nothing (the students do not see it; the professor's own tab refetches after its write).

## Data (org RLS, the class's org)
`announcements(id, org_id, class_id, group_id NULL, author_id → accounts, title, body_md, publish_at, published_at NULL, edited_at NULL, deleted_at NULL, created_at)`:
- `(class_id, org_id) → classes ON DELETE CASCADE`; `(group_id, class_id, org_id) → class_groups ON DELETE CASCADE` (the group is one of the class's; the API refuses deleting a group with a live announcement, the cascade takes the deleted ones and serves the purge).
- `title`: 1 to 200 characters (no control or format characters, checked by the API); `body_md`: Markdown (the M2 renderer), at most 20,000 characters (both checked by the table too).
- `publish_at`: when students see it (an instant). `published_at`: set **once**, when it is published (the notification went with it); `NULL` while scheduled. `edited_at`: the last edit after publication. `deleted_at`: soft delete.
- `author_id`: the class's owner who wrote it (professor accounts are never deleted).
- Indexes: `(class_id, publish_at DESC, id DESC) WHERE deleted_at IS NULL` (both lists), `(publish_at) WHERE published_at IS NULL AND deleted_at IS NULL` (the sweeper), `(group_id)` (a group's cascade).
- Grants: `SELECT`; `INSERT` of the content columns (`created_at`, `edited_at`, `deleted_at` keep their defaults); `UPDATE` of `group_id, title, body_md, publish_at, published_at, edited_at, deleted_at` (never the class, org or author); no `DELETE` for the request role.
- `app_due_announcements(now, limit)`: a definer for the sweeper (it runs with no org), returning ids only: not published, not deleted, the class not archived, `publish_at ≤ least(now, db now + 1 min)`, at most 1,000.

## API
`Cache-Control: no-store` on every answer. Dates in answers are instants (RFC 3339).

**Professor** (`authz.Professor`, the class's owner in the active org; another professor's class, a colleague's, an unknown id `404`; students and the admin `403`; an impersonation reads, its writes are `403 read_only_impersonation`; an archived class (or archived org) is read, its writes are `409 class_read_only`):

| Route | |
|---|---|
| `GET /app/classes/{id}/announcements?before=&limit=` | `{announcements: [{id, group, title, body_md, state, publish_at, published_at, edited_at, created_at}], next}`: scheduled and published (not deleted), latest `publish_at` first, keyset on `(publish_at, id)`; `limit` 1–50 (default 20, else `400 bad_limit`), `before` the previous page's `next` (`400 bad_cursor`), `next` `""` at the end. `group`: `{id, kind, name}` or `null` (the whole class); `state`: `scheduled` or `published`. |
| `POST /app/classes/{id}/announcements` `{title, body_md, group_id, publish_at}` | `201 {announcement}`. `group_id` `null` = the whole class, else one of the class's groups (`400 invalid_group`). `publish_at` `""` or the current minute: published at once (notified); later: scheduled. `400 invalid_title`, `invalid_body`, `invalid_publish_at`, `publish_at_past`. |
| `PUT …/announcements/{aid}` `{title, body_md, group_id, publish_at}` | `{announcement}`, the whole announcement. **Scheduled:** all four change, as on create (`publish_at` `""` publishes it now). **Published:** title and text only, `edited_at` set, no notification; `group_id` must be the same and `publish_at` `""` (else `409 announcement_published`). Nothing changed writes nothing. A deleted or another class's `404`. |
| `DELETE …/announcements/{aid}` | `204`. Soft delete: gone from both lists; a scheduled one is never published. Its earlier notifications stay (their link opens the class). Again `404`. |

**Student** (`authz.Student`, an active member of the class; anyone else, a pending, rejected or removed member `404`; an impersonation of a professor `403`):

| Route | |
|---|---|
| `GET /app/me/classes/{id}/announcements?before=&limit=` | `{announcements: [{id, group, title, body_md, published_at, edited_at}], next}`: published, not deleted, `publish_at` come, to the whole class or one of the student's groups; newest first, the same keyset and limits. `published_at` is the announcement's date (`publish_at`). An archived class's are still read. |

Writes take the class's lock (`classes.Locked`) and the announcement's row lock, so an edit or delete and the sweeper's claim wait for each other.

**Audit** (org-scoped, ids and codes only, never the title or text): `announcement.created` (`{class, group, scheduled}`), `announcement.updated` (`{class, changed}`: the names among `title`, `body`, `group`, `publish_at`), `announcement.deleted` (`{class, published}`). The sweeper's publication is not audited (the creation records the schedule).

## Publication
An announcement is published once: `ClaimAnnouncement` sets `published_at` only while it is `NULL`, not deleted, `publish_at` has come and its class is not archived (so an archive between the sweeper's look-up and the claim publishes nothing). In the same transaction:
1. `notify.ClassStudents(…, group, announcement.published, {class, class_title, announcement, announcement_title}, actor)`: one row per **active** student (active account) of the class, or of the group when it has one; never the author (`uuid.Nil` for the sweeper). The labels are cut to 120 runes; never the text. The email goes, through the same call, to those whose own `announcements` category is on **and** whose class's `email_announcements` switch is on (ROADMAP §2.9 rule 12; `notify.email`'s class gate): template `notification`, a sentence per kind in fr/ar ("Nouvelle annonce, « {title} », dans la classe {class}."), linking to `/home/classes/{class}`.
   Skipped when the publication comes more than 24 hours after `publish_at` (stale: no notification, no email).
2. The stored event `announcement.published` (`{announcement}`) on `class:{id}`, then `notification.created` on each recipient's `user:{id}` (topics in sorted order, last in the transaction).

When: at the create or update whose `publish_at` is now; or by the sweeper task **`announcements.publish_due`** (every 30 s, so at most ~30 s late): `app_due_announcements` (200 per run), then each in its org's scope and its own transaction. Running it again publishes nothing.

Stored class events after publication: `announcement.updated` on an edit, `announcement.deleted` on a delete (`{announcement}`), so open tabs refetch. Neither notifies.

## Data rights (decision 11)
- **A class's purge** (`app_purge_class`) removes its announcements: deleting the groups takes the group announcements, deleting the class the rest (cascade, no change to the function). Their notifications go with the class (`notifications`' cascade). Test: `internal/attendance/purge_test.go`.
- **A student's deletion** touches no announcement (they hold no student data); the student's `announcement.published` notifications go with the account (cascade).
- **The student's export** carries no announcement (class content, not personal data); the notifications enter it in T08.

## Tests
`internal/announcements/announcements_test.go`:
- `TestAnnouncementPublication`: published at once; the class's active students get one notification and one `notification.created` each, the payload exactly `{class, class_title, announcement, announcement_title}`; never the professor, a pending or removed member or a disabled account; one class event; audited without the text. **A group's announcement reaches only that group's active students** (a removed member of the group gets nothing). The students' lists, newest first; another group's student does not see it. An edit: marked, no new notification, one `announcement.updated`; unchanged writes nothing; a published one's group or date `409`. A delete: gone from the students and the professor, no notification, one `announcement.deleted`, audited; again `404`.
- `TestAnnouncementScheduled`: invisible and silent before its time (the sweeper too); edited while scheduled is not marked; due: still invisible until the sweeper, which publishes it once to its group (run twice); a scheduled then deleted one is never published and tells nothing; past or malformed dates `400`; a scheduled one set to `""` is published at once; an archived class's due one waits, then is published once unarchived.
- `TestAnnouncementAccess`: another org's professor and a colleague `404` on every route; a student `403` on the professor's routes; a student outside the class, a pending and a removed member `404`; another class's `404`; the professor `403` on the student's route; the announcement under another class `404`; another class's group, an unknown group, bad titles and bodies `400`; impersonation reads, writes `403 read_only_impersonation`; keyset pages (professor and student), `bad_limit`, `bad_cursor`; an archived class reads, writes `409 class_read_only`.
- `TestAnnouncementEmail`: class off and student on: no email; class on: only the student who turned it on; the data has the title as `item`, the kind and the class link, never the text; it renders in fr and ar; the bell got every one.
- `TestAnnouncementReviewFixes`: a group with a live announcement `409 group_has_announcements`, deleted once the announcement is (taking the soft-deleted row); an archived class's due announcement is not claimed (`PublishNow`, the claim after the look-up); a scheduled one's past date sent back unchanged is kept, not in the audit's `changed`, and it is published; on a published one the same date is no change (edited, no notification); an immediate one's own minute too.
- `TestAnnouncementTimeZone`: in `Pacific/Honolulu` (UTC−10) the stored `publish_at` is the date read in that zone (read as UTC it would be past); two hours ago there is `publish_at_past`.
- `TestAnnouncementSweeperNotices`: the sweeper's publication emails the student whose class and own switches are on, none with the class off (the bell both times); one over 24 hours late: listed and on the class topic, no notification, no `notification.created`, no email.

Elsewhere: `internal/db/rls_test.go` (the cross-tenant case), `internal/attendance/purge_test.go` (both kinds of announcement purged), `internal/server/server_test.go` (the routes' access classes and the registry's checks).

## Open
- **Late joiners** see the class's earlier announcements in the list, but are not notified of them (a one-time fan-out, as `lab.opened`).
- **A student moved to another group** sees the new group's announcements, and no longer the old group's.
- **A deleted announcement's bell row stays** (its link opens the class, where it no longer shows), as a withdrawn grade publication's.
- **After downtime,** the sweeper publishes every due announcement at once; those under 24 hours late notify then (over 24 hours: no notification).
- **No undelete and no "deleted" list for the professor** (the audit keeps the trace).
- **Only an archived class holds its due announcements back.** A class read-only for another reason (its org archived, its owner deactivated) still has its scheduled announcements published by the sweeper, though it takes no new ones.
