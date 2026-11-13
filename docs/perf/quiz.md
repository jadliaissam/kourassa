# Quiz load test (M3-T20)

The exam case: 300 students take one quiz with a shared deadline, saving an answer about every 10 s for 20 minutes; nobody submits, and at the deadline the sweeper (`attempts.submit_due`) submits and scores every attempt.

## How it runs
`make loadtest-quiz [ARGS="-n 300 -duration 20m"] [OUT=docs/perf/<name>.json]` (`scripts/loadtest/quiz.sh` + the Go tool `scripts/loadtest/quiz`):
- By default a fresh `kourassa_load_quiz` database on the dev Postgres and the API built from the checkout with production defaults (`DB_MAX_CONNS` 10, the sweepers) and `GOMAXPROCS=${LOADTEST_PROCS:-2}`. Setup writes a throwaway org (a professor, the students, their memberships and sessions, ten questions of every kind); the course, class and quiz go through the API. The quiz opens now and closes at the deadline (to the minute: the window is the org's wall clock), no time limit, one attempt.
- `-class <id>` runs it in an existing class instead (its professor, course and org; the test students join it) against any stack, e.g. the dev server: `cd scripts/loadtest/quiz && go run . -base http://localhost:5173 -db <owner URL> -class <id> -pid <api pid>`.
- Each student connects over 60 s, starts the attempt (REST), then sends `attempt.answer_save` about every 10 s (±20 %) with the next rev of a random question and a valid answer of its kind, until 200 ms before the deadline.
- Measured: save latency (send → ack), start latency, errors, **lost answers** (each acknowledged save compared with the database's rev and answer), attempts submitted at their deadline and scored, the time from the deadline to the last one scored (attempts given more time are timed against their own deadline), the API's RSS, the database's lock waits, active backends and deadlocks.
- Pass: no errors, no lost answers, every attempt submitted at its deadline and scored within 5 s of it.

## Results (2026-11-13)
Machine: Apple M3 (8 cores, 16 GB), Postgres 17 in Docker, client and server on the same machine (no network latency, no TLS, no nginx).

**300 students × 20 minutes, in the dev class "1A Génie logiciel — Bases de données"** ([`quiz-2026-11-13-devclass-300x20m.json`](quiz-2026-11-13-devclass-300x20m.json)): through the running dev server (`make dev`: the Vite proxy in front, the API not limited to 2 CPUs), with the owner watching the live panel and giving one student 15 more minutes during the run.

| Measure | Result |
|---|---|
| Attempts started | 300 / 300 (start p50 14 ms, p95 26 ms) |
| Saves | 35,454 sent, 35,454 acknowledged, **0 errors** |
| Save latency | p50 8.6 ms · p95 18.9 ms · p99 24.5 ms · max 891 ms |
| **Lost answers** | **0** of 3,000 last saves checked against the database |
| Submitted at the deadline | 299 at the shared deadline, each with `submitted_at = deadline_at`; the student given more time at their own deadline 10 minutes later, scored 2 s after it |
| API RSS | 27 → 51 MB |
| Database | 0 lock waits, at most 6 active backends, 0 deadlocks |

The report says `pass: false` and its two timings read 0: the tool of that run waited for all 300 attempts at the shared deadline, and the extended one was not due then, so the moment never came and the fields kept their default. The tool now times extended attempts against their own deadline and reports an unreached one as −1 (a fail), not 0.

**Time to submit and score at the deadline:** 30 students (isolated stack, 2 CPUs): all scored 0.17 s after the deadline. 300 students: not measured in a 20-minute run (the isolated rerun was stopped by the owner); M3-T09's test scores 300 attempts expiring together in about 1 s (`internal/attempts/scoring_test.go`, `TestSubmitDue`), and the extended attempt above was scored within 2 s of its deadline.

## Lighthouse: the quiz screen (M3-T21)
Lighthouse 12.8.2, headless Chrome for Testing (Playwright's), on the same laptop, on 2026-11-13 (revision `ce59d15` plus M3-T21's admin counters, which do not touch this page). Not production: the local production build of the web (`npm run build`, served by `vite preview`, which proxies `/app` to the dev API) on the dev database, in the class "1A Génie logiciel — Bases de données". A test student (`Charge 000`) signed in through the session cookie (`--extra-headers`), on an attempt in progress of a 10-question quiz (90 minutes, free navigation, shuffles on): `/home/attempts/{id}`. The final screenshot shows question 1 of 10, "Enregistré", the timer and the question map.

| Run | Performance | Accessibility | Best practices | SEO | FCP | LCP | Speed Index | TBT | CLS |
|---|---|---|---|---|---|---|---|---|---|
| Quiz screen, mobile (default throttling; 3 runs) | 81–82 | 100 | 96 | 63 | 2.8–3.2 s | 4.0–4.1 s | 2.8–3.2 s | 0–90 ms | 0–0.005 |
| Quiz screen, desktop (`--preset=desktop`) | 99 | 100 | 96 | 63 | 0.7 s | 0.9 s | 0.7 s | 0 ms | 0.002 |

- **No layout shift** worth the name (CLS ≤ 0.005; the e2e `quiz-take.spec` asserts < 0.01 on a phone, in French and Arabic).
- **The LCP element is the question's text** (`<p dir="auto">`), drawn once the attempt arrives: on the simulated slow 4G phone the main bundle (91 kB gzip) loads first, then the attempt is read. Lighthouse counts 41 kB of the main bundle unused here, as on the reader (`docs/perf/reader.md`).
- **Best practices 96:** the console's `404` is `/favicon.ico` (none in `web/public`), as on the reader. **SEO 63** is expected: the signed-in app is kept out of search engines.
- `vite preview`'s proxy does not compress the API's answers (2 kB of savings listed for the attempt); production's nginx does.

## What this does not cover
- The real server (2 GB VPS, accepted risk 9), nginx and TLS, and phones on campus Wi-Fi.
- The 300-student isolated run on 2 CPUs with the deadline timed: `make loadtest-quiz ARGS="-n 300 -duration 20m" OUT=docs/perf/quiz-<date>-300x20m.json` (about 22 minutes).
- Logins: the students are already signed in.
- Exam-day procedures: `docs/ops/exam-day.md`.
