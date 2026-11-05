# Student data rights (M1-T23)

Code: `backend/internal/datarights` (`export.go`), queries `internal/db/queries/datarights.sql`; web `web/src/pages/StudentProfile.tsx` ("Mes données" card). M1-T23b (account deletion) and M3-T19 (quiz and grade data) extend it.

## Export (M1-T23a)
- `GET /app/me/export` (Student): `200 application/zip`, `Content-Disposition: attachment; filename="kourassa-export-YYYY-MM-DD.zip"`, `Cache-Control: no-store`. Streamed at once: one student's data in one org is small and bounded, so there is no job, no stored file and no 24 h link (ROADMAP deviation, Round 102).
- The archive: `README.txt` (fr, ar), `data.json` (everything below, `generated_at`, `truncated`), and `account.csv`, `classes.csv`, `attendance.csv`, `justifications.csv` (UTF-8 with a BOM; dates in UTC, RFC 3339).
  - Account and profile: org name, email (and verification), display name, locale, theme, phone, whether a photo is set, creation and last seen; institutional ID and email (and their confirmation).
  - Classes: title, professor, membership status, join date, groups.
  - Attendance: class, session start, group, status, check-in time, source, the professor's correction reason, the check-in IP and user agent.
  - Justifications: class, session, the student's note, the file's name, status, dates, the professor's decision note.
- **Not in it:** any professor-written note about the student: the private note (M1-T20 promise, both `member_notes` and the older `class_members.professor_note`) and participation marks with their notes (Round 102); other students' data, files' bytes (the student downloads their own through the app).
- Each list holds at most 10,000 rows; a cut list is named in `truncated`.
- Every query carries the org and the account; RLS backs it. CSV text never starts a formula (`= + - @`, tab, CR get a leading `'`).
- A student account belongs to one org, so the account filter alone keeps other orgs out; the org filter and RLS back it.
- Once the zip has started, a write error (most often the client gone) is logged, not answered. The audit row is committed before the stream, so a failed download still counts as an export.
- Audit `student.data_exported` (counts and `truncated` only). Professors and the admin get `403`; an impersonation is refused (the export writes its audit row; the admin reads student data only through the audited screens).
- Web: the student's "Moi" page has a "Mes données" card with "Télécharger mes données" (a plain download link).
- Tests: `internal/attendance/export_data_test.go` (`TestStudentExport`: the files, own data only, no professor note (both stores) nor participation mark nor another student's name or mark, a formula neutralized, audited; a professor, the admin and an impersonation refused, nothing audited); `internal/server` route registry; `web/src/pages/StudentProfile.test.tsx`.

## Account deletion (M1-T23b)
Code: `datarights/deletion.go`, migration `00031_student_deletion.sql` (`app_due_student_deletions`, `app_purge_student`), the sweeper task `datarights.purge_due` (every 10 min), the cancellation in `auth/students.go` (`cancelDeletion`), `files.Store.Delete`; mail template `account_deletion_requested` (fr, ar); web "Supprimer mon compte" on the student's "Moi" page.
- **Request:** `POST /app/auth/reauth {password}`, then within 5 minutes on the same session `POST /app/me/deletion {confirm}` with the account's email typed (case and spaces ignored). `202 {deletion_at}`; `400 confirm_mismatch`; `403 reauth_required` (spent like the admin's re-authentication before an impersonation). Professors, the admin and an impersonation get `403`.
  - The account becomes `pending_deletion` with `deletion_requested_at`: frozen. Every session ends and the cookie is cleared. The student is emailed the date, in their language. Audit `student.deletion_requested`.
  - The web app forgets the session and opens the login page with a notice.
- **Cancel:** signing in with the password during the 7 days gives the account back (`active`), then the session starts as usual. Audit `student.deletion_cancelled`. **A password reset cancels too** (owner, Round 102): "mot de passe oublié" sends a frozen student a link within the 7 days, and a successful reset gives the account back in the same transaction (audit `student.deletion_cancelled` with `by: password_reset`). After the 7 days a login no longer cancels (it fails like a wrong password), no new link is sent, and an earlier link answers `404 reset_not_found`. The purge starts a minute later and deletes the files first, so no login can bring back an account whose files are gone.
- **Purge, 7 days and 1 minute after the request** (on the database's clock, checked inside `app_purge_student`): the sweeper removes the student's files from storage first (a retry finds them gone), then one SECURITY DEFINER transaction:
  - A pending or rejected join request is deleted, so no "former" student lands in a professor's queue.
  - A new disabled account "Ancien étudiant #n" takes over the student's memberships. It has no password and the address `former-<id>@deleted.invalid`. n counts per org, under an advisory lock. Records, groups and marks stay, so class stats are unchanged.
  - Removed: the professor's private notes (both stores), correction reasons, the check-in IP, browser and device, marks' notes, justifications, the roster claim (the professor's imported row stays, unclaimed), the student's files, queued emails to any of their addresses (account, institutional, a pending code's), their `user:` events, impersonations.
  - The account is deleted; sessions, profile, codes, identity reviews and password resets cascade.
  - Audit `student.deleted` (target the "former" account, meta its number).
  - The request role gets no new write right: only `EXECUTE` on the function.
  - A login that cancels first wins (the row lock). A purge that runs first leaves nothing to cancel, and the login fails.
- **Kept on purpose:** the audit log's ids of the student's past actions (meta holds IDs and numbers only).
- Tests: `internal/attendance/deletion_test.go` (`TestStudentDeletion`: re-auth and the typed email required, a professor refused, frozen sessions, the email and audits, cancellation by login, a late login (after the 7 days) not cancelling, not purged before 7 days and 1 minute, purged after; a pending request deleted; a job to the institutional address deleted; the device bytes cleared; the storage delete; **a scan of every text, json, network and uuid column of every table** finds none of the student's data (it first proves it sees them all before the purge); check-in traces gone; stats unchanged; "Ancien étudiant #1"); `internal/auth/students_test.go` `TestPasswordResetCancelsDeletion` (a link and a reset within the 7 days give the account back; a link used after them is refused; no link after them); `internal/files/store_test.go` `TestDelete`; `web/src/pages/StudentProfile.test.tsx`.
