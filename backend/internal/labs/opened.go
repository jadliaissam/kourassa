package labs

// The lab.opened notification (M7-T01c): a lab's students are told once,
// when they first see it open: opened by hand (a normal lab with no opening
// date or one past, a live lab whose session is open), its opening date
// coming (the sweeper, AnnounceOpenings), its date moved into the past, or
// its session opening (attendance's open). labs.opened_notified_at keeps it
// to one. A live lab whose session has a group tells that group only. Spec:
// docs/specs/notifications.md.

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
)

// AnnounceOpeningsEvery is the sweeper task's interval (a normal lab whose
// opening date comes).
const AnnounceOpeningsEvery = 30 * time.Second

const openingBatch = 200

// NotifyOpened writes the lab's lab.opened notifications when its students
// see it now and were not told yet (nothing otherwise), in q's transaction,
// for the active students of its class (its session's group), never by
// (uuid.Nil: none). It returns the recipients: the caller emits
// notify.Tell last, after its class: events.
func NotifyOpened(ctx context.Context, q *dbq.Queries, org, lab uuid.UUID, now time.Time, by uuid.UUID) ([]uuid.UUID, error) {
	n, err := q.ClaimLabOpening(ctx, dbq.ClaimLabOpeningParams{Now: now, ID: lab, OrgID: org})
	if err != nil || n == 0 {
		return nil, err
	}
	x, err := q.LabNotice(ctx, dbq.LabNoticeParams{ID: lab, OrgID: org})
	if err != nil {
		return nil, err
	}
	return notify.ClassStudents(ctx, q, org, x.ClassID, x.GroupID, notify.LabOpened,
		map[string]any{"class": x.ClassID, "class_title": x.ClassTitle, "lab": lab, "lab_title": x.Title}, by)
}

// AnnounceOpenings is the sweeper task: the open normal labs whose opening
// date came are told to their students, once, each in its org's scope and
// its own transaction; the class's badge is told too (lab.opened on the
// class topic). It returns the first error after trying every lab.
func (s *Service) AnnounceOpenings(ctx context.Context) error {
	now := s.now()
	var due []dbq.DueLabOpeningsRow
	if err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) (err error) {
		due, err = dbq.New(tx).DueLabOpenings(ctx, dbq.DueLabOpeningsParams{Now: now, Lim: openingBatch})
		return err
	}); err != nil {
		return err
	}
	var first error
	for _, d := range due {
		err := db.InTx(ctx, s.pool, db.Scope{OrgID: d.OrgID}, func(tx pgx.Tx) error {
			q := dbq.New(tx)
			// The lab's row, so a close by hand waits (or is seen).
			if _, err := q.LockLab(ctx, dbq.LockLabParams{ID: d.ID, ClassID: d.ClassID, OrgID: d.OrgID}); err != nil {
				return err
			}
			told, err := NotifyOpened(ctx, q, d.OrgID, d.ID, now, uuid.Nil)
			if err != nil || told == nil {
				return err
			}
			// Last: the class: topic, then the students' user: topics.
			if err := announce(ctx, q, d.ClassID, d.ID, Open); err != nil {
				return err
			}
			return notify.Tell(ctx, q, told, notify.LabOpened)
		})
		if err != nil {
			slog.ErrorContext(ctx, "labs: announcing an opening failed", "lab", d.ID, "err", err)
			if first == nil {
				first = err
			}
		}
	}
	return first
}
