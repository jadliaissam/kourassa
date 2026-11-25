package projects

// Project meetings with agenda and minutes (M12-T03a).
// Spec: docs/specs/projects.md "Meetings (M12-T03a)".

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
	// MaxMeetings bounds how many meetings one project can hold.
	MaxMeetings = 200

	maxMeetingAgenda  = 10000
	maxMeetingMinutes = 20000
)

// MeetingStates are the supported meeting lifecycle states.
var MeetingStates = []string{"scheduled", "held", "cancelled"}

// Meeting is a project meeting as the API returns it.
type Meeting struct {
	ID          uuid.UUID `json:"id"`
	ProjectID   uuid.UUID `json:"project_id"`
	Title       string    `json:"title"`
	ScheduledAt time.Time `json:"scheduled_at"`
	Location    string    `json:"location"`
	AgendaMD    string    `json:"agenda_md"`
	MinutesMD   string    `json:"minutes_md"`
	State       string    `json:"state"`
	CreatedBy   uuid.UUID `json:"created_by"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func meetingView(m dbq.ProjectMeeting) Meeting {
	return Meeting{
		ID:          m.ID,
		ProjectID:   m.ProjectID,
		Title:       m.Title,
		ScheduledAt: m.ScheduledAt.UTC(),
		Location:    m.Location,
		AgendaMD:    m.AgendaMd,
		MinutesMD:   m.MinutesMd,
		State:       m.State,
		CreatedBy:   m.CreatedBy,
		CreatedAt:   m.CreatedAt,
		UpdatedAt:   m.UpdatedAt,
	}
}

func meetingViews(rows []dbq.ProjectMeeting) []Meeting {
	out := make([]Meeting, 0, len(rows))
	for _, r := range rows {
		out = append(out, meetingView(r))
	}
	return out
}

func parseScheduledAt(ctx context.Context, q *dbq.Queries, orgID uuid.UUID, raw string) (time.Time, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return time.Time{}, httpx.BadRequest("invalid_scheduled_at", "scheduled_at must be a local YYYY-MM-DDTHH:MM or RFC3339 timestamp")
	}
	if t, err := time.Parse(time.RFC3339Nano, v); err == nil {
		return t.UTC(), nil
	}
	org, err := q.GetOrg(ctx, orgID)
	if err != nil {
		return time.Time{}, err
	}
	loc, err := time.LoadLocation(org.Timezone)
	if err != nil {
		loc = time.UTC
	}
	t, err := time.ParseInLocation(localLayout, v, loc)
	if err != nil {
		return time.Time{}, httpx.BadRequest("invalid_scheduled_at", "scheduled_at must be a local YYYY-MM-DDTHH:MM or RFC3339 timestamp")
	}
	return t.UTC(), nil
}

func meetingNotifyPayload(projectID uuid.UUID, projectTitle string, m dbq.ProjectMeeting, includeState bool) map[string]any {
	p := map[string]any{
		"project":       projectID,
		"project_title": projectTitle,
		"meeting":       m.ID,
		"meeting_title": m.Title,
		"scheduled_at":  m.ScheduledAt.UTC().Format(time.RFC3339),
	}
	if includeState {
		p["state"] = m.State
	}
	return p
}

func writeMeetingList(w http.ResponseWriter, ctx context.Context, q *dbq.Queries, projectID, orgID uuid.UUID) error {
	rows, err := q.ListProjectMeetings(ctx, dbq.ListProjectMeetingsParams{
		ProjectID: projectID,
		OrgID:     orgID,
		Lim:       MaxMeetings,
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]Meeting{"meetings": meetingViews(rows)})
}

// listMeetings answers GET /app/projects/{id}/meetings.
func (s *Service) listMeetings(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	if _, err := q.GetProject(ctx, dbq.GetProjectParams{ID: id, OrgID: a.ActiveOrgID, SupervisorID: a.AccountID}); err != nil {
		return notFoundIfNoRows(err)
	}
	return writeMeetingList(w, ctx, q, id, a.ActiveOrgID)
}

// createMeeting answers POST /app/projects/{id}/meetings.
func (s *Service) createMeeting(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Title       string `json:"title"`
		ScheduledAt string `json:"scheduled_at"`
		Location    string `json:"location"`
		AgendaMD    string `json:"agenda_md"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, maxJSONBody); err != nil {
		return err
	}

	ctx := r.Context()
	q := dbq.New(tx)
	p, err := s.lockWritableProfessorProject(ctx, q, id, a.ActiveOrgID, a.AccountID, "unarchive this project before scheduling meetings")
	if err != nil {
		return err
	}

	title, err := validateLine(in.Title, true, maxTitleLen, "invalid_title", "a title of 1 to 200 characters is required")
	if err != nil {
		return err
	}
	scheduledAt, err := parseScheduledAt(ctx, q, p.OrgID, in.ScheduledAt)
	if err != nil {
		return err
	}
	location, err := validateLine(in.Location, false, maxShortLen, "invalid_location", "location has at most 200 characters")
	if err != nil {
		return err
	}
	agenda, err := validateMarkdownCode(in.AgendaMD, maxMeetingAgenda, "invalid_agenda", "agenda_md has at most 10000 characters")
	if err != nil {
		return err
	}

	cnt, err := q.CountProjectMeetings(ctx, dbq.CountProjectMeetingsParams{ProjectID: p.ID, OrgID: p.OrgID})
	if err != nil {
		return err
	}
	if cnt >= MaxMeetings {
		return httpx.Conflict("meeting_limit", "a project has at most 200 meetings")
	}

	m, err := q.CreateProjectMeeting(ctx, dbq.CreateProjectMeetingParams{
		ID:          db.NewID(),
		OrgID:       p.OrgID,
		ProjectID:   p.ID,
		Title:       title,
		ScheduledAt: scheduledAt,
		Location:    location,
		AgendaMd:    agenda,
		CreatedBy:   a.AccountID,
	})
	if err != nil {
		return err
	}
	if err := q.TouchProjectUpdated(ctx, dbq.TouchProjectUpdatedParams{ID: p.ID, OrgID: p.OrgID, SupervisorID: a.AccountID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, p.OrgID, "project.meeting_created", "project", p.ID, map[string]any{
		"meeting":      m.ID,
		"scheduled_at": m.ScheduledAt.UTC().Format(time.RFC3339),
	}); err != nil {
		return err
	}
	told, err := notifyProjectStudents(ctx, q, p.OrgID, p.ID, a.AccountID, notify.ProjectMeetingScheduled,
		meetingNotifyPayload(p.ID, p.Title, m, false))
	if err != nil {
		return err
	}
	if err := notify.Tell(ctx, q, told, notify.ProjectMeetingScheduled); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]Meeting{"meeting": meetingView(m)})
}

// patchMeeting answers PATCH /app/projects/{id}/meetings/{mid}.
func (s *Service) patchMeeting(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	mid, err := pathUUID(r, "mid")
	if err != nil {
		return err
	}
	var in struct {
		Title       opt[string] `json:"title"`
		ScheduledAt opt[string] `json:"scheduled_at"`
		Location    opt[string] `json:"location"`
		AgendaMD    opt[string] `json:"agenda_md"`
		MinutesMD   opt[string] `json:"minutes_md"`
		State       opt[string] `json:"state"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, maxJSONBody); err != nil {
		return err
	}

	ctx := r.Context()
	q := dbq.New(tx)
	p, err := s.lockWritableProfessorProject(ctx, q, id, a.ActiveOrgID, a.AccountID, "unarchive this project before editing meetings")
	if err != nil {
		return err
	}
	before, err := q.GetProjectMeetingForUpdate(ctx, dbq.GetProjectMeetingForUpdateParams{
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
	if in.ScheduledAt.Set {
		if in.ScheduledAt.Val == nil {
			return httpx.BadRequest("invalid_scheduled_at", "scheduled_at must be a local YYYY-MM-DDTHH:MM or RFC3339 timestamp")
		}
		if next.ScheduledAt, err = parseScheduledAt(ctx, q, p.OrgID, *in.ScheduledAt.Val); err != nil {
			return err
		}
	}
	if in.Location.Set {
		if in.Location.Val == nil {
			return httpx.BadRequest("invalid_location", "location has at most 200 characters")
		}
		if next.Location, err = validateLine(*in.Location.Val, false, maxShortLen, "invalid_location", "location has at most 200 characters"); err != nil {
			return err
		}
	}
	if in.AgendaMD.Set {
		if in.AgendaMD.Val == nil {
			return httpx.BadRequest("invalid_agenda", "agenda_md has at most 10000 characters")
		}
		if next.AgendaMd, err = validateMarkdownCode(*in.AgendaMD.Val, maxMeetingAgenda, "invalid_agenda", "agenda_md has at most 10000 characters"); err != nil {
			return err
		}
	}
	if in.MinutesMD.Set {
		if in.MinutesMD.Val == nil {
			return httpx.BadRequest("invalid_minutes", "minutes_md has at most 20000 characters")
		}
		if next.MinutesMd, err = validateMarkdownCode(*in.MinutesMD.Val, maxMeetingMinutes, "invalid_minutes", "minutes_md has at most 20000 characters"); err != nil {
			return err
		}
	}
	if in.State.Set {
		if in.State.Val == nil || !slices.Contains(MeetingStates, *in.State.Val) {
			return httpx.BadRequest("invalid_state", "state must be scheduled, held or cancelled")
		}
		next.State = *in.State.Val
	}

	fields := changedMeetingFields(before, next)
	if len(fields) == 0 {
		return httpx.JSON(w, http.StatusOK, map[string]Meeting{"meeting": meetingView(before)})
	}

	updated, err := q.UpdateProjectMeeting(ctx, dbq.UpdateProjectMeetingParams{
		ID:          mid,
		ProjectID:   p.ID,
		OrgID:       p.OrgID,
		Title:       next.Title,
		ScheduledAt: next.ScheduledAt,
		Location:    next.Location,
		AgendaMd:    next.AgendaMd,
		MinutesMd:   next.MinutesMd,
		State:       next.State,
	})
	if err != nil {
		return err
	}
	if err := q.TouchProjectUpdated(ctx, dbq.TouchProjectUpdatedParams{ID: p.ID, OrgID: p.OrgID, SupervisorID: a.AccountID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, p.OrgID, "project.meeting_updated", "project", p.ID, map[string]any{
		"meeting": mid,
		"fields":  fields,
		"state":   updated.State,
	}); err != nil {
		return err
	}
	rescheduled := !before.ScheduledAt.Equal(updated.ScheduledAt)
	cancelled := before.State != "cancelled" && updated.State == "cancelled"
	reopened := before.State == "cancelled" && updated.State == "scheduled"
	if rescheduled || cancelled || reopened {
		told, err := notifyProjectStudents(ctx, q, p.OrgID, p.ID, a.AccountID, notify.ProjectMeetingUpdated,
			meetingNotifyPayload(p.ID, p.Title, updated, true))
		if err != nil {
			return err
		}
		if err := notify.Tell(ctx, q, told, notify.ProjectMeetingUpdated); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]Meeting{"meeting": meetingView(updated)})
}

func changedMeetingFields(a, b dbq.ProjectMeeting) []string {
	var out []string
	if a.Title != b.Title {
		out = append(out, "title")
	}
	if !a.ScheduledAt.Equal(b.ScheduledAt) {
		out = append(out, "scheduled_at")
	}
	if a.Location != b.Location {
		out = append(out, "location")
	}
	if a.AgendaMd != b.AgendaMd {
		out = append(out, "agenda_md")
	}
	if a.MinutesMd != b.MinutesMd {
		out = append(out, "minutes_md")
	}
	if a.State != b.State {
		out = append(out, "state")
	}
	return out
}

// deleteMeeting answers DELETE /app/projects/{id}/meetings/{mid}.
func (s *Service) deleteMeeting(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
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
	p, err := s.lockWritableProfessorProject(ctx, q, id, a.ActiveOrgID, a.AccountID, "unarchive this project before deleting meetings")
	if err != nil {
		return err
	}
	n, err := q.DeleteProjectMeeting(ctx, dbq.DeleteProjectMeetingParams{
		ID:        mid,
		ProjectID: p.ID,
		OrgID:     p.OrgID,
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return httpx.NotFound("not_found")
	}
	if err := q.TouchProjectUpdated(ctx, dbq.TouchProjectUpdatedParams{ID: p.ID, OrgID: p.OrgID, SupervisorID: a.AccountID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, p.OrgID, "project.meeting_deleted", "project", p.ID, map[string]any{"meeting": mid}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// listMyMeetings answers GET /app/me/projects/{id}/meetings for a linked student.
func (s *Service) listMyMeetings(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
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
	return writeMeetingList(w, ctx, q, id, a.ActiveOrgID)
}
