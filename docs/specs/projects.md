# Projects and internships (M12)

Plan: `docs/plans/M12.md`. Standalone supervision workspace for student projects and internships (`pfe`, `internship`, `project`): supervisor-student links, goals and milestones, meetings, versioned report submissions with feedback, and project messaging.

## Model, links, access (M12-T01a)

Code: `backend/internal/projects`, migration `00139_projects.sql`, queries `internal/db/queries/projects.sql`.

### Data
- `projects(id, org_id, supervisor_id, semester_id, title, kind, state, description_md, company_name, external_supervisor, starts_on, ends_on, archived_at, created_at, updated_at)`:
  - Org-scoped with **org RLS** (`app_enable_org_rls`), belonging to `(org_id, supervisor_id)` where `supervisor_id` references `accounts(id)` (`NO ACTION`).
  - `semester_id`: optional (`NULL` allowed); composite FK `(semester_id, org_id)` to `semesters (id, org_id)` with `ON DELETE SET NULL (semester_id)`.
  - `kind`: `'pfe' | 'internship' | 'project'`.
  - `state`: `'active' | 'completed' | 'archived'` (default `'active'`). `archived_at` is non-null iff `state = 'archived'`.
  - `title`: 1–200 characters (trimmed, no control or format/bidi characters).
  - `description_md`: Markdown up to 50,000 characters (CRLF/CR normalized to LF, trimmed, no control characters other than `\n` and `\t`).
  - `company_name`, `external_supervisor`: optional strings up to 200 characters (trimmed, no control or format characters).
  - `starts_on`, `ends_on`: optional calendar dates (`YYYY-MM-DD`); when both are set, `starts_on <= ends_on`.
  - `kourassa_app`: `SELECT, INSERT, DELETE` and column `UPDATE` (no `org_id` or `supervisor_id` change).
- `project_students(project_id, org_id, account_id, created_at)`:
  - Composite PK `(project_id, account_id)`, composite FK `(project_id, org_id)` to `projects (id, org_id)` `ON DELETE CASCADE`, `account_id` referencing `accounts (id)` (`NO ACTION`), org RLS (`app_enable_org_rls`), `kourassa_app` `SELECT, INSERT, DELETE`.
  - At most 6 linked students per project.
- **Data rights & privacy:**
  - `app_purge_student` re-points `project_students.account_id` to the org's `"Ancien étudiant #N"` tombstone account (with `purge_student` policy `TO CURRENT_USER`).
  - `app_merge_students` removes duplicate `project_students` links where both kept and absorbed accounts share a project and re-points remaining `project_students.account_id` rows to the kept account (with `merge_students` policy `TO CURRENT_USER`).
  - `projects.supervisor_id` is `not_student` (`NO ACTION`), untouched by student merge/purge.

### Access and read-only rules
- **Professor routes** (`authz.Professor`): scoped to the professor's active org (`a.ActiveOrgID`, verified active in `org_memberships`) and owner (`supervisor_id = a.AccountID`). Another org's professor, a colleague in the same org, or the owner switched to another active org gets `404 not_found`. Admin and students get `403 forbidden`.
- **Student routes** (`authz.Student`): scoped to `a.ActiveOrgID` and projects linked to `a.AccountID` via `project_students`. Unlinked students in the same org or students in another org get `404 not_found`. Admin and professors get `403 forbidden`. Student responses include `read_only` (`state = 'archived'`, archived org, or inactive supervisor) and omit teammates' emails and institutional IDs.
- **Impersonation:** reads (`GET`) are allowed; all writes are refused (`403 read_only_impersonation`).
- **Archived org:** all professor writes in an archived org are refused (`409 org_archived`).
- **Archived project (`state = 'archived'`):** writes (`PATCH` non-state fields, `DELETE`, `POST/DELETE` student links) are refused with `409 project_archived`. Unarchiving (`PATCH` changing `state` from `'archived'` to `'active'` or `'completed'` with no other field edits, while the org is active) is allowed.

### API
| Route | Access | Behaviour |
|---|---|---|
| `GET /app/projects?state=&kind=&q=&limit=&cursor=` | Professor | Bounded keyset-paginated list (`limit` 1–50, default 50, newest first) with optional `state` (`active\|completed\|archived`) and `kind` (`pfe\|internship\|project`) filters and title / student search `q` (PX-T05s); each project includes `students` and `attention`. |
| `POST /app/projects` | Professor | Creates a project in the active org (`org_id` optional in body; if present must match active org). Optional `student_ids` (up to 6 active students in same org). Returns `201 {project}`. |
| `GET /app/projects/{id}` | Professor | Returns `200 {project}` with `students`. |
| `PATCH /app/projects/{id}` | Professor | Partial update of `title`, `kind`, `description_md`, `company_name`, `external_supervisor`, `semester_id`, `state`, `starts_on`, `ends_on`. Unchanged save writes nothing. Returns `200 {project}`. |
| `DELETE /app/projects/{id}` | Professor | Deletes an active or completed project (cascading `project_students`). Refused when archived (`409 project_archived`). Returns `204`. |
| `GET /app/projects/students?q=` | Professor | Bounded search (limit 20) of active student accounts in the active org (excluding disabled, pending deletion, and former accounts) by `display_name`, `email`, or `institutional_id`. Empty `q` lists up to 20 active students; non-empty `q` must be 2–100 characters (`400 invalid_query`). Names match on both versions (`display_name`, `display_name_ar`); each option has `alt_name`, the version not shown, or `null` (N-T03s). |
| `POST /app/projects/{id}/students` | Professor | Body `{account_id}`: links an active student of the same org (max 6 per project; `409 too_many_students`, `409 already_linked`, `409 student_not_active`, `404 not_found`). Returns `201 {project}`. |
| `DELETE /app/projects/{id}/students/{studentId}` | Professor | Unlinks a student from the project. Returns `204` (`404 not_found` if not linked). |
| `GET /app/me/projects?limit=&cursor=` | Student | Bounded keyset-paginated list (1–50, default 50, newest first) of projects linked to the caller; each project includes `attention` (PX-T05s). |
| `GET /app/me/projects/{id}` | Student | Returns `200 {project}` for a project linked to the caller, else `404`. |

Errors: `400 invalid_title`, `invalid_kind`, `invalid_state`, `invalid_description`, `invalid_company_name`, `invalid_external_supervisor`, `invalid_dates`, `invalid_semester`, `invalid_account`, `invalid_query` (student search and list `q`), `bad_limit`, `bad_cursor`; `409 project_archived`, `org_archived`, `too_many_students`, `already_linked`, `student_not_active`.

Audit (org set, IDs/codes/field names only):
- `project.created` (`{kind}`, optional `semester`, `students` count)
- `project.updated` (`{fields, state}`)
- `project.deleted` (`{kind, state}`)
- `project.student_linked` (`{student}`)
- `project.student_unlinked` (`{student}`)

### Tests
- `internal/db/rls_test.go`: `projects` and `project_students` in `TestCrossTenant`.
- `internal/attendance/m10_data_test.go` (`TestStudentPurgeCoversEveryAccountReference`) and `internal/studentmerge/studentmerge_test.go` (`TestMergeCoversEveryAccountReference`).
- `internal/projects/projects_test.go`: validation, CRUD, partial patch & null-clearing, no-op save, archive/unarchive rules, student search & link/unlink bounds, student reads, IDOR/cross-org/colleague/impersonation/archived-org access, audit assertions, merge & purge checks.
- `internal/projects/plans_test.go`: `EXPLAIN ANALYZE` as `kourassa_app` under RLS with noise data.
- `internal/server/server_test.go`: route access matrix coverage for all 10 routes.

### Screens
- Creating a project: the dialog also takes up to 6 students (optional, same search as the project page; sent as `student_ids`) and opens the new project on success.
- Archiving a project and unlinking a student ask for confirmation. Delete is not in the action row of the Details tab; it is in its "more actions" menu (absent when the project is read-only). The professor's project page is described in "Professor project page (PX-T03)".

## Milestones (M12-T02a)

Code: `backend/internal/projects/milestones.go`, migration `00140_project_milestones.sql`, queries `internal/db/queries/projects.sql`.

### Data
- `project_milestones(id, org_id, project_id, title, description_md, due_at, position, status, completed_at, created_by, created_at, updated_at)`:
  - Org-scoped with **org RLS** (`app_enable_org_rls`), composite FK `(project_id, org_id)` to `projects (id, org_id)` `ON DELETE CASCADE`, index `(project_id, position, id)`.
  - `title`: 1–200 characters (trimmed, no control or format/bidi characters).
  - `description_md`: Markdown up to 10,000 characters (CRLF/CR normalized to LF, trimmed, no control characters other than `\n` and `\t`).
  - `due_at`: optional `timestamptz` deadline; parsed as wall-clock `YYYY-MM-DDTHH:MM` in the org's time zone (`""` or `null` clears it) and returned as RFC3339 or `null`.
  - `position`: 0-based `integer >= 0`, kept contiguous (`0..n-1`) on create, reorder, and delete.
  - `status`: `'todo' | 'in_progress' | 'done'` (default `'todo'`). `completed_at` is non-null iff `status = 'done'` (set on transition to `'done'`, preserved when editing other fields while `'done'`, cleared otherwise).
  - `created_by`: `uuid NOT NULL REFERENCES accounts (id)` (`NO ACTION`, professor account; `not_student` in student purge/merge coverage).
  - `kourassa_app`: `SELECT, INSERT, DELETE` and column `UPDATE (title, description_md, due_at, position, status, completed_at, updated_at)`.
- Bounded to at most 100 milestones per project (`409 milestone_limit`).
- **Data rights:** a linked student's export holds her projects' milestones (`project_milestones.csv`, PX-T01s; never `created_by`); no account column of hers, so purge and merge need no change. `data-rights.md` "Projects fixes (PX-T01s)".

### Access and notifications
- **Professor routes** (`authz.Professor`): owner-only (`supervisor_id = a.AccountID`) in `a.ActiveOrgID`; colleague or other org gets `404`. Writes require an active org membership, active org (`409 org_archived`), and non-archived project (`409 project_archived`).
- **Student routes** (`authz.Student`): linked students (`project_students`) in `a.ActiveOrgID`; unlinked or other-org students get `404`. Status updates are refused when `read_only` (`409 project_archived`, `409 org_archived`, `409 supervisor_inactive`).
- **Impersonation:** `GET` allowed; all writes refused (`403 read_only_impersonation`).
- **Bell notifications (`internal/notify`):** creating a milestone (`project.milestone_created`) or changing/setting/clearing its `due_at` (`project.milestone_due`) notifies active linked students of the project (bell + `notification.created` realtime push on `user:{id}`, never emailed). Editing only `title`, `description_md`, or `status` and student status updates notify nothing.

### API
| Route | Access | Behaviour |
|---|---|---|
| `GET /app/projects/{id}/milestones` | Professor | Lists milestones ordered by `position, id` (max 100). Returns `200 {milestones}`. |
| `POST /app/projects/{id}/milestones` | Professor | Body `{title, description_md?, due_at?}`. Appends at `position = count` (cap 100 -> `409 milestone_limit`). Returns `201 {milestone}`. |
| `PATCH /app/projects/{id}/milestones/{mid}` | Professor | Partial update of `title`, `description_md`, `due_at`, `status`. Sets/clears `completed_at`. Unchanged save writes nothing. Returns `200 {milestone}`. |
| `PUT /app/projects/{id}/milestones/reorder` | Professor | Body `{ids}`: exact non-empty permutation of project milestone IDs (`400 invalid_order`). Unchanged order writes nothing. Returns `200 {milestones}`. |
| `DELETE /app/projects/{id}/milestones/{mid}` | Professor | Deletes milestone and compacts subsequent positions. Returns `204`. |
| `GET /app/me/projects/{id}/milestones` | Student | Lists milestones ordered by `position, id` for a linked project. Returns `200 {milestones}`. |
| `PATCH /app/me/projects/{id}/milestones/{mid}` | Student | Body `{status}` (`todo \| in_progress \| done`). Sets/clears `completed_at`. Unchanged status writes nothing. Returns `200 {milestone}`. |

Errors: `400 invalid_title`, `invalid_description`, `invalid_due_at`, `invalid_status`, `invalid_order`; `409 milestone_limit`, `project_archived`, `org_archived`, `supervisor_inactive`.

Audit (org set, IDs/codes/field names only):
- `project.milestone_created` (`{milestone, has_due}`)
- `project.milestone_updated` (`{milestone, fields, status}`)
- `project.milestone_reordered` (`{moved}`)
- `project.milestone_deleted` (`{milestone}`)
- `project.milestone_status` (`{milestone, from, to}`)

### Tests
- `internal/projects/milestones_test.go`: CRUD, validation, limit (100), partial patch & null-clearing, no-op saves, `completed_at` lifecycle, reorder permutation & gap compaction, student reads & status updates, IDOR/colleague/org/impersonation/archived/inactive-supervisor refusals, bell notifications & realtime events, audit assertions, project delete cascade.
- `internal/projects/plans_test.go`, `internal/db/rls_test.go`, `internal/attendance/m10_data_test.go`, `internal/studentmerge/studentmerge_test.go`, `internal/server/server_test.go`, `internal/server/impersonation_test.go`.

## Meetings (M12-T03a)

Code: `backend/internal/projects/meetings.go`, migration `00141_project_meetings.sql`, queries `internal/db/queries/projects.sql`.

### Data
- `project_meetings(id, org_id, project_id, title, scheduled_at, location, agenda_md, minutes_md, state, created_by, created_at, updated_at)`:
  - Org-scoped with **org RLS** (`app_enable_org_rls`), composite FK `(project_id, org_id)` to `projects (id, org_id)` `ON DELETE CASCADE`, index `(project_id, scheduled_at DESC, id DESC)`.
  - `title`: 1–200 characters (trimmed, no control or format/bidi characters).
  - `scheduled_at`: required `timestamptz`; parsed either as RFC3339 or as wall-clock `YYYY-MM-DDTHH:MM` in the org's time zone, and returned as UTC RFC3339.
  - `location`: optional single-line string up to 200 characters (trimmed, no control or format/bidi characters; defaults to `""`).
  - `agenda_md`: Markdown up to 10,000 characters (CRLF/CR normalized to LF, trimmed, no control characters other than `\n` and `\t`; defaults to `""`).
  - `minutes_md`: Markdown up to 20,000 characters (CRLF/CR normalized to LF, trimmed, no control characters other than `\n` and `\t`; defaults to `""`).
  - `state`: `'scheduled' | 'held' | 'cancelled'` (default `'scheduled'`).
  - `created_by`: `uuid NOT NULL REFERENCES accounts (id)` (`NO ACTION`, professor account; `not_student` in student purge/merge coverage).
  - `kourassa_app`: `SELECT, INSERT, DELETE` and column `UPDATE (title, scheduled_at, location, agenda_md, minutes_md, state, updated_at)`.
- Bounded to at most 200 meetings per project (`409 meeting_limit`).

### Access and notifications
- **Professor routes** (`authz.Professor`): owner-only (`supervisor_id = a.AccountID`) in `a.ActiveOrgID`; colleague, switched active org, or other org gets `404`. Writes require an active org membership, active org (`409 org_archived`), and non-archived project (`409 project_archived`).
- **Student routes** (`authz.Student`): linked students (`project_students`) in `a.ActiveOrgID`; unlinked or other-org students get `404`. Read-only for students.
- **Impersonation:** `GET` allowed; all writes refused (`403 read_only_impersonation`).
- **Bell notifications (`internal/notify`):** scheduling a meeting (`project.meeting_scheduled`) or rescheduling (`scheduled_at` change), cancelling (`state` -> `'cancelled'`), or reopening (`'cancelled'` -> `'scheduled'`) a meeting (`project.meeting_updated`) notifies active linked students of the project (bell + `notification.created` realtime push on `user:{id}`, never emailed). Editing only `title`, `location`, `agenda_md`, `minutes_md`, marking `held`, or deleting a meeting notifies nothing.

### API
| Route | Access | Behaviour |
|---|---|---|
| `GET /app/projects/{id}/meetings` | Professor | Lists meetings ordered by `scheduled_at DESC, id DESC` (max 200). Returns `200 {meetings}`. |
| `POST /app/projects/{id}/meetings` | Professor | Body `{title, scheduled_at, location?, agenda_md?}` (`state = 'scheduled'`, cap 200 -> `409 meeting_limit`). Returns `201 {meeting}`. |
| `PATCH /app/projects/{id}/meetings/{mid}` | Professor | Partial update of `title`, `scheduled_at`, `location`, `agenda_md`, `minutes_md`, `state`. Unchanged save writes nothing. Returns `200 {meeting}`. |
| `DELETE /app/projects/{id}/meetings/{mid}` | Professor | Deletes meeting. Returns `204`. |
| `GET /app/me/projects/{id}/meetings` | Student | Lists meetings ordered by `scheduled_at DESC, id DESC` for a linked project. Returns `200 {meetings}`. |

Errors: `400 invalid_title`, `invalid_scheduled_at`, `invalid_location`, `invalid_agenda`, `invalid_minutes`, `invalid_state`; `409 meeting_limit`, `project_archived`, `org_archived`.

Audit (org set, IDs/codes/field names only):
- `project.meeting_created` (`{meeting, scheduled_at}`)
- `project.meeting_updated` (`{meeting, fields, state}`)
- `project.meeting_deleted` (`{meeting}`)

### Tests
- `internal/projects/meetings_test.go`: CRUD, validation (wall-clock & RFC3339 `scheduled_at`, location, agenda/minutes, state), limit (200), ordering (`scheduled_at DESC, id DESC`), partial patch & no-op saves, student reads, IDOR/colleague/org/impersonation/archived refusals, bell notifications & realtime events, audit assertions, project delete cascade.
- `internal/projects/plans_test.go`, `internal/db/rls_test.go`, `internal/attendance/m10_data_test.go`, `internal/studentmerge/studentmerge_test.go`, `internal/server/server_test.go`, `internal/server/impersonation_test.go`.

### Screens
- Professor and student see two sections with headings: **upcoming** (`state = 'scheduled'` and `scheduled_at` in the future, soonest first), then **past and cancelled** (everything else, latest first). A section with no meeting is not shown.
- A meeting still `scheduled` whose time has passed is listed under past, keeps its "scheduled" status and carries a "date passed" tag. A meeting moves there on time without a reload. The API order and the 200 cap are unchanged.

## Versioned reports (M12-T04a)

Code: `backend/internal/projects/reports.go`, migration `00142_project_reports.sql`, queries `internal/db/queries/projects.sql`.

### Data
- `project_reports(id, org_id, project_id, rev, note_md, submitted_by, created_at)`:
  - Org-scoped with **org RLS** (`app_enable_org_rls`), composite FK `(project_id, org_id)` to `projects (id, org_id)` `ON DELETE CASCADE`, unique `(project_id, rev)`, composite unique `(id, project_id, org_id)`, index `(project_id, rev DESC)`.
  - `rev`: 1-based `integer >= 1`, monotonically incremented (`max(rev) + 1`) under the project lock (`GetMyProjectForUpdate`).
  - `note_md`: optional Markdown up to 10,000 characters (CRLF/CR normalized to LF, trimmed, no control characters other than `\n` and `\t`; defaults to `""`).
  - `submitted_by`: `uuid NOT NULL REFERENCES accounts (id)` (`NO ACTION`).
  - Immutable versions: `kourassa_app` has `SELECT, INSERT` only.
- `project_report_files(report_id, file_id, org_id, project_id, position)`:
  - Composite PK `(report_id, file_id)`, composite FK `(report_id, project_id, org_id)` to `project_reports (id, project_id, org_id)` `ON DELETE CASCADE`, `file_id` referencing `files (id)` (`NO ACTION`), index `(file_id)`, org RLS (`app_enable_org_rls`), `kourassa_app` `SELECT, INSERT`.
  - 1–5 files per version (`files` with `purpose = 'project_report'`, `owner_kind = 'org'`, any type, at most 10 MiB / org limit, uploaded by the caller in the active org).
- Bounded to at most 50 report versions per project (`409 report_limit`).
- **Data rights & privacy:**
  - `app_merge_students` re-points `project_reports.submitted_by` to the kept account (with `merge_students` policy `TO CURRENT_USER`).
  - `app_purge_student` moves `project_reports.submitted_by` to the org's `"Ancien étudiant #N"` tombstone account (with `purge_student` policy `TO CURRENT_USER`), and deletes `project_report_files` rows for the purged student's files before deleting those `files` rows (with `purge_student` policy `TO CURRENT_USER`).
  - `app_unreferenced_org_files` and `app_delete_unreferenced_file` exclude files referenced by `project_report_files`.

### Access and notifications
- **Professor routes** (`authz.Professor`): owner-only (`supervisor_id = a.AccountID`) in `a.ActiveOrgID`; colleague, switched active org, or other org gets `404`.
- **Student routes** (`authz.Student`): linked students (`project_students`) in `a.ActiveOrgID`; unlinked or other-org students get `404`. Submitting a report is refused when `read_only` (`409 project_archived`, `409 org_archived`, `409 supervisor_inactive`).
- **Impersonation:** `GET` allowed; `POST` refused (`403 read_only_impersonation`).
- **Bell notifications (`internal/notify`):** submitting a report (`project.report_submitted`) notifies the project's supervisor (`{project, project_title, report, rev}` — bell + `notification.created` realtime push on `user:{id}`, never emailed).

### API
| Route | Access | Behaviour |
|---|---|---|
| `GET /app/projects/{id}/reports` | Professor | Lists report versions ordered by `rev DESC` (max 50), with `submitted_by`, `submitted_by_name`, and `files` (`[{id, name, mime, size}]`). Returns `200 {reports}`. |
| `GET /app/projects/{id}/reports/files/{fileId}/download` | Professor | Redirects (`302`) to a presigned download URL for a file attached to a report of this project. |
| `GET /app/me/projects/{id}/reports` | Student | Lists report versions ordered by `rev DESC` (max 50) for a linked project. Returns `200 {reports}`. |
| `POST /app/me/projects/{id}/reports` | Student | Body `{note_md?, file_ids}` (1–5 uploaded `project_report` files belonging to the caller in `org_id`; cap 50 -> `409 report_limit`). Returns `201 {report}`. |
| `GET /app/me/projects/{id}/reports/files/{fileId}/download` | Student | Redirects (`302`) to a presigned download URL for a file attached to a report of this linked project. |

Errors: `400 invalid_note`, `invalid_files`, `invalid_file_id`; `409 report_limit`, `project_archived`, `org_archived`, `supervisor_inactive`, `upload_missing`, `upload_mismatch`.

Audit (org set, IDs/codes/field names only):
- `project.report_submitted` (`{report, rev, files}`)

### Tests
- `internal/projects/reports_test.go`: MinIO presigned upload/download, version increments & concurrency, 1–5 files, cap 50, IDOR/colleague/org/impersonation/archived/inactive-supervisor refusals, bell notifications & realtime events, audit assertions, project delete cascade.
- `internal/projects/plans_test.go`, `internal/db/rls_test.go`, `internal/files/cleanup_test.go`, `internal/attendance/m10_data_test.go`, `internal/studentmerge/studentmerge_test.go`, `internal/server/server_test.go`.

## Report feedback (M12-T05a)

Code: `backend/internal/projects/feedback.go`, migration `00143_project_report_feedback.sql`, queries `internal/db/queries/projects.sql`.

### Data
- `project_report_feedback(id, org_id, project_id, report_id, author_id, status, comment_md, created_at)`:
  - Org-scoped with **org RLS** (`app_enable_org_rls`), composite FK `(report_id, project_id, org_id)` to `project_reports (id, project_id, org_id)` `ON DELETE CASCADE`, `author_id` `uuid NOT NULL REFERENCES accounts (id)` (`NO ACTION`).
  - `status`: `'approved' | 'needs_revision' | 'commented'`.
  - `comment_md`: Markdown up to 10,000 characters (CRLF/CR normalized to LF, trimmed, no control characters other than `\n` and `\t`; defaults to `""`). Required (non-empty) when `status = 'commented'` (`400 invalid_comment`).
  - Indexes `(report_id, created_at DESC, id DESC)` and `(project_id, created_at DESC)`.
  - Immutable entries: `kourassa_app` has `SELECT, INSERT` only.
- Bounded to at most 50 feedback entries per report version (`409 feedback_limit`).

### Access and notifications
- **Professor route** (`authz.Professor`): owner-only (`supervisor_id = a.AccountID`) in `a.ActiveOrgID`; colleague, switched active org, or other org gets `404`. `rid` must belong to `project_id` and `org_id` (`404` otherwise). Posting feedback is refused when `read_only` (`409 project_archived`, `409 org_archived`).
- **Impersonation:** `POST` refused (`403 read_only_impersonation`).
- **Bell notifications (`internal/notify`):** posting feedback (`project.report_feedback`) notifies active linked students (`{project, project_title, report, rev, status}` — bell + `notification.created` realtime push on `user:{id}`, never emailed).

### API
| Route | Access | Behaviour |
|---|---|---|
| `POST /app/projects/{id}/reports/{rid}/feedback` | Professor | Body `{status, comment_md?}`. Validates `status`, `comment_md` (required if `status = 'commented'`), cap 50 per report version (`409 feedback_limit`). Returns `201 {feedback}`. |
| `GET /app/projects/{id}/reports` | Professor | Includes `feedback: []ReportFeedback` (newest first, with `id`, `status`, `comment_md`, `author_name`, `created_at`), batch-loaded. |
| `GET /app/me/projects/{id}/reports` | Student | Includes `feedback: []ReportFeedback` (newest first), batch-loaded. |

Errors: `400 invalid_status`, `invalid_comment`; `409 feedback_limit`, `project_archived`, `org_archived`.

Audit (org set, IDs/codes/field names only):
- `project.report_feedback` (`{report, rev, feedback, status}`)

### Tests
- `internal/projects/feedback_test.go`, `internal/projects/plans_test.go`, `internal/db/rls_test.go`, `internal/attendance/m10_data_test.go`, `internal/studentmerge/studentmerge_test.go`, `internal/server/server_test.go`.

### Screens
- Each report version has a button that opens its feedback form; one form is open at a time (an unsent draft is kept while another version is open, and cleared on cancel).
- No verdict is preselected: submitting without one is refused with an error on the verdict field.

## Project messaging (M12-T06a)

Code: `backend/internal/projects/chat.go`, `backend/internal/chat`, migration `00144_project_chat.sql`, queries `internal/db/queries/projects.sql` and `internal/db/queries/chat.sql`.

### Data
- Extends `chat_channels` to support `kind = 'project'`:
  - `class_id` becomes nullable on `chat_channels`, `chat_messages`, and `chat_reads`; `chat_channels` gains `UNIQUE (id, org_id)` and `chat_messages` / `chat_reads` gain composite FKs `(channel_id, org_id) REFERENCES chat_channels (id, org_id) ON DELETE CASCADE` so project channel deletion cascades cleanly.
  - `project_id uuid` (nullable) with composite FK `(project_id, org_id) REFERENCES projects (id, org_id) ON DELETE CASCADE`, unique partial index `(project_id) WHERE kind = 'project'`, and CHECK constraint enforcing `(kind = 'dm') = (member_id IS NOT NULL)`, `(kind = 'project') = (project_id IS NOT NULL)`, and `(kind = 'project') = (class_id IS NULL)`.
  - One channel per project, created on project creation (and backfilled for existing projects, or lazily ensured on non-read-only access).
  - Deleting a project cascades to its `chat_channels` row, its `chat_messages` (releasing any attached files via `chat_messages_release_file_on_delete`), and its `chat_reads`.
  - Student purge (`app_purge_student`) and student merge (`app_merge_students`) already handle `chat_messages`, `chat_reads`, and `project_students` across all channel kinds.
  - Student data export (PX-T01s): her own project messages are in `chat_messages.csv` (channel `project`, a `project` column with the project's title, the class empty), under the class chat's rules; this resolves the v2.0 known limit (the export used to inner-join `classes`). Detail and the survey of other class-only assumptions: `data-rights.md` "Projects fixes (PX-T01s)".

### Access, validation, and realtime
- **Professor routes** (`authz.Professor`): owner-only (`supervisor_id = a.AccountID`) in `a.ActiveOrgID`; colleague, switched active org, or other org gets `404`.
- **Student routes** (`authz.Student`): linked students only (`project_students`) in `a.ActiveOrgID`; unlinked students or other orgs get `404`.
- **Impersonation:** `GET` allowed; `POST` refused (`403 read_only_impersonation`).
- **Read-only states:** `POST` is refused when the project is archived (`409 project_archived`), the org is archived (`409 org_archived`), or the supervisor is inactive (`409 supervisor_inactive`). `GET` continues to work and includes `read_only` and `can_send`.
- **Reuses `internal/chat`:** message body normalization/validation (1–2,000 chars, or empty with attachment), `client_id` idempotency (`200` on resend in same channel, `409 client_id_reused` in another channel), attachments (`file_id` or single-element `attachment_ids` of `chat_attachment`), rate limiting, read-mark advancement, and `chat.message` / `chat.deleted` / `chat.typing` realtime events emitted to the supervisor's and active linked students' `user:{account_id}` topics.

### API
| Route | Access | Behaviour |
|---|---|---|
| `GET /app/projects/{id}/chat?before=&after=&limit=` | Professor | Ensures/returns `{channel, messages, more}` for the project's channel (bounded 1–50, default 50), including `unread` and `last_read_id`. |
| `POST /app/projects/{id}/chat/messages` | Professor | Body `{client_id, body, file_id?, attachment_ids?, reply_to?}`. Reuses `internal/chat` send pipeline; returns `201 {message}` (or `200 {message}` on resend). |
| `GET /app/me/projects/{id}/chat?before=&after=&limit=` | Student | Ensures/returns `{channel, messages, more}` for the linked project's channel, including `unread`, `last_read_id`, `read_only`, and `can_send`. |
| `POST /app/me/projects/{id}/chat/messages` | Student | Body `{client_id, body, file_id?, attachment_ids?, reply_to?}`. Refuses archived/inactive/impersonation; returns `201 {message}` (or `200 {message}` on resend). |

### Tests
- `internal/projects/chat_test.go`, `internal/projects/plans_test.go`, `internal/chat/*_test.go`, `internal/server/server_test.go`.

## List attention and search (PX-T05s)

Code: `backend/internal/projects/attention.go`, queries `ListProjects` (search) and `ListProjectAttentionBatch` in `internal/db/queries/projects.sql`. No migration: the existing per-project indexes serve it.

### Search (`GET /app/projects?q=`)
- `q` matches the project's title or the display name of a linked student, case-insensitive, as a literal substring (`%`, `_` and `\` are escaped).
- Validation as the student search: text with a control character is refused; after trimming, an empty `q` means no search, otherwise 2–100 characters (`400 invalid_query`).
- Combines with `state`, `kind` and the keyset cursor (same order, same page size). A cursor is only meaningful with the filters it came from.
- `GET /app/me/projects` has no search; `q` there is ignored.

### Attention
Every item of both lists carries `attention`, computed at request time for the page's projects in one batch query (at most 50 projects, no per-project query). Single-project reads (`GET /app/projects/{id}`, `GET /app/me/projects/{id}`) do not carry it. Reading a list never creates a chat channel and never moves a read mark.

The rules are the overviews' (PX-T03, PX-T04), so a list flag and the project's overview agree:

| Field | Professor | Student | Rule |
|---|---|---|---|
| `overdue_milestones` | yes | yes | Milestones not `done` whose `due_at` has passed. |
| `report_awaiting_feedback` | yes | | The latest report version has no feedback at all (a comment counts as feedback). |
| `past_scheduled_meetings` | yes | | Meetings still `scheduled` whose `scheduled_at` has passed (not later than now). |
| `revision_requested` | | yes | The latest feedback other than a comment on the latest report version is `needs_revision`. |
| `no_report` | | yes | No report version yet, on an `active` project. |
| `needs_action` | yes | yes | Any of the role's to-do fields above is set. |
| `next_due_at` | yes | yes | Earliest `due_at` still ahead among milestones not `done`, or `null`. |
| `next_meeting_at` | yes | yes | Earliest `scheduled_at` still ahead among `scheduled` meetings, or `null`. |
| `unread` | yes | yes | The caller's unread messages in the project discussion, as the discussion tab counts them (others' messages after her read mark, deleted ones excluded, capped at 100); `0` when the channel does not exist yet. |

- **Read-only projects** (`read_only`: archived project, archived org, inactive supervisor): the overview hides its to-do list, so the to-do fields are `0`/`false` and `needs_action` is `false`. `next_due_at`, `next_meeting_at` and `unread` are still given, as the overview still shows the next meeting and the tab its unread count.
- **Completed projects** are not read-only: their to-do fields are filled as on an active one (the overview lists them too). `no_report` needs an `active` project.
- **Impersonation:** the lists are reads and are allowed; attention is the impersonated account's.

### Tests
- `internal/projects/attention_test.go`: each field for both roles, read-only zeroing, completed projects, unread without creating a channel or moving a read mark, search by title and student name, escaping, validation, search with filters and cursor, impersonation read.
- `internal/projects/plans_test.go`: `EXPLAIN ANALYZE` of the search and of `ListProjectAttentionBatch` under RLS with noise data.

## Professor project page (PX-T03)

Code: `web/src/workspace/projects/` (one file per tab; `ProjectHeader`, `ProjectTabs`, `ProjectOverview`, `ExpandButton`, `RowMenu` and `MarkdownText` are shared with the student page). Route `/workspace/$orgId/projects/$projectId`.

- **Header:** title, kind, state, linked students' names; "add students" opens Details (hidden when read-only or at 6).
- **Tabs** in the `tab` search parameter: overview (default, no parameter), `plan`, `meetings`, `reports`, `discussion`, `details`; an unknown value shows the overview. Links without a parameter (notifications) open the overview. A tab change replaces the history entry. On phones the tab row scrolls sideways.
- A tab is mounted on its first visit and stays mounted, hidden: unsaved text survives a change of tab. Leaving the page drops it.
- **Overview:** to do (the latest report version without feedback, overdue milestones, scheduled meetings whose time has passed), the next meeting, milestones done out of the total; each item opens its tab. The to-do list is hidden on a read-only project, and "nothing to do" is only said when all three lists were read.
- **Plan:** compact rows; the status is changed in place; edit, move up/down and delete in the row's menu; the description opens on demand.
- **Meetings:** upcoming, then past. A scheduled meeting has "close meeting": one form with the minutes, which saves them and sets the state `held`. Full edit and delete in the row's menu.
- **Reports:** the latest version is open, the older ones collapsed.
- **Discussion:** the project chat; the tab shows the unread count. Only the visible tab marks messages read.
- **Details:** the information is read, with "Edit"; students; complete, reactivate, archive, unarchive, delete (delete in a menu).
- Limits (students, milestones, meetings, report versions, feedback) are shown only when reached.
- Descriptions, agendas, minutes, notes and comments are rendered as Markdown (lazy renderer, `markdown.md`).
- Read-only (archived project, impersonation): a banner; no add, edit or close controls.

## Project lists (PX-T06)

Code: `web/src/pages/ProjectsPages.tsx`, `web/src/pages/StudentProjectsPages.tsx`, `web/src/workspace/projects/ListAttention.tsx` and `attention-order.ts`.

- **Professor filters** (`/workspace/$orgId/projects`): `state`, `kind` and `q` in the URL. No `state` shows the active projects; `completed`, `archived` and `all` are the other values (`active` is read as no `state`, so older links work).
- **Search:** title or student name, sent after a 200 ms rest once it has 2 characters (up to 100); typing replaces the history entry. Kind and state still apply.
- **Empty states:** no project at all; none active (default view); no search result; none with these filters. All but the first offer "all states" when not already shown.
- **Student list:** every linked project, no filters or search; one project and no further page opens directly.
- **Each card:** title, students (professor) or supervisor (student), the earlier of the next due date and the next meeting, and the `attention` flags as icon and text. Professor: report to review, overdue milestones, meetings to close, unread. Student: overdue milestones, revision asked, no report yet, unread.
- **Order:** over the loaded pages, projects with `needs_action`, then those with unread messages only, then the rest; server order within each group. "Show more" never reorders the cards of a group, but a loaded project of an earlier group is placed above the later groups.
- **Freshness:** the lists are read again on each visit; project changes, sent or deleted messages and the discussion's read mark also invalidate them.

## Student screens (PX-T04)

Code: `web/src/pages/StudentProjectsPages.tsx` (list), `web/src/workspace/projects/student/` (page, one file per tab). Routes `/home/projects` and `/home/projects/$projectId`.

- **Navigation (PX-T07):** the student's "Projects" tab shows only with at least one linked project (any state), and always on the project pages; direct URLs work either way. It reads the list's first page (cached 5 minutes; hidden while unknown or after a failed read) and reads it again on a `project.*` notification. The professor's navigation is unchanged.
- **One project:** when the list holds exactly one project and no further page, `/home/projects` replaces itself with that project, and the project page has no "back to the list" link. While the list is unknown the link is not shown.
- **Page:** the professor page's header, tabs and rules (`tab` search parameter, panels mounted on first visit, only the visible discussion marks messages read).
- **Overview:** to do (a revision asked on the latest report version, that is, its latest feedback other than a comment is `needs_revision`; overdue milestones; no report yet on an active project), the next meeting, milestone progress. The to-do list is hidden on a read-only project.
- **Plan:** compact rows; the status is changed in place; the description opens on demand.
- **Meetings:** upcoming, then past; read only.
- **Reports:** the latest version open, the older ones collapsed. "Submit a version" opens the form; several files can be chosen at once (up to 5 per version, extra ones are left out with a notice; a refused file does not stop the others). The note and uploaded files survive a change of tab; cancel drops them and stops the upload. The limit of 50 is shown only when reached.
- **Details:** the project's facts, description and teammates; read only.
- Descriptions, agendas, minutes, notes and comments are rendered as Markdown.
- Read-only (archived project or organisation, inactive supervisor, impersonation): a banner; no status change or submission.
