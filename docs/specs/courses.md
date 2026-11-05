# Courses (M1-T01)

Code: `backend/internal/courses`, migration `00014_courses.sql`, queries `internal/db/queries/courses.sql`; web `web/src/workspace/courses-api.ts`, `web/src/pages/CoursesPages.tsx`, `web/src/ui/Textarea.tsx`.

## Data
- `courses(id, owner_id, title, description, language, created_at, updated_at)`: professor-owned, no `org_id` (ROADMAP 2.2). One course feeds classes in any of the professor's orgs (M1-T02 links them). `syllabus_md` (M2-T01): Markdown, at most 50,000 characters, rendered in the browser (`docs/specs/markdown.md`).
- Title 1–200 characters (trimmed, no control or format characters such as bidi overrides); description up to 5000 (newlines allowed, CRLF and CR stored as LF); `language` is the teaching language: `fr`, `ar` or `en`.
- **Owner RLS** (`app_enable_owner_rls`): only `owner_id = app_account_id()` reads or writes. Another professor, a student and the platform admin (in any scope) see nothing; the admin reads a course only by impersonating its owner. `kourassa_app` has `SELECT, INSERT` and `UPDATE (title, description, language, updated_at)`: no delete, no owner change.

## API (Professor)
| Route | Behaviour |
|---|---|
| `GET /app/courses?cursor=&limit=` | `{courses: [...], next}`, newest first, 50 per page at most (keyset on `created_at, id`). |
| `POST /app/courses` `{title, description, language}` | `201 {course}`. |
| `GET /app/courses/{id}` | `{course}`; another owner's or unknown id `404`. |
| `PUT /app/courses/{id}` `{title, description, language}` | `200 {course}`; a save that changes nothing writes nothing. |

Errors: `400 invalid_title`, `invalid_description`, `invalid_language`, `bad_cursor`, `bad_limit`. The admin and students get `403`; an impersonation reads (list, get) and is refused writes (`403 read_only_impersonation`).

Audit (org_id NULL: the course is not an org's): `course.created`, `course.updated` (meta: changed field names).

## Web
- `/workspace/$orgId/courses`: table (title → its page, language, last change), "load more", "Nouveau cours" dialog (title, description, language defaulting to the interface's). Owner rule (Round 75): after a create, the list without filters.
- `/workspace/$orgId/courses/$courseId`: back link, edit form (save stays on the page), "not found" message for another professor's course.
- `ui/Textarea` joins the kit (same label, hint, error and focus styles as `Input`).

## Tests
- `internal/db/rls_test.go` `TestCoursesPolicies`: owner sees; other professor (any org scope), student, admin (with or without an org scope) and no scope see nothing; insert for another owner, delete and owner change refused.
- `internal/courses/courses_test.go`: validation, create/get/update with audit (no row for an unchanged save), pages, access (404 for another professor, 403 admin/student, impersonation reads but cannot write).
- `web/src/pages/CoursesPages.test.tsx`; `e2e/tests/courses.spec.ts` (a professor created through an invite creates and edits a course; needs the mail catcher).

## Syllabus (M2-T01)
- `PUT /app/courses/{id}/syllabus {syllabus_md}` (Professor, owner): `200 {course}` with `syllabus_md`. CRLF and CR are stored as LF, and trailing blanks are trimmed. Errors: `400 invalid_syllabus` (over 50,000 characters, or a control character but newline and tab). The body may be up to 256 KB (`httpx.DecodeJSONLimit`): 50,000 Arabic characters are ~100 KB. An unchanged save writes nothing. A change is audited `course.syllabus_updated` `{length}`.
- `GET /app/courses/{id}` and the saves answer `syllabus_md`; the list does not.
- **Students:** `GET /app/me/classes/{id}/syllabus` (Student) answers `{syllabus: {course_title, syllabus_md, updated_at}}` to an active member of the class, a read-only class included. It is always visible: no release applies (ROADMAP issue 17). Otherwise it answers `404`.
  - The course is owner-RLS, so `app_class_syllabus(class, org, account)` (SECURITY DEFINER, migration 00034) checks the membership itself and returns no row otherwise.
  - The student's class page shows it as "Programme du cours" above the sections, rendered; nothing shows while it is empty.
  - Not pushed live yet: the page reads it when opened (M2-T07 brings the live updates of course content).
- **Web:** the course page has a "Programme du cours" card with the Markdown editor (lazy) and Save.
- Tests: `internal/courses/courses_test.go` `TestSyllabus` (normalized, audited once, limits, list without it, access); `internal/classes/join_test.go` `TestStudentSyllabus` (active member, pending, another student, an unknown class, a professor on the student route, the edit seen, an archived class).

## Sections and chapters (M2-T02)
- `course_sections(id, course_id, owner_id, parent_id, depth, parent_depth, title, position, created_at, updated_at)` (migration 00035). It is professor-owned with owner RLS, like the course, and has no org.
  - A **section** has no parent; a **chapter**'s parent is a section of the same course. There is **one level**, and the database holds the rules:
    - `(course_id, owner_id)` references `courses (id, owner_id)`, so a section never sits in someone else's course;
    - `depth` is generated (0 or 1), and a chapter's `(parent_id, course_id, 0)` references the parent's `(id, course_id, depth)`, so a chapter under a chapter cannot be stored.
  - Deleting a section deletes its chapters (cascade). `position` orders the siblings from 0.
  - `kourassa_app` has `SELECT, INSERT, DELETE` and `UPDATE (title, position, updated_at)`: no owner, course or parent change.
- Bounds: 100 sections per course, 50 chapters per section (`409 too_many`). Titles are 1–200 characters, trimmed, with no control or bidi-format character (`400 invalid_title`).

| Route (Professor, owner) | Behaviour |
|---|---|
| `GET /app/courses/{id}/sections` | `{sections}` in order, each with `chapters` in order. |
| `POST /app/courses/{id}/sections` `{title, parent_id?}` | `201 {section}`, last among its siblings. With `parent_id`, a chapter: a chapter's id, another course's section or an unknown id is `400 invalid_parent`. |
| `PUT /app/courses/{id}/sections/{sid}` `{title}` | Rename; an unchanged title writes nothing. |
| `PUT /app/courses/{id}/sections/order` `{parent_id, ids}` | The sections (`parent_id` null) or one section's chapters in that order. `ids` must be exactly those siblings, each once (`400 invalid_order`): a list read before another change is refused, never half-applied. `200 {sections}`. |
| `DELETE /app/courses/{id}/sections/{sid}` | `204`. The chapters go, and the siblings after it move up. |

- Every change locks the course row (concurrent creates and reorders are ordered). Audits: `course.section_created` (and `chapter`), `course.section_renamed`, `course.sections_reordered` (and `moved`), `course.section_deleted`, with IDs only.
- Another professor gets `404`; a student and the admin `403`; an impersonation reads and is refused writes.
- **Web:** the course page's "Sections et chapitres" card.
  - Add a section, or a chapter under a section.
  - Rename in place.
  - Move up or down with buttons: keyboard-accessible, and the focus stays on the moved row.
  - Delete after a confirmation that says how many chapters go with it. The list of the classes that released it comes with M2-T06.
- Tests: `internal/courses/courses_test.go` `TestSections` covers create, the depth rule refused by the API and by the database, another owner refused by the database, titles, rename, reorder (missing, extra and duplicate ids refused), delete with cascade and gap, audits, access, and owner RLS for professor B's and the admin's scopes. Also `web/src/pages/CourseOutline.test.tsx`.
