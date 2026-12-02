package projects

// Feedback on project report versions (M12-T05a).
// Spec: docs/specs/projects.md "Report feedback (M12-T05a)".

import (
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

const (
	// MaxReportFeedback bounds how many feedback entries one report version can hold.
	MaxReportFeedback = 50

	maxReportFeedbackComment = 10000
)

// FeedbackStatuses are the supported report feedback statuses.
var FeedbackStatuses = []string{"approved", "needs_revision", "commented"}

// ReportFeedback is one immutable supervisor feedback entry on a report version.
type ReportFeedback struct {
	ID         uuid.UUID `json:"id"`
	Status     string    `json:"status"`
	CommentMD  string    `json:"comment_md"`
	AuthorName string    `json:"author_name"`
	CreatedAt  time.Time `json:"created_at"`
}

// postReportFeedback answers POST /app/projects/{id}/reports/{rid}/feedback {status, comment_md?}.
func (s *Service) postReportFeedback(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	rid, err := pathUUID(r, "rid")
	if err != nil {
		return err
	}
	var in struct {
		Status    string `json:"status"`
		CommentMD string `json:"comment_md"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, maxJSONBody); err != nil {
		return err
	}
	if !slices.Contains(FeedbackStatuses, in.Status) {
		return httpx.BadRequest("invalid_status", "status must be approved, needs_revision or commented")
	}
	comment, err := validateMarkdownCode(in.CommentMD, maxReportFeedbackComment, "invalid_comment", "comment_md has at most 10000 characters")
	if err != nil {
		return err
	}
	if in.Status == "commented" && comment == "" {
		return httpx.BadRequest("invalid_comment", "comment_md is required when status is commented")
	}

	ctx := r.Context()
	q := dbq.New(tx)
	p, err := s.lockWritableProfessorProject(ctx, q, id, a.ActiveOrgID, a.AccountID, "unarchive this project before posting report feedback")
	if err != nil {
		return err
	}
	rep, err := q.GetProjectReportForFeedback(ctx, dbq.GetProjectReportForFeedbackParams{
		ID:        rid,
		ProjectID: p.ID,
		OrgID:     p.OrgID,
	})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	count, err := q.CountProjectReportFeedback(ctx, dbq.CountProjectReportFeedbackParams{
		ReportID:  rep.ID,
		ProjectID: p.ID,
		OrgID:     p.OrgID,
	})
	if err != nil {
		return err
	}
	if count >= MaxReportFeedback {
		return httpx.Conflict("feedback_limit", "a report version can have at most 50 feedback entries")
	}

	fb, err := q.CreateProjectReportFeedback(ctx, dbq.CreateProjectReportFeedbackParams{
		ID:        db.NewID(),
		OrgID:     p.OrgID,
		ProjectID: p.ID,
		ReportID:  rep.ID,
		AuthorID:  a.AccountID,
		Status:    in.Status,
		CommentMd: comment,
	})
	if err != nil {
		return err
	}
	if err := q.TouchProjectUpdated(ctx, dbq.TouchProjectUpdatedParams{
		ID:           p.ID,
		OrgID:        p.OrgID,
		SupervisorID: a.AccountID,
	}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, p.OrgID, "project.report_feedback", "project", p.ID, map[string]any{
		"report":   rep.ID,
		"rev":      rep.Rev,
		"feedback": fb.ID,
		"status":   fb.Status,
	}); err != nil {
		return err
	}
	told, err := notifyProjectStudents(ctx, q, p.OrgID, p.ID, a.AccountID, notify.ProjectReportFeedback, map[string]any{
		"project":       p.ID,
		"project_title": p.Title,
		"report":        rep.ID,
		"rev":           rep.Rev,
		"status":        fb.Status,
	})
	if err != nil {
		return err
	}
	if err := notify.Tell(ctx, q, told, notify.ProjectReportFeedback); err != nil {
		return err
	}
	acc, err := q.GetAccount(ctx, a.AccountID)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]ReportFeedback{
		"feedback": {
			ID:         fb.ID,
			Status:     fb.Status,
			CommentMD:  fb.CommentMd,
			AuthorName: names.Pick(acc.DisplayName, acc.DisplayNameAr, db.ScopeLocale(ctx, a.Scope())),
			CreatedAt:  fb.CreatedAt,
		},
	})
}
