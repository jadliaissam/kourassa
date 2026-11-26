package phd

// Yearly progress reports for PhD records (M13-T03a).
// Spec: docs/specs/phd.md "Yearly progress reports (M13-T03a)".

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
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
	"github.com/jadliaissam/kourassa/backend/internal/notify"
)

const (
	// MaxYearlyReports bounds how many yearly reports one PhD record can hold.
	MaxYearlyReports = 20
	// MaxYearlyReportFiles bounds how many files one yearly report can attach.
	MaxYearlyReportFiles = 5

	maxReportSummary = 10000
	maxReviewerNote  = 10000
	minReportYear    = 1990
	maxReportYear    = 2099
)

var yearLabelRe = regexp.MustCompile(`^[0-9]{4}-[0-9]{4}$`)

// YearlyReportFile is one file attached to a yearly report.
type YearlyReportFile struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Mime string    `json:"mime"`
	Size int64     `json:"size"`
}

// YearlyReport is a yearly progress report as the API returns it.
type YearlyReport struct {
	ID             uuid.UUID          `json:"id"`
	PhdID          uuid.UUID          `json:"phd_id"`
	YearLabel      string             `json:"year_label"`
	SummaryMD      string             `json:"summary_md"`
	State          string             `json:"state"`
	ReviewerNoteMD string             `json:"reviewer_note_md"`
	ReviewedAt     *time.Time         `json:"reviewed_at"`
	ReviewedBy     *uuid.UUID         `json:"reviewed_by"`
	ReviewerName   string             `json:"reviewer_name"`
	Files          []YearlyReportFile `json:"files"`
	CreatedAt      time.Time          `json:"created_at"`
	UpdatedAt      time.Time          `json:"updated_at"`
}

// validateYearLabel accepts an academic year "YYYY-YYYY" whose second year
// follows the first (1990-1991 .. 2099-2100).
func validateYearLabel(s string) (string, error) {
	s = strings.TrimSpace(s)
	bad := httpx.BadRequest("invalid_year_label", "year_label must be an academic year such as 2025-2026")
	if !yearLabelRe.MatchString(s) {
		return "", bad
	}
	y1, _ := strconv.Atoi(s[:4])
	y2, _ := strconv.Atoi(s[5:])
	if y1 < minReportYear || y1 > maxReportYear || y2 != y1+1 {
		return "", bad
	}
	return s, nil
}

func validateSummary(s string) (string, error) {
	out, err := validateMarkdownCode(s, maxReportSummary, "invalid_summary", "summary_md of 1 to 10000 characters is required")
	if err != nil {
		return "", err
	}
	if out == "" {
		return "", httpx.BadRequest("invalid_summary", "summary_md of 1 to 10000 characters is required")
	}
	return out, nil
}

func validateFileIDs(ids []uuid.UUID) error {
	if len(ids) > MaxYearlyReportFiles {
		return httpx.BadRequest("invalid_files", "a yearly report attaches at most 5 files")
	}
	seen := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		if id == uuid.Nil || seen[id] {
			return httpx.BadRequest("invalid_files", "file_ids must be distinct valid file IDs")
		}
		seen[id] = true
	}
	return nil
}

var errReportReviewed = httpx.Conflict("report_reviewed", "a reviewed report can no longer be changed")

var errInvalidReportFile = httpx.BadRequest("invalid_file_id", "a file is not one you uploaded for a PhD yearly report")

// precheckReport runs the cheap refusals of a student write (record access,
// read-only record, a reviewed report when reportID is set) and loads the
// caller's PhD report files (purpose phd_report, owned by the caller, in the
// active org), then checks those files in the bucket. It runs in its own
// read-only transaction, so no bucket call happens while a write transaction
// holds locks and none happens for a write that would be refused anyway;
// the write transaction repeats every check under its locks.
func (s *Service) precheckReport(ctx context.Context, a auth.Actor, phdID uuid.UUID, reportID *uuid.UUID, ids []uuid.UUID) ([]dbq.File, error) {
	fs := make([]dbq.File, 0, len(ids))
	if err := db.InTx(ctx, s.pool, db.Scope{OrgID: a.ActiveOrgID, AccountID: a.AccountID, Role: a.Kind, ReadOnly: true}, func(tx pgx.Tx) error {
		fs = fs[:0]
		q := dbq.New(tx)
		rec, err := q.GetMyPhdRecord(ctx, dbq.GetMyPhdRecordParams{ID: phdID, OrgID: a.ActiveOrgID, StudentID: a.AccountID})
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if reason := ReadOnlyReason(rec.State, rec.OrgArchivedAt, rec.MembershipStatus, rec.SupervisorStatus); reason != "" {
			return httpx.Conflict(reason, "this PhD record is read-only")
		}
		if reportID != nil {
			state, err := q.GetPhdYearlyReportState(ctx, dbq.GetPhdYearlyReportStateParams{ID: *reportID, PhdID: rec.ID, OrgID: rec.OrgID})
			if err != nil {
				return notFoundIfNoRows(err)
			}
			if state != "submitted" {
				return errReportReviewed
			}
		}
		for _, id := range ids {
			f, err := q.GetOrgFile(ctx, dbq.GetOrgFileParams{ID: id, OrgID: &a.ActiveOrgID})
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && (f.Purpose != files.PurposePhdReport || f.OwnerID != a.AccountID)) {
				return errInvalidReportFile
			} else if err != nil {
				return err
			}
			fs = append(fs, f)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if len(fs) > 0 && s.files == nil {
		return nil, files.ErrNotConfigured
	}
	for _, f := range fs {
		if err := s.files.CheckUploaded(ctx, f); err != nil {
			return nil, err
		}
	}
	return fs, nil
}

// attachReportFiles links fs to the report, in order, re-checking each file
// under the write transaction.
func attachReportFiles(ctx context.Context, q *dbq.Queries, a auth.Actor, rep dbq.PhdYearlyReport, fs []dbq.File) error {
	for i, f := range fs {
		cur, err := q.GetOrgFile(ctx, dbq.GetOrgFileParams{ID: f.ID, OrgID: &a.ActiveOrgID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (cur.Purpose != files.PurposePhdReport || cur.OwnerID != a.AccountID)) {
			return errInvalidReportFile
		} else if err != nil {
			return err
		}
		if err := q.MarkFileUploaded(ctx, dbq.MarkFileUploadedParams{ID: f.ID, OrgID: f.OrgID}); err != nil {
			return err
		}
		if err := q.AddPhdYearlyReportFile(ctx, dbq.AddPhdYearlyReportFileParams{
			ReportID: rep.ID,
			FileID:   f.ID,
			OrgID:    rep.OrgID,
			PhdID:    rep.PhdID,
			Position: int32(i),
		}); err != nil {
			return err
		}
	}
	return nil
}

func listReportViews(ctx context.Context, q *dbq.Queries, phdID, orgID uuid.UUID) ([]YearlyReport, error) {
	rows, err := q.ListPhdYearlyReports(ctx, dbq.ListPhdYearlyReportsParams{PhdID: phdID, OrgID: orgID, Lim: MaxYearlyReports})
	if err != nil {
		return nil, err
	}
	byReport := make(map[uuid.UUID][]YearlyReportFile, len(rows))
	if len(rows) > 0 {
		ids := make([]uuid.UUID, len(rows))
		for i, r := range rows {
			ids[i] = r.ID
		}
		frows, err := q.ListPhdYearlyReportFilesBatch(ctx, dbq.ListPhdYearlyReportFilesBatchParams{OrgID: orgID, ReportIds: ids})
		if err != nil {
			return nil, err
		}
		for _, f := range frows {
			byReport[f.ReportID] = append(byReport[f.ReportID], YearlyReportFile{ID: f.ID, Name: f.Name, Mime: f.Mime, Size: f.Size})
		}
	}
	out := make([]YearlyReport, 0, len(rows))
	for _, r := range rows {
		fs := byReport[r.ID]
		if fs == nil {
			fs = []YearlyReportFile{}
		}
		out = append(out, YearlyReport{
			ID:             r.ID,
			PhdID:          r.PhdID,
			YearLabel:      r.YearLabel,
			SummaryMD:      r.SummaryMd,
			State:          r.State,
			ReviewerNoteMD: r.ReviewerNoteMd,
			ReviewedAt:     r.ReviewedAt,
			ReviewedBy:     r.ReviewedBy,
			ReviewerName:   r.ReviewerName,
			Files:          fs,
			CreatedAt:      r.CreatedAt,
			UpdatedAt:      r.UpdatedAt,
		})
	}
	return out, nil
}

func reportView(ctx context.Context, q *dbq.Queries, phdID, orgID, reportID uuid.UUID) (YearlyReport, error) {
	all, err := listReportViews(ctx, q, phdID, orgID)
	if err != nil {
		return YearlyReport{}, err
	}
	for _, r := range all {
		if r.ID == reportID {
			return r, nil
		}
	}
	return YearlyReport{}, httpx.NotFound("not_found")
}

func writeReportList(ctx context.Context, w http.ResponseWriter, q *dbq.Queries, phdID, orgID uuid.UUID) error {
	out, err := listReportViews(ctx, q, phdID, orgID)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]YearlyReport{"reports": out})
}

func notifyReportEvent(ctx context.Context, q *dbq.Queries, orgID, phdID, supervisorID, studentID uuid.UUID, phdTitle string, actorID uuid.UUID, supervisorActive bool, rep dbq.PhdYearlyReport, event string) error {
	return notifyParticipants(ctx, q, orgID, phdID, supervisorID, studentID, actorID, supervisorActive, notify.PhdReport, map[string]any{
		"phd":        phdID,
		"phd_title":  phdTitle,
		"report":     rep.ID,
		"year_label": rep.YearLabel,
		"event":      event,
	})
}

// professorPhdAccess checks that the caller is an active member of the
// active org and the record's supervisor or linked co-supervisor.
func professorPhdAccess(ctx context.Context, q *dbq.Queries, a auth.Actor, id uuid.UUID) error {
	member, err := q.IsActiveMember(ctx, dbq.IsActiveMemberParams{OrgID: a.ActiveOrgID, ProfessorID: a.AccountID})
	if err != nil {
		return err
	}
	if !member {
		return httpx.NotFound("not_found")
	}
	if _, err := q.GetPhdRecordAccess(ctx, dbq.GetPhdRecordAccessParams{ID: id, OrgID: a.ActiveOrgID, ProfessorID: a.AccountID}); err != nil {
		return notFoundIfNoRows(err)
	}
	return nil
}

// listReports answers GET /app/phd/{id}/reports (supervisor or linked co-supervisor).
func (s *Service) listReports(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	if err := professorPhdAccess(ctx, q, a, id); err != nil {
		return err
	}
	return writeReportList(ctx, w, q, id, a.ActiveOrgID)
}

// listMyReports answers GET /app/me/phd/{id}/reports for the linked PhD student.
func (s *Service) listMyReports(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	if _, err := q.GetMyPhdRecord(ctx, dbq.GetMyPhdRecordParams{ID: id, OrgID: a.ActiveOrgID, StudentID: a.AccountID}); err != nil {
		return notFoundIfNoRows(err)
	}
	return writeReportList(ctx, w, q, id, a.ActiveOrgID)
}

// submitMyReport answers POST /app/me/phd/{id}/reports {year_label, summary_md, file_ids?}.
func (s *Service) submitMyReport(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Create); err != nil {
		return err
	}
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		YearLabel string      `json:"year_label"`
		SummaryMD string      `json:"summary_md"`
		FileIDs   []uuid.UUID `json:"file_ids"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, maxJSONBody); err != nil {
		return err
	}
	year, err := validateYearLabel(in.YearLabel)
	if err != nil {
		return err
	}
	summary, err := validateSummary(in.SummaryMD)
	if err != nil {
		return err
	}
	if err := validateFileIDs(in.FileIDs); err != nil {
		return err
	}
	ctx := r.Context()
	fs, err := s.precheckReport(ctx, a, id, nil, in.FileIDs)
	if err != nil {
		return err
	}

	var out YearlyReport
	if err := db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		rec, err := q.GetMyPhdRecordForUpdate(ctx, dbq.GetMyPhdRecordForUpdateParams{ID: id, OrgID: a.ActiveOrgID, StudentID: a.AccountID})
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if reason := ReadOnlyReason(rec.State, rec.OrgArchivedAt, rec.MembershipStatus, rec.SupervisorStatus); reason != "" {
			return httpx.Conflict(reason, "this PhD record is read-only")
		}
		n, err := q.CountPhdYearlyReports(ctx, dbq.CountPhdYearlyReportsParams{PhdID: rec.ID, OrgID: rec.OrgID})
		if err != nil {
			return err
		}
		if n >= MaxYearlyReports {
			return httpx.Conflict("report_limit", "a PhD record has at most 20 yearly reports")
		}
		rep, err := q.CreatePhdYearlyReport(ctx, dbq.CreatePhdYearlyReportParams{
			ID:        db.NewID(),
			OrgID:     rec.OrgID,
			PhdID:     rec.ID,
			YearLabel: year,
			SummaryMd: summary,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Conflict("report_exists", "a report for this academic year already exists")
		} else if err != nil {
			return err
		}
		if err := attachReportFiles(ctx, q, a, rep, fs); err != nil {
			return err
		}
		if err := q.TouchPhdRecordUpdated(ctx, dbq.TouchPhdRecordUpdatedParams{ID: rec.ID, OrgID: rec.OrgID}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, rec.OrgID, "phd.report_submitted", "phd", rec.ID, map[string]any{
			"report":     rep.ID,
			"year_label": rep.YearLabel,
			"files":      len(fs),
		}); err != nil {
			return err
		}
		if err := notifyReportEvent(ctx, q, rec.OrgID, rec.ID, rec.SupervisorID, rec.StudentID, rec.Title, a.AccountID, true, rep, "submitted"); err != nil {
			return err
		}
		out, err = reportView(ctx, q, rec.ID, rec.OrgID, rep.ID)
		return err
	}); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]YearlyReport{"report": out})
}

// patchMyReport answers PATCH /app/me/phd/{id}/reports/{reportId} {summary_md?, file_ids?}
// while the report is not reviewed yet. file_ids replaces the attached set.
func (s *Service) patchMyReport(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Update); err != nil {
		return err
	}
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	reportID, err := pathUUID(r, "reportId")
	if err != nil {
		return err
	}
	var in struct {
		SummaryMD opt[string]      `json:"summary_md"`
		FileIDs   opt[[]uuid.UUID] `json:"file_ids"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, maxJSONBody); err != nil {
		return err
	}
	var summary string
	if in.SummaryMD.Set {
		if in.SummaryMD.Val == nil {
			return httpx.BadRequest("invalid_summary", "summary_md of 1 to 10000 characters is required")
		}
		if summary, err = validateSummary(*in.SummaryMD.Val); err != nil {
			return err
		}
	}
	var fileIDs []uuid.UUID
	if in.FileIDs.Set {
		if in.FileIDs.Val == nil {
			return httpx.BadRequest("invalid_files", "file_ids must be a list of file IDs")
		}
		fileIDs = *in.FileIDs.Val
		if err := validateFileIDs(fileIDs); err != nil {
			return err
		}
	}
	ctx := r.Context()
	fs, err := s.precheckReport(ctx, a, id, &reportID, fileIDs)
	if err != nil {
		return err
	}

	var out YearlyReport
	if err := db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		rec, err := q.GetMyPhdRecordForUpdate(ctx, dbq.GetMyPhdRecordForUpdateParams{ID: id, OrgID: a.ActiveOrgID, StudentID: a.AccountID})
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if reason := ReadOnlyReason(rec.State, rec.OrgArchivedAt, rec.MembershipStatus, rec.SupervisorStatus); reason != "" {
			return httpx.Conflict(reason, "this PhD record is read-only")
		}
		rep, err := q.GetPhdYearlyReportForUpdate(ctx, dbq.GetPhdYearlyReportForUpdateParams{ID: reportID, PhdID: rec.ID, OrgID: rec.OrgID})
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if rep.State != "submitted" {
			return errReportReviewed
		}
		var fields []string
		if in.SummaryMD.Set && summary != rep.SummaryMd {
			fields = append(fields, "summary_md")
		}
		filesChanged := false
		if in.FileIDs.Set {
			cur, err := q.ListPhdYearlyReportFilesBatch(ctx, dbq.ListPhdYearlyReportFilesBatchParams{OrgID: rec.OrgID, ReportIds: []uuid.UUID{rep.ID}})
			if err != nil {
				return err
			}
			have := make([]uuid.UUID, len(cur))
			for i, f := range cur {
				have[i] = f.ID
			}
			if !slices.Equal(have, fileIDs) {
				filesChanged = true
				fields = append(fields, "files")
			}
		}
		if len(fields) == 0 {
			out, err = reportView(ctx, q, rec.ID, rec.OrgID, rep.ID)
			return err
		}
		if in.SummaryMD.Set && summary != rep.SummaryMd {
			if rep, err = q.UpdatePhdYearlyReportSummary(ctx, dbq.UpdatePhdYearlyReportSummaryParams{
				SummaryMd: summary, ID: rep.ID, PhdID: rep.PhdID, OrgID: rep.OrgID,
			}); err != nil {
				return err
			}
		} else if err := q.TouchPhdYearlyReport(ctx, dbq.TouchPhdYearlyReportParams{ID: rep.ID, PhdID: rep.PhdID, OrgID: rep.OrgID}); err != nil {
			return err
		}
		if filesChanged {
			if err := q.DeletePhdYearlyReportFiles(ctx, dbq.DeletePhdYearlyReportFilesParams{ReportID: rep.ID, PhdID: rep.PhdID, OrgID: rep.OrgID}); err != nil {
				return err
			}
			if err := attachReportFiles(ctx, q, a, rep, fs); err != nil {
				return err
			}
		}
		if err := q.TouchPhdRecordUpdated(ctx, dbq.TouchPhdRecordUpdatedParams{ID: rec.ID, OrgID: rec.OrgID}); err != nil {
			return err
		}
		meta := map[string]any{"report": rep.ID, "fields": fields}
		if filesChanged {
			meta["files"] = len(fs)
		}
		if err := audit.Org(ctx, q, a, rec.OrgID, "phd.report_updated", "phd", rec.ID, meta); err != nil {
			return err
		}
		if err := notifyReportEvent(ctx, q, rec.OrgID, rec.ID, rec.SupervisorID, rec.StudentID, rec.Title, a.AccountID, true, rep, "updated"); err != nil {
			return err
		}
		out, err = reportView(ctx, q, rec.ID, rec.OrgID, rep.ID)
		return err
	}); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]YearlyReport{"report": out})
}

// reviewReport answers PUT /app/phd/{id}/reports/{reportId}/review {reviewer_note_md?}
// (supervisor only). Reviewing again replaces the note; the same note is a no-op.
func (s *Service) reviewReport(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	reportID, err := pathUUID(r, "reportId")
	if err != nil {
		return err
	}
	var in struct {
		ReviewerNoteMD string `json:"reviewer_note_md"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, maxJSONBody); err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	rec, err := s.lockWritableSupervisorPhd(ctx, q, id, a.ActiveOrgID, a.AccountID, "unarchive this PhD record before reviewing reports")
	if err != nil {
		return err
	}
	note, err := validateMarkdownCode(in.ReviewerNoteMD, maxReviewerNote, "invalid_note", "reviewer_note_md has at most 10000 characters")
	if err != nil {
		return err
	}
	rep, err := q.GetPhdYearlyReportForUpdate(ctx, dbq.GetPhdYearlyReportForUpdateParams{ID: reportID, PhdID: rec.ID, OrgID: rec.OrgID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if rep.State == "reviewed" && rep.ReviewerNoteMd == note {
		out, err := reportView(ctx, q, rec.ID, rec.OrgID, rep.ID)
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, map[string]YearlyReport{"report": out})
	}
	first := rep.State != "reviewed"
	now := s.now()
	actor := a.AccountID
	rep, err = q.ReviewPhdYearlyReport(ctx, dbq.ReviewPhdYearlyReportParams{
		ReviewerNoteMd: note,
		ReviewedAt:     &now,
		ReviewedBy:     &actor,
		ID:             rep.ID,
		PhdID:          rec.ID,
		OrgID:          rec.OrgID,
	})
	if err != nil {
		return err
	}
	if err := q.TouchPhdRecordUpdated(ctx, dbq.TouchPhdRecordUpdatedParams{ID: rec.ID, OrgID: rec.OrgID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, rec.OrgID, "phd.report_reviewed", "phd", rec.ID, map[string]any{
		"report":     rep.ID,
		"year_label": rep.YearLabel,
		"first":      first,
		"has_note":   note != "",
	}); err != nil {
		return err
	}
	if err := notifyReportEvent(ctx, q, rec.OrgID, rec.ID, rec.SupervisorID, rec.StudentID, rec.Title, a.AccountID, false, rep, "reviewed"); err != nil {
		return err
	}
	out, err := reportView(ctx, q, rec.ID, rec.OrgID, rep.ID)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]YearlyReport{"report": out})
}

func (s *Service) serveReportFile(w http.ResponseWriter, r *http.Request, q *dbq.Queries, phdID, orgID uuid.UUID) error {
	if s.files == nil {
		return files.ErrNotConfigured
	}
	fileID, err := pathUUID(r, "fileId")
	if err != nil {
		return err
	}
	f, err := q.GetPhdYearlyReportFile(r.Context(), dbq.GetPhdYearlyReportFileParams{PhdID: phdID, OrgID: orgID, FileID: fileID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	return s.files.RedirectDownload(w, r, f)
}

// downloadReportFile answers GET /app/phd/{id}/reports/files/{fileId}/download
// (supervisor or linked co-supervisor).
func (s *Service) downloadReportFile(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	q := dbq.New(tx)
	if err := professorPhdAccess(r.Context(), q, a, id); err != nil {
		return err
	}
	return s.serveReportFile(w, r, q, id, a.ActiveOrgID)
}

// downloadMyReportFile answers GET /app/me/phd/{id}/reports/files/{fileId}/download
// for the linked PhD student.
func (s *Service) downloadMyReportFile(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	q := dbq.New(tx)
	if _, err := q.GetMyPhdRecord(r.Context(), dbq.GetMyPhdRecordParams{ID: id, OrgID: a.ActiveOrgID, StudentID: a.AccountID}); err != nil {
		return notFoundIfNoRows(err)
	}
	return s.serveReportFile(w, r, q, id, a.ActiveOrgID)
}
