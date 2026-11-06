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
func releaseCourseFiles(ctx context.Context, q *dbq.Queries, a auth.Actor, course uuid.UUID, candidates []uuid.UUID) error {
	if len(candidates) == 0 {
		return nil
	}
	unused, err := q.UnusedCourseFiles(ctx, dbq.UnusedCourseFilesParams{CourseID: course, OwnerID: a.AccountID, Ids: candidates})
	if err != nil {
		return err
	}
	for _, id := range unused {
		if n, err := q.UnlinkCourseFile(ctx, dbq.UnlinkCourseFileParams{CourseID: course, OwnerID: a.AccountID, FileID: id}); err != nil || n == 0 {
			return err
		}
		left, err := q.ReleaseProfessorFile(ctx, dbq.ReleaseProfessorFileParams{ID: id, OwnerID: a.AccountID})
		if err != nil {
			return err
		}
		deleted := false
		if left.RefCount == 0 {
			n, err := q.DeleteProfessorFile(ctx, dbq.DeleteProfessorFileParams{ID: id, OwnerID: a.AccountID})
			if err != nil {
				return err
			}
			if n > 0 {
				deleted = true
				// jobs.Enqueue's insert, through this transaction's queries.
				payload, err := json.Marshal(files.DeleteObjectPayload{Key: left.ObjectKey})
				if err != nil {
					return err
				}
				if err := q.EnqueueJob(ctx, dbq.EnqueueJobParams{ID: db.NewID(), Kind: files.KindDeleteObject, Payload: payload,
					RunAt: time.Now(), MaxAttempts: int32(jobs.DefaultMaxAttempts)}); err != nil {
					return err
				}
			}
		}
		if err := audit.Platform(ctx, q, a, "course.file_removed", "course", course, map[string]any{"file": id, "deleted": deleted}); err != nil {
			return err
		}
	}
	return nil
}
