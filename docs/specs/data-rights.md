# Student data rights (M1-T23)

Code: `backend/internal/datarights` (`export.go`), queries `internal/db/queries/datarights.sql`; web `web/src/pages/StudentProfile.tsx` ("Mes données" card). M1-T23b (account deletion) and M3-T19 (quiz and grade data) extend it.

## Export (M1-T23a)
- `GET /app/me/export` (Student): `200 application/zip`, `Content-Disposition: attachment; filename="kourassa-export-YYYY-MM-DD.zip"`, `Cache-Control: no-store`. Streamed at once: one student's data in one org is small and bounded, so there is no job, no stored file and no 24 h link (ROADMAP deviation, Round 102).
- The archive: `README.txt` (fr, ar), `data.json` (everything below, `generated_at`, `truncated`), and `account.csv`, `classes.csv`, `attendance.csv`, `justifications.csv`, `participation.csv` (UTF-8 with a BOM; dates in UTC, RFC 3339).
  - Account and profile: org name, email (and verification), display name, locale, theme, phone, whether a photo is set, creation and last seen; institutional ID and email (and their confirmation).
  - Classes: title, professor, membership status, join date, groups.
  - Attendance: class, session start, group, status, check-in time, source, the professor's correction reason, the check-in IP and user agent.
  - Justifications: class, session, the student's note, the file's name, status, dates, the professor's decision note.
  - Participation marks: class, +1/−1, tag, date.
- **Not in it:** any professor-written note about the student: the private note (M1-T20 promise, both `member_notes` and the older `class_members.professor_note`) and a participation mark's note (Round 102); other students' data, files' bytes (the student downloads their own through the app).
- Each list holds at most 10,000 rows; a cut list is named in `truncated`.
- Every query carries the org and the account; RLS backs it. CSV text never starts a formula (`= + - @`, tab, CR get a leading `'`).
- A student account belongs to one org, so the account filter alone keeps other orgs out; the org filter and RLS back it.
- Once the zip has started, a write error (most often the client gone) is logged, not answered. The audit row is committed before the stream, so a failed download still counts as an export.
- Audit `student.data_exported` (counts and `truncated` only). Professors and the admin get `403`; an impersonation is refused (the export writes its audit row; the admin reads student data only through the audited screens).
- Web: the student's "Moi" page has a "Mes données" card with "Télécharger mes données" (a plain download link).
- Tests: `internal/attendance/export_data_test.go` (`TestStudentExport`: the files, own data only, no professor note (both stores, nor a mark's) nor another student's name or mark, a formula neutralized, audited; a professor, the admin and an impersonation refused, nothing audited); `internal/server` route registry; `web/src/pages/StudentProfile.test.tsx`.
