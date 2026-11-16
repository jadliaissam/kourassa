# Announcement fan-out to 300 students (M7-T08b)

The M7 plan's fan-out check (decision 3, `docs/plans/M7.md`): a professor publishes an announcement at once to a class of 300 students, every one of whom has the announcements email on (and the class lets it go: rule 12), so the publication writes the most it can: 300 notifications, 300 email jobs and 300 stored events, plus the class's own event.

## How it runs
The Go test `TestPublishFanOut` (`backend/internal/announcements/fanout_test.go`), on a fresh migrated copy of the database (`testdb`, the dev Postgres): it seeds the class's students directly, then sends `POST /app/classes/{id}/announcements` (no `publish_at`: published now) through the real route and service, on a pool whose every statement is timed by a pgx tracer. It checks:
- 300 `announcement.published` notifications, 300 `notification` email jobs and 300 distinct `user:` topics told (`notification.created`);
- the action runs in **one transaction** (the request has two: the session check of the auth middleware, then the action);
- **no N+1**: the request sends the same number of statements for 3 students as for 300.

It logs the timings (they are not asserted, so the test stays stable under `-race` and a busy machine):
`cd backend && DATABASE_URL=postgres://kourassa:kourassa@localhost:5432/kourassa?sslmode=disable go test ./internal/announcements -run TestPublishFanOut -v -count=1`

## Results (2026-11-16)
Apple M3 (8 cores, 16 GB), Postgres 17 in Docker, the test and the database on the same machine (no network latency, no TLS, no nginx); without `-race`. Two runs of the test, each publishing to 3 students once and to 300 students three times.

| Measure | 3 students | 300 students |
|---|---|---|
| Request, end to end (auth, action, answer) | 17.5–19.0 ms | 36.2–40.6 ms |
| Statements sent | 24 | 24 |
| Transactions | 2 (session check, action) | 2 (session check, action) |

Where the time goes for 300 students (one run; the statements' own time in the database, 37–39 ms in all):

| Statement | Time | What it does |
|---|---|---|
| `NotifyClassStudents` | 11–12 ms | one `INSERT … SELECT` of the 300 notifications over the class's active students |
| `commit` | ~6 ms | the action's transaction (WAL flush of about 900 rows) |
| `EnqueueEmails` | ~4 ms | one `INSERT` of the 300 email jobs (`unnest`) |
| `InsertEventEach` | ~4 ms | one statement for the 300 `notification.created` events and their topics' sequence numbers (another, ~1 ms, for the class's `announcement.published`) |
| `EmailRecipients` | ~1.7 ms | one read of who wants the email (the class's switch and each student's) |
| the rest (19 statements) | ~1 ms each or less | session check, class lock, org, the announcement's insert, the audit row, the claim, the answer's read |

The action's statements, in order: `set_config` (scope), `GetClassForUpdate`, `GetOrg`, `CreateAnnouncement`, `InsertAudit`, `ClaimAnnouncement`, `NotifyClassStudents`, `EmailRecipients`, `EnqueueEmails`, `InsertEventEach` + `AddEventTopics` (the class's event), `InsertEventEach` + `AddEventTopics` (the students' events; the topics' `NOTIFY` falls back to `*` above 7,900 bytes, as `TestFanOut300` in `internal/notify` checks), `GetAnnouncement`, `commit`.

**Verdict:** no fix needed. The publication is about 40 ms for 300 students, far under the ~1 s bound, in one transaction and a fixed 24 statements whatever the class's size (each list is one set-based statement: no per-student insert). The scheduled path (the sweeper `announcements.publish_due`) calls the same `publish` function, one transaction per announcement.

## What this does not cover
- **Sending the 300 emails:** the jobs are queued in the transaction; the jobs worker sends them afterwards, at the SMTP server's pace (production's Gmail account has a daily sending limit: G7 in `docs/plans/STATUS.md`). Emails are off by default on both sides (rule 12), so a real class sends far fewer.
- **The 300 sockets refetching** after `notification.created`: each open tab reads its unread count and, when the panel is open, its list (one indexed read each). The check-in and quiz load tests (`docs/perf/checkin.md`, `docs/perf/quiz.md`) cover 300 connected students on the same hub.
- The real server (2 GB VPS, accepted risk 9).
