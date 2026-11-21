package chat

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// ErrRolledBack is what StoreThenRollBack returns after a successful store.
var ErrRolledBack = errors.New("rolled back")

// StoreThenRollBack runs a send's store in a transaction that then fails
// (tests: the message and its event leave together).
func (s *Service) StoreThenRollBack(ctx context.Context, pool *pgxpool.Pool, a auth.Actor, channel uuid.UUID, clientID, body string) error {
	return db.InTx(ctx, pool, a.Scope(), func(tx pgx.Tx) error {
		if _, _, _, err := s.store(ctx, dbq.New(tx), a, channel, clientID, body, attachment{}, nil); err != nil {
			return err
		}
		return ErrRolledBack
	})
}

// StoreFile runs a send's store, committed, with file as an attachment
// that passed the checks before the transaction (tests: the in-transaction
// refusals of a file changed since).
func (s *Service) StoreFile(ctx context.Context, pool *pgxpool.Pool, a auth.Actor, channel uuid.UUID, clientID string, file uuid.UUID) (Message, time.Duration, error) {
	var (
		m    Message
		wait time.Duration
	)
	err := db.InTx(ctx, pool, a.Scope(), func(tx pgx.Tx) (err error) {
		m, _, wait, err = s.store(ctx, dbq.New(tx), a, channel, clientID, "", attachment{file: &dbq.File{ID: file}}, nil)
		return err
	})
	return m, wait, err
}

// NextID is nextID (tests).
var NextID = nextID
