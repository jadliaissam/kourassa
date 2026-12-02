# PhD supervision (M13)

Plan: `docs/plans/M13.md`. Standalone PhD supervision workspace: PhD records, minimal co-supervisors (view + comment), comments, thesis stages, yearly progress reports, publications and conferences, and timeline.

## Model, co-supervisors, comments, access (M13-T01a)

Code: `backend/internal/phd`, migration `00145_phd_records.sql`, queries `internal/db/queries/phd.sql`.

### Data
- `phd_records(id, org_id, supervisor_id, student_id, title, abstract_md, laboratory, specialty, enrollment_year, state, started_on, defended_on, created_at, updated_at)`:
  - Org-scoped with **org RLS** (`app_enable_org_rls`), owned by `(org_id, supervisor_id)` where `supervisor_id` references `accounts(id)` (`NO ACTION`) and `student_id` references `accounts(id)` (`NO ACTION`).
  - `title`: 1–300 characters (trimmed, no control or format/bidi characters).
  - `abstract_md`: Markdown up to 10,000 characters (CRLF/CR normalized to LF, trimmed, no control characters other than `\n` and `\t`).
  - `laboratory`, `specialty`: optional strings up to 200 characters (trimmed, no control or format/bidi characters).
  - `enrollment_year`: `smallint` in `1990..2100`.
  - `state`: `'active' | 'defended' | 'suspended' | 'archived'` (default `'active'`).
  - `started_on`, `defended_on`: optional calendar dates (`YYYY-MM-DD`); when both are set, `started_on <= defended_on`.
  - `kourassa_app`: `SELECT, INSERT, DELETE` and column `UPDATE` (no `org_id`, `supervisor_id`, or `student_id` change).
- `phd_cosupervisors(phd_id, org_id, professor_id, added_at)`:
  - Composite PK `(phd_id, professor_id)`, composite FK `(phd_id, org_id)` to `phd_records(id, org_id)` `ON DELETE CASCADE`, `professor_id` referencing `accounts(id)` (`NO ACTION`), org RLS (`app_enable_org_rls`), `kourassa_app` `SELECT, INSERT, DELETE`.
  - At most 3 co-supervisors per PhD record. Each co-supervisor must be an active professor account with an active `org_memberships` row in the same org, and cannot be the record's `supervisor_id`.
- `phd_comments(id, org_id, phd_id, author_id, target_kind, target_id, body_md, created_at)`:
  - Composite FK `(phd_id, org_id)` to `phd_records(id, org_id)` `ON DELETE CASCADE`, `author_id` referencing `accounts(id)` (`NO ACTION`), org RLS (`app_enable_org_rls`), `kourassa_app` `SELECT, INSERT` (immutable).
  - `target_kind`: `'record' | 'stage' | 'report' | 'publication'` (default `'record'`).
  - `target_id`: optional UUID of the targeted sub-entity.
  - `body_md`: Markdown 1–10,000 characters (CRLF/CR normalized to LF, trimmed, no control characters other than `\n` and `\t`).
- **Data rights & privacy:**
  - `app_purge_student` re-points `phd_records.student_id` and `phd_comments.author_id` to the org's `"Ancien étudiant #N"` tombstone account (with `purge_student` policies `TO CURRENT_USER`).
  - `app_merge_students` re-points `phd_records.student_id` and `phd_comments.author_id` to the kept student account (with `merge_students` policies `TO CURRENT_USER`).
  - `phd_records.supervisor_id` and `phd_cosupervisors.professor_id` are `not_student` (`NO ACTION`), untouched by student merge/purge.

### Access and read-only rules
- **Professor routes** (`authz.Professor`): scoped to the professor's active org (`a.ActiveOrgID`, verified active in `org_memberships`).
  - Supervisor (`supervisor_id = a.AccountID`) has full read/write access.
  - Linked co-supervisor (`phd_cosupervisors.professor_id = a.AccountID`) has **view + comment** access only (`GET /app/phd`, `GET /app/phd/{id}`, `GET /app/phd/{id}/comments`, `POST /app/phd/{id}/comments`). Supervisor-only mutations (`PATCH /app/phd/{id}`, `DELETE /app/phd/{id}`, `POST/DELETE /app/phd/{id}/cosupervisors`) return `403 forbidden` to a linked co-supervisor.
  - Another org's professor, an unlinked colleague in the same org, or a supervisor switched to another active org gets `404 not_found`. Admin and students get `403 forbidden`.
- **Student routes** (`authz.Student`): scoped to `a.ActiveOrgID` and records where `student_id = a.AccountID`. Unlinked students or other orgs get `404 not_found`. Admin and professors get `403 forbidden`. Student responses include `read_only` (`state = 'archived'`, archived org, or inactive supervisor) and omit co-supervisors' emails.
- **Impersonation:** reads (`GET`) are allowed; all writes are refused (`403 read_only_impersonation`).
- **Archived org:** all writes in an archived org are refused (`409 org_archived`).
- **Archived PhD record (`state = 'archived'`):** writes (`PATCH` non-state fields, `DELETE`, `POST/DELETE` co-supervisors, `POST` comments) are refused with `409 phd_archived`. Unarchiving (`PATCH` changing `state` from `'archived'` to `'active' | 'defended' | 'suspended'` with no other field edits while the org is active) is allowed.

### API
| Route | Access | Behaviour |
|---|---|---|
| `GET /app/phd?state=&limit=&cursor=` | Professor | Bounded keyset-paginated list (`limit` 1–50, default 50, newest first) where caller is supervisor or linked co-supervisor; includes `role` (`supervisor \| cosupervisor`), `student`, and `cosupervisors`. |
| `POST /app/phd` | Professor | Creates a PhD record in the active org for an active student (`student_id`). Returns `201 {phd}`. |
| `GET /app/phd/{id}` | Professor | Returns `200 {phd}` for supervisor or linked co-supervisor. |
| `PATCH /app/phd/{id}` | Professor | Supervisor only. Partial update of `title`, `abstract_md`, `laboratory`, `specialty`, `enrollment_year`, `state`, `started_on`, `defended_on`. Unchanged save writes nothing. Returns `200 {phd}`. |
| `DELETE /app/phd/{id}` | Professor | Supervisor only. Deletes a non-archived PhD record (cascading co-supervisors and comments). Returns `204`. |
| `GET /app/phd/students?q=` | Professor | Bounded search (limit 20) of active student accounts in the active org. Empty `q` lists up to 20; non-empty `q` must be 2–100 characters (`400 invalid_query`). Names match on both versions (`display_name`, `display_name_ar`); each option has `alt_name`, the version not shown, or `null` (N-T03s). |
| `GET /app/phd/professors?q=` | Professor | Bounded search (limit 20) of active professors in the active org via `org_memberships` for co-supervisor selection. Names match on both versions (`display_name`, `display_name_ar`); each option has `alt_name`, the version not shown, or `null` (N-T03s). |
| `POST /app/phd/{id}/cosupervisors` | Professor | Supervisor only. Body `{professor_id}`: links an active professor in the org (max 3, not self). Returns `201 {phd}`. |
| `DELETE /app/phd/{id}/cosupervisors/{professorId}` | Professor | Supervisor only. Unlinks a co-supervisor. Returns `204`. |
| `GET /app/phd/{id}/comments?limit=&cursor=` | Professor | Supervisor or linked co-supervisor. Bounded keyset-paginated comments (1–50, default 50, newest first). |
| `POST /app/phd/{id}/comments` | Professor | Supervisor or linked co-supervisor. Body `{body_md, target_kind?, target_id?}`. Sends bell notification (`phd.comment`) to student + other active supervisors. Returns `201 {comment}`. |
| `GET /app/me/phd?limit=&cursor=` | Student | Bounded keyset-paginated list (1–50, default 50, newest first) of PhD records for the caller in the active org. |
| `GET /app/me/phd/{id}` | Student | Returns `200 {phd}` for the caller's record, else `404`. |
| `GET /app/me/phd/{id}/comments?limit=&cursor=` | Student | Bounded keyset-paginated comments (1–50, default 50, newest first). |
| `POST /app/me/phd/{id}/comments` | Student | Body `{body_md, target_kind?, target_id?}`. Sends bell notification (`phd.comment`) to active supervisor + co-supervisors. Returns `201 {comment}`. |

Errors: `400 invalid_title`, `invalid_abstract`, `invalid_laboratory`, `invalid_specialty`, `invalid_enrollment_year`, `invalid_state`, `invalid_dates`, `invalid_account`, `invalid_query`, `invalid_body`, `invalid_target_kind`, `invalid_target_id`, `bad_limit`, `bad_cursor`, `cannot_cosupervise_self`; `403 forbidden`, `read_only_impersonation`; `409 phd_archived`, `org_archived`, `supervisor_inactive`, `student_not_active`, `professor_not_active`, `too_many_cosupervisors`, `already_linked`.

Audit (org set, IDs/codes/field names only):
- `phd.created` (`{student, enrollment_year}`)
- `phd.updated` (`{fields, state}`)
- `phd.deleted` (`{state}`)
- `phd.cosupervisor_added` (`{professor}`)
- `phd.cosupervisor_removed` (`{professor}`)
- `phd.comment_created` (`{comment, target_kind}`)

### Tests
- `internal/db/rls_test.go`: `phd_records`, `phd_cosupervisors`, `phd_comments` in `TestCrossTenant`.
- `internal/attendance/m10_data_test.go` (`TestStudentPurgeCoversEveryAccountReference`) and `internal/studentmerge/studentmerge_test.go` (`TestMergeCoversEveryAccountReference`).
- `internal/phd/phd_test.go`: validation, CRUD, partial patch & null-clearing, no-op save, archive/unarchive rules, student & professor search, co-supervisor link/unlink bounds & self/non-member refusals, co-supervisor view+comment vs 403 on mutations, student reads & comments, bell notifications, IDOR/cross-org/colleague/impersonation/archived-org access, audit assertions, merge & purge checks.
- `internal/phd/plans_test.go`: `EXPLAIN ANALYZE` as `kourassa_app` under RLS with noise data.
- `internal/server/server_test.go`: route access matrix coverage for all 15 routes.

Student navigation (PX-T07): the "PhD" tab shows only with at least one PhD record, and always on the PhD pages; direct URLs work either way. It reads `GET /app/me/phd` (cached 5 minutes; hidden while unknown or after a failed read) and reads it again on a `phd.*` notification. The professor's navigation is unchanged.

## Thesis stages (M13-T02a)

Code: `backend/internal/phd/stages.go`, migration `00147_phd_stages.sql`, queries `internal/db/queries/phd.sql`.

### Data
- `phd_stages(id, org_id, phd_id, title, description_md, due_on, position, status, completed_at, created_by, created_at, updated_at)`:
  - Org-scoped with **org RLS** (`app_enable_org_rls`), composite FK `(phd_id, org_id)` to `phd_records (id, org_id)` `ON DELETE CASCADE`, index `(phd_id, position, id)`.
  - `title`: 1–200 characters (trimmed, no control or format/bidi characters).
  - `description_md`: Markdown up to 10,000 characters (CRLF/CR normalized to LF, trimmed, no control characters other than `\n` and `\t`).
  - `due_on`: optional calendar date (`YYYY-MM-DD`, `""` or `null` clears it).
  - `position`: 0-based `integer >= 0`, kept contiguous (`0..n-1`) on create, reorder, and delete.
  - `status`: `'todo' | 'in_progress' | 'done'` (default `'todo'`). `completed_at` is non-null iff `status = 'done'` (set on transition to `'done'`, preserved when editing other fields while `'done'`, cleared otherwise).
  - `created_by`: `uuid NOT NULL REFERENCES accounts (id)` (`NO ACTION`, supervisor professor account; `not_student` in student purge/merge coverage).
  - `kourassa_app`: `SELECT, INSERT, DELETE` and column `UPDATE (title, description_md, due_on, position, status, completed_at, updated_at)`.
- Bounded to at most 100 stages per PhD record (`409 stage_limit`).

### Access and notifications
- **Professor routes** (`authz.Professor`): scoped to `a.ActiveOrgID` (verified active in `org_memberships`).
  - Supervisor (`supervisor_id = a.AccountID`) has full read/write access when the org and PhD record are not archived.
  - Linked co-supervisor (`phd_cosupervisors.professor_id = a.AccountID`) can read (`GET /app/phd/{id}/stages`); all stage mutations (`POST`, `PATCH`, `PUT .../reorder`, `DELETE`) return `403 forbidden`.
  - Unlinked colleague or other org gets `404 not_found`.
- **Student routes** (`authz.Student`): linked PhD student (`student_id = a.AccountID`) in `a.ActiveOrgID` can read (`GET /app/me/phd/{id}/stages`); unlinked or other-org students get `404 not_found`.
- **Impersonation:** `GET` allowed; all writes refused (`403 read_only_impersonation`).
- **Archived org / PhD record:** writes refused with `409 org_archived` / `409 phd_archived`.
- **Bell notifications (`internal/notify`):** creating a stage (`event = "created"`) or completing a stage (`before.status != 'done' -> 'done'`, `event = "completed"`) emits `phd.stage` (`{phd, phd_title, stage, stage_title, event}`) to the active linked PhD student and active co-supervisors (excluding the actor; bell + `notification.created` realtime push on `user:{id}`, never emailed). Non-completion edits, status moves away from `'done'`, reorders, and deletes notify nothing.

### API
| Route | Access | Behaviour |
|---|---|---|
| `GET /app/phd/{id}/stages` | Professor | Supervisor or linked co-supervisor. Lists stages ordered by `position, id` (max 100). Returns `200 {stages}`. |
| `POST /app/phd/{id}/stages` | Professor | Supervisor only. Body `{title, description_md?, due_on?}`. Appends at `position = count` (cap 100 -> `409 stage_limit`). Returns `201 {stage}`. |
| `PATCH /app/phd/{id}/stages/{stageId}` | Professor | Supervisor only. Partial update of `title`, `description_md`, `due_on`, `status`. Sets/clears `completed_at`. Unchanged save writes nothing. Returns `200 {stage}`. |
| `PUT /app/phd/{id}/stages/reorder` | Professor | Supervisor only. Body `{ids}`: exact non-empty permutation of PhD record stage IDs (`400 invalid_order`). Unchanged order writes nothing. Returns `200 {stages}`. |
| `DELETE /app/phd/{id}/stages/{stageId}` | Professor | Supervisor only. Deletes stage and compacts subsequent positions. Returns `204`. |
| `GET /app/me/phd/{id}/stages` | Student | Linked PhD student only, else `404`. Lists stages ordered by `position, id` (max 100). Returns `200 {stages}`. |

Errors: `400 invalid_title`, `invalid_description`, `invalid_due_on`, `invalid_status`, `invalid_order`; `403 forbidden`, `read_only_impersonation`; `404 not_found`; `409 stage_limit`, `phd_archived`, `org_archived`.

Audit (org set, IDs/codes/field names only):
- `phd.stage_created` (`{stage, has_due}`)
- `phd.stage_updated` (`{stage, fields, status}`)
- `phd.stages_reordered` (`{moved}`)
- `phd.stage_deleted` (`{stage}`)

### Tests
- `internal/phd/phd_test.go`: stage CRUD, validation, limit (100), partial patch & null-clearing, no-op saves, `completed_at` lifecycle, reorder permutation & gap compaction, co-supervisor read vs `403` on mutations, student reads, IDOR/cross-PhD/colleague/org/impersonation/archived/inactive-member refusals, bell notifications (`phd.stage`) & realtime events, audit assertions, PhD record delete cascade.
- `internal/phd/plans_test.go`, `internal/db/rls_test.go`, `internal/attendance/m10_data_test.go`, `internal/studentmerge/studentmerge_test.go`, `internal/server/server_test.go`.

## Yearly progress reports (M13-T03a)

Code: `backend/internal/phd/reports.go`, migration `00148_phd_yearly_reports.sql`, queries `internal/db/queries/phd.sql`, file purpose `files.PurposePhdReport`.

### Data
- `phd_yearly_reports(id, org_id, phd_id, year_label, summary_md, state, reviewer_note_md, reviewed_at, reviewed_by, created_at, updated_at)`:
  - Org-scoped with **org RLS** (`app_enable_org_rls`), composite FK `(phd_id, org_id)` to `phd_records (id, org_id)` `ON DELETE CASCADE`, `UNIQUE (phd_id, year_label)` (one report per academic year; also the list index).
  - `year_label`: academic year `YYYY-YYYY` whose second year follows the first (`1990-1991` .. `2099-2100`; trimmed; also a table `CHECK`).
  - `summary_md`: required Markdown, 1–10,000 characters (CRLF/CR normalized to LF, trimmed, no control characters other than `\n` and `\t`).
  - `state`: `'submitted' | 'reviewed'` (default `'submitted'`). `reviewed_at` and `reviewed_by` are non-null iff `state = 'reviewed'`.
  - `reviewer_note_md`: optional Markdown up to 10,000 characters (same normalization).
  - `reviewed_by`: `uuid REFERENCES accounts (id)` (`NO ACTION`, the supervisor professor; `not_student` in student purge/merge coverage).
  - No `submitted_by` column: only the record's linked student submits, so the submitter is `phd_records.student_id` (already moved by student merge/purge).
  - `kourassa_app`: `SELECT, INSERT` and column `UPDATE (summary_md, state, reviewer_note_md, reviewed_at, reviewed_by, updated_at)`; no `DELETE` (reports go with their PhD record).
- `phd_yearly_report_files(report_id, file_id, org_id, phd_id, position)`:
  - PK `(report_id, file_id)`, composite FK `(report_id, phd_id, org_id)` to `phd_yearly_reports (id, phd_id, org_id)` `ON DELETE CASCADE`, `file_id` referencing `files (id)`, index on `file_id`, org RLS, `kourassa_app` `SELECT, INSERT, DELETE` (a revision replaces the set).
  - 0–5 ordered attachments per report.
  - The same own file may be attached to several reports, of one PhD record or of several (one link per report). Detaching it from one report (a revision) leaves the other links; the file is unreferenced, and swept, only once no link is left.
- Bounded to at most 20 reports per PhD record (`409 report_limit`); lists return at most 20.
- **Files:** `purpose = 'phd_report'`: uploaded by a student in the active org via `POST /app/files`, **PDF or DOCX only** (`400 type_not_allowed`), at most 10 MB (`400 file_too_large`), professors refused (`403 forbidden`). The generic `GET /app/files/{id}` serves it to its uploader only; the supervisor and co-supervisors read it only through the PhD report download routes (file attached to a report of that record, else `404`).
- **Data rights & privacy:**
  - `app_purge_student` deletes the purged student's `phd_yearly_report_files` links before deleting the student's files; the reports (summary, review) stay on the record, which now points at the tombstone account (as project reports do).
  - `app_merge_students` needs no change: files move to the kept account (`files.owner_id`) and the record's `student_id` moves, so the kept student reads the reports and downloads the files.
  - `app_unreferenced_org_files`, `app_delete_unreferenced_file`, `app_member_delete_files` and `app_delete_class_member` treat `phd_yearly_report_files.file_id` as a reference (attached files are never swept, nor deleted by a class member delete). Files detached by a revision or by a PhD record delete become unreferenced and are swept by the hourly cleanup.
  - Student data export of reports: "Data rights (M13-T06a)".

### Access and notifications
- **Student routes** (`authz.Student`): linked PhD student (`student_id = a.AccountID`) in `a.ActiveOrgID`; unlinked or other-org students get `404 not_found`. Writes (`POST`, `PATCH`) are refused with `409 phd_archived`, `org_archived` or `supervisor_inactive` (`ReadOnlyReason`, as for student comments).
  - A revision (`PATCH`) is allowed only while `state = 'submitted'` (`409 report_reviewed` after a review). No student delete.
  - Order of checks: a read-only pre-check (record access `404`, `ReadOnlyReason` `409`, for `PATCH` the report `404` / `409 report_reviewed`) runs before any attached file is checked in the bucket (`409 upload_missing` / `upload_mismatch`); the write transaction repeats every check under its locks.
- **Professor routes** (`authz.Professor`): scoped to `a.ActiveOrgID` (verified active in `org_memberships`).
  - Supervisor and linked co-supervisors read reports and download their files.
  - Only the supervisor reviews (`PUT .../review`); a co-supervisor gets `403 forbidden` (checked before payload validation), an unlinked colleague or another org `404 not_found`. Review writes are refused with `409 phd_archived` / `org_archived`.
  - Co-supervisors comment on a report through `POST /app/phd/{id}/comments` with `target_kind = 'report'`.
- **Report comments:** `target_kind = 'report'` requires a `target_id` naming a yearly report of the same PhD record (`400 invalid_target_id` otherwise), on both professor and student comment routes.
- **Impersonation:** `GET` (lists, downloads) allowed; all writes refused (`403 read_only_impersonation`).
- **Bell notifications (`internal/notify`):** `phd.report` (`{phd, phd_title, report, year_label, event}`), bell + `notification.created` realtime push on `user:{id}`, never emailed:
  - `event = "submitted"` (new report) and `"updated"` (a revision that changes something): to the active supervisor and active co-supervisors.
  - `event = "reviewed"` (first review or a changed note): to the active linked student and active co-supervisors.
  - The actor is never notified; no-op saves notify nothing.

### API
| Route | Access | Behaviour |
|---|---|---|
| `GET /app/phd/{id}/reports` | Professor | Supervisor or linked co-supervisor. Reports newest academic year first (`year_label DESC`, max 20), each with `files` and `reviewer_name`. Returns `200 {reports}`. |
| `PUT /app/phd/{id}/reports/{reportId}/review` | Professor | Supervisor only. Body `{reviewer_note_md?}`. Sets `state = 'reviewed'`, `reviewed_at`, `reviewed_by`. Reviewing again replaces the note (new `reviewed_at`); the same note on a reviewed report writes nothing. Returns `200 {report}`. |
| `GET /app/phd/{id}/reports/files/{fileId}/download` | Professor | Supervisor or linked co-supervisor. `302` to a presigned download of a file attached to a report of this record, else `404`. |
| `GET /app/me/phd/{id}/reports` | Student | Linked PhD student. Same list as the professor route (reviewer note included). Returns `200 {reports}`. |
| `POST /app/me/phd/{id}/reports` | Student | Body `{year_label, summary_md, file_ids?}` (0–5 distinct own `phd_report` files, checked in the bucket). Returns `201 {report}`. |
| `PATCH /app/me/phd/{id}/reports/{reportId}` | Student | While `submitted`. Partial `{summary_md?, file_ids?}`; `file_ids` replaces the attached set in the given order. Unchanged save writes nothing. Returns `200 {report}`. |
| `GET /app/me/phd/{id}/reports/files/{fileId}/download` | Student | Linked PhD student. `302` to a presigned download, else `404`. |

Report shape: `{id, phd_id, year_label, summary_md, state, reviewer_note_md, reviewed_at, reviewed_by, reviewer_name, files: [{id, name, mime, size}], created_at, updated_at}`.

Errors: `400 invalid_year_label`, `invalid_summary`, `invalid_files`, `invalid_file_id`, `invalid_note`, `invalid_target_id`, `type_not_allowed`, `file_too_large`; `403 forbidden`, `read_only_impersonation`; `404 not_found`; `409 report_exists`, `report_limit`, `report_reviewed`, `upload_missing`, `upload_mismatch`, `phd_archived`, `org_archived`, `supervisor_inactive`.

Audit (org set, target `phd`, IDs/codes/field names only):
- `phd.report_submitted` (`{report, year_label, files}`)
- `phd.report_updated` (`{report, fields, files?}`)
- `phd.report_reviewed` (`{report, year_label, first, has_note}`)

Choices where the plan is silent (safest option): one report per academic year; the student may revise until it is reviewed and never deletes; a review is final for the student (no reopen) but the supervisor may update the note; attachments are optional (0–5), PDF/DOCX, 10 MB; at most 20 reports per record; report comments must target an existing report of the record.

### Tests
- `internal/phd/reports_test.go`: upload type/size/role rules, submit validation, duplicate year, `upload_missing`, list/download access matrix (supervisor, co-supervisor, student, colleague, other org, other student, admin, cross-record file IDOR, generic file route owner-only), report comment target validation, revision (no-op, file replacement), supervisor-only review (no-op, re-review), `report_reviewed`, impersonation, archived record/org, 20-report cap, bell notifications (`phd.report`) and no email, audit assertions, cleanup protection, PhD record delete cascade, student merge and purge; one file shared by several reports and records; refusals (`report_reviewed`, `phd_archived`, `org_archived`, `supervisor_inactive` on `POST` and `PATCH`) answered before the bucket check.
- `internal/classes/member_delete_phd_test.go`: a member's file also attached to a PhD report is not chosen by `app_member_delete_files`, and `app_delete_class_member`'s delete-time re-check keeps it under a stale choice (both clauses mutation-checked).
- `internal/phd/plans_test.go`: `EXPLAIN ANALYZE` of the report queries as `kourassa_app` under RLS with noise data.
- `internal/db/rls_test.go` (`phd_yearly_reports`, `phd_yearly_report_files` in `TestCrossTenant`), `internal/files/cleanup_test.go` (file references), `internal/attendance/m10_data_test.go`, `internal/studentmerge/studentmerge_test.go`, `internal/server/server_test.go` (7 new routes).

## Publications and conferences (M13-T04a)

Code: `backend/internal/phd/deliverables.go`, migration `00149_phd_deliverables.sql`, queries `internal/db/queries/phd.sql`.

### Data
- `phd_deliverables(id, org_id, phd_id, kind, title, venue, year, status, doi_or_url, authors_text, notes_md, created_by_role, created_at, updated_at)`:
  - Org-scoped with **org RLS** (`app_enable_org_rls`), composite FK `(phd_id, org_id)` to `phd_records (id, org_id)` `ON DELETE CASCADE`, index `(phd_id, year DESC NULLS FIRST, created_at DESC, id DESC)` (the list order).
  - `kind`: `'journal' | 'conference' | 'book_chapter' | 'patent'` (required).
  - `title`: 1–300 characters (trimmed, no control or format/bidi characters).
  - `venue`: optional, up to 300 characters (same rules).
  - `year`: optional `smallint` in `1990..2100`.
  - `status`: `'draft' | 'submitted' | 'accepted' | 'published'` (default `'draft'`).
  - `doi_or_url`: optional, up to 500 characters (counted in characters, not bytes, by both the API and the table `CHECK`), no whitespace or control characters. Either a DOI `10.<4–9 digits>/<suffix>` (a leading `doi:` is dropped) or an absolute `http`/`https` URL with a host and no user info. Every other scheme (`javascript:`, `data:`, `vbscript:`, `ftp:`, relative paths) is refused (`400 invalid_doi_or_url`); a table `CHECK` repeats the rule.
  - `authors_text`: optional single line up to 2,000 characters (same rules as `title`).
  - `notes_md`: optional Markdown up to 10,000 characters (CRLF/CR normalized to LF, trimmed, no control characters other than `\n` and `\t`).
  - `created_by_role`: `'supervisor' | 'student'`, the party that added the entry. It is a role, not an account ID: the supervisor never changes and `phd_records.student_id` already follows student merge/purge, so the table holds **no account reference**.
  - `kourassa_app`: `SELECT, INSERT, DELETE` and column `UPDATE (kind, title, venue, year, status, doi_or_url, authors_text, notes_md, updated_at)` (no `org_id`, `phd_id` or `created_by_role` change).
- Bounded to at most 100 entries per PhD record (`409 deliverable_limit`); lists return at most 100.
- **Data rights & privacy:** no account column, so `app_purge_student`, `app_merge_students` and class member delete need no change. After a purge the student's entries stay on the record (now pointing at the tombstone account, as reports do); after a merge the kept student holds them, edits them and deletes the student-added ones. Student data export: "Data rights (M13-T06a)".

### Access and notifications
- **Professor routes** (`authz.Professor`): scoped to `a.ActiveOrgID` (verified active in `org_memberships`).
  - Supervisor and linked co-supervisors read entries.
  - Only the supervisor creates, updates and deletes; a co-supervisor gets `403 forbidden`, an unlinked colleague or another org `404 not_found`. Writes are refused with `409 phd_archived` / `org_archived`.
  - Order of checks (as for stages): the body is decoded first, so malformed JSON or an unknown field is `400 bad_request` before any role check; then access (`404`), role (`403 forbidden`) and the archived checks (`409`); field validation (`400 invalid_*`) comes last, so a co-supervisor gets `403` even for a well-formed body with invalid fields.
  - Co-supervisors comment on an entry through `POST /app/phd/{id}/comments` with `target_kind = 'publication'`.
- **Student routes** (`authz.Student`): linked PhD student (`student_id = a.AccountID`) in `a.ActiveOrgID`; unlinked or other-org students get `404 not_found`. Writes are refused with `409 phd_archived`, `org_archived` or `supervisor_inactive` (`ReadOnlyReason`, as for student comments).
- **Who may change what:** the supervisor and the student both create entries and update any entry of the record (plan decision 5). Each party **deletes only the entries its own party added** (`created_by_role`); deleting an entry of the other party is `403 not_author`, so neither can erase the other party's record of a publication. A whole record still goes with `DELETE /app/phd/{id}`.
- **Publication comments:** `target_kind = 'publication'` requires a `target_id` naming an entry of the same PhD record (`400 invalid_target_id` otherwise), on both professor and student comment routes. Deleting an entry leaves its comments on the record.
- **Impersonation:** `GET` allowed; all writes refused (`403 read_only_impersonation`).
- **Bell notifications (`internal/notify`):** `phd.deliverable` (`{phd, phd_title, deliverable, deliverable_title, kind, status, event}`), bell + `notification.created` realtime push on `user:{id}`, never emailed. `event = "created"` (new entry) and `"status_changed"` (an update that changes `status`) go to the other parties: the active linked student, the active supervisor (for a student write) and active co-supervisors. The actor is never notified; other edits, no-op saves and deletes notify nothing.

### API
| Route | Access | Behaviour |
|---|---|---|
| `GET /app/phd/{id}/deliverables` | Professor | Supervisor or linked co-supervisor. Entries ordered `year DESC NULLS FIRST, created_at DESC, id DESC` (max 100). Returns `200 {deliverables}`. |
| `POST /app/phd/{id}/deliverables` | Professor | Supervisor only. Body `{kind, title, venue?, year?, status?, doi_or_url?, authors_text?, notes_md?}`. Returns `201 {deliverable}` (`created_by_role = 'supervisor'`). |
| `PATCH /app/phd/{id}/deliverables/{deliverableId}` | Professor | Supervisor only, any entry. Partial update of the same fields; `null` or `""` clears `venue`, `doi_or_url`, `authors_text`, `notes_md`, and `null` clears `year`; `kind`, `title`, `status` cannot be null. Unchanged save writes nothing. Returns `200 {deliverable}`. |
| `DELETE /app/phd/{id}/deliverables/{deliverableId}` | Professor | Supervisor only, supervisor-added entries (`403 not_author` otherwise). Returns `204`. |
| `GET /app/me/phd/{id}/deliverables` | Student | Linked PhD student. Same list. Returns `200 {deliverables}`. |
| `POST /app/me/phd/{id}/deliverables` | Student | Same body. Returns `201 {deliverable}` (`created_by_role = 'student'`). |
| `PATCH /app/me/phd/{id}/deliverables/{deliverableId}` | Student | Any entry of the record, same rules as the professor route. Returns `200 {deliverable}`. |
| `DELETE /app/me/phd/{id}/deliverables/{deliverableId}` | Student | Student-added entries only (`403 not_author` otherwise). Returns `204`. |

Deliverable shape: `{id, phd_id, kind, title, venue, year, status, doi_or_url, authors_text, notes_md, created_by_role, created_at, updated_at}` (`year` is `null` when unknown).

Errors: `400 invalid_kind`, `invalid_title`, `invalid_venue`, `invalid_year`, `invalid_status`, `invalid_doi_or_url`, `invalid_authors`, `invalid_notes`, `invalid_target_id`, `bad_request`; `403 forbidden`, `not_author`, `read_only_impersonation`; `404 not_found`; `409 deliverable_limit`, `phd_archived`, `org_archived`, `supervisor_inactive`.

Audit (org set, target `phd`, IDs/codes/field names only; `by` is the caller's party, `supervisor | student`):
- `phd.deliverable_created` (`{deliverable, kind, status, by}`)
- `phd.deliverable_updated` (`{deliverable, fields, status, by}`)
- `phd.deliverable_deleted` (`{deliverable, kind, by}`)

Choices where the plan is silent (safest option): each party deletes only its own party's entries; `year` and `venue` are optional (a draft may have neither); links are a DOI or an http(s) URL only; at most 100 entries per record; publication comments must target an existing entry of the record; a bell (no email) on a new entry and on a status change, as for stages and reports.

### Tests
- `internal/phd/deliverables_test.go`: create/patch validation on both routes (unsafe `doi_or_url` schemes, DOI forms, user info, lengths (doi_or_url counted in characters), control and bidi characters), trimming and normalization, partial patch and null-clearing, no-op save, cross-party updates, the delete rule (`not_author`), list order, 100-entry cap, the table `CHECK` on `doi_or_url`, audit without free text, PhD record delete cascade; access matrix (supervisor, co-supervisor `403` before field validation, colleague, other org, other student, admin, role mismatch, cross-record IDOR), publication comment target validation, professor and student impersonation, archived record/org on every write, inactive supervisor, bell notifications (`phd.deliverable`, recipients, events) and no email; student merge and purge.
- `internal/phd/plans_test.go`: `EXPLAIN ANALYZE` of the deliverable queries as `kourassa_app` under RLS with noise data.
- `internal/db/rls_test.go` (`phd_deliverables` in `TestCrossTenant`), `internal/server/server_test.go` (8 new routes).

## Timeline (M13-T05a)

Code: `backend/internal/phd/timeline.go`, query `ListPhdTimeline` in `internal/db/queries/phd.sql`. No table and no migration: the timeline is derived on read from the tables above.

### Events
| `type` | Source | `at` | `source_id` | Other fields |
|---|---|---|---|---|
| `record_created` | `phd_records` | `created_at` | record | `title` (thesis title), `actor_role = supervisor` |
| `report_submitted` | `phd_yearly_reports` | `created_at` | report | `title` (`year_label`), `actor_role = student` |
| `deliverable_added` | `phd_deliverables` | `created_at` | deliverable | `title`, `kind`, `status` (current), `actor_role` (`created_by_role`) |
| `stage_completed` | `phd_stages` with `status = 'done'` | `completed_at` | stage | `title`, `actor_role = supervisor` |
| `report_reviewed` | `phd_yearly_reports` with `state = 'reviewed'` | `reviewed_at` | report | `title` (`year_label`), `actor_name` (reviewer), `actor_role = supervisor` |
| `comment_posted` | `phd_comments` | `created_at` | comment | `kind` (`target_kind`), `target_id`, `excerpt` (first 280 characters of `body_md`), `actor_name` (author), `actor_role` (`supervisor`, `student`, or `cosupervisor` for any other professor) |

- The timeline shows the current state of each source: a stage moved back from `done` leaves it, a re-review shows the latest `reviewed_at` only, a deleted stage, deliverable or record takes its events with it, and a deliverable shows its current status (status changes are not kept).
- It carries no email, no report summary or reviewer note, no deliverable notes, links or authors, and no full comment body; every field is one the same role already reads on the record, stage, report, deliverable or comment routes (students see co-supervisor names, never emails).

### Access
- `GET /app/phd/{id}/timeline` (`authz.Professor`): supervisor or linked co-supervisor in the active org (verified active in `org_memberships`), as `GET /app/phd/{id}/comments`. An unlinked colleague, another org or an unlinked co-supervisor gets `404 not_found`; students and admin `403 forbidden`.
- `GET /app/me/phd/{id}/timeline` (`authz.Student`): the linked PhD student in the active org, else `404 not_found`; professors and admin `403 forbidden`.
- Both are reads: allowed under impersonation and on archived records and orgs. Both roles get the same events.

### API
| Route | Access | Behaviour |
|---|---|---|
| `GET /app/phd/{id}/timeline?limit=&cursor=` | Professor | Newest first, keyset-paginated (`limit` 1–50, default 50). Returns `200 {events, next}`. |
| `GET /app/me/phd/{id}/timeline?limit=&cursor=` | Student | Same. |

Event shape: `{type, at, source_id, title, kind, status, target_id, excerpt, actor_name, actor_role}`; fields that do not apply to a type are `""` (`target_id` is `null`). `next` is an opaque cursor (`""` on the last page).

Order: `at DESC`, then a fixed type rank (`comment_posted` > `report_reviewed` > `stage_completed` > `deliverable_added` > `report_submitted` > `record_created`), then `source_id DESC`, so the order is total and pages never repeat or skip an event. Each source is read through its `phd_id` index with the same keyset and limited to `limit + 1` rows, so one page reads at most `6 × (limit + 1)` rows (stages, reports and deliverables are also capped per record).

Errors: `400 bad_limit`, `bad_cursor`; `403 forbidden`; `404 not_found`.

### Tests
- `internal/phd/timeline_test.go`: every event type and its fields, order with a same-instant tie, identical events for supervisor, co-supervisor, student and impersonation at every page size (pages reassemble the full list), a reopened stage leaving the timeline, no email or report text in the payload, `limit`/`cursor` validation, access matrix (colleague, other org, other student, unknown and malformed id, wrong role, admin, anonymous, unlinked co-supervisor), cross-record isolation; same-instant ties within one type (two comments) and across types (report review, deliverable, report submission) paged at limit 1–3; reads on an archived record and an archived org, under professor impersonation; a co-supervisor whose org membership is disabled gets `404`.
- `internal/phd/plans_test.go`: `EXPLAIN ANALYZE` of `ListPhdTimeline` (first page and a page with a cursor at a real comment, professor and student scopes, custom and generic plans) as `kourassa_app` under RLS with noise data.
- `internal/server/server_test.go` (2 new routes).

## Data rights (M13-T06a)

Code: `backend/internal/datarights/export.go`, queries `ExportPhdRecords`, `ExportPhdStages`, `ExportPhdYearlyReports`, `ExportPhdDeliverables`, `ExportPhdComments` (and `ExportNotifications`, which now names a PhD notification's item) in `internal/db/queries/datarights.sql`. No migration: purge and merge were already covered by `00145` and `00148`.

### Student export (`GET /app/me/export`, withdrawn: DR-T03s)
The route is removed; the collection below is kept, unrouted (`datarights.Archive`), and tested (`data-rights.md`).
Five lists in `data.json` and as CSV, each bounded at the export's row limit like the others (`truncated`), every free-text CSV cell neutralized against formulas (`cell`: a leading `=`, `+`, `-`, `@`, tab or CR gets a `'`; `data.json` keeps the text as stored). Only her records (`phd_records.student_id = account`, active org; RLS backs it) and what hangs on them; never an id, an email, another student's record, nor another person's comment. Audit meta (`student.data_exported`) counts each list. `README.txt` (fr, ar) names them.
- `phd_records.csv` (title, supervisor, cosupervisors, laboratory, specialty, enrollment_year, state, started_on, defended_on, abstract, created_at): oldest first. Supervisor and co-supervisors by display name (co-supervisors joined by `; `, in link order), as `projects.csv` names the supervisor.
- `phd_stages.csv` (phd, position, title, description, status, due_on, completed_at): **decided: in it** (the owner wants the export complete). A stage is a record of her thesis progress (status, completion date), as `project_meetings.csv` carries the supervisor-written meetings of her projects. `position` is 1-based in the CSV and in `data.json`.
- `phd_yearly_reports.csv` (phd, year, summary, files, state, reviewer_note, reviewed_at, created_at, updated_at): her reports with the supervisor's review note, as `project_reports.csv` carries feedback. **Attachments: names only** (joined by `; `, in order), never bytes or links, following M5 (`assignment_files.csv`) and M12 (`project_reports.csv`): she downloads them in the app.
- `phd_deliverables.csv` (phd, kind, title, venue, year, status, doi_or_url, authors, notes, added_by, created_at, updated_at): every entry of her records, the student's and the supervisor's (`added_by` is the role, `created_by_role`).
- `phd_comments.csv` (phd, target_kind, target, comment, created_at): **decided: her own comments only** (`author_id = account`), as `chat_messages.csv` holds her messages only; a supervisor's or co-supervisor's comment is theirs. The target is named by stage title, report academic year or deliverable title (empty for the record or a target since deleted), never by id.
- `notifications.csv`: a `phd.*` notification's item is its `stage_title`, `deliverable_title`, `year_label` or `phd_title`.
- After a merge (`app_merge_students`), the kept account's export holds the absorbed account's records and comments as its own (`student_id`, `author_id` moved).

### Purge, merge, deletes (verified, unchanged)
- **Account deletion (`app_purge_student`):** `phd_records.student_id` and `phd_comments.author_id` move to the org's "former" account; her `phd_yearly_report_files` links and her files go. **Text stays (decided, the project convention):** the record (title, abstract), its stages, the yearly reports' summary and review note, the deliverables and her comments' text stay on the record, now the "former" account's, as project reports' notes do (`projects.md`). They are the supervision's record and are kept as written: anything she typed into them (for example her name in a comment or an authors line) stays. No identity column (id, name, email) points at her any more: the PhD account columns move to the "former" account, whose name and email are not hers, and her account is deleted. `phd_deliverables` and `phd_stages` hold no student reference.
- **Merge (`app_merge_students`):** the same two columns move to the kept account; files follow `files.owner_id`. `TestStudentPurgeCoversEveryAccountReference` and `TestMergeCoversEveryAccountReference` classify every PhD account column (`phd_records.student_id`, `phd_comments.author_id` moved; `phd_records.supervisor_id`, `phd_cosupervisors.professor_id`, `phd_stages.created_by`, `phd_yearly_reports.reviewed_by` not a student's).
- **Class member delete and class purge:** PhD data is not class-scoped, so neither touches it; `app_member_delete_files` and `app_delete_class_member` keep a file attached to a PhD report (`00148`).
- **Org:** there is no org delete (an org is archived, its PhD records read-only); the only class or org exports (attendance, gradebook) are class-scoped and carry no PhD data.

### Tests
- `internal/attendance/m13_data_test.go`: `TestStudentExportM13` (each CSV's header and rows, formula neutralization, the file name, her comment with its target, the notification item, no other student's record, supervisor's or co-supervisor's comment, email or id, the audit counts; after a merge the kept account's export holds both records and both comments); `TestStudentDeletionM13` (after `app_purge_student`: record, stages, report summary, deliverables and comments kept under the "former" account, her comment, summary and authors line kept verbatim, no PhD row or file pointing at her account (deleted), the "former" account without her name or email, her file and link gone, another student's record untouched).
- `internal/phd/plans_test.go`: `EXPLAIN ANALYZE` of the five export queries in the student scope (custom and generic plans), no sequential scan on PhD tables or `files`.
