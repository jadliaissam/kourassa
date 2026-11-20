# Engagement points (M11-T01a)

Code: `backend/internal/engagement` (`engagement.go`: the catalogue, the rules, `Count`, `Score`, `Compute`; `api.go`: the routes and the loader), migration `00116_class_engagement.sql`, queries `internal/db/queries/engagement.sql`. Screens come with M11-T01b; badges and the leaderboard with M11-T02 (the `leaderboard` switch is stored here already). Plan: `docs/plans/M11.md`, decisions 1–4 and 9.

## Principles
- **Off by default, per class.** A class without a row (or with `enabled` false) shows its students nothing: no points, no badges, no leaderboard.
- **Never in grades.** Points are not in the gradebook, its export, or any pass/fail rule; nothing in `internal/grading` reads them.
- **Derived, never stored.** Every read counts the class's records in one SQL statement (`EngagementCounts`) and applies the class's current rules. A correction, an excuse, a deleted mark or a changed rule shows at once, and the rules apply to the whole history of the class, also when changed later.

## Data
`class_engagement(class_id PK, org_id, enabled false, leaderboard false, rules jsonb, updated_by, updated_at)`, one row per class, created by the first save that changes something. Composite FK `(class_id, org_id)` to `classes` with `ON DELETE CASCADE` (the class's purge takes it). `rules` is a JSON object (CHECK); `updated_by` is the saving professor's account id without an FK (the audit log has the rest; `notStudent` in the account-reference coverage tests). Org RLS, plus two **restrictive** policies (INSERT, UPDATE) that admit only the class's owner (`classes.owner_id = app_account_id()`), so another professor of the org or a student is refused by the database too. `kourassa_app`: `SELECT, INSERT`, `UPDATE (enabled, leaderboard, rules, updated_by, updated_at)`, no `DELETE` (off is a switch). No SECURITY DEFINER function: every read runs in the caller's scope (the professor reads their class's rows; the student's own `item_progress` passes its restrictive policy, the other tables are org-scoped and the query filters to the student's own membership).

## Rules
The catalogue, in screen order, each worth an integer 0–100 (0 = not counted):

| Event | Preset | Counts |
|---|---|---|
| `attendance_present` | 2 | each attendance record `present` |
| `attendance_late` | 1 | each record `late` |
| `quiz_submitted` | 3 | each quiz (not a draft) with at least one attempt past `in_progress` (`submitted`, `grading` or `scored`): once per quiz, however many attempts |
| `quiz_pass` | 2 | each quiz whose grades are **published** (`grades_published_at` set) and where at least one **scored** attempt reaches the class's pass mark on 20: `score × 20 ≥ pass_mark × total`, total = the attempt's own questions' points; exactly at the pass mark passes; a total of 0 never passes. Once per quiz |
| `lab_on_time` | 3 | each lab whose **first save** (any exercise) is at or before its deadline: the earlier of its due date (`closes_at`) and its close (`closed_at`); no due date and not closed: on time; the member's reopen (`lab_extensions.until`) moves the deadline when later. Once per lab |
| `assignment_on_time` | 3 | each assignment whose submission was first saved at or before its due date (`closes_at`), or the member's extension (`assignment_extensions.until`) when later |
| `material_done` | 1 | each item the member marked done in the class (`item_progress`) |
| `participation_plus` | 1 | each +1 mark |
| `participation_minus` | 0 | each −1 mark **takes** this many points away |

A member's **total** is the sum over the events, never below 0. Only **active** members count: a pending, rejected or removed member has no points and none of their records counts. An absent or excused record counts nothing.

**Validation** (`ParseRules`, `PUT … {rules}`): a JSON object with **every** event of the catalogue and nothing else, each a JSON integer from 0 to 100 (no fraction, `1.0`, exponent, string, boolean or null): else `400 invalid_rules`. A stored row is read leniently (`StoredRules`: anything missing or odd is 0), so an old row never breaks a read. No row: the preset.

## API
| Route | Access | Behaviour |
|---|---|---|
| `GET /app/classes/{id}/engagement` | Professor, the class's owner | `{engagement: {enabled, leaderboard, rules, updated_at}, preset, kinds}`; no row: off, no leaderboard, the preset, `updated_at` null. Another professor's or org's class `404`. |
| `PUT /app/classes/{id}/engagement` `{enabled?, leaderboard?, rules?}` | Professor, owner | Same body back. Each field optional (an absent one is kept), one required (`400 invalid_settings`); `null` or a non-boolean switch `400 invalid_settings`; `rules` replace the whole set (`400 invalid_rules`); an unknown field `400 bad_request`. A save that changes nothing writes nothing (no row, no audit, no event). A change: the row is written, audited `engagement.updated` with the changed values only (`{enabled}`, `{leaderboard}`, `{rules: {event: new points}}`), and `engagement.changed` (no payload) goes out on `class:{id}` after the commit. Read-only class or org (archived, owner disabled): `409 class_read_only`; impersonation: `403 read_only_impersonation`. |
| `GET /app/classes/{id}/engagement/points` | Professor, owner | `{enabled, rules, members: [{member_id, total, breakdown: [{kind, count, each, points}]}]}`: every active member (by member id, at most 2000), each event's line in catalogue order (`points` negative for `participation_minus`). Answers whether the class has points on or off, so the professor can preview the rules before enabling. |
| `GET /app/me/classes/{id}/engagement` | Student | `{engagement: {enabled: false}}` when the class has points off (nothing else); on: `{engagement: {enabled: true, total, breakdown}}` with the student's **own** numbers only, the lines of the events worth more than 0 (an event at 0 is left out, so a −1 mark never shows under the default rules). `404` when the caller is not an active member of the class (pending, removed, another class or org). No member id and no classmate's number in the response. |

The platform admin is refused (`403`, Academic routes); an impersonation reads as the impersonated account sees it. `Cache-Control: no-store` on every read.

**Participation and students.** `docs/specs/participation.md` keeps marks out of every student route. Points are the one exception, by the professor's choice: a student sees the points their marks earn (count and points) only for an event the professor values above 0. The settings card (M11-T01b) says so.

## Realtime
`engagement.changed` on `class:{id}` (stored, no payload) after a save that changed something; the class's screens refetch the settings and points. Points are derived, so no event is sent when a record changes: the screens that change records already refetch on their own events.

## Decisions (delegated, 2026-11-20; the safest reasonable option)
1. **Once per record**: a quiz counts once for `quiz_submitted` and once for `quiz_pass` however many attempts; a lab once however many exercises; an assignment, an item, a session's record, a mark once each.
2. **`quiz_pass` waits for the publication** of the quiz's grades: before it, the points would tell the student a result the professor has not released (`docs/specs/gradebook.md`, Publishing). Any scored attempt at the pass mark counts (not the quiz's policy score), as the plan words it; overrides and the rattrapage are gradebook matters and not read.
3. **On time = the first save.** A lab or assignment counts when its first save is at or before the deadline (inclusive), the member's own reopen or extension moving it when later (never earlier). Saves after the deadline are refused by the API anyway, so the rule is defensive; a lab with neither a due date nor a close is on time.
4. **Materials**: every item marked done in the class counts, released or not now (the student's scope cannot read the professor's course rows; an item the professor deletes takes its progress with it).
5. **Rules are complete on save** (every event, so a client bug cannot zero an event silently); a stored row is read leniently.
6. **The leaderboard switch is stored now** but only M11-T02 reads it; it has no effect while `enabled` is false.
7. **The professor's points route answers when off** (a preview of the rules on the class's real records); the student's never does.
8. **No change, no write**: the first effective save creates the row; until then the class follows the preset in code.

## Cost
One statement per read (`EngagementCounts`: CTEs per source joined to the active members, the student's call filtered to one member). Measured by `TestPointsQueryTime300` (local dev Postgres, Apple Silicon, 2026-11-20): a class of **300 active members** with 30 sessions (9000 records), 10 quizzes (3000 scored attempts, 30 000 questions), 6 labs of 3 exercises (5400 saves), 6 assignments (1800 submissions), 40 items (12 000 done) and 1500 marks: **median 28–31 ms** (min 25 ms, max 45 ms over 7 runs, including the transaction and the class read). Within budget: no cache (the plan's 30 s cache is not needed). The test fails over 2 s. The figure is for a database holding only this class (runs vary, 49 ms median under parallel load); `attendance_records` has no class index, so the read reaches the records through the members: re-measure with EXPLAIN on a large table if a screen polls the professor's points (follow-up).

## Tests
`internal/engagement/engagement_test.go`: `TestParseRules` (the preset, bounds 0 and 100, 101, negative, fraction, `1.0`, exponent, string, null, boolean, unknown key, missing key, array, null body), `TestStoredRules`, `TestCompute` (present/late/absent/excused; quiz submitted once per quiz, in progress not; pass exactly at the pass mark and just under; once per quiz; unpublished; total 0; lab at the deadline, once per lab by its first save, late, a reopen moving the deadline and one that does not shorten it, no deadline; assignment on time, late, extended; materials once per item; ±1 marks; a removed or pending member's records count for nobody), `TestScore` (the preset, a −1 mark, the floor at 0, a rule at 0).
`internal/engagement/api_test.go` (against the database): `TestSQLEqualsCompute` (a seeded class with every event and its edges, pass mark 12: the SQL's counts equal `Count` for every member and the stated expectations; the professor's route equals `Compute`; each student reads her own total; the removed and pending member `404`), `TestCorrectionChangesTotal` (absent corrected to present, an excuse, an undone mark, a rule set to 0; a line worth 0 not shown to the student), `TestSettings` (defaults, validation, no-op save writes nothing, audit with the changed values only, one `engagement.changed`, impersonation, archived class `409`), `TestOffClassShowsStudentsNothing`, `TestIsolation` (`authztest.RunIDOR`: another org's professor, another professor of the org, the class's student on the professor's routes, the admin, a student of the org outside the class, of another class, of another org, a professor on the student's route; a student's read holds no member id and no classmate's total; `CheckRegistry` on the four routes), `TestDatabaseRefusesOthersWrites` (the restrictive policies: another professor and a student cannot insert or update; no DELETE grant), `TestPointsQueryTime300`.
`internal/db/rls_test.go`: `class_engagement` in the cross-tenant harness. `internal/attendance/purge_test.go`: the class's purge removes the row. `internal/server/server_test.go`: the four routes' access classes.
