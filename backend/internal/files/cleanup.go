package files

// Unreferenced org files (M3-T19e): an org file nothing points to any more
// (a replaced logo or profile photo; a roster, a justification's file or a
// feedback screenshot uploaded and never used) is deleted after
// UnreferencedGrace, and its object leaves the bucket through
// files.delete_object, queued in the same transaction. Professors' course
// files have their own cleanup (courses.clean_orphan_files). Spec:
// docs/specs/files.md (Unreferenced org files).

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
)

const (
	// UnreferencedGrace is how long an org file nothing points to is kept:
	// an upload is signed before the form that uses it is sent.
	UnreferencedGrace = 24 * time.Hour
	// CleanEvery is the sweeper's period for the cleanup.
	CleanEvery = time.Hour
	cleanBatch = 500
)

// CleanUnreferenced is the sweeper task: each unreferenced org file older
// than the grace is deleted in its org's scope, its own transaction. It
// returns the first error after trying every file.
func (s *Service) CleanUnreferenced(ctx context.Context) error {
	before := time.Now().Add(-UnreferencedGrace)
	var due []dbq.UnreferencedOrgFilesRow
	if err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) (err error) {
		due, err = dbq.New(tx).UnreferencedOrgFiles(ctx, dbq.UnreferencedOrgFilesParams{Before: before, Lim: cleanBatch})
		return err
	}); err != nil {
		return err
	}
	var first error
	removed := 0
	for _, d := range due {
		if err := ctx.Err(); err != nil {
			return err // shutting down
		}
		gone := false
		err := db.InTx(ctx, s.pool, db.Scope{OrgID: d.OrgID}, func(tx pgx.Tx) error {
			q := dbq.New(tx)
			key, err := q.DeleteUnreferencedFile(ctx, dbq.DeleteUnreferencedFileParams{ID: d.ID, OrgID: d.OrgID, Before: before})
			if err != nil || key == "" {
				return err // kept: taken meanwhile
			}
			if _, err := jobs.Enqueue(ctx, tx, KindDeleteObject, DeleteObjectPayload{Key: key}); err != nil {
				return err
			}
			gone = true
			return audit.OrgSystem(ctx, q, d.OrgID, "file.removed", "file", d.ID, map[string]any{"reason": "unreferenced"})
		})
		if err == nil && gone {
			removed++
		}
		if err != nil {
			slog.ErrorContext(ctx, "files: removing an unreferenced file failed", "file", d.ID, "err", err)
			if first == nil {
				first = err
			}
		}
	}
	if removed > 0 {
		slog.InfoContext(ctx, "files: unreferenced files removed", "count", removed)
	}
	return first
}
