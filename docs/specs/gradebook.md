# Gradebook (M3-T13 engine, M3-T14 grid and writes, M3-T15 rattrapage)

Code: `backend/internal/grading` (`gradebook.go`: the pure engine, `Compute`; `gradebook_api.go`: the loading and the route), migration `00056_grades.sql`, `gradebook_write.go`: manual columns, cells, overrides), queries `internal/db/queries/grading.sql`. Web: `web/src/pages/Gradebook.tsx`, `web/src/workspace/gradebook-api.ts`. Publishing with M3-T16; the student's Grades tab with M3-T17. The class's rules and categories: `docs/specs/grading.md`.

## Data (org RLS, the class's org)
- `grades(assessment_id, member_id, org_id, class_id, value, updated_by, updated_at)`, key `(assessment_id, member_id)`: a manual column's cell, in the column's points. `value` is `numeric(7,3)`, 0 or more; at most the column's `max_points` is the API's check (M3-T14).
- `grade_overrides(assessment_id, member_id, org_id, class_id, value, excused, reason, updated_by, updated_at)`, key `(assessment_id, member_id)`: a professor's override of any cell, quiz or manual. Either a `value` (on 20 for a quiz, in the column's points for a manual column) or `excused` (a CHECK: exactly one); `reason` is 1 to 500 characters.
- Both name their column and their member of the same class and org (composite keys to `assessments` and `class_members`). A column's cells go with it (`ON DELETE CASCADE`); a member's are a record, as attempts are (a member with cells is not deleted).
- `kourassa_app` has `SELECT, INSERT, DELETE`, and `UPDATE` of `value, updated_by, updated_at` (grades) and `value, excused, reason, updated_by, updated_at` (overrides): a cell never moves to another column, member, class or org.
- Quiz cells are not stored: they are derived from `attempts`. Nothing of the gradebook is stored either: it is computed on each read.

## Rules (`Compute`)
- **Columns:** the class's published quizzes (state not `draft`) and its manual columns (kind `manual`, whatever their state). Ordered by their category's position, then their creation; those without a category last.
- **Students:** the class's active members, by name whatever the case. A pending or removed member is not listed, and their cells count in nothing.
- **Every cell is on 20.**
  - Quiz: the student's result as their results endpoint gives it (`docs/specs/attempts.md`): each scored attempt `score / total × 20` (`On20`; the total is the attempt's own), combined by the quiz's policy over the scored attempts, rounded by the quiz's `score_rounding` (`QuizScore`, shared with `internal/attempts`).
  - Manual: `grades.value / max_points × 20` (a column over 0 points gives 0).
  - Override: its value replaces the cell: on 20 for a quiz, in the column's points for a manual column. `excused` leaves the cell out.
- **Status:**
  - `graded`: the cell has a value.
  - `excused`: left out by the professor.
  - `pending`: nothing yet and not due: left out.
  - `missing`: nothing, and the column is over for that student: it counts as 0.
  - A quiz cell without a scored attempt is `pending` until `closes_at` plus the student's extension (a close by hand moves `closes_at` to that instant), and as long as an attempt of theirs is in progress or submitted and not scored yet; then `missing`. With a scored attempt it is `graded` even while a later attempt runs.
  - A manual cell without a grade is `pending` while the column's `closes_at` is empty or to come, `missing` from it on (M3-T14 lets the professor set that date). Extensions are a quiz's matter.
- **Category average** (per student): the plain mean of the student's counted cells (`graded` and `missing`) of the category, on 20; none without a counted cell.
- **Final** (per student): the sum of share × category average over the categories where that student has a counted cell, the shares from `Shares` normalized over those categories (a category empty for that student never pulls the grade down). Columns without a category are shown and do not count. `final` is the exact value, `final_rounded` the class's `final_rounding` of it (`RoundFinal`, once, from the exact value), `passed` whether the rounded final reaches the pass mark (`Config.Passed`). All three are null without a counted cell.
- **Column numbers:** `graded` counts the listed students' graded cells and `mean` is their mean on 20 (null without any); missing, excused and pending cells are out. Hiding stats under 5 grades is M3-T17's.
- **Rattrapage** (M3-T15): a manual column may be the rattrapage of another column (`assessments.replaces_assessment_id`, migration `00057_rattrapage.sql`): a manual column or a closed quiz, not itself a rattrapage, one rattrapage at most per column. It has no category and no date, and its link never changes.
  - Every student can have a rattrapage grade. A rattrapage cell is `graded` or `pending`, never `missing`: without a grade the student did not sit it.
  - Where a student's rattrapage cell is `graded`, the replaced column counts for `Config.Rattrapage(exam, rattrapage)`, both on 20, by the class's `rattrapage_rule`: `best_of_two` the better of the two; `replace_exam` the rattrapage, even lower; `capped_at_pass` the better of the exam and of the rattrapage counted up to the pass mark. The exam's value is its counted one (its grade, 0 when missing); with nothing counted there (pending or excused) the rattrapage stands alone, still capped by `capped_at_pass`.
  - The replaced column's cell keeps its own `status` and `value` and carries `counts`, what it counts for; the category average and the final take `counts`. Without a rattrapage grade (or with the rattrapage excused) there is no `counts` and nothing changes.
  - The rattrapage column itself counts in nothing. It is listed right after the column it replaces, with that column's `category_id` and its own `replaces_id`. Each column's `graded` and `mean` are of its own grades.
  - A rattrapage whose column is not listed (a quiz back in draft cannot happen once closed; kept for safety) is an ordinary column without a category.
- **Precision:** the computation is exact (float64); the numbers sent are cleaned at the millionth (`Decimals`). 

## API
`GET /app/classes/{id}/gradebook` (Professor, the class's owner; another professor's class `404`; the admin and students `403`; an impersonation reads). `Cache-Control: no-store`.

```
{rules: {scale, pass_mark, rattrapage_rule, final_rounding, grade_release},
 categories: [{id, name, weight, position}],
 columns: [{id, kind, title, category_id, replaces_id, max_points, state, closes_at, graded, mean}],
 students: [{member_id, name, cells: [...], averages: [...], final, final_rounded, passed}],
 server_time}
```
- A student also carries `group_ids`, their groups of the class (the grid's filter; never null).
- `cells` are **positional**: cell *i* is column *i* of `columns`. `averages` are positional by `categories` (null: no counted cell).
- A cell: `{status, value}` plus, when they apply, `points`, `overridden`, `raw`, `reason`, `counts` (rattrapage, above).
  - `value`: what the cell counts for, on 20: its grade, 0 when missing, null when pending or excused.
  - `points` (manual cells): the entry in the column's points, the grade or the override's value.
  - `overridden: true` with the override's `reason`, and `raw`: what the cell would be without it, on 20 (absent: it would be pending).
- A column's `state` at `server_time`: a quiz is `scheduled`, `open` or `closed`; a manual column is `open` until its `closes_at`, then `closed`.
- No question, answer or key: scores only.

## Writes (M3-T14; Professor, the class's owner)
| Route | Behaviour |
|---|---|
| `POST /app/classes/{id}/gradebook/columns` `{title, category_id, max_points, closes_at}` | `201`, the whole gradebook with the new manual column. Title 1 to 200 characters; points more than 0, at most 1000, two decimals; `category_id` null or one of the class's; `closes_at` null or an instant (from it on, the column's empty cells count as 0). 100 manual columns at most per class. |
| `PUT /app/classes/{id}/gradebook/columns/{aid}` (same body) | `200`, the gradebook. A manual column only (a quiz has its builder: `404`). Its points cannot go under an entry an active student holds (`409 grades_above_max`; a removed member's entry is not listed and does not hold it). An unchanged save writes nothing. |
| `DELETE /app/classes/{id}/gradebook/columns/{aid}` | `200`, the gradebook. A manual column only; its grades and overrides go with it. |
| `PUT …/columns/{aid}/grades/{mid}` `{value}` | A manual cell, in the column's points: 0 to `max_points`, two decimals at most; `null` empties it. A quiz's cell is `404`. The stored value again writes nothing. |
| `PUT …/columns/{aid}/overrides/{mid}` `{value, excused, reason}` | Any cell, a published quiz's or a manual column's: either `value` (0 to 20 for a quiz, 0 to the column's points for a manual column, two decimals) or `excused: true`; `reason` 1 to 500 characters, required. The same again writes nothing. |
| `DELETE …/columns/{aid}/overrides/{mid}` | The cell back to what it is by itself. |

- **Rattrapage column** (M3-T15): `POST …/columns` with `replaces_id`, the column it is the rattrapage of: a manual column or a closed quiz of the class's gradebook that is not a rattrapage (`400 invalid_replaces`) and has none yet (`409 rattrapage_exists`); `category_id` and `closes_at` must be null (`400 invalid_rattrapage`), at creation and on every update. `PUT` does not read `replaces_id` (and the app role has no UPDATE on the column). A column that has a rattrapage is not deleted before it (`409 has_rattrapage`). Its cells are written and overridden as any manual column's.
- Cell routes answer `{student, column, column_ids}`: the student's line and the column's numbers, computed from the class as it stands after the write (the same eight reads), and the columns the line's cells are positional by. The web cancels a read in flight and replaces both in its copy; when its copy lists other columns (changed elsewhere) it places nothing and reads the gradebook again.
- `{mid}` is an active member of the class (`404` otherwise: pending, removed, another class's).
- A manual column is an `assessments` row of kind `manual`: no window, no questions, stored state `draft` (no migration). Quiz routes and the students' routes read kind `quiz` only, and only a quiz fixes the class's course link (`ClassHasAssessments`).
- Errors: `400 invalid_title`, `invalid_max_points`, `invalid_category`, `invalid_closes_at`, `invalid_value`, `invalid_reason`, `invalid_override`; `409 too_many`, `grades_above_max`, `class_read_only`; `404` another professor's class, an unknown column or member; the admin and students `403`; an impersonation reads and is refused writes.
- Every write takes the class's row lock (`classes.Locked`), then the column's.
- Audit (org-scoped, IDs and numbers only, never a grade or a reason): `gradebook.column_created` (assessment, max_points), `gradebook.column_updated` (assessment, the names of the changed fields), `gradebook.column_deleted`, `gradebook.grade_set`, `gradebook.grade_cleared`, `gradebook.override_set` (assessment, member, excused), `gradebook.override_removed`. The admin's audit page filters them ("Carnet de notes").
- For M3-T19: an override's `reason` is free text about a student; a student's deletion must clear it.

## Web (the class page's "Notes" tab, above the categories and the rules)
- The grid: one row per student, the columns grouped under their category with the category's average after them, the columns without a category apart ("Hors catégorie (ne compte pas)"), then the final (rounded; the exact value in its tooltip). Names and header stay in place; rows are virtualized (the visible ones, a few around, and the one holding the active cell). A group filter (client side, from `group_ids`).
- A manual cell shows the entry in the column's points (the header says `/40`), a quiz cell its grade on 20. A column's header carries the class's mean on 20; a manual column's title opens its form (title, category, points, the date from which missing grades count 0, delete).
- Keyboard: arrows, Home, End, Page Up and Down move (mirrored in Arabic); on a manual cell a digit starts the entry, Enter or F2 opens it with the stored grade, Enter saves and goes down (Shift+Enter up), Tab saves and goes to the next column, the up and down arrows save and move, Escape gives up, Backspace opens it empty (Enter then removes the grade). An entry that is not a grade stays open, marked. Leaving the entry otherwise saves a grade and drops what is not one.
- Grades are saved one at a time, in order; the typed value is shown, dimmed, until the answer. A refusal is a toast and the grid is read again.
- A quiz's cell is read-only: Enter (or a double click) opens its override. Shift+Enter, or "Dérogation…" under the grid, opens the override of any cell: replace the grade or excuse the student, with a required reason; an overridden cell can be given back to itself. An overridden manual cell is no longer typed in (Enter opens the override).
- Markers: an orange dot for an override (its reason in the tooltip and in the line under the grid, with what the grade would be without it); "abs." on a red ground for a missing grade (counts 0); red for a grade, an average or a final under the pass mark (a red dot before the final); "Disp." for an excusal.
- Rattrapage (M3-T15): the column form of a new column has "Rattrapage de" (the manual columns and closed quizzes without one); chosen, the category and the date go. The column sits after its exam, its header says "Ratt. /20". Where a rattrapage grade changes what the exam counts for, the exam's grade is crossed out next to the one that counts (written `15/20`, the entry being in the column's points), which also decides the red; the line under the grid says "Avec le rattrapage, compte …".
- An archived class shows the grid read-only. One cell of the grid is in the tab order (the first when the active one's column or student is gone). Rows stay in order in the DOM, the active one included, so a scroll never moves the node that holds the focus.

## Loading
- One transaction, eight queries whatever the numbers of students, columns and attempts: the class (ownership), its categories, its columns, its active students, the attempts aggregated per student and quiz (the scored ones' points and totals in order, and whether one is unfinished), the extensions, the grades, the overrides. With the transaction's own statements a read sends 11; the test's stated maximum is 12.
- Computed once per request; nothing is cached across requests.
- Bounds: 2,000 students, 500 columns (200 quizzes per class). 500 students × 60 columns with 40,000 attempts read in about 0.4 s locally (the engine alone: a few milliseconds; about 1.2 MB of JSON).

## Tests
- `internal/grading/gradebook_test.go` (the engine, table-driven): each policy and quiz rounding, a scored attempt while a later one runs, manual scaling, overrides on a quiz and on a manual column and what they replace, excused, pending or missing for a quiz (before, at and after the close, an extension running or over, an attempt in progress, closed by hand) and for a manual column (no date, to come, past), the category mean, the normalization for a student without a counted cell in a category, columns without a category, weights as coefficients, the final's rounding at each step and the pass mark at the boundary, no counted cell, a draft quiz, members who are not active, the orders, the columns' numbers, and 500 × 60 computed.
- `internal/grading/gradebook_write_test.go` (M3-T14): `TestManualColumns` (checks, create, the stored kind and state, an unchanged save, points under a grade, update, a quiz refused, delete with its cells, the cap, audit), `TestGradeEntry` (points and what the line and the column become, the same value, a zero, emptied, audit with IDs only, bad values, a quiz's cell, members who are not active), `TestOverrides` (a quiz on 20, a manual cell in its points, excused, removed, the audit entry, the checks, a draft quiz), `TestGradebookWriteAccess` (another professor, a student, the admin, an impersonation, nobody; an archived class; another class's column and member), `TestGradebookGroups`.
- `web/src/pages/Gradebook.test.tsx`: 40 grades typed with the keyboard only and saved in order through the virtualized rows; an entry that is not a grade; Tab, Escape, the same value, an emptied cell; a refusal; a quiz cell's override, its marker, the excusal and the removal; a manual cell's override; missing and below-pass markers; the group filter; a column added, changed and deleted; an archived class. `e2e/tests/gradebook.spec.ts`: two students, a manual column, two grades with the keyboard, a quiz cell overridden, its marker, kept after a reload, its entry in the audit log.
- `internal/grading/rattrapage_test.go` (M3-T15): `TestRattrapageRule` (the three rules, with and without an exam value, the class's own pass mark), `TestGradebookRattrapage` (table-driven, each case under the three rules: no rattrapage grade, better, lower, under the pass mark, an exam above it, another scale, a missing exam, no exam grade, excused from either, overrides on both, a quiz's rattrapage), `TestGradebookRattrapageShape` (alone, own scales, the columns' own numbers, no category, orphans), `TestRattrapageColumns` (the routes' checks, once per column, the finals under each rule read through the API, the fixed link, the exam not deleted first, the database's checks).
- `internal/grading/gradebook_api_test.go` (the database): `TestGradebookRoute` (the values against rows written directly, the clock, access: another professor, a colleague of the same org, a student, the admin, an impersonation; nothing of the questions; the same number of statements for an empty class, a small one and a larger one, 12 at most), `TestGradeTables` (org RLS on both tables, the app role's grants, the database's own checks), `TestGradebookLargeClass` (500 × 60 in the same statements).
