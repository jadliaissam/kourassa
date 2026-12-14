package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	mrand "math/rand/v2"
	"os"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/obs"
)

// Defaults for Options.
const (
	DefaultConcurrency   = 2
	DefaultLease         = 5 * time.Minute
	DefaultPollInterval  = time.Second
	DefaultShutdownGrace = 8 * time.Second
	DefaultBackoffBase   = 30 * time.Second
	DefaultBackoffMax    = time.Hour

	// maxErrorLen bounds last_error (bytes).
	maxErrorLen = 500
	// shutdownMargin is how long Run waits past ShutdownGrace for handlers to
	// return and record their result before it gives up on them. The default
	// grace plus the margin fits Docker's default 10 s stop timeout.
	shutdownMargin = time.Second
	// claimLogEvery rate-limits the log of repeated claim failures (database
	// down), per worker.
	claimLogEvery = time.Minute
	// settleTimeout bounds recording a job's result, which must happen even
	// when shutdown has cancelled the worker's context.
	settleTimeout = 10 * time.Second
)

// Options tunes a Worker. Zero values mean the defaults above.
type Options struct {
	Concurrency   int           // jobs run at once
	Lease         time.Duration // visibility timeout: a claimed job not finished by then is claimable again, and its handler context ends
	PollInterval  time.Duration // wait between claims when the queue is idle
	ShutdownGrace time.Duration // how long in-flight handlers get after Run's context ends
	BackoffBase   time.Duration // retry delay after the first failure; doubles each attempt
	BackoffMax    time.Duration // cap for the retry delay

	Now  func() time.Time // clock (tests)
	Rand func() float64   // [0,1) jitter source (tests)
}

func (o Options) withDefaults() Options {
	if o.Concurrency <= 0 {
		o.Concurrency = DefaultConcurrency
	}
	if o.Lease <= 0 {
		o.Lease = DefaultLease
	}
	if o.PollInterval <= 0 {
		o.PollInterval = DefaultPollInterval
	}
	if o.ShutdownGrace <= 0 {
		o.ShutdownGrace = DefaultShutdownGrace
	}
	if o.BackoffBase <= 0 {
		o.BackoffBase = DefaultBackoffBase
	}
	if o.BackoffMax <= 0 {
		o.BackoffMax = DefaultBackoffMax
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Rand == nil {
		o.Rand = mrand.Float64
	}
	return o
}

// Backoff is the delay before retry number attempt (1 is the retry after the
// first failure): base doubled per attempt, capped at max, then "equal
// jitter": half fixed, half random (rnd in [0,1)), so a burst of failures
// does not retry in lockstep and the delay is never below half the schedule.
func Backoff(attempt int, base, max time.Duration, rnd float64) time.Duration {
	d := base
	for i := 1; i < attempt && d < max; i++ {
		d *= 2
	}
	d = min(d, max)
	return d/2 + time.Duration(rnd*float64(d/2))
}

// A Worker claims due jobs and runs their handlers. Register every handler
// before Run. Several workers (in one process or many) share the queue.
type Worker struct {
	pool     *pgxpool.Pool
	opts     Options
	id       string
	mu       sync.RWMutex
	handlers map[string]Handler

	flightMu   sync.Mutex
	inflight   map[uuid.UUID]string // job id -> kind, for the abandon log
	lastLogged time.Time
	suppressed int
}

// NewWorker returns a worker on pool, the request pool: every query runs
// through db.InTx with an empty scope.
func NewWorker(pool *pgxpool.Pool, opts Options) *Worker {
	var b [4]byte
	_, _ = rand.Read(b[:])
	host, _ := os.Hostname()
	return &Worker{
		pool: pool, opts: opts.withDefaults(), handlers: map[string]Handler{}, inflight: map[uuid.UUID]string{},
		id: fmt.Sprintf("%s/%d/%s", host, os.Getpid(), hex.EncodeToString(b[:])),
	}
}

// Register sets the handler for kind. A worker only claims kinds it has a
// handler for, so jobs of other kinds wait for a binary that knows them.
func (w *Worker) Register(kind string, h Handler) {
	if !kindPattern.MatchString(kind) || h == nil {
		panic("jobs: Register needs a valid kind and a handler")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.handlers[kind] = h
}

// Run claims and runs jobs with Concurrency goroutines until ctx ends, then
// waits for in-flight handlers: they get ShutdownGrace to finish, after which
// their context is cancelled and the job is released unharmed (the attempt is
// given back). A handler that ignores its context does not hold Run up: it
// returns after ShutdownGrace plus a short margin and logs the abandoned jobs,
// which stay `running` until their lease expires and then run again. Run
// returns nil after a stop.
func (w *Worker) Run(ctx context.Context) error {
	var wg sync.WaitGroup
	for range w.opts.Concurrency {
		wg.Go(func() {
			for ctx.Err() == nil {
				ran, err := w.RunOnce(ctx)
				if err != nil && ctx.Err() == nil {
					w.logClaimFailure(ctx, err)
				}
				if !ran {
					sleep(ctx, w.opts.PollInterval)
				}
			}
		})
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
	}
	t := time.NewTimer(w.opts.ShutdownGrace + shutdownMargin)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
		w.flightMu.Lock()
		for id, kind := range w.inflight {
			slog.Error("jobs: handler did not stop at shutdown, abandoned until its lease expires", "worker", w.id, "job", id, "kind", kind)
		}
		w.flightMu.Unlock()
	}
	return nil
}

// logClaimFailure logs a failed claim, at most once a minute.
func (w *Worker) logClaimFailure(ctx context.Context, err error) {
	now := time.Now()
	w.flightMu.Lock()
	quiet := !w.lastLogged.IsZero() && now.Sub(w.lastLogged) < claimLogEvery
	suppressed := w.suppressed
	if quiet {
		w.suppressed++
	} else {
		w.lastLogged, w.suppressed = now, 0
	}
	w.flightMu.Unlock()
	if !quiet {
		slog.ErrorContext(ctx, "jobs: claim failed", "worker", w.id, "err", err, "similar_suppressed", suppressed)
	}
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// RunOnce claims one due job and runs it to the end of its attempt. It
// reports whether there was a job. Run loops on it; tests call it directly.
func (w *Worker) RunOnce(ctx context.Context) (bool, error) {
	w.mu.RLock()
	kinds := slices.Sorted(maps.Keys(w.handlers))
	w.mu.RUnlock()
	if len(kinds) == 0 {
		return false, nil
	}
	now := w.opts.Now()
	lease := now.Add(w.opts.Lease)
	var row dbq.ClaimJobRow
	err := db.InTx(ctx, w.pool, db.Scope{}, func(tx pgx.Tx) (err error) {
		row, err = dbq.New(tx).ClaimJob(ctx, dbq.ClaimJobParams{Kinds: kinds, Now: now, LeaseUntil: &lease, Worker: &w.id})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	j := Job{ID: row.ID, Kind: row.Kind, Payload: row.Payload, Attempt: int(row.Attempts), MaxAttempts: int(row.MaxAttempts)}
	w.mu.RLock()
	h := w.handlers[j.Kind]
	w.mu.RUnlock()
	w.process(ctx, j, h)
	return true, nil
}

// process runs h and records the outcome.
func (w *Worker) process(ctx context.Context, j Job, h Handler) {
	w.flightMu.Lock()
	w.inflight[j.ID] = j.Kind
	w.flightMu.Unlock()
	defer func() {
		w.flightMu.Lock()
		delete(w.inflight, j.ID)
		w.flightMu.Unlock()
	}()
	// The handler is not cancelled with ctx: shutdown lets it finish for
	// ShutdownGrace first. It ends at the latest when the lease expires.
	hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), w.opts.Lease)
	defer cancel()
	stop := context.AfterFunc(ctx, func() {
		t := time.NewTimer(w.opts.ShutdownGrace)
		defer t.Stop()
		select {
		case <-t.C:
			cancel()
		case <-hctx.Done():
		}
	})
	defer stop()

	started := time.Now()
	err := safely(hctx, h, j)
	obs.Default.JobFinished(j.Kind, outcome(ctx, j, err), time.Since(started))

	sctx, scancel := context.WithTimeout(context.WithoutCancel(ctx), settleTimeout)
	defer scancel()
	if serr := w.settle(sctx, ctx, j, err); serr != nil {
		// The lease will expire and the job will run again.
		slog.ErrorContext(sctx, "jobs: recording the result failed", "job", j.ID, "kind", j.Kind, "attempt", j.Attempt, "err", serr)
	}
}

// settle records the outcome of attempt j.Attempt. parent is the worker's own
// context, to tell a shutdown cancellation from a handler failure.
func (w *Worker) settle(ctx, parent context.Context, j Job, handlerErr error) error {
	now := w.opts.Now()
	var rows int64
	var err error
	attempts := int32(j.Attempt)
	switch {
	case handlerErr == nil:
		rows, err = inScope(ctx, w.pool, func(q *dbq.Queries) (int64, error) {
			return q.CompleteJob(ctx, dbq.CompleteJobParams{ID: j.ID, Attempts: attempts})
		})
	case errors.Is(handlerErr, context.Canceled) && parent.Err() != nil:
		slog.InfoContext(ctx, "jobs: released on shutdown", "job", j.ID, "kind", j.Kind)
		rows, err = inScope(ctx, w.pool, func(q *dbq.Queries) (int64, error) {
			return q.ReleaseJob(ctx, dbq.ReleaseJobParams{ID: j.ID, Attempts: attempts, Now: now})
		})
	case IsPermanent(handlerErr) || j.Attempt >= j.MaxAttempts:
		msg := truncate(handlerErr.Error())
		slog.ErrorContext(ctx, "jobs: job is dead", "job", j.ID, "kind", j.Kind, "attempt", j.Attempt, "permanent", IsPermanent(handlerErr), "err", handlerErr)
		rows, err = inScope(ctx, w.pool, func(q *dbq.Queries) (int64, error) {
			return q.BuryJob(ctx, dbq.BuryJobParams{ID: j.ID, Attempts: attempts, Now: now, LastError: &msg})
		})
	default:
		msg := truncate(handlerErr.Error())
		delay := Backoff(j.Attempt, w.opts.BackoffBase, w.opts.BackoffMax, w.opts.Rand())
		slog.WarnContext(ctx, "jobs: attempt failed, will retry", "job", j.ID, "kind", j.Kind, "attempt", j.Attempt, "retry_in", delay.String(), "err", handlerErr)
		rows, err = inScope(ctx, w.pool, func(q *dbq.Queries) (int64, error) {
			return q.RetryJob(ctx, dbq.RetryJobParams{ID: j.ID, Attempts: attempts, Now: now, RunAt: now.Add(delay), LastError: &msg})
		})
	}
	if err == nil && rows == 0 {
		slog.WarnContext(ctx, "jobs: result ignored, the job was claimed again after its lease expired", "job", j.ID, "kind", j.Kind, "attempt", j.Attempt)
	}
	return err
}

// outcome names how attempt j ended, as settle records it: done, released
// (shutdown), dead or retry. For the metrics (kourassa_jobs_total).
func outcome(parent context.Context, j Job, handlerErr error) string {
	switch {
	case handlerErr == nil:
		return "done"
	case errors.Is(handlerErr, context.Canceled) && parent.Err() != nil:
		return "released"
	case IsPermanent(handlerErr) || j.Attempt >= j.MaxAttempts:
		return "dead"
	}
	return "retry"
}

// safely runs h, turning a panic into an error.
func safely(ctx context.Context, h Handler, j Job) (err error) {
	defer func() {
		if r := recover(); r != nil {
			slog.ErrorContext(ctx, "jobs: handler panicked", "job", j.ID, "kind", j.Kind, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return h(ctx, j)
}

// truncate prepares an error message for last_error: Postgres text rejects
// NUL and invalid UTF-8 (an insert error would leave the job stuck running
// until its lease expires), so both are replaced first. It then cuts to
// maxErrorLen bytes without splitting a rune.
func truncate(s string) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, "?"), "\x00", "")
	if len(s) <= maxErrorLen {
		return s
	}
	s = s[:maxErrorLen]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// BuryExpired marks jobs whose lease expired during their last allowed
// attempt as dead (nothing would ever claim them again). The sweeper runs it.
func BuryExpired(ctx context.Context, pool *pgxpool.Pool, now time.Time) (int64, error) {
	return inScope(ctx, pool, func(q *dbq.Queries) (int64, error) { return q.BuryExpiredJobs(ctx, now) })
}

// PruneDead deletes dead jobs last touched before the given time.
func PruneDead(ctx context.Context, pool *pgxpool.Pool, before time.Time) (int64, error) {
	return inScope(ctx, pool, func(q *dbq.Queries) (int64, error) { return q.PruneDeadJobs(ctx, before) })
}

func inScope(ctx context.Context, pool *pgxpool.Pool, fn func(*dbq.Queries) (int64, error)) (n int64, err error) {
	err = db.InTx(ctx, pool, db.Scope{}, func(tx pgx.Tx) (err error) {
		n, err = fn(dbq.New(tx))
		return err
	})
	return n, err
}
