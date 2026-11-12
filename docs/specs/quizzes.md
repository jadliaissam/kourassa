# Quiz builder (M3-T05)

Code: `backend/internal/quizzes`, migration `00048_assessments.sql`, queries `internal/db/queries/quizzes.sql`; web `web/src/workspace/quizzes-api.ts`, `web/src/pages/ClassQuizzes.tsx` (the class's Quizzes tab), `web/src/pages/QuizPage.tsx` (the builder).

## Data (org RLS, the class's org)
- `assessments(id, org_id, class_id, category_id, kind, title, max_points, opens_at, closes_at, time_limit_s, max_attempts, scoring_policy, navigation, shuffle_questions, shuffle_choices, score_rounding, state, published_at, …)`: `kind` is `quiz` here (`manual` columns come with M3-T14). Defaults: 1 attempt, best, free navigation, both shuffles on, no time limit, no category, score rounded to two decimals (`score_rounding` 0; 0.25, 0.5 or 1 are the professor's choice, as in `docs/specs/grading.md`).
  - `category_id`: one of the class's grade categories (composite FK); a category a quiz uses cannot be deleted (`409 category_in_use`).
  - `max_points` is the sum of the questions' points, kept with them.
  - The database keeps a published quiz's window (`state <> 'draft'` needs both dates; `closes_at > opens_at`). No org, class or kind change.
- `assessment_items(assessment_id, org_id, class_id, question_id, points, position)`: the quiz's questions in order. The question is the professor's (owner RLS); the API takes only questions of the class's course. A question a quiz uses cannot leave the bank (`409 question_in_use`, the foreign key refuses whatever the scope sees).
- `assessment_extensions(assessment_id, org_id, class_id, member_id, extension_s, updated_by, updated_at)`: extra time for one member (ROADMAP issue 9): it extends the deadline and the latest start (M3-T06).
- Bounds: 200 quizzes per class, 100 questions per quiz, points per question more than 0 and at most 100 (two decimals), 1–10 attempts, time limit 1–480 minutes or none, extension 1–480 minutes.

## States
`state` stores what the professor did: `draft`, `scheduled` (published), `closed` (closed by hand); `open` is for the sweeper (M3-T10). The state that counts is derived (`quizzes.Effective`): a published quiz is **scheduled** before `opens_at`, **open** until `closes_at`, **closed** after. Every answer gives that state.

| From | Action | Rule |
|---|---|---|
| draft | publish | at least one question (`409 no_questions`, the task's acceptance check); both dates, closing after opening and in the future (`400 invalid_window`). It is scheduled, or open at once if its window has begun. |
| scheduled | unpublish | back to draft. |
| open | close | closes now (`closes_at` = now, with its seconds; the form gives dates to the minute, and a date in the stored date's minute is that date). |

What may change by state (`409 quiz_locked` otherwise):
- **draft, scheduled:** everything; questions too (a scheduled quiz keeps at least one, and a valid future window). Deletable.
- **open:** the title, the category and the closing date (still in the future); the attempts in progress follow a moved close (`docs/specs/attempts.md`). The questions, the opening, the time limit, attempts, scoring, navigation, shuffles and the score's rounding are what attempts rest on: locked. Not deletable.
- **closed:** the title and the category.
Editing the bank after a quiz opens never changes started attempts: M3-T06 snapshots the questions into each attempt. M3-T06 must take the quiz's row lock before its snapshot, so a change just before the opening cannot slip in, and refuse an extension of a member no longer active.

The class's course is fixed once the class has a quiz (ROADMAP issue 18): `PUT /app/classes/{id}` answers `409 course_locked`.

## API (Professor, the class's owner; every answer `{quiz}` but the list and the delete)
| Route | Behaviour |
|---|---|
| `GET /app/classes/{id}/quizzes` | `{quizzes: [{id, title, state, category_id, opens_at, closes_at, time_limit_minutes, max_attempts, questions, max_points, updated_at}]}`, newest first. |
| `POST /app/classes/{id}/quizzes` `{title}` | `201`, a draft. |
| `GET /app/classes/{id}/quizzes/{qid}` | The quiz with `items: [{question_id, kind, excerpt, tags, points}]` (no choices, no key) and `extensions: [{member_id, name, minutes}]`. |
| `PUT /app/classes/{id}/quizzes/{qid}` `{title, category_id, opens_at, closes_at, time_limit_minutes, max_attempts, scoring_policy, navigation, shuffle_questions, shuffle_choices, score_rounding}` | The window is the org's wall clock (`YYYY-MM-DDTHH:MM`; `""` not set). An unchanged save writes nothing. |
| `PUT …/{qid}/items` `{items: [{question_id, points}]}` | The questions in that order. |
| `POST …/{qid}/publish`, `/unpublish`, `/close` | See States. |
| `PUT …/{qid}/extensions/{memberId}` `{minutes}` | An active member of the class; `0` removes it. Until the quiz is closed; then only a longer one, for a student whose attempt still runs (M3-T11). |
| `DELETE …/{qid}` | `204`, a draft or a scheduled quiz. |

Errors: `400 invalid_title`, `invalid_window`, `invalid_time_limit`, `invalid_attempts`, `invalid_scoring_policy`, `invalid_navigation`, `invalid_rounding`, `invalid_category`, `invalid_items`, `invalid_points`, `too_many_items`, `invalid_extension`; `409 too_many`, `no_questions`, `quiz_locked`, `already_published`, `not_open`, `class_read_only`; another professor's class `404`; students and the admin `403`; an impersonation reads only.

Audit (org-scoped, IDs and numbers only): `quiz.created`, `quiz.updated` (changed: title, category, window, rules), `quiz.items_set` (count), `quiz.publish`, `quiz.unpublish`, `quiz.close`, `quiz.extension_set` (member, minutes), `quiz.deleted`.

Writes take the class's row lock, then the quiz's.

## Open-quiz badges (M3-T10)
Code: `internal/quizzes/windows.go`, migration `00055_quiz_window_events.sql`; web `web/src/pages/HomePage.tsx`.
- **Events** on `class:{id}` (stored; `{quiz}`, IDs only): `quiz.opened` when the window opens, `quiz.closed` when it closes. `assessments.window_announced` (`none`, `opened`, `closed`) is the last one announced, so each is sent once; it is written only while the news is true as the row stands (`opened`: published and within its window; `closed`: closed by hand or past its close), so a sweeper run that listed a quiz before a reschedule or a return to draft writes nothing. Migration 00055 marked the quizzes published before it as announced as they stood (no burst of old news at the first run).
  - A publish of a quiz already open announces `quiz.opened`, a close by hand `quiz.closed`, in their transaction; a return to draft resets to `none`.
  - The sweeper task `quizzes.announce_windows` (every 5 s) announces what the clock brings, through `app_due_quiz_windows` (a definer returning ids, orgs, classes and the news only), each in its org's scope. A quiz that opened and closed between two runs is announced closed only.
  - A close moved while the quiz is open announces `quiz.opened` again (its end changed).
- **Class list:** `GET /app/me/classes` adds `open_quizzes: [{id, closes_at}]` per class: the published quizzes open now for the student (closed by hand included while their extension runs), each closing at its close plus the student's extension, by closing; empty for a pending request.
- **Class page:** a quiz closed by hand stays listed while the student's extension runs (they may still start it), like the badge.
- **Web:** each active class card keeps a row for the badge, "Quiz ouvert · jusqu’à 18:00" (or "2 quiz ouverts · le premier jusqu’à …"; a close on another day shows the date), so a badge that comes never moves the page; classes with an open quiz come first. `quiz.opened` and `quiz.closed` read the classes again; the list is also read again when the first open quiz closes for the student (their extension ends when the class's events do not say so), the timer set again after every read.

## Web
- The class's Quizzes tab: a new quiz by its title (it opens in the builder), the quizzes with their state, number of questions and window.
- The builder (`/workspace/$orgId/classes/$classId/quizzes/$quizId`): the state badge and its action (publish, back to draft, close now, delete); Settings (window as `datetime-local` in the org's zone, time limit, attempts, scoring once attempts > 1, navigation, shuffles, the score's rounding, category from the Grades tab); Questions (order, points with a decimal comma, remove; saved together) and the course's bank under them with its tag filter (a question already in the quiz is not offered); Extensions (an active student, minutes).
- Fields locked by the state are disabled; a note says what still may change. Publishing waits until the settings and the questions are saved. The extensions' picker reads every page of the class's members.

## Tests
- `internal/quizzes/quizzes_test.go`: the builder (questions of the course only, once, points; settings checks; the window in the org's zone outside Ramadan; publish without questions refused; scheduled, open, closed by the clock; what is locked when; close by hand; delete), publishing a past or a begun window, extensions (active members, 0 removes, not after close), access and org RLS on the three tables, the database's own checks, an archived class; `Effective`.
- `internal/courses`, `internal/grading`: a used question or category cannot be deleted (via the quizzes test).
- `web/src/pages/QuizBuilder.test.tsx`; `e2e/tests/classes.spec.ts` (a quiz from the bank, refused empty, published, the category it uses kept).
- `internal/quizzes/windows_test.go` (M3-T10): the events of a quiz opening and closing with the clock, once each; a publish of an open quiz; a close by hand not said again; a moved close; a return to draft; the announcement guard (a draft, before the opening, closed while open); the class list's open quizzes with an extension, closed by hand. Web `QuizBadges.test.tsx`; e2e `quiz-badges.spec.ts` (the badge appears live at a publish, the class comes first, it goes at a close by hand).
