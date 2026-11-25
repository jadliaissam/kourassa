package phd

// Thesis stages for PhD records (M13-T02a).
// Spec: docs/specs/phd.md "Thesis stages (M13-T02a)".

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
)

const (
	// MaxStages bounds how many thesis stages one PhD record can hold.
	MaxStages = 100

	maxStageTitleLen    = 200
	maxStageDescription = 10000
)

// StageStatuses are the supported thesis stage completion states.
var StageStatuses = []string{"todo", "in_progress", "done"}

// Stage is a thesis stage as the API returns it.
type Stage struct {
	ID            uuid.UUID  `json:"id"`
	PhdID         uuid.UUID  `json:"phd_id"`
	Title         string     `json:"title"`
	DescriptionMD string     `json:"description_md"`
	Status        string     `json:"status"`
	DueOn         *string    `json:"due_on"`
	Position      int        `json:"position"`
	CompletedAt   *time.Time `json:"completed_at"`
	CreatedBy     uuid.UUID  `json:"created_by"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

func stageView(s dbq.PhdStage) Stage {
	return Stage{
		ID:            s.ID,
		PhdID:         s.PhdID,
		Title:         s.Title,
		DescriptionMD: s.DescriptionMd,
		Status:        s.Status,
		DueOn:         formatDate(s.DueOn),
		Position:      int(s.Position),
		CompletedAt:   s.CompletedAt,
		CreatedBy:     s.CreatedBy,
		CreatedAt:     s.CreatedAt,
		UpdatedAt:     s.UpdatedAt,
	}
}

func stageViews(rows []dbq.PhdStage) []Stage {
	out := make([]Stage, 0, len(rows))
	for _, r := range rows {
		out = append(out, stageView(r))
	}
	return out
}

func parseDueOnOpt(raw *string) (*time.Time, error) {
	if raw == nil {
		return nil, nil
	}
	v := strings.TrimSpace(*raw)
	if v == "" {
		return nil, nil
	}
	t, err := time.Parse(dateLayout, v)
	if err != nil {
		return nil, httpx.BadRequest("invalid_due_on", "due_on must be formatted as YYYY-MM-DD")
	}
	return &t, nil
}

func (s *Service) lockWritableSupervisorPhd(ctx context.Context, q *dbq.Queries, id, orgID, actorID uuid.UUID, archivedMsg string) (dbq.PhdRecord, error) {
	rec, err := s.lockSupervisorPhd(ctx, q, id, orgID, actorID)
	if err != nil {
		return dbq.PhdRecord{}, err
	}
	if rec.State == "archived" {
		return dbq.PhdRecord{}, httpx.Conflict("phd_archived", archivedMsg)
	}
	return rec, nil
}

func writeStageList(ctx context.Context, w http.ResponseWriter, q *dbq.Queries, phdID, orgID uuid.UUID) error {
	rows, err := q.ListPhdStages(ctx, dbq.ListPhdStagesParams{
		PhdID: phdID,
		OrgID: orgID,
		Lim:   MaxStages,
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]Stage{"stages": stageViews(rows)})
}

func notifyStageEvent(ctx context.Context, q *dbq.Queries, rec dbq.PhdRecord, actorID uuid.UUID, st dbq.PhdStage, event string) error {
	payload := map[string]any{
		"phd":         rec.ID,
		"phd_title":   rec.Title,
		"stage":       st.ID,
		"stage_title": st.Title,
		"event":       event,
	}
	return notifyParticipants(ctx, q, rec.OrgID, rec.ID, rec.SupervisorID, rec.StudentID, actorID, false, notify.PhdStage, payload)
}

// listStages answers GET /app/phd/{id}/stages (supervisor or linked co-supervisor).
func (s *Service) listStages(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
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
	return writeStageList(ctx, w, q, id, a.ActiveOrgID)
}

// createStage answers POST /app/phd/{id}/stages (supervisor only).
func (s *Service) createStage(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Title         string  `json:"title"`
		DescriptionMD string  `json:"description_md"`
		DueOn         *string `json:"due_on"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, maxJSONBody); err != nil {
		return err
	}

	ctx := r.Context()
	q := dbq.New(tx)
	rec, err := s.lockWritableSupervisorPhd(ctx, q, id, a.ActiveOrgID, a.AccountID, "unarchive this PhD record before adding stages")
	if err != nil {
		return err
	}
	title, err := validateLine(in.Title, true, maxStageTitleLen, "invalid_title", "a title of 1 to 200 characters is required")
	if err != nil {
		return err
	}
	desc, err := validateMarkdownCode(in.DescriptionMD, maxStageDescription, "invalid_description", "description_md has at most 10000 characters")
	if err != nil {
		return err
	}
	dueOn, err := parseDueOnOpt(in.DueOn)
	if err != nil {
		return err
	}
	cnt, err := q.CountPhdStages(ctx, dbq.CountPhdStagesParams{PhdID: rec.ID, OrgID: rec.OrgID})
	if err != nil {
		return err
	}
	if cnt >= MaxStages {
		return httpx.Conflict("stage_limit", "a PhD record has at most 100 stages")
	}

	st, err := q.CreatePhdStage(ctx, dbq.CreatePhdStageParams{
		ID:            db.NewID(),
		OrgID:         rec.OrgID,
		PhdID:         rec.ID,
		Title:         title,
		DescriptionMd: desc,
		DueOn:         dueOn,
		Position:      cnt,
		CreatedBy:     a.AccountID,
	})
	if err != nil {
		return err
	}
	if err := q.TouchPhdRecordUpdated(ctx, dbq.TouchPhdRecordUpdatedParams{ID: rec.ID, OrgID: rec.OrgID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, rec.OrgID, "phd.stage_created", "phd", rec.ID, map[string]any{
		"stage":   st.ID,
		"has_due": st.DueOn != nil,
	}); err != nil {
		return err
	}
	if err := notifyStageEvent(ctx, q, rec, a.AccountID, st, "created"); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]Stage{"stage": stageView(st)})
}

// patchStage answers PATCH /app/phd/{id}/stages/{stageId} (supervisor only).
func (s *Service) patchStage(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	stageID, err := pathUUID(r, "stageId")
	if err != nil {
		return err
	}
	var in struct {
		Title         opt[string] `json:"title"`
		DescriptionMD opt[string] `json:"description_md"`
		DueOn         opt[string] `json:"due_on"`
		Status        opt[string] `json:"status"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, maxJSONBody); err != nil {
		return err
	}

	ctx := r.Context()
	q := dbq.New(tx)
	rec, err := s.lockWritableSupervisorPhd(ctx, q, id, a.ActiveOrgID, a.AccountID, "unarchive this PhD record before editing stages")
	if err != nil {
		return err
	}
	before, err := q.GetPhdStageForUpdate(ctx, dbq.GetPhdStageForUpdateParams{
		ID:    stageID,
		PhdID: rec.ID,
		OrgID: rec.OrgID,
	})
	if err != nil {
		return notFoundIfNoRows(err)
	}

	next := before
	if in.Title.Set {
		if in.Title.Val == nil {
			return httpx.BadRequest("invalid_title", "a title of 1 to 200 characters is required")
		}
		if next.Title, err = validateLine(*in.Title.Val, true, maxStageTitleLen, "invalid_title", "a title of 1 to 200 characters is required"); err != nil {
			return err
		}
	}
	if in.DescriptionMD.Set {
		if in.DescriptionMD.Val == nil {
			return httpx.BadRequest("invalid_description", "description_md has at most 10000 characters")
		}
		if next.DescriptionMd, err = validateMarkdownCode(*in.DescriptionMD.Val, maxStageDescription, "invalid_description", "description_md has at most 10000 characters"); err != nil {
			return err
		}
	}
	if in.DueOn.Set {
		if next.DueOn, err = parseDueOnOpt(in.DueOn.Val); err != nil {
			return err
		}
	}
	if in.Status.Set {
		if in.Status.Val == nil || !slices.Contains(StageStatuses, *in.Status.Val) {
			return httpx.BadRequest("invalid_status", "status must be todo, in_progress or done")
		}
		next.Status = *in.Status.Val
	}
	if next.Status == "done" {
		if before.Status != "done" {
			t := s.now()
			next.CompletedAt = &t
		}
	} else {
		next.CompletedAt = nil
	}

	fields := changedStageFields(before, next)
	if len(fields) == 0 {
		return httpx.JSON(w, http.StatusOK, map[string]Stage{"stage": stageView(before)})
	}

	updated, err := q.UpdatePhdStage(ctx, dbq.UpdatePhdStageParams{
		ID:            stageID,
		PhdID:         rec.ID,
		OrgID:         rec.OrgID,
		Title:         next.Title,
		DescriptionMd: next.DescriptionMd,
		Status:        next.Status,
		DueOn:         next.DueOn,
		CompletedAt:   next.CompletedAt,
	})
	if err != nil {
		return err
	}
	if err := q.TouchPhdRecordUpdated(ctx, dbq.TouchPhdRecordUpdatedParams{ID: rec.ID, OrgID: rec.OrgID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, rec.OrgID, "phd.stage_updated", "phd", rec.ID, map[string]any{
		"stage":  stageID,
		"fields": fields,
		"status": updated.Status,
	}); err != nil {
		return err
	}
	if before.Status != "done" && updated.Status == "done" {
		if err := notifyStageEvent(ctx, q, rec, a.AccountID, updated, "completed"); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]Stage{"stage": stageView(updated)})
}

func changedStageFields(a, b dbq.PhdStage) []string {
	var out []string
	if a.Title != b.Title {
		out = append(out, "title")
	}
	if a.DescriptionMd != b.DescriptionMd {
		out = append(out, "description_md")
	}
	if !sameTimePtr(a.DueOn, b.DueOn) {
		out = append(out, "due_on")
	}
	if a.Status != b.Status {
		out = append(out, "status")
	}
	return out
}

// reorderStages answers PUT /app/phd/{id}/stages/reorder {ids} (supervisor only).
func (s *Service) reorderStages(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		IDs []uuid.UUID `json:"ids"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, maxJSONBody); err != nil {
		return err
	}

	ctx := r.Context()
	q := dbq.New(tx)
	rec, err := s.lockWritableSupervisorPhd(ctx, q, id, a.ActiveOrgID, a.AccountID, "unarchive this PhD record before reordering stages")
	if err != nil {
		return err
	}
	current, err := q.PhdStageIDs(ctx, dbq.PhdStageIDsParams{PhdID: rec.ID, OrgID: rec.OrgID})
	if err != nil {
		return err
	}
	given, have := slices.Clone(in.IDs), slices.Clone(current)
	cmp := func(x, y uuid.UUID) int { return strings.Compare(x.String(), y.String()) }
	slices.SortFunc(given, cmp)
	slices.SortFunc(have, cmp)
	if len(given) == 0 || !slices.Equal(given, have) {
		return httpx.BadRequest("invalid_order", "ids must be an exact permutation of the PhD record's stages")
	}

	n, err := q.ReorderPhdStages(ctx, dbq.ReorderPhdStagesParams{
		Ids:   in.IDs,
		PhdID: rec.ID,
		OrgID: rec.OrgID,
	})
	if err != nil {
		return err
	}
	if n > 0 {
		if err := q.TouchPhdRecordUpdated(ctx, dbq.TouchPhdRecordUpdatedParams{ID: rec.ID, OrgID: rec.OrgID}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, rec.OrgID, "phd.stages_reordered", "phd", rec.ID, map[string]any{"moved": n}); err != nil {
			return err
		}
	}
	return writeStageList(ctx, w, q, rec.ID, rec.OrgID)
}

// deleteStage answers DELETE /app/phd/{id}/stages/{stageId} (supervisor only).
func (s *Service) deleteStage(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	stageID, err := pathUUID(r, "stageId")
	if err != nil {
		return err
	}

	ctx := r.Context()
	q := dbq.New(tx)
	rec, err := s.lockWritableSupervisorPhd(ctx, q, id, a.ActiveOrgID, a.AccountID, "unarchive this PhD record before deleting stages")
	if err != nil {
		return err
	}
	pos, err := q.DeletePhdStage(ctx, dbq.DeletePhdStageParams{
		ID:    stageID,
		PhdID: rec.ID,
		OrgID: rec.OrgID,
	})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if err := q.ClosePhdStageGap(ctx, dbq.ClosePhdStageGapParams{
		PhdID:    rec.ID,
		OrgID:    rec.OrgID,
		Position: pos,
	}); err != nil {
		return err
	}
	if err := q.TouchPhdRecordUpdated(ctx, dbq.TouchPhdRecordUpdatedParams{ID: rec.ID, OrgID: rec.OrgID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, rec.OrgID, "phd.stage_deleted", "phd", rec.ID, map[string]any{"stage": stageID}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// listMyStages answers GET /app/me/phd/{id}/stages for a linked PhD student.
func (s *Service) listMyStages(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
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
	return writeStageList(ctx, w, q, id, a.ActiveOrgID)
}
