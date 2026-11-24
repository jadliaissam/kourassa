package assignments

// PDF annotations (UX9-T04s, decision D11): the class's professor's
// comments anchored on a page of a submitted PDF, bound to the submission's
// version (a revision's file). The student reads them once the assignment's
// grades are published. Spec: docs/specs/assignments.md (PDF annotations).

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/rubrics"
)

const (
	// MaxAnnotations is the annotations of one revision (all its files).
	MaxAnnotations = 200
	// MaxAnnotationLen is an annotation's text, in characters.
	MaxAnnotationLen = 2000
	// MaxAnnotationPage is the highest page an annotation may name (the
	// server does not read the PDF; the screen bounds it to the document).
	MaxAnnotationPage   = 2000
	annotationBodyLimit = 64 << 10
	pdfMime             = "application/pdf"
)

// Annotation is a comment anchored on a page of a revision's PDF: x, y the
// top-left corner and w, h the size, in fractions of the page (four
// decimals); w and h 0: a point.
type Annotation struct {
	ID        uuid.UUID `json:"id"`
	Rev       int32     `json:"rev"`
	FileID    uuid.UUID `json:"file_id"`
	Page      int32     `json:"page"`
	X         float64   `json:"x"`
	Y         float64   `json:"y"`
	W         float64   `json:"w"`
	H         float64   `json:"h"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func annotationOf(rev int32, id, file uuid.UUID, page int32, x, y, w, h float64, body string, created, updated time.Time) Annotation {
	return Annotation{ID: id, Rev: rev, FileID: file, Page: page, X: x, Y: y, W: w, H: h, Body: body, CreatedAt: created, UpdatedAt: updated}
}

// anchor is a checked anchor and text.
type anchor struct {
	page       int32
	x, y, w, h float64
	body       string
}

type anchorInput struct {
	Page *int32   `json:"page"`
	X    *float64 `json:"x"`
	Y    *float64 `json:"y"`
	W    *float64 `json:"w"`
	H    *float64 `json:"h"`
	Body string   `json:"body"`
}

// check rounds the anchor to four decimals and checks it is a point or a
// rectangle inside the page, and the text 1 to 2,000 characters.
func (in anchorInput) check() (anchor, error) {
	bad := httpx.BadRequest("invalid_anchor", "the anchor is a page from 1 to 2000 and a point or a rectangle inside it (fractions of the page)")
	if in.Page == nil || in.X == nil || in.Y == nil || in.W == nil || in.H == nil {
		return anchor{}, bad
	}
	units := func(v float64) (int64, bool) {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 1 {
			return 0, false
		}
		return int64(math.Round(v * 10000)), true
	}
	x, ok1 := units(*in.X)
	y, ok2 := units(*in.Y)
	w, ok3 := units(*in.W)
	h, ok4 := units(*in.H)
	if !ok1 || !ok2 || !ok3 || !ok4 || *in.Page < 1 || *in.Page > MaxAnnotationPage || x+w > 10000 || y+h > 10000 || (w == 0) != (h == 0) {
		return anchor{}, bad
	}
	body, ok := rubrics.CleanComment(in.Body, MaxAnnotationLen)
	if !ok || body == "" {
		return anchor{}, httpx.BadRequest("invalid_annotation", "an annotation has 1 to 2,000 characters")
	}
	return anchor{page: *in.Page, x: float64(x) / 10000, y: float64(y) / 10000, w: float64(w) / 10000, h: float64(h) / 10000, body: body}, nil
}

// target is the path's class (locked for a write), assignment and
// submission (sid).
type target struct {
	c   dbq.Class
	aid uuid.UUID
	sub dbq.AssignmentSubmissionOfRow
}

func annotated(r *http.Request, a auth.Actor, q *dbq.Queries, write bool) (target, error) {
	var t target
	var err error
	if t.c, err = class(r, a, q, write); err != nil {
		return t, err
	}
	if t.aid, err = pathID(r, "aid"); err != nil {
		return t, err
	}
	sid, err := pathID(r, "sid")
	if err != nil {
		return t, err
	}
	ctx := r.Context()
	if _, err := load(ctx, q, t.c, t.aid); err != nil {
		return t, err
	}
	t.sub, err = q.AssignmentSubmissionOf(ctx, dbq.AssignmentSubmissionOfParams{ID: sid, AssessmentID: t.aid, OrgID: t.c.OrgID})
	return t, noRows(err)
}

// revParam is the ?rev= of a list (absent: latest).
func revParam(r *http.Request, latest int32) (int32, error) {
	v := r.URL.Query().Get("rev")
	if v == "" {
		return latest, nil
	}
	n, err := strconv.ParseInt(v, 10, 32)
	if err != nil || n < 1 || int32(n) > latest {
		return 0, httpx.BadRequest("invalid_rev", "rev is a revision of the submission")
	}
	return int32(n), nil
}

func listAnnotations(r *http.Request, q *dbq.Queries, org, revision uuid.UUID, rev int32) ([]Annotation, error) {
	rows, err := q.AssignmentAnnotations(r.Context(), dbq.AssignmentAnnotationsParams{RevisionID: revision, OrgID: org})
	if err != nil {
		return nil, err
	}
	out := make([]Annotation, 0, len(rows))
	for _, x := range rows {
		out = append(out, annotationOf(rev, x.ID, x.FileID, x.Page, x.X, x.Y, x.W, x.H, x.Body, x.CreatedAt, x.UpdatedAt))
	}
	return out, nil
}

// annotations answers GET …/{aid}/submissions/{sid}/annotations[?rev=N]:
// {rev, latest_rev, annotations}, one revision's (the latest by default),
// by file, page and position.
func (s *Service) annotations(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	t, err := annotated(r, a, q, false)
	if err != nil {
		return err
	}
	c, sub := t.c, t.sub
	rev, err := revParam(r, sub.Rev)
	if err != nil {
		return err
	}
	revision, err := q.AssignmentRevisionOf(r.Context(), dbq.AssignmentRevisionOfParams{SubmissionID: sub.ID, Rev: rev, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	out, err := listAnnotations(r, q, c.OrgID, revision, rev)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"rev": rev, "latest_rev": sub.Rev, "annotations": out})
}

// gone turns a foreign-key failure (the revision's file deleted meanwhile:
// the member's deletion) into a 404.
func gone(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23503" {
		return httpx.NotFound("not_found")
	}
	return err
}

// createAnnotation answers POST …/submissions/{sid}/annotations {rev,
// file_id, page, x, y, w, h, body}: 201 {annotation}. rev is the revision
// the professor reads (404 not one of the submission's), file_id one of its
// files (404), a PDF (400 not_pdf); 409 too_many_annotations past 200 on the
// revision.
func (s *Service) createAnnotation(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		anchorInput
		Rev    int32     `json:"rev"`
		FileID uuid.UUID `json:"file_id"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, annotationBodyLimit); err != nil {
		return err
	}
	an, err := in.anchorInput.check()
	if err != nil {
		return err
	}
	t, err := annotated(r, a, q, true)
	if err != nil {
		return err
	}
	c, sub := t.c, t.sub
	ctx := r.Context()
	revision, err := q.AssignmentRevisionOf(ctx, dbq.AssignmentRevisionOfParams{SubmissionID: sub.ID, Rev: in.Rev, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	f, err := q.AssignmentRevisionFile(ctx, dbq.AssignmentRevisionFileParams{RevisionID: revision, FileID: in.FileID, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	if f.ClassID != c.ID {
		return httpx.NotFound("not_found")
	}
	if f.Mime != pdfMime {
		return httpx.BadRequest("not_pdf", "only a PDF file is annotated")
	}
	// Under the class's lock: two writers count one after the other.
	n, err := q.CountAssignmentAnnotations(ctx, dbq.CountAssignmentAnnotationsParams{RevisionID: revision, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if n >= MaxAnnotations {
		return httpx.Conflict("too_many_annotations", "a submission's version has at most 200 annotations")
	}
	x, err := q.CreateAssignmentAnnotation(ctx, dbq.CreateAssignmentAnnotationParams{ID: db.NewID(), OrgID: c.OrgID, ClassID: c.ID, RevisionID: revision,
		FileID: in.FileID, Page: an.page, X: an.x, Y: an.y, W: an.w, H: an.h, Body: an.body, AuthorID: a.AccountID})
	if err != nil {
		return gone(err)
	}
	// IDs only: never the text (docs/specs/audit.md).
	if err := audit.Org(ctx, q, a, c.OrgID, "assignment.annotation_created", "assessment", t.aid, map[string]any{
		"member": sub.MemberID, "rev": in.Rev, "annotation": x.ID}); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]Annotation{"annotation": annotationOf(in.Rev, x.ID, x.FileID, x.Page, x.X, x.Y, x.W, x.H, x.Body, x.CreatedAt, x.UpdatedAt)})
}

// updateAnnotation answers PUT …/annotations/{nid} {page, x, y, w, h,
// body}: {annotation}; the same anchor and text write nothing.
// deleteAnnotation answers DELETE …/annotations/{nid}: {annotation: null}.
func (s *Service) updateAnnotation(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in anchorInput
	del := r.Method == http.MethodDelete
	var an anchor
	if !del {
		if err := httpx.DecodeJSONLimit(w, r, &in, annotationBodyLimit); err != nil {
			return err
		}
		var err error
		if an, err = in.check(); err != nil {
			return err
		}
	}
	t, err := annotated(r, a, q, true)
	if err != nil {
		return err
	}
	c, sub := t.c, t.sub
	nid, err := pathID(r, "nid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	cur, err := q.LockAssignmentAnnotation(ctx, dbq.LockAssignmentAnnotationParams{ID: nid, SubmissionID: sub.ID, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	meta := map[string]any{"member": sub.MemberID, "rev": cur.Rev, "annotation": cur.ID}
	if del {
		if _, err := q.DeleteAssignmentAnnotation(ctx, dbq.DeleteAssignmentAnnotationParams{ID: cur.ID, OrgID: c.OrgID}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "assignment.annotation_deleted", "assessment", t.aid, meta); err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, map[string]any{"annotation": nil})
	}
	v := annotationOf(cur.Rev, cur.ID, cur.FileID, cur.Page, cur.X, cur.Y, cur.W, cur.H, cur.Body, cur.CreatedAt, cur.UpdatedAt)
	if cur.Page == an.page && cur.X == an.x && cur.Y == an.y && cur.W == an.w && cur.H == an.h && cur.Body == an.body {
		return httpx.JSON(w, http.StatusOK, map[string]Annotation{"annotation": v})
	}
	x, err := q.UpdateAssignmentAnnotation(ctx, dbq.UpdateAssignmentAnnotationParams{Page: an.page, X: an.x, Y: an.y, W: an.w, H: an.h, Body: an.body, ID: cur.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "assignment.annotation_updated", "assessment", t.aid, meta); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]Annotation{"annotation": annotationOf(cur.Rev, x.ID, x.FileID, x.Page, x.X, x.Y, x.W, x.H, x.Body, x.CreatedAt, x.UpdatedAt)})
}

// myAnnotations answers GET /app/me/classes/{id}/assignments/{aid}/annotations[?rev=N]:
// {published, rev, latest_rev, annotations}, the professor's annotations on
// one of the student's revisions (the latest by default), only once the
// assignment's grades are published (before: published false, none). 404
// without a submission of the student's to an open assignment of the class
// (an active member's).
func (s *Service) myAnnotations(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	aid, err := pathID(r, "aid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	sub, err := q.MyAnnotatedSubmission(ctx, dbq.MyAnnotatedSubmissionParams{AssessmentID: aid, ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
	if err != nil {
		return noRows(err)
	}
	rev, err := revParam(r, sub.Rev)
	if err != nil {
		return err
	}
	out := []Annotation{}
	if sub.Published {
		revision, err := q.AssignmentRevisionOf(ctx, dbq.AssignmentRevisionOfParams{SubmissionID: sub.ID, Rev: rev, OrgID: a.ActiveOrgID})
		if err != nil {
			return noRows(err)
		}
		if out, err = listAnnotations(r, q, a.ActiveOrgID, revision, rev); err != nil {
			return err
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"published": sub.Published, "rev": rev, "latest_rev": sub.Rev, "annotations": out})
}
