// Package projects serves student projects and internships (M12-T01a):
// org-scoped, supervisor-owned projects (PFE, internship, project), linking
// active students of the same org, and student reads of linked projects.
// Spec: docs/specs/projects.md.
package projects

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/chat"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/names"
)

const (
	// PageSize bounds one page of project lists.
	PageSize = 50
	// MaxStudents bounds how many students can be linked to one project.
	MaxStudents = 6
	// SearchLimit bounds student search results in an org.
	SearchLimit = 20

	minQuery       = 2
	maxQuery       = 100
	maxTitleLen    = 200
	maxShortLen    = 200
	maxDescription = 50000
	maxJSONBody    = 256 << 10
	dateLayout     = "2006-01-02"
)

// Kinds are the supported project kinds.
var Kinds = []string{"pfe", "internship", "project"}

// States are the supported project lifecycle states.
var States = []string{"active", "completed", "archived"}

// Service serves the project routes on the request pool.
type Service struct {
	pool  *pgxpool.Pool
	files *files.Service
	chat  *chat.Service
	now   func() time.Time
}

// New returns a Service on pool, the request pool.
func New(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, chat: chat.New(pool, chat.Config{}), now: time.Now}
}

// WithFiles configures the files service used by project report submissions and downloads.
func (s *Service) WithFiles(fs *files.Service) *Service {
	s.files = fs
	return s
}

// WithChat configures the chat service used by project messaging.
func (s *Service) WithChat(c *chat.Service) *Service {
	s.chat = c
	return s
}

// WithClock overrides the service clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

// Routes registers the professor and student project routes.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("GET /app/projects", authz.Professor, s.run(authz.Read, s.list))
	reg.Handle("POST /app/projects", authz.Professor, s.run(authz.Create, s.create))
	reg.Handle("GET /app/projects/students", authz.Professor, s.run(authz.Read, s.searchStudents))
	reg.Handle("GET /app/projects/{id}", authz.Professor, s.run(authz.Read, s.get))
	reg.Handle("PATCH /app/projects/{id}", authz.Professor, s.run(authz.Update, s.patch))
	reg.Handle("DELETE /app/projects/{id}", authz.Professor, s.run(authz.Delete, s.delete))
	reg.Handle("POST /app/projects/{id}/students", authz.Professor, s.run(authz.Update, s.linkStudent))
	reg.Handle("DELETE /app/projects/{id}/students/{studentId}", authz.Professor, s.run(authz.Update, s.unlinkStudent))
	reg.Handle("GET /app/projects/{id}/milestones", authz.Professor, s.run(authz.Read, s.listMilestones))
	reg.Handle("POST /app/projects/{id}/milestones", authz.Professor, s.run(authz.Create, s.createMilestone))
	reg.Handle("PATCH /app/projects/{id}/milestones/{mid}", authz.Professor, s.run(authz.Update, s.patchMilestone))
	reg.Handle("PUT /app/projects/{id}/milestones/reorder", authz.Professor, s.run(authz.Update, s.reorderMilestones))
	reg.Handle("DELETE /app/projects/{id}/milestones/{mid}", authz.Professor, s.run(authz.Delete, s.deleteMilestone))
	reg.Handle("GET /app/projects/{id}/meetings", authz.Professor, s.run(authz.Read, s.listMeetings))
	reg.Handle("POST /app/projects/{id}/meetings", authz.Professor, s.run(authz.Create, s.createMeeting))
	reg.Handle("PATCH /app/projects/{id}/meetings/{mid}", authz.Professor, s.run(authz.Update, s.patchMeeting))
	reg.Handle("DELETE /app/projects/{id}/meetings/{mid}", authz.Professor, s.run(authz.Delete, s.deleteMeeting))
	reg.Handle("GET /app/projects/{id}/reports", authz.Professor, s.run(authz.Read, s.listReports))
	reg.Handle("POST /app/projects/{id}/reports/{rid}/feedback", authz.Professor, s.run(authz.Create, s.postReportFeedback))
	reg.Handle("GET /app/projects/{id}/reports/files/{fileId}/download", authz.Professor, s.run(authz.Read, s.downloadReportFile))
	reg.Handle("GET /app/projects/{id}/chat", authz.Professor, s.getProjectChat)
	reg.Handle("POST /app/projects/{id}/chat/messages", authz.Professor, s.postProjectChatMessage)

	reg.Handle("GET /app/me/projects", authz.Student, s.run(authz.Read, s.listMine))
	reg.Handle("GET /app/me/projects/{id}", authz.Student, s.run(authz.Read, s.getMine))
	reg.Handle("GET /app/me/projects/{id}/milestones", authz.Student, s.run(authz.Read, s.listMyMilestones))
	reg.Handle("PATCH /app/me/projects/{id}/milestones/{mid}", authz.Student, s.run(authz.Update, s.patchMyMilestoneStatus))
	reg.Handle("GET /app/me/projects/{id}/meetings", authz.Student, s.run(authz.Read, s.listMyMeetings))
	reg.Handle("GET /app/me/projects/{id}/reports", authz.Student, s.run(authz.Read, s.listMyReports))
	reg.Handle("POST /app/me/projects/{id}/reports", authz.Student, s.submitReport)
	reg.Handle("GET /app/me/projects/{id}/reports/files/{fileId}/download", authz.Student, s.run(authz.Read, s.downloadMyReportFile))
	reg.Handle("GET /app/me/projects/{id}/chat", authz.Student, s.getMyProjectChat)
	reg.Handle("POST /app/me/projects/{id}/chat/messages", authz.Student, s.postMyProjectChatMessage)
}

// LinkedStudent is one student linked to a project. Email, InstitutionalID,
// and Status are omitted on student-facing endpoints.
type LinkedStudent struct {
	AccountID       uuid.UUID `json:"account_id"`
	DisplayName     string    `json:"display_name"`
	Email           string    `json:"email,omitempty"`
	Status          string    `json:"status,omitempty"`
	InstitutionalID *string   `json:"institutional_id,omitempty"`
	LinkedAt        time.Time `json:"linked_at"`
}

// StudentOption is a candidate active student returned by student search.
type StudentOption struct {
	ID              uuid.UUID `json:"id"`
	DisplayName     string    `json:"display_name"`
	AltName         *string   `json:"alt_name"`
	Email           string    `json:"email"`
	InstitutionalID *string   `json:"institutional_id"`
}

// View is a project as the API returns it.
type View struct {
	ID                 uuid.UUID       `json:"id"`
	OrgID              uuid.UUID       `json:"org_id"`
	SupervisorID       uuid.UUID       `json:"supervisor_id"`
	SupervisorName     string          `json:"supervisor_name"`
	SemesterID         *uuid.UUID      `json:"semester_id"`
	SemesterLabel      *string         `json:"semester_label"`
	Title              string          `json:"title"`
	Kind               string          `json:"kind"`
	State              string          `json:"state"`
	DescriptionMD      string          `json:"description_md"`
	CompanyName        string          `json:"company_name"`
	ExternalSupervisor string          `json:"external_supervisor"`
	StartsOn           *string         `json:"starts_on"`
	EndsOn             *string         `json:"ends_on"`
	ReadOnly           bool            `json:"read_only"`
	ArchivedAt         *time.Time      `json:"archived_at"`
	CreatedAt          time.Time       `json:"created_at"`
	UpdatedAt          time.Time       `json:"updated_at"`
	Students           []LinkedStudent `json:"students"`
}

// ReadOnlyReason reports why a project refuses changes, or "" when writable.
func ReadOnlyReason(state string, orgArchivedAt *time.Time, membershipStatus, supervisorStatus string) string {
	switch {
	case state == "archived":
		return "project_archived"
	case orgArchivedAt != nil:
		return "org_archived"
	case supervisorStatus != "active" || membershipStatus != "active":
		return "supervisor_inactive"
	}
	return ""
}

type handler func(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error

func (s *Service) run(act authz.Action, h handler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, act); err != nil {
			return err
		}
		scope := a.Scope()
		scope.ReadOnly = !act.IsWrite()
		return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return h(w, r, a, tx) })
	}
}

// opt distinguishes an omitted JSON field from an explicit null or value.
type opt[T any] struct {
	Set bool
	Val *T
}

func (o *opt[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Val = nil
		return nil
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	o.Val = &v
	return nil
}

func validateLine(s string, required bool, maxLen int, code, msg string) (string, error) {
	s = strings.TrimSpace(s)
	if (required && s == "") || utf8.RuneCountInString(s) > maxLen ||
		strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) {
		return "", httpx.BadRequest(code, msg)
	}
	return s, nil
}

func validateMarkdownCode(s string, maxLen int, code, msg string) (string, error) {
	s = strings.TrimSpace(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s))
	if utf8.RuneCountInString(s) > maxLen ||
		strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) {
		return "", httpx.BadRequest(code, msg)
	}
	return s, nil
}

func validateMarkdown(s string, maxLen int, msg string) (string, error) {
	return validateMarkdownCode(s, maxLen, "invalid_description", msg)
}

func validateDescription(s string) (string, error) {
	return validateMarkdown(s, maxDescription, "description_md has at most 50000 characters")
}

func parseDateOpt(s *string) (*time.Time, error) {
	if s == nil {
		return nil, nil
	}
	v := strings.TrimSpace(*s)
	if v == "" {
		return nil, nil
	}
	t, err := time.Parse(dateLayout, v)
	if err != nil {
		return nil, httpx.BadRequest("invalid_dates", "dates must be formatted as YYYY-MM-DD")
	}
	return &t, nil
}

func validateDateRange(startsOn, endsOn *time.Time) error {
	if startsOn != nil && endsOn != nil && startsOn.After(*endsOn) {
		return httpx.BadRequest("invalid_dates", "starts_on must be on or before ends_on")
	}
	return nil
}

func formatDate(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(dateLayout)
	return &s
}

func sameTimePtr(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

func sameUUIDPtr(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func pathUUID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		return uuid.Nil, httpx.NotFound("not_found")
	}
	return id, nil
}

func notFoundIfNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	}
	return err
}

func cursor(created time.Time, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(created.Format(time.RFC3339Nano) + " " + id.String()))
}

func parseCursor(c string) (*time.Time, *uuid.UUID, error) {
	bad := httpx.BadRequest("bad_cursor", "invalid cursor")
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return nil, nil, bad
	}
	at, id, ok := strings.Cut(string(b), " ")
	if !ok {
		return nil, nil, bad
	}
	t, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return nil, nil, bad
	}
	u, err := uuid.Parse(id)
	if err != nil {
		return nil, nil, bad
	}
	return &t, &u, nil
}

func parsePageParams(r *http.Request) (lim int, beforeAt *time.Time, beforeID *uuid.UUID, err error) {
	qs := r.URL.Query()
	lim = PageSize
	if l := qs.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > PageSize {
			return 0, nil, nil, httpx.BadRequest("bad_limit", "limit must be between 1 and 50")
		}
		lim = n
	}
	if c := qs.Get("cursor"); c != "" {
		if beforeAt, beforeID, err = parseCursor(c); err != nil {
			return 0, nil, nil, err
		}
	}
	return lim, beforeAt, beforeID, nil
}

type projectMeta struct {
	ID                 uuid.UUID
	OrgID              uuid.UUID
	SupervisorID       uuid.UUID
	SupervisorName     string
	SemesterID         *uuid.UUID
	SemesterLabel      *string
	Title              string
	Kind               string
	State              string
	DescriptionMd      string
	CompanyName        string
	ExternalSupervisor string
	StartsOn           *time.Time
	EndsOn             *time.Time
	ArchivedAt         *time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
	OrgArchivedAt      *time.Time
	MembershipStatus   string
	SupervisorStatus   string
}

func buildView(m projectMeta, students []LinkedStudent) View {
	if students == nil {
		students = []LinkedStudent{}
	}
	return View{
		ID:                 m.ID,
		OrgID:              m.OrgID,
		SupervisorID:       m.SupervisorID,
		SupervisorName:     m.SupervisorName,
		SemesterID:         m.SemesterID,
		SemesterLabel:      m.SemesterLabel,
		Title:              m.Title,
		Kind:               m.Kind,
		State:              m.State,
		DescriptionMD:      m.DescriptionMd,
		CompanyName:        m.CompanyName,
		ExternalSupervisor: m.ExternalSupervisor,
		StartsOn:           formatDate(m.StartsOn),
		EndsOn:             formatDate(m.EndsOn),
		ReadOnly:           ReadOnlyReason(m.State, m.OrgArchivedAt, m.MembershipStatus, m.SupervisorStatus) != "",
		ArchivedAt:         m.ArchivedAt,
		CreatedAt:          m.CreatedAt,
		UpdatedAt:          m.UpdatedAt,
		Students:           students,
	}
}

func metaFromGetProject(r dbq.GetProjectRow) projectMeta {
	return projectMeta{
		ID: r.ID, OrgID: r.OrgID, SupervisorID: r.SupervisorID, SupervisorName: r.SupervisorName,
		SemesterID: r.SemesterID, SemesterLabel: r.SemesterLabel, Title: r.Title, Kind: r.Kind,
		State: r.State, DescriptionMd: r.DescriptionMd, CompanyName: r.CompanyName,
		ExternalSupervisor: r.ExternalSupervisor, StartsOn: r.StartsOn, EndsOn: r.EndsOn,
		ArchivedAt: r.ArchivedAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		OrgArchivedAt: r.OrgArchivedAt, MembershipStatus: r.MembershipStatus, SupervisorStatus: r.SupervisorStatus,
	}
}

func metaFromListProject(r dbq.ListProjectsRow) projectMeta {
	return projectMeta{
		ID: r.ID, OrgID: r.OrgID, SupervisorID: r.SupervisorID, SupervisorName: r.SupervisorName,
		SemesterID: r.SemesterID, SemesterLabel: r.SemesterLabel, Title: r.Title, Kind: r.Kind,
		State: r.State, DescriptionMd: r.DescriptionMd, CompanyName: r.CompanyName,
		ExternalSupervisor: r.ExternalSupervisor, StartsOn: r.StartsOn, EndsOn: r.EndsOn,
		ArchivedAt: r.ArchivedAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		OrgArchivedAt: r.OrgArchivedAt, MembershipStatus: r.MembershipStatus, SupervisorStatus: r.SupervisorStatus,
	}
}

func metaFromMyProject(r dbq.GetMyProjectRow) projectMeta {
	return projectMeta{
		ID: r.ID, OrgID: r.OrgID, SupervisorID: r.SupervisorID, SupervisorName: r.SupervisorName,
		SemesterID: r.SemesterID, SemesterLabel: r.SemesterLabel, Title: r.Title, Kind: r.Kind,
		State: r.State, DescriptionMd: r.DescriptionMd, CompanyName: r.CompanyName,
		ExternalSupervisor: r.ExternalSupervisor, StartsOn: r.StartsOn, EndsOn: r.EndsOn,
		ArchivedAt: r.ArchivedAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		OrgArchivedAt: r.OrgArchivedAt, MembershipStatus: r.MembershipStatus, SupervisorStatus: r.SupervisorStatus,
	}
}

func metaFromListMyProject(r dbq.ListMyProjectsRow) projectMeta {
	return projectMeta{
		ID: r.ID, OrgID: r.OrgID, SupervisorID: r.SupervisorID, SupervisorName: r.SupervisorName,
		SemesterID: r.SemesterID, SemesterLabel: r.SemesterLabel, Title: r.Title, Kind: r.Kind,
		State: r.State, DescriptionMd: r.DescriptionMd, CompanyName: r.CompanyName,
		ExternalSupervisor: r.ExternalSupervisor, StartsOn: r.StartsOn, EndsOn: r.EndsOn,
		ArchivedAt: r.ArchivedAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		OrgArchivedAt: r.OrgArchivedAt, MembershipStatus: r.MembershipStatus, SupervisorStatus: r.SupervisorStatus,
	}
}

func loadStudentsMap(ctx context.Context, q *dbq.Queries, orgID uuid.UUID, projectIDs []uuid.UUID, includePrivate bool) (map[uuid.UUID][]LinkedStudent, error) {
	out := make(map[uuid.UUID][]LinkedStudent, len(projectIDs))
	if len(projectIDs) == 0 {
		return out, nil
	}
	rows, err := q.ListProjectStudentsBatch(ctx, dbq.ListProjectStudentsBatchParams{
		OrgID:      orgID,
		ProjectIds: projectIDs,
	})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		ls := LinkedStudent{
			AccountID:   r.AccountID,
			DisplayName: r.DisplayName,
			LinkedAt:    r.CreatedAt,
		}
		if includePrivate {
			ls.Email = r.Email
			ls.Status = r.Status
			ls.InstitutionalID = r.InstitutionalID
		}
		out[r.ProjectID] = append(out[r.ProjectID], ls)
	}
	return out, nil
}

func (s *Service) checkProfessorOrgWritable(ctx context.Context, q *dbq.Queries, orgID, profID uuid.UUID) error {
	member, err := q.IsActiveMember(ctx, dbq.IsActiveMemberParams{OrgID: orgID, ProfessorID: profID})
	if err != nil {
		return err
	}
	if !member {
		return httpx.NotFound("not_found")
	}
	org, err := q.GetOrg(ctx, orgID)
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if org.ArchivedAt != nil {
		return httpx.Conflict("org_archived", "restore the org before changing projects")
	}
	return nil
}

func validateSemesterInOrg(ctx context.Context, q *dbq.Queries, semID *uuid.UUID, orgID uuid.UUID) error {
	if semID == nil {
		return nil
	}
	if *semID == uuid.Nil {
		return httpx.BadRequest("invalid_semester", "semester_id is not a semester of this org")
	}
	if _, err := q.GetSemesterInOrg(ctx, dbq.GetSemesterInOrgParams{ID: *semID, OrgID: orgID}); errors.Is(err, pgx.ErrNoRows) {
		return httpx.BadRequest("invalid_semester", "semester_id is not a semester of this org")
	} else if err != nil {
		return err
	}
	return nil
}

func validateActiveStudent(ctx context.Context, q *dbq.Queries, studentID, orgID uuid.UUID) error {
	if studentID == uuid.Nil {
		return httpx.BadRequest("invalid_account", "account_id is required")
	}
	acc, err := q.GetOrgStudentAccount(ctx, dbq.GetOrgStudentAccountParams{ID: studentID, OrgID: &orgID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if acc.Status != "active" {
		return httpx.Conflict("student_not_active", "this student account is not active")
	}
	return nil
}

func (s *Service) loadProfessorProject(ctx context.Context, q *dbq.Queries, id, orgID, supervisorID uuid.UUID) (View, error) {
	row, err := q.GetProject(ctx, dbq.GetProjectParams{ID: id, OrgID: orgID, SupervisorID: supervisorID})
	if err != nil {
		return View{}, notFoundIfNoRows(err)
	}
	students, err := loadStudentsMap(ctx, q, orgID, []uuid.UUID{id}, true)
	if err != nil {
		return View{}, err
	}
	return buildView(metaFromGetProject(row), students[id]), nil
}

// list answers GET /app/projects?state=&kind=&limit=&cursor=.
func (s *Service) list(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	qs := r.URL.Query()
	var stateFilter *string
	if st := qs.Get("state"); st != "" {
		if !slices.Contains(States, st) {
			return httpx.BadRequest("invalid_state", "state must be active, completed or archived")
		}
		stateFilter = &st
	}
	var kindFilter *string
	if kd := qs.Get("kind"); kd != "" {
		if !slices.Contains(Kinds, kd) {
			return httpx.BadRequest("invalid_kind", "kind must be pfe, internship or project")
		}
		kindFilter = &kd
	}
	pattern, err := searchPattern(qs.Get("q"))
	if err != nil {
		return err
	}
	lim, beforeAt, beforeID, err := parsePageParams(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	rows, err := q.ListProjects(ctx, dbq.ListProjectsParams{
		OrgID:        a.ActiveOrgID,
		SupervisorID: a.AccountID,
		State:        stateFilter,
		Kind:         kindFilter,
		Pattern:      pattern,
		BeforeID:     beforeID,
		BeforeAt:     beforeAt,
		Lim:          int32(lim + 1),
	})
	if err != nil {
		return err
	}
	hasMore := len(rows) > lim
	if hasMore {
		rows = rows[:lim]
	}
	ids := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	students, err := loadStudentsMap(ctx, q, a.ActiveOrgID, ids, true)
	if err != nil {
		return err
	}
	attention, err := loadAttention(ctx, q, a.ActiveOrgID, a.AccountID, ids, s.now())
	if err != nil {
		return err
	}
	out := struct {
		Projects []ProfessorListItem `json:"projects"`
		Next     string              `json:"next"`
	}{Projects: make([]ProfessorListItem, 0, len(rows))}
	for _, row := range rows {
		v := buildView(metaFromListProject(row), students[row.ID])
		out.Projects = append(out.Projects, ProfessorListItem{View: v, Attention: professorAttention(v, attention[row.ID])})
	}
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		out.Next = cursor(last.CreatedAt, last.ID)
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

type createInput struct {
	OrgID              *uuid.UUID  `json:"org_id"`
	Title              string      `json:"title"`
	Kind               string      `json:"kind"`
	DescriptionMD      string      `json:"description_md"`
	CompanyName        string      `json:"company_name"`
	ExternalSupervisor string      `json:"external_supervisor"`
	SemesterID         *uuid.UUID  `json:"semester_id"`
	StartsOn           *string     `json:"starts_on"`
	EndsOn             *string     `json:"ends_on"`
	StudentIDs         []uuid.UUID `json:"student_ids"`
}

// create answers POST /app/projects.
func (s *Service) create(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in createInput
	if err := httpx.DecodeJSONLimit(w, r, &in, maxJSONBody); err != nil {
		return err
	}
	orgID := a.ActiveOrgID
	if in.OrgID != nil {
		if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: *in.OrgID}, authz.Create); err != nil {
			return err
		}
		orgID = *in.OrgID
	}
	title, err := validateLine(in.Title, true, maxTitleLen, "invalid_title", "a title of 1 to 200 characters is required")
	if err != nil {
		return err
	}
	if !slices.Contains(Kinds, in.Kind) {
		return httpx.BadRequest("invalid_kind", "kind must be pfe, internship or project")
	}
	desc, err := validateDescription(in.DescriptionMD)
	if err != nil {
		return err
	}
	company, err := validateLine(in.CompanyName, false, maxShortLen, "invalid_company_name", "company_name has at most 200 characters")
	if err != nil {
		return err
	}
	extSup, err := validateLine(in.ExternalSupervisor, false, maxShortLen, "invalid_external_supervisor", "external_supervisor has at most 200 characters")
	if err != nil {
		return err
	}
	startsOn, err := parseDateOpt(in.StartsOn)
	if err != nil {
		return err
	}
	endsOn, err := parseDateOpt(in.EndsOn)
	if err != nil {
		return err
	}
	if err := validateDateRange(startsOn, endsOn); err != nil {
		return err
	}
	studentIDs, err := uniqueStudentIDs(in.StudentIDs)
	if err != nil {
		return err
	}

	ctx := r.Context()
	q := dbq.New(tx)
	if err := s.checkProfessorOrgWritable(ctx, q, orgID, a.AccountID); err != nil {
		return err
	}
	if err := validateSemesterInOrg(ctx, q, in.SemesterID, orgID); err != nil {
		return err
	}
	for _, sid := range studentIDs {
		if err := validateActiveStudent(ctx, q, sid, orgID); err != nil {
			return err
		}
	}

	p, err := q.CreateProject(ctx, dbq.CreateProjectParams{
		ID:                 db.NewID(),
		OrgID:              orgID,
		SupervisorID:       a.AccountID,
		SemesterID:         in.SemesterID,
		Title:              title,
		Kind:               in.Kind,
		DescriptionMd:      desc,
		CompanyName:        company,
		ExternalSupervisor: extSup,
		StartsOn:           startsOn,
		EndsOn:             endsOn,
	})
	if err != nil {
		return err
	}
	if err := q.EnsureProjectChatChannel(ctx, dbq.EnsureProjectChatChannelParams{
		ID:        db.NewID(),
		OrgID:     orgID,
		ProjectID: &p.ID,
	}); err != nil {
		return err
	}
	for _, sid := range studentIDs {
		if _, err := q.LinkProjectStudent(ctx, dbq.LinkProjectStudentParams{
			ProjectID: p.ID,
			OrgID:     orgID,
			AccountID: sid,
		}); err != nil {
			return err
		}
	}
	meta := map[string]any{"kind": p.Kind}
	if p.SemesterID != nil {
		meta["semester"] = *p.SemesterID
	}
	if len(studentIDs) > 0 {
		meta["students"] = len(studentIDs)
	}
	if err := audit.Org(ctx, q, a, orgID, "project.created", "project", p.ID, meta); err != nil {
		return err
	}
	v, err := s.loadProfessorProject(ctx, q, p.ID, orgID, a.AccountID)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]View{"project": v})
}

func uniqueStudentIDs(ids []uuid.UUID) ([]uuid.UUID, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	seen := make(map[uuid.UUID]struct{}, len(ids))
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if id == uuid.Nil {
			return nil, httpx.BadRequest("invalid_account", "account_id is required")
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if len(out) > MaxStudents {
		return nil, httpx.Conflict("too_many_students", "a project has at most 6 students")
	}
	return out, nil
}

// get answers GET /app/projects/{id}.
func (s *Service) get(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	v, err := s.loadProfessorProject(r.Context(), dbq.New(tx), id, a.ActiveOrgID, a.AccountID)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]View{"project": v})
}

type patchInput struct {
	Title              opt[string]    `json:"title"`
	Kind               opt[string]    `json:"kind"`
	State              opt[string]    `json:"state"`
	DescriptionMD      opt[string]    `json:"description_md"`
	CompanyName        opt[string]    `json:"company_name"`
	ExternalSupervisor opt[string]    `json:"external_supervisor"`
	SemesterID         opt[uuid.UUID] `json:"semester_id"`
	StartsOn           opt[string]    `json:"starts_on"`
	EndsOn             opt[string]    `json:"ends_on"`
}

// patch answers PATCH /app/projects/{id}.
func (s *Service) patch(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	var in patchInput
	if err := httpx.DecodeJSONLimit(w, r, &in, maxJSONBody); err != nil {
		return err
	}

	ctx := r.Context()
	q := dbq.New(tx)
	before, err := q.GetProjectForUpdate(ctx, dbq.GetProjectForUpdateParams{ID: id, OrgID: a.ActiveOrgID, SupervisorID: a.AccountID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if err := s.checkProfessorOrgWritable(ctx, q, before.OrgID, a.AccountID); err != nil {
		return err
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
	if in.Kind.Set {
		if in.Kind.Val == nil || !slices.Contains(Kinds, *in.Kind.Val) {
			return httpx.BadRequest("invalid_kind", "kind must be pfe, internship or project")
		}
		next.Kind = *in.Kind.Val
	}
	if in.State.Set {
		if in.State.Val == nil || !slices.Contains(States, *in.State.Val) {
			return httpx.BadRequest("invalid_state", "state must be active, completed or archived")
		}
		next.State = *in.State.Val
	}
	if in.DescriptionMD.Set {
		if in.DescriptionMD.Val == nil {
			return httpx.BadRequest("invalid_description", "description_md has at most 50000 characters")
		}
		if next.DescriptionMd, err = validateDescription(*in.DescriptionMD.Val); err != nil {
			return err
		}
	}
	if in.CompanyName.Set {
		if in.CompanyName.Val == nil {
			return httpx.BadRequest("invalid_company_name", "company_name has at most 200 characters")
		}
		if next.CompanyName, err = validateLine(*in.CompanyName.Val, false, maxShortLen, "invalid_company_name", "company_name has at most 200 characters"); err != nil {
			return err
		}
	}
	if in.ExternalSupervisor.Set {
		if in.ExternalSupervisor.Val == nil {
			return httpx.BadRequest("invalid_external_supervisor", "external_supervisor has at most 200 characters")
		}
		if next.ExternalSupervisor, err = validateLine(*in.ExternalSupervisor.Val, false, maxShortLen, "invalid_external_supervisor", "external_supervisor has at most 200 characters"); err != nil {
			return err
		}
	}
	if in.SemesterID.Set {
		if in.SemesterID.Val == nil {
			next.SemesterID = nil
		} else {
			if err := validateSemesterInOrg(ctx, q, in.SemesterID.Val, before.OrgID); err != nil {
				return err
			}
			v := *in.SemesterID.Val
			next.SemesterID = &v
		}
	}
	if in.StartsOn.Set {
		if next.StartsOn, err = parseDateOpt(in.StartsOn.Val); err != nil {
			return err
		}
	}
	if in.EndsOn.Set {
		if next.EndsOn, err = parseDateOpt(in.EndsOn.Val); err != nil {
			return err
		}
	}
	if err := validateDateRange(next.StartsOn, next.EndsOn); err != nil {
		return err
	}

	fields := changedProjectFields(before, next)
	// Writes on archived projects are refused unless unarchiving (state alone moves out of 'archived').
	if before.State == "archived" {
		if !(next.State != "archived" && slices.Equal(fields, []string{"state"})) {
			return httpx.Conflict("project_archived", "unarchive this project before editing it")
		}
	}

	if len(fields) > 0 {
		if _, err := q.UpdateProject(ctx, dbq.UpdateProjectParams{
			ID:                 id,
			OrgID:              before.OrgID,
			SupervisorID:       a.AccountID,
			SemesterID:         next.SemesterID,
			Title:              next.Title,
			Kind:               next.Kind,
			State:              next.State,
			DescriptionMd:      next.DescriptionMd,
			CompanyName:        next.CompanyName,
			ExternalSupervisor: next.ExternalSupervisor,
			StartsOn:           next.StartsOn,
			EndsOn:             next.EndsOn,
		}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, before.OrgID, "project.updated", "project", id, map[string]any{"fields": fields, "state": next.State}); err != nil {
			return err
		}
	}
	v, err := s.loadProfessorProject(ctx, q, id, before.OrgID, a.AccountID)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]View{"project": v})
}

func changedProjectFields(a, b dbq.Project) []string {
	var out []string
	add := func(diff bool, name string) {
		if diff {
			out = append(out, name)
		}
	}
	add(a.Title != b.Title, "title")
	add(a.Kind != b.Kind, "kind")
	add(a.State != b.State, "state")
	add(a.DescriptionMd != b.DescriptionMd, "description_md")
	add(a.CompanyName != b.CompanyName, "company_name")
	add(a.ExternalSupervisor != b.ExternalSupervisor, "external_supervisor")
	add(!sameUUIDPtr(a.SemesterID, b.SemesterID), "semester_id")
	add(!sameTimePtr(a.StartsOn, b.StartsOn), "starts_on")
	add(!sameTimePtr(a.EndsOn, b.EndsOn), "ends_on")
	return out
}

// delete answers DELETE /app/projects/{id}.
func (s *Service) delete(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	p, err := q.GetProjectForUpdate(ctx, dbq.GetProjectForUpdateParams{ID: id, OrgID: a.ActiveOrgID, SupervisorID: a.AccountID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if err := s.checkProfessorOrgWritable(ctx, q, p.OrgID, a.AccountID); err != nil {
		return err
	}
	if p.State == "archived" {
		return httpx.Conflict("project_archived", "unarchive this project before deleting it")
	}
	n, err := q.DeleteProject(ctx, dbq.DeleteProjectParams{ID: id, OrgID: p.OrgID, SupervisorID: a.AccountID})
	if err != nil {
		return err
	}
	if n == 0 {
		return httpx.NotFound("not_found")
	}
	if err := audit.Org(ctx, q, a, p.OrgID, "project.deleted", "project", id, map[string]any{"kind": p.Kind, "state": p.State}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// searchStudents answers GET /app/projects/students?q=: up to 20 active student
// accounts in the active org matching name, email, or institutional ID.
func (s *Service) searchStudents(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	pattern, err := searchPattern(r.URL.Query().Get("q"))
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
	p := dbq.SearchOrgActiveStudentsParams{OrgID: &a.ActiveOrgID, Pattern: pattern, Lim: SearchLimit}
	// The French order is the index's; the Arabic one sorts the shown name.
	search := q.SearchOrgActiveStudents
	if db.ScopeLocale(ctx, a.Scope()) == db.LocaleAr {
		search = func(ctx context.Context, p dbq.SearchOrgActiveStudentsParams) ([]dbq.SearchOrgActiveStudentsRow, error) {
			rows, err := q.SearchOrgActiveStudentsAr(ctx, dbq.SearchOrgActiveStudentsArParams(p))
			out := make([]dbq.SearchOrgActiveStudentsRow, len(rows))
			for i, x := range rows {
				out[i] = dbq.SearchOrgActiveStudentsRow(x)
			}
			return out, err
		}
	}
	rows, err := search(ctx, p)
	if err != nil {
		return err
	}
	out := make([]StudentOption, 0, len(rows))
	for _, x := range rows {
		out = append(out, StudentOption{
			ID:              x.ID,
			DisplayName:     x.DisplayName,
			AltName:         names.Alt(x.AltName),
			Email:           x.Email,
			InstitutionalID: x.InstitutionalID,
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]StudentOption{"students": out})
}

// linkStudent answers POST /app/projects/{id}/students {account_id}.
func (s *Service) linkStudent(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		AccountID uuid.UUID `json:"account_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.AccountID == uuid.Nil {
		return httpx.BadRequest("invalid_account", "account_id is required")
	}

	ctx := r.Context()
	q := dbq.New(tx)
	p, err := q.GetProjectForUpdate(ctx, dbq.GetProjectForUpdateParams{ID: id, OrgID: a.ActiveOrgID, SupervisorID: a.AccountID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if err := s.checkProfessorOrgWritable(ctx, q, p.OrgID, a.AccountID); err != nil {
		return err
	}
	if p.State == "archived" {
		return httpx.Conflict("project_archived", "unarchive this project before linking students")
	}
	if err := validateActiveStudent(ctx, q, in.AccountID, p.OrgID); err != nil {
		return err
	}
	linked, err := q.IsStudentLinkedToProject(ctx, dbq.IsStudentLinkedToProjectParams{ProjectID: id, OrgID: p.OrgID, AccountID: in.AccountID})
	if err != nil {
		return err
	}
	if linked {
		return httpx.Conflict("already_linked", "this student is already linked to the project")
	}
	cnt, err := q.CountProjectStudents(ctx, dbq.CountProjectStudentsParams{ProjectID: id, OrgID: p.OrgID})
	if err != nil {
		return err
	}
	if cnt >= MaxStudents {
		return httpx.Conflict("too_many_students", "a project has at most 6 students")
	}
	if _, err := q.LinkProjectStudent(ctx, dbq.LinkProjectStudentParams{
		ProjectID: id,
		OrgID:     p.OrgID,
		AccountID: in.AccountID,
	}); err != nil {
		return err
	}
	if err := q.TouchProjectUpdated(ctx, dbq.TouchProjectUpdatedParams{ID: id, OrgID: p.OrgID, SupervisorID: a.AccountID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, p.OrgID, "project.student_linked", "project", id, map[string]any{"student": in.AccountID}); err != nil {
		return err
	}
	v, err := s.loadProfessorProject(ctx, q, id, p.OrgID, a.AccountID)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]View{"project": v})
}

// unlinkStudent answers DELETE /app/projects/{id}/students/{studentId}.
func (s *Service) unlinkStudent(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	studentID, err := pathUUID(r, "studentId")
	if err != nil {
		return err
	}

	ctx := r.Context()
	q := dbq.New(tx)
	p, err := q.GetProjectForUpdate(ctx, dbq.GetProjectForUpdateParams{ID: id, OrgID: a.ActiveOrgID, SupervisorID: a.AccountID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if err := s.checkProfessorOrgWritable(ctx, q, p.OrgID, a.AccountID); err != nil {
		return err
	}
	if p.State == "archived" {
		return httpx.Conflict("project_archived", "unarchive this project before unlinking students")
	}
	n, err := q.UnlinkProjectStudent(ctx, dbq.UnlinkProjectStudentParams{
		ProjectID: id,
		OrgID:     p.OrgID,
		AccountID: studentID,
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return httpx.NotFound("not_found")
	}
	if err := q.TouchProjectUpdated(ctx, dbq.TouchProjectUpdatedParams{ID: id, OrgID: p.OrgID, SupervisorID: a.AccountID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, p.OrgID, "project.student_unlinked", "project", id, map[string]any{"student": studentID}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// listMine answers GET /app/me/projects?limit=&cursor= for a linked student.
func (s *Service) listMine(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	lim, beforeAt, beforeID, err := parsePageParams(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	rows, err := q.ListMyProjects(ctx, dbq.ListMyProjectsParams{
		OrgID:     a.ActiveOrgID,
		AccountID: a.AccountID,
		BeforeID:  beforeID,
		BeforeAt:  beforeAt,
		Lim:       int32(lim + 1),
	})
	if err != nil {
		return err
	}
	hasMore := len(rows) > lim
	if hasMore {
		rows = rows[:lim]
	}
	ids := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	students, err := loadStudentsMap(ctx, q, a.ActiveOrgID, ids, false)
	if err != nil {
		return err
	}
	attention, err := loadAttention(ctx, q, a.ActiveOrgID, a.AccountID, ids, s.now())
	if err != nil {
		return err
	}
	out := struct {
		Projects []StudentListItem `json:"projects"`
		Next     string            `json:"next"`
	}{Projects: make([]StudentListItem, 0, len(rows))}
	for _, row := range rows {
		v := buildView(metaFromListMyProject(row), students[row.ID])
		out.Projects = append(out.Projects, StudentListItem{View: v, Attention: studentAttention(v, attention[row.ID])})
	}
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		out.Next = cursor(last.CreatedAt, last.ID)
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

// getMine answers GET /app/me/projects/{id} for a linked student.
func (s *Service) getMine(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	row, err := q.GetMyProject(ctx, dbq.GetMyProjectParams{
		ProjectID: id,
		OrgID:     a.ActiveOrgID,
		AccountID: a.AccountID,
	})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	students, err := loadStudentsMap(ctx, q, a.ActiveOrgID, []uuid.UUID{id}, false)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]View{"project": buildView(metaFromMyProject(row), students[id])})
}
