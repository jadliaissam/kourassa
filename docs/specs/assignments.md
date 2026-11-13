# File-submission assignments (M5-T02)

Plan: `docs/plans/M5.md`. Code: `backend/internal/assignments`, migration `00074_assignments.sql`, queries `internal/db/queries/assignments.sql`; the gradebook's `grading.CreateManual`, `grading.UpdateManual` (`internal/grading/gradebook_write.go`); web `web/src/pages/ClassAssignments.tsx` (the class's "Devoirs" tab), `AssignmentPage.tsx` (the editor and the submissions), `StudentAssignments.tsx` (the student's card), `workspace/assignments-api.ts`, `auth/student-assignments-api.ts`.

## Decided (M5-T02a, delegated): an assignment is a manual column
M5.md's decision 3 said "an assessment kind `assignment`". As for the lab grade (M4-T07), a new kind would need a case in every gradebook query, the publication, the export and the student's view. So **an assignment is an ordinary manual column of the gradebook** (`assessments` of kind `manual`: its title, points, category and due date `closes_at`) **plus an `assignments` row**: its instructions (Markdown), an optional opening date and a state (`draft`, `open`). Grades, overrides, publication and withdrawal, the rattrapage, the class's numbers, the export of grades and the student's Grades tab work on it unchanged; missing after the due date is the manual column's rule. Late work is refused (per-student extensions and grading from the submissions: M5-T02b).

## Data (org RLS)
- `assignments(assessment_id PK, org_id, class_id, body_md ≤ 100,000, opens_at NULL, state, created_at, updated_at)`, deleted with its column (`ON DELETE CASCADE`).
- `assignment_submissions(id, org_id, class_id, assessment_id, member_id, rev, text_md ≤ 50,000, …)` unique per student and assignment; `assignment_revisions(…, submission_id, rev, text_md, created_at)` every save, written once; `assignment_revision_files(revision_id, file_id, …, position 0–4)` each revision's files. The labs' pattern (M4-T02b).
- Files: purpose `assignment_submission` (a student's upload in the active org, any type, under 10 MB, the lab answer's rules: served as a download, images previewed): read by the student and by the class's owner (`AssignmentFileReader`); a classmate, a colleague, another org `404`.
- **Data rights:** the class's purge takes them through the column's cascade and deletes their files when nothing else uses them; a student's deletion keeps the text with the "former" member and deletes the files; the unreferenced-file cleanup keeps a file a revision names (`app_purge_class`, `app_purge_student`, `app_unreferenced_org_files`, `app_delete_unreferenced_file` replaced by `00074`: same names and signatures). The export does not hold submissions yet (M5-T07).

## API
Professor (the class's owner; another professor's or org's class `404`; students and the admin `403`; an impersonation reads only; an archived class `409 class_read_only`):
| Route | |
|---|---|
| `GET /app/classes/{id}/assignments` | `{assignments: [{id, title, state, category_id, max_points, opens_at, closes_at, published_at, submissions, updated_at}]}` by due date. |
| `POST /app/classes/{id}/assignments` `{title, max_points, category_id, opens_at, closes_at, body_md}` | `201 {assignment}`: a draft and its column. Dates in the org's wall clock (`YYYY-MM-DDTHH:MM`); a due date is required, after the opening (`400 invalid_dates`); the column's checks (`invalid_title`, `invalid_max_points`, `invalid_category`, `409 too_many` at the class's 100 manual columns); `invalid_body`; `409 too_many` past 100 assignments. |
| `GET …/{aid}` | `{assignment}` with `body_md`, `created_at`. |
| `PUT …/{aid}` (create's body) | `{assignment}`: the column's fields as the gradebook writes them (`409 grades_above_max`), the instructions and the opening date; nothing changed writes nothing. |
| `POST …/{aid}/open` | `{assignment}`: open (students see it from its opening date); again, nothing. |
| `DELETE …/{aid}` | `204`: the assignment and its column, while nobody submitted (`409 has_submissions`). |
| `GET …/{aid}/submissions` | `{students: [{member_id, name, submission_id, rev, submitted_at}]}`: the class's active students by name. |
| `GET …/{aid}/submissions/{sid}` | `{submission: {id, member_id, name, rev, updated_at, revisions: [{rev, text_md, files, created_at}]}}`, newest first. |

Student (an active member; a pending or removed member sees nothing):
- `GET /app/me/classes/{id}/assignments` → `{assignments: [{id, title, max_points, opens_at, closes_at, body_md, submission}], server_time}`: the open assignments past their opening, with the student's latest submission (`{id, rev, text_md, files, updated_at}` or null).
- `PUT /app/me/classes/{id}/assignments/{aid}/submission {rev, text_md, file_ids}` → `{submission}`: before the due date on the server's clock (`409 assignment_closed`), in a class that is not read only (`409 class_read_only`); a draft or one not open yet `404`. `rev` is the revision edited from (0: none); another is `409 submission_changed` with the stored `submission`. Text at most 50,000 characters, at most 5 files (`400 too_many_files`), each an `assignment_submission` file the student uploaded (`400 invalid_file_id`, also listed twice) and in the bucket (`409 upload_missing`); a first submission has text or a file (`400 invalid_submission`). The same text and files: no revision. The assignment is under a shared row lock.
- Audit: `assignment.created`, `assignment.updated`, `assignment.opened`, `assignment.deleted`, `assignment.submitted` (`{rev, files}`), and the column's `gradebook.column_*`.

## The gradebook
- An assignment's column is a manual column there: typed, overridden, published. **It keeps a due date:** `PUT …/gradebook/columns/{aid}` with `closes_at: null` is `400 assignment_due`. **It is not deleted once submitted to:** `DELETE …/gradebook/columns/{aid}` is `409 has_submissions` (the assignment and its column go together otherwise, the cascade).

## Web
- The class page has a "Devoirs" tab between "Quiz" and "TP": the assignments by due date (state, due date, submissions); a form to create one by its title, points (20) and due date, which opens its editor.
- The editor (`/workspace/$orgId/classes/$classId/assignments/$assignmentId`): title, points, category (the class's, or none), "Visible à partir du", "À rendre le" (the org's wall clock), the instructions in the Markdown editor; "Enregistrer", "Ouvrir le devoir" (a draft), "Supprimer le brouillon" (nobody submitted); then "Rendus": each active student, "Rendu le … (version n)" opening the revisions newest first with their text and files, or "Pas encore rendu". Read only in an archived class.
- The student's class page has a "Devoirs" card (read with the rest of the page: no shift): each assignment with "À rendre", "Rendu" or "Non rendu" and its due date; opened: the instructions and the form (text, files added one at a time under 10 MB, removed; "Rendre le devoir"); after a conflict the draft stays and the stored text shows above it (the next save replaces it); past the due date (the device's clock moving it on time) or in a read-only class, the submission read only.
- fr and ar.

## Tests
`internal/assignments/assignments_test.go` (`TestAssignments`, MinIO: the refusals at creation (no due date, due before opening, title, points, another class's category), another org `404`, a student, the admin, an impersonation `403`; created: a draft and its manual column; unseen as a draft (list and save); opened: seen; a submission's refusals (empty, a lab's file, another's file, a file twice, six files, too long); the first save with a file, the same again (no revision), a stale rev (409 with the stored one), a second save; audits; the student's view; the professor's list, the revisions newest first with the file, the download by the professor, not by a classmate, another org `404`; the column's due date kept and its deletion refused, the assignment's deletion refused; updated through the assignment; past the due date `409`; a pending member `404`; an archived class `409`; a draft deleted with its column). `internal/attendance/deletion_test.go` (the text kept, the file and its object gone), `purge_test.go` (the assignment's tables emptied with the class, its file deleted), `internal/files/cleanup_test.go` (the new reference to `files`), `internal/server/server_test.go` (the routes). Web `Assignments.test.tsx` (the professor's tab, editor, opening, submissions and revisions; the student's submission, the conflict keeping the draft, read only past the due date; the keys), `ClassesPages.test.tsx` (the tab).

## Review (applied)
The gradebook's column update and delete lock the assignment's row first (a save in flight finishes before a moved due date or a deletion, which then sees its submission); an assignment whose column has a rattrapage column is refused `409 has_rattrapage` (it was a foreign-key error); the student's form is keyed on the assignment, so a refetch never replaces a draft, and follows the stored submission after its own save; the editor is keyed on the assignment, so "Ouvrir" keeps unsaved edits.

## Open
Grading from the submissions, the pending cell while a submission waits for its grade, per-student extensions (M5-T02b); the export of submissions (M5-T07); the due date's passing is not pushed to an open page (the device's clock closes the form; the server's word is final).
