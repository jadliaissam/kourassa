# Class release settings (M2-T06)

Code: `backend/internal/materials` (routes and the sweeper task `materials.release_due`), migrations `00040_class_release.sql` and `00108_release_after_item.sql` (M10-T06a), queries `materials.sql`; web `web/src/pages/ClassMaterials.tsx` (the class's "Supports" tab), `web/src/workspace/materials-api.ts`.

## Data
- `class_section_release (class_id, org_id, section_id, mode, opens_at, released_at, updated_by, updated_at)` is org-scoped (the class's org, org RLS). Its primary key is `(class_id, section_id)`, and it is deleted with its class or its section.
  - **No row = hidden** (the default).
  - `mode`: `visible` (now) or `scheduled` (from `opens_at`; the database keeps `opens_at` exactly on scheduled rows).
  - `released_at`: when `content.released` went out (at once, or by the sweeper).
  - `after_item` (M10-T06a): opens **per student**, see "After an item" below; `prerequisite_item_id` names the item, `opens_at` is an optional "not before" date.
- The section is the professor's (owner RLS). The API checks it belongs to the class's course.

## The rule
- `app_section_visible(class, org, section, now)` (SECURITY DEFINER) is **the one rule every student read goes through**. A section or chapter is visible when it is released (`visible`, or its `opens_at` has passed) and, for a chapter, its section is released too.
- **Students never receive hidden content.**
  - Course files: `app_course_file_for_student` (M2-T04) now also requires the file to be the syllabus' image, a released item's file, or an image of a released page.
  - The syllabus is always visible (issue 17).
  - The student reader (M2-T07) uses the same function.
- Since M10-T06a the rule takes the member: `app_section_visible(class, org, section, now, member)`. The four-argument form is the same rule for no member (the class-wide answer: what every student sees), in which an `after_item` section is never visible. Every student read passes the reading member: the reader (`app_student_materials`, `app_student_item`), course files and page images (`app_course_file_for_student`), the professor's view of one student's progress. The class-wide form serves the professor's `visible` flag, the `content.released` bell (`app_release_notice`) and a prerequisite's own section.
- Times are absolute (UTC in the database). A date is typed as a local wall-clock time in the **org's time zone** (`YYYY-MM-DDTHH:MM`, Go's embedded tzdata: the 2026 Casablanca shifts are the build's) and stored as that instant. A wall-clock time that does not exist (the hour skipped at a time change) is taken as Go's `time.ParseInLocation` resolves it; it is not refused.

## After an item (M10-T06a)
Migration `00108_release_after_item.sql`; decision 12 of `docs/plans/M10.md`.
- **The rule:** an `after_item` section (or chapter) is open to a member when the member has marked the prerequisite item done (`item_progress`), its `opens_at` (if any) has passed, and the prerequisite's own section is visible to the whole class (the class-wide answer: never per student, so the rule goes one level deep and cannot loop). A chapter still needs its section open to the same member; a chapter of an `after_item` section opens with it.
- **Checked at save** (`PUT …/materials/{sid}` `{mode: "after_item", prerequisite_item_id, opens_at?}`):
  - an item of the class's course, owned by the professor: else `400 invalid_prerequisite` (an item of another course or another professor is not found under owner RLS);
  - in a section that comes **before** the released one in reading order (a section, then its chapters, as the reader lists them): else `400 prerequisite_not_earlier` (its own items and its own chapters' items are not earlier);
  - its section, and that section's parent for a chapter, released to the whole class (`visible` or `scheduled`): else `409 prerequisite_hidden`. A hidden prerequisite could never be done; one behind its own prerequisite would chain (refused: no chains in v1.7).
  - A section holding a prerequisite (an item of it or of one of its chapters) of an `after_item` release of the class cannot then be set `hidden` or `after_item`: `409 prerequisite_in_use` (change the dependent first). Setting it `scheduled` stays allowed: until its date the dependent is closed for everyone (the rule checks the prerequisite's section at read time).
  - The save takes the class's lock, so two saves of one class never cross.
- **Deleting** the prerequisite item, or its section, deletes the release row (`ON DELETE CASCADE`): the section goes back to **hidden**, never open. The course edit sends `content.updated` to every class, so open pages refetch.
  - T06b gap: the server exposes no read of the dependents of an item or section (`GET …/releases` lists the classes releasing a section itself, not the `after_item` rows that wait on its items). The course's item and section delete confirmations therefore carry a fixed line ("si une section de vos classes s’ouvre après … elle repassera masquée") and do not name the sections. Naming them needs a small read (e.g. `GET /app/courses/{id}/items/{iid}/dependents`, `class_section_release` by `prerequisite_item_id`, SECURITY DEFINER like `app_section_release_classes`).
- **Reordering** sections after the save keeps the release: the earlier-section check is at save time only; at read time the prerequisite only has to be visible to the class, so no reorder can open hidden content.
- Changing a class's course: the old course's sections and items are not the class's course any more, so nothing of them opens.
- `released_at` on an `after_item` row is when its date passed (the save time without a date); the professor's `visible` is `false` (no student sees it as a class).
- **Events:** never `content.released` on the class topic for an `after_item` release (classmates see nothing new).
  - A student's done mark (`PUT /app/me/classes/{id}/items/{iid}/done`) that opens a section for them emits `content.released {class, section}` on **their** `user:{account}` topic; un-marking it emits `content.hidden {class, section}` there (the class id, as other user-topic events carry, so a client knows which class's materials to refetch). Repeating a mark changes nothing and emits nothing.
  - The sweeper (`materials.release_due`) stamps an `after_item` date once it passes (`app_due_after_item_releases`), audits `class.material_released` `{section, mode: after_item}` and emits `content.released {class, section}` on the topic of each active student who sees it then. No bell: the class as a whole sees nothing new.
  - A save to `after_item` emits `content.released {class, section}` on the topics of the students it opens for now (those who already marked the prerequisite done); a save that takes a section away from some students (visible → `after_item`, another prerequisite, hidden, a later date) emits `content.hidden` on the class topic (IDs only; each student's refetch shows them the truth). Saving the same `after_item` again emits nothing.
- **Refetch contract:** events name only the section whose own release changed, never the sections that depend on it. Moving a prerequisite's section to a later date (`scheduled`) closes its dependents **silently** (no event for them; the rule checks the prerequisite's section at read time), and the dependents open again with that date without an event of their own. Clients must therefore refetch the **whole** materials outline (and any open item) on any materials event of the class (`content.released`, `content.hidden`, `content.updated` on `class:{id}`, and `content.released` / `content.hidden` on `user:{account}` naming the class), never patch one section from a payload.
- **The student reader** marks a prerequisite: `unlocks: true` on an item whose done mark opens more of the course. What it opens (the section's title or id) is not said until it opens.
- Audit: `class.material_release` `{section, mode, prerequisite}`.

## API (Professor, owner of the class)
| Route | Behaviour |
|---|---|
| `GET /app/classes/{id}/materials` | `{course_id, sections}`: the class's course outline in order. Each section and chapter has `release {mode, opens_at, released_at, prerequisite_item_id, prerequisite_title?}` (`mode` is `hidden` without a row; `prerequisite_*` on `after_item`), `visible` (what the whole class sees now, the parent rule applied; `false` for `after_item`) and `items`. |
| `PUT /app/classes/{id}/materials/{sid}` `{mode, opens_at?, prerequisite_item_id?}` | `hidden` deletes the row; `visible` releases now; `scheduled` with `opens_at` (a past date releases at once); `after_item` with `prerequisite_item_id` and an optional `opens_at` (M10-T06a). `200 {release}`. Errors: `400 invalid_mode`, `invalid_opens_at`, `invalid_prerequisite`, `prerequisite_not_earlier`; `404` for a section of another course; `409 class_read_only`, `prerequisite_hidden`, `prerequisite_in_use`. Audit `class.material_release` `{section, mode, prerequisite?}`. |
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
- The class's **"Supports"** tab (UX6-T05, owner design `docs/ui-redesign/mockups/SupportsV2.dc.html`) lists the course's sections and chapters, each with a three-way switch: Visible / Programmé / Masqué (`materials-node-{id}-vis-visible|scheduled|hidden`). Visible and Masqué save in one click; Programmé opens the schedule popover (a bottom sheet on a phone, `-sched`): quick dates (demain, lundi, dans une semaine, at 08:00 in the org's zone), a date and a time in the org's zone, or "Après un élément" (`-sched-mode-after`), then Programmer (`-sched-confirm`). Visibility is set per section and chapter only (owner, 2026-12-02); items have no setting and show what their section or chapter shows. Adding, renaming and reordering stay on the course page.
- Each save shows a toast naming the change with "Annuler", which saves the previous setting again with the same PUT. A refused click on the switch shows the error in a toast; a refused schedule keeps the popover open with the error (`-sched-error`).
- A pill says what the students see: Visible, Ouvre le {date}, Après un élément or Masqué. A node that follows a more restrictive (or later) parent shows the parent's state with a lock and a tooltip saying so; the filter tabs (Tous, Visible, Programmé, Après un élément when present, Masqué) count sections and chapters by that effective state.
- "Vue étudiant" (`materials-preview`) shows the outline as the students see it now. Tout afficher / Tout masquer, the notify switch and the not-finished card are kept. "Modifier le cours" opens the course. A read-only class shows the switches disabled.
- The course page's section delete confirmation names the releasing classes.
- **After an item (M10-T06b):** the schedule popover offers "Après un élément" (UX6-T05; before, a mode select). It shows a select of prerequisite items (`data-testid` `materials-node-{id}-sched-prerequisite`) grouped by section (`<optgroup>`; `Select` options take an optional `group`), a "Pas avant" `datetime-local` (optional, the org's zone) and Programmer (disabled until an item is chosen; nothing is sent on choosing the mode). Candidates are the class's items (the progress read) of the sections **before** this one in reading order (a section, then its chapters), only where that section is `visible` or `scheduled` (a chapter also needs its section so): the same checks the server makes. A saved prerequisite stays selectable even if not listed. The server's refusals read as messages: `invalid_prerequisite`, `prerequisite_not_earlier`, `prerequisite_hidden`, `prerequisite_in_use`. A saved row shows the badge "Après un élément" and the line "S’ouvre après « title »" (", pas avant le {date}").
- **Student side (M10-T06b):** `content.released` / `content.hidden` refetch the whole outline and any open item from `class:{id}` and from `user:{account}` when the payload `class` names the class (never a patch from a payload, never from another class). Marking or un-marking an item with `unlocks: true` also refetches the outline. An item with `unlocks: true` shows "Terminer cet élément ouvre la suite du cours." in the list and in the reader. A section that is not open shows **nothing** (no lock line, no title, no date): the student's refetch simply gains the section.
- Delete confirmations (course item, section): a fixed line about sections that open after it going back to hidden (see the T06b gap above).
- **Student pages** (`web/src/auth/student-materials-api.ts`): `content.released` and `content.hidden` refetch the class's materials and any open item; `content.updated` refetches those and the syllabus. The class page's syllabus is folded by default and drawn with the materials list, not after it (M2-T10a; Lighthouse in `docs/perf/reader.md`).

## Tests
- `internal/materials/materials_test.go` `TestRelease` covers:
  - hidden by default; the parent rule; another class of the same course;
  - one event per release, none for a repeat;
  - a date across the 2026-03-22 Casablanca shift (closed a second before, open at the instant), the sweeper's event once, a past date at once;
  - hiding (`content.hidden`), refusals, access, a read-only class, the releasing classes.
- `internal/files/course_files_test.go`: a member gets `404` while the file's section is hidden, then reads it once it is released.
- `internal/materials/content_updated_test.go` `TestContentUpdated` (M2-T10a): one `content.updated` per class of the course for each kind of edit, none for a no-op save or a refused change, none on another course's class; an empty payload; each class topic's seq has no gap, `content.released` included.
- `internal/materials/prerequisite_test.go` `TestPrerequisiteRelease` (M10-T06a): student A marks the prerequisite done and sees the section and its chapter at once (reader list, items, the rule), student B does not; `content.released` once on A's topic, never on B's or the class topic; un-marking closes it (`content.hidden` on A's topic); a "not before" date holds it, the sweeper tells A once; every refusal (another course's or professor's item, a later section, its own chapter, a hidden section or parent, a chain, a bad date); a held prerequisite section cannot be hidden; a later date on it closes the dependent; the professor's view of each student's progress; another professor `404`, a student `403`; deleting the prerequisite hides the section.
- `internal/files/course_files_test.go`: a file of an `after_item` section reaches the member who marked the prerequisite done, not a classmate, and not after un-marking.
- `web/src/pages/ClassMaterials.test.tsx` (M10-T06b: candidates, payload, the four refusals, the saved rule); `web/src/pages/StudentAppPages.test.tsx` (the hint, the user-topic refetch, another class ignored); `CourseOutline.test.tsx` and `SectionItems.test.tsx` (the delete line). No e2e yet: the materials journey needs the mail catcher and a two-student join.

# Progress for the professor (M2-T08)

Code: `backend/internal/materials/progress.go`, queries `materials.sql` (no migration); web `web/src/pages/ClassMaterials.tsx`, `web/src/pages/StudentDetailsPage.tsx`, `web/src/workspace/materials-api.ts`.

## Data
- Read from `item_progress` (M2-T07): one row per student and item marked done. Nothing new is stored.
- **Who counts:** the class's current students, i.e. members with status `active`. A removed or pending member's rows stay but are not counted on the Materials tab.

## API (Professor, owner of the class)
| Route | Behaviour |
|---|---|
| `GET /app/classes/{id}/progress` | `{students, items: [{id, section_id, kind, title, done}]}`: the number of active students and **every** item of the class's course, hidden ones too, with how many of those students marked it done. |
| `GET /app/classes/{id}/members/{memberId}/progress` | `{released, done, items: [{id, section_id, section_title, kind, title, done_at}]}`: the items this member sees now (`app_section_visible` for the member, M10-T06a: an `after_item` section counts for a student who opened it) in reading order, each with when this member marked it done (`null` if not), the number released and the number done among them. A member of any status (a removed student keeps their history). Progress on items now hidden is neither listed nor counted. |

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

# Supports aggregates and bulk release (UX6-T01s)
Plan: `docs/plans/UX.md` §UX6. Code: `backend/internal/materials/supports.go` (routes, `release` of `materials.go` for the switch), migration `00130_supports_aggregates.sql`, queries `materials.sql` ("UX6-T01s"). Web: types and fetchers only (`web/src/workspace/materials-api.ts`); the screen is UX6-T02. Mockups: `Supports`, `MSupports`.

## What has a source and what does not
- **Class progress, per item and per section, states, counts, last activity:** from `item_progress`, `class_section_release` and the course outline. Nothing new is stored.
- **"Students who have not finished anything" (owner decision, 2026-11-22).** The mockups say "n'ont ouvert aucun support", but the app records only "marked done" (`item_progress`); a reader's open is not stored, and storing it would be a new table of students' reading activity (export, erasure, merge, purge). So the list and the count are named `not_finished` and mean **"marked done", never "opened"**. Exact rule: an **active** member of the class is listed when they have marked **no item done among the items the whole class sees now**, that is the items of the sections and chapters released to the class (mode `visible`, or `scheduled` with its date passed; a chapter needs its section too; `after_item` sections are not class-wide, so not counted). A mark on a hidden, scheduled-ahead or `after_item` section's item does not count; when nothing is released yet every active student is listed (the screen may hide the card then). Removed and pending members and other classes' students are never counted. Wording for UX6-T02: fr "N'ont rien terminé", ar "لم ينهوا أي شيء".
- **"Publier au fil des séances" ("avec la séance"):** no such release mode exists; not served.
- **PDF page count, video duration:** the mockups do not draw them, and there is no source (no PDF reader in `go.mod`; video embeds keep only the URL, and the server never fetches third-party URLs). Not added.
- **The release notification switch:** `classes.notify_on_release`, default **on**: the bell is the existing behaviour (M7-T01c), so nothing changes for existing classes. The owner's "all off by default" rule is about notification emails, which stay behind `email_activity` and the student's own preference, unchanged. The professor can switch it off; off silences the `content.released` bell (and so its email) for a release by hand, in bulk and by the sweeper. No new notification kind and no new email. The value is on `overview` and on the class read (`notify_on_release`).

## API (Professor, owner of the class)
All four: `authz.Professor`; the class's owner only (`classes.Owned` / `classes.Locked`): another professor or org `404`, a student or admin `403`, anonymous `401`. Writes are refused during an impersonation (`403`) and in a read-only (archived) class (`409 class_read_only`); reads work in both.
| Route | Behaviour |
|---|---|
| `GET /app/classes/{id}/materials/overview` | `{course_id, students, notify_on_release, counts, progress, not_finished, sections}`. `students`: active members. `counts`: `{visible, scheduled, hidden, after_item}`, sections and chapters, a chapter under a section the class does not see counts as `hidden` (or `scheduled`/`after_item` by its own state). `progress`: `{percent, done, possible, visible_items, last_activity_at}` over the sections the class sees now: `done` = marked pairs, `possible` = items x students, `percent` rounded (null when `possible` is 0), `last_activity_at` the latest done mark of an active student (null if none). `not_finished`: `{count}`. `sections`: the outline in order, each node `{id, title, position, release, state, visible, held_by_section, items, done_pct, completed_students, subtree_completed_students?, chapters?}`. `state`: `visible` (its date passed), `scheduled`, `after_item`, `hidden`. `held_by_section`: a chapter whose own state is `visible` under a section that is not. `items`: `{id, kind, title, position, done, done_pct, last_done_at}` (`done_pct` null without students). Node `done_pct`: done over own items x students; `completed_students`: students who finished every own item (null without items); `subtree_completed_students` (sections): every item of the section and its chapters. Hidden items count in the item lists (the professor sees all), never in `progress`. Six statements, whatever the size. |
| `GET /app/classes/{id}/materials/not-finished?limit=&cursor=` | `{count, students: [{id (member), account_id, display_name, email}], next}`: active members who marked no item done among the items the class sees now (the rule above), in the order of the shown name (the members list's keyset cursor, tagged with the language); `limit` 1 to 100 (default 100), else `400 bad_limit`; `400 bad_cursor` (also another language's cursor). Name and email are what the members list already shows. |
| `PUT /app/classes/{id}/materials/settings` `{notify_on_release: bool}` | `200 {notify_on_release}`; `400 invalid_settings` without a boolean. Audit `class.material_settings` `{notify_on_release}` on a change only. |
| `POST /app/classes/{id}/materials/release` `{mode: "visible"\|"hidden", section_id?}` | Show all / hide all: every section and chapter of the class's course, or `section_id` (a section with its chapters, or a chapter). One transaction, all or nothing. `visible` overrides a date and an `after_item` prerequisite; `hidden` deletes the rows. Idempotent: `200 {changed, sections}` (the ids whose row changed); nothing changed means nothing written, audited, emitted or notified. Errors: `400 invalid_mode`; `404` for a `section_id` that is not a section of the class's course; `409 prerequisite_in_use` when hiding a section holds the prerequisite of an `after_item` section outside the scope (hiding the whole class is fine: the dependents go too); `409 class_read_only`. |

## Events, notifications, audit
- Bulk: one `content.released {sections: [ids]}` on the class topic for the sections new to the class (not released before, or released but never sent), one `content.hidden {sections}` for those some students saw. Clients refetch the whole outline on any (as for a single release; the payload is not read).
- Bells (unless the class's `notify_on_release` switch is off; default on): one `content.released` notification per recipient for the whole action (a fixed number of statements however many sections: measured, one bell per section cost 250 to 700 ms for 300 students), then one `notification.created` per recipient (`notify.Tell`). When one section or chapter is newly seen (a chapter released with its section is not counted apart) it is named, `{class, class_title, section, section_title}`, as a single release; when several, `{class, class_title, sections: n}` without a title (the bell and the email have a title-less sentence for it: `docs/specs/notifications.md`). Recipients: the class's active students of active accounts.
- Audit `class.material_bulk_release` `{mode, scope: "class" or the section id, sections: [changed ids]}` once per call that changed something.
- Data rights: no new personal data (no table, no column about a person; the switch is a class setting). The not-finished list shows name and email to the class's owner, as the members list does.

## Who counts
Every aggregate counts the same people as the bell: **active members of active accounts** (`class_members.status = 'active'` and `accounts.status = 'active'`; a disabled or pending-deletion account is neither told nor counted, and its marks do not count). This holds for `students`, the item and section counts, `last_done_at`, `completed_students`, `not_finished`, and so for the older `GET .../progress` (M2-T08), whose queries now join the account too. Percentages are rounded, and **never 100 unless every pair is done** (999 of 1000 reads 99).

## Cost and indexes (migration 00130)
`00130` adds one column with a constant default `true` (a catalog change, no rewrite, no backfill) and a column-level `UPDATE` grant; no table, no index.

`TestSupportsPlans` runs every new query (read from `materials.sql`) as `kourassa_app` with the professor's `app.*` settings through `db.InTx`, custom and generic plans, on 300 active students, 404 items, about 50 000 progress rows in the class and 180 000 more in three other classes of the same course, beside 20 000 items and 2 000 sections of other professors' courses and 60 other classes holding release rows. It asserts no sequential scan of `item_progress`, `course_items` or `class_section_release`, and the indexes (`item_progress_class_idx`, `course_items_course_idx`). Plan faults it found, all from the row-level-security predicates making the planner estimate one row for the course tables: a CTE join of the sections (nested loops, 70 ms), then the accounts join added for "who counts" (a custom plan probing `accounts` once per item, 238 ms). The fix is the same shape in every query: the recipients (members joined to their active accounts) are a `MATERIALIZED` set, `item_progress` is aggregated once against it (a hash join, class index), and the course tables are joined afterwards.

Measured through the real handlers on that data (laptop, median of 9):
| Call | Time |
|---|---|
| `GET overview` | 61 ms (worst 75) |
| `GET not-finished` | 10 ms |
| `POST release` hide all | 5 ms |
| `POST release` show all, the writing path, 9 alternating rounds, each new to the class and telling its 300 students once | 26 ms (worst 50), 2 700 bells in all |
| each new query alone | 1 to 43 ms (`ClassSectionCompletion` the slowest) |

A **large class**, `TestSupportsLarge`: 2 000 active students x 1 004 items, 1 626 859 progress rows (seeded in 22 s), as `kourassa_app` through the real handlers:
| Call | Time |
|---|---|
| `GET overview` | **1.21 s** median (worst 1.27 s) over 800 ms |
| `GET not-finished` | 419 ms |
| first show all, with 2 000 bells | 339 ms |
| `ClassItemStats` / `ClassSectionCompletion` / `CountNotFinished` alone | 385 / 675 / 266 ms |

The large overview is above the 800 ms budget. Each of its three aggregates reads the class's whole progress (1.6 million rows, a sequential scan being the right plan when the class holds the table). Not redesigned here; options, cheapest first: serve `completed_students` and `subtree_completed_students` (the 675 ms query) only when asked (`?detail=`) or after the first paint; derive `not_finished` from the same pass as the item counts (one scan instead of three); keep per-class counters (a table maintained by the done mark, or a short server cache keyed by the class's last progress write). At the usual size (300 students) the overview is 61 ms.

## Known limits
- `ClassOutline` stops at 5 100 sections and chapters and `ClassItemStats` / `ClassItemProgress` at 20 000 items, **without any signal** to the client: a larger course shows a truncated outline and counts. (The student reader has the same 20 000 cap.)
- A scheduled release whose date has passed and a hand release in the same transaction window can both send their bell: the sweeper stamps `released_at` and tells once, but a save that lands between the due check and the stamp tells again (the "double bell in the sweeper race window", as before UX6-T01s).
- A section that opens after an item (`after_item`) tells nobody when it opens (the student's own realtime event); a bulk show that turns it into `visible` is a new release for the whole class, so students who already opened it are told again.
- `not_finished` means "marked done", not "opened" (above); with nothing released it lists every active student.
- Not-finished and the aggregates are exact at the moment of the read; the bulk release's recipients are computed at its commit time.

## Tests
`internal/materials/supports_test.go`: `TestSupportsOverview` (counts, percentages, last activity, with a removed member, a pending one and another class's student never counted; states and the held chapter; paging; an empty class), `TestSupportsBulkRelease` (show/hide all, a section, a chapter, idempotence, events, audit, `prerequisite_in_use` rolling back, `after_item` overridden, refusals), `TestSupportsNotifySwitch` (default on; off silences the single release, the sweeper and the bulk release; on again: one bell per newly seen section; non-members never told; audited once), `TestSupportsRecipients` (a disabled account is neither counted nor told), `TestSupportsAccess` (another org's professor, a same-org colleague, student, admin, anonymous, impersonation, archived class, unknown class, and a `section_id` of a colleague's or another org's course: 404, nothing changed), `TestPct` (999 of 1000 is 99); `supports_plans_test.go` (`TestSupportsPlans`, `TestSupportsLarge`). `internal/notify/email_test.go` `TestContentReleasedEmailWithoutTitle`; `web/src/app/notification-kinds.test.ts`. `notify_test.go` (M7-T01c) passes unchanged with the default.
