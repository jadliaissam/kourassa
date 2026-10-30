package sweeper

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// PGLocker is a Locker on Postgres session advisory locks: the lock lives on
// a pooled connection for the duration of the task, and Postgres drops it if
// that connection dies, so a crashed replica never keeps a task blocked. It
// needs no table or privilege.
type PGLocker struct{ Pool *pgxpool.Pool }

const lockKey = `hashtextextended('kourassa:sweeper:' || $1::text, 0)`

// TryLock implements Locker.
func (l PGLocker) TryLock(ctx context.Context, name string) (func(), bool, error) {
	conn, err := l.Pool.Acquire(ctx)
	if err != nil {
		return nil, false, err
	}
	var ok bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(`+lockKey+`)`, name).Scan(&ok); err != nil || !ok {
		conn.Release()
		return nil, false, err
	}
	return func() {
		uctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		var released bool
		if err := conn.QueryRow(uctx, `SELECT pg_advisory_unlock(`+lockKey+`)`, name).Scan(&released); err != nil || !released {
			// Closing the connection drops every session lock it holds.
			_ = conn.Hijack().Close(uctx)
			return
		}
		conn.Release()
	}, true, nil
}
