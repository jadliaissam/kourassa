package main

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
	"github.com/jadliaissam/kourassa/backend/internal/sweeper"
)

const (
	// deadJobRetention is how long dead jobs (and their payloads) are kept for
	// inspection before the sweeper deletes them.
	deadJobRetention = 30 * 24 * time.Hour
)

// background is the job worker and the sweeper, running next to the HTTP
// server in the API process on the request pool.
type background struct {
	worker  *jobs.Worker
	sweeper *sweeper.Sweeper
}

// newBackground registers the job handlers and the sweeper tasks.
// lockPoolConns is the size of the sweeper's lock pool: one connection per
// task that may run at once.
const lockPoolConns = sweeper.DefaultMaxConcurrent

// openLockPool opens the small pool for the sweeper's advisory locks, as the
// same restricted user as the request pool.
func openLockPool(ctx context.Context, cfg config.Config) (*pgxpool.Pool, error) {
	url := cfg.DatabaseURL
	if cfg.APIDatabaseURL != "" {
		url = cfg.APIDatabaseURL
	}
	p, err := db.Open(url, lockPoolConns)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	if err := db.WaitReady(ctx, p, dbReadyTimeout); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

func newBackground(pool, lockPool *pgxpool.Pool, m mailer.Mailer, authn *auth.Service, hub *realtime.Hub) (*background, error) {
	w := jobs.NewWorker(pool, jobs.Options{})
	w.Register(mailer.KindSendEmail, mailer.Handler(m))

	// PGLocker makes each task single-run across API replicas; its connections
	// come from lockPool, at most MaxConcurrent of them.
	s := sweeper.New(sweeper.Options{Locker: sweeper.PGLocker{Pool: lockPool}, MaxConcurrent: lockPoolConns})
	for _, t := range []sweeper.Task{
		{Name: "sessions.purge_expired", Interval: time.Hour, Run: authn.PurgeExpiredSessions},
		{Name: "jobs.bury_expired", Interval: time.Minute, Run: func(ctx context.Context) error {
			n, err := jobs.BuryExpired(ctx, pool, time.Now())
			if n > 0 {
				slog.WarnContext(ctx, "jobs: lease expired during the last attempt, marked dead", "count", n)
			}
			return err
		}},
		{Name: "ws.dedupe_prune", Interval: time.Hour, Run: hub.PruneDedupe},
		{Name: "jobs.prune_dead", Interval: time.Hour, Run: func(ctx context.Context) error {
			n, err := jobs.PruneDead(ctx, pool, time.Now().Add(-deadJobRetention))
			if n > 0 {
				slog.InfoContext(ctx, "jobs: pruned dead jobs", "count", n)
			}
			return err
		}},
	} {
		if err := s.Register(t); err != nil {
			return nil, fmt.Errorf("sweeper: %w", err)
		}
	}
	return &background{worker: w, sweeper: s}, nil
}

// start runs the worker and the sweeper until ctx ends. The returned channel
// closes once both have stopped (the worker lets in-flight jobs finish for up
// to its shutdown grace first).
func (b *background) start(ctx context.Context) <-chan struct{} {
	var wg sync.WaitGroup
	wg.Go(func() { _ = b.worker.Run(ctx) })
	wg.Go(func() { _ = b.sweeper.Run(ctx) })
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	return done
}
