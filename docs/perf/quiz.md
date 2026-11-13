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

## What this does not cover
- The real server (2 GB VPS, accepted risk 9), nginx and TLS, and phones on campus Wi-Fi.
- The 300-student isolated run on 2 CPUs with the deadline timed: `make loadtest-quiz ARGS="-n 300 -duration 20m" OUT=docs/perf/quiz-<date>-300x20m.json` (about 22 minutes).
- Logins: the students are already signed in.
- Exam-day procedures: `docs/ops/exam-day.md`.
