package auth

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// PurgeExpiredSessions deletes sessions past their expiry. They are already
// refused at lookup (expires_at is checked), so this only frees rows; the
// sweeper runs it hourly. sessions has no RLS, so an empty scope suffices.
func (s *Service) PurgeExpiredSessions(ctx context.Context) error {
	var n int64
	err := db.InTx(ctx, s.pool, db.Scope{}, func(tx pgx.Tx) (err error) {
		q := dbq.New(tx)
		if n, err = q.DeleteExpiredSessions(ctx, s.now()); err != nil {
			return err
		}
		// Reset links a day past their expiry: nothing reads them any more.
		_, err = q.DeleteOldPasswordResets(ctx, s.now().Add(-24*time.Hour))
		if err != nil {
			return err
		}
		_, err = q.DeleteOldEmailVerifications(ctx, s.now().Add(-24*time.Hour))
		return err
	})
	if err == nil && n > 0 {
		slog.InfoContext(ctx, "auth: purged expired sessions", "count", n)
	}
	return err
}
