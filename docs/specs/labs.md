# Labs (M4)

Plan: `docs/plans/M4.md`. Code: `backend/internal/labs`, migration `00064_labs.sql`, queries `internal/db/queries/labs.sql`; web `web/src/pages/ClassLabs.tsx` (the class's "TP" tab), `web/src/pages/LabPage.tsx` (the editor), `web/src/workspace/labs-api.ts`.

## Data (M4-T01a; org RLS, the class's org)
- `labs(id, org_id, class_id, kind, title, body_md, session_id, opens_at, closes_at, state, created_at, updated_at)`:
  - `kind` is `live` or `normal`, fixed at creation. **A live lab belongs to one attendance session of its class, a normal lab to none** (`CHECK ((kind = 'live') = (session_id IS NOT NULL))`, and the foreign key `(session_id, class_id, org_id)` keeps it in the class). A live lab has no dates (it follows its session: CHECK).
  - `body_md`: the lab's instructions, Markdown, at most 100,000 characters.
  - `opens_at`, `closes_at`: a normal lab's optional dates (instants; the API takes the org's wall clock); `closes_at > opens_at` when both are set.
  - `state`: `draft`, `open`, `closed`. What these mean for students comes with M4-T02 and M4-T03.
- `lab_exercises(id, org_id, class_id, lab_id, position, title, body_md, released_at, created_at, updated_at)`: the lab's exercises in order (positions 0, 1, 2…), deleted with their lab. `released_at` is for the live release one by one (M4-T03).
- `kourassa_app` has `SELECT, INSERT, DELETE` and `UPDATE` of the content columns only (no org, class or kind change).
- The class purge (`app_purge_class`, M3-T19c) deletes the class's labs before its sessions (`00064` replaces it; same signature).
- **A planned session a lab belongs to is not deleted** (`DELETE …/attendance/sessions/{id}`: `409 session_has_labs`): the professor moves the lab to another session or deletes it first.

## API (Professor, the class's owner; another professor's class `404`; students and the admin `403`; an impersonation reads and is refused writes; an archived class is read, writes `409 class_read_only`)
| Route | |
|---|---|
| `GET /app/classes/{id}/labs` | `{labs: [{id, kind, title, state, session_id, session_status, session_at, opens_at, closes_at, exercises, updated_at}]}`, newest first (500 at most). |
| `POST /app/classes/{id}/labs` `{title, kind, session_id}` | `201 {lab}`, a draft. A live lab names a planned or open session of the class (`400 session_required`, `400 invalid_session` for another class's, `409 session_closed`); a normal lab none (`400 invalid_session`). `400 invalid_kind`, `invalid_title`; `409 too_many` past 200 labs. |
| `GET …/labs/{lid}` | `{lab}`: the summary plus `body_md`, `created_at`, `exercises_list: [{id, position, title, body_md, released_at, updated_at}]`. |
| `PUT …/labs/{lid}` `{title, body_md, session_id, opens_at, closes_at}` | `{lab}`. A closed lab `409 lab_closed`. A live lab: no dates (`400 invalid_dates`); its session changes only while a draft (`409 lab_open`), to a planned or open one. A normal lab: dates in the org's wall clock (`YYYY-MM-DDTHH:MM`, `""` none), the due date after the opening (`400 invalid_dates`). Nothing changed writes nothing. |
| `POST …/{lid}/open`, `…/close` | `{lab}`: a draft opens (a live lab whose session is closed: `409 session_closed`); an open lab closes, for good (a student's reopen is M4-T06). The same again changes nothing; anything else `409 invalid_state`. |
| `DELETE …/labs/{lid}` | `204`, a draft only (`409 lab_open`), its exercises with it. |
| `POST …/{lid}/exercises` `{title, body_md}` | `201 {lab}`, last. Not on a closed lab; `409 too_many` past 50. |
| `PUT …/{lid}/exercises/{eid}` `{title, body_md}` | `{lab}`. Not on a closed lab. |
| `PUT …/{lid}/exercises/order` `{ids}` | `{lab}`: every exercise, once (`400 invalid_order`). Not on a closed lab. |
| `DELETE …/{lid}/exercises/{eid}` | `{lab}`, a draft lab only (`409 lab_open`: students may have answered); the positions close up. |

Writes take the lab's row lock. Audit (org-scoped, ids and codes only): `lab.created` (class, kind), `lab.updated` (the changed fields' names), `lab.opened`, `lab.closed`, `lab.deleted`, `lab.exercise_created`, `lab.exercise_updated`, `lab.exercise_deleted`, `lab.exercises_reordered`.

## Files (M4-T01b)
Migration `00065_lab_files.sql`; `internal/labs` (`attachFile`, `detachFile`, `setExerciseFile`); purpose `lab_file` in `internal/files`.
- `lab_files(lab_id, file_id, org_id, class_id, created_at)`: a lab's materials (at most 20), deleted with their lab. `lab_exercises.file_id`: an exercise given as a file (its text stays optional).
- **Upload:** `POST /app/files {purpose: "lab_file", name, size}` by a professor in the active org (students `403`); any type and size the org allows (`UPLOAD_TYPES`, `UPLOAD_MAX_BYTES`). Then:
  - `POST …/labs/{lid}/files {file_id}`: `201 {lab}`; the file must be a lab file the caller uploaded in the active org (`400 invalid_file_id`) and be in the bucket with its signed size and type (`409 upload_missing`, `upload_mismatch`; checked outside the transaction, a round trip). The same file again changes nothing, even in a full lab. `409 too_many_files` past 20; not on a closed lab.
  - `DELETE …/labs/{lid}/files/{fid}`: `{lab}`; the file is released (`ref_count` − 1) and, once nothing points to it, deleted after a day with its object (M3-T19e).
  - `PUT …/labs/{lid}/exercises/{eid}/file {file_id}` (`null`: none): `{lab}`; the previous file is released; the same file, or none for none, writes and audits nothing. Not on a closed lab.
  - Deleting an exercise or a draft lab releases the files it held.
- The lab answers `files: [{id, name, mime, size, url}]` and each exercise its `file` (or null); `url` is `/app/files/{id}`.
- **Who downloads a lab file:** its uploader (an impersonation of them too). The class's students read it through their open lab from M4-T02. Images and PDFs open inline, anything else is an attachment (`docs/specs/files.md`).
- A class's purge (M3-T19c) deletes its lab files and their objects; the unreferenced-file cleanup (M3-T19e) keeps a file a lab or an exercise points to (both functions replaced by `00065`). Audit `lab.file_added`, `lab.file_removed`, `lab.exercise_file_set` (ids only).

## Web (M4-T01a)
- The class page has a "TP" tab between "Quiz" and "Notes": the labs newest first with their kind ("En direct", "À rendre"), state and number of exercises; a form to create one by its title and kind, a live lab with its session (the class's planned and open sessions, by start and group; "Aucune séance prévue : planifiez-en une dans Présence" when none). A new lab opens in its editor.
- The editor: the title; a live lab's session (changeable while a draft) or a normal lab's dates (`datetime-local`, the org's time zone); the instructions in the Markdown editor; the exercises (add, edit, move up and down, delete while a draft; a file per exercise, chosen, replaced or removed); the documents (M4-T01b: added, opened, removed); "Ouvrir le TP", "Clore le TP", delete a draft after a confirmation. A closed lab, or an archived class, is read only: the instructions and each exercise's text are shown as rendered Markdown. In the session picker the lab's own session stays listed (even closed), the class's other planned and open sessions follow.

## Tests
`internal/labs/labs_test.go`: `TestLabAuthoring` (a live lab without a session, with another class's or a closed session, a normal lab with one, another kind, no title: refused by the API; the CHECKs refuse them in the database too; dates in the org's wall clock and their order; a live lab's dates refused, its session moved while a draft; exercises added, changed, reordered (a partial order refused), deleted with the gap closed; open, again, close a draft refused; an open lab keeps its exercises and is not deleted, takes new ones; a closed lab locked and not reopened; a live lab of a closed session does not open; the list; a draft deleted with its exercises; every audit), `TestLabAccess` (another org's professor and a colleague of the same org 404 on reads and writes, the lab under another of the owner's classes 404, a student and the admin 403, an impersonation reads and is refused writes, an archived class read but not written). `internal/attendance/purge_test.go`: a class with a live lab and an exercise is purged; `attendance_test.go` (`TestPlannedSession`): a planned session with a lab is kept (409), deleted once the lab goes.

Open (review): the session's status is read without a lock when a live lab is created or opened (the sweeper may close it the same instant: the lab then fails to open and can be moved); M4-T03 locks the session row when it ties the lab's state to the session's. A due date in the past or changed while open is decided in M4-T02. `internal/labs/files_test.go` (`TestLabFiles`, MinIO: materials added once and counted once; never sent, another professor's, unknown, a roster refused; an exercise's file set, replaced (the first released), cleared; detached and released; only the uploader downloads; a closed lab locked; an impersonation refused; audits). `TestLabFileLimits` (a student's lab-file upload 403; a colleague neither downloads nor attaches the professor's file; 20 materials, the 21st refused and not counted, the same file again in a full lab fine; an exercise and a draft lab deleted release their files; a no-op request not audited). `internal/attendance/purge_test.go`: the lab's material and exercise file leave the bucket with the class.

Open (review): `lab_files.file_id` and `lab_exercises.file_id` reference `files (id)` without the org (the API keeps a lab's files in its org); a file signed more than a day before being attached may lose the race to the cleanup (500 instead of `invalid_file_id`, as for every consumer, M3-T19e); M4-T02 opens lab files to the class's students through their open lab, never through a general org read. `internal/files/cleanup_test.go`: the foreign keys to `files` now include the two lab ones. Web `LabPage.test.tsx`.
