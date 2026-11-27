package datarights

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

const (
	// Grace is how long a pending deletion waits; signing in or resetting
	// the password meanwhile cancels the student's own one. The purge
	// function checks the same 7 days (and a minute) on the database's
	// clock. No route asks for a deletion while the data requests are
	// withdrawn (DR-T03s); one already pending keeps these rules.
	Grace = auth.DeletionGrace
	// PurgeEvery is the sweeper's period for due deletions.
	PurgeEvery = 10 * time.Minute
	purgeBatch = 50
)

// PurgeDue is the sweeper's task: every student whose Grace is over is
// purged, each on its own: their files' objects leave the storage first
// (a retry finds them gone), then app_purge_student removes the rest in one
// transaction. It returns the first error after trying every one.
func (s *Service) PurgeDue(ctx context.Context) error {
	var due []dbq.DueStudentDeletionsRow
	if err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) (err error) {
		due, err = dbq.New(tx).DueStudentDeletions(ctx, purgeBatch)
		return err
	}); err != nil {
		return err
	}
	var first error
	for _, d := range due {
		if err := s.purge(ctx, d.ID, d.OrgID); err != nil {
			slog.ErrorContext(ctx, "datarights: purge failed", "account", d.ID, "err", err)
			if first == nil {
				first = err
			}
		}
	}
	return first
}

func (s *Service) purge(ctx context.Context, id, org uuid.UUID) error {
	var keys []string
	if err := db.InTx(ctx, s.pool, db.Scope{OrgID: org, ReadOnly: true}, func(tx pgx.Tx) (err error) {
		keys, err = dbq.New(tx).StudentFileKeys(ctx, dbq.StudentFileKeysParams{AccountID: id, OrgID: &org})
		return err
	}); err != nil {
		return err
	}
	if len(keys) > 0 && s.store == nil {
		return errors.New("datarights: files to remove but no storage configured")
	}
	for _, k := range keys {
		if err := s.store.Delete(ctx, k); err != nil {
			return err
		}
	}
	var former uuid.UUID
	if err := db.InTx(ctx, s.pool, db.Scope{OrgID: org}, func(tx pgx.Tx) (err error) {
		former, err = dbq.New(tx).PurgeStudent(ctx, id)
		return err
	}); err != nil {
		return err
	}
	if former != uuid.Nil {
		slog.InfoContext(ctx, "datarights: student purged", "former", former, "files", len(keys))
	}
	return nil
}
