package classes

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// mediaRoutes registers the class's logo and banner (MD-T01s,
// docs/specs/files.md "Logos and banners"): the class's owner, in the active
// org. Setting is refused on a read-only class, removing is not.
func (s *Service) mediaRoutes(reg *authz.Registry) {
	reg.Handle("POST /app/classes/{id}/media/{slot}/upload", authz.Professor, s.run(authz.Create, s.signMedia))
	reg.Handle("PUT /app/classes/{id}/media/{slot}", authz.Professor, s.setMedia)
	reg.Handle("DELETE /app/classes/{id}/media/{slot}", authz.Professor, s.run(authz.Update, s.removeMedia))
}

// classMedia is the class's file id in slot.
func classMedia(c dbq.Class, slot string) *uuid.UUID {
	if slot == files.SlotBanner {
		return c.BannerFileID
	}
	return c.LogoFileID
}

// signMedia answers POST /app/classes/{id}/media/{slot}/upload {name,
// size}: 201 {file, upload}, a class_<slot> org file of the class's org
// uploaded by its owner. 409 class_read_only.
func (s *Service) signMedia(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	slot, err := files.MediaSlot(r.PathValue("slot"))
	if err != nil {
		return err
	}
	id, err := classID(r)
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
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := locked(ctx, q, a, id)
	if err != nil {
		return err
	}
	org, err := q.GetOrg(ctx, c.OrgID)
	if err != nil {
		return err
	}
	signed, err := s.files.SignMedia(ctx, q, files.MediaPurpose("class", slot), &org, a.AccountID, in.Name, in.Size)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, signed)
}

// setMedia answers PUT /app/classes/{id}/media/{slot} {file_id}: file_id is
// a class_<slot> upload of the class's org by its owner. It is checked in
// the bucket and decoded (files.CheckMedia) between two transactions; under
// the class's row lock (read-only refused again) it takes the slot and a
// reference, and the previous file loses its own (the hourly cleanup takes
// it a day later). Setting the current file again changes nothing.
func (s *Service) setMedia(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Update); err != nil {
		return err
	}
	slot, err := files.MediaSlot(r.PathValue("slot"))
	if err != nil {
		return err
	}
	id, err := classID(r)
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
	purpose := files.MediaPurpose("class", slot)
	var f dbq.File
	var current dbq.Class
	read := a.Scope()
	read.ReadOnly = true
	if err := db.InTx(ctx, s.pool, read, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		var err error
		if current, err = q.GetClass(ctx, dbq.GetClassParams{ID: id, OrgID: a.ActiveOrgID, OwnerID: a.AccountID}); err != nil {
			return notFoundIfNoRows(err)
		}
		org, err := q.GetOrg(ctx, current.OrgID)
		if err != nil {
			return err
		}
		if reason := ReadOnlyReason(current, org, "active"); reason != "" {
			return ErrReadOnly(reason)
		}
		f, err = q.GetOrgFile(ctx, dbq.GetOrgFileParams{ID: in.FileID, OrgID: &current.OrgID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (f.Purpose != purpose || f.OwnerID != a.AccountID || !files.MediaKeyOK(f))) {
			return files.ErrInvalidMediaFile
		}
		return err
	}); err != nil {
		return err
	}
	if cur := classMedia(current, slot); cur == nil || *cur != f.ID {
		if err := s.files.CheckMedia(ctx, f); err != nil {
			return err
		}
	}
	var v View
	err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		c, err := locked(ctx, q, a, id)
		if err != nil {
			return err
		}
		if old := classMedia(c, slot); old == nil || *old != f.ID {
			if err := q.MarkFileUploaded(ctx, dbq.MarkFileUploadedParams{ID: f.ID, OrgID: &c.OrgID}); err != nil {
				return err
			}
			// The checked copy CheckMedia wrote (no presigned PUT covers it).
			if err := files.AdoptMedia(ctx, q, f); err != nil {
				return err
			}
			// Gone meanwhile (the hourly cleanup of a day-old upload): no
			// row to count, and the slot is refused.
			if n, err := q.AddOrgFileRef(ctx, dbq.AddOrgFileRefParams{ID: f.ID, OrgID: &c.OrgID, Delta: 1}); err != nil {
				return err
			} else if n != 1 {
				return files.ErrInvalidMediaFile
			}
			if c, err = q.SetClassMedia(ctx, dbq.SetClassMediaParams{ID: c.ID, OrgID: c.OrgID, OwnerID: a.AccountID, Slot: slot, FileID: &f.ID}); err != nil {
				return err
			}
			if old != nil {
				if err := releaseMedia(ctx, q, c.OrgID, *old); err != nil {
					return err
				}
			}
			if err := audit.Org(ctx, q, a, c.OrgID, "class.media_set", "class", c.ID, map[string]any{"slot": slot, "file_id": f.ID}); err != nil {
				return err
			}
		}
		course, semester, err := names(ctx, q, a, c)
		if err != nil {
			return err
		}
		v = s.view(c, course, semester)
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]View{"class": v})
}

// removeMedia answers DELETE /app/classes/{id}/media/{slot}: idempotent (a
// repeat changes nothing and is not audited), allowed on a read-only class
// (to take an unsuitable image down). The file loses its reference.
func (s *Service) removeMedia(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	slot, err := files.MediaSlot(r.PathValue("slot"))
	if err != nil {
		return err
	}
	id, err := classID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := q.GetClassForUpdate(ctx, dbq.GetClassForUpdateParams{ID: id, OrgID: a.ActiveOrgID, OwnerID: a.AccountID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if old := classMedia(c, slot); old != nil {
		if c, err = q.SetClassMedia(ctx, dbq.SetClassMediaParams{ID: c.ID, OrgID: c.OrgID, OwnerID: a.AccountID, Slot: slot}); err != nil {
			return err
		}
		if err := releaseMedia(ctx, q, c.OrgID, *old); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "class.media_removed", "class", c.ID, map[string]any{"slot": slot, "file_id": *old}); err != nil {
			return err
		}
	}
	course, semester, err := names(ctx, q, a, c)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]View{"class": s.view(c, course, semester)})
}

// releaseMedia drops one reference to org file id.
func releaseMedia(ctx context.Context, q *dbq.Queries, org, id uuid.UUID) error {
	n, err := q.AddOrgFileRef(ctx, dbq.AddOrgFileRefParams{ID: id, OrgID: &org, Delta: -1})
	if err == nil && n != 1 {
		err = fmt.Errorf("classes: media file %s of org %s: reference not released", id, org)
	}
	return err
}
