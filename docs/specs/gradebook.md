# Gradebook engine (M3-T13)

Code: `backend/internal/grading` (`gradebook.go`: the pure engine, `Compute`; `gradebook_api.go`: the loading and the route), migration `00056_grades.sql`, queries `internal/db/queries/grading.sql` (`Gradebook*`). The grid, the manual columns and the routes that write grades and overrides come with M3-T14; rattrapage with M3-T15; publishing with M3-T16; the student's Grades tab with M3-T17. The class's rules and categories: `docs/specs/grading.md`.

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
- **Precision:** the computation is exact (float64); the numbers sent are cleaned at the millionth (`Decimals`). Rattrapage fields are not read here (M3-T15).

## API
`GET /app/classes/{id}/gradebook` (Professor, the class's owner; another professor's class `404`; the admin and students `403`; an impersonation reads). `Cache-Control: no-store`.

```
{rules: {scale, pass_mark, rattrapage_rule, final_rounding, grade_release},
 categories: [{id, name, weight, position}],
 columns: [{id, kind, title, category_id, max_points, state, closes_at, graded, mean}],
 students: [{member_id, name, cells: [...], averages: [...], final, final_rounded, passed}],
 server_time}
```
- `cells` are **positional**: cell *i* is column *i* of `columns`. `averages` are positional by `categories` (null: no counted cell).
- A cell: `{status, value}` plus, when they apply, `points`, `overridden`, `raw`, `reason`.
  - `value`: what the cell counts for, on 20: its grade, 0 when missing, null when pending or excused.
  - `points` (manual cells): the entry in the column's points, the grade or the override's value.
  - `overridden: true` with the override's `reason`, and `raw`: what the cell would be without it, on 20 (absent: it would be pending).
- A column's `state` at `server_time`: a quiz is `scheduled`, `open` or `closed`; a manual column is `open` until its `closes_at`, then `closed`.
- No question, answer or key: scores only.

## Loading
- One transaction, eight queries whatever the numbers of students, columns and attempts: the class (ownership), its categories, its columns, its active students, the attempts aggregated per student and quiz (the scored ones' points and totals in order, and whether one is unfinished), the extensions, the grades, the overrides. With the transaction's own statements a read sends 11; the test's stated maximum is 12.
- Computed once per request; nothing is cached across requests.
- Bounds: 2,000 students, 500 columns (200 quizzes per class). 500 students × 60 columns with 40,000 attempts read in about 0.4 s locally (the engine alone: a few milliseconds; about 1.2 MB of JSON).

## Tests
- `internal/grading/gradebook_test.go` (the engine, table-driven): each policy and quiz rounding, a scored attempt while a later one runs, manual scaling, overrides on a quiz and on a manual column and what they replace, excused, pending or missing for a quiz (before, at and after the close, an extension running or over, an attempt in progress, closed by hand) and for a manual column (no date, to come, past), the category mean, the normalization for a student without a counted cell in a category, columns without a category, weights as coefficients, the final's rounding at each step and the pass mark at the boundary, no counted cell, a draft quiz, members who are not active, the orders, the columns' numbers, and 500 × 60 computed.
- `internal/grading/gradebook_api_test.go` (the database): `TestGradebookRoute` (the values against rows written directly, the clock, access: another professor, a colleague of the same org, a student, the admin, an impersonation; nothing of the questions; the same number of statements for an empty class, a small one and a larger one, 12 at most), `TestGradeTables` (org RLS on both tables, the app role's grants, the database's own checks), `TestGradebookLargeClass` (500 × 60 in the same statements).
