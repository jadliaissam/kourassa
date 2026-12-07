package presentations

// The students' routes: under /app/me/classes/{id}/presentations, the
// presentations the caller is assigned to as an active member of the class
// (404 otherwise: another student's presentation, a class they left).
// Writes refuse a read-only class (409 class_read_only).

import (
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
)

// myRows reads the caller's presentations of the path's class (one when
// pid is set).
func myRows(r *http.Request, a auth.Actor, q *dbq.Queries, pid *uuid.UUID) (uuid.UUID, []row, error) {
	cid, err := pathID(r, "id")
	if err != nil {
		return cid, nil, err
	}
	xs, err := q.MyPresentations(r.Context(), dbq.MyPresentationsParams{ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID, ID: pid})
	if err != nil {
		return cid, nil, err
	}
	rows := make([]row, 0, len(xs))
	for _, x := range xs {
		rows = append(rows, fromMine(x))
	}
	return cid, rows, nil
}

// myAnswer writes the student's view of one presentation.
func myAnswer(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, pid uuid.UUID, status int) error {
	cid, rows, err := myRows(r, a, q, &pid)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return httpx.NotFound("not_found")
	}
	out, err := build(r.Context(), q, a.ActiveOrgID, cid, rows, viewer{student: true, member: rows[0].member})
	if err != nil {
		return err
	}
	return httpx.JSON(w, status, map[string]Presentation{"presentation": out[0]})
}

// mine answers GET /app/me/classes/{id}/presentations: {presentations},
// the caller's only (an empty list in a class they are not an active
// member of).
func (s *Service) mine(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	cid, rows, err := myRows(r, a, q, nil)
	if err != nil {
		return err
	}
	v := viewer{student: true}
	if len(rows) > 0 {
		v.member = rows[0].member
	}
	out, err := build(r.Context(), q, a.ActiveOrgID, cid, rows, v)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string][]Presentation{"presentations": out})
}

// myOne answers GET /app/me/classes/{id}/presentations/{pid}: {presentation}.
func (s *Service) myOne(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	pid, err := pathID(r, "pid")
	if err != nil {
		return err
	}
	return myAnswer(w, r, a, q, pid, http.StatusOK)
}

// myContext loads the caller's assignment to the path's presentation for a
// write, the presentation locked: 404 when not assigned, 409
// class_read_only on a read-only class.
func myContext(r *http.Request, a auth.Actor, q *dbq.Queries) (uuid.UUID, uuid.UUID, dbq.MyPresentationContextRow, error) {
	var x dbq.MyPresentationContextRow
	cid, err := pathID(r, "id")
	if err != nil {
		return cid, uuid.Nil, x, err
	}
	pid, err := pathID(r, "pid")
	if err != nil {
		return cid, pid, x, err
	}
	x, err = q.MyPresentationContext(r.Context(), dbq.MyPresentationContextParams{PresentationID: pid, ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
	if err != nil {
		return cid, pid, x, noRows(err)
	}
	if reason := classes.ReadOnlyReason(dbq.Class{ArchivedAt: x.ClassArchivedAt}, dbq.Org{ArchivedAt: x.OrgArchivedAt}, x.OwnerStatus); reason != "" {
		return cid, pid, x, classes.ErrReadOnly(reason)
	}
	return cid, pid, x, nil
}

// myStatus answers PUT /app/me/classes/{id}/presentations/{pid}/status
// {status, motif}: any assigned student sets the status (a motif of 1 to
// 500 characters for cancelled and excused); {presentation}. The same
// status and motif change nothing. A change notifies the class's owner and
// is audited presentation.status_changed {from, to, by: "student"} (never
// the motif).
func (s *Service) myStatus(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in statusInput
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	status, motif, err := in.check()
	if err != nil {
		return err
	}
	cid, pid, x, err := myContext(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if status != x.Status || !sameMotif(motif, x.StatusMotif) {
		if err := q.SetPresentationStatus(ctx, dbq.SetPresentationStatusParams{Status: status, Motif: motif, ID: pid, ClassID: cid, OrgID: a.ActiveOrgID}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, a.ActiveOrgID, "presentation.status_changed", "presentation", pid,
			map[string]any{"from": x.Status, "to": status, "by": "student"}); err != nil {
			return err
		}
		if status != x.Status {
			payload := notice(cid, x.ClassTitle, pid, x.Title)
			payload["status"] = status
			payload["member"] = x.MemberID
			told, err := notify.Account(ctx, q, a.ActiveOrgID, &cid, x.OwnerID, notify.PresentationStatusChanged, payload, a.AccountID)
			if err != nil {
				return err
			}
			if err := notify.Tell(ctx, q, told, notify.PresentationStatusChanged); err != nil {
				return err
			}
		}
	}
	return myAnswer(w, r, a, q, pid, http.StatusOK)
}

// myAddResource answers POST /app/me/classes/{id}/presentations/{pid}/resources
// {file_id}: an assigned student attaches a file they signed with purpose
// presentation_resource and sent, while the uploads are open (409
// uploads_closed otherwise); 201 {presentation}. Audited
// presentation.resource_added {resource, file}.
func (s *Service) myAddResource(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Create); err != nil {
		return err
	}
	var in fileInput
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	ctx := r.Context()
	f, err := s.ownFile(ctx, a, in.FileID)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		cid, pid, x, err := myContext(r, a, q)
		if err != nil {
			return err
		}
		if !uploadsOpen(x.Status, x.UploadsReopened) {
			return httpx.Conflict("uploads_closed", "the uploads of this presentation are closed")
		}
		member := x.MemberID
		id, err := attach(ctx, q, a.ActiveOrgID, cid, pid, &member, f)
		if err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, a.ActiveOrgID, "presentation.resource_added", "presentation", pid, map[string]any{"resource": id, "file": f.ID}); err != nil {
			return err
		}
		return myAnswer(w, r, a, q, pid, http.StatusCreated)
	})
}

// myDownload answers GET /app/me/classes/{id}/presentations/{pid}/resources/{rid}:
// any resource of a presentation the caller is assigned to, a 302 to the
// file's signed URL.
func (s *Service) myDownload(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	pid, err := pathID(r, "pid")
	if err != nil {
		return err
	}
	rid, err := pathID(r, "rid")
	if err != nil {
		return err
	}
	cid, rows, err := myRows(r, a, q, &pid)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return httpx.NotFound("not_found")
	}
	res, err := q.PresentationResource(r.Context(), dbq.PresentationResourceParams{ID: rid, PresentationID: pid, ClassID: cid, OrgID: a.ActiveOrgID})
	if err != nil {
		return noRows(err)
	}
	return s.redirect(w, r, q, a.ActiveOrgID, res.FileID)
}

// myRemoveResource answers DELETE
// /app/me/classes/{id}/presentations/{pid}/resources/{rid}: the uploading
// student removes their own resource (403 not_uploader for another's)
// while the uploads are open (409 uploads_closed); 204.
func (s *Service) myRemoveResource(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	cid, pid, x, err := myContext(r, a, q)
	if err != nil {
		return err
	}
	rid, err := pathID(r, "rid")
	if err != nil {
		return err
	}
	if !uploadsOpen(x.Status, x.UploadsReopened) {
		return httpx.Conflict("uploads_closed", "the uploads of this presentation are closed")
	}
	member := x.MemberID
	return remove(w, r, a, q, a.ActiveOrgID, cid, pid, rid, &member)
}
