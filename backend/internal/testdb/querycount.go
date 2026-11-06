package testdb

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// QueryCounter counts the statements sent on a pool (the N+1 check: a
// handler's count must not grow with the rows it reads).
type QueryCounter struct{ n atomic.Int64 }

// TraceQueryStart implements pgx.QueryTracer.
func (c *QueryCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.n.Add(1)
	return ctx
}

// TraceQueryEnd implements pgx.QueryTracer.
func (c *QueryCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// Count returns the statements sent so far.
func (c *QueryCounter) Count() int64 { return c.n.Load() }

// Counting opens a second pool like p (same database and role) whose
// statements c counts, closed at cleanup.
func Counting(t testing.TB, p *pgxpool.Pool) (*pgxpool.Pool, *QueryCounter) {
	t.Helper()
	c := &QueryCounter{}
	cfg := p.Config()
	cfg.ConnConfig.Tracer = c
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatalf("open counting pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool, c
}
