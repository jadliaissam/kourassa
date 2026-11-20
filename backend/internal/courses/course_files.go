package courses

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// fileRoutes registers the course file routes (M2-T04): sign an upload,
// then confirm it once the browser has sent the bytes.
func (s *Service) fileRoutes(reg *authz.Registry) {
	reg.Handle("POST /app/courses/{id}/files", authz.Professor, s.course(needOwner, authz.Create, s.signFile))
	reg.Handle("POST /app/courses/{id}/files/{fid}/confirm", authz.Professor, s.confirmFile)
}

// signFile answers POST /app/courses/{id}/files {name, size, image?}: 201
// {file, upload}, the presigned PUT the browser sends the bytes with. An
// image (for a page) takes the raster types and 10 MB; a file the env
// limits (UPLOAD_MAX_BYTES, UPLOAD_TYPES). The file is the professor's
// (no org); confirm links it to the course.
func (s *Service) signFile(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	if s.files == nil {
		return files.ErrNotConfigured
	}
	var in struct {
		Name  string `json:"name"`
		Size  int64  `json:"size"`
		Image bool   `json:"image"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	id, err := courseID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if _, err := q.GetCourse(ctx, dbq.GetCourseParams{ID: id, OwnerID: ca.Owner}); err != nil {
		return notFoundIfNoRows(err)
	}
	signed, err := s.files.SignCourseFile(ctx, q, a.AccountID, in.Name, in.Size, in.Image)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, signed)
}

// confirmFile answers POST /app/courses/{id}/files/{fid}/confirm: the
// object is checked in the bucket (size and type as signed), marked
// uploaded, and linked to the course (files.ref_count counts the courses
// using it). 200 {file}. 409 upload_missing / upload_mismatch. Idempotent.
func (s *Service) confirmFile(w http.ResponseWriter, r *http.Request) error {
	if s.files == nil {
		return files.ErrNotConfigured
	}
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OwnedData, OwnerID: a.AccountID}, authz.Update); err != nil {
		return err
	}
	id, err := courseID(r)
	if err != nil {
		return err
	}
	fid, err := pathUUID(r, "fid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	// Read it first (the bucket check is a network round trip, outside the
	// transaction).
	var f dbq.File
	if err := s.inScope(r, a, true, func(q *dbq.Queries) error {
		// Uploads are the owner's (M10-T04a): a collaborator gets 403.
		if _, err := courseAccess(r, a, q, needOwner); err != nil {
			return err
		}
		if _, err := q.GetCourse(ctx, dbq.GetCourseParams{ID: id, OwnerID: a.AccountID}); err != nil {
			return notFoundIfNoRows(err)
		}
		f, err = q.GetOwnFile(ctx, dbq.GetOwnFileParams{ID: fid, OwnerID: a.AccountID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && f.Purpose != files.PurposeCourseFile) {
			return httpx.NotFound("not_found")
		}
		return err
	}); err != nil {
		return err
	}
	if err := s.files.CheckUploaded(ctx, f); err != nil {
		return err
	}
	err = s.inScope(r, a, false, func(q *dbq.Queries) error {
		if err := q.MarkProfessorFileUploaded(ctx, dbq.MarkProfessorFileUploadedParams{ID: fid, OwnerID: a.AccountID}); err != nil {
			return err
		}
		n, err := q.LinkCourseFile(ctx, dbq.LinkCourseFileParams{CourseID: id, OwnerID: a.AccountID, FileID: fid})
		if err != nil || n == 0 {
			return err
		}
		if _, err := q.AddProfessorFileRef(ctx, dbq.AddProfessorFileRefParams{ID: fid, OwnerID: a.AccountID, Delta: 1}); err != nil {
			return err
		}
		return audit.Platform(ctx, q, a, "course.file_added", "course", id, map[string]any{"file": fid, "bytes": f.Size})
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]files.View{"file": files.ViewOf(f)})
}

// inScope runs fn in a's scope (read-only when ro), outside s.run: a route
// that does a network call between two transactions.
func (s *Service) inScope(r *http.Request, a auth.Actor, ro bool, fn func(q *dbq.Queries) error) error {
	scope := a.Scope()
	scope.ReadOnly = ro || a.Impersonating()
	return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return fn(dbq.New(tx)) })
}
