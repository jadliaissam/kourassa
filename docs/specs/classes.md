# Classes and the class page shell (M1-T02)

Code: `backend/internal/classes`, migration `00015_classes.sql`, queries `internal/db/queries/classes.sql`; web `web/src/workspace/classes-api.ts`, `web/src/pages/ClassesPages.tsx`.

## Data
- `classes(id, org_id, course_id, semester_id, owner_id, title, join_code, join_enabled, join_auto_approve, projector_show_names, default_session_minutes, default_late_after_minutes, qr_step_seconds, grade_release, grading_config, archived_at, purge_at, created_at, updated_at)` (ROADMAP 2.6).
- Org-scoped, **org RLS** (`app_enable_org_rls`). The class belongs to the professor who created it (`owner_id`); every query filters `org_id` and `owner_id`, so a class shows only to its owner, only while its org is the session's active org. Another org's professor and another professor of the same org get `404`.
- `course_id` must be one of the owner's courses (owner RLS on `courses` and an `owner_id` filter); `semester_id` a semester of the same org (composite FK `(semester_id, org_id)`; migration 00015 adds `UNIQUE (id, org_id)` on `semesters`). An admin deleting a semester that classes use gets `409 semester_has_classes`.
- Defaults (2.6): joins enabled, approval required, names on the projector, 120-minute sessions, late after 10 minutes, QR step 20 s, manual grade release. `grading_config` keeps its defaults (`{scale 20, pass_mark 10, rattrapage_rule best_of_two, final_rounding 0.25}`) and is edited from M3.
- `join_code`: 8 characters from `ABCDEFGHJKLMNPQRSTUVWXYZ23456789` (no 0/O, 1/I), unique platform-wide (a code alone finds the class and its org in M1-T05); a collision is retried in a savepoint.
- `kourassa_app`: `SELECT, INSERT`, column `UPDATE` (no `org_id`/`owner_id` change), no `DELETE` (archive is M1-T22).

## API (Professor, active org)
| Route | Behaviour |
|---|---|
| `GET /app/classes?cursor=&limit=` | The owner's classes in the active org with `course_title` and `semester_label`, newest first, 50 per page (keyset). |
| `POST /app/classes` | Body: `title`, `course_id`, `semester_id` and any settings (the rest take the defaults). `201 {class}` with its join code. |
| `GET /app/classes/{id}` | `{class}`. |
| `PUT /app/classes/{id}` | Partial body over the current settings; an unchanged save writes nothing. |
| `POST /app/classes/{id}/join-code` | A new code; the old code stops working at once. |
| `PUT /app/classes/{id}/email-settings` (M7-T01d4) | Body: any of `announcements`, `grades`, `absence`, `activity`, `join_decisions` (booleans; the others keep their value); `{class}`, whose `email` holds the five switches (all off by default). The professor's per-class switches for the notification emails to the students: see `notifications.md` (Email). Also `absence_limit` (M7-T07a): an integer 1–50 or `null` (off, the default), else `400 invalid_absence_limit`; a change re-evaluates the class's absence alerts (`attendance.md` "Absence alerts (M7-T07)"). Every class answer carries `absence_limit`. An unchanged save writes nothing. |
| `PUT /app/classes/{id}/chat-settings` (M8-T01a) | `{class_enabled}`: the class channel's switch, off by default; the owner only, audited `class.chat_settings_changed`; answers the chat (`chat.md`). Every class answer carries `chat_class_enabled`. |
| `POST /app/classes/{id}/archive` / `unarchive` (M1-T22) | Archive (also in an archived org): `archived_at` now, `purge_at` a year later (the database's clock) (the purge: below, M3-T19c); the class becomes read-only and the sweeper closes its open sessions within ~15 s. Unarchive clears both (`409 class_read_only` while the org is archived). An archived class archived again (or the reverse) changes nothing. `{class}` (with `archived_at`, `purge_at`). |

Errors: `400 invalid_title`, `invalid_course`, `invalid_semester`, `invalid_session_minutes` (10–480), `invalid_late_after_minutes` (0–120), `invalid_qr_step_seconds` (10–120), `invalid_grade_release`; `409 class_read_only`. Admin and students `403`; an impersonation reads and is refused writes.

Audit (org set): `class.created` (meta course, semester), `class.updated` (changed field names), `class.join_code_regenerated`, `class.email_settings_changed` (meta `email`: the changed categories and their new on/off only), `class.absence_limit_set` (meta `{from, to}`, M7-T07a), `class.chat_settings_changed` (meta `{class_enabled}`, M8-T01a), `class.archived`, `class.unarchived` (no meta).

**Course link (ROADMAP issue 18):** changeable for now; from M2 it is fixed once the class has a released section or a quiz (neither exists yet).

## Read-only predicate
`classes.ReadOnlyReason(class, org, ownerStatus)` → `class_archived`, `org_archived`, `owner_inactive` or `""` (`ReadOnly` is its boolean). Every write on a class checks it from M1-T11 (check-in, join, justification…); the professor's own edits and new join codes already do (`409 class_read_only`). Students keep read access: their class (`GET /app/me/classes/{id}`) carries `read_only`, and the web app shows a notice and hides "Justifier".
- **Sessions (M1-T22):** an open session of a read-only class (archived class or org, owner deactivated or their membership disabled) is closed at the sweeper's next run, before its end, absentees recorded (`app_read_only_open_sessions`, migration `00030`; `docs/specs/attendance.md`). Reactivation, unarchiving or the org's restore gives writes back at once (the predicate is read on each write).
- **Web:** the Overview's "Archiver la classe" card (with a confirmation), the archived banner with the purge date and "Désarchiver", an "Archivée" badge in the list; start, plan, save and a new join code are disabled on an archived class.

## Web
- `/workspace/$orgId` (Classes): table (name → its page, course, semester, join code), "Nouvelle classe" dialog (name, course, semester; the settings come later on the class page), back to the list after a create. With no course yet the page says a class needs a course and links to Courses ("Nouvelle classe" disabled).
- `/workspace/$orgId/classes/$classId[?tab=…]`: header (name, course · semester), tabs Aperçu · Étudiants · Présence · Supports · Quiz · Notes (the strip scrolls on phones; the tab is in the URL, Aperçu by default). Aperçu: the join code (large, copy, "Nouveau code" after a confirmation), its QR code and "Copier le lien" (owner request, Round 82; below) and the settings form (name, course, semester; enrolment; attendance numbers and projector names; grade release), saved in place (owner rule). The other tabs are empty states until their tasks.
- The admin audit filter has a "Classes" family.
- **Join QR code and link (Round 82):** the join card shows a QR code of the join link `<origin>/join?code=<CODE>`, with the code built in, and copies that link. Clicking the QR enlarges it (with the code and the link) to show on a projector. The renderer (`web/src/ui/QrCode.tsx`, `uqr`) is a lazy chunk (ROADMAP 2.7); the code is always dark on white (tokens `qr-light`, `qr-dark`). A new code changes the QR and the link: the old ones stop working.
- `/join?code=` is public: it normalizes the code (upper case, the join alphabet, 8 characters) and, until the join flow (M1-T05), shows the code to keep; a missing or malformed code is explained.

## Tests
- `internal/db/rls_test.go`: classes in the cross-tenant harness (read, insert into another org, update, delete).
- `internal/classes/classes_test.go`: validation, defaults, partial update and audit, new join code, archive and unarchive (purge date, idempotent, audited, writes refused then restored, refused in an archived org), archived class refused, pages, IDOR (other org 404, same-org professor 404, owner in another active org 404), admin/student 403, impersonation read-only; the read-only predicate; join code alphabet.
- `internal/academic/academic_test.go`: a semester with classes cannot be deleted.
- `web/src/pages/ClassesPages.test.tsx`; `e2e/tests/classes.spec.ts` (mail catcher: an invited professor creates a course and a class, edits it, renews the code, opens a tab).

## Purge (M3-T19c)
Code: `internal/classes/purge.go` (`PurgeDue`), migration `00061_class_purge.sql` (`classes.purge_notice_at`; definers `app_classes_due_purge_notice`, `app_classes_due_purge`, `app_purge_class`), mail template `class_purge_notice` (fr, ar).
- The sweeper task `classes.purge_due` (hourly), each class in its own transaction in its org's scope:
  1. **The owner's export prompt:** 30 days before `purge_at`, the class's owner is emailed (in their language, if their account is active): the class, the day it will really go (`purge_at`, or 30 days from the notice when sooner), a link to it (`/workspace/<org id>/classes/<id>`), what goes (students, attendance, justifications, quizzes, grades; the course stays), to export the attendance and the gradebook (M3-T22) before then, and that unarchiving keeps it. `purge_notice_at` records the notice, emailed or not; a notice older than `archived_at` belongs to an earlier archiving and does not count. Audit `class.purge_notice` (no actor, `{emailed}`).
  2. **The purge:** at `purge_at`, and never sooner than 30 days after this archiving's notice (a class whose date passed without one is prompted first), `app_purge_class` deletes, under the class's row lock and after checking again it is due on the database's clock: members (groups, notes, progress, extensions), roster entries and imports, sessions, records, justifications, marks, quizzes (items, attempts, answers), categories, grades, overrides, publications, section releases, the class's stored events, then the class. Audit `class.purged` (no actor, `{files}`), only when the function reports it deleted the class (a first row `purged`; none when not due).
  - **Its files leave the bucket** (owner, Round 102): the justifications' and roster imports' files, when nothing else points to them, are deleted with the rows, and a `files.delete_object` job per object is queued in the same transaction.
  - **Kept:** the course and its bank (the professor's), the students' accounts and their other classes, the audit log (ids and numbers only).
- Unarchiving clears `purge_at` and `purge_notice_at`; archiving again starts over (a new notice).
- Open (review, accepted for now): an owner whose account is not active gets no email, and the purge follows 30 days after the recorded notice (no fallback to the org's admins); in an archived org, or for an owner who left it, the link cannot open the class and the class cannot be unarchived. A table added later that points at a class without a cascade makes the purge fail every hour (logged, nothing deleted) until the function deletes it too; `TestClassPurge` sees it only if its fixture fills that table.
- Tests: `internal/attendance/purge_test.go` (`TestClassPurge`, MinIO: a class with every kind of record, a category, a rattrapage, a publication, an extension and a claimed roster entry included; nothing a year away; past its date, the prompt first (emailed, audited, once), nothing within the 30 days; then every row of the class gone from every table with a `class_id`, its events, its file rows and, through the queued jobs, its objects; another class, its objects, the students and the course kept; the exact link and date of the email; an unarchived class's notice cleared and the function deleting nothing for it; a notice left from an earlier archiving prompting again, not purging; a second run purges nothing).
