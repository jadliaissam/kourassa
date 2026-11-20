package courses

import (
	"context"
	"encoding/json"
	"regexp"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
)

var fileRef = regexp.MustCompile(`/app/files/([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})`)

// fileIDsIn returns the course files a Markdown text shows (its images).
func fileIDsIn(md string) []uuid.UUID {
	var out []uuid.UUID
	for _, m := range fileRef.FindAllStringSubmatch(md, -1) {
		if id, err := uuid.Parse(m[1]); err == nil {
			out = append(out, id)
		}
	}
	return out
}

// removedFrom returns the files before shows and after no longer does.
func removedFrom(before, after string) []uuid.UUID {
	keep := map[uuid.UUID]bool{}
	for _, id := range fileIDsIn(after) {
		keep[id] = true
	}
	var out []uuid.UUID
	for _, id := range fileIDsIn(before) {
		if !keep[id] {
			out = append(out, id)
		}
	}
	return out
}

// releaseCourseFiles lets the course go of the candidates it no longer uses
// (no item, no saved text shows them), in the caller's transaction: the
// course's link goes and the file's count drops; a file no course uses any
// more is deleted, and a job removes its object from the bucket (Round 102:
// deleting a file deletes the real file). Candidates come from saved text or
// deleted items only, so an image uploaded into an unsaved draft is never
// touched.
//
// Only the owner releases here: an edit collaborator cannot change the
// owner's files (M10-T04a, read-only to them under RLS), so a link their
// change leaves unused is released by the hourly cleanup
// (CleanOrphanFiles), in the owner's scope.
func releaseCourseFiles(ctx context.Context, q *dbq.Queries, a auth.Actor, c Access, candidates []uuid.UUID) error {
	if !c.IsOwner() {
		return nil
	}
	return release(ctx, q, c.Owner, &a, c.CourseID, candidates)
}

// release is releaseCourseFiles for owner; a nil actor is the sweeper's
// cleanup (audited without an actor).
func release(ctx context.Context, q *dbq.Queries, owner uuid.UUID, a *auth.Actor, course uuid.UUID, candidates []uuid.UUID) error {
	if len(candidates) == 0 {
		return nil
	}
	unused, err := q.UnusedCourseFiles(ctx, dbq.UnusedCourseFilesParams{CourseID: course, OwnerID: owner, Ids: candidates})
	if err != nil {
		return err
	}
	for _, id := range unused {
		if n, err := q.UnlinkCourseFile(ctx, dbq.UnlinkCourseFileParams{CourseID: course, OwnerID: owner, FileID: id}); err != nil || n == 0 {
			return err
		}
		left, err := q.ReleaseProfessorFile(ctx, dbq.ReleaseProfessorFileParams{ID: id, OwnerID: owner})
		if err != nil {
			return err
		}
		deleted := false
		if left.RefCount == 0 {
			n, err := q.DeleteProfessorFile(ctx, dbq.DeleteProfessorFileParams{ID: id, OwnerID: owner})
			if err != nil {
				return err
			}
			if n > 0 {
				deleted = true
				if err := enqueueDelete(ctx, q, left.ObjectKey); err != nil {
					return err
				}
			}
		}
		meta := map[string]any{"file": id, "deleted": deleted}
		if a != nil {
			err = audit.Platform(ctx, q, *a, "course.file_removed", "course", course, meta)
		} else {
			err = audit.System(ctx, q, "course.file_removed", "course", course, meta)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// enqueueDelete queues the removal of key from the bucket in q's
// transaction: jobs.Enqueue's insert, through these queries.
func enqueueDelete(ctx context.Context, q *dbq.Queries, key string) error {
	payload, err := json.Marshal(files.DeleteObjectPayload{Key: key})
	if err != nil {
		return err
	}
	return q.EnqueueJob(ctx, dbq.EnqueueJobParams{ID: db.NewID(), Kind: files.KindDeleteObject, Payload: payload,
		RunAt: time.Now(), MaxAttempts: int32(jobs.DefaultMaxAttempts)})
}
