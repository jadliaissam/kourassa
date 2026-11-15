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

Audit (org-scoped, IDs and numbers only): `quiz.created`, `quiz.updated` (changed: title, category, window, rules), `quiz.items_set` (count), `quiz.publish`, `quiz.unpublish`, `quiz.close`, `quiz.extension_set` (member, minutes), `quiz.deleted`, `quiz.review_set` (review_mode, show_rubric; M5-T06).

Writes take the class's row lock, then the quiz's.

## Review (M5-T06)
- `PUT /app/classes/{id}/quizzes/{qid}/review {review_mode?, show_rubric?}` (the class's owner) → `{quiz}`: what the students see of their attempts once the quiz is closed for everyone and its grades are published: `score` (the default), `answers`, `key`; `show_rubric`, the rubric's detail of their essay and code answers ("Montrer la grille", M5-T05's column). **Any state** (draft, scheduled, open, closed), like the title. A field left out keeps its value; neither `400 invalid_review`; another mode `400 invalid_review_mode`; a read-only class `409 class_read_only`; another professor's `404`; students, the admin and an impersonation `403`. The same values again write nothing. Audit `quiz.review_set` `{review_mode, show_rubric}`. Locks: the class, then the quiz.
- The quiz's read gives `review_mode`, `show_rubric`, and each item's `has_rubric` (an essay or code question with a rubric attached).
- **Web:** the builder's "Correction" section, under the settings: "Après la publication des notes, les étudiants voient" (Note seulement, Leurs réponses, Leurs réponses et le corrigé), saved on change; "Montrer la grille aux étudiants" beside it when a question of the quiz has a rubric (or it is on). Disabled for a read-only class.
- The import copies both. What the student then reads: `docs/specs/attempts.md` (Review modes).

## Open-quiz badges (M3-T10)
Code: `internal/quizzes/windows.go`, migration `00055_quiz_window_events.sql`; web `web/src/pages/HomePage.tsx`.
- **Events** on `class:{id}` (stored; `{quiz}`, IDs only): `quiz.opened` when the window opens, `quiz.closed` when it closes. `assessments.window_announced` (`none`, `opened`, `closed`) is the last one announced, so each is sent once; it is written only while the news is true as the row stands (`opened`: published and within its window; `closed`: closed by hand or past its close), so a sweeper run that listed a quiz before a reschedule or a return to draft writes nothing. Migration 00055 marked the quizzes published before it as announced as they stood (no burst of old news at the first run).
  - A publish of a quiz already open announces `quiz.opened`, a close by hand `quiz.closed`, in their transaction; a return to draft resets to `none`.
  - The sweeper task `quizzes.announce_windows` (every 5 s) announces what the clock brings, through `app_due_quiz_windows` (a definer returning ids, orgs, classes and the news only), each in its org's scope. A quiz that opened and closed between two runs is announced closed only.
  - A close moved while the quiz is open announces `quiz.opened` again (its end changed).
- **Class list:** `GET /app/me/classes` adds `open_quizzes: [{id, closes_at}]` per class: the published quizzes open now for the student (closed by hand included while their extension runs), each closing at its close plus the student's extension, by closing; empty for a pending request.
- **Class page:** a quiz closed by hand stays listed while the student's extension runs (they may still start it), like the badge.
- **Web:** each active class card keeps a row for the badge, "Quiz ouvert · jusqu’à 18:00" (or "2 quiz ouverts · le premier jusqu’à …"; a close on another day shows the date), so a badge that comes never moves the page; classes with an open quiz come first. `quiz.opened` and `quiz.closed` read the classes again; the list is also read again when the first open quiz closes for the student (their extension ends when the class's events do not say so), the timer set again after every read.

## A deactivated professor (M3-T19b)
Code: `internal/quizzes/inactive.go`, migration `00060_inactive_owner_quizzes.sql` (`app_quizzes_of_inactive_owners`, a definer returning ids, orgs and classes only), query `QuizzesOfInactiveOwners`.
- The sweeper task `quizzes.close_inactive_owners` (every 5 s) closes each quiz **open now** in a class whose owner is not `active` (disabled by the admin, or being deleted), each in its org's scope and its own transaction, exactly as a close by hand (`closeNow`, shared with `POST …/close`): `closes_at` = now, `state` `closed`; the attempts in progress end now, or after their extension (kept, as for a close by hand: usually an accommodation; a student with an extension may also still start within it), and `attempts.submit_due` submits and scores them within a second; `quiz.closed` on the class, `attempt.updated` to each student moved, the professor's panel pushed.
- Audit `quiz.close` in the quiz's org with no actor (`meta {reason: "owner_inactive", attempts}`; `audit.OrgSystem`), once per quiz. In a class whose grades are released automatically, the closed quiz is then published once fully scored (M3-T16), with its emails.
- The trigger is the account's status (the admin's deactivation, or a deletion), not a membership disabled in one org.
- A scheduled quiz is not touched before it opens; if it opens while its owner is inactive it is closed at the next run (a student may start within those seconds; their attempt ends at the close). Reactivating the professor reopens nothing.
- A quiz closed meanwhile (by hand or by its clock) is left as it is.
- Tests: `internal/attempts/inactive_owner_test.go` (`TestDeactivatedProfessorClosesQuizzes`: an active professor's quiz untouched; once deactivated, the quiz closed, the attempt's deadline at the close plus the student's extension, still running within it, then submitted and scored, no new attempt, the class and the student told, audited once in the org).

## Quiz import (M3-T12)
Code: `internal/quizzes/import.go`, queries `internal/db/queries/quiz_import.sql` (no migration); web `web/src/pages/ImportQuizzesDialog.tsx`, `importQuizzes` in `quizzes-api.ts`.
- `POST /app/classes/{id}/quizzes/import {source_class_id, quiz_ids}` (Professor, owner of both classes, both in the active org): copies of 1–50 distinct quizzes of the source class (any state; the source may be archived) become **drafts** of class `{id}`. `201 {quizzes: [summaries, as in the list], copied: {quizzes, questions_copied, questions_reused, items_left_out}}`.
  - Copied: title, time limit, attempts, scoring policy, navigation, shuffles, score rounding, the review mode and "Montrer la grille" (M5-T06); the items in order with their points (`max_points` their sum). Not copied: the window (`opens_at`, `closes_at` null), the category (the source class's), extensions, attempts, results, window announcements (`none`). New quizzes keep the source's order of creation, so the list shows them as the source does.
  - **Same course** (both classes'): the new quizzes use the same questions.
  - **Another course:** each source question stands for a question of the target course's bank, by **origin** (the question it was first copied from, `copied_from`, or itself): the origin when it is of the target course (a copy brought back home), or the target's copy of that origin (`copied_from` = the origin), an active one first; otherwise it is copied (kind, prompt, `data`, `answer_key` with their choice and word ids, points, tags) with `copied_from` = the origin. So `copied_from` always names the origin, never an intermediate copy: through a chain of courses (A to B, B to C, then A to C or C to A) nothing is copied twice. A question several quizzes use is copied once; importing again copies nothing (no duplicate in a course). Two source questions of one origin give one target: the second is left out. No tag is added: the bank shows the origin's course (`questions.md`).
  - **Retired** questions join no other quiz: an item whose question is retired in the source, or whose copy (or origin) in the target course the professor retired, is left out and counted in `items_left_out`; nothing is restored and no second copy is made (restore it in the bank, then import again, to get it back).
  - **Prompt images:** the course files a copied prompt shows (`/app/files/{id}`, of the source course) are linked to the target course as the course section copy links them (`docs/specs/courses.md`): shared, `ref_count` + 1, never linked twice, the file rows locked in id order. Students then open them through an attempt (`app_course_file_for_student` needs the link).
- **One transaction**, set-based (one read of the items, one of the matches, one insert each for the copied questions, the file links, the quizzes and the items). Locks: the target class, then both courses in id order (the banks hold still; two imports the other way round cannot deadlock), then the source quizzes (`FOR SHARE`, id order).
- Errors: `400 invalid_source` (the same class), `400 invalid_items` (none, more than 50, twice, or not a quiz of the source class); another professor's class or another org's, as source or target, `404`; target archived `409 class_read_only`; `409 too_many` past the target's 200 quizzes or the bank's 2,000 active (10,000 in all) questions; `409 file_gone`; `409 invalid_items` when the source moved meanwhile (the source class is not locked: its course changed between its read and the locks, so a copy came short); students and the admin `403`; an impersonation reads only. A refusal writes nothing.
- Audit on the target class's org: `quiz.imported` (target: the class) `{source_class, quizzes, questions_copied, questions_reused, left_out}`.
- **Web:** the Quizzes tab's "Importer depuis une autre classe" (not for a read-only class or an impersonation) opens a dialog: the professor's other classes of the org (every page of the list read; archived ones included), then that class's quizzes as a checklist (title, state, questions), "Importer" (over 50 ticked is held back; only ticked quizzes still in the list count and are sent). A page of the classes that fails shows the error and stops the reading. A toast gives the count and, if any, the questions left out; the class's quizzes and the banks are read again. While it runs the dialog cannot be closed; a refusal is shown in it and both lists are read again. fr and ar.
- Tests: `internal/quizzes/import_test.go` `TestQuizImport` (same course reuses the ids; another course copies with `copied_from`, rules, points and order, no window, category, extension or attempt, the prompt's image linked once with `ref_count` + 1; a second import and two quizzes sharing a question add nothing; a copy brought back reuses its original; retired items left out and counted, not restored; an archived source; the audit; the bank's `copied_from`), `TestQuizImportChain` (A to B, B to C: C's copy names the origin; A to C, C to A and C to B add no question), `TestQuizImportRefusals` (each refusal, the admin, the quiz and bank caps, an archived target; nothing written). Web `web/src/pages/QuizImport.test.tsx` (every class page read, the request, the toast, the refreshed list, no closing while pending, a refusal, impersonation, the bank's label, a failing later page of the classes shown and not asked again, a ticked quiz that went not sent, another class clearing the ticks, the 50 cap).

## Web
- The class's Quizzes tab: a new quiz by its title (it opens in the builder), the quizzes with their state, number of questions and window.
- The builder (`/workspace/$orgId/classes/$classId/quizzes/$quizId`): the state badge and its action (publish, back to draft, close now, delete); Settings (window as `datetime-local` in the org's zone, time limit, attempts, scoring once attempts > 1, navigation, shuffles, the score's rounding, category from the Grades tab); Questions (order, points with a decimal comma, remove; saved together) and the course's bank under them with its tag filter (a question already in the quiz is not offered); Extensions (an active student, minutes).
- Fields locked by the state are disabled; a note says what still may change. Publishing waits until the settings and the questions are saved. The extensions' picker reads every page of the class's members.

## Tests
- `internal/quizzes/quizzes_test.go`: the builder (questions of the course only, once, points; settings checks; the window in the org's zone outside Ramadan; publish without questions refused; scheduled, open, closed by the clock; what is locked when; close by hand; delete), publishing a past or a begun window, extensions (active members, 0 removes, not after close), access and org RLS on the three tables, the database's own checks, an archived class; `Effective`.
- `internal/courses`, `internal/grading`: a used question or category cannot be deleted (via the quizzes test).
- `web/src/pages/QuizBuilder.test.tsx`; `e2e/tests/classes.spec.ts` (a quiz from the bank, refused empty, published, the category it uses kept).
- `internal/quizzes/windows_test.go` (M3-T10): the events of a quiz opening and closing with the clock, once each; a publish of an open quiz; a close by hand not said again; a moved close; a return to draft; the announcement guard (a draft, before the opening, closed while open); the class list's open quizzes with an extension, closed by hand. Web `QuizBadges.test.tsx`; e2e `quiz-badges.spec.ts` (the badge appears live at a publish, the class comes first, it goes at a close by hand).
