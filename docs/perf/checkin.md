# Check-in load test (M1-T15)

The gate for the first real class: 300 students check in within 20 s.

## How it runs
`make loadtest-checkin [ARGS="-n 300 -window 20s"] [OUT=docs/perf/<name>.json]` (`scripts/loadtest/checkin.sh` + the Go tool `scripts/loadtest/checkin`):
- A fresh `kourassa_load` database on the dev Postgres, and the API built from the checkout with production defaults (`DB_MAX_CONNS` 10, the wrong-code throttle 5/min, the socket's per-connection limit) and `GOMAXPROCS=${LOADTEST_PROCS:-2}`.
- Setup writes a throwaway org straight into the database: a professor, 300 students, their memberships and signed-in sessions. The course, class and a whole-class attendance session go through the API as the professor.
- The professor's projector and live roster are open on two sockets (they count the pushes). 270 students hold a socket and check in over it (`attendance.check_in`); 30 have no socket and use REST (the fallback). The check-ins are spread at random over the window; 30 % use the QR token and 70 % type the code, read from the professor's code endpoint every second, as the projector shows it. A code that rotates between the read and the send is retyped once (counted as a retry).
- Measured: the confirm latency from send to answer, errors, records in the database, the pushes the projector and the roster received, the API's RSS (`ps`, every 100 ms) and the database's lock waits and active backends (`pg_stat_activity`, every 100 ms), and deadlocks.
- Pass: no errors, 300 records, 300 pushes on each professor screen. The p95 goal (< 300 ms, ROADMAP 1) is recorded either way.

## Results (2026-10-31, commit of M1-T15)
Machine: Apple M3 (8 cores, 16 GB), Postgres 17.11 in Docker (`shared_buffers` 128 MB, `max_connections` 100), the API as a native binary; client and server on the same machine (no network latency, no TLS, no nginx).

| Run | Window | API CPUs | Confirmed / errors | Records · roster · projector pushes | p50 / p95 / p99 / max (ms) | API RSS before → max | Lock waits · active backends (max) · deadlocks |
|---|---|---|---|---|---|---|---|
| [`checkin-2026-10-31-20s.json`](checkin-2026-10-31-20s.json) | 20 s | 2 | 300 / 0 | 300 · 300 · 300 | 9.1 / 17.6 / 35.5 / 75.1 | 86 → 90 MB | 0 · 3 · 0 |
| [`checkin-2026-10-31-burst2s.json`](checkin-2026-10-31-burst2s.json) | 2 s | 2 | 300 / 0 | 300 · 300 · 300 | 4.1 / 11.5 / 24.0 / 32.8 | 86 → 101 MB | 0 · 4 · 0 |
| [`checkin-2026-10-31-1cpu-burst2s.json`](checkin-2026-10-31-1cpu-burst2s.json) | 2 s | 1 | 300 / 0 | 300 · 300 · 300 | 3.6 / 7.8 / 16.2 / 25.6 | 86 → 99 MB | 0 · 1 · 0 |

- **No errors, no lost check-ins** in any run; no code had to be retyped.
- **p95 confirm** 8–18 ms, far under the 300 ms goal. A check-in is three database round trips in one transaction (scope, context, insert) plus the commit; the pool of 10 connections never queued (at most 4 active backends).
- **Memory:** about 100 MB RSS at peak with 302 sockets, ~15 MB above idle (≈ 50 KB per socket). **Budget** (proposed here, none was set): API RSS ≤ 256 MB during the 300-student test, which leaves room on the 2 GB VPS for Postgres, nginx and CapRover (accepted risk 9). Met with a wide margin.
- **Locks:** no lock waits. The check-in share-locks its session row and a close takes it exclusively; nothing else contends.
- **Hot spots:** none found, so nothing was changed.

## What this does not cover
- The real server: these runs are on a fast laptop with no network between client and server. The 2 GB VPS (accepted risk 9: "the M1 and M3 load tests on the real server decide") has slower CPUs and disks, nginx and TLS in front, and phones on campus Wi-Fi. A run there needs 300 throwaway student accounts in production (owner decision): `make loadtest-checkin`'s tool takes `-base` and `-db`, so it can run against a staging app on the same server.
- Login: the students are already signed in (the deep link with a 3-minute ticket covers a login, M1-T13). 300 logins at once would hit the per-IP login limit (10/min) from one campus IP; that limit is set for brute force, not for a class signing in together, and is env-configurable (`LOGIN_RATE_PER_MIN`).
