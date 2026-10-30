package sweeper

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

var ctx = context.Background()

var t0 = time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)

func counter(n *atomic.Int32) func(context.Context) error {
	return func(context.Context) error { n.Add(1); return nil }
}

func TestRegisterValidation(t *testing.T) {
	s := New(Options{})
	ok := func(context.Context) error { return nil }
	for name, task := range map[string]Task{
		"no name":      {Interval: time.Second, Run: ok},
		"no run":       {Name: "a", Interval: time.Second},
		"no interval":  {Name: "a", Run: ok},
		"neg interval": {Name: "a", Interval: -time.Second, Run: ok},
	} {
		if err := s.Register(task); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := s.Register(Task{Name: "a", Interval: time.Second, Run: ok}); err != nil {
		t.Fatal(err)
	}
	if err := s.Register(Task{Name: "a", Interval: time.Second, Run: ok}); err == nil || !strings.Contains(err.Error(), "already") {
		t.Errorf("duplicate name: %v", err)
	}
}

func TestTickIsAtMostOneSecond(t *testing.T) {
	for _, in := range []time.Duration{0, -1, time.Minute, time.Second + 1} {
		if got := New(Options{Tick: in}).opts.Tick; got != MaxTick {
			t.Errorf("Tick %v became %v", in, got)
		}
	}
	if got := New(Options{Tick: 50 * time.Millisecond}).opts.Tick; got != 50*time.Millisecond {
		t.Errorf("a short tick was changed to %v", got)
	}
}

// Each task runs on its own interval: first on the first tick, then no sooner
// than Interval after the previous start.
func TestTasksRunOnTheirInterval(t *testing.T) {
	s := New(Options{})
	var fast, slow atomic.Int32
	_ = s.Register(Task{Name: "fast", Interval: time.Second, Run: counter(&fast)})
	_ = s.Register(Task{Name: "slow", Interval: 5 * time.Second, Run: counter(&slow)})
	for i := range 11 { // t0 .. t0+10s, one tick a second
		s.tick(ctx, t0.Add(time.Duration(i)*time.Second))
		s.wg.Wait()
	}
	if fast.Load() != 11 || slow.Load() != 3 { // slow at 0s, 5s, 10s
		t.Fatalf("fast %d (want 11), slow %d (want 3)", fast.Load(), slow.Load())
	}
	s.tick(ctx, t0.Add(10*time.Second+500*time.Millisecond)) // nothing due
	s.wg.Wait()
	if fast.Load() != 11 {
		t.Fatalf("task ran before its interval: %d", fast.Load())
	}
}

// A task that is still running is skipped, not started twice and not queued.
func TestNoOverlap(t *testing.T) {
	s := New(Options{})
	var started atomic.Int32
	release := make(chan struct{})
	_ = s.Register(Task{Name: "slow", Interval: time.Second, Run: func(context.Context) error {
		started.Add(1)
		<-release
		return nil
	}})
	for i := range 5 {
		s.tick(ctx, t0.Add(time.Duration(i)*time.Second))
	}
	if started.Load() > 1 {
		t.Fatalf("started %d times while the first run was still going", started.Load())
	}
	close(release)
	s.wg.Wait()
	if started.Load() != 1 {
		t.Fatalf("started %d times, want 1", started.Load())
	}
	s.tick(ctx, t0.Add(6*time.Second)) // finished: runs again, once
	s.wg.Wait()
	if started.Load() != 2 {
		t.Fatalf("after the run finished: started %d, want 2", started.Load())
	}
}

func TestPanicAndErrorDoNotStopTheSweeper(t *testing.T) {
	s := New(Options{MaxConcurrent: 3})
	var panics, errs, ok atomic.Int32
	_ = s.Register(Task{Name: "panics", Interval: time.Second, Run: func(context.Context) error { panics.Add(1); panic("boom") }})
	_ = s.Register(Task{Name: "errors", Interval: time.Second, Run: func(context.Context) error { errs.Add(1); return errors.New("failed") }})
	_ = s.Register(Task{Name: "ok", Interval: time.Second, Run: counter(&ok)})
	for i := range 3 {
		s.tick(ctx, t0.Add(time.Duration(i)*time.Second))
		s.wg.Wait()
	}
	if panics.Load() != 3 || errs.Load() != 3 || ok.Load() != 3 {
		t.Fatalf("panics %d, errors %d, ok %d; want 3 each", panics.Load(), errs.Load(), ok.Load())
	}
}

func TestTaskTimeout(t *testing.T) {
	s := New(Options{})
	got := make(chan error, 1)
	_ = s.Register(Task{Name: "hang", Interval: time.Second, Timeout: 20 * time.Millisecond, Run: func(c context.Context) error {
		<-c.Done()
		got <- c.Err()
		return c.Err()
	}})
	s.tick(ctx, t0)
	s.wg.Wait()
	if err := <-got; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("task context ended with %v", err)
	}
}

// Run with a real ticker: tasks fire repeatedly, and cancel waits for the
// task in flight.
func TestRunTicksAndStops(t *testing.T) {
	s := New(Options{Tick: 5 * time.Millisecond})
	var n atomic.Int32
	_ = s.Register(Task{Name: "t", Interval: 10 * time.Millisecond, Run: counter(&n)})
	inflight := make(chan struct{})
	finished := make(chan struct{})
	_ = s.Register(Task{Name: "w", Interval: time.Hour, Run: func(c context.Context) error {
		close(inflight)
		<-c.Done()
		time.Sleep(30 * time.Millisecond) // winds down after cancel
		close(finished)
		return nil
	}})
	rctx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- s.Run(rctx) }()
	<-inflight
	time.Sleep(100 * time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	select {
	case <-finished:
	default:
		t.Fatal("Run returned before the running task finished")
	}
	if got := n.Load(); got < 3 || got > 25 {
		t.Fatalf("task ran %d times in ~100ms at a 10ms interval", got)
	}
	before := n.Load()
	time.Sleep(50 * time.Millisecond)
	if n.Load() != before {
		t.Fatal("task kept running after Run returned")
	}
}

func TestPGLocker(t *testing.T) {
	pool := testdb.New(t)
	a, b := PGLocker{pool}, PGLocker{pool}
	unlock, ok, err := a.TryLock(ctx, "job")
	if err != nil || !ok {
		t.Fatalf("first lock: ok %v err %v", ok, err)
	}
	if _, ok, err := b.TryLock(ctx, "job"); err != nil || ok {
		t.Fatalf("second holder got the lock: ok %v err %v", ok, err)
	}
	if u, ok, err := b.TryLock(ctx, "other"); err != nil || !ok {
		t.Fatalf("a different name is blocked: ok %v err %v", ok, err)
	} else {
		u()
	}
	unlock()
	u, ok, err := b.TryLock(ctx, "job")
	if err != nil || !ok {
		t.Fatalf("lock not released: ok %v err %v", ok, err)
	}
	u()
}

// countingLocker signals after every TryLock attempt, so a test knows when
// both replicas have tried without sleeping.
type countingLocker struct {
	Locker
	tried chan struct{}
}

func (l countingLocker) TryLock(ctx context.Context, name string) (func(), bool, error) {
	unlock, ok, err := l.Locker.TryLock(ctx, name)
	l.tried <- struct{}{}
	return unlock, ok, err
}

// Two replicas (two sweepers on one database) never run a task at once.
func TestTwoReplicasRunATaskOnce(t *testing.T) {
	pool := testdb.New(t)
	var running, max, runs atomic.Int32
	release := make(chan struct{})
	task := Task{Name: "once", Interval: time.Second, Run: func(context.Context) error {
		runs.Add(1)
		raise(&max, running.Add(1))
		<-release
		running.Add(-1)
		return nil
	}}
	tried := make(chan struct{}, 2)
	a := New(Options{Locker: countingLocker{PGLocker{pool}, tried}})
	b := New(Options{Locker: countingLocker{PGLocker{pool}, tried}})
	_ = a.Register(task)
	_ = b.Register(task)
	a.tick(ctx, t0)
	b.tick(ctx, t0)
	for range 2 { // both replicas have attempted the lock (one got it, one skipped)
		select {
		case <-tried:
		case <-time.After(10 * time.Second):
			t.Fatal("a replica never tried the lock")
		}
	}
	close(release)
	a.wg.Wait()
	b.wg.Wait()
	if runs.Load() != 1 || max.Load() != 1 {
		t.Fatalf("task ran %d times, %d at once; want 1", runs.Load(), max.Load())
	}
}

// At most MaxConcurrent tasks run at once; the others stay due and start when
// a slot frees up.
func TestConcurrencyIsCapped(t *testing.T) {
	s := New(Options{MaxConcurrent: 2})
	var running, max, runs atomic.Int32
	gate := make(chan struct{})
	for _, name := range []string{"a", "b", "c", "d"} {
		_ = s.Register(Task{Name: name, Interval: time.Hour, Run: func(context.Context) error {
			runs.Add(1)
			raise(&max, running.Add(1))
			<-gate
			running.Add(-1)
			return nil
		}})
	}
	s.tick(ctx, t0)
	s.tick(ctx, t0.Add(time.Second))
	// Both started tasks have recorded themselves once max reaches 2.
	for deadline := time.Now().Add(5 * time.Second); max.Load() < 2 && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	if runs.Load() != 2 || max.Load() != 2 {
		t.Fatalf("%d started, %d at once; want 2", runs.Load(), max.Load())
	}
	close(gate) // all runs finish at once from here on
	s.wg.Wait()
	s.tick(ctx, t0.Add(2*time.Second))
	s.wg.Wait()
	s.tick(ctx, t0.Add(3*time.Second))
	s.wg.Wait()
	if runs.Load() != 4 || max.Load() > 2 {
		t.Fatalf("%d runs, max %d at once; want 4 runs, never above 2", runs.Load(), max.Load())
	}
	if New(Options{}).opts.MaxConcurrent != DefaultMaxConcurrent {
		t.Error("default cap not applied")
	}
}

// raise sets max to n if n is larger. A CAS loop: a plain load-then-store
// lets a smaller value win when two tasks start together.
func raise(max *atomic.Int32, n int32) {
	for {
		m := max.Load()
		if n <= m || max.CompareAndSwap(m, n) {
			return
		}
	}
}
