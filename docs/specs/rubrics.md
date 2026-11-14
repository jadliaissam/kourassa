# Rubrics (M5-T03)

Plan: `docs/plans/M5.md` (decisions 4–7, task M5-T03). Code: `backend/internal/rubrics`, migration `00076_rubrics.sql`, queries `internal/db/queries/rubrics.sql`; web `web/src/pages/RubricsPages.tsx` (the list and the editor), `workspace/rubrics-api.ts`, the "Grilles" entry of `workspace/ProfessorShell.tsx`.

T03a (this part) is the professor's library. T03b attaches a rubric to an assignment or an essay/code question as a snapshot.

## Decided (M5-T03a, by the controller)
- **Account-owned, like courses.** A rubric belongs to the professor's account, not to an org: the same library in every org, reusable across classes and orgs. Owner RLS (`app_enable_owner_rls`), every query names `owner_id`.
- **The criteria are one validated JSON document**, because T03b copies it as a snapshot: no table per criterion or level. Order is array order: reordering is a save of the document.
- **Whole-document saves with a revision** (`rev`): optimistic concurrency, `409 rubric_changed` with the stored rubric, like an assignment submission's `rev`.
- **Delete at any time.** Attachments (T03b) are copies, so deleting or editing a rubric never changes an attached one.
- **The total is derived, never stored**: a criterion's maximum is its highest level's points; the rubric's total is the sum of its criteria's maxima, rounded to the hundredth. The API returns it (`total_points`); the editor computes the same live.
- **Points follow the gradebook's rule**: 0 to 1000, two decimals at most (as `assessments.max_points`, `numeric(7,2)`, and a manual column's points).
- **Audit meta holds ids and numbers only** (`docs/specs/audit.md`): the title is free text and stays out of the log.

## Data (owner RLS)
`rubrics(id, owner_id → accounts, title 1–200, description ≤ 2,000, criteria jsonb, rev ≥ 1, created_at, updated_at)`. `criteria` is an array of 1 to 20 criteria (database backstop: an array, 1–20 long, at most 1 MB):

```json
[{"id": "uuid", "title": "Fond", "description": "",
  "levels": [{"id": "uuid", "title": "Insuffisant", "description": "", "points": 0}]}]
```

The server is the authority on the shape. Ids are UUIDs, unique within the document, kept across saves (T03b and the grading of M5-T04 name a criterion and a level by id, never by position); a criterion or level sent without an id gets a new one. No owner change (column grants). Index `(owner_id, updated_at DESC, id DESC)` for the list.

## API
Professors only, on their own rubrics; another professor's rubric `404` (also an id that is not a UUID); a student and the platform admin `403`; an impersonation reads (`GET`) and every write is `403 read_only_impersonation` (the courses' rules, the same `authz` checks). Every answer is `Cache-Control: no-store`.

| Route | |
|---|---|
| `GET /app/rubrics` | `{rubrics: [{id, title, criteria_count, total_points, updated_at}]}`: the whole library (at most 200: no paging), most recently updated first. |
| `POST /app/rubrics` `{title, description, criteria}` | `201 {rubric}`. `409 too_many_rubrics` at 200 rubrics (the professor's creations are serialized by an advisory lock, so the count holds). A `rev` in the body is `400 bad_request`. |
| `GET /app/rubrics/{id}` | `{rubric: {id, title, description, criteria, total_points, rev, created_at, updated_at}}`. |
| `PUT /app/rubrics/{id}` `{rev, title, description, criteria}` | `{rubric}`: the document replaces the stored one and `rev` goes up by one. `rev` is the revision edited from (required: `400 invalid_rev`); another is `409 rubric_changed` with `rubric` (the stored one) beside `error`. The same document again writes nothing (no new `rev`, no audit row). The row is locked (`FOR NO KEY UPDATE`) while it is compared and written. |
| `DELETE /app/rubrics/{id}` | `204`; `404` once gone. |
| `POST /app/rubrics/{id}/duplicate` (no body) | `201 {rubric}`: a copy titled "Copie de …" (cut to 200 characters) with the same description and criteria, new ids, `rev` 1; under the 200 cap (`409 too_many_rubrics`). |

Body refusals (`400`, a stable code; the message names the criterion and level, 1-based), on create and update alike:
- `invalid_title`: 1 to 200 characters once trimmed, one line, no control or format character (a bidi override).
- `invalid_description`: at most 2,000 characters (CRLF stored as LF; no control character but newline and tab).
- `invalid_criteria`: 1 to 20 criteria.
- `invalid_criterion_title` (1–200, one line), `invalid_criterion_description` (≤ 1,000).
- `invalid_levels`: 1 to 10 levels per criterion.
- `invalid_level_title` (1–100, one line), `invalid_level_description` (≤ 1,000).
- `invalid_points`: present, 0 to 1000, two decimals at most (`-0` is taken as 0).
- `duplicate_id`: two criteria or levels share an id.
- `bad_request`: not JSON, an unknown field, a body over 2 MB.

Audit (`audit.Platform`, target type `rubric`, the rubric's id): `rubric.created` (`{}`; a duplicate `{copied_from}`), `rubric.updated` (`{rev}`), `rubric.deleted` (`{}`).

## Web
- **Nav:** "Grilles" (ar "سلالم التقييم") after "Cours" in the professor's workspace (`prof-shell` nav, icon `rubric`), at `/workspace/$orgId/rubrics`.
- **List** (`/workspace/$orgId/rubrics`): `rubrics-header` with "Nouvelle grille" (`rubrics-new`); `rubrics-table`, a row per rubric: title (`rubrics-link-{id}`), criteria count (`rubrics-criteria-{id}`), total (`rubrics-total-{id}`, "5,5 pts"), updated date (`rubrics-updated-{id}`); empty: `rubrics-empty`; loading `rubrics-loading`, failure `rubrics-error`.
- **Editor** (`/workspace/$orgId/rubrics/new`, `/workspace/$orgId/rubrics/$rubricId`; the form `rubric-form`): title (`rubric-title`), description (`rubric-description`); each criterion a card `rubric-c{i}` (0-based) with its title (`-title`), description (`-description`), maximum (`-max`), move up/down and remove buttons (`-up`, `-down`, `-remove`; icon buttons with an `aria-label` such as "Monter le critère 2"; the first cannot go up, the last down, the only one cannot be removed); its levels as rows `rubric-c{i}-l{j}` with title, description and points (`-title`, `-description`, `-points`) and the same three buttons ("Monter le niveau 1 du critère 2"); "Ajouter un niveau" (`rubric-c{i}-add-level`, up to 10; a new level is one point above the criterion's highest) and "Ajouter un critère" (`rubric-add-criterion`, up to 20; a new criterion has the template's four levels). The footer (`rubric-footer`, sticky) shows the live total (`rubric-total`, `aria-live`) and "Annuler" (`rubric-reset`) / "Enregistrer" (`rubric-save`; "Créer" for a new rubric). Plain buttons, keyboard usable; no drag. A move is announced in a polite live region (`rubric-announce`: "Critère déplacé en position 2 sur 4.", "Niveau déplacé en position 1 sur 3 (critère 2)."); when the pressed arrow ends disabled (first or last place), the focus goes to the other arrow of the same card or row.
- **A new rubric** starts from a template: "Critère 1" with four levels, "Insuffisant" 0, "Passable" 1, "Bien" 2, "Très bien" 3 (in Arabic when the interface is). Created: the list (the owner's rule after a create), "Grille créée."
- **Saving** sends the whole document with the revision it was edited from; the fields are read only while it runs (`rubric-fields`, a disabled fieldset), so nothing typed meanwhile is replaced by the answer; saved, the editor follows the stored rubric (the new parts' ids, the new revision), "Grille enregistrée." A refusal shows its message (`rubric-save-error`) and keeps the form. **A conflict** (`409 rubric_changed`) keeps the professor's edits and says so (`rubric-changed`, `rubric-changed-note`): saving again replaces the stored rubric (the editor now edits from its revision), or "Charger la version enregistrée" (`rubric-changed-reload`) takes the stored one instead; so does "Annuler" after a conflict (never the version first opened, which the next save would silently overwrite the stored one with). The conflict also puts the stored rubric in the page's cache: the header and the delete dialog name its title.
- **Duplicate** (`rubric-duplicate`) copies the saved rubric, so it is disabled while the form holds unsaved edits, with a hint (`rubric-duplicate-hint`: "Enregistrez d'abord : les modifications non enregistrées ne seraient pas copiées."). The copy is made and the list opens, "Grille dupliquée."; the cap's refusal shows (`rubric-duplicate-error`). **Delete** (`rubric-delete`) asks first (`rubric-delete-confirm`, its `-message`, `-cancel`, `-submit`): "« … » sera supprimée. Les devoirs et questions qui l'utilisent gardent leur copie."; deleted, the list.
- Another professor's rubric, or one deleted: `rubric-missing`. RTL-safe classes (`ms-`/`me-`, `text-start`), `dir="auto"` on titles and texts. fr and ar.

## Tests
`internal/rubrics/rubrics_test.go`: `TestRubricJourney` (create with ids given and text normalized, the total, get, list; a reorder of criteria and levels keeping ids with a new level; an unchanged save writing nothing; a stale rev `409` with the stored rubric; a missing rev; duplicate with new ids and "Copie de"; delete, then `404`; the audit rows and their meta), `TestRubricValidation` (each refusal's code on create and update, nothing stored or changed; the largest rubric taken), `TestRubricLimit` (200, then `409` on create and duplicate; another professor unaffected; a delete frees a place), `TestRubricNegativeZero` (`-0` points saved again over 0 write nothing), `TestRubricAccess` (another professor `404` on every route and nothing leaked; a bad id `404`; the admin and a student `403`; an impersonation reads and cannot write; RLS: no other scope sees, updates or deletes the row, nor inserts one as its owner). `internal/server/server_test.go` (the six routes in the access matrix). Web `Rubrics.test.tsx` (the list and the nav, the empty library, the template and its total, adding, moving and removing criteria and levels, the body sent, a refused create, an edit saved with its rev and the next one from the new rev, a conflict keeping the edits then replacing (the header and the delete dialog naming the stored title), loading the stored version, "Annuler" after a conflict taking the stored version, the fields read only during a save, a move announced and the focus kept on an arrow, duplicate disabled with unsaved edits, delete with its confirmation, duplicate, the cap, not found; the testid helpers).

## Open
- T03b: attaching a rubric to an assignment or an essay/code question (a snapshot), detaching refused once a grade uses it.
- T03b/T04: criterion and level ids are unique only within one rubric (a duplicate gets new ones, but two professors' or two snapshots' ids are not checked against each other), so rubric scores must be keyed by the snapshot plus the id, never by the id alone.
- T03b: a rubric's total can exceed the item's `max_points` (the grade is capped, decision 6); T03b decides whether attaching such a rubric is refused or warned about.
- The list has no search or paging (200 at most); add them if libraries grow.
- Leaving the editor with unsaved edits does not warn (as the course page).
- The admin's audit page has no `rubric.` family filter (nor `assignment.`): its rows show unfiltered and by actor.
