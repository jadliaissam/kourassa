package projects

// Project goals and milestones with deadlines (M12-T02a).
// Spec: docs/specs/projects.md "Milestones (M12-T02a)".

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
	// MaxMilestones bounds how many milestones one project can hold.
	MaxMilestones = 100

	maxMilestoneDescription = 10000
	localLayout             = "2006-01-02T15:04"
)

// MilestoneStatuses are the supported milestone completion states.
var MilestoneStatuses = []string{"todo", "in_progress", "done"}

// Milestone is a project milestone as the API returns it.
type Milestone struct {
	ID            uuid.UUID  `json:"id"`
	ProjectID     uuid.UUID  `json:"project_id"`
	Title         string     `json:"title"`
	DescriptionMD string     `json:"description_md"`
	DueAt         *time.Time `json:"due_at"`
	Position      int        `json:"position"`
	Status        string     `json:"status"`
	CompletedAt   *time.Time `json:"completed_at"`
	CreatedBy     uuid.UUID  `json:"created_by"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

func milestoneView(m dbq.ProjectMilestone) Milestone {
	return Milestone{
		ID:            m.ID,
		ProjectID:     m.ProjectID,
		Title:         m.Title,
		DescriptionMD: m.DescriptionMd,
		DueAt:         m.DueAt,
		Position:      int(m.Position),
		Status:        m.Status,
		CompletedAt:   m.CompletedAt,
		CreatedBy:     m.CreatedBy,
		CreatedAt:     m.CreatedAt,
		UpdatedAt:     m.UpdatedAt,
	}
}

func milestoneViews(rows []dbq.ProjectMilestone) []Milestone {
	out := make([]Milestone, 0, len(rows))
	for _, r := range rows {
		out = append(out, milestoneView(r))
	}
	return out
}

func parseDueAtOpt(ctx context.Context, q *dbq.Queries, orgID uuid.UUID, raw *string) (*time.Time, error) {
	if raw == nil {
		return nil, nil
	}
	v := strings.TrimSpace(*raw)
	if v == "" {
		return nil, nil
	}
	org, err := q.GetOrg(ctx, orgID)
	if err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(org.Timezone)
	if err != nil {
		loc = time.UTC
	}
	t, err := time.ParseInLocation(localLayout, v, loc)
	if err != nil {
		return nil, httpx.BadRequest("invalid_due_at", "due_at must be a local date and time, YYYY-MM-DDTHH:MM")
	}
	u := t.UTC()
	return &u, nil
}

func readOnlyMessage(reason string) string {
	switch reason {
	case "project_archived":
		return "this project is archived"
	case "org_archived":
		return "this organization is archived"
	case "supervisor_inactive":
		return "this project's supervisor is inactive"
	}
	return "this project is read-only"
}

func milestoneNotifyPayload(projectID uuid.UUID, projectTitle string, m dbq.ProjectMilestone, includeNullDue bool) map[string]any {
	p := map[string]any{
		"project":         projectID,
		"project_title":   projectTitle,
		"milestone":       m.ID,
		"milestone_title": m.Title,
	}
	if m.DueAt != nil {
		p["due_at"] = m.DueAt.UTC().Format(time.RFC3339)
	} else if includeNullDue {
		p["due_at"] = nil
	}
	return p
}

func notifyProjectStudents(ctx context.Context, q *dbq.Queries, orgID, projectID, actorID uuid.UUID, kind string, payload any) ([]uuid.UUID, error) {
	ids, err := q.ListActiveProjectStudentIDs(ctx, dbq.ListActiveProjectStudentIDsParams{
		ProjectID: projectID,
		OrgID:     orgID,
	})
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	return notify.Accounts(ctx, q, orgID, nil, ids, kind, payload, actorID)
}

func (s *Service) lockWritableProfessorProject(ctx context.Context, q *dbq.Queries, id, orgID, supervisorID uuid.UUID, archivedMsg string) (dbq.Project, error) {
	p, err := q.GetProjectForUpdate(ctx, dbq.GetProjectForUpdateParams{
		ID:           id,
		OrgID:        orgID,
		SupervisorID: supervisorID,
	})
	if err != nil {
		return dbq.Project{}, notFoundIfNoRows(err)
	}
	if err := s.checkProfessorOrgWritable(ctx, q, p.OrgID, supervisorID); err != nil {
		return dbq.Project{}, err
	}
	if p.State == "archived" {
		return dbq.Project{}, httpx.Conflict("project_archived", archivedMsg)
	}
	return p, nil
}

// listMilestones answers GET /app/projects/{id}/milestones.
func (s *Service) listMilestones(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	if _, err := q.GetProject(ctx, dbq.GetProjectParams{ID: id, OrgID: a.ActiveOrgID, SupervisorID: a.AccountID}); err != nil {
		return notFoundIfNoRows(err)
	}
	rows, err := q.ListProjectMilestones(ctx, dbq.ListProjectMilestonesParams{
		ProjectID: id,
		OrgID:     a.ActiveOrgID,
		Lim:       MaxMilestones,
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]Milestone{"milestones": milestoneViews(rows)})
}

// createMilestone answers POST /app/projects/{id}/milestones.
func (s *Service) createMilestone(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Title         string  `json:"title"`
		DescriptionMD string  `json:"description_md"`
		DueAt         *string `json:"due_at"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, maxJSONBody); err != nil {
		return err
	}
	title, err := validateLine(in.Title, true, maxTitleLen, "invalid_title", "a title of 1 to 200 characters is required")
	if err != nil {
		return err
	}
	desc, err := validateMarkdown(in.DescriptionMD, maxMilestoneDescription, "description_md has at most 10000 characters")
	if err != nil {
		return err
	}

	ctx := r.Context()
	q := dbq.New(tx)
	p, err := s.lockWritableProfessorProject(ctx, q, id, a.ActiveOrgID, a.AccountID, "unarchive this project before adding milestones")
	if err != nil {
		return err
	}
	dueAt, err := parseDueAtOpt(ctx, q, p.OrgID, in.DueAt)
	if err != nil {
		return err
	}
	cnt, err := q.CountProjectMilestones(ctx, dbq.CountProjectMilestonesParams{ProjectID: p.ID, OrgID: p.OrgID})
	if err != nil {
		return err
	}
	if cnt >= MaxMilestones {
		return httpx.Conflict("milestone_limit", "a project has at most 100 milestones")
	}

	m, err := q.CreateProjectMilestone(ctx, dbq.CreateProjectMilestoneParams{
		ID:            db.NewID(),
		OrgID:         p.OrgID,
		ProjectID:     p.ID,
		Title:         title,
		DescriptionMd: desc,
		DueAt:         dueAt,
		Position:      cnt,
		CreatedBy:     a.AccountID,
	})
	if err != nil {
		return err
	}
	if err := q.TouchProjectUpdated(ctx, dbq.TouchProjectUpdatedParams{ID: p.ID, OrgID: p.OrgID, SupervisorID: a.AccountID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, p.OrgID, "project.milestone_created", "project", p.ID, map[string]any{
		"milestone": m.ID,
		"has_due":   m.DueAt != nil,
	}); err != nil {
		return err
	}
	told, err := notifyProjectStudents(ctx, q, p.OrgID, p.ID, a.AccountID, notify.ProjectMilestoneCreated,
		milestoneNotifyPayload(p.ID, p.Title, m, false))
	if err != nil {
		return err
	}
	if err := notify.Tell(ctx, q, told, notify.ProjectMilestoneCreated); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]Milestone{"milestone": milestoneView(m)})
}

// patchMilestone answers PATCH /app/projects/{id}/milestones/{mid}.
func (s *Service) patchMilestone(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	mid, err := pathUUID(r, "mid")
	if err != nil {
		return err
	}
	var in struct {
		Title         opt[string] `json:"title"`
		DescriptionMD opt[string] `json:"description_md"`
		DueAt         opt[string] `json:"due_at"`
		Status        opt[string] `json:"status"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, maxJSONBody); err != nil {
		return err
	}

	ctx := r.Context()
	q := dbq.New(tx)
	p, err := s.lockWritableProfessorProject(ctx, q, id, a.ActiveOrgID, a.AccountID, "unarchive this project before editing milestones")
	if err != nil {
		return err
	}
	before, err := q.GetProjectMilestoneForUpdate(ctx, dbq.GetProjectMilestoneForUpdateParams{
		ID:        mid,
		ProjectID: p.ID,
		OrgID:     p.OrgID,
	})
	if err != nil {
		return notFoundIfNoRows(err)
	}

	next := before
	if in.Title.Set {
		if in.Title.Val == nil {
			return httpx.BadRequest("invalid_title", "a title of 1 to 200 characters is required")
		}
		if next.Title, err = validateLine(*in.Title.Val, true, maxTitleLen, "invalid_title", "a title of 1 to 200 characters is required"); err != nil {
			return err
		}
	}
	if in.DescriptionMD.Set {
		if in.DescriptionMD.Val == nil {
			return httpx.BadRequest("invalid_description", "description_md has at most 10000 characters")
		}
		if next.DescriptionMd, err = validateMarkdown(*in.DescriptionMD.Val, maxMilestoneDescription, "description_md has at most 10000 characters"); err != nil {
			return err
		}
	}
	if in.DueAt.Set {
		if next.DueAt, err = parseDueAtOpt(ctx, q, p.OrgID, in.DueAt.Val); err != nil {
			return err
		}
	}
	if in.Status.Set {
		if in.Status.Val == nil || !slices.Contains(MilestoneStatuses, *in.Status.Val) {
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

	fields := changedMilestoneFields(before, next)
	if len(fields) == 0 {
		return httpx.JSON(w, http.StatusOK, map[string]Milestone{"milestone": milestoneView(before)})
	}

	updated, err := q.UpdateProjectMilestone(ctx, dbq.UpdateProjectMilestoneParams{
		ID:            mid,
		ProjectID:     p.ID,
		OrgID:         p.OrgID,
		Title:         next.Title,
		DescriptionMd: next.DescriptionMd,
		DueAt:         next.DueAt,
		Status:        next.Status,
		CompletedAt:   next.CompletedAt,
	})
	if err != nil {
		return err
	}
	if err := q.TouchProjectUpdated(ctx, dbq.TouchProjectUpdatedParams{ID: p.ID, OrgID: p.OrgID, SupervisorID: a.AccountID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, p.OrgID, "project.milestone_updated", "project", p.ID, map[string]any{
		"milestone": mid,
		"fields":    fields,
		"status":    updated.Status,
	}); err != nil {
		return err
	}
	if !sameTimePtr(before.DueAt, updated.DueAt) {
		told, err := notifyProjectStudents(ctx, q, p.OrgID, p.ID, a.AccountID, notify.ProjectMilestoneDue,
			milestoneNotifyPayload(p.ID, p.Title, updated, true))
		if err != nil {
			return err
		}
		if err := notify.Tell(ctx, q, told, notify.ProjectMilestoneDue); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]Milestone{"milestone": milestoneView(updated)})
}

func changedMilestoneFields(a, b dbq.ProjectMilestone) []string {
	var out []string
	if a.Title != b.Title {
		out = append(out, "title")
	}
	if a.DescriptionMd != b.DescriptionMd {
		out = append(out, "description_md")
	}
	if !sameTimePtr(a.DueAt, b.DueAt) {
		out = append(out, "due_at")
	}
	if a.Status != b.Status {
		out = append(out, "status")
	}
	return out
}

// reorderMilestones answers PUT /app/projects/{id}/milestones/reorder {ids}.
func (s *Service) reorderMilestones(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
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
	p, err := s.lockWritableProfessorProject(ctx, q, id, a.ActiveOrgID, a.AccountID, "unarchive this project before reordering milestones")
	if err != nil {
		return err
	}
	current, err := q.ProjectMilestoneIDs(ctx, dbq.ProjectMilestoneIDsParams{ProjectID: p.ID, OrgID: p.OrgID})
	if err != nil {
		return err
	}
	given, have := slices.Clone(in.IDs), slices.Clone(current)
	cmp := func(x, y uuid.UUID) int { return strings.Compare(x.String(), y.String()) }
	slices.SortFunc(given, cmp)
	slices.SortFunc(have, cmp)
	if len(given) == 0 || !slices.Equal(given, have) {
		return httpx.BadRequest("invalid_order", "ids must be an exact permutation of the project's milestones")
	}

	n, err := q.ReorderProjectMilestones(ctx, dbq.ReorderProjectMilestonesParams{
		Ids:       in.IDs,
		ProjectID: p.ID,
		OrgID:     p.OrgID,
	})
	if err != nil {
		return err
	}
	if n > 0 {
		if err := q.TouchProjectUpdated(ctx, dbq.TouchProjectUpdatedParams{ID: p.ID, OrgID: p.OrgID, SupervisorID: a.AccountID}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, p.OrgID, "project.milestone_reordered", "project", p.ID, map[string]any{"moved": n}); err != nil {
			return err
		}
	}
	rows, err := q.ListProjectMilestones(ctx, dbq.ListProjectMilestonesParams{
		ProjectID: p.ID,
		OrgID:     p.OrgID,
		Lim:       MaxMilestones,
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string][]Milestone{"milestones": milestoneViews(rows)})
}

// deleteMilestone answers DELETE /app/projects/{id}/milestones/{mid}.
func (s *Service) deleteMilestone(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	mid, err := pathUUID(r, "mid")
	if err != nil {
		return err
	}

	ctx := r.Context()
	q := dbq.New(tx)
	p, err := s.lockWritableProfessorProject(ctx, q, id, a.ActiveOrgID, a.AccountID, "unarchive this project before deleting milestones")
	if err != nil {
		return err
	}
	pos, err := q.DeleteProjectMilestone(ctx, dbq.DeleteProjectMilestoneParams{
		ID:        mid,
		ProjectID: p.ID,
		OrgID:     p.OrgID,
	})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if err := q.CloseProjectMilestoneGap(ctx, dbq.CloseProjectMilestoneGapParams{
		ProjectID: p.ID,
		OrgID:     p.OrgID,
		Position:  pos,
	}); err != nil {
		return err
	}
	if err := q.TouchProjectUpdated(ctx, dbq.TouchProjectUpdatedParams{ID: p.ID, OrgID: p.OrgID, SupervisorID: a.AccountID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, p.OrgID, "project.milestone_deleted", "project", p.ID, map[string]any{"milestone": mid}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// listMyMilestones answers GET /app/me/projects/{id}/milestones for a linked student.
func (s *Service) listMyMilestones(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	if _, err := q.GetMyProject(ctx, dbq.GetMyProjectParams{
		ProjectID: id,
		OrgID:     a.ActiveOrgID,
		AccountID: a.AccountID,
	}); err != nil {
		return notFoundIfNoRows(err)
	}
	rows, err := q.ListProjectMilestones(ctx, dbq.ListProjectMilestonesParams{
		ProjectID: id,
		OrgID:     a.ActiveOrgID,
		Lim:       MaxMilestones,
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]Milestone{"milestones": milestoneViews(rows)})
}

// patchMyMilestoneStatus answers PATCH /app/me/projects/{id}/milestones/{mid} {status}.
func (s *Service) patchMyMilestoneStatus(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	mid, err := pathUUID(r, "mid")
	if err != nil {
		return err
	}
	var in struct {
		Status string `json:"status"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, maxJSONBody); err != nil {
		return err
	}
	if !slices.Contains(MilestoneStatuses, in.Status) {
		return httpx.BadRequest("invalid_status", "status must be todo, in_progress or done")
	}

	ctx := r.Context()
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
	before, err := q.GetProjectMilestoneForUpdate(ctx, dbq.GetProjectMilestoneForUpdateParams{
		ID:        mid,
		ProjectID: p.ID,
		OrgID:     p.OrgID,
	})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if before.Status == in.Status {
		return httpx.JSON(w, http.StatusOK, map[string]Milestone{"milestone": milestoneView(before)})
	}

	var completedAt *time.Time
	if in.Status == "done" {
		t := s.now()
		completedAt = &t
	}
	updated, err := q.UpdateProjectMilestoneStatus(ctx, dbq.UpdateProjectMilestoneStatusParams{
		ID:          mid,
		ProjectID:   p.ID,
		OrgID:       p.OrgID,
		Status:      in.Status,
		CompletedAt: completedAt,
	})
	if err != nil {
		return err
	}
	if err := q.TouchProjectUpdatedInOrg(ctx, dbq.TouchProjectUpdatedInOrgParams{ID: p.ID, OrgID: p.OrgID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, p.OrgID, "project.milestone_status", "project", p.ID, map[string]any{
		"milestone": mid,
		"from":      before.Status,
		"to":        in.Status,
	}); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]Milestone{"milestone": milestoneView(updated)})
}
