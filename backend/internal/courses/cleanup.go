package courses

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

const (
	// OrphanGrace is how long a course file nothing uses is kept: an image
	// uploaded into a page or the syllabus that is still being written (owner,
	// Round 102: never saved, it is cleaned up after this).
	OrphanGrace = 24 * time.Hour
	// CleanEvery is the sweeper's period for the cleanup.
	CleanEvery = time.Hour
	cleanBatch = 200
)

// CleanOrphanFiles is the sweeper's task: course files nothing uses for
// OrphanGrace go. An orphan link (an image uploaded and never saved) is
// released like any unused file (its row deleted and its object queued for
// deletion once no course uses it); an upload signed but never confirmed is
// deleted, its object queued too. Each in its owner's scope; the first error
// is returned after trying every one.
func (s *Service) CleanOrphanFiles(ctx context.Context) error {
	before := time.Now().Add(-OrphanGrace)
	var orphans []dbq.OrphanCourseFilesRow
	var unconfirmed []dbq.UnconfirmedCourseFilesRow
	if err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) (err error) {
		q := dbq.New(tx)
		if orphans, err = q.OrphanCourseFiles(ctx, dbq.OrphanCourseFilesParams{Before: before, Lim: cleanBatch}); err != nil {
			return err
		}
		unconfirmed, err = q.UnconfirmedCourseFiles(ctx, dbq.UnconfirmedCourseFilesParams{Before: before, Lim: cleanBatch})
		return err
	}); err != nil {
		return err
	}
	var first error
	fail := func(err error, msg string, args ...any) {
		slog.ErrorContext(ctx, "courses: "+msg, append(args, "err", err)...)
		if first == nil {
			first = err
		}
	}
	owner := func(id uuid.UUID) db.Scope { return db.Scope{AccountID: id, Role: db.RoleProfessor} }
	for _, o := range orphans {
		err := db.InTx(ctx, s.pool, owner(o.OwnerID), func(tx pgx.Tx) error {
			q := dbq.New(tx)
			// The course's lock, as every write to its items and texts takes.
			if _, err := q.GetCourseForUpdate(ctx, dbq.GetCourseForUpdateParams{ID: o.CourseID, OwnerID: o.OwnerID}); err != nil {
				return err
			}
			return release(ctx, q, o.OwnerID, nil, o.CourseID, []uuid.UUID{o.FileID})
		})
		if err != nil {
			fail(err, "orphan cleanup failed", "file", o.FileID)
		}
	}
	for _, u := range unconfirmed {
		err := db.InTx(ctx, s.pool, owner(u.OwnerID), func(tx pgx.Tx) error {
			q := dbq.New(tx)
			key, err := q.DeleteUnconfirmedCourseFile(ctx, dbq.DeleteUnconfirmedCourseFileParams{ID: u.FileID, OwnerID: u.OwnerID, Before: before})
			if errors.Is(err, pgx.ErrNoRows) {
				return nil // confirmed meanwhile
			} else if err != nil {
				return err
			}
			if err := enqueueDelete(ctx, q, key); err != nil {
				return err
			}
			return audit.System(ctx, q, "course.upload_abandoned", "file", u.FileID, nil)
		})
		if err != nil {
			fail(err, "unconfirmed upload cleanup failed", "file", u.FileID)
		}
	}
	if n := len(orphans) + len(unconfirmed); n > 0 {
		slog.InfoContext(ctx, "courses: cleaned unused course files", "orphans", len(orphans), "unconfirmed", len(unconfirmed))
	}
	return first
}
