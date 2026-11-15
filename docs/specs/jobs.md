# Jobs, sweeper and mailer

Background work in the API process, on Postgres only (ROADMAP 2.1). Code:
`backend/internal/jobs` (queue and worker), `backend/internal/sweeper` (timed
tasks), `backend/internal/mailer` (email), wired in
`backend/cmd/kourassa/background.go`. Migration `00005_jobs.sql`. Ops side of
email: [`../ops/email.md`](../ops/email.md).

## Jobs

### Table

`jobs(id, kind, payload jsonb, state, run_at, attempts, max_attempts,
locked_until, locked_by, last_error, created_at, updated_at)`.

| State | Meaning |
|---|---|
| `queued` | waiting; claimable when `run_at <= now` |
| `running` | claimed; `locked_until` is the lease (visibility timeout) |
| `dead` | out of attempts or failed permanently; kept for inspection |

There is no `done` state: a successful job is **deleted**. Payloads can carry
email addresses and links, so they should not outlive their purpose. Dead jobs
are pruned after 30 days by a sweeper task.

### Tenancy and grants

`jobs` is a **platform table: no RLS, no `org_id`** (listed in
`platformTables` in `internal/db/migrate_test.go`). A job is work for the
worker, which runs without any org scope, not tenant data. `kourassa_app`
(and therefore the request pool's `kourassa_api`) has `SELECT, INSERT, UPDATE,
DELETE`, but no `TRUNCATE` or DDL. Both sides use the same pool:

- the API enqueues inside request transactions (`db.InTx`, any scope);
- the worker claims and settles under an empty `db.Scope{}`.

`TestJobsTableAsRestrictedRole` (`internal/db`) and the jobs/mailer tests run as
the restricted role (`testdb.NewAPI`) like production. The price of a single
role: a SQL-injection-grade bug in request code could read pending payloads.
Hence the rules: payloads hold only what the job needs (ids, small values),
short-lived tokens only, never grade values or free text; and nothing in the
request path selects from `jobs`. Queries on `jobs` need no `scope-exempt`
mark (the scope lint only checks RLS tables).

### Enqueue (transactional outbox)

```go
db.InTx(ctx, pool, scope, func(tx pgx.Tx) error {
    // ... write the invite row ...
    _, err := mailer.Enqueue(ctx, tx, mailer.Payload{Template: "invite", To: email, Locale: loc, Data: ...})
    return err // an error rolls back the invite and the job together
})
```

`jobs.Enqueue(ctx, tx, kind, payload, opts...)` takes any `dbq.DBTX`, so the
job commits or rolls back with the caller's transaction. Options: `RunAt`,
`MaxAttempts` (default 8, max 100). `kind` matches `^[a-z][a-z0-9_.]{0,63}$`;
payload is a JSON object up to 64 KiB.

### Claim, lease, retries

- `ClaimJob` picks one job `FOR UPDATE SKIP LOCKED`: `queued` and due, or
  `running` with an expired lease. It sets `state=running`, `attempts+1`,
  `locked_until = now + lease`, in one statement; the claim transaction ends
  before the handler runs, so no connection is held during a handler.
- Only kinds the worker has a handler for are claimed, so an older binary
  (rollback, rolling deploy) leaves new kinds queued.
- **Lease: 5 minutes.** The handler's context ends at the lease. A worker that
  dies mid-job leaves the row `running`; after `locked_until` another worker
  claims it again (crash safety needs no separate recovery step). Leases are
  not renewed, so a handler must finish within the lease.
  `attempts` counts claims, so a job that keeps killing its worker runs out of
  attempts. The `jobs.bury_expired` sweeper task (every minute) marks `running`
  jobs with an expired lease and no attempts left as `dead`.
- Results are guarded by `attempts`: a worker that finishes after its lease was
  taken over writes nothing.
- **Delivery is at least once.** A worker that dies after the side effect and
  before recording success repeats it. Handlers must tolerate that.
- **Backoff:** after failure number n (1-based) the retry is
  `d = min(30 s * 2^(n-1), 1 h)`, then equal jitter: `d/2 + rand(0, d/2)`.
  Nominal delays: 30 s, 1 m, 2 m, 4 m, 8 m, 16 m, 32 m (then 1 h). With the
  default 8 attempts a job is retried for roughly 40 to 60 minutes before it
  is dead.
- `jobs.Permanent(err)` from a handler marks the job dead at once (a payload
  that can never work). A handler panic is recovered and counts as a failure.
- `last_error` keeps the first 500 bytes of the last error, after invalid
  UTF-8 is replaced by `?` and NUL bytes are dropped (Postgres text refuses
  both, and a failed write would leave the job `running` until its lease
  expires). The mailer also redacts the recipient from SMTP errors (below).

### Worker

`jobs.NewWorker(pool, jobs.Options{})`, `Register(kind, handler)`, `Run(ctx)`.
Defaults: 2 concurrent jobs, 1 s poll when idle. Repeated claim failures
(database down) are logged at most once a minute. On shutdown (context
cancelled) it stops claiming, lets running handlers finish for up to **8 s**,
then cancels them and **releases** their jobs (attempt given back, queued
again), so a deploy never burns attempts; a mailer cancelled mid-send reports
the context's error for this reason. Results are recorded with a context that
survives the cancel. `Run` returns at most 1 s after the grace even if a
handler ignores its context: it logs the abandoned job ids, and those jobs stay
`running` until their lease expires and then run again. 8 s + 1 s fits Docker's
default 10 s stop timeout; see `docs/ops/email.md`.

The API process starts the worker and the sweeper next to the HTTP server and
stops them in parallel with the HTTP drain (`cmd/kourassa/main.go`).

## Sweeper

`sweeper.New(opts)`, `Register(Task{Name, Interval, Timeout, Run})`,
`Run(ctx)`. One goroutine ticks every second (never slower; `MaxTick`) and
starts each task that is due:

- **Per-task interval**: next start = this start + interval. First run on the
  first tick.
- **No overlap**: a task still running when it is due again is skipped, not
  queued.
- **Panic and error isolation**: recovered and logged (repeats of the same
  task's failure are rate-limited to one log line a minute); other tasks are
  unaffected.
- **Timeout** per run (default 1 min); the context also ends on shutdown, and
  `Run` waits for running tasks.
- **At most 2 tasks run at once** (`MaxConcurrent`); a due task waits for a
  free slot on a later tick.
- **Single run across replicas**: `sweeper.PGLocker` takes a Postgres session
  advisory lock per task name (`pg_try_advisory_lock`) for the duration of a
  run, on a **separate 2-connection pool** (as the same restricted role), so
  locks never take connections from requests; a replica that does not get it skips the run. A crashed replica's lock
  disappears with its connection. This guarantees no two replicas run the same
  task at the same moment, not a global schedule: tasks must be idempotent.
  (Production is one instance today; the lock makes scaling out safe.)

### Connection budget

The request pool (`DB_MAX_CONNS`, default 10, **minimum 7**, enforced by
config) is shared by requests, the worker and the sweeper tasks. Worst case at
any instant besides requests: 2 worker claim/settle transactions (short; the
claim commits before the handler runs, so a handler holds no connection) and 3
sweeper task transactions (2 of the main sweeper, 1 of the quiz sweeper). With the minimum of 7 that leaves at least 2
connections for requests, so `/healthz` (2 s database timeout) cannot be
starved by background work. The sweeper's lock connections come from their own
pool of 3, on top of `DB_MAX_CONNS`, and the stored-event listener holds one
LISTEN connection (`docs/specs/realtime.md`). Total connections per API
instance: `DB_MAX_CONNS + 4` (plus 2 for the startup owner pool, closed after
startup).

Tasks registered now (`cmd/kourassa/background.go`):

| Task | Interval | What |
|---|---|---|
| `sessions.purge_expired` | 1 h | `DELETE FROM sessions WHERE expires_at <= now` |
| `jobs.bury_expired` | 1 min | dead-letter jobs whose last attempt's lease expired |
| `jobs.prune_dead` | 1 h | delete dead jobs older than 30 days |
| `events.prune` | 1 h | delete stored events older than the 7-day replay window (`docs/specs/realtime.md`) |
| `notifications.prune` | 1 h | delete notifications older than 90 days, in batches of 5,000 (`docs/specs/notifications.md`) |
| `attempts.submit_due` | 1 s | submit and score quiz attempts at their deadline (`docs/specs/attempts.md`); runs on a sweeper of its own (one slot), so long tasks never delay it |
| `quizzes.announce_windows` | 5 s | announce quizzes opening and closing with the clock (`docs/specs/quizzes.md`) |
| `ws.dedupe_prune` | 1 h | delete WebSocket dedupe acks older than 24 h (`docs/specs/realtime.md`) |

Later tasks (ROADMAP: attendance auto-close,
quiz auto-submit) register here. A task that touches org-scoped tables must
open its own `db.InTx` with the right scope per org; the sweeper itself has no
scope.

## Mailer

`mailer.Mailer` has one method, `Send(ctx, Message)`. `MAILER=log` (default)
and `MAILER=smtp` are the two implementations (`mailer.New(cfg)`).

- **Emails go through jobs**: `mailer.Enqueue` (in the caller's transaction)
  creates a `send_email` job with `{template, to, locale, data}`; the
  `mailer.Handler` renders the template in the recipient's locale and sends it.
  A bad address or unknown template is rejected at enqueue; permanent failures
  (unreadable payload, unknown template, invalid address, SMTP 5xx at
  `RCPT TO`) are `Permanent`; connection errors, timeouts and other replies are
  retried with the backoff above. An SMTP 5xx reply to `MAIL FROM` or
  `RCPT TO` is permanent (sender or recipient refused); a 5xx after `DATA`
  is not (the content, not the envelope, is in question) and is retried.
- **Templates**: `internal/mailer/templates/<name>/{fr,ar}.{subject,txt,html}.tmpl`
  plus the shared `layout.html.tmpl` and `layout.txt.tmpl` (embedded with
  `embed`). The locale file defines `title`/`content`/`footer` blocks; the
  layout supplies the page. HTML uses `html/template` (values escaped), text and
  subject use `text/template`. Arabic renders with `dir="rtl"` and right
  alignment. Unknown locales fall back to `fr`. `TestEveryTemplateExistsInEveryLocale`
  fails when a template lacks a locale or a part. Today: one template, `test`.
- **SMTP**: `SMTP_HOST`, `SMTP_PORT` (default 587), `SMTP_USERNAME`,
  `SMTP_PASSWORD`, `SMTP_FROM`; port 465 is implicit TLS, other ports use
  STARTTLS; certificates are verified; plaintext is accepted only for a
  loopback host; login is AUTH PLAIN, only over TLS; one connection per message;
  30 s overall timeout. Messages are `multipart/alternative` (text + HTML),
  UTF-8 quoted-printable, RFC 2047 subject.
- **Header and command injection**: the recipient must be a bare ASCII address
  (no name, quoting, comments, spaces or control characters) with a dotted
  host-name domain (labels of letters, digits and inner hyphens; no IP
  literals, brackets, underscores or `%`/`|`), the subject may
  contain no control or line-break character (the renderer collapses them
  first), the sender is parsed at startup, and nothing else from callers reaches
  a header. Tested in `TestHeaderAndCommandInjection`.
- **No recipient in errors**: SMTP replies often repeat the address. Every
  error `SMTP.Send` returns has the address replaced by `<redacted>@domain` and
  its local part (3+ characters) by `<redacted>`, case-insensitively, before it
  reaches logs or `jobs.last_error`; the error keeps its type
  (`errors.As` still finds `*PermanentError` and `*textproto.Error`).
- **Cancellation**: if the context ended (shutdown), `Send` returns an error
  wrapping `ctx.Err()` whatever failed, so the worker releases the job instead
  of counting an attempt.
- **Log mailer**: logs `to_domain`, `template` and `locale` only. Never the
  address, subject or body, because bodies carry links and tokens and logs are
  not a safe place for them. To read a real email in development, run an SMTP
  catcher on localhost and use `MAILER=smtp`.
