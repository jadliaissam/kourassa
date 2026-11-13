# Lab load test and Lighthouse (M4-T09c, M4-T09d)

## Load test: 60 students, a live lab of 2 hours, photos (M4-T09c)
The plan's case (`docs/plans/M4.md`, M4-T09): a lecture hall's lab session. 60 students, all present in the session, work on a live lab of 6 exercises for 2 hours; each saves an answer to one of the exercises about every 2 minutes (±20 %), half of the saves with a phone photo of 2 MB. The professor watches the progress grid the whole time.

### How it runs
`make loadtest-lab [ARGS="-n 60 -duration 2h"] [OUT=docs/perf/<name>.json]` (`scripts/loadtest/lab.sh` + the Go tool `scripts/loadtest/lab`):
- A fresh `kourassa_load_lab` database on the dev Postgres and the API built from the checkout with production defaults (`DB_MAX_CONNS` 10, the sweepers) and `GOMAXPROCS=${LOADTEST_PROCS:-2}` (the VPS's vCPUs); the photos go to the dev MinIO's test bucket (`LOADTEST_S3_BUCKET`, `kourassa-test` by default).
- Setup writes a throwaway org (a professor, the students, their memberships and sessions, an open attendance session with every student present); the course, the class and the live lab (6 exercises, opened, each released) go through the API as the professor.
- The professor's socket attaches to the grid (`lab.grid_watch`) and counts the `lab.submission_updated` pushes.
- A save with a photo is the app's three steps: `POST /app/files` (`lab_submission`, signed), the presigned `PUT` of the bytes to the bucket, then `PUT …/submission` naming the file (the server checks the object in the bucket first). A save without one is the last step alone. Each student saves from the revision they last got back (`rev`), as the form does.
- Measured: each step's latency, errors, **lost revisions** (each answer's last acknowledged revision compared with the database's), the revisions stored, the grid's pushes, the API's RSS, the database's lock waits, active backends and deadlocks.
- Pass: no errors, no lost revision, one revision and one grid push per acknowledged save, every acknowledged photo in its revision (`lab_revision_files`), the grid's socket never dropped, and each step's p95 under the budget (`-budget`, 1 s by default). A save refused as `submission_changed` (a late commit) takes the stored revision as the next base, as the form does, so it counts as one error. The run leaves its photos in the bucket (about 3.6 GB for 2 hours).

### Results (2026-11-13): an interrupted run
Machine: Apple M3 (8 cores, 16 GB), Postgres 17 and MinIO in Docker, client and server on the same machine (no network, no TLS, no nginx); the API at `GOMAXPROCS=2`. 60 students, 6 exercises, a save about every 2 minutes, half with a 2 MB photo.

**Stopped by the owner after 1 h 23 min of the 2 hours** (setup 20:33:49 UTC, last progress line 21:56:50 UTC). Stopped early, the tool wrote no report: **no latency figures, no lost-revision check, no RSS or lock samples**. What its progress lines (one a minute) show:

| Measure | At the last progress line (1 h 23 min) |
|---|---|
| Saves sent / acknowledged | 2,505 / 2,505 |
| With a photo | 1,267 (about 2.5 GB through the bucket) |
| Errors | 0 |
| Pushes received by the professor's grid | 2,505 (one per acknowledged save) |

Also, during the run: the M5-T01a/T01b builds and tests and a Lighthouse session ran on the same machine (the CPU was not the API's alone). The tool used was the version before the review's changes (the photo-in-revision check, the latency budget, the socket-drop report and the 409 recovery came after), so this run is no evidence for those checks.

**Not a pass:** the acceptance (a full run with its report: no lost revision, every photo in its revision, each step's p95 under the budget) waits for a complete run: `make loadtest-lab ARGS="-n 60 -duration 2h" OUT=docs/perf/lab-<date>-60x2h.json` (about 2 h 5 min; it creates its own database and leaves its photos in the test bucket, about 3.6 GB). The test data of this run (its database and 2.6 GB of photos) was deleted.

## Lighthouse: the student's lab page (M4-T09d)
Lighthouse 13.6.0, Playwright's Chrome for Testing (headless), on the same laptop, on 2026-11-13 (`main` at `be7442b`, M4-T09b merged). Not production: the local production build of the web (`npm run build`, served by `vite preview`, which proxies `/app` to the dev API) on the dev database. The seed's student `etudiant1@kourassa.local` (Arabic interface) on a normal lab of the class "L3 Informatique — Algorithmique": Markdown instructions, three exercises with a code block each, one answered: `/home/classes/{class}/labs/{lab}`. The lab load test was running on the same machine (light: about one save every 2 s), and the M5 builds and tests for part of the "after" runs: the numbers are a laptop's under some load.

| Run | Performance | Accessibility | Best practices | SEO | FCP | LCP | Speed Index | TBT | CLS |
|---|---|---|---|---|---|---|---|---|---|
| Lab page, mobile, before the fix (default throttling; 3 cold runs) | 86–87 | 100 | 100 | 63 | 0.9–1.0 s | 3.9–4.0 s | 0.9–1.0 s | 0–90 ms | 0–0.08 |
| Lab page, desktop, before the fix (`--preset=desktop`) | 100 | 100 | 100 | 63 | 0.2 s | 0.5 s | 0.2 s | 0 ms | 0.025 |
| **Lab page, mobile, after the fix** (3 cold runs) | 86–89 | 100 | 100 | 63 | 0.9 s | 3.8–4.2 s | 0.9 s | 0–60 ms | **0** |
| **Lab page, desktop, after the fix** | 99 | 100 | 100 | 63 | 0.2 s | 0.9 s | 0.2 s | 0 ms | **0** |

- **How it was signed in:** the session cookie set in a Chrome profile (Playwright), Lighthouse attached to that Chrome (`--port`, `--disable-storage-reset`) and the browser cache cleared over CDP before each run, so each run is a cold load. The usual `--extra-headers` cookie did not hold on the mobile runs: once the app writes its own cookie (`kourassa-locale`), Chrome sends its cookie jar instead of the injected header, the next requests have no session and the page lands on the sign-in screen. Real browsers keep the session in the jar, so users are not affected; the desktop run raced past it by chance. The quiz screen's run (`docs/perf/quiz.md`) records its final screenshot on the attempt; the reader's (`docs/perf/reader.md`) was not rechecked here.
- **LCP** (about 4.0 s on the simulated slow 4G phone) is the instructions' Markdown, drawn once the lab arrives and the renderer chunk has loaded, as on the reader and the quiz screen (`docs/perf/reader.md`).
- **Layout shift 0.08, fixed:** on two of the three first mobile runs the exercise list moved down once the instructions were rendered: each Markdown block had its own loading placeholder, of another height than the text, and the renderer's chunk was asked for only when the lab's data had arrived. Now the page asks for the renderer as soon as its module loads (in parallel with the data) and one boundary holds the instructions, documents and exercises, so the lab appears in one pass (`StudentLabs.tsx`). After the fix: CLS 0 on every run. Caveats: before the fix one of the three mobile runs already had CLS 0, so three runs at 0 are good, not conclusive evidence; the single boundary waits for the whole lab, and desktop LCP moved from 0.5 s to 0.9 s (mobile 3.8–4.2 s, about as before). A re-run on a quiet machine is open.
- **SEO 63** is expected: the signed-in app is kept out of search engines.

## What this does not cover
- The real server (2 GB VPS, accepted risk 9), nginx and TLS, phones on campus Wi-Fi, and photos larger than 2 MB (the limit is 10 MB).
- Logins and the students' check-in: they are present and signed in from the start.
