# Class release settings (M2-T06)

Code: `backend/internal/materials` (routes and the sweeper task `materials.release_due`), migration `00040_class_release.sql`, queries `materials.sql`; web `web/src/pages/ClassMaterials.tsx` (the class's "Supports" tab), `web/src/workspace/materials-api.ts`.

## Data
- `class_section_release (class_id, org_id, section_id, mode, opens_at, released_at, updated_by, updated_at)` is org-scoped (the class's org, org RLS). Its primary key is `(class_id, section_id)`, and it is deleted with its class or its section.
  - **No row = hidden** (the default).
  - `mode`: `visible` (now) or `scheduled` (from `opens_at`; the database keeps `opens_at` exactly on scheduled rows).
  - `released_at`: when `content.released` went out (at once, or by the sweeper).
- The section is the professor's (owner RLS). The API checks it belongs to the class's course.

## The rule
- `app_section_visible(class, org, section, now)` (SECURITY DEFINER) is **the one rule every student read goes through**. A section or chapter is visible when it is released (`visible`, or its `opens_at` has passed) and, for a chapter, its section is released too.
- **Students never receive hidden content.**
  - Course files: `app_course_file_for_student` (M2-T04) now also requires the file to be the syllabus' image, a released item's file, or an image of a released page.
  - The syllabus is always visible (issue 17).
  - The student reader (M2-T07) uses the same function.
- Times are absolute (UTC in the database). A date is typed as a local wall-clock time in the **org's time zone** (`YYYY-MM-DDTHH:MM`, Go's embedded tzdata: the 2026 Casablanca shifts are the build's) and stored as that instant. A wall-clock time that does not exist (the hour skipped at a time change) is taken as Go's `time.ParseInLocation` resolves it; it is not refused.

## API (Professor, owner of the class)
| Route | Behaviour |
|---|---|
| `GET /app/classes/{id}/materials` | `{course_id, sections}`: the class's course outline in order. Each section and chapter has `release {mode, opens_at, released_at}` (`mode` is `hidden` without a row), `visible` (what the students see now, the parent rule applied) and `items`. |
| `PUT /app/classes/{id}/materials/{sid}` `{mode, opens_at?}` | `hidden` deletes the row; `visible` releases now; `scheduled` with `opens_at` (a past date releases at once). `200 {release}`. Errors: `400 invalid_mode`, `invalid_opens_at`; `404` for a section of another course; `409 class_read_only`. Audit `class.material_release` `{section, mode}`. |
| `GET /app/courses/{id}/sections/{sid}/releases` | `{classes: [{class_id, title, org_name}]}`: the classes, in any of the owner's orgs, that released the section or one of its chapters (`app_section_release_classes`). The delete confirmation names them (M2-T02). |

## Events
- `content.released` `{section}` on `class:{id}`:
  - at once when a change makes the section visible (not again if it already was);
  - from the sweeper (`materials.release_due`, every 30 s) for a scheduled one whose date has passed, once (`released_at`), across orgs through `app_due_releases`.
- `content.hidden` `{section}` when a visible section is hidden.
- Payloads hold IDs only; clients refetch the class's materials on **any** of these events (M2-T07's live unlock). The events follow the section's own setting, not the parent rule: a chapter released under a hidden section sends `content.released`, and hiding a section sends `content.hidden` for that section only. A refetch shows the truth either way.
- A scheduled release that is already due but not yet sent by the sweeper, then set visible (or saved again), sends `content.released` with that change; the sweeper then skips it, so nothing is lost or sent twice.
- `content.updated` `{}` on `class:{id}` of **every** class of the course (M2-T10a), when the professor changes the course's content: a section or chapter created, renamed, reordered, deleted or copied in; an item created, edited, reordered or deleted; the syllabus or the course's title, description or language. A save that changes nothing, or a refused one, sends none. A class linked to another course (`PUT /app/classes/{id}` with a new `course_id`) sends it on that class's topic.
  - Emitted last in the edit's transaction (`courses.contentChanged`): the class topics come from `app_course_class_ids` (migration 00043, SECURITY DEFINER: a course's classes can be in several of the owner's orgs, out of the request's RLS scope; it answers only for the transaction's own account), then `realtime.EmitEach` writes one event per topic in one set-based insert, so an edit costs the same two statements however many classes there are.
  - The payload is empty: it says that something changed, never what. Hidden content cannot leak through it; the refetch goes through the usual visibility rule.

## Web
- The class's **"Supports"** tab lists the course's sections and chapters, each with "Pour les étudiants": Masqué / Visible maintenant / Ouvre le… (a `datetime-local` in the org's zone, then Enregistrer).
- Each row starts over from the server's state when it changes (a save, a refetch, another tab), and a failed save puts the select back; the error says why.
- A badge says what the students see: Visible, Ouvre le {date}, Masqué, or "Masqué (section masquée)" for a released chapter under a hidden section.
- "Modifier le cours" opens the course. A read-only class shows the settings disabled.
- The course page's section delete confirmation names the releasing classes.
- **Student pages** (`web/src/auth/student-materials-api.ts`): `content.released` and `content.hidden` refetch the class's materials and any open item; `content.updated` refetches those and the syllabus. The class page's syllabus is folded by default and drawn with the materials list, not after it (M2-T10a; Lighthouse in `docs/perf/reader.md`).

## Tests
- `internal/materials/materials_test.go` `TestRelease` covers:
  - hidden by default; the parent rule; another class of the same course;
  - one event per release, none for a repeat;
  - a date across the 2026-03-22 Casablanca shift (closed a second before, open at the instant), the sweeper's event once, a past date at once;
  - hiding (`content.hidden`), refusals, access, a read-only class, the releasing classes.
- `internal/files/course_files_test.go`: a member gets `404` while the file's section is hidden, then reads it once it is released.
- `internal/materials/content_updated_test.go` `TestContentUpdated` (M2-T10a): one `content.updated` per class of the course for each kind of edit, none for a no-op save or a refused change, none on another course's class; an empty payload; each class topic's seq has no gap, `content.released` included.
- `web/src/pages/ClassMaterials.test.tsx`.

# Progress for the professor (M2-T08)

Code: `backend/internal/materials/progress.go`, queries `materials.sql` (no migration); web `web/src/pages/ClassMaterials.tsx`, `web/src/pages/StudentDetailsPage.tsx`, `web/src/workspace/materials-api.ts`.

## Data
- Read from `item_progress` (M2-T07): one row per student and item marked done. Nothing new is stored.
- **Who counts:** the class's current students, i.e. members with status `active`. A removed or pending member's rows stay but are not counted on the Materials tab.

## API (Professor, owner of the class)
| Route | Behaviour |
|---|---|
| `GET /app/classes/{id}/progress` | `{students, items: [{id, section_id, kind, title, done}]}`: the number of active students and **every** item of the class's course, hidden ones too, with how many of those students marked it done. |
| `GET /app/classes/{id}/members/{memberId}/progress` | `{released, done, items: [{id, section_id, section_title, kind, title, done_at}]}`: the items the students see now (`app_section_visible`) in reading order, each with when this member marked it done (`null` if not), the number released and the number done among them. A member of any status (a removed student keeps their history). Progress on items now hidden is neither listed nor counted. |

- Both use `classes.Owned`: another professor, in the same org or another, gets `404`; a student gets `403`. An unknown member or a member of another class gets `404`.
- Reads only, so no audit entry.
- **No N+1:** the class counts are two queries (the active students, then the items with a grouped count). The student's part is one membership check and one query. The number of queries does not depend on the number of items or students. Each list is capped at 20,000 rows, the same limit as the student reader.

## Web
- **Supports tab:** under each section and chapter, its items, each with "{done} / {students} terminé". A line under the hint says what the count means. The release settings show even if the counts fail to load; a muted line then says so. Removing a student refetches the counts.
- **The student's page** (M1-T20) has a "Supports" section: "{done} / {released} contenus publiés terminés", then each released item with its section and a badge, "Terminé le {date}" or "Pas encore". If nothing is released yet, a short line says so.

## Tests
- `internal/materials/progress_test.go` `TestProgress` covers:
  - the counts against a direct `item_progress` count, with a removed member not counted and a done item that is now hidden;
  - the student's released items in reading order. A chapter released under a hidden section and a section scheduled an hour ahead, each with a done item, are neither listed nor counted; the scheduled one appears once its time passes;
  - the same number of queries after adding sections, items, students and progress, and at most 6 (begin, scope, class, two reads, commit). `testdb.Counting` gives a pool whose statements a pgx `QueryTracer` and `BatchTracer` count;
  - access: another org's professor, a same-org professor, a student, an unknown member, a member of another class.
- `web/src/pages/ClassMaterials.test.tsx` and `StudentDetails.test.tsx`.
- `e2e/tests/materials.spec.ts`: after the student marks the page done, the professor sees "1 / 1" on the Supports tab and on the student's page.
