package quizzes

// A deactivated professor's open quizzes close (M3-T19b): the sweeper task
// quizzes.close_inactive_owners finds the quizzes open now in classes whose
// owner is disabled or being deleted, and closes each as a close by hand
// does (closeNow): the attempts in progress end now, or after their
// extension (a student's extension is kept: usually an accommodation), and attempts.submit_due submits them. A quiz that opens while
// its owner is inactive is closed at the next run. Reactivating the
// professor reopens nothing. Spec: docs/specs/quizzes.md (A deactivated
// professor).

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// CloseInactiveEvery is the task's interval: a deactivated professor's open
// quiz closes at most this long after the deactivation (or its opening).
const CloseInactiveEvery = 5 * time.Second

const closeInactiveBatch = 200

// CloseInactiveOwners is the sweeper task. Each quiz is closed in its own
// transaction, in its org's scope; it returns the first error after trying
// every one.
func (s *Service) CloseInactiveOwners(ctx context.Context) error {
	now := s.now()
	var due []dbq.QuizzesOfInactiveOwnersRow
	if err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) (err error) {
		due, err = dbq.New(tx).QuizzesOfInactiveOwners(ctx, dbq.QuizzesOfInactiveOwnersParams{Now: now, Lim: closeInactiveBatch})
		return err
	}); err != nil {
		return err
	}
	var first error
	for _, d := range due {
		if err := s.closeInactive(ctx, d, now); err != nil {
			slog.ErrorContext(ctx, "quizzes: closing a deactivated professor's quiz failed", "quiz", d.ID, "err", err)
			if first == nil {
				first = err
			}
		}
	}
	return first
}

func (s *Service) closeInactive(ctx context.Context, d dbq.QuizzesOfInactiveOwnersRow, now time.Time) error {
	var after []func()
	ctx = context.WithValue(ctx, afterKey{}, &after)
	err := db.InTx(ctx, s.pool, db.Scope{OrgID: d.OrgID}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if _, err := q.LockQuiz(ctx, dbq.LockQuizParams{ID: d.ID, ClassID: d.ClassID, OrgID: d.OrgID}); err != nil {
			return err
		}
		x, err := q.GetQuiz(ctx, dbq.GetQuizParams{ID: d.ID, ClassID: d.ClassID, OrgID: d.OrgID})
		if err != nil {
			return err
		}
		// Closed meanwhile (by hand, or by its clock): nothing to do.
		if Effective(x.State, x.OpensAt, x.ClosesAt, now) != Open {
			return nil
		}
		moved, err := closeNow(ctx, q, x, now)
		if err != nil {
			return err
		}
		if err := audit.OrgSystem(ctx, q, x.OrgID, "quiz.close", "assessment", x.ID, map[string]any{"reason": "owner_inactive", "attempts": len(moved)}); err != nil {
			return err
		}
		if err := announce(ctx, q, x.OrgID, x.ClassID, x.ID, "closed", now, uuid.Nil); err != nil {
			return err
		}
		if err := tellStudents(ctx, q, moved); err != nil {
			return err
		}
		s.pushMoved(ctx, x.ID, moved, nil)
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // deleted meanwhile
	}
	if err != nil {
		return err
	}
	for _, f := range after {
		f()
	}
	return nil
}
