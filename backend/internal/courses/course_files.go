package courses

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/safefetch"
)

// fileRoutes registers the course file routes (M2-T04): sign an upload,
// then confirm it once the browser has sent the bytes.
func (s *Service) fileRoutes(reg *authz.Registry) {
	reg.Handle("POST /app/courses/{id}/files", authz.Professor, s.course(needOwner, authz.Create, s.signFile))
	reg.Handle("POST /app/courses/{id}/files/{fid}/confirm", authz.Professor, s.confirmFile)
	reg.Handle("POST /app/courses/{id}/files/inline", authz.Professor, s.inlineFile)
	reg.Handle("POST /app/courses/{id}/files/fetch", authz.Professor, s.fetchFile)
}

// MaxInlineFileBytes bounds a file sent in the request itself (MCP-T09),
// whatever the env allows for an upload.
const MaxInlineFileBytes = 5 << 20

// inlineLimit bounds inlineFile's body: base64 grows by a third, and text
// in a JSON string grows by its escapes (quotes, backslashes, newlines);
// the 5 MB decoded check is the real bound.
const inlineLimit = MaxInlineFileBytes*2 + 64<<10

// inlineFile answers POST /app/courses/{id}/files/inline {name,
// content_base64 | content_text} (MCP-T09): the API stores the bytes sent
// in the request (5 MB at most, and the env's limits) as a course file of
// the owner, linked to the course like a confirmed upload. 201 {file}.
// 400 invalid_content, and the upload's codes.
func (s *Service) inlineFile(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name          string  `json:"name"`
		ContentBase64 *string `json:"content_base64"`
		ContentText   *string `json:"content_text"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, inlineLimit); err != nil {
		return err
	}
	var data []byte
	switch {
	case in.ContentBase64 != nil && in.ContentText == nil:
		b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(*in.ContentBase64))
		if err != nil {
			return httpx.BadRequest("invalid_content", "content_base64 is not standard base64")
		}
		data = b
	case in.ContentText != nil && in.ContentBase64 == nil:
		if !utf8.ValidString(*in.ContentText) {
			return httpx.BadRequest("invalid_content", "content_text is not UTF-8 text")
		}
		data = []byte(*in.ContentText)
	default:
		return httpx.BadRequest("invalid_content", "give content_base64 or content_text")
	}
	if len(data) > MaxInlineFileBytes {
		return httpx.BadRequest("file_too_large", "a file sent in the request has at most 5 MB: send a larger one by upload or by address")
	}
	return s.storeFile(w, r, in.Name, data, "inline")
}

// fetchFile answers POST /app/courses/{id}/files/fetch {url, name?}
// (MCP-T09): the API downloads a public https address (safefetch: public
// addresses only, at connect time and on each redirect; the env's size
// cap) and stores it as a course file of the owner, linked to the course.
// name, else the server's file name, else the address's, gives the type.
// 201 {file}. 400 invalid_url, blocked_url, fetch_failed,
// file_too_large; and the upload's codes.
func (s *Service) fetchFile(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		URL  string `json:"url"`
		Name string `json:"name"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if s.files == nil {
		return files.ErrNotConfigured
	}
	// Who may: checked before any download.
	if _, _, err := s.fileCourse(r, true); err != nil {
		return err
	}
	name := strings.TrimSpace(in.Name)
	if name != "" {
		// A type the institution refuses is refused before downloading.
		if _, _, err := s.files.CheckCourseFile(name, 1); err != nil {
			return err
		}
	}
	res, err := s.fetch.Get(r.Context(), in.URL, s.files.MaxCourseFileBytes())
	switch {
	case errors.Is(err, safefetch.ErrURL):
		return httpx.BadRequest("invalid_url", "an https address on the standard port (443), of at most 2000 characters, without credentials, is required")
	case errors.Is(err, safefetch.ErrRedirect):
		return httpx.BadRequest("invalid_url", "the address redirected to one that is not https on the standard port")
	case errors.Is(err, safefetch.ErrBusy):
		return httpx.Overloaded(5 * time.Second)
	case errors.Is(err, safefetch.ErrBlocked):
		return httpx.BadRequest("blocked_url", "the address is not a public one")
	case errors.Is(err, safefetch.ErrTooLarge):
		return httpx.BadRequest("file_too_large", "the file is larger than the institution allows")
	case err != nil:
		return httpx.BadRequest("fetch_failed", "the address did not answer a file")
	}
	if name == "" {
		name = res.Name
	}
	return s.storeFile(w, r, name, res.Data, "url")
}

// fileCourse checks the caller may add a file to the course {id} (its
// owner, as for an upload) and answers the actor and the course id.
func (s *Service) fileCourse(r *http.Request, ro bool) (auth.Actor, uuid.UUID, error) {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OwnedData, OwnerID: a.AccountID}, authz.Create); err != nil {
		return a, uuid.Nil, err
	}
	id, err := courseID(r)
	if err != nil {
		return a, uuid.Nil, err
	}
	err = s.inScope(r, a, ro, func(q *dbq.Queries) error {
		// Files are the owner's (M10-T04a): a collaborator gets 403.
		if _, err := courseAccess(r, a, q, needOwner); err != nil {
			return err
		}
		_, err := q.GetCourse(r.Context(), dbq.GetCourseParams{ID: id, OwnerID: a.AccountID})
		return notFoundIfNoRows(err)
	})
	return a, id, err
}

// storeFile stores data as a course file named name (checked against the
// env's limits), outside any transaction, then records it uploaded and
// linked to the course; a failed record deletes the object again.
func (s *Service) storeFile(w http.ResponseWriter, r *http.Request, name string, data []byte, via string) error {
	if s.files == nil {
		return files.ErrNotConfigured
	}
	a, course, err := s.fileCourse(r, true)
	if err != nil {
		return err
	}
	name, mime, err := s.files.CheckCourseFile(name, int64(len(data)))
	if err != nil {
		return err
	}
	ctx := r.Context()
	id := db.NewID()
	key := files.ProfessorObjectKey(a.AccountID, id)
	if err := s.files.Store().Put(ctx, key, data, mime); err != nil {
		return err
	}
	var f dbq.File
	err = s.inScope(r, a, false, func(q *dbq.Queries) error {
		if _, err := courseAccess(r, a, q, needOwner); err != nil {
			return err
		}
		if f, err = files.RecordCourseFile(ctx, q, a.AccountID, id, name, mime, int64(len(data))); err != nil {
			return err
		}
		if _, err := q.LinkCourseFile(ctx, dbq.LinkCourseFileParams{CourseID: course, OwnerID: a.AccountID, FileID: id}); err != nil {
			return err
		}
		if _, err := q.AddProfessorFileRef(ctx, dbq.AddProfessorFileRefParams{ID: id, OwnerID: a.AccountID, Delta: 1}); err != nil {
			return err
		}
		return audit.Platform(ctx, q, a, "course.file_added", "course", course, map[string]any{"file": id, "bytes": len(data), "via": via})
	})
	if err != nil {
		_ = s.files.Store().Delete(context.WithoutCancel(ctx), key)
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]files.View{"file": files.ViewOf(f)})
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
