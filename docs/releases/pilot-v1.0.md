# pilot-v1.0: Quizzes and gradebook (M3)

- **Tag:** `pilot-v1.0`. **Not set yet.** It waits for the owner's production checks below. It will point to the `main` commit that carries M3-T21; the deployed image tag is that commit's sha.
- **Live:** M3-T01 to M3-T19b in PR #103, M3-T19c to M3-T20 in PR #104, M3-T21 in its own PR, at https://kourassa-web.captain-3.duckdns.org.
- **Tasks:** M3-T01 to M3-T21, with M3-T04a and M3-T05a (owner, Round 103) and M3-T19 split into T19a to T19e. **Left out:** M3-T18, the Apogee CSV export (owner, 2026-11-12), so **the gradebook has no export** (see Known limits).

## What changed for users
- **Professors build a question bank per course** (M3-T01 to M3-T03, M3-T05a): single and multiple choice, true/false, numeric with a tolerance, short text (accents, case and spaces normalized, in French and Arabic), and word bag (fill in the blanks from a list of words). Questions have tags; a question used by a quiz is retired rather than deleted.
- **Each class has its grading rules** (M3-T04, M3-T04a): categories with weights, the scale (/20), the pass mark, the rattrapage rule and the final's rounding; scores kept to two decimals.
- **Quizzes** (M3-T05, M3-T10, M3-T12): a window (opens, closes), an optional time limit, 1 to 10 attempts scored by best, last or average, free or sequential navigation, shuffled questions and choices, extra time per student. Students see a badge on their class while a quiz is open. A quiz can be imported into a class of another course (its questions copied into that course's bank).
- **Students take quizzes on their phones** (M3-T06 to M3-T09): one question per screen, a timer on the server's clock, "Enregistré ✓" after each answer. Answers save as they go; offline, they wait on the phone and go out on reconnect, also after a reload; the attempt resumes on another device. At the deadline every attempt still open is submitted and scored by the server.
- **The professor follows the quiz live** (M3-T11): who is answering, who has submitted, each student's time left, and "Plus de temps" on the spot, also past the close for a student still answering. Fixed during M3-T20: the time left no longer freezes while students are saving.
- **The gradebook** (M3-T13 to M3-T15): one grid per class with the quizzes and typed columns (paper exams, orals), keyboard entry, category averages and the final /20, missing work counted 0 after its date, an override of any cell with a reason (audited), and a rattrapage column combined with the exam by the class's rule.
- **Publishing** (M3-T16): every column is a draft until the professor publishes it (classes in "automatic" mode publish closed, fully scored quizzes); a publication can be withdrawn. Students get one email naming the class, never a grade.
- **Students' Grades tab** (M3-T17): their published grades by category, the category averages and the final once everything behind them is published, and the class's mean, median and distribution next to each grade (hidden under 5 grades; never a name). The professor's page of a student shows their grades, attempts and devices.
- **Data rights and retention** (M3-T19): a student's export now holds their attempts, answers and published grades; a deletion keeps their results anonymously ("Ancien étudiant") and clears their devices and the overrides' reasons. A deactivated professor's open quizzes close. An archived class is deleted a year after its archiving, its professor emailed 30 days ahead; its files leave storage. Files nothing uses any more are deleted after a day. The private note about a student is audited.
- **Admin home** (M3-T21): quizzes open now, quiz attempts and grade publications this week. The audit page can filter quizzes, student accounts and files.

## M3 exit checklist (ROADMAP M3)
"Auto" items run in the backend and web tests or in `make e2e-local` (the full Playwright suite: 22 passed on 2026-11-13). "Owner" items wait for the owner on production after the deploy.

- [ ] **Bank with all 6 types.**
  - [x] Auto: `internal/questions` (each kind's validation, the fr/ar normalization tables, grading), `QuestionBank.test.tsx`; `quiz-take.spec` answers each kind on a phone.
  - [ ] Owner: build a question of each kind through the screens on production.
- [ ] **Quiz with window, 20 min limit, 2 attempts (best), shuffles on, sequential navigation.**
  - [x] Auto: `internal/quizzes` (`TestQuizBuilder`, `TestPublishWindow`), `internal/attempts` (the deadline formula, a second attempt, best of two, sequential locking), `QuizBuilder.test.tsx`.
  - [ ] Owner: that quiz on production.
- [ ] **Students take it on phones; one switches device mid-quiz; another loses connection and the answers resend.**
  - [x] Auto: `quiz-take.spec` (a phone, French and Arabic, CLS < 0.01, every answer saved, found on a second device and submitted there); `QuizAutosave.test.tsx` (typing offline, a reload during an outage, resend on reconnect); the load test (300 students, 35,454 saves, none lost).
  - [ ] Owner: real phones (Android and iPhone), on the campus Wi-Fi.
- [ ] **The live panel shows progress; one student extended past the close; auto-submit for the others.**
  - [x] Auto: `TestLiveProgress`, `TestExtensionPastClose`, `QuizProgress.test.tsx` (the countdown under pushes included); in the load test the owner gave one student 15 minutes during the run: 299 submitted at the close, that one at its own deadline.
  - [ ] Owner: on production with a few students.
- [ ] **Quiz imported into a class of another course.**
  - [x] Auto: `TestQuizImport`, `TestQuizImportChain`, `QuizImport.test.tsx`.
  - [ ] Owner: on production.
- [ ] **Gradebook: quiz column auto, typed columns, category averages, final /20, missing = 0 after the deadline, rattrapage best-of-two.**
  - [x] Auto: `internal/grading` (the engine's tables, writes, rattrapage), `gradebook.spec` (keyboard entry, an override marked and audited, a rattrapage).
  - [ ] Owner: a real class's gradebook on production.
- [ ] **Publish one assessment: one email, score, averages and class stats (hidden < 5); nothing visible before.**
  - [x] Auto: `publish_test.go` (drafts invisible, one email per student, withdrawal), `student_grades_test.go` (the stats hidden under five, no identity), `gradebook.spec` (the student's tab before and after publishing, live).
  - [ ] Owner: the email arrives (production sends through Gmail, G7).
- [ ] **Student export and deletion include quiz and grade data; 300-student autosave and auto-submit load test recorded.**
  - [x] Auto: `TestStudentExport`, `TestStudentDeletion` (the PII scan, the gradebook unchanged); `docs/perf/quiz.md`.
  - [ ] Open: the 300-student run's time from the deadline to the last attempt scored was not measured (the rerun was stopped by the owner). 30 students: 0.17 s; M3-T09's test: 300 attempts in about 1 s; `make loadtest-quiz` measures it in about 22 minutes.

## Owner checks before the tag
- [ ] The deploy: CI and the post-deploy e2e green.
- [ ] The production checks marked "Owner" above.
- [ ] The Arabic copy of M3's screens (`web/src/i18n/ar.json`: questions, quizzes, attempt, progress, gradebook, grades, the emails `grades_published` and `class_purge_notice`).
- [ ] Before the first exam: `docs/ops/exam-day.md` (a manual database dump: there are no automated backups yet).
- [ ] Decide on a gradebook export (CSV) before a class is purged (Known limits).
- [ ] Lighthouse on the quiz screen on production (`docs/perf/quiz.md`).

## Known limits
- **Gradebook export** (M3-T22, after the first M3 deploy): an Excel file (or CSV with decimal commas) of the class's gradebook for its professor, also on an archived class. Not the Apogee format (that export left M3).
- **No automated backups** (M0-T22, gate G5). Exam day: `docs/ops/exam-day.md`.
- **A closed quiz cannot be reopened**, nor its close moved once passed.
- **Class stats:** two reads around one more grade give about that grade away, as any published mean does (rounded to two decimals); a missing cell (0) counts toward the five; a draft column added to a category takes its average and the final back until published (`docs/specs/gradebook.md`).
- **Export:** each attempt's own score is in it once published, where the app shows the combined result (`docs/specs/data-rights.md`).
- **Deactivation** keeps students' extensions; a quiz opening while its professor is deactivated is live up to 5 s (`docs/specs/quizzes.md`).
- **Load:** tested on a laptop, not on the 2 GB server (accepted risk 9): `docs/perf/quiz.md`.
- **Lighthouse (local build):** the quiz screen scores 81–82 on mobile (LCP 4.0–4.1 s, CLS ≤ 0.005) and 99 on desktop.

## Operator notes
- **Migrations:** 00044 to 00063 run on start, all additive: 00044–00046 questions, 00047 grade categories, 00048 assessments, 00049 retire, 00050 attempts, 00051 two decimals, 00052 attempt images, 00053 answers, 00054 scoring, 00055 quiz window events, 00056 grades, 00057 rattrapage, 00058 publications, 00059 student deletion (quizzes), 00060 inactive owners' quizzes, 00061 class purge, 00062 unreferenced files, 00063 admin quiz counters.
- **`DB_MAX_CONNS`** must be at least 7 (was 6): the quiz auto-submit has its own sweeper slot. Production's default is 10.
- **No new environment variables.**
- **Background work:** `attempts.submit_due` (every second, its own sweeper), `quizzes.announce_windows` and `quizzes.close_inactive_owners` (every 5 s), `grading.publish_due` (every 15 s), `classes.purge_due` (hourly), `files.clean_unreferenced` (hourly, 24 h grace); the mail templates `grades_published` and `class_purge_notice`.
- **Flaky locally:** `Gradebook.test.tsx`'s keyboard test (40 grades typed down a column) can time out when the whole web suite runs on a loaded laptop; it passes alone and in CI.
- **Load test:** `make loadtest-quiz` (`docs/perf/quiz.md`); never against production (it creates accounts).
