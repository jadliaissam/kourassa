# Courses (M1-T01)

Code: `backend/internal/courses`, migration `00014_courses.sql`, queries `internal/db/queries/courses.sql`; web `web/src/workspace/courses-api.ts`, `web/src/pages/CoursesPages.tsx`, `web/src/ui/Textarea.tsx`.

## Data
- `courses(id, owner_id, title, description, language, created_at, updated_at)`: professor-owned, no `org_id` (ROADMAP 2.2). One course feeds classes in any of the professor's orgs (M1-T02 links them). `syllabus_md` (M2-T01): Markdown, at most 50,000 characters, rendered in the browser (`docs/specs/markdown.md`).
- Title 1–200 characters (trimmed, no control or format characters such as bidi overrides); description up to 5000 (newlines allowed, CRLF and CR stored as LF); `language` is the teaching language: `fr`, `ar` or `en`.
- **Owner RLS** (`app_enable_owner_rls`): only `owner_id = app_account_id()` reads or writes (since M10-T04a also the professors it is shared with, per their role: "Sharing with named professors" below). Another professor, a student and the platform admin (in any scope) see nothing; the admin reads a course only by impersonating its owner. `kourassa_app` has `SELECT, INSERT` and `UPDATE (title, description, language, updated_at)`: no delete, no owner change.

## API (Professor)
| Route | Behaviour |
|---|---|
| `GET /app/courses?cursor=&limit=&shared=` | `{courses: [...], next}`, newest first, 50 per page at most (keyset on `created_at, id`); `shared=1`: the courses shared with the caller (M10-T04a). |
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
  - The student's class page shows it as "Programme du cours" in the "Cours" tab, above the materials, folded by default (M2-T10a: on a phone the materials list stays near the top, and the Markdown renderer loads only when it opens); nothing shows while it is empty. The page asks for the syllabus and the materials once the class says the student is active, and draws them together, so neither pushes the other down as it loads. Attendance and grades below them mount at once but stay out of the layout until then (`docs/perf/reader.md`).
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

## Sharing with named professors (M10-T04a)
Decision 10 of `docs/plans/M10.md`. Code: `backend/internal/courses/access.go` (the access check every course route runs), `sharing.go` (the routes); migration `00109_course_collaborators.sql`; queries `internal/db/queries/course_collaborators.sql`. Copying from a shared course is M10-T04b, the screens M10-T04c.

### Who may share with whom
- The **owner** shares a course with a **colleague**: any other professor with an active account, in any org (owner, 2026-11-20, migration `00112_course_share_any_professor.sql`; before it the two had to share an active org, `00109`). Courses are professor-owned and have no org, so an org never gave the access. Students and admins cannot be found or shared with. `app_professors_share_org` (the name is historical; internal to the definers) now only asks that both accounts are active professors.
- **Trade-off (owner's request):** the look-up answers for any professor's address, so it tells whether an address has a professor account on the platform and shows its display name (students are never found; the answer for a student, an unknown address and the owner stays the same empty one).
- The share is **live**: every read and write of a collaborator asks the database again (`app_shared_courses`). Removing the share or disabling either account ends the access in the next request; reactivating the account brings it back while the share row stays. An org membership disabled or an org archived changes nothing.
- One role per share: `read` (the course, its syllabus, outline, items, bank and files), `copy` (the same, plus copying its sections and questions into their own courses: "Copying from a shared course (M10-T04b)" below), `edit` (also the syllabus, the outline, the items and the bank). Nobody but the owner changes the course's title, description or language, uploads files to it, copies sections into it, reads its classes' releases or a question's quizzes (`…/releases`, `…/uses`), handles its AI drafts or question rubrics, or changes who it is shared with. No one deletes a course (no route, no grant).
- The bank goes with its course (no bank-only share). Classes and quizzes stay their owner's: a share never reaches `classes`, quizzes, attempts, rubrics or AI drafts. A co-editor's change to a question reaches only attempts started after it (the attempt's snapshot, `docs/specs/attempts.md`); a used question cannot be deleted by anyone (`409 question_in_use`).
- What an editor writes is the owner's: rows keep `owner_id` = the course's owner (the `(course_id, owner_id)` foreign keys hold it). The audit rows name the editor as the actor.
- At most `MaxCollaborators` (50) shares per course.

### Data
`course_collaborators(course_id, owner_id, professor_id, role read|copy|edit, created_by, created_at, updated_at)`, primary key `(course_id, professor_id)`, `(course_id, owner_id)` references the course, `professor_id <> owner_id`. RLS: the owner reads and writes their courses' shares; a collaborator reads their own rows only. `kourassa_app`: `SELECT, INSERT, DELETE`, `UPDATE (role, updated_at)`. The collaborator policies on the content tables: `docs/specs/db-tenancy.md` ("Course collaborators").

### Access on the course routes
Every route addressed by a course (`/app/courses/{id}/…`) resolves the caller's access first (`CourseAccess`): the course's owner and the caller's role (`owner`, `read`, `copy`, `edit`). A course that is neither the caller's nor shared with them (or an unknown id) is `404 not_found`; a collaborator whose role is short of the route's is `403 forbidden` (they know the course exists). Then every query filters by the course's owner, as before, and RLS backs it.

| Least role | Routes |
|---|---|
| any collaborator | `GET /app/courses/{id}`, `GET …/sections`, `GET …/sections/{sid}/items`, `GET …/items/{iid}`, `GET …/questions`, `GET …/questions/{qid}`, `GET /app/files/{id}` for the course's files |
| `edit` | `PUT …/syllabus`; `POST …/sections`, `PUT …/sections/order`, `PUT …/sections/{sid}`, `DELETE …/sections/{sid}`; `POST …/sections/{sid}/items`, `PUT …/sections/{sid}/items/order`, `PUT …/items/{iid}`, `DELETE …/items/{iid}`; `POST …/questions`, `PUT …/questions/{qid}`, `DELETE …/questions/{qid}`, `POST …/questions/{qid}/retire`, `…/restore` |
| owner | `PUT /app/courses/{id}`, `POST …/files`, `POST …/files/{fid}/confirm`, `POST …/sections/copy`, `GET …/sections/{sid}/releases`, `GET …/questions/{qid}/uses`, `PUT`/`DELETE …/questions/{qid}/rubric`, `…/ai/drafts…`, the sharing routes below |

- An editor may make a file item of a file the course already has and show its images; uploading is the owner's. A file an editor's change leaves unused (a deleted file item, an image taken out of a page) is not released at once, since the owner's files are read-only to them: the hourly cleanup (`courses.clean_orphan_files`, "Unused course files" in `docs/specs/files.md`) releases the link in the owner's scope once it is older than a day.
- **Content the owner's classes use is the owner's to delete** (review, migration 00110): an `edit` collaborator's `DELETE …/sections/{sid}` or `DELETE …/items/{iid}` is `409 used_by_classes` when a class of the owner (any org) releases the section, one of its chapters, the item's section or its parent (any mode: visible, scheduled, after an item), or uses an item of them (or the item) as an `after_item` prerequisite; the delete would cascade into those classes (their release rows, the students' progress). `app_course_content_in_use(course, section, item)` (definer, a yes or no only, answering to the owner and edit collaborators) decides. Content no class uses stays the editor's to delete; the owner's delete is unchanged (the web's confirmation names the releasing classes).
- **Rubrics:** a question's `rubric` is `null` and `graded` false for every collaborator (the owner's rubric snapshot never reaches a share), on reads and on the editor's saves.
- **The owner-only course fields are an API rule:** the `courses` UPDATE policy lets an editor update the row (the course lock and the syllabus need it), so the title, description and language stay the owner's in the API only (`PUT /app/courses/{id}` is `needOwner`), not in the database.
- **Open (later task):** deleting a professor account must deal with their shares (as owner: the `course_collaborators` rows of their courses; as collaborator: their rows, `professor_id` references `accounts`). Professors are only deactivated today, which suspends the shares (`active: false`).
- An editor's change emits `content.updated` on the owner's classes of the course, through `app_shared_course_class_ids` (edit collaborators only), as the owner's does.
- A question's `graded` flag and its rubric's source answer as for a question without them to a collaborator (the definers answer for the owner only); the rubric routes are the owner's.
- **Course answers carry `access`:** `GET /app/courses/{id}`, the list, create, update and syllabus answers include `access` (`owner`, `read`, `copy`, `edit`); a shared course also has `owner: {id, display_name}`.
- **"Shared with me":** `GET /app/courses?shared=1&cursor=&limit=` lists the courses shared with the caller (whose share is active), newest course first, in the list's shape and paging, each with `access` and `owner`. Without `shared` (or `shared=0`) the list is the caller's own courses (`access: "owner"`), as before. Another value is `400 bad_shared`.

### Sharing routes (Professor, owner only)
| Route | Behaviour |
|---|---|
| `GET /app/courses/{id}/collaborators` | `{collaborators: [{professor: {id, display_name, email}, role, active, created_at, updated_at}]}`, oldest share first. `active` is false while either account is deactivated (the share gives no access then). |
| `POST /app/courses/{id}/collaborators/lookup` `{email}` | `200 {professor: {id, display_name, email}}` for the active professor with that address, in any org (any case, trimmed); `200 {professor: null}` for anyone else: an unknown address, a deactivated professor, a student, the owner (`app_find_colleague`). A POST keeps the address out of URLs; it writes nothing. `400 invalid_email` for a malformed address. |
| `PUT /app/courses/{id}/collaborators/{professorId}` `{role}` | Shares (`201 {collaborator}`, audit `course.shared` `{professor, role}`) or changes the role (`200`, `course.share_changed` `{professor, from, to}`); the same role writes nothing (`200`). Anyone but a colleague (a student, the owner, a deactivated professor, an unknown id) is `404 not_found`. `400 invalid_role`; `409 too_many` past 50. |
| `DELETE /app/courses/{id}/collaborators/{professorId}` | `204`; the access ends with this transaction (audit `course.unshared` `{professor}`). A share that is not there: `204`, nothing written. |

A collaborator gets `403 forbidden` on these, anyone else `404`; a student and the admin `403`; an impersonation reads the list and is refused the rest (`403 read_only_impersonation`, the look-up included: it is a POST).

### Tests
- `internal/courses/sharing_test.go` `TestSharing`: the look-up (a professor in any case, of any org; an unknown address, the owner, a student `{professor: null}`); sharing refused for all but an active professor; outsiders `404` before the share; `read` and `copy` read everything and are refused every write and owner route (`403`, nothing changed); `edit` writes the syllabus, sections, chapters, items, questions (retire, restore, delete), audited as the editor, the rows still the owner's, `content.updated` on the owner's class; `edit` refused the owner's routes; another professor of the org, another org's, a student, the admin; a membership disabled or the org archived changes nothing; the collaborator's account disabled: the share `active: false` and no look-up; the owner disabled: no access; unsharing ends the access at once (`404`, the shared list empty), audited once. `TestSharingAcrossOrgs` (owner, 2026-11-20): a professor of another org found, shared at `read` then `edit`, reads and edits, sees the course in the shared list, loses it on unsharing; a student never found. `TestSharingIDOR`: the sharing routes on another owner's course through `authztest.RunIDOR`.
- `internal/courses/sharing_test.go` also: another course's section, item and question addressed under the shared course's id `404` (nothing leaked or changed); restore and the AI drafts' accept and delete refused to `read` and `copy`; the editor's deletes of a released section, its item, a prerequisite and its section, and the after_item section `409 used_by_classes` (nothing touched), an unused section and item deleted, the owner's deletes allowed.
- `internal/attempts/share_test.go` `TestSharedQuestionRubricHidden`: the owner reads the essay's rubric, a `read` and an `edit` collaborator do not (nor in the editor's update answer).
- `internal/files/course_share_test.go` `TestSharedCourseFiles` (MinIO): `read` and `copy` refused sign and confirm; a collaborator downloads the course's files and page images; another org's professor and a student `404`; an editor's sign and confirm `403`, a file item of an existing file allowed; the editor's deletes leave the link to the cleanup, which releases it; unshared, `404`.
- `internal/attempts/share_test.go` `TestSharedEditorAndSnapshots`: an editor's change to a question does not reach a started attempt and reaches the next one; the class's quizzes stay `404` to the editor; a used question cannot be deleted.
- `internal/db/share_rls_test.go` `TestCourseCollaboratorPolicies`: the policies alone (reads, the edit writes, the other course, a share across orgs gives the same access (migration 00112), student and admin scopes, a disabled membership and an archived org changing nothing, a deactivated account giving nothing, the share rows read-only to their professor, no course delete or owner change, the internal pair check not executable, the look-up finding professors of any org).

## Sharing screens (M10-T04c)
Code: `web/src/pages/ShareCourseDialog.tsx`, `CourseSharing*.test.tsx`, `CopyQuestionsDialog.tsx`, `web/src/workspace/course-access.ts` (`useCourseAccess`), `copy-sources.ts`, `courses-api.ts`; e2e `e2e/tests/course-sharing.spec.ts`.
- **T04c1:** the owner's "Partager" dialog on the course page (look-up by e-mail, role with its explanation, change, remove, the suspended mark); the courses list has two tabs, "Mes cours" and "Partagés avec moi" (owner and access columns); a shared course's page shows who shares it and the caller's access, the title, description and language are read-only to non-owners, the syllabus is rendered for `read`/`copy` and edited for `edit` (no image upload: uploads are the owner's).
- **T04c2, the role limits:** `useCourseAccess(courseId)` reads the course's `access`; while it loads or fails the caller is taken for the owner (the server is the check, `403`/`404`), so a collaborator may see owner controls for an instant on a direct link. `read`/`copy`: the outline, items, bank, a page item and a question are shown without write controls (the question form is a disabled fieldset, a page item is rendered). `edit`: also adds, moves, renames and deletes sections, items and questions, but has no copy-into button, no file upload, no AI drafts, no rubric; deleting a section or a question does not read the owner-only `…/releases` and `…/uses` (the server's `409 used_by_classes` / `question_in_use` is explained instead). The owner alone has the copy dialogs (sections: "Copier depuis un autre cours" on the outline; questions: on the bank).
- **Copy dialogs:** the source select lists the professor's other courses and the courses shared with them at `copy` or `edit`, a shared one as "Titre — Propriétaire"; refusals `403 forbidden` and `404 not_found` (the share ended) and `file_gone` are explained.
- **Not done:** the delete confirmation of a section does not name the owner's classes to an editor; the read-only question form still carries the "Modifier la question" heading.

## Copying from a shared course (M10-T04b)
Decision 10 of `docs/plans/M10.md`. Code: `backend/internal/courses/copy.go` (`copySections`, `copySource`, `lockForCopy`, `copyFiles`), `copy_questions.go` (`copyQuestions`), `internal/files/delete_job.go`; migration `00111_course_copy_shared.sql`; queries `internal/db/queries/course_copy.sql`.
- **Who:** a professor copies into **their own** course (the target: `needOwner`) from a **source** that is another of their courses or a course shared with them at role `copy` or `edit`. A source shared at `read` is `403 forbidden`; a source neither theirs nor shared with them (or unknown, or another org's) `404 not_found`; the same course `400 invalid_source`. Copying *into* a shared course is the owner's alone (`403` to a collaborator). A student and the admin `403`; an impersonation is refused (`403 read_only_impersonation`).
- **Sections:** `POST /app/courses/{id}/sections/copy {source_id, section_ids}`, unchanged from M2-T09 ("Copying sections between courses") except the source may be shared. The copies, their items and their files rows are the copier's (`owner_id` = the target's owner). Not copied: releases, progress.
- **Questions:** `POST /app/courses/{id}/questions/copy {source_id, question_ids}` → `200 {questions: [{source_id, id}], copied: {questions, files}, skipped: {retired, existing}}`. The copies keep the kind, prompt, data, answer key, points and tags, with new ids. `copied_from` names the **origin** (the source's `copied_from`, or the source), so a question whose origin the target bank already holds (retired copies included) is skipped as `existing`, a retired source question as `retired`, and two picked copies of one origin give one copy. A rubric snapshot is kept only between the professor's own courses (a shared course's rubrics stay its owner's: `docs/specs/rubrics.md`); AI drafts are never copied. Nothing copied: `200` with the skips, no audit.
- **Files:** between the professor's own courses they are shared as in M2-T09. From a shared course the copier gets **their own files rows naming the same objects** (`docs/specs/files.md`, "Files of a copy from a shared course"), so the copies keep working after the owner deletes theirs or ends the share. File items and the `/app/files/{id}` images of copied pages and prompts point to the copier's rows (`app_rewrite_file_refs`).
- **Locks:** between the professor's own courses both course rows (id order), as M2-T09. From a shared course only the target's row: the copier does not lock the owner's course. Each statement reads the source as it stands, and the counts are checked: a source that changed between reads is `409 invalid_selection` (a foreign-key failure on insert is mapped to it), a source file gone `409 file_gone`; nothing is written in either case. After the inserts, one check over the rows just inserted (`CopiedItemsUnmappedFiles`, `CopiedQuestionsUnmappedFiles`) refuses with `409 invalid_selection` a copied page or prompt that shows a file of the source course the target does not link (a text edited after the file mapping was read): the whole copy rolls back. A reference to no file of the source course (already broken there) is copied as it is. Between the professor's own courses the check holds trivially (the source is locked, its files linked).
- **Bounds:** sections as M2-T09; questions at most `MaxCopyQuestions` (200) picked and `MaxCopyBytes` (5 MB) per call (`400 invalid_selection` / `too_large`); the target bank keeps `MaxQuestions` / `MaxAllQuestions` (`409 too_many`).
- **Audit** on the target: `course.sections_copied` `{source, source_owner, sections, chapters, items, files}`; `course.questions_copied` `{source, source_owner, questions, files, retired, existing}` (ids and counts only).
- **Web:** M10-T04c2 ("Sharing screens" below): both copy dialogs list the shared sources at `copy`/`edit` (a `read` share is not offered), and the bank has its own copy dialog.
- **Tests:** `internal/files/course_copy_share_test.go` (MinIO). `TestCopyFromSharedCourse`: `read` 403 and not shared 404 with nothing written; `copy` copies sections, items and files (each copied file item and image names the copier's own row, the same object), the questions (retired skipped; key, points and tags kept; the prompt image the copier's; no rubric), the copier reads the copies; the audit; a second copy reuses the copier's files rows and skips the questions; `edit` copies into another of the copier's courses; a copy of a copy brought home skipped by origin; the hourly cleanup releases nothing in use; the owner deletes the source section and question and ends the share: their rows go, the objects stay and the copier's copies still download; copying again `404`; the copier's last delete removes the objects. `TestCopyFromSharedCourseRefusals`: into the shared course 403, another org's professor 404, into another professor's course 404, a student 403, the same course, an unknown source, nothing picked, the question caps and `MaxQuestions`, and the owner copying between their own courses through the same route. `internal/files/course_copy_share_more_test.go` (review): a source file deleted while a copy waits on its object lock `409 file_gone`, nothing written; a page and a prompt edited mid-copy (a test trigger) to show an unmapped source file `409 invalid_selection`, rolled back, and the same copies going through without it (a broken reference copied as is); the delete job keeping an object a copier's row still names and deleting it with the last row; a copy brought back to the owner reusing the owner's own row (one row per object and owner, linked, counted, downloads); both copy routes `403 read_only_impersonation`. `internal/courses/sharing_test.go`: the new route in the collaborator refusals.

## Course tabs and linked classes (UX6-T04)
Code: `backend/internal/courses/courses.go` (`get`, `linkedClasses`), migration `00131_course_classes.sql` (definer `app_course_classes`), query `CourseClasses` (`internal/db/queries/materials.sql`); web `CoursesPages.tsx`, `CourseClasses.tsx`, `CourseContent.tsx` (phone sheet), `CourseGrip.tsx` (phone up/down); e2e `e2e/tests/course-tabs.spec.ts`.
- **Counters:** `GET /app/courses/{id}` also answers `question_count` (the bank's active questions, anyone who reads the course) and, to the owner only, `class_count` (the owner's classes that use the course, in any org). The list route answers neither. They feed the tab counters ("Banque de questions 24", "Classes liées 2") and "utilisé par N classes" in the subtitle (owner only).
- **`GET /app/courses/{id}/classes`** (owner only: `needOwner`, `authz.Read`; a collaborator, a student and the admin get `403`/`404` as the other owner-only routes; an impersonation may read): `{classes: [{id, org_id, org_name, title, semester_label, students, archived}]}`, live classes first, then by org name and title, at most 200. A course is the professor's and a class an org's, so the owner's classes of one course can sit in several orgs: the read is the definer `app_course_classes(course, owner)` (migration 00131, like `app_section_release_classes`), which filters `owner_id` itself and answers read only. `students` counts the class's `active` members.
- **Indexes (EXPLAIN):** `classes_course_idx (course_id)` finds the classes, `semesters_id_org_key` and `orgs_pkey` the joins, and the primary-key index `class_members (class_id, account_id)` counts the students per class: no new index.
- **Web:** the course page has the tabs "Contenu", "Banque de questions" and, for the owner, "Classes liées" (`?tab=classes`); each class links to its class page (in its own org). A bank change (create, edit, retire, delete, copy, AI draft accepted) refreshes the course so the counter follows. On a phone (below 768 px) the outline is a bottom sheet opened from a bar that names the current chapter ("Plan du cours · 2/13"), picking a chapter closes it; the grips of the outline and of the item cards are two up/down buttons instead of a drag handle (the keyboard and mouse drag stay on desktop).
- **Tests:** `internal/courses/courses_test.go` `TestLinkedClasses` (the class with its org, semester and students, the counters, another professor 404, student and admin 403, another course lists none, impersonation read); web `CourseTabs.test.tsx`, `CoursePhone.test.tsx`.
- **Not done:** per-class release status chips on the chapter ("L3 Info · programmé 24 nov.": the chapter lists the classes that use it, without the release state), the item "..." menu of the phone mockup (items keep their edit and delete buttons), the phone's chapter header with a back arrow, the "écrit plus confortablement sur ordinateur" note (the page editor works on a phone), and a linked-class column of releases or progress.
