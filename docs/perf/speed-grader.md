# Speed grader and quiz review: Lighthouse and load (M5-T07b)

## Lighthouse
Lighthouse 13.6.0, Chrome for Testing 156 (Playwright's, `--headless=new`), on the same laptop as `docs/perf/lab.md` (Apple M3), on 2026-11-15 (`main` at `230c5c8`, M5-T07a merged; this task changes no web code). Not production: the local production build of the web (`npm run build`, served by `vite preview`, which proxies `/app` to the dev API) on the dev database. Mobile is Lighthouse's default (simulated slow 4G, a mid-range phone); desktop is `--preset=desktop`. Each run is a cold load (the browser cache cleared before it).

Pages and data (the local test data of M5-T04b/T04c, `docs/plans/M5.md`):
- **The assignment's speed grader**, as Nadia: "Rapport de TP (correction rapide)" in "L3 Informatique — Algorithmique" (the rubric "Rapport écrit (test)", the class's students listed, 6 submissions): `/workspace/{org}/classes/{class}/assignments/{id}/grade`. The final screenshot shows the student list and "0 rendu à noter".
- **The essay question's speed grader**, as Nadia: the essay of "Quiz rédaction (correction rapide)" (5 answers of 4 students, the rubric attached): `…/quizzes/{quiz}/questions/{question}/grade`.
- **The student's quiz review**, as `etudiant11@kourassa.local`: the same quiz, its review open in the `key` mode with "Montrer la grille" (an essay graded with the rubric, a code question highlighted): `/home/classes/{class}/quizzes/{quiz}/review`. To open it, the quiz was set to `key` with "Montrer la grille", closed and its grades published (`confirm_ungraded`: three attempts still wait for a grade) in the dev database; it stays so.

| Run | Performance | Accessibility | Best practices | SEO | FCP | LCP | Speed Index | TBT | CLS |
|---|---|---|---|---|---|---|---|---|---|
| Assignment's grader, mobile (3 cold runs) | 88 | 100 | 96–100 | 63 | 0.9 s | 3.9 s | 0.9–1.1 s | 0–50 ms | 0 |
| Assignment's grader, desktop (2 runs) | 99 | 100 | 96–100 | 63 | 0.2 s | 0.9 s | 0.2 s | 0 ms | 0 |
| Essay question's grader, mobile (3 runs) | 86 | 100 | 96–100 | 63 | 0.9 s | 4.3 s | 0.9–1.0 s | 0 ms | 0–0.001 |
| Student's quiz review, mobile (3 runs) | 87–89 | 100 | 96–100 | 63 | 0.9 s | 3.8–4.0 s | 0.9 s | 0 ms | 0 |
| Student's quiz review, desktop (2 runs) | 99 | 100 | 96–100 | 63 | 0.2 s | 0.9 s | 0.2 s | 0 ms | 0 |

- **No fix needed in this task:** no layout shift worth the name, no missing label, accessibility 100 on every run.
- **LCP** on the simulated phone is the page's heading (the assignment's grader, the review) or the question's prompt (the essay grader: Markdown, drawn once the queue and the renderer chunk arrive), as on the reader, the quiz and the lab pages (about 4 s there too).
- **Best practices 96 on the first run of each set** only: the browser asks for `/favicon.ico` once per profile and `vite preview` answers `404`, a console error. Production's nginx serves the SPA's `index.html` for an unknown path (`try_files $uri /index.html`), so no error there. A favicon (`/favicon.svg`, the letter K) was added after this run at the owner's request (PR #108).
- **CLS 0.001** on one of three runs of the essay grader: the grading notes' Markdown block (folded `details`) settling below the fold. Negligible (the threshold is 0.1); not changed.
- **`label-content-name-mismatch`** (not scored): the shell's account button shows the initials ("NB") with the label "Compte de Nadia Benali". Pre-existing, in every page's top bar, not M5's.
- **SEO 63** is expected: the signed-in app is kept out of search engines.
- **How it was signed in:** the session cookie from a login through the preview, set in a fresh headless Chrome over CDP (`Network.setCookie`), Lighthouse attached with `--port` and `--disable-storage-reset`. Driving the browser through a Playwright context instead (as in `lab.md`) hung Lighthouse's navigation on `PROTOCOL_TIMEOUT` this time; the script is not kept in the repo (as before).

## Load check of speed grading: not needed
M5-T07's scope says "a load check of speed grading if needed". It is not:
- **Who writes:** one professor per class (rule: the class's owner), one student at a time. The page keeps one save in flight per student and sends a student's saves in order; moving on saves the one left without waiting, so at most a few saves of different students overlap.
- **What a save is:** one `PUT` (an assignment's cell and its feedback row, or one answer's grade and its attempt's score), one transaction under the class's lock, the rubric's total computed in Go. The queue is read once per page (the component suites check it: one `GET` for 60 grades).
- **Already measured where it matters:** the hot paths of rule 2.9.8 (check-in, the quiz autosave) and the many-writer cases have their load tests (`docs/perf/checkin.md`, `quiz.md`, `lab.md`). A professor's keystrokes are orders of magnitude below 60 students saving at once.
- **Covered by tests:** `AssignmentGrader.test.tsx` and `QuestionGrader.test.tsx` grade 60 from the keyboard alone (one save each, the queue read once); `TestAssignmentRubricGrades` and `TestQuestionRubricGrades` the writes; `TestGradebookLargeClass` the gradebook of a large class.

Revisit if graders are ever shared (several professors on one class) or if the grader gains realtime.

## What this does not cover
- The real server (2 GB VPS, accepted risk 9), nginx and TLS, a real phone; Lighthouse on production is an owner check (`docs/releases/v1.2.md`).
- A class of hundreds of students in the grader's list (the queue is the class's active students, unpaged).
