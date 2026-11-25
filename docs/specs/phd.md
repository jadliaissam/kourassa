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
| `GET /app/phd/students?q=` | Professor | Bounded search (limit 20) of active student accounts in the active org. Empty `q` lists up to 20; non-empty `q` must be 2–100 characters (`400 invalid_query`). |
| `GET /app/phd/professors?q=` | Professor | Bounded search (limit 20) of active professors in the active org via `org_memberships` for co-supervisor selection. |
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
