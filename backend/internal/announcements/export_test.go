package announcements

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// PublishNow runs the publication of one announcement in org's scope, as
// the sweeper does after its look-up (tests: the look-up and an archive
// racing).
func PublishNow(ctx context.Context, pool *pgxpool.Pool, org, id uuid.UUID, now time.Time) (published bool, err error) {
	err = db.InTx(ctx, pool, db.Scope{OrgID: org}, func(tx pgx.Tx) error {
		published, err = publish(ctx, dbq.New(tx), org, id, now, uuid.Nil)
		return err
	})
	return published, err
}
