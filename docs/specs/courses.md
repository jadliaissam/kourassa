# Courses (M1-T01)

Code: `backend/internal/courses`, migration `00014_courses.sql`, queries `internal/db/queries/courses.sql`; web `web/src/workspace/courses-api.ts`, `web/src/pages/CoursesPages.tsx`, `web/src/ui/Textarea.tsx`.

## Data
- `courses(id, owner_id, title, description, language, created_at, updated_at)`: professor-owned, no `org_id` (ROADMAP 2.2). One course feeds classes in any of the professor's orgs (M1-T02 links them). `syllabus_md` comes with M2.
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
