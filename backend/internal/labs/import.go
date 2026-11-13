package labs

import (
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// MaxImport is the number of labs one import takes at most (M4-T08).
const MaxImport = 50

// Imported counts what an import did.
type Imported struct {
	Labs      int `json:"labs"`
	Exercises int `json:"exercises"`
	// Files: the links to the source's files the copies hold (materials and
	// exercises); the files are shared, not duplicated.
	Files int `json:"files"`
}

// ImportPick is one source lab and, for a live lab, the session of this
// class it is attached to.
type ImportPick struct {
	ID        uuid.UUID  `json:"id"`
	SessionID *uuid.UUID `json:"session_id"`
}

// importLabs answers POST /app/classes/{id}/labs/import {source_class_id,
// labs: [{id, session_id}]}: copies of those labs of another of the
// professor's classes in this org (any state; the source may be archived)
// become drafts of this class: kind, title, instructions, exercises in order
// (text and file), materials. A live lab is attached to the session named
// with it (one of this class's planned or open sessions: a live lab always
// has one); a normal lab names none. Not copied: dates, released marks,
// submissions, feedback, reopens, the grade. The files are shared (one more
// reference per link), never duplicated; each must be a lab file the caller
// uploaded. One transaction. 201 {labs, copied}.
//
// 400 invalid_source (the same class), invalid_items (1 to 50 distinct labs
// of the source), session_required, invalid_session; 404 another
// professor's class or another org's; 409 too_many (past MaxLabs),
// session_closed, class_read_only, file_gone, invalid_items (the source
// changed meanwhile).
func (s *Service) importLabs(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		SourceClassID uuid.UUID    `json:"source_class_id"`
		Labs          []ImportPick `json:"labs"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if len(in.Labs) == 0 || len(in.Labs) > MaxImport {
		return httpx.BadRequest("invalid_items", "pick 1 to 50 labs")
	}
	sessionOf := make(map[uuid.UUID]*uuid.UUID, len(in.Labs))
	ids := make([]uuid.UUID, 0, len(in.Labs))
	for _, p := range in.Labs {
		if _, twice := sessionOf[p.ID]; twice {
			return httpx.BadRequest("invalid_items", "a lab is picked once")
		}
		sessionOf[p.ID] = p.SessionID
		ids = append(ids, p.ID)
	}
	ctx := r.Context()
	// The target first: another professor's is 404, a read-only one 409.
	c, err := classes.Locked(ctx, q, a, id)
	if err != nil {
		return err
	}
	if in.SourceClassID == c.ID {
		return httpx.BadRequest("invalid_source", "import from another of your classes")
	}
	src, err := classes.Owned(ctx, q, a, in.SourceClassID)
	if err != nil {
		return err
	}
	// Class, then the source labs (shared, id order), then the files (id order).
	picked, err := q.LockImportLabs(ctx, dbq.LockImportLabsParams{Ids: ids, ClassID: src.ID, OrgID: src.OrgID})
	if err != nil {
		return err
	}
	if len(picked) != len(ids) {
		return httpx.BadRequest("invalid_items", "pick labs of the source class")
	}
	// A live lab's session: one of this class's, planned or open, as at a
	// creation; a normal lab none.
	for _, p := range picked {
		sid := sessionOf[p.ID]
		if p.Kind == Live {
			if err := session(ctx, q, c, sid); err != nil {
				return err
			}
		} else if sid != nil {
			return httpx.BadRequest("invalid_session", "a normal lab belongs to no session")
		}
	}
	n, err := q.CountLabs(ctx, dbq.CountLabsParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if int(n)+len(picked) > MaxLabs {
		return httpx.Conflict("too_many", "this class would have too many labs")
	}

	// The new drafts, in the source's order of creation (ids by time): the
	// list (newest first) shows them as the source does.
	slices.SortFunc(picked, func(x, y dbq.LockImportLabsRow) int {
		if d := x.CreatedAt.Compare(y.CreatedAt); d != 0 {
			return d
		}
		return strings.Compare(x.ID.String(), y.ID.String())
	})
	srcLabs := make([]uuid.UUID, 0, len(picked))
	dstLabs := make([]uuid.UUID, 0, len(picked))
	sessions := make([]uuid.UUID, 0, len(picked))
	for _, p := range picked {
		srcLabs, dstLabs = append(srcLabs, p.ID), append(dstLabs, db.NewID())
		sid := uuid.Nil
		if p.Kind == Live {
			sid = *sessionOf[p.ID]
		}
		sessions = append(sessions, sid)
	}

	// The files, shared: one more reference per link, each the caller's.
	uses, err := q.ImportLabFileUses(ctx, dbq.ImportLabFileUsesParams{LabIds: srcLabs, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	copied := Imported{Labs: len(picked)}
	if len(uses) > 0 {
		fids := make([]uuid.UUID, 0, len(uses))
		counts := make([]int32, 0, len(uses))
		for _, u := range uses {
			fids, counts = append(fids, u.FileID), append(counts, u.Uses)
			copied.Files += int(u.Uses)
		}
		if _, err := q.LockImportLabFiles(ctx, dbq.LockImportLabFilesParams{Ids: fids, OrgID: &c.OrgID}); err != nil {
			return err
		}
		k, err := q.AddImportedLabFileRefs(ctx, dbq.AddImportedLabFileRefsParams{Ids: fids, Uses: counts, OrgID: &c.OrgID, OwnerID: a.AccountID})
		if err != nil {
			return err
		}
		if int(k) != len(fids) {
			return httpx.Conflict("file_gone", "a file of the source labs is not one you uploaded, or is gone")
		}
	}
	if k, err := q.ImportLabs(ctx, dbq.ImportLabsParams{Dst: dstLabs, OrgID: c.OrgID, ClassID: c.ID, Sessions: sessions, Src: srcLabs, SourceClassID: src.ID}); err != nil {
		return err
	} else if int(k) != len(picked) {
		return httpx.Conflict("invalid_items", "the source class changed: pick again")
	}
	ex, err := q.ImportLabExercises(ctx, dbq.ImportLabExercisesParams{OrgID: c.OrgID, ClassID: c.ID, Dst: dstLabs, Src: srcLabs})
	if err != nil {
		return err
	}
	copied.Exercises = int(ex)
	if _, err := q.ImportLabMaterials(ctx, dbq.ImportLabMaterialsParams{Dst: dstLabs, OrgID: c.OrgID, ClassID: c.ID, Src: srcLabs}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "lab.imported", "class", c.ID, map[string]any{
		"source_class": src.ID, "labs": copied.Labs, "exercises": copied.Exercises, "files": copied.Files,
	}); err != nil {
		return err
	}
	rows, err := q.ListLabs(ctx, dbq.ListLabsParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	out := make([]Summary, 0, len(dstLabs))
	for _, x := range rows {
		if slices.Contains(dstLabs, x.ID) {
			out = append(out, Summary{x.ID, x.Kind, x.Title, x.State, x.SessionID, x.SessionStatus, x.SessionAt, x.OpensAt, x.ClosesAt, x.Exercises, x.UpdatedAt})
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusCreated, struct {
		Labs   []Summary `json:"labs"`
		Copied Imported  `json:"copied"`
	}{out, copied})
}
