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
  - The student's class page shows it as "Programme du cours" above the sections, folded by default (M2-T10a: on a phone the materials list stays near the top, and the Markdown renderer loads only when it opens); nothing shows while it is empty. The page asks for the syllabus and the materials once the class says the student is active, and draws them together, so neither pushes the other down as it loads. Attendance and grades below them mount at once but stay out of the layout until then (`docs/perf/reader.md`).
  - Live (M2-T10a): a change emits `content.updated` on each class of the course (`docs/specs/materials.md`), and the open page refetches it.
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

## Items: pages and links (M2-T03)
- `course_items(id, course_id, owner_id, section_id, kind, title, body_md, url, position, created_at, updated_at)` (migration 00036): the content of a section or a chapter. It has owner RLS, like the outline.
  - `(section_id, course_id)` references `course_sections (id, course_id)` (a new unique key) with `ON DELETE CASCADE`, so deleting a section or a chapter deletes its items.
  - `kind`: `page` (`body_md`, at most 100,000 characters, rendered and sanitized in the browser, `docs/specs/markdown.md`) or `link` (`url`). M2-T04 and M2-T05 add files and videos.
  - The database keeps a link's URL `^https?://` (at most 2,000 characters), a link without a body, and a page without a URL.
  - `kourassa_app` may change only `title, body_md, url, position, updated_at`: no owner, course, section or kind change.
- **Bounds:**
  - 200 items per section or chapter (`409 too_many`).
  - Titles are as for sections.
  - A link's URL is trimmed and must parse as http(s) with a host. Credentials, spaces, and control or format characters are refused (`400 invalid_url`). The scheme is stored lower case: `HTTPS://…` from a phone keyboard is kept as `https://…`.
  - A page is normalized like the syllabus (`400 invalid_body`). Bodies up to 512 KB are accepted.

| Route (Professor, owner) | Behaviour |
|---|---|
| `GET /app/courses/{id}/sections/{sid}/items` | `{items}` in order, **without** the page bodies; `404` for a section not in the course. |
| `POST /app/courses/{id}/sections/{sid}/items` `{kind, title, body_md?, url?}` | `201 {item}`, last in its section. |
| `GET /app/courses/{id}/items/{iid}` | `{item}`, a page with `body_md`. |
| `PUT /app/courses/{id}/items/{iid}` `{title, body_md?, url?}` | The kind stays (`400 invalid_kind` if another is sent). A page update without `body_md` keeps the body. An unchanged save writes nothing. |
| `PUT /app/courses/{id}/sections/{sid}/items/order` `{ids}` | Exactly the section's items (`400 invalid_order`). `200 {items}`. |
| `DELETE /app/courses/{id}/items/{iid}` | `204`; the items after it move up. |

- Each write takes the course lock. Audits: `course.item_created` (`item`, `section`, `kind`), `course.item_updated`, `course.items_reordered`, `course.item_deleted`, with IDs only.
- The outline (`GET …/sections`) gives each section and chapter its `items` count. A section always carries `chapters` (possibly empty); a chapter never does.
- **Web:** in a section, one move at a time: every move button waits for the pending one (each sends the whole order).
- **Web:**
  - Each outline row has "Contenu (n)", which shows the section's items.
  - A **page** opens its editor at `/workspace/$orgId/courses/$courseId/items/$itemId`: the title and the Markdown editor with its preview. It is saved in place, by owner rule.
  - A **link** is edited in place and opens in a new tab with `rel="noopener noreferrer"`.
  - Add a page (title; then written on its page) or a link (title and URL); move up/down; delete after a confirmation.
- Tests: `internal/courses/courses_test.go` `TestItems` covers create, the list without bodies, get, update, a kind change refused, URL refusals (javascript:, no host, credentials, spaces, ftp), reorder, the outline counts, delete with its gap, the cascade with the section, audits, access, owner RLS, and the database's URL check. Also `web/src/pages/SectionItems.test.tsx` (the content, link attributes, move, delete, the page editor).

## File items and images (M2-T04)
- `course_items.kind` gains `file`, with `file_id` (migration 00037): one of the course's files (`(course_id, file_id)` references `course_files`). The database keeps `file_id` on file items only.
- `POST …/items {kind: "file", title, file_id}` takes a file that is uploaded and confirmed for this course; otherwise `400 invalid_file`. The list and one item give `file {id, name, mime, size, url}`.
- **Web:**
  - "Fichier" in a section's content picks a file (its name becomes the title), then uploads, confirms and creates the item. The row links to the download in a new tab with `rel="noopener noreferrer"`, with its size.
  - The Markdown editor's toolbar has an **image** button, on a page and on the syllabus. It uploads a course image and inserts `![name](/app/files/{id})` as its own block; the renderer keeps only such images (`docs/specs/markdown.md`).
- Spec of the files themselves: `docs/specs/files.md` ("Course files").

## Video items (M2-T05)
- `course_items.kind` gains `video` (migration 00038). Its `url` is the provider's **embed URL**, which the API builds from what the professor pastes (`internal/courses/video.go`, `EmbedURL`):
  - **YouTube**: `youtube.com/watch?v=`, `youtu.be/`, `/shorts/`, `/live/`, `/embed/`, `m.` → `https://www.youtube-nocookie.com/embed/{11-character id}` (no tracking cookies until play).
  - **Vimeo**: `vimeo.com/{id}`, `vimeo.com/{id}/{hash}` (an unlisted video), `player.vimeo.com/video/{id}?h=` → `https://player.vimeo.com/video/{id}[?h={hash}]`.
  - **Google Drive**: `drive.google.com/file/d/{id}/…`, `open?id=` → `https://drive.google.com/file/d/{id}/preview`.
  - Anything else is `400 invalid_video`: another host (lookalikes such as `youtube.com.evil.test` included), a malformed id, credentials, a provider that is off.
- `VIDEO_PROVIDERS` (API env: `youtube,vimeo,drive` by default, or `none`) lists the providers that are on.
- The database keeps a video's URL on those embed hosts and shapes (`course_items_video_check`), and link and video items have a URL while the others have none.
- **CSP:** the web image's `frame-src` is `VIDEO_FRAME_SRC` (default `https://www.youtube-nocookie.com https://player.vimeo.com https://drive.google.com`; `'none'` frames nothing). Nothing else is ever framed. `scripts/smoke.sh` fails a `frame-src` that is open (`*`, `https:`, empty) or misses the players; `make stack-smoke` runs it on the built images.
- **Web:** "Vidéo" in a section's content (title and address; the server's refusal is shown). The item's page shows the player through `ui/VideoEmbed.tsx`:
  - a 16:9 box (`aspect-video`), full width, inline on a phone;
  - `sandbox="allow-scripts allow-same-origin allow-presentation allow-popups allow-popups-to-escape-sandbox"`: no top navigation, no forms;
  - `allow="encrypted-media; fullscreen; picture-in-picture"`, `referrerpolicy="strict-origin-when-cross-origin"`, lazy loading.
  - M2-T07's student reader uses the same component.
- Tests: `internal/courses/video_test.go` `TestEmbedURL` (accepted forms, refusals, a provider off); `TestVideoItems` (the stored embed URL, refusals, an update, the database check); `web/src/pages/SectionItems.test.tsx` (the address refused then accepted, the player's attributes); the CSP check in `scripts/smoke.sh`.

## Copying sections between courses (M2-T09)
- `POST /app/courses/{id}/sections/copy {source_id, section_ids}` (Professor, owner of both): deep copies of the picked sections and chapters of `source_id` (another of the professor's own courses) go to the **end** of course `{id}`'s outline, in the source's order, with their items (pages with their Markdown, links, videos, files). `200 {sections, copied: {sections, chapters, items, files}}`: the target's outline and what was created.
  - A picked **section** comes with all its chapters; a chapter also listed is part of it (no duplicate).
  - A **chapter picked without its section** becomes a section of the target (one nesting level: it has no parent to go under).
  - The copies are new rows (new IDs): renaming, editing or deleting one side never changes the other.
- **Files are shared, not duplicated.** The target course links each file its copied items use: a file item's file, and every image a copied page shows (`/app/files/{id}`) that the source course links. Each new link adds one to `files.ref_count`; a file the target already uses is not counted twice. The object stays in the bucket while any course uses it (`docs/specs/files.md`, "Deleting files").
- **Not copied:** the class release settings (they belong to classes; a copied section starts hidden in every class) and the students' `item_progress`.
- **One transaction.** The target is checked first; then both courses' rows are locked in a fixed (id) order, so two opposite copies cannot deadlock and the source's items and files hold still. The work is set-based: the source items' IDs in one read, the files in one read, one insert each for the links, sections (chapters with their new parents) and items; no per-row query. The files' candidates come from the copied items only (their file, and the `/app/files/{id}` found in their text by one regular-expression pass), then must be the source's files: the cost follows the copied text, not the source's file count. The file rows are locked in id order before their counts change, the same order the release takes them (`UnusedCourseFiles` is in id order), so a copy and a delete cannot deadlock on them.
- **Bounds:** at most `MaxCopySections` (100) sections and chapters created, `MaxCopyItems` (1000) items and `MaxCopyBytes` (5 MB) of page text per call (`400 too_large`, nothing written); the target keeps `MaxSections` (`409 too_many`). `courses.Service.WithCopyLimits` lowers them in tests.
- Errors: target not the professor's `404`; `400 invalid_source` (the same course, another professor's course in any org, an unknown id: owner RLS hides them); `400 invalid_selection` (empty, more than 100 IDs, or an ID not in the source); a student or the admin `403`; an impersonation is refused (`403 read_only_impersonation`); `409 file_gone` if a source file went meanwhile (nothing written).
- Audit on the target course: `course.sections_copied` `{source, sections, chapters, items, files}` (`files`: the files newly linked).
- **Web:** the outline's heading has "Copier depuis un autre cours". The dialog lists the professor's other courses (a select, with "more courses" past the first page), then the source's outline as a checklist tree: ticking a section ticks and locks its chapters; a chapter may be ticked alone. Over 100 sections and chapters picked, the dialog says so and holds the copy back. "Copier" sends the selection, the outline shows the answer, and a toast says how many outline entries were copied. While the copy runs the dialog cannot be closed (Cancel, the close button, Esc and the backdrop do nothing); a refusal is shown in the dialog and both outlines are read again. Native select and checkboxes, so it works from the keyboard. fr and ar.
- Tests: `internal/files/course_copy_test.go` `TestCopySections` (MinIO): a section with its chapter and a chapter alone copied after an existing section, with the counts; the items and the page body; the files shared (one row, ref_count 2); a rename and a page edit in the copy leave the source; deleting the source's file item keeps the object (no delete job) while the copy uses it, then the copy's delete removes it; deleting the copied section keeps the source's chapter file; a re-copy does not count a file twice; two copied pages showing the same image give one link and one more reference; refusals (another professor's course as source or target, the same course, an empty or foreign selection, a valid ID mixed with a foreign one, a student); the section, item and byte caps and the target's `MaxSections`, each writing nothing; the audit. `web/src/pages/CourseOutline.test.tsx` (the dialog: the current course not offered, a section takes its chapters, the request, the refreshed outline, a refusal shown, the 100 cap, no closing while pending, `file_gone`); `e2e/tests/courses.spec.ts` (a section with a chapter copied into a second course).
