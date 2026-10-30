package jobs_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

var ctx = context.Background()

// clock is a settable time source shared by a test and its workers. It starts
// a minute ahead of the real time so jobs enqueued "now" are already due.
type clock struct {
	mu sync.Mutex
	t  time.Time // microsecond precision, like timestamptz
}

func newClock() *clock { return &clock{t: time.Now().Add(time.Minute).Truncate(time.Microsecond)} }

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func (c *clock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = t
}

// setup returns an owner pool (for inspecting rows) and the restricted API pool
// the worker runs on, exactly like production.
func setup(t *testing.T) (owner, api *pgxpool.Pool) {
	t.Helper()
	return testdb.NewAPI(t)
}

func enqueue(t *testing.T, api *pgxpool.Pool, kind string, opts ...jobs.EnqueueOption) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := db.InTx(ctx, api, db.Scope{}, func(tx pgx.Tx) (err error) {
		id, err = jobs.Enqueue(ctx, tx, kind, map[string]string{"k": "v"}, opts...)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

type row struct {
	State       string
	Attempts    int
	MaxAttempts int
	RunAt       time.Time
	LockedUntil *time.Time
	LockedBy    *string
	LastError   *string
}

func get(t *testing.T, owner *pgxpool.Pool, id uuid.UUID) (r row, found bool) {
	t.Helper()
	err := owner.QueryRow(ctx, `SELECT state, attempts, max_attempts, run_at, locked_until, locked_by, last_error FROM jobs WHERE id = $1`, id).
		Scan(&r.State, &r.Attempts, &r.MaxAttempts, &r.RunAt, &r.LockedUntil, &r.LockedBy, &r.LastError)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return r, true
}

func count(t *testing.T, owner *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM jobs`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func newWorker(api *pgxpool.Pool, clk *clock, opts jobs.Options) *jobs.Worker {
	opts.Now = clk.Now
	if opts.Rand == nil {
		opts.Rand = func() float64 { return 0.5 }
	}
	return jobs.NewWorker(api, opts)
}

func runOnce(t *testing.T, w *jobs.Worker) bool {
	t.Helper()
	ran, err := w.RunOnce(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return ran
}

func TestEnqueueValidation(t *testing.T) {
	for name, c := range map[string]struct {
		kind    string
		payload any
		opts    []jobs.EnqueueOption
		want    string
	}{
		"kind with uppercase": {"Send", nil, nil, "invalid kind"},
		"empty kind":          {"", nil, nil, "invalid kind"},
		"kind with a space":   {"send email", nil, nil, "invalid kind"},
		"zero attempts":       {"k", nil, []jobs.EnqueueOption{jobs.MaxAttempts(0)}, "max attempts"},
		"too many attempts":   {"k", nil, []jobs.EnqueueOption{jobs.MaxAttempts(101)}, "max attempts"},
		"array payload":       {"k", []int{1}, nil, "JSON object"},
		"string payload":      {"k", "x", nil, "JSON object"},
		"huge payload":        {"k", map[string]string{"a": strings.Repeat("x", jobs.MaxPayloadBytes)}, nil, "bytes"},
	} {
		t.Run(name, func(t *testing.T) {
			// A nil DBTX proves validation happens before any query.
			_, err := jobs.Enqueue(ctx, nil, c.kind, c.payload, c.opts...)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}

func TestBackoff(t *testing.T) {
	const base, max = 30 * time.Second, time.Hour
	for _, c := range []struct {
		attempt int
		rnd     float64
		want    time.Duration
	}{
		{1, 0, 15 * time.Second}, {1, 0.5, 22500 * time.Millisecond}, // [15s, 30s)
		{2, 0, 30 * time.Second},
		{3, 0, time.Minute},
		{7, 0, 16 * time.Minute},
		{7, 0.5, 24 * time.Minute},
		{8, 0, 30 * time.Minute}, // 64m schedule capped at 1h, then halved
		{50, 0, 30 * time.Minute},
		{1000000, 0.5, 45 * time.Minute},
	} {
		if got := jobs.Backoff(c.attempt, base, max, c.rnd); got != c.want {
			t.Errorf("attempt %d rnd %v: %v, want %v", c.attempt, c.rnd, got, c.want)
		}
	}
	if got := jobs.Backoff(1, base, max, 0.999999); got < 29*time.Second || got >= base {
		t.Errorf("highest jitter at attempt 1: %v", got)
	}
}

// A job that fails N times runs again after a growing, jittered delay and is
// deleted once it succeeds.
func TestRetryWithBackoffThenSuccess(t *testing.T) {
	owner, api := setup(t)
	clk := newClock()
	w := newWorker(api, clk, jobs.Options{})
	var runs int
	w.Register("flaky", func(_ context.Context, j jobs.Job) error {
		runs++
		if j.Attempt != runs {
			t.Errorf("attempt %d on run %d", j.Attempt, runs)
		}
		if runs <= 3 {
			return errors.New("boom " + strings.Repeat("é", 400)) // long message with multibyte runes
		}
		return nil
	})
	id := enqueue(t, api, "flaky")

	// The schedule with rand 0.5: 30s*0.75, 60s*0.75, 120s*0.75.
	for i, delay := range []time.Duration{22500 * time.Millisecond, 45 * time.Second, 90 * time.Second} {
		if !runOnce(t, w) {
			t.Fatalf("run %d: no job", i+1)
		}
		r, _ := get(t, owner, id)
		if r.State != "queued" || r.Attempts != i+1 || r.LockedUntil != nil || r.LockedBy != nil {
			t.Fatalf("after failure %d: %+v", i+1, r)
		}
		if got := r.RunAt.Sub(clk.Now()); got != delay {
			t.Fatalf("after failure %d: retry in %v, want %v", i+1, got, delay)
		}
		if r.LastError == nil || len(*r.LastError) > 500 || !strings.HasPrefix(*r.LastError, "boom") {
			t.Fatalf("last_error = %v", r.LastError)
		}
		// Not due yet.
		if runOnce(t, w) {
			t.Fatalf("job ran again before its backoff elapsed (failure %d)", i+1)
		}
		clk.Advance(delay)
	}
	if !runOnce(t, w) || runs != 4 {
		t.Fatalf("fourth run: runs = %d", runs)
	}
	if _, found := get(t, owner, id); found {
		t.Fatal("a successful job stays in the table")
	}
	if runOnce(t, w) {
		t.Fatal("nothing should be left")
	}
}

func TestDeadAfterMaxAttempts(t *testing.T) {
	owner, api := setup(t)
	clk := newClock()
	w := newWorker(api, clk, jobs.Options{})
	var runs int
	w.Register("doomed", func(context.Context, jobs.Job) error { runs++; return errors.New("always fails") })
	id := enqueue(t, api, "doomed", jobs.MaxAttempts(3))

	for range 3 {
		if !runOnce(t, w) {
			t.Fatal("job not claimed")
		}
		clk.Advance(2 * time.Hour) // past any backoff
	}
	r, _ := get(t, owner, id)
	if r.State != "dead" || r.Attempts != 3 || runs != 3 || r.LastError == nil || *r.LastError != "always fails" || r.LockedUntil != nil {
		t.Fatalf("after 3 attempts: runs %d, %+v", runs, r)
	}
	if runOnce(t, w) || runs != 3 {
		t.Fatal("a dead job ran again")
	}
}

func TestPermanentErrorIsDeadAtOnce(t *testing.T) {
	owner, api := setup(t)
	w := newWorker(api, newClock(), jobs.Options{})
	w.Register("bad", func(context.Context, jobs.Job) error { return jobs.Permanent(errors.New("unusable payload")) })
	id := enqueue(t, api, "bad")
	runOnce(t, w)
	if r, _ := get(t, owner, id); r.State != "dead" || r.Attempts != 1 || r.LastError == nil || *r.LastError != "unusable payload" {
		t.Fatalf("%+v", r)
	}
}

func TestPanicIsRetried(t *testing.T) {
	owner, api := setup(t)
	w := newWorker(api, newClock(), jobs.Options{})
	w.Register("panics", func(context.Context, jobs.Job) error { panic("kaboom") })
	id := enqueue(t, api, "panics")
	runOnce(t, w) // must not crash the test process
	if r, _ := get(t, owner, id); r.State != "queued" || r.LastError == nil || !strings.Contains(*r.LastError, "kaboom") {
		t.Fatalf("%+v", r)
	}
}

func TestFutureAndUnknownKindsAreNotClaimed(t *testing.T) {
	owner, api := setup(t)
	clk := newClock()
	w := newWorker(api, clk, jobs.Options{})
	var ran atomic.Int32
	w.Register("known", func(context.Context, jobs.Job) error { ran.Add(1); return nil })
	later := enqueue(t, api, "known", jobs.RunAt(clk.Now().Add(time.Hour)))
	other := enqueue(t, api, "other")
	if runOnce(t, w) {
		t.Fatal("claimed a job that is not due or has no handler")
	}
	clk.Advance(time.Hour + time.Second)
	if !runOnce(t, w) || ran.Load() != 1 {
		t.Fatal("job did not run once due")
	}
	if _, found := get(t, owner, later); found {
		t.Fatal("job not deleted")
	}
	if r, found := get(t, owner, other); !found || r.State != "queued" || r.Attempts != 0 {
		t.Fatalf("job of an unknown kind was touched: %+v", r)
	}
}

// Workers racing for the same queue never run a job twice (go test -race).
func TestConcurrentWorkersNeverShareAJob(t *testing.T) {
	owner, api := setup(t)
	const njobs, nworkers = 60, 6
	var mu sync.Mutex
	seen := map[uuid.UUID]int{}
	var inflight, overlap atomic.Int32
	handler := func(_ context.Context, j jobs.Job) error {
		inflight.Add(1)
		mu.Lock()
		seen[j.ID]++
		mu.Unlock()
		time.Sleep(5 * time.Millisecond) // widen the race window
		if inflight.Load() > 1 {
			overlap.Add(1) // proves the workers really ran in parallel
		}
		inflight.Add(-1)
		return nil
	}
	for range njobs {
		enqueue(t, api, "work", jobs.RunAt(time.Now().Add(-time.Second)))
	}
	rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for range nworkers {
		w := jobs.NewWorker(api, jobs.Options{Concurrency: 2, PollInterval: 10 * time.Millisecond})
		w.Register("work", handler)
		wg.Go(func() { _ = w.Run(rctx) })
	}
	for count(t, owner) > 0 && rctx.Err() == nil {
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != njobs {
		t.Fatalf("%d of %d jobs ran", len(seen), njobs)
	}
	for id, n := range seen {
		if n != 1 {
			t.Errorf("job %s ran %d times", id, n)
		}
	}
	if overlap.Load() == 0 {
		t.Error("handlers never overlapped; the test did not exercise concurrency")
	}
}

// A worker that dies (never records a result) loses its claim when the lease
// expires: another worker takes the job over, and the dead worker's late
// result is ignored.
func TestLeaseExpiryRequeues(t *testing.T) {
	owner, api := setup(t)
	clk := newClock()
	const lease = time.Minute

	hang := make(chan struct{})
	started := make(chan struct{})
	crashing := newWorker(api, clk, jobs.Options{Lease: lease})
	crashing.Register("job", func(hctx context.Context, _ jobs.Job) error {
		close(started)
		<-hang
		return nil // finishes only after the lease expired and was re-claimed
	})
	id := enqueue(t, api, "job")
	done := make(chan struct{})
	go func() { defer close(done); _, _ = crashing.RunOnce(ctx) }()
	<-started

	r, _ := get(t, owner, id)
	if r.State != "running" || r.Attempts != 1 || r.LockedUntil == nil || r.LockedBy == nil {
		t.Fatalf("claimed job: %+v", r)
	}
	if want := clk.Now().Add(lease); !r.LockedUntil.Equal(want) {
		t.Fatalf("lease until %v, want %v", r.LockedUntil, want)
	}

	other := newWorker(api, clk, jobs.Options{Lease: lease})
	var second atomic.Int32
	other.Register("job", func(context.Context, jobs.Job) error { second.Add(1); return nil })
	clk.Advance(lease - time.Second)
	if runOnce(t, other) {
		t.Fatal("job taken over before its lease expired")
	}
	clk.Advance(2 * time.Second)
	if !runOnce(t, other) || second.Load() != 1 {
		t.Fatal("job not taken over after its lease expired")
	}
	if _, found := get(t, owner, id); found {
		t.Fatal("takeover did not complete the job")
	}

	// The original handler returns late: its result matches no row.
	close(hang)
	<-done
	if count(t, owner) != 0 {
		t.Fatal("late result resurrected the job")
	}
}

func TestLateResultDoesNotClobberNewerClaim(t *testing.T) {
	owner, api := setup(t)
	clk := newClock()
	hang, started := make(chan struct{}), make(chan struct{})
	slow := newWorker(api, clk, jobs.Options{Lease: time.Minute})
	slow.Register("job", func(context.Context, jobs.Job) error {
		close(started)
		<-hang
		return errors.New("late failure")
	})
	id := enqueue(t, api, "job")
	done := make(chan struct{})
	go func() { defer close(done); _, _ = slow.RunOnce(ctx) }()
	<-started

	// Second worker claims after expiry and is still running.
	clk.Advance(2 * time.Minute)
	taken, release := make(chan struct{}), make(chan struct{})
	fast := newWorker(api, clk, jobs.Options{Lease: time.Minute})
	fast.Register("job", func(context.Context, jobs.Job) error { close(taken); <-release; return nil })
	fdone := make(chan struct{})
	go func() { defer close(fdone); _, _ = fast.RunOnce(ctx) }()
	<-taken

	close(hang) // the first worker now reports a failure for attempt 1
	<-done
	if r, _ := get(t, owner, id); r.State != "running" || r.Attempts != 2 || r.LastError != nil {
		t.Fatalf("stale result changed the row: %+v", r)
	}
	close(release)
	<-fdone
	if count(t, owner) != 0 {
		t.Fatal("job not completed by the current claim")
	}
}

// A worker killed during the last attempt leaves a running job nobody can
// claim; BuryExpired marks it dead.
func TestExpiredLastAttemptIsBuried(t *testing.T) {
	owner, api := setup(t)
	clk := newClock()
	started, hang := make(chan struct{}), make(chan struct{})
	w := newWorker(api, clk, jobs.Options{Lease: time.Minute})
	w.Register("job", func(context.Context, jobs.Job) error { close(started); <-hang; return nil })
	id := enqueue(t, api, "job", jobs.MaxAttempts(1))
	go func() { _, _ = w.RunOnce(ctx) }()
	<-started
	defer close(hang)

	clk.Advance(2 * time.Minute)
	if n, err := jobs.BuryExpired(ctx, api, clk.Now()); err != nil || n != 1 {
		t.Fatalf("BuryExpired = %d, %v", n, err)
	}
	if r, _ := get(t, owner, id); r.State != "dead" || r.LockedUntil != nil {
		t.Fatalf("%+v", r)
	}
	if n, err := jobs.PruneDead(ctx, api, clk.Now().Add(-time.Hour)); err != nil || n != 0 {
		t.Fatalf("PruneDead(recent) = %d, %v", n, err)
	}
	if n, err := jobs.PruneDead(ctx, api, clk.Now().Add(time.Hour)); err != nil || n != 1 {
		t.Fatalf("PruneDead = %d, %v", n, err)
	}
}

// The enqueue is part of the caller's transaction (outbox), and the restricted
// API role is allowed to do it.
func TestEnqueueInTransaction(t *testing.T) {
	owner, api := setup(t)
	boom := errors.New("rolled back")
	err := db.InTx(ctx, api, db.Scope{}, func(tx pgx.Tx) error {
		if _, err := jobs.Enqueue(ctx, tx, "k", nil); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) || count(t, owner) != 0 {
		t.Fatalf("rollback: err %v, %d jobs", err, count(t, owner))
	}
	err = db.InTx(ctx, api, db.Scope{}, func(tx pgx.Tx) error {
		_, err := jobs.Enqueue(ctx, tx, "k", map[string]int{"n": 1})
		return err
	})
	if err != nil || count(t, owner) != 1 {
		t.Fatalf("commit: err %v, %d jobs", err, count(t, owner))
	}
	var payload string
	if err := owner.QueryRow(ctx, `SELECT payload::text FROM jobs`).Scan(&payload); err != nil || payload != `{"n": 1}` {
		t.Fatalf("payload %q, %v", payload, err)
	}
}

// Run stops on cancel. A handler that finishes within the grace completes; one
// that outlives it is cancelled and its attempt is given back.
func TestGracefulShutdown(t *testing.T) {
	owner, api := setup(t)
	started := make(chan string, 2)
	w := jobs.NewWorker(api, jobs.Options{Concurrency: 2, PollInterval: 10 * time.Millisecond, ShutdownGrace: 300 * time.Millisecond})
	w.Register("quick", func(_ context.Context, j jobs.Job) error {
		started <- "quick"
		time.Sleep(100 * time.Millisecond)
		return nil
	})
	w.Register("stuck", func(hctx context.Context, j jobs.Job) error {
		started <- "stuck"
		<-hctx.Done()
		return hctx.Err()
	})
	quick := enqueue(t, api, "quick")
	stuck := enqueue(t, api, "stuck")
	rctx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- w.Run(rctx) }()
	<-started
	<-started
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
	if _, found := get(t, owner, quick); found {
		t.Error("handler within the grace was not completed")
	}
	if r, _ := get(t, owner, stuck); r.State != "queued" || r.Attempts != 0 || r.LockedUntil != nil {
		t.Errorf("interrupted job not released: %+v", r)
	}
}

// An error text Postgres would refuse (invalid UTF-8, NUL) must not make
// recording the result fail and leave the job stuck in running.
func TestErrorTextIsSanitizedForLastError(t *testing.T) {
	owner, api := setup(t)
	w := newWorker(api, newClock(), jobs.Options{})
	w.Register("badtext", func(_ context.Context, j jobs.Job) error {
		if j.Attempt == 1 {
			return errors.New("550 caf\xe9 refus\xe9")
		}
		return jobs.Permanent(errors.New("nul\x00inside " + strings.Repeat("é", 400)))
	})
	w.Register("nulpanic", func(context.Context, jobs.Job) error { panic("boom\x00\xff") })
	id := enqueue(t, api, "badtext")
	runOnce(t, w)
	r, _ := get(t, owner, id)
	if r.State != "queued" || r.LastError == nil || *r.LastError != "550 caf? refus?" {
		t.Fatalf("invalid UTF-8: %+v (last_error %v)", r, r.LastError)
	}
	clk := newClock()
	clk.Advance(time.Hour)
	w2 := newWorker(api, clk, jobs.Options{})
	w2.Register("badtext", func(context.Context, jobs.Job) error {
		return jobs.Permanent(errors.New("nul\x00inside " + strings.Repeat("é", 400)))
	})
	runOnce(t, w2)
	r, _ = get(t, owner, id)
	if r.State != "dead" || r.LastError == nil || strings.Contains(*r.LastError, "\x00") || len(*r.LastError) > 500 || !strings.HasPrefix(*r.LastError, "nulinside é") {
		t.Fatalf("NUL / long message: %+v (last_error %v)", r, r.LastError)
	}
	pid := enqueue(t, api, "nulpanic")
	runOnce(t, w)
	if r, _ := get(t, owner, pid); r.State != "queued" || r.LastError == nil || !strings.HasPrefix(*r.LastError, "panic: boom") {
		t.Fatalf("NUL panic: %+v", r)
	}
}

// A handler that ignores its context cannot hold shutdown up: Run returns
// after the grace plus a margin, and the job stays running until its lease.
func TestRunReturnsWhenHandlerIgnoresContext(t *testing.T) {
	owner, api := setup(t)
	started, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	w := jobs.NewWorker(api, jobs.Options{Concurrency: 1, PollInterval: 10 * time.Millisecond, ShutdownGrace: 100 * time.Millisecond})
	w.Register("deaf", func(context.Context, jobs.Job) error { close(started); <-release; return nil })
	id := enqueue(t, api, "deaf")
	rctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { _ = w.Run(rctx); close(done) }()
	<-started
	cancel()
	begin := time.Now()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return although the handler ignores its context")
	}
	if d := time.Since(begin); d > 5*time.Second {
		t.Fatalf("Run took %v", d)
	}
	if r, _ := get(t, owner, id); r.State != "running" {
		t.Fatalf("abandoned job: %+v", r)
	}
}
