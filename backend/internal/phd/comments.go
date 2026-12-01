package phd

// Comments on PhD records (M13-T01a).
// Spec: docs/specs/phd.md "Model, co-supervisors, comments, access (M13-T01a)".

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/names"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
)

const maxCommentLen = 10000

// TargetKinds are the supported comment target kinds.
var TargetKinds = []string{"record", "stage", "report", "publication"}

// Comment is one immutable comment on a PhD record.
type Comment struct {
	ID         uuid.UUID  `json:"id"`
	PhdID      uuid.UUID  `json:"phd_id"`
	AuthorID   uuid.UUID  `json:"author_id"`
	AuthorName string     `json:"author_name"`
	AuthorKind string     `json:"author_kind"`
	TargetKind string     `json:"target_kind"`
	TargetID   *uuid.UUID `json:"target_id"`
	BodyMD     string     `json:"body_md"`
	CreatedAt  time.Time  `json:"created_at"`
}

func commentPage(ctx context.Context, q *dbq.Queries, phdID, orgID uuid.UUID, lim int, beforeAt *time.Time, beforeID *uuid.UUID) ([]Comment, string, error) {
	rows, err := q.ListPhdComments(ctx, dbq.ListPhdCommentsParams{
		PhdID:    phdID,
		OrgID:    orgID,
		BeforeID: beforeID,
		BeforeAt: beforeAt,
		Lim:      int32(lim + 1),
	})
	if err != nil {
		return nil, "", err
	}
	hasMore := len(rows) > lim
	if hasMore {
		rows = rows[:lim]
	}
	out := make([]Comment, 0, len(rows))
	for _, r := range rows {
		out = append(out, Comment{
			ID:         r.ID,
			PhdID:      r.PhdID,
			AuthorID:   r.AuthorID,
			AuthorName: r.AuthorName,
			AuthorKind: r.AuthorKind,
			TargetKind: r.TargetKind,
			TargetID:   r.TargetID,
			BodyMD:     r.BodyMd,
			CreatedAt:  r.CreatedAt,
		})
	}
	var next string
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		next = cursor(last.CreatedAt, last.ID)
	}
	return out, next, nil
}

type commentInput struct {
	BodyMD     string     `json:"body_md"`
	TargetKind string     `json:"target_kind"`
	TargetID   *uuid.UUID `json:"target_id"`
}

func parseCommentInput(w http.ResponseWriter, r *http.Request) (body, targetKind string, targetID *uuid.UUID, err error) {
	var in commentInput
	if err := httpx.DecodeJSONLimit(w, r, &in, maxJSONBody); err != nil {
		return "", "", nil, err
	}
	body, err = validateMarkdownCode(in.BodyMD, maxCommentLen, "invalid_body", "body_md of 1 to 10000 characters is required")
	if err != nil {
		return "", "", nil, err
	}
	if body == "" {
		return "", "", nil, httpx.BadRequest("invalid_body", "body_md of 1 to 10000 characters is required")
	}
	targetKind = in.TargetKind
	if targetKind == "" {
		targetKind = "record"
	} else if !slices.Contains(TargetKinds, targetKind) {
		return "", "", nil, httpx.BadRequest("invalid_target_kind", "target_kind must be record, stage, report or publication")
	}
	if in.TargetID != nil && *in.TargetID == uuid.Nil {
		return "", "", nil, httpx.BadRequest("invalid_target_id", "target_id must be a valid UUID")
	}
	return body, targetKind, in.TargetID, nil
}

func notifyParticipants(
	ctx context.Context, q *dbq.Queries,
	orgID, phdID, supervisorID, studentID, actorID uuid.UUID,
	supervisorActive bool, kind string, payload any,
) error {
	var recipients []uuid.UUID
	st, err := q.GetOrgStudentAccountForPhd(ctx, dbq.GetOrgStudentAccountForPhdParams{ID: studentID, OrgID: &orgID})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err == nil && st.Status == "active" {
		recipients = append(recipients, studentID)
	}
	if supervisorActive {
		recipients = append(recipients, supervisorID)
	}
	cosupIDs, err := q.ListActivePhdCosupervisorIDs(ctx, dbq.ListActivePhdCosupervisorIDsParams{PhdID: phdID, OrgID: orgID})
	if err != nil {
		return err
	}
	recipients = append(recipients, cosupIDs...)

	told, err := notify.Accounts(ctx, q, orgID, nil, recipients, kind, payload, actorID)
	if err != nil {
		return err
	}
	return notify.Tell(ctx, q, told, kind)
}

func (s *Service) postComment(
	ctx context.Context, q *dbq.Queries, a auth.Actor,
	phdID, orgID, supervisorID, studentID uuid.UUID, phdTitle, supervisorStatus, membershipStatus string,
	body, targetKind string, targetID *uuid.UUID,
) (Comment, error) {
	// A report comment must name a yearly report of this PhD record (M13-T03a).
	if targetKind == "report" {
		if targetID == nil {
			return Comment{}, httpx.BadRequest("invalid_target_id", "target_id must name a yearly report of this PhD record")
		}
		ok, err := q.PhdYearlyReportExists(ctx, dbq.PhdYearlyReportExistsParams{ID: *targetID, PhdID: phdID, OrgID: orgID})
		if err != nil {
			return Comment{}, err
		}
		if !ok {
			return Comment{}, httpx.BadRequest("invalid_target_id", "target_id must name a yearly report of this PhD record")
		}
	}
	// A publication comment must name a deliverable of this PhD record (M13-T04a).
	if targetKind == "publication" {
		if targetID == nil {
			return Comment{}, httpx.BadRequest("invalid_target_id", "target_id must name a publication of this PhD record")
		}
		ok, err := q.PhdDeliverableExists(ctx, dbq.PhdDeliverableExistsParams{ID: *targetID, PhdID: phdID, OrgID: orgID})
		if err != nil {
			return Comment{}, err
		}
		if !ok {
			return Comment{}, httpx.BadRequest("invalid_target_id", "target_id must name a publication of this PhD record")
		}
	}
	c, err := q.CreatePhdComment(ctx, dbq.CreatePhdCommentParams{
		ID:         db.NewID(),
		OrgID:      orgID,
		PhdID:      phdID,
		AuthorID:   a.AccountID,
		TargetKind: targetKind,
		TargetID:   targetID,
		BodyMd:     body,
	})
	if err != nil {
		return Comment{}, err
	}
	if err := q.TouchPhdRecordUpdated(ctx, dbq.TouchPhdRecordUpdatedParams{ID: phdID, OrgID: orgID}); err != nil {
		return Comment{}, err
	}
	if err := audit.Org(ctx, q, a, orgID, "phd.comment_created", "phd", phdID, map[string]any{
		"comment":     c.ID,
		"target_kind": c.TargetKind,
	}); err != nil {
		return Comment{}, err
	}

	if err := notifyParticipants(ctx, q, orgID, phdID, supervisorID, studentID, a.AccountID,
		supervisorStatus == "active" && membershipStatus == "active",
		notify.PhdComment, map[string]any{
			"phd":         phdID,
			"phd_title":   phdTitle,
			"comment":     c.ID,
			"target_kind": c.TargetKind,
		}); err != nil {
		return Comment{}, err
	}

	acc, err := q.GetAccount(ctx, a.AccountID)
	if err != nil {
		return Comment{}, err
	}
	return Comment{
		ID:         c.ID,
		PhdID:      c.PhdID,
		AuthorID:   c.AuthorID,
		AuthorName: names.Pick(acc.DisplayName, acc.DisplayNameAr, db.ScopeLocale(ctx, a.Scope())),
		AuthorKind: acc.Kind,
		TargetKind: c.TargetKind,
		TargetID:   c.TargetID,
		BodyMD:     c.BodyMd,
		CreatedAt:  c.CreatedAt,
	}, nil
}

// listComments answers GET /app/phd/{id}/comments.
func (s *Service) listComments(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	lim, beforeAt, beforeID, err := parsePageParams(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	member, err := q.IsActiveMember(ctx, dbq.IsActiveMemberParams{OrgID: a.ActiveOrgID, ProfessorID: a.AccountID})
	if err != nil {
		return err
	}
	if !member {
		return httpx.NotFound("not_found")
	}
	if _, err := q.GetPhdRecordAccess(ctx, dbq.GetPhdRecordAccessParams{
		ID:          id,
		OrgID:       a.ActiveOrgID,
		ProfessorID: a.AccountID,
	}); err != nil {
		return notFoundIfNoRows(err)
	}
	comments, next, err := commentPage(ctx, q, id, a.ActiveOrgID, lim, beforeAt, beforeID)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"comments": comments, "next": next})
}

// createComment answers POST /app/phd/{id}/comments.
func (s *Service) createComment(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	body, targetKind, targetID, err := parseCommentInput(w, r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	acc, err := q.GetPhdRecordAccessForUpdate(ctx, dbq.GetPhdRecordAccessForUpdateParams{
		ID:          id,
		OrgID:       a.ActiveOrgID,
		ProfessorID: a.AccountID,
	})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if err := s.checkProfessorOrgWritable(ctx, q, acc.OrgID, a.AccountID); err != nil {
		return err
	}
	if acc.State == "archived" {
		return httpx.Conflict("phd_archived", "unarchive this PhD record before commenting")
	}
	c, err := s.postComment(ctx, q, a, acc.ID, acc.OrgID, acc.SupervisorID, acc.StudentID, acc.Title, acc.SupervisorStatus, acc.MembershipStatus, body, targetKind, targetID)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]Comment{"comment": c})
}

// listMyComments answers GET /app/me/phd/{id}/comments.
func (s *Service) listMyComments(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	lim, beforeAt, beforeID, err := parsePageParams(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	if _, err := q.GetMyPhdRecord(ctx, dbq.GetMyPhdRecordParams{
		ID:        id,
		OrgID:     a.ActiveOrgID,
		StudentID: a.AccountID,
	}); err != nil {
		return notFoundIfNoRows(err)
	}
	comments, next, err := commentPage(ctx, q, id, a.ActiveOrgID, lim, beforeAt, beforeID)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"comments": comments, "next": next})
}

// createMyComment answers POST /app/me/phd/{id}/comments.
func (s *Service) createMyComment(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	body, targetKind, targetID, err := parseCommentInput(w, r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	rec, err := q.GetMyPhdRecordForUpdate(ctx, dbq.GetMyPhdRecordForUpdateParams{
		ID:        id,
		OrgID:     a.ActiveOrgID,
		StudentID: a.AccountID,
	})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if reason := ReadOnlyReason(rec.State, rec.OrgArchivedAt, rec.MembershipStatus, rec.SupervisorStatus); reason != "" {
		return httpx.Conflict(reason, "this PhD record is read-only")
	}
	c, err := s.postComment(ctx, q, a, rec.ID, rec.OrgID, rec.SupervisorID, rec.StudentID, rec.Title, rec.SupervisorStatus, rec.MembershipStatus, body, targetKind, targetID)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]Comment{"comment": c})
}
