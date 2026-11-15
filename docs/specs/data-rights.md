# Student data rights (M1-T23, M3-T19a)

Code: `backend/internal/datarights` (`export.go`), queries `internal/db/queries/datarights.sql`; web `web/src/pages/StudentProfile.tsx` ("Mes données" card). M1-T23b (account deletion) and M3-T19a (quiz and grade data, below) extend it.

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

## Quizzes and grades (M3-T19a)
Code: `datarights/export.go`, queries `ExportAttempts`, `ExportAnswers`, `ExportGrades`; migration `00059_student_deletion_quizzes.sql` (`app_purge_student` replaced: same name and signature; additive).

**Export:** three more lists in `data.json` and as CSV, each bounded like the others (`truncated`).
- `attempts.csv`: class, quiz, attempt number, start, submit time, state, `score` and `max_points` (in points). The score is there only once the quiz's grades are published (empty before, and again after a withdrawal), as in the app.
- `answers.csv`: the student's own saved answers, by attempt and question number, as stored (JSON). Not the question's text nor its key (the professor's).
- `grades.csv`: the grades entered for the student and the professor's overrides, **of published columns only**: class, column, kind, `source` (`grade` or `override`), `value` (in the column's points; on 20 for a quiz's override; empty when excused), `max_points`, `excused`, the entry's date and the publication's. Never an override's reason (the professor's; the app does not show it either). A draft column gives nothing.
- Not in it: the device log (a hash per device), the extensions, the category averages and the final (computed; the Grades tab shows them).
- The audit row counts the attempts and the grades too.

**Deletion:** `app_purge_student` keeps the student's attempts, answers, scores, grades and overrides with the "Ancien étudiant #n" member, so the gradebook, its averages and the class's numbers are unchanged. It clears each attempt's `device_log` and replaces each override's `reason` with `-` (the column refuses an empty one). A pending or rejected request holding an attempt or a grade is not deleted but re-pointed like a membership.
- **Kept on purpose:** the answers. They are the anonymous copy of a quiz; a free-text answer stays as typed.
- The grade emails queued to the student's addresses and their `user:` events already go (M1-T23b).

Tests: `internal/attendance/export_data_test.go` (`TestStudentExport`: the three files, the released score, the answer as stored (JSON, so quoted: never a formula), a published grade and an override without its reason, nothing of a draft column, nothing of another student's, no score nor override once the publication is withdrawn); `internal/attendance/deletion_test.go` (`TestStudentDeletion`: the scan finds the device fingerprints and the override's reason before the purge and nowhere after; the attempt, its score and answer, the grade and the override's value are kept; the class's members, attempts, answers, grades and overrides, another student's included, read the same before and after); the records are seeded by `quiz_data_test.go`.

Open (review, for the owner): `attempts.csv` gives each attempt's own score once published, where the app shows only the quiz's combined result; with several attempts a student can compare them against their answers. Untested by lack of a route that produces them: a pending or rejected request holding an attempt or a grade (re-pointed, it would show in the request queue as a former student); an attempt still in progress at the purge (the sweeper scores it later). The purge's policies are not exercised under a plain table owner (as in M1-T23b).

## Labs (M4-T09a)
Code: `datarights/export.go`, queries `ExportLabAnswers`, `ExportLabReopens` (no migration).

**Export:** two more lists in `data.json` and as CSV, each bounded like the others (`truncated`).
- `lab_answers.csv`: every revision of the student's lab answers, in order (class, lab, exercise numbered by its place in the lab, exercise title, revision, the text as typed, the names of its files joined by `; `, saved at), with the professor's quick feedback on the revision it was given on (`ok` or `redo`, and its comment: the student sees both in the app). The files' bytes are not in it (the student downloads them through the app while the lab shows them).
- `lab_reopens.csv`: the labs reopened for the student (class, lab, until, last change).
- A lab's grade is a manual column of the gradebook (M4-T07): it is in `grades.csv` once published, like any.
- The audit row counts the lab answers too.

**Deletion:** unchanged (M4-T02b, T05, T06): the answers' text stays with the "former" member, their files go, a mark's comment is emptied, a reopen stays.

Tests: `internal/attendance/export_data_test.go` (`TestStudentExport`: two revisions in order, the file's name and the mark on the second only, the exercise's number, the reopen, a formula neutralized; another student's answer and mark absent).

## Essay and code grades (M5-T01c)
A deletion keeps the points of a graded essay or code answer (`answer_grades`) with the "former" member and empties the professor's comment (`app_purge_student` replaced by `00073`). The export holds them while the quiz's review is open (M5-T07a, below). Test: `internal/attendance/deletion_test.go`.

## M5 (M5-T07a)
Code: `datarights/export.go` (`feedback`: `rubrics.Feedback`, the same view as the app), queries `ExportAnswerGrades`, `ExportAssignmentRevisions`, `ExportAssignmentFiles`, `ExportAssignmentFeedback`, `ExportAssignmentExtensions` (no migration).

**Export:** six more files, each list bounded like the others (`truncated`); `data.json` holds the same lists (`answer_grades`, `assignment_revisions`, `assignment_files`, `assignment_feedback`, `assignment_extensions`; a grade's or a feedback's `rubric` nested).
- **Essay and code answers:** the answer as typed is already in `answers.csv` (stored JSON, M3-T19a). `answer_grades.csv` (class, quiz, attempt number, question, points, max points (the question's in that attempt), the professor's comment): **only while the quiz's review is open** (`app_quiz_review_open`, the review route's one rule: mode not `score`, grades published, closed for everyone with every extension, no attempt in progress; the server's clock capped at the database's), on a submitted, grading or scored attempt. That is where the app shows them; in `score` mode, before the close or after a withdrawal, nothing.
- **Rubric detail** (`rubric_detail.csv`, one row per criterion: `source` `quiz` or `assignment`, class, item, attempt and question for a quiz, the rubric's title, criterion, level reached, points, most, comment, total, capped): only with "Montrer la grille" (`show_rubric`), built by `rubrics.Feedback` exactly as the app shows it (nothing when the scores no longer match the snapshot). A quiz's snapshot is read through `app_review_rubrics` (questions are the professor's; the definer answers for an active member only, as the review route, so a removed member's export has the points and the comment but no detail). Never a criterion's or level's id, the levels not reached, the snapshot's source, the grading notes (`guidance`), who graded or when.
- `assignment_submissions.csv`: every revision of the student's submissions, in order (class, assignment, revision, the text as typed, its files' names joined by `; `, saved at): the labs' rule. `assignment_files.csv`: each revision's files (revision, position from 1, name, type, size in bytes, upload time). **The files' bytes are not in it and no link either** (as the labs: the student downloads them through the app while the class lets them).
- `assignment_feedback.csv`: the professor's overall comment on a **published** assignment (class, assignment, comment, published at), as the student's Grades show it (M5-T05): a draft column gives nothing, a withdrawal takes it away; the rubric detail with "Montrer la grille" and a cell that is **not overridden or excused**. A feedback with neither a comment nor a detail shown gives no row. The grade itself is the assignment's column in `grades.csv` (published only, M3-T19a), its override there too (never its reason).
- `assignment_extensions.csv`: the assignments extended for the student (class, assignment, until, last change).
- The audit row also counts the answer grades, the assignment revisions and the feedback.
- Memberships: as the other lists, every membership of the student's (a removed one included).

**Deletion and purges (surveyed; already covered by M5-T01c, T02a, T02c, T04a; tests extended here):**
- Account deletion (`app_purge_student`, last replaced by `00078`): an essay or code grade keeps its points and levels with the "former" member, its comment and each criterion's comment emptied; an assignment's revisions keep their text, their files go (links, rows and objects: the sweeper deletes the student's objects first); its feedback keeps the levels and loses the overall and per-criterion comments (a row left blank goes); a pending member holding a submission or feedback is kept (re-pointed), not deleted. **An assignment extension stays with the "former" member** (like a lab's reopen; `granted_by` is the professor's id). The scan of every text, JSON and uuid column finds none of the student's data afterwards.
- The class purge (`app_purge_class`, `00074`): an assignment goes with its column (cascade), taking its submissions, revisions, revision files, feedback and extensions; its students' files are deleted from storage when nothing else uses them; essay grades go with the attempts.
- The unreferenced-file cleanup (`00074`): a file a revision names is kept.
- **Not student data, unchanged:** the rubric snapshots on assignments and questions (the professor's content, deleted with the assignment or the question); the professor's rubric library is account-owned like courses: there is no professor account deletion, so it follows courses (the professor deletes a rubric; attached copies stay).

Tests: `internal/attendance/m5_data_test.go` (`TestStudentExportM5`: an essay grade with its comment and level from the open review only (nothing of the `score` quiz's), both revisions in order with the file's name, type and size, a formula neutralized, the published feedback with its detail, the overridden one's comment without detail, nothing of the draft's, the grade and the override in `grades.csv`, the extension; never the grading notes, an unchosen level nor anything of the classmate's; "Montrer la grille" off: comments only; the review closed by an extension and the publications withdrawn: no grade nor feedback, the submissions kept; audited); `deletion_test.go` (an assignment extension kept with the "former" member); `purge_test.go` (an essay grade and an assignment extension gone with the class).
