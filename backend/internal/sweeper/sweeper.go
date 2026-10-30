// Package sweeper runs registered housekeeping and timed tasks (expired
// sessions, dead-job pruning, later: attendance auto-close, quiz deadlines) in
// one goroutine that ticks at most once a second (docs/specs/jobs.md).
//
// Each task has its own interval. A task never overlaps itself, a panic or an
// error in one task does not stop the others, and, with a Locker, a task runs
// on at most one API replica at a time. Tasks must be idempotent: after a
// restart, or with several replicas, a task can run more often than its
// interval.
package sweeper

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"
)

const (
	// MaxTick is the longest tick: the finest precision tasks can rely on.
	MaxTick = time.Second
	// DefaultTimeout bounds one run of a task that sets no Timeout.
	DefaultTimeout = time.Minute
	// DefaultMaxConcurrent caps tasks running at once. Each running task may
	// hold a lock connection and a database transaction, so the cap bounds how
	// many connections the sweeper can take (docs/specs/jobs.md).
	DefaultMaxConcurrent = 2
	// logEvery rate-limits repeated failure logs of one task, so a task that
	// fails every second (database down) does not flood the log.
	logEvery = time.Minute
)

// Task is a timed task. Run gets a context that ends at Timeout, or when the
// sweeper stops.
type Task struct {
	Name     string        // unique, also the key of the cross-replica lock
	Interval time.Duration // minimum time between starts
	Timeout  time.Duration // default DefaultTimeout
	Run      func(ctx context.Context) error
}

// Locker gives a task cross-replica mutual exclusion: TryLock reports ok=false
// when another holder has the named lock. unlock must be called when ok.
type Locker interface {
	TryLock(ctx context.Context, name string) (unlock func(), ok bool, err error)
}

// Options tunes a Sweeper.
type Options struct {
	Tick          time.Duration    // default and maximum MaxTick
	Locker        Locker           // nil: tasks are exclusive within this process only
	MaxConcurrent int              // tasks running at once; default DefaultMaxConcurrent. A due task waits for a free slot.
	Now           func() time.Time // clock (tests)
}

type state struct {
	Task
	next       time.Time
	running    bool
	lastLogged time.Time
	suppressed int
}

// Sweeper runs the registered tasks. Register before Run.
type Sweeper struct {
	opts Options
	mu   sync.Mutex
	// tasks keeps registration order, so due tasks start in a stable order.
	tasks  []*state
	active int // tasks running now
	wg     sync.WaitGroup
}

// New returns a sweeper.
func New(opts Options) *Sweeper {
	if opts.Tick <= 0 || opts.Tick > MaxTick {
		opts.Tick = MaxTick
	}
	if opts.MaxConcurrent <= 0 {
		opts.MaxConcurrent = DefaultMaxConcurrent
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Sweeper{opts: opts}
}

// Register adds a task. Its first run is on the first tick after Run starts.
func (s *Sweeper) Register(t Task) error {
	switch {
	case t.Name == "":
		return errors.New("sweeper: task needs a name")
	case t.Run == nil:
		return fmt.Errorf("sweeper: task %q has no Run", t.Name)
	case t.Interval <= 0:
		return fmt.Errorf("sweeper: task %q needs a positive interval", t.Name)
	}
	if t.Timeout <= 0 {
		t.Timeout = DefaultTimeout
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.tasks {
		if x.Name == t.Name {
			return fmt.Errorf("sweeper: task %q is already registered", t.Name)
		}
	}
	s.tasks = append(s.tasks, &state{Task: t})
	return nil
}

// Run ticks until ctx ends, then waits for running tasks (their context is
// cancelled with ctx). It returns nil.
func (s *Sweeper) Run(ctx context.Context) error {
	tk := time.NewTicker(s.opts.Tick)
	defer tk.Stop()
	for {
		s.tick(ctx, s.opts.Now())
		select {
		case <-ctx.Done():
			s.wg.Wait()
			return nil
		case <-tk.C:
		}
	}
}

// tick starts every task that is due and not still running.
func (s *Sweeper) tick(ctx context.Context, now time.Time) {
	if ctx.Err() != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.tasks {
		if t.running || now.Before(t.next) {
			continue // not due, or the previous run is still going: skip this tick
		}
		if s.active >= s.opts.MaxConcurrent {
			break // no free slot: the task stays due and starts on a later tick
		}
		t.running = true
		s.active++
		t.next = now.Add(t.Interval)
		s.wg.Go(func() { s.runTask(ctx, t) })
	}
}

func (s *Sweeper) runTask(ctx context.Context, t *state) {
	defer func() {
		s.mu.Lock()
		t.running = false
		s.active--
		s.mu.Unlock()
	}()
	tctx, cancel := context.WithTimeout(ctx, t.Timeout)
	defer cancel()
	if s.opts.Locker != nil {
		unlock, ok, err := s.opts.Locker.TryLock(tctx, t.Name)
		if err != nil {
			if ctx.Err() == nil { // not just shutdown cancelling the lock query
				s.fail(tctx, t, fmt.Errorf("lock: %w", err))
			}
			return
		}
		if !ok {
			return // another replica is running it
		}
		defer unlock()
	}
	if err := call(tctx, t.Run); err != nil && ctx.Err() == nil {
		s.fail(tctx, t, err)
	}
}

// call runs fn, turning a panic into an error.
func call(ctx context.Context, fn func(context.Context) error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			slog.ErrorContext(ctx, "sweeper: task panicked", "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return fn(ctx)
}

func (s *Sweeper) fail(ctx context.Context, t *state, err error) {
	now := s.opts.Now()
	s.mu.Lock()
	quiet := !t.lastLogged.IsZero() && now.Sub(t.lastLogged) < logEvery
	if quiet {
		t.suppressed++
	}
	suppressed := t.suppressed
	if !quiet {
		t.lastLogged, t.suppressed = now, 0
	}
	s.mu.Unlock()
	if !quiet {
		slog.ErrorContext(ctx, "sweeper: task failed", "task", t.Name, "err", err, "similar_suppressed", suppressed)
	}
}
