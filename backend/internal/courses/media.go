package courses

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// mediaRoutes registers the course's logo and banner (MD-T01s,
// docs/specs/files.md "Logos and banners"): the owner's only, like the
// title (a collaborator of any role 403, another professor 404).
func (s *Service) mediaRoutes(reg *authz.Registry) {
	reg.Handle("POST /app/courses/{id}/media/{slot}/upload", authz.Professor, s.course(needOwner, authz.Create, s.signMedia))
	reg.Handle("PUT /app/courses/{id}/media/{slot}", authz.Professor, s.setMedia)
	reg.Handle("DELETE /app/courses/{id}/media/{slot}", authz.Professor, s.course(needOwner, authz.Update, s.removeMedia))
}

// courseMedia is the course's file id in slot.
func courseMedia(c dbq.Course, slot string) *uuid.UUID {
	if slot == files.SlotBanner {
		return c.BannerFileID
	}
	return c.LogoFileID
}

// signMedia answers POST /app/courses/{id}/media/{slot}/upload {name, size}:
// 201 {file, upload}, a course_<slot> professor file of the owner.
func (s *Service) signMedia(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	slot, err := files.MediaSlot(r.PathValue("slot"))
	if err != nil {
		return err
	}
	if s.files == nil {
		return files.ErrNotConfigured
	}
	var in struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if _, err := q.GetCourse(r.Context(), dbq.GetCourseParams{ID: ca.CourseID, OwnerID: ca.Owner}); err != nil {
		return notFoundIfNoRows(err)
	}
	signed, err := s.files.SignMedia(r.Context(), q, files.MediaPurpose("course", slot), nil, a.AccountID, in.Name, in.Size)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, signed)
}

// setMedia answers PUT /app/courses/{id}/media/{slot} {file_id}: file_id is
// the owner's course_<slot> upload. It is checked in the bucket and decoded
// (files.CheckMedia) outside the transactions, then, under the course's row
// lock, it takes the slot and a reference and the previous file is
// released. Setting the current file again changes nothing. 200 {course}.
func (s *Service) setMedia(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OwnedData, OwnerID: a.AccountID}, authz.Update); err != nil {
		return err
	}
	slot, err := files.MediaSlot(r.PathValue("slot"))
	if err != nil {
		return err
	}
	if s.files == nil {
		return files.ErrNotConfigured
	}
	var in struct {
		FileID uuid.UUID `json:"file_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	purpose := files.MediaPurpose("course", slot)
	var f dbq.File
	var current dbq.Course
	if err := s.inScope(r, a, true, func(q *dbq.Queries) error {
		ca, err := courseAccess(r, a, q, needOwner)
		if err != nil {
			return err
		}
		if current, err = q.GetCourse(ctx, dbq.GetCourseParams{ID: ca.CourseID, OwnerID: ca.Owner}); err != nil {
			return notFoundIfNoRows(err)
		}
		f, err = q.GetOwnFile(ctx, dbq.GetOwnFileParams{ID: in.FileID, OwnerID: a.AccountID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (f.Purpose != purpose || !files.MediaKeyOK(f))) {
			return files.ErrInvalidMediaFile
		}
		return err
	}); err != nil {
		return err
	}
	if cur := courseMedia(current, slot); cur == nil || *cur != f.ID {
		if err := s.files.CheckMedia(ctx, f); err != nil {
			return err
		}
	}
	var v View
	err = s.inScope(r, a, false, func(q *dbq.Queries) error {
		ca, err := courseAccess(r, a, q, needOwner)
		if err != nil {
			return err
		}
		c, err := q.GetCourseForUpdate(ctx, dbq.GetCourseForUpdateParams{ID: ca.CourseID, OwnerID: ca.Owner})
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if old := courseMedia(c, slot); old == nil || *old != f.ID {
			if err := q.MarkProfessorFileUploaded(ctx, dbq.MarkProfessorFileUploadedParams{ID: f.ID, OwnerID: a.AccountID}); err != nil {
				return err
			}
			// The checked copy CheckMedia wrote (no presigned PUT covers it).
			if err := files.AdoptMedia(ctx, q, f); err != nil {
				return err
			}
			// The row as locked now: a release by the cleanup meanwhile
			// leaves no uploaded row, and the slot is refused.
			if n, err := q.AddProfessorFileRef(ctx, dbq.AddProfessorFileRefParams{ID: f.ID, OwnerID: a.AccountID, Delta: 1}); err != nil {
				return err
			} else if n != 1 {
				return files.ErrInvalidMediaFile
			}
			if c, err = q.SetCourseMedia(ctx, dbq.SetCourseMediaParams{ID: c.ID, OwnerID: ca.Owner, Slot: slot, FileID: &f.ID}); err != nil {
				return err
			}
			if old != nil {
				if err := releaseMedia(ctx, q, ca.Owner, *old); err != nil {
					return err
				}
			}
			if err := audit.Platform(ctx, q, a, "course.media_set", "course", c.ID, map[string]any{"slot": slot, "file_id": f.ID}); err != nil {
				return err
			}
		}
		v, err = s.fullFor(ctx, q, ca, c)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]View{"course": v})
}

// removeMedia answers DELETE /app/courses/{id}/media/{slot}: idempotent (a
// repeat changes nothing and is not audited). The file is released: with no
// reference left, its row goes and its object is queued for deletion.
func (s *Service) removeMedia(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	slot, err := files.MediaSlot(r.PathValue("slot"))
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := q.GetCourseForUpdate(ctx, dbq.GetCourseForUpdateParams{ID: ca.CourseID, OwnerID: ca.Owner})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if old := courseMedia(c, slot); old != nil {
		if c, err = q.SetCourseMedia(ctx, dbq.SetCourseMediaParams{ID: c.ID, OwnerID: ca.Owner, Slot: slot}); err != nil {
			return err
		}
		if err := releaseMedia(ctx, q, ca.Owner, *old); err != nil {
			return err
		}
		if err := audit.Platform(ctx, q, a, "course.media_removed", "course", c.ID, map[string]any{"slot": slot, "file_id": *old}); err != nil {
			return err
		}
	}
	v, err := s.fullFor(ctx, q, ca, c)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]View{"course": v})
}

// releaseMedia drops one reference to owner's media file id, once no slot
// points to it any more; with none left its row is deleted and its object
// queued for deletion in the same transaction (Round 102).
func releaseMedia(ctx context.Context, q *dbq.Queries, owner, id uuid.UUID) error {
	left, err := q.ReleaseProfessorFile(ctx, dbq.ReleaseProfessorFileParams{ID: id, OwnerID: owner})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // no reference counted (cannot happen through the routes)
	} else if err != nil {
		return err
	}
	if left.RefCount > 0 {
		return nil
	}
	n, err := q.DeleteProfessorFile(ctx, dbq.DeleteProfessorFileParams{ID: id, OwnerID: owner})
	if err != nil || n == 0 {
		return err
	}
	return enqueueDelete(ctx, q, left.ObjectKey)
}
