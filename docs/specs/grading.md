# Grading rules and grade categories (M3-T04)

Code: `backend/internal/grading` (`rules.go`: the pure rules; `grading.go`: routes), migration `00047_grade_categories.sql`, queries `internal/db/queries/grading.sql`; web `web/src/workspace/grading-api.ts`, `web/src/pages/ClassGrades.tsx`.

## Data
- `grade_categories(id, org_id, class_id, name, weight, position, drop_lowest, created_at, updated_at)`: the groups of a class's assessments (contrôle continu, TP, examen…). Org-scoped like the class (org RLS). `kourassa_app` has `SELECT, INSERT, DELETE` and `UPDATE (name, weight, position, drop_lowest, updated_at)`: no org or class change.
  - `name`: 1–60 characters on one line, once per class whatever the case (`409 name_taken`).
  - `weight`: `numeric(6,2)`, more than 0, at most 1000, two decimals at most. At most 12 categories per class (`409 too_many`).
  - `drop_lowest` (M10-T05, migration `00107_grade_category_drop_lowest.sql`): `integer NOT NULL DEFAULT 0 CHECK (>= 0)`; how many of a student's lowest counted cells the category's average leaves out (the gradebook's rule: `docs/specs/gradebook.md`). Off at 0. On save the server keeps it at most the number of the category's columns (assessments with this `category_id`, drafts included; a rattrapage has none) less one: `400 invalid_drop_lowest` otherwise, so a new category (no column) takes 0 only; `drop_lowest` absent in the body is 0 on create and keeps the stored value on update. On update the bound is checked only when the value differs from the stored one, so a stale value (columns removed since) never blocks a rename or a reweigh; the web sends the value it shows. Columns removed or moved out later are not chased: `Compute` caps it per student so that one cell at least always counts.
- The class's rules stay on the class (00015): `classes.grade_release` (`manual` | `auto`) and `classes.grading_config` jsonb `{scale, pass_mark, rattrapage_rule, final_rounding}`.
  - `scale` is 20 and is not editable.
  - `pass_mark`: more than 0, at most 20, two decimals at most; 10 by default.
  - `rattrapage_rule`: `best_of_two` (default), `replace_exam`, `capped_at_pass`, `average_of_two` (UX11-T01s, "Moyenne des deux": the mean of the exam and the rattrapage) (`Config.Rattrapage`; applied by the gradebook, `docs/specs/gradebook.md`).
  - `grade_release` `auto` publishes a class's closed quizzes and, since UX11-T01s, its fully graded manual columns (`docs/specs/gradebook.md`, Publishing); switching it arms or disarms them.
  - `final_rounding`: `0` (two decimals, the default; owner, Round 103), `0.25`, `0.5` or `1`. Migration 00051 moved classes still on the old untouched default (0.25) to two decimals.
  - A stored config with a field missing or out of the rules reads as that field's default (`ParseConfig`).

## Rules (`rules.go`)
- **Weights are relative** (`Shares`): a category's share of the final grade is its weight over the sum of the weights of the categories that count. 40 / 60, 2 / 3 or coefficients 1 / 2 / 1 all work; the weights need not sum to 100. A weight is always positive: a category that counts for nothing is not a category.
- **Normalized over counted items:** the gradebook (M3-T13) passes which categories have a counted assessment; one without any is left out, and the others' shares still sum to 1, so an empty category never pulls a grade down. The shares the API returns suppose every category counts.
- **Rounding** (`RoundFinal`): to the nearest multiple of the step, a half going up (9.875 at 0.25 is 10); step 0 is two decimals (9.875 is 9.88). Grades are stored exact; the final grade goes through the class's rounding, a quiz's score through the quiz's `score_rounding` (M3-T09). The value is cleaned at the millionth first, so a mean a hair under a half rounds as the half.
- **Pass** (`Config.Passed`): the rounded final grade reaches the pass mark.
- **The gradebook** (M3-T13) computes the cells, the category averages and the final with these rules: `docs/specs/gradebook.md`.

## API (Professor, the class's owner)
Every route answers `{rules: {scale, pass_mark, rattrapage_rule, final_rounding, grade_release}, categories: [{id, name, weight, share, position, drop_lowest, updated_at}]}`.

| Route | Behaviour |
|---|---|
| `GET /app/classes/{id}/grading` | The rules and the categories in order. |
| `PUT /app/classes/{id}/grading` `{pass_mark, rattrapage_rule, final_rounding, grade_release}` | Saves the rules; an unchanged save writes nothing. |
| `POST /app/classes/{id}/grade-categories` `{name, weight, drop_lowest?}` | `201`, the new one last. |
| `PUT /app/classes/{id}/grade-categories/{cid}` `{name, weight, drop_lowest?}` | Renames, reweighs, sets the dropped cells (`drop_lowest` absent is 0). |
| `PUT /app/classes/{id}/grade-categories/order` `{ids}` | The class's categories in that order; `ids` must be exactly them (`400 invalid_order`). |
| `DELETE /app/classes/{id}/grade-categories/{cid}` | `200`; the ones after move up. From M3-T05, a category holding assessments is refused. |

Errors: `400 invalid_pass_mark`, `invalid_rattrapage_rule`, `invalid_rounding`, `invalid_grade_release`, `invalid_name`, `invalid_weight`, `invalid_drop_lowest`, `invalid_order`; `409 name_taken`, `too_many`, `class_read_only` (archived class or org, deactivated owner); another professor's class `404`; the admin and students `403`; an impersonation reads and is refused writes.

Audit (org-scoped, IDs and numbers only): `class.grading_updated` (the names of the changed fields), `class.grade_category_created` / `_updated` (category, weight; an update adds `drop_lowest`), `class.grade_categories_reordered`, `class.grade_category_deleted`.

Writes take the class's row lock (`classes.Locked`).

## Web
- The class page's "Notes" tab: "Catégories de notes" (each with its share in percent and its weight; add, edit in place (name, weight and "Notes écartées": a whole number, empty is 0; the line says "notes écartées : N" when above 0), move up and down, delete after a confirmation; the total of the weights) and "Règles de notation" (pass mark, rounding, rattrapage rule with what it does, release mode with what it means).
- Numbers are typed with a decimal comma or point (`numberOf`).
- The release mode is also in the class's settings (Aperçu): each save refreshes the other.
- An archived class shows both read-only. Known gap (as on the Materials tab): an archived org is not known to the page, so its forms stay enabled and each save is refused with `class_read_only` (the server is the guard).
- A rules form being edited keeps what was typed when the stored rules change elsewhere; an untouched one follows them.
- The gradebook grid is the first block of this tab (M3-T14, `docs/specs/gradebook.md`); a change of a category or of the rules reads it again.

## Tests
- `internal/grading/rules_test.go`: shares (percentages, coefficients, a category left out, none counted), valid weights, rounding at each step with halves, pass, config parsing with defaults.
- `internal/grading/grading_test.go`: the rules' defaults, checks, save and audit; categories (create, shares, name once, update, order, delete, cap); access (404 another professor, 403 student and admin, read-only impersonation); org RLS on the table; the database's own checks; an archived class.
- `internal/grading/drop_lowest_test.go` (M10-T05: the API's checks against the category's columns, the read back, the audit); `web/src/pages/ClassGrades.test.tsx`; `e2e/tests/classes.spec.ts` (two categories at 40 / 60, the rules saved and read back).
