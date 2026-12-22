# Student presentations (server)

Task PR-T01s. Owner decisions and the derived rules are in
`docs/plans/PRESENTATIONS.md`; this spec covers the server side. The web
screens belong to PR-T02 (professor) and PR-T03 (student).

## 1. Data (migration 00169, additive)

Each table has org RLS (`app_enable_org_rls`), forced, with column GRANTs.
A composite FK keeps each row in its class and org.

| Table | Content |
|---|---|
| `presentations` | `title` (1–200), `description` (≤ 5,000), `scheduled_at` (timestamptz, nullable), `duration_minutes` (1–600, nullable), `room` (1–120, nullable), `status` (`in_progress` default, `ready_to_present`, `done`, `cancelled`, `excused`), `status_motif` (1–500; set exactly when the status is `cancelled`/`excused`, CHECK), `status_changed_at`, `uploads_reopened`, `marks_published_at`. Index (class_id, scheduled_at). FK to classes, CASCADE. |
| `presentation_assignees` | (presentation_id, member_id) PK. FK to presentations CASCADE and to `class_members` (member, class, org) CASCADE. |
| `presentation_categories` | `name` (1–100), `max_points` numeric(6,2) > 0 and ≤ 1,000, `position` 0–19. |
| `presentation_marks` | (category_id, member_id) PK, `value` numeric(6,2) ≥ 0. FKs to the category, to the assignee row and to `class_members`, all CASCADE: unassigning a student or deleting a category drops the matching marks. |
| `presentation_resources` | `file_id` UNIQUE → files (NO ACTION); `member_id` → class_members CASCADE (NULL means the professor uploaded it). |

The rows reference `class_members` and never an account directly, so a
merge (`app_merge_students`) moves them with the membership and needs no
function change.

The migration also replaces these functions with their 00153 and 00157 bodies
plus the presentation steps; Down restores the old bodies and drops the
tables:

- the file cleanup (`app_unreferenced_org_files`, `app_delete_unreferenced_file`);
- the member delete (`app_member_delete_files`, `app_delete_class_member`);
- the student purge (`app_purge_student`).

## 2. API

All routes go through `authz.Registry`.

- **Professor routes** need `authz.Professor` and a class the caller owns in
  the active org (`classes.Owned` for reads, `classes.Locked` for writes).
- **Student routes** need `authz.Student` and an active membership of the
  class plus an assignment to the presentation.
- Every write is refused under impersonation: 403 `read_only_impersonation`.
- On a read-only class (archived class, archived org or inactive owner),
  every write answers 409 `class_read_only`.
- Answers carry `Cache-Control: no-store`.

| Route | Answer, rules |
|---|---|
| `GET /app/classes/{id}/presentations` | `{presentations}` ordered by date, undated ones last |
| `POST /app/classes/{id}/presentations` | 201 `{presentation}`. Body `{title, description, scheduled_at, duration_minutes, room}`. `scheduled_at` is the org's wall clock `YYYY-MM-DDTHH:MM` or null. Errors: 400 `invalid_presentation`; 409 `too_many_presentations` (> 200) |
| `GET /app/classes/{id}/presentations/{pid}` | `{presentation}` |
| `PUT /app/classes/{id}/presentations/{pid}` | Create's body; every field is replaced |
| `DELETE /app/classes/{id}/presentations/{pid}` | 204 |
| `PUT …/{pid}/assignees` | Body `{member_ids}`; the group is replaced. A new member must be an active student of the class (400 `unknown_member`). At most 20 (400 `invalid_assignees`) |
| `PUT …/{pid}/categories` | Body `{categories:[{id, name, max_points}]}`; the list is replaced in that order. `id` null means a new category. A category left out goes with its marks. Errors: 400 `invalid_categories`; 409 `marks_above_max` when a new maximum is below a mark already given |
| `PUT …/{pid}/marks` | Body `{marks:[{member_id, category_id, value}]}`. `value` null clears the cell. The value runs from 0 to the category's maximum with two decimals (400 `invalid_marks`); nothing is written on error |
| `POST` and `DELETE …/{pid}/marks/publish` | Publish or hide the marks; idempotent |
| `PUT …/{pid}/status` | Body `{status, motif}`; any status, including a reset to `in_progress` (400 `invalid_status`) |
| `PUT …/{pid}/uploads` | Body `{reopened}`: reopens the students' uploads after a closing status |
| `POST …/{pid}/resources` | Body `{file_id}`: a file the caller signed with purpose `presentation_resource` and uploaded. 201 `{presentation}`. Errors: 400 `invalid_file_id`; 409 `too_many_resources` (> 20) |
| `GET …/{pid}/resources/{rid}` | 302 to a signed URL |
| `DELETE …/{pid}/resources/{rid}` | 204; any resource, whatever the status |
| `GET /app/me/classes/{id}/presentations` | `{presentations}`: the caller's own only |
| `GET /app/me/classes/{id}/presentations/{pid}` | `{presentation}`; 404 when not assigned |
| `PUT /app/me/classes/{id}/presentations/{pid}/status` | Any assigned student may set any status |
| `POST /app/me/…/{pid}/resources` | 201. Errors: 409 `uploads_closed`, plus the professor route's errors |
| `GET /app/me/…/{pid}/resources/{rid}` | 302: any resource of the presentation |
| `DELETE /app/me/…/{pid}/resources/{rid}` | 204: the caller's own resource only (403 `not_uploader`). Errors: 409 `uploads_closed` |

`Presentation` holds:

- the fields of §1;
- `timezone`, the org's;
- `uploads_open` (`uploads_reopened` is also returned);
- `assignees` `[{member_id, name, status | me}]`;
- `categories`, `max_total`, `marks`, `totals` `[{member_id, total, marked}]`;
- `resources` `[{id, name, mime, size, uploaded_by, by_professor, mine, url}]`.

The professor sees every assignee, including removed ones (with `status`),
and every mark. A student sees:

- only the active assignees, with `me` on their own entry;
- their own marks and total, and only once published;
- never a classmate's marks.

Isolation: a professor who does not own the class, including one from another
org, gets 404. A student calling a professor route, or the admin, gets 403.
A student who is not assigned, or whose membership is not active, gets 404.

## 3. Rules

- **Status.** `cancelled` and `excused` need a motif of 1–500 characters;
  the other statuses refuse one. Only the professor and the assignees see
  the motif. The audit log records `from` and `to`, never the motif.
- **Uploads.** They are open while the status is `in_progress` or
  `ready_to_present`, or after the professor reopens them. A change of status
  (not of the motif alone) closes a reopening again and moves
  `status_changed_at`. The professor's own uploads and removals ignore
  this closure.
- **Removing a resource** deletes only its row. The file goes with the
  hourly unreferenced-file cleanup, after its 24-hour grace period.
- **Total.** A student's total is the sum of their marked categories (null
  when none is marked), out of `max_total`, which is the sum of the maximums.
  Totals are computed when read, never stored.
- **Group.** A removed member keeps their assignment and marks (they come
  back if the member is restored) but loses all access. Deleting the member
  permanently cascades. Unassigning a student drops their marks.
- **Bounds.** Reads are bounded: each detail takes five statements for any
  number of presentations, and every list has a LIMIT. Write limits: 200
  presentations per class, 20 assignees, 20 categories, 20 resources, and
  400 cells per marks write.
- **Audit (ids and counts only):**
  - `presentation.created`, `presentation.updated`, `presentation.deleted`;
  - `presentation.assignees_changed` `{added, removed}`;
  - `presentation.categories_changed` `{count}`;
  - `presentation.marks_changed` `{count}`;
  - `presentation.marks_published`, `presentation.marks_unpublished`;
  - `presentation.status_changed` `{from, to, by}`;
  - `presentation.uploads_reopened` `{reopened}`;
  - `presentation.resource_added` and `presentation.resource_removed`
    `{resource, file}`.
- **Files.** Purpose `presentation_resource` is open to students and
  professors and uses the org's own type and size limits. Through
  `/app/files` only the uploader can read the file; the professor and the
  assignees read it through the routes above.

## 4. Notifications

Bell only: the kinds have no email category and add no template. The payload
is `{class, class_title, presentation, presentation_title}`.

| Kind | To | When |
|---|---|---|
| `presentation.assigned` | the added students (active member and active account) | assignees replaced |
| `presentation.unassigned` | the removed students | assignees replaced |
| `presentation.marks_published` | the assigned students | marks published (each publish action); the payload has no mark |
| `presentation.status_changed` | the class's owner | a student changes the status; the payload adds `status` and `member` (an id), never the motif |

## 5. Calendar and iCal

A presentation becomes an item of kind `presentation` when it has a date and
is not `cancelled` or `excused`:

- the student's calendar shows it when they are an active assignee;
- the professor's calendar shows it for each class they own.

Item fields:

- `start` is the date; `end` is the date plus the duration, or null when
  there is no duration;
- `status` is the presentation's status;
- `presentation.room` is the room.

The window overlap rule applies. The professor's read scans from 600 minutes
before the window so it can use the index.

The feed shows `Exposé · title — class` in French and `عرض` in Arabic. The
room is the LOCATION. The event is busy time. The URL is the class page with
`?tab=presentations`: `/home/classes/{id}` for a student,
`/workspace/{org}/classes/{id}` for the professor.

## 6. Data rights

- **Export.** It adds `presentations` / `presentations.csv`: her assigned
  presentations with date, duration, room, status, motif and the names of her
  own uploads. It adds `presentation_marks` / `presentation_marks.csv`: her
  published marks only. Both are covered in the README text (fr, ar).
- **Student purge.** The rows of her assignments and marks stay with the
  "former" member. The motif of each presentation she is assigned to becomes
  `-`. Her uploaded resources are deleted with their files.
- **Member delete.** Rows cascade. The member's resource files are chosen
  for deletion, unless another member's resource also references them.
- **Merge.** The rows follow the membership.
- **Class purge.** Everything cascades from the class. The files then go
  with the unreferenced-file cleanup.

## 7. Tests

`internal/presentations` runs every route and covers:

- isolation: another org, a student, the admin, impersonation, an
  unassigned or removed student;
- privacy: unpublished marks, a classmate's marks, other presentations;
- the archived class (409);
- notifications;
- calendar and iCal;
- export, purge and member delete.

The coverage tests are updated:

- `TestCrossTenant`;
- the purge, merge and member-delete FK maps;
- the cleanup's file-reference list;
- the server route list.

## 8. Gradebook (PR-T05, migration 00184)

Code: `internal/presentations/gradebook.go`, the cells in `internal/grading/gradebook_api.go`; web `PresentationGradebook.tsx`.

- **Link.** `presentations.assessment_id` names a manual column of the class's gradebook (20 points, no date). Several presentations may feed one column, such as one "Exposés" column for every group. A column fed by a presentation is a **presentation column** (`presentation: true` in the column view).
- **Routes** (Professor, the class's owner, as the other presentation writes):
  - `PUT /app/classes/{id}/presentations/{pid}/gradebook` with `{title?, category_id?}` makes a new column (title defaults to the presentation's, at most 200 characters), or with `{column_id}` joins an existing presentation column. `400 invalid_title`, `invalid_category`, `invalid_column` (not a presentation column of this class), `409 too_many` (100 manual columns). Linking to the column it already feeds changes nothing. Audit `presentation.gradebook_linked`.
  - `DELETE` the same path unlinks it. Audit `presentation.gradebook_unlinked`.
  - Moving or unlinking the last presentation of a column deletes the column, unless it holds overrides or grades (`409 has_grades`) or has a rattrapage (`409 has_rattrapage`). Deleting a presentation keeps such a held column as an ordinary manual column; an empty one is deleted.
- **Cells** are computed, not stored. An assigned student's cell is total ÷ max total × 20 (capped at 20) once every category is marked; with several presentations, the mean of theirs, rounded to 2 decimals. A presentation that is done but not fully marked gives a "to grade" cell. A student assigned to none of the column's presentations has an **outside** cell (`outside: true`): pending, counted nowhere and not shown to the student.
- **Writes.** Typing a grade in a presentation column is `409 presentation_column`; overrides work as for any cell. Changing its points or date is `400 presentation_column`; its title and category can change.
- **Switches.** The column is provisional when made, like every new column; "Compter dans le carnet" (finalize) and publishing work as for any column (`docs/specs/gradebook.md`). The presentation's page shows both switches.
- **Presentation view.** The professor's `Presentation` carries `gradebook` (`column_id`, `title`, `category_id`, `final_at`, `published_at`, `presentations`) or null; students never see it.
- **MCP:** `presentations_list` (read) and `presentation_gradebook_set` (write: `column_id`, or `title`/`category_id`, or `remove`).
- Tests: `grading/presentation_column_test.go`, MCP `writes_presentations_test.go`, web `ClassPresentations.test.tsx`, `Gradebook.test.tsx`.

## 9. Deferred

- Web screens and notification copy: PR-T02 and PR-T03.
- No realtime refresh of an open presentation.
- No reuse of rubrics.
- Presentation counts are not shown in the member-delete preview.
