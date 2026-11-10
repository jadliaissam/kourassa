# Question bank (M3-T01)

Code: `backend/internal/questions` (types, checks, grading: pure), `backend/internal/courses/questions.go` (routes), migration `00044_questions.sql`, queries `internal/db/queries/questions.sql`; web `web/src/workspace/questions-api.ts`, `web/src/pages/QuestionBank.tsx`, `web/src/pages/QuestionPage.tsx`.

## Data
- `questions(id, course_id, owner_id, kind, prompt_md, data, answer_key, default_points, tags, copied_from, created_at, updated_at)`: one bank per course, professor-owned like the course (no `org_id`).
- `kind`: `single`, `multiple`, `true_false`. M3-T02 and M3-T03 add theirs (the column's CHECK grows with them).
- `prompt_md`: Markdown, 1–20,000 characters, rendered in the browser (`docs/specs/markdown.md`). It may show the course's images (`/app/files/{id}`).
- `data` (jsonb) is what a student may see; `answer_key` (jsonb) is what only the professor and the grader see. They are separate columns so that a student read can never select the key by accident.

| Kind | `data` | `answer_key` |
|---|---|---|
| `single` | `{"choices": [{"id", "text"}]}` | `{"correct": [id]}` (exactly one) |
| `multiple` | `{"choices": [...], "partial_credit": bool}` | `{"correct": [id, …]}` (one or more) |
| `true_false` | `{}` | `{"value": bool}` |

- **Choices:** 2 to 10; text 1–500 characters on one line, plain text (not Markdown), no two alike.
- **Choice IDs are stable.** The server gives each choice an ID (a UUID) when it is first saved. On an update, a choice sent with its ID keeps it whatever its text or place; one sent without an ID is new; one left out is gone, and its ID is never accepted again. A client cannot choose an ID (`400 invalid_choices`). The key and, later, saved answers name choices by ID, so reordering, rewording and shuffling never change what is right.
- `default_points`: more than 0, at most 100, two decimals at most; 1 by default. A quiz may give the question other points (M3-T05).
- `tags`: at most 10, each 1–40 characters, no comma (Latin or Arabic); trimmed, inner spaces collapsed, each once whatever the case. The filter and the bank's tag list ignore the case too. Choices and tags refuse control and format characters (bidi overrides).
- An update replaces the whole question: points left out are 1, tags left out are none.
- At most 2,000 questions per course (`409 too_many`).
- **Owner RLS** (`app_enable_owner_rls`). `kourassa_app` has `SELECT, INSERT, DELETE` and `UPDATE (prompt_md, data, answer_key, default_points, tags, updated_at)`: no owner, course or kind change.
- No student route reads this table. Students will meet questions only through an attempt's snapshot (M3-T06).

## Grading (`questions.Grade`)
The share of the question's points an answer earns, from 0 to 1. Choices are compared by ID only.
- `single`: 1 for exactly the right choice (one pick).
- `multiple`, no partial credit: 1 for exactly the right set, else 0.
- `multiple`, partial credit: `(right picks − wrong picks) / right choices`, never under 0. Ticking everything earns nothing unless every choice is right.
- `true_false`: 1 for the right value.
- A pick that is not one of the question's choices counts as a wrong pick; no answer earns 0.

## API (Professor)
| Route | Behaviour |
|---|---|
| `GET /app/courses/{id}/questions?tag=&kind=&cursor=&limit=` | `{questions: [{id, kind, excerpt, points, tags, updated_at}], tags, next}`: newest first, 50 per page at most (keyset on `id`, UUIDv7). `excerpt` is the first 300 characters of the prompt; no choices, no key. `tags` are the whole bank's (500 at most). |
| `POST /app/courses/{id}/questions` `{kind, prompt_md, choices?: [{text, correct}], partial_credit?, value?, points?, tags?}` | `201 {question}`. |
| `GET /app/courses/{id}/questions/{qid}` | `{question}` with `choices: [{id, text, correct}]`, `partial_credit`, `value`. |
| `PUT /app/courses/{id}/questions/{qid}` (same body, `choices[].id` for kept choices) | `200 {question}`; the kind stays (`400 invalid_kind`). |
| `DELETE /app/courses/{id}/questions/{qid}` | `204`. |

Errors: `400 invalid_kind`, `invalid_prompt`, `invalid_choices`, `duplicate_choices`, `invalid_answer`, `invalid_points`, `invalid_tags`, `bad_cursor`, `bad_limit`; `409 too_many`; another owner's course or question `404`. The admin and students get `403`; an impersonation reads and is refused writes.

Audit (IDs only, never the text): `course.question_created` (question, kind), `course.question_updated`, `course.question_deleted`.

Every write takes the course's row lock, as the outline's writes do.

## Images
A prompt's images are course files (`docs/specs/files.md`): uploaded through `POST /app/courses/{id}/files`. A question's prompt counts as a use of a file: `UnusedCourseFiles` and `app_orphan_course_files` look at `questions.prompt_md` too. An image taken out of a saved prompt, or a deleted question's images, are released like a page's (the row goes and the bucket object is deleted once no course uses it). A student cannot download an image that only a question uses (`app_course_file_for_student` knows released content only); M3-T07 opens it through an attempt.

## Web
- The course page has two tabs: "Contenu" (the course's form, outline and syllabus; kept mounted, so unsaved text survives a look at the bank) and "Banque de questions" (`?tab=questions`, with `tag` and `kind` in the address).
- The bank: tag and type filters, "Nouvelle question", the questions newest first (the start of the prompt as plain text, type, points, tags), delete after a confirmation, "load more".
- `/workspace/$orgId/courses/$courseId/questions/new` and `…/questions/$questionId`: one form. Type (new question only), prompt (the Markdown editor with preview and images), then the type's part: choices with a radio (single) or a checkbox (multiple) for the right ones, add / remove / move up and down, and "Crédit partiel" for multiple; or Vrai / Faux. Points and tags (comma-separated; the Arabic comma works too).
- The form names the first problem once a save was tried, before any request. Owner rules: after a create, the bank without filters; after an edit, the question's page.

## Tests
- `internal/questions/questions_test.go`: the checks of each kind, choice IDs across an update, grading by ID (stored order, shuffled order and pick order change nothing), prompt, tags and points.
- `internal/courses/courses_test.go` `TestQuestions`: create, list (filters, pages, no key), update keeping IDs, the stored key, access (404 for another professor and through another course, 403 student, read-only impersonation), owner RLS on the table (read, insert, update), the kind's grant, audit without content.
- `internal/files/course_files_test.go`: a prompt's image is released when taken out or when the question is deleted, and the orphan cleanup leaves a prompt's image alone.
- `web/src/pages/QuestionBank.test.tsx`; `e2e/tests/courses.spec.ts` (create, filter, edit, delete).
