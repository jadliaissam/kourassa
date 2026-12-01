package projects

// Versioned project report submissions (M12-T04a).
// Spec: docs/specs/projects.md "Versioned reports (M12-T04a)".

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/names"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
)

const (
	// MaxReports bounds how many report versions one project can hold.
	MaxReports = 50
	// MaxReportFiles bounds how many files can be attached to one report version.
	MaxReportFiles = 5

	maxReportNote = 10000
)

// ReportFile is one file attached to a project report version.
type ReportFile struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Mime string    `json:"mime"`
	Size int64     `json:"size"`
}

// Report is one immutable project report version as the API returns it.
type Report struct {
	ID              uuid.UUID        `json:"id"`
	ProjectID       uuid.UUID        `json:"project_id"`
	Rev             int32            `json:"rev"`
	NoteMD          string           `json:"note_md"`
	SubmittedBy     uuid.UUID        `json:"submitted_by"`
	SubmittedByName string           `json:"submitted_by_name"`
	Files           []ReportFile     `json:"files"`
	Feedback        []ReportFeedback `json:"feedback"`
	CreatedAt       time.Time        `json:"created_at"`
}

func writeReportList(w http.ResponseWriter, ctx context.Context, q *dbq.Queries, projectID, orgID uuid.UUID) error {
	rows, err := q.ListProjectReports(ctx, dbq.ListProjectReportsParams{
		ProjectID: projectID,
		OrgID:     orgID,
		Lim:       MaxReports,
	})
	if err != nil {
		return err
	}
	filesByReport := make(map[uuid.UUID][]ReportFile, len(rows))
	feedbackByReport := make(map[uuid.UUID][]ReportFeedback, len(rows))
	if len(rows) > 0 {
		ids := make([]uuid.UUID, len(rows))
		for i, r := range rows {
			ids[i] = r.ID
		}
		frows, err := q.ListProjectReportFilesBatch(ctx, dbq.ListProjectReportFilesBatchParams{
			OrgID:     orgID,
			ReportIds: ids,
		})
		if err != nil {
			return err
		}
		for _, f := range frows {
			filesByReport[f.ReportID] = append(filesByReport[f.ReportID], ReportFile{
				ID:   f.ID,
				Name: f.Name,
				Mime: f.Mime,
				Size: f.Size,
			})
		}
		fbrows, err := q.ListProjectReportFeedbackBatch(ctx, dbq.ListProjectReportFeedbackBatchParams{
			OrgID:     orgID,
			ReportIds: ids,
		})
		if err != nil {
			return err
		}
		for _, fb := range fbrows {
			feedbackByReport[fb.ReportID] = append(feedbackByReport[fb.ReportID], ReportFeedback{
				ID:         fb.ID,
				Status:     fb.Status,
				CommentMD:  fb.CommentMd,
				AuthorName: fb.AuthorName,
				CreatedAt:  fb.CreatedAt,
			})
		}
	}
	out := make([]Report, 0, len(rows))
	for _, r := range rows {
		fs := filesByReport[r.ID]
		if fs == nil {
			fs = []ReportFile{}
		}
		fbs := feedbackByReport[r.ID]
		if fbs == nil {
			fbs = []ReportFeedback{}
		}
		out = append(out, Report{
			ID:              r.ID,
			ProjectID:       r.ProjectID,
			Rev:             r.Rev,
			NoteMD:          r.NoteMd,
			SubmittedBy:     r.SubmittedBy,
			SubmittedByName: r.SubmittedByName,
			Files:           fs,
			Feedback:        fbs,
			CreatedAt:       r.CreatedAt,
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]Report{"reports": out})
}

// listReports answers GET /app/projects/{id}/reports for the supervising professor.
func (s *Service) listReports(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	p, err := q.GetProject(ctx, dbq.GetProjectParams{
		ID:           id,
		OrgID:        a.ActiveOrgID,
		SupervisorID: a.AccountID,
	})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	return writeReportList(w, ctx, q, p.ID, p.OrgID)
}

// listMyReports answers GET /app/me/projects/{id}/reports for a linked student.
func (s *Service) listMyReports(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	p, err := q.GetMyProject(ctx, dbq.GetMyProjectParams{
		ProjectID: id,
		OrgID:     a.ActiveOrgID,
		AccountID: a.AccountID,
	})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	return writeReportList(w, ctx, q, p.ID, p.OrgID)
}

// submitReport answers POST /app/me/projects/{id}/reports {note_md?, file_ids}.
func (s *Service) submitReport(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Create); err != nil {
		return err
	}
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		NoteMD  string      `json:"note_md"`
		FileIDs []uuid.UUID `json:"file_ids"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, maxJSONBody); err != nil {
		return err
	}
	note, err := validateMarkdownCode(in.NoteMD, maxReportNote, "invalid_note", "note_md has at most 10000 characters")
	if err != nil {
		return err
	}
	if len(in.FileIDs) == 0 || len(in.FileIDs) > MaxReportFiles {
		return httpx.BadRequest("invalid_files", "a report must attach between 1 and 5 files")
	}
	seen := make(map[uuid.UUID]bool, len(in.FileIDs))
	for _, fid := range in.FileIDs {
		if fid == uuid.Nil || seen[fid] {
			return httpx.BadRequest("invalid_files", "file_ids must be distinct valid file IDs")
		}
		seen[fid] = true
	}
	if s.files == nil {
		return files.ErrNotConfigured
	}

	ctx := r.Context()
	fs := make([]dbq.File, 0, len(in.FileIDs))
	if err := db.InTx(ctx, s.pool, db.Scope{OrgID: a.ActiveOrgID, AccountID: a.AccountID, Role: a.Kind, ReadOnly: true}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if _, err := q.GetMyProject(ctx, dbq.GetMyProjectParams{
			ProjectID: id,
			OrgID:     a.ActiveOrgID,
			AccountID: a.AccountID,
		}); err != nil {
			return notFoundIfNoRows(err)
		}
		for _, fid := range in.FileIDs {
			f, err := q.GetOrgFile(ctx, dbq.GetOrgFileParams{ID: fid, OrgID: &a.ActiveOrgID})
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && (f.Purpose != files.PurposeProjectReport || f.OwnerID != a.AccountID)) {
				return httpx.BadRequest("invalid_file_id", "a file is not one you uploaded for a project report")
			} else if err != nil {
				return err
			}
			fs = append(fs, f)
		}
		return nil
	}); err != nil {
		return err
	}
	for _, f := range fs {
		if err := s.files.CheckUploaded(ctx, f); err != nil {
			return err
		}
	}

	var (
		out  Report
		told []uuid.UUID
	)
	if err := db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		told = nil
		q := dbq.New(tx)
		p, err := q.GetMyProjectForUpdate(ctx, dbq.GetMyProjectForUpdateParams{
			ProjectID: id,
			OrgID:     a.ActiveOrgID,
			AccountID: a.AccountID,
		})
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if reason := ReadOnlyReason(p.State, p.OrgArchivedAt, p.MembershipStatus, p.SupervisorStatus); reason != "" {
			return httpx.Conflict(reason, readOnlyMessage(reason))
		}
		stats, err := q.GetProjectReportStats(ctx, dbq.GetProjectReportStatsParams{
			ProjectID: p.ID,
			OrgID:     p.OrgID,
		})
		if err != nil {
			return err
		}
		if stats.Count >= MaxReports {
			return httpx.Conflict("report_limit", "a project can have at most 50 report versions")
		}
		for _, f := range fs {
			if _, err := q.GetOrgFile(ctx, dbq.GetOrgFileParams{ID: f.ID, OrgID: &a.ActiveOrgID}); errors.Is(err, pgx.ErrNoRows) {
				return httpx.BadRequest("invalid_file_id", "a file is not one you uploaded for a project report")
			} else if err != nil {
				return err
			}
			if err := q.MarkFileUploaded(ctx, dbq.MarkFileUploadedParams{ID: f.ID, OrgID: f.OrgID}); err != nil {
				return err
			}
		}

		rev := stats.MaxRev + 1
		rep, err := q.CreateProjectReport(ctx, dbq.CreateProjectReportParams{
			ID:          db.NewID(),
			OrgID:       p.OrgID,
			ProjectID:   p.ID,
			Rev:         rev,
			NoteMd:      note,
			SubmittedBy: a.AccountID,
		})
		if err != nil {
			return err
		}
		reportFiles := make([]ReportFile, 0, len(fs))
		for i, f := range fs {
			if err := q.AddProjectReportFile(ctx, dbq.AddProjectReportFileParams{
				ReportID:  rep.ID,
				FileID:    f.ID,
				OrgID:     p.OrgID,
				ProjectID: p.ID,
				Position:  int32(i),
			}); err != nil {
				return err
			}
			reportFiles = append(reportFiles, ReportFile{
				ID:   f.ID,
				Name: f.Name,
				Mime: f.Mime,
				Size: f.Size,
			})
		}
		if err := q.TouchProjectUpdatedInOrg(ctx, dbq.TouchProjectUpdatedInOrgParams{
			ID:    p.ID,
			OrgID: p.OrgID,
		}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, p.OrgID, "project.report_submitted", "project", p.ID, map[string]any{
			"report": rep.ID,
			"rev":    rev,
			"files":  len(fs),
		}); err != nil {
			return err
		}
		told, err = notify.Accounts(ctx, q, p.OrgID, nil, []uuid.UUID{p.SupervisorID}, notify.ProjectReportSubmitted, map[string]any{
			"project":       p.ID,
			"project_title": p.Title,
			"report":        rep.ID,
			"rev":           rev,
		}, a.AccountID)
		if err != nil {
			return err
		}
		if err := notify.Tell(ctx, q, told, notify.ProjectReportSubmitted); err != nil {
			return err
		}
		acc, err := q.GetAccount(ctx, a.AccountID)
		if err != nil {
			return err
		}
		out = Report{
			ID:              rep.ID,
			ProjectID:       rep.ProjectID,
			Rev:             rep.Rev,
			NoteMD:          rep.NoteMd,
			SubmittedBy:     rep.SubmittedBy,
			SubmittedByName: names.Pick(acc.DisplayName, acc.DisplayNameAr, db.ScopeLocale(ctx, a.Scope())),
			Files:           reportFiles,
			Feedback:        []ReportFeedback{},
			CreatedAt:       rep.CreatedAt,
		}
		return nil
	}); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]Report{"report": out})
}

func (s *Service) serveReportFileDownload(w http.ResponseWriter, r *http.Request, q *dbq.Queries, projectID, orgID uuid.UUID) error {
	if s.files == nil {
		return files.ErrNotConfigured
	}
	fileID, err := pathUUID(r, "fileId")
	if err != nil {
		return err
	}
	f, err := q.GetProjectReportFile(r.Context(), dbq.GetProjectReportFileParams{
		ProjectID: projectID,
		OrgID:     orgID,
		FileID:    fileID,
	})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	return s.files.RedirectDownload(w, r, f)
}

// downloadReportFile answers GET /app/projects/{id}/reports/files/{fileId}/download for the supervising professor.
func (s *Service) downloadReportFile(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	q := dbq.New(tx)
	p, err := q.GetProject(r.Context(), dbq.GetProjectParams{
		ID:           id,
		OrgID:        a.ActiveOrgID,
		SupervisorID: a.AccountID,
	})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	return s.serveReportFileDownload(w, r, q, p.ID, p.OrgID)
}

// downloadMyReportFile answers GET /app/me/projects/{id}/reports/files/{fileId}/download for a linked student.
func (s *Service) downloadMyReportFile(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	q := dbq.New(tx)
	p, err := q.GetMyProject(r.Context(), dbq.GetMyProjectParams{
		ProjectID: id,
		OrgID:     a.ActiveOrgID,
		AccountID: a.AccountID,
	})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	return s.serveReportFileDownload(w, r, q, p.ID, p.OrgID)
}
