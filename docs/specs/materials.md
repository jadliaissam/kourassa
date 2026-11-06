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

## Web
- The class's **"Supports"** tab lists the course's sections and chapters, each with "Pour les étudiants": Masqué / Visible maintenant / Ouvre le… (a `datetime-local` in the org's zone, then Enregistrer).
- Each row starts over from the server's state when it changes (a save, a refetch, another tab), and a failed save puts the select back; the error says why.
- A badge says what the students see: Visible, Ouvre le {date}, Masqué, or "Masqué (section masquée)" for a released chapter under a hidden section.
- "Modifier le cours" opens the course. A read-only class shows the settings disabled.
- The course page's section delete confirmation names the releasing classes.

## Tests
- `internal/materials/materials_test.go` `TestRelease` covers:
  - hidden by default; the parent rule; another class of the same course;
  - one event per release, none for a repeat;
  - a date across the 2026-03-22 Casablanca shift (closed a second before, open at the instant), the sweeper's event once, a past date at once;
  - hiding (`content.hidden`), refusals, access, a read-only class, the releasing classes.
- `internal/files/course_files_test.go`: a member gets `404` while the file's section is hidden, then reads it once it is released.
- `web/src/pages/ClassMaterials.test.tsx`.
