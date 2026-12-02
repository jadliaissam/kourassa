// Package phd serves PhD supervision records, minimal co-supervisors (view +
// comment), and comments (M13-T01a). Spec: docs/specs/phd.md.
package phd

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
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/names"
)

const (
	// PageSize bounds one page of PhD record and comment lists.
	PageSize = 50
	// MaxCosupervisors bounds how many co-supervisors can be linked to one PhD record.
	MaxCosupervisors = 3
	// SearchLimit bounds student and professor search results in an org.
	SearchLimit = 20

	minQuery       = 2
	maxQuery       = 100
	maxTitleLen    = 300
	maxShortLen    = 200
	maxAbstractLen = 10000
	minEnrollYear  = 1990
	maxEnrollYear  = 2100
	maxJSONBody    = 256 << 10
	dateLayout     = "2006-01-02"
)

// States are the supported PhD record lifecycle states.
var States = []string{"active", "defended", "suspended", "archived"}

// Service serves the PhD routes on the request pool.
type Service struct {
	pool  *pgxpool.Pool
	now   func() time.Time
	files *files.Service
}

// New returns a Service on pool, the request pool.
func New(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, now: time.Now}
}

// WithFiles configures the files service used by yearly report attachments
// and their downloads (M13-T03a).
func (s *Service) WithFiles(fs *files.Service) *Service {
	s.files = fs
	return s
}

// WithClock overrides the service clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

// Routes registers the professor and student PhD routes.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("GET /app/phd", authz.Professor, s.run(authz.Read, s.list))
	reg.Handle("POST /app/phd", authz.Professor, s.run(authz.Create, s.create))
	reg.Handle("GET /app/phd/students", authz.Professor, s.run(authz.Read, s.searchStudents))
	reg.Handle("GET /app/phd/professors", authz.Professor, s.run(authz.Read, s.searchProfessors))
	reg.Handle("GET /app/phd/{id}", authz.Professor, s.run(authz.Read, s.get))
	reg.Handle("PATCH /app/phd/{id}", authz.Professor, s.run(authz.Update, s.patch))
	reg.Handle("DELETE /app/phd/{id}", authz.Professor, s.run(authz.Delete, s.delete))
	reg.Handle("POST /app/phd/{id}/cosupervisors", authz.Professor, s.run(authz.Update, s.addCosupervisor))
	reg.Handle("DELETE /app/phd/{id}/cosupervisors/{professorId}", authz.Professor, s.run(authz.Update, s.removeCosupervisor))
	reg.Handle("GET /app/phd/{id}/comments", authz.Professor, s.run(authz.Read, s.listComments))
	reg.Handle("POST /app/phd/{id}/comments", authz.Professor, s.run(authz.Create, s.createComment))
	reg.Handle("GET /app/phd/{id}/stages", authz.Professor, s.run(authz.Read, s.listStages))
	reg.Handle("POST /app/phd/{id}/stages", authz.Professor, s.run(authz.Create, s.createStage))
	reg.Handle("PATCH /app/phd/{id}/stages/{stageId}", authz.Professor, s.run(authz.Update, s.patchStage))
	reg.Handle("PUT /app/phd/{id}/stages/reorder", authz.Professor, s.run(authz.Update, s.reorderStages))
	reg.Handle("DELETE /app/phd/{id}/stages/{stageId}", authz.Professor, s.run(authz.Delete, s.deleteStage))
	reg.Handle("GET /app/phd/{id}/reports", authz.Professor, s.run(authz.Read, s.listReports))
	reg.Handle("PUT /app/phd/{id}/reports/{reportId}/review", authz.Professor, s.run(authz.Update, s.reviewReport))
	reg.Handle("GET /app/phd/{id}/reports/files/{fileId}/download", authz.Professor, s.run(authz.Read, s.downloadReportFile))
	reg.Handle("GET /app/phd/{id}/deliverables", authz.Professor, s.run(authz.Read, s.listDeliverables))
	reg.Handle("POST /app/phd/{id}/deliverables", authz.Professor, s.run(authz.Create, s.createDeliverable))
	reg.Handle("PATCH /app/phd/{id}/deliverables/{deliverableId}", authz.Professor, s.run(authz.Update, s.patchDeliverable))
	reg.Handle("DELETE /app/phd/{id}/deliverables/{deliverableId}", authz.Professor, s.run(authz.Delete, s.deleteDeliverable))
	reg.Handle("GET /app/phd/{id}/timeline", authz.Professor, s.run(authz.Read, s.listTimeline))

	reg.Handle("GET /app/me/phd", authz.Student, s.run(authz.Read, s.listMine))
	reg.Handle("GET /app/me/phd/{id}", authz.Student, s.run(authz.Read, s.getMine))
	reg.Handle("GET /app/me/phd/{id}/comments", authz.Student, s.run(authz.Read, s.listMyComments))
	reg.Handle("POST /app/me/phd/{id}/comments", authz.Student, s.run(authz.Create, s.createMyComment))
	reg.Handle("GET /app/me/phd/{id}/stages", authz.Student, s.run(authz.Read, s.listMyStages))
	reg.Handle("GET /app/me/phd/{id}/reports", authz.Student, s.run(authz.Read, s.listMyReports))
	reg.Handle("POST /app/me/phd/{id}/reports", authz.Student, s.submitMyReport)
	reg.Handle("PATCH /app/me/phd/{id}/reports/{reportId}", authz.Student, s.patchMyReport)
	reg.Handle("GET /app/me/phd/{id}/reports/files/{fileId}/download", authz.Student, s.run(authz.Read, s.downloadMyReportFile))
	reg.Handle("GET /app/me/phd/{id}/deliverables", authz.Student, s.run(authz.Read, s.listMyDeliverables))
	reg.Handle("POST /app/me/phd/{id}/deliverables", authz.Student, s.run(authz.Create, s.createMyDeliverable))
	reg.Handle("PATCH /app/me/phd/{id}/deliverables/{deliverableId}", authz.Student, s.run(authz.Update, s.patchMyDeliverable))
	reg.Handle("DELETE /app/me/phd/{id}/deliverables/{deliverableId}", authz.Student, s.run(authz.Delete, s.deleteMyDeliverable))
	reg.Handle("GET /app/me/phd/{id}/timeline", authz.Student, s.run(authz.Read, s.listMyTimeline))
}

// StudentSummary is the PhD candidate on a PhD record. Email, InstitutionalID,
// and Status are omitted on student-facing endpoints.
type StudentSummary struct {
	ID              uuid.UUID `json:"id"`
	DisplayName     string    `json:"display_name"`
	Email           string    `json:"email,omitempty"`
	Status          string    `json:"status,omitempty"`
	InstitutionalID *string   `json:"institutional_id,omitempty"`
}

// Cosupervisor is a co-supervisor linked to a PhD record. Email and Status
// are omitted on student-facing endpoints.
type Cosupervisor struct {
	ProfessorID      uuid.UUID `json:"professor_id"`
	DisplayName      string    `json:"display_name"`
	Email            string    `json:"email,omitempty"`
	Status           string    `json:"status,omitempty"`
	MembershipStatus string    `json:"membership_status,omitempty"`
	AddedAt          time.Time `json:"added_at"`
}

// StudentOption is a candidate active student returned by student search.
type StudentOption struct {
	ID              uuid.UUID `json:"id"`
	DisplayName     string    `json:"display_name"`
	AltName         *string   `json:"alt_name"`
	Email           string    `json:"email"`
	InstitutionalID *string   `json:"institutional_id"`
}

// ProfessorOption is a candidate active professor returned by professor search.
type ProfessorOption struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
	AltName     *string   `json:"alt_name"`
	Email       string    `json:"email"`
}

// View is a PhD record as the API returns it.
type View struct {
	ID             uuid.UUID      `json:"id"`
	OrgID          uuid.UUID      `json:"org_id"`
	SupervisorID   uuid.UUID      `json:"supervisor_id"`
	SupervisorName string         `json:"supervisor_name"`
	Role           string         `json:"role,omitempty"`
	Student        StudentSummary `json:"student"`
	Title          string         `json:"title"`
	AbstractMD     string         `json:"abstract_md"`
	Laboratory     string         `json:"laboratory"`
	Specialty      string         `json:"specialty"`
	EnrollmentYear int16          `json:"enrollment_year"`
	State          string         `json:"state"`
	StartedOn      *string        `json:"started_on"`
	DefendedOn     *string        `json:"defended_on"`
	ReadOnly       bool           `json:"read_only"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
	Cosupervisors  []Cosupervisor `json:"cosupervisors"`
}

// ReadOnlyReason reports why a PhD record refuses changes, or "" when writable.
func ReadOnlyReason(state string, orgArchivedAt *time.Time, membershipStatus, supervisorStatus string) string {
	switch {
	case state == "archived":
		return "phd_archived"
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

func validateDateRange(startedOn, defendedOn *time.Time) error {
	if startedOn != nil && defendedOn != nil && startedOn.After(*defendedOn) {
		return httpx.BadRequest("invalid_dates", "started_on must be on or before defended_on")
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

type phdMeta struct {
	ID                     uuid.UUID
	OrgID                  uuid.UUID
	SupervisorID           uuid.UUID
	SupervisorName         string
	Role                   string
	StudentID              uuid.UUID
	StudentName            string
	StudentEmail           string
	StudentStatus          string
	StudentInstitutionalID *string
	Title                  string
	AbstractMD             string
	Laboratory             string
	Specialty              string
	EnrollmentYear         int16
	State                  string
	StartedOn              *time.Time
	DefendedOn             *time.Time
	OrgArchivedAt          *time.Time
	MembershipStatus       string
	SupervisorStatus       string
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

func metaFromGetProfessor(r dbq.GetPhdRecordForProfessorRow) phdMeta {
	return phdMeta{
		ID: r.ID, OrgID: r.OrgID, SupervisorID: r.SupervisorID, SupervisorName: r.SupervisorName, Role: r.Role,
		StudentID: r.StudentID, StudentName: r.StudentName, StudentEmail: r.StudentEmail,
		StudentStatus: r.StudentStatus, StudentInstitutionalID: r.StudentInstitutionalID,
		Title: r.Title, AbstractMD: r.AbstractMd, Laboratory: r.Laboratory, Specialty: r.Specialty,
		EnrollmentYear: r.EnrollmentYear, State: r.State, StartedOn: r.StartedOn, DefendedOn: r.DefendedOn,
		OrgArchivedAt: r.OrgArchivedAt, MembershipStatus: r.MembershipStatus, SupervisorStatus: r.SupervisorStatus,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func metaFromListProfessor(r dbq.ListProfessorPhdRecordsRow) phdMeta {
	return phdMeta{
		ID: r.ID, OrgID: r.OrgID, SupervisorID: r.SupervisorID, SupervisorName: r.SupervisorName, Role: r.Role,
		StudentID: r.StudentID, StudentName: r.StudentName, StudentEmail: r.StudentEmail,
		StudentStatus: r.StudentStatus, StudentInstitutionalID: r.StudentInstitutionalID,
		Title: r.Title, AbstractMD: r.AbstractMd, Laboratory: r.Laboratory, Specialty: r.Specialty,
		EnrollmentYear: r.EnrollmentYear, State: r.State, StartedOn: r.StartedOn, DefendedOn: r.DefendedOn,
		OrgArchivedAt: r.OrgArchivedAt, MembershipStatus: r.MembershipStatus, SupervisorStatus: r.SupervisorStatus,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func metaFromListMy(r dbq.ListMyPhdRecordsRow) phdMeta {
	return phdMeta{
		ID: r.ID, OrgID: r.OrgID, SupervisorID: r.SupervisorID, SupervisorName: r.SupervisorName,
		StudentID: r.StudentID, StudentName: r.StudentName, StudentEmail: r.StudentEmail,
		StudentStatus: r.StudentStatus, StudentInstitutionalID: r.StudentInstitutionalID,
		Title: r.Title, AbstractMD: r.AbstractMd, Laboratory: r.Laboratory, Specialty: r.Specialty,
		EnrollmentYear: r.EnrollmentYear, State: r.State, StartedOn: r.StartedOn, DefendedOn: r.DefendedOn,
		OrgArchivedAt: r.OrgArchivedAt, MembershipStatus: r.MembershipStatus, SupervisorStatus: r.SupervisorStatus,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func metaFromGetMy(r dbq.GetMyPhdRecordRow) phdMeta {
	return phdMeta{
		ID: r.ID, OrgID: r.OrgID, SupervisorID: r.SupervisorID, SupervisorName: r.SupervisorName,
		StudentID: r.StudentID, StudentName: r.StudentName, StudentEmail: r.StudentEmail,
		StudentStatus: r.StudentStatus, StudentInstitutionalID: r.StudentInstitutionalID,
		Title: r.Title, AbstractMD: r.AbstractMd, Laboratory: r.Laboratory, Specialty: r.Specialty,
		EnrollmentYear: r.EnrollmentYear, State: r.State, StartedOn: r.StartedOn, DefendedOn: r.DefendedOn,
		OrgArchivedAt: r.OrgArchivedAt, MembershipStatus: r.MembershipStatus, SupervisorStatus: r.SupervisorStatus,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func buildView(m phdMeta, cosups []Cosupervisor, includePrivate bool) View {
	if cosups == nil {
		cosups = []Cosupervisor{}
	}
	st := StudentSummary{
		ID:          m.StudentID,
		DisplayName: m.StudentName,
	}
	if includePrivate {
		st.Email = m.StudentEmail
		st.Status = m.StudentStatus
		st.InstitutionalID = m.StudentInstitutionalID
	}
	ro := ReadOnlyReason(m.State, m.OrgArchivedAt, m.MembershipStatus, m.SupervisorStatus) != ""
	if includePrivate && m.Role == "cosupervisor" {
		ro = true
	}
	return View{
		ID:             m.ID,
		OrgID:          m.OrgID,
		SupervisorID:   m.SupervisorID,
		SupervisorName: m.SupervisorName,
		Role:           m.Role,
		Student:        st,
		Title:          m.Title,
		AbstractMD:     m.AbstractMD,
		Laboratory:     m.Laboratory,
		Specialty:      m.Specialty,
		EnrollmentYear: m.EnrollmentYear,
		State:          m.State,
		StartedOn:      formatDate(m.StartedOn),
		DefendedOn:     formatDate(m.DefendedOn),
		ReadOnly:       ro,
		CreatedAt:      m.CreatedAt,
		UpdatedAt:      m.UpdatedAt,
		Cosupervisors:  cosups,
	}
}

func loadCosupervisorsMap(ctx context.Context, q *dbq.Queries, orgID uuid.UUID, phdIDs []uuid.UUID, includePrivate bool) (map[uuid.UUID][]Cosupervisor, error) {
	out := make(map[uuid.UUID][]Cosupervisor, len(phdIDs))
	if len(phdIDs) == 0 {
		return out, nil
	}
	rows, err := q.ListPhdCosupervisorsBatch(ctx, dbq.ListPhdCosupervisorsBatchParams{
		OrgID:  orgID,
		PhdIds: phdIDs,
	})
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		c := Cosupervisor{
			ProfessorID: row.ProfessorID,
			DisplayName: row.DisplayName,
			AddedAt:     row.AddedAt,
		}
		if includePrivate {
			c.Email = row.Email
			c.Status = row.Status
			c.MembershipStatus = row.MembershipStatus
		}
		out[row.PhdID] = append(out[row.PhdID], c)
	}
	return out, nil
}

func (s *Service) checkProfessorOrgWritable(ctx context.Context, q *dbq.Queries, orgID, professorID uuid.UUID) error {
	member, err := q.IsActiveMember(ctx, dbq.IsActiveMemberParams{OrgID: orgID, ProfessorID: professorID})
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
		return httpx.Conflict("org_archived", "restore the org before changing PhD records")
	}
	return nil
}

func (s *Service) lockSupervisorPhd(ctx context.Context, q *dbq.Queries, id, orgID, actorID uuid.UUID) (dbq.PhdRecord, error) {
	member, err := q.IsActiveMember(ctx, dbq.IsActiveMemberParams{OrgID: orgID, ProfessorID: actorID})
	if err != nil {
		return dbq.PhdRecord{}, err
	}
	if !member {
		return dbq.PhdRecord{}, httpx.NotFound("not_found")
	}
	acc, err := q.GetPhdRecordAccess(ctx, dbq.GetPhdRecordAccessParams{
		ID:          id,
		OrgID:       orgID,
		ProfessorID: actorID,
	})
	if err != nil {
		return dbq.PhdRecord{}, notFoundIfNoRows(err)
	}
	if acc.Role != "supervisor" {
		return dbq.PhdRecord{}, httpx.Forbidden("forbidden")
	}
	rec, err := q.GetPhdRecordForUpdate(ctx, dbq.GetPhdRecordForUpdateParams{ID: id, OrgID: orgID})
	if err != nil {
		return dbq.PhdRecord{}, notFoundIfNoRows(err)
	}
	if err := s.checkProfessorOrgWritable(ctx, q, rec.OrgID, actorID); err != nil {
		return dbq.PhdRecord{}, err
	}
	return rec, nil
}

func validateActiveStudent(ctx context.Context, q *dbq.Queries, studentID, orgID uuid.UUID) error {
	if studentID == uuid.Nil {
		return httpx.BadRequest("invalid_account", "student_id is required")
	}
	acc, err := q.GetOrgStudentAccountForPhd(ctx, dbq.GetOrgStudentAccountForPhdParams{ID: studentID, OrgID: &orgID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if acc.Status != "active" {
		return httpx.Conflict("student_not_active", "this student account is not active")
	}
	return nil
}

func validateActiveProfessor(ctx context.Context, q *dbq.Queries, professorID, orgID uuid.UUID) error {
	if professorID == uuid.Nil {
		return httpx.BadRequest("invalid_account", "professor_id is required")
	}
	prof, err := q.GetOrgActiveProfessor(ctx, dbq.GetOrgActiveProfessorParams{OrgID: orgID, ProfessorID: professorID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if prof.AccountStatus != "active" || prof.MembershipStatus != "active" {
		return httpx.Conflict("professor_not_active", "this professor is not active in the org")
	}
	return nil
}

func (s *Service) loadProfessorPhd(ctx context.Context, q *dbq.Queries, id, orgID, professorID uuid.UUID) (View, error) {
	row, err := q.GetPhdRecordForProfessor(ctx, dbq.GetPhdRecordForProfessorParams{
		ID:          id,
		OrgID:       orgID,
		ProfessorID: professorID,
	})
	if err != nil {
		return View{}, notFoundIfNoRows(err)
	}
	cosups, err := loadCosupervisorsMap(ctx, q, orgID, []uuid.UUID{id}, true)
	if err != nil {
		return View{}, err
	}
	return buildView(metaFromGetProfessor(row), cosups[id], true), nil
}

// list answers GET /app/phd?state=&limit=&cursor=.
func (s *Service) list(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	qs := r.URL.Query()
	var stateFilter *string
	if st := qs.Get("state"); st != "" {
		if !slices.Contains(States, st) {
			return httpx.BadRequest("invalid_state", "state must be active, defended, suspended or archived")
		}
		stateFilter = &st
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
	rows, err := q.ListProfessorPhdRecords(ctx, dbq.ListProfessorPhdRecordsParams{
		OrgID:       a.ActiveOrgID,
		ProfessorID: a.AccountID,
		State:       stateFilter,
		BeforeID:    beforeID,
		BeforeAt:    beforeAt,
		Lim:         int32(lim + 1),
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
	cosups, err := loadCosupervisorsMap(ctx, q, a.ActiveOrgID, ids, true)
	if err != nil {
		return err
	}
	out := struct {
		PhDs []View `json:"phds"`
		Next string `json:"next"`
	}{PhDs: make([]View, 0, len(rows))}
	for _, row := range rows {
		out.PhDs = append(out.PhDs, buildView(metaFromListProfessor(row), cosups[row.ID], true))
	}
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		out.Next = cursor(last.CreatedAt, last.ID)
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

type createInput struct {
	OrgID          *uuid.UUID `json:"org_id"`
	StudentID      uuid.UUID  `json:"student_id"`
	Title          string     `json:"title"`
	AbstractMD     string     `json:"abstract_md"`
	Laboratory     string     `json:"laboratory"`
	Specialty      string     `json:"specialty"`
	EnrollmentYear int        `json:"enrollment_year"`
	StartedOn      *string    `json:"started_on"`
	DefendedOn     *string    `json:"defended_on"`
}

// create answers POST /app/phd.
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
	title, err := validateLine(in.Title, true, maxTitleLen, "invalid_title", "a title of 1 to 300 characters is required")
	if err != nil {
		return err
	}
	abstract, err := validateMarkdownCode(in.AbstractMD, maxAbstractLen, "invalid_abstract", "abstract_md has at most 10000 characters")
	if err != nil {
		return err
	}
	lab, err := validateLine(in.Laboratory, false, maxShortLen, "invalid_laboratory", "laboratory has at most 200 characters")
	if err != nil {
		return err
	}
	spec, err := validateLine(in.Specialty, false, maxShortLen, "invalid_specialty", "specialty has at most 200 characters")
	if err != nil {
		return err
	}
	if in.EnrollmentYear < minEnrollYear || in.EnrollmentYear > maxEnrollYear {
		return httpx.BadRequest("invalid_enrollment_year", "enrollment_year must be between 1990 and 2100")
	}
	startedOn, err := parseDateOpt(in.StartedOn)
	if err != nil {
		return err
	}
	defendedOn, err := parseDateOpt(in.DefendedOn)
	if err != nil {
		return err
	}
	if err := validateDateRange(startedOn, defendedOn); err != nil {
		return err
	}

	ctx := r.Context()
	q := dbq.New(tx)
	if err := s.checkProfessorOrgWritable(ctx, q, orgID, a.AccountID); err != nil {
		return err
	}
	if err := validateActiveStudent(ctx, q, in.StudentID, orgID); err != nil {
		return err
	}

	rec, err := q.CreatePhdRecord(ctx, dbq.CreatePhdRecordParams{
		ID:             db.NewID(),
		OrgID:          orgID,
		SupervisorID:   a.AccountID,
		StudentID:      in.StudentID,
		Title:          title,
		AbstractMd:     abstract,
		Laboratory:     lab,
		Specialty:      spec,
		EnrollmentYear: int16(in.EnrollmentYear),
		StartedOn:      startedOn,
		DefendedOn:     defendedOn,
	})
	if err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, orgID, "phd.created", "phd", rec.ID, map[string]any{
		"student":         rec.StudentID,
		"enrollment_year": rec.EnrollmentYear,
	}); err != nil {
		return err
	}
	v, err := s.loadProfessorPhd(ctx, q, rec.ID, orgID, a.AccountID)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]View{"phd": v})
}

// get answers GET /app/phd/{id}.
func (s *Service) get(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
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
	v, err := s.loadProfessorPhd(ctx, q, id, a.ActiveOrgID, a.AccountID)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]View{"phd": v})
}

type patchInput struct {
	Title          opt[string] `json:"title"`
	AbstractMD     opt[string] `json:"abstract_md"`
	Laboratory     opt[string] `json:"laboratory"`
	Specialty      opt[string] `json:"specialty"`
	EnrollmentYear opt[int]    `json:"enrollment_year"`
	State          opt[string] `json:"state"`
	StartedOn      opt[string] `json:"started_on"`
	DefendedOn     opt[string] `json:"defended_on"`
}

// patch answers PATCH /app/phd/{id}.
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
	before, err := s.lockSupervisorPhd(ctx, q, id, a.ActiveOrgID, a.AccountID)
	if err != nil {
		return err
	}

	next := before
	if in.Title.Set {
		if in.Title.Val == nil {
			return httpx.BadRequest("invalid_title", "a title of 1 to 300 characters is required")
		}
		if next.Title, err = validateLine(*in.Title.Val, true, maxTitleLen, "invalid_title", "a title of 1 to 300 characters is required"); err != nil {
			return err
		}
	}
	if in.AbstractMD.Set {
		if in.AbstractMD.Val == nil {
			next.AbstractMd = ""
		} else if next.AbstractMd, err = validateMarkdownCode(*in.AbstractMD.Val, maxAbstractLen, "invalid_abstract", "abstract_md has at most 10000 characters"); err != nil {
			return err
		}
	}
	if in.Laboratory.Set {
		if in.Laboratory.Val == nil {
			next.Laboratory = ""
		} else if next.Laboratory, err = validateLine(*in.Laboratory.Val, false, maxShortLen, "invalid_laboratory", "laboratory has at most 200 characters"); err != nil {
			return err
		}
	}
	if in.Specialty.Set {
		if in.Specialty.Val == nil {
			next.Specialty = ""
		} else if next.Specialty, err = validateLine(*in.Specialty.Val, false, maxShortLen, "invalid_specialty", "specialty has at most 200 characters"); err != nil {
			return err
		}
	}
	if in.EnrollmentYear.Set {
		if in.EnrollmentYear.Val == nil || *in.EnrollmentYear.Val < minEnrollYear || *in.EnrollmentYear.Val > maxEnrollYear {
			return httpx.BadRequest("invalid_enrollment_year", "enrollment_year must be between 1990 and 2100")
		}
		next.EnrollmentYear = int16(*in.EnrollmentYear.Val)
	}
	if in.State.Set {
		if in.State.Val == nil || !slices.Contains(States, *in.State.Val) {
			return httpx.BadRequest("invalid_state", "state must be active, defended, suspended or archived")
		}
		next.State = *in.State.Val
	}
	if in.StartedOn.Set {
		if next.StartedOn, err = parseDateOpt(in.StartedOn.Val); err != nil {
			return err
		}
	}
	if in.DefendedOn.Set {
		if next.DefendedOn, err = parseDateOpt(in.DefendedOn.Val); err != nil {
			return err
		}
	}
	if err := validateDateRange(next.StartedOn, next.DefendedOn); err != nil {
		return err
	}

	fields := changedFields(before, next)
	if len(fields) == 0 {
		v, err := s.loadProfessorPhd(ctx, q, id, before.OrgID, a.AccountID)
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, map[string]View{"phd": v})
	}
	if before.State == "archived" && (next.State == "archived" || len(fields) > 1 || fields[0] != "state") {
		return httpx.Conflict("phd_archived", "unarchive this PhD record before editing it")
	}

	if _, err := q.UpdatePhdRecord(ctx, dbq.UpdatePhdRecordParams{
		ID:             id,
		OrgID:          before.OrgID,
		SupervisorID:   a.AccountID,
		Title:          next.Title,
		AbstractMd:     next.AbstractMd,
		Laboratory:     next.Laboratory,
		Specialty:      next.Specialty,
		EnrollmentYear: next.EnrollmentYear,
		State:          next.State,
		StartedOn:      next.StartedOn,
		DefendedOn:     next.DefendedOn,
	}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, before.OrgID, "phd.updated", "phd", id, map[string]any{
		"fields": fields,
		"state":  next.State,
	}); err != nil {
		return err
	}
	v, err := s.loadProfessorPhd(ctx, q, id, before.OrgID, a.AccountID)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]View{"phd": v})
}

func changedFields(a, b dbq.PhdRecord) []string {
	var out []string
	add := func(diff bool, name string) {
		if diff {
			out = append(out, name)
		}
	}
	add(a.Title != b.Title, "title")
	add(a.AbstractMd != b.AbstractMd, "abstract_md")
	add(a.Laboratory != b.Laboratory, "laboratory")
	add(a.Specialty != b.Specialty, "specialty")
	add(a.EnrollmentYear != b.EnrollmentYear, "enrollment_year")
	add(a.State != b.State, "state")
	add(!sameTimePtr(a.StartedOn, b.StartedOn), "started_on")
	add(!sameTimePtr(a.DefendedOn, b.DefendedOn), "defended_on")
	return out
}

// delete answers DELETE /app/phd/{id}.
func (s *Service) delete(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	rec, err := s.lockSupervisorPhd(ctx, q, id, a.ActiveOrgID, a.AccountID)
	if err != nil {
		return err
	}
	if rec.State == "archived" {
		return httpx.Conflict("phd_archived", "unarchive this PhD record before deleting it")
	}
	n, err := q.DeletePhdRecord(ctx, dbq.DeletePhdRecordParams{
		ID:           id,
		OrgID:        rec.OrgID,
		SupervisorID: a.AccountID,
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return httpx.NotFound("not_found")
	}
	if err := audit.Org(ctx, q, a, rec.OrgID, "phd.deleted", "phd", id, map[string]any{"state": rec.State}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func parseSearchPattern(r *http.Request) (*string, error) {
	raw := r.URL.Query().Get("q")
	if !utf8.ValidString(raw) || strings.ContainsFunc(raw, func(r rune) bool { return unicode.IsControl(r) }) {
		return nil, httpx.BadRequest("invalid_query", "q is not valid text")
	}
	text := strings.TrimSpace(raw)
	if text == "" {
		return nil, nil
	}
	if n := utf8.RuneCountInString(text); n < minQuery || n > maxQuery {
		return nil, httpx.BadRequest("invalid_query", "q: 2 to 100 characters when provided")
	}
	p := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(text)) + "%"
	return &p, nil
}

// searchStudents answers GET /app/phd/students?q=.
func (s *Service) searchStudents(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	pattern, err := parseSearchPattern(r)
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
	p := dbq.SearchOrgActiveStudentsForPhdParams{OrgID: &a.ActiveOrgID, Pattern: pattern, Lim: SearchLimit}
	// The French order is the index's; the Arabic one sorts the shown name.
	search := q.SearchOrgActiveStudentsForPhd
	if db.ScopeLocale(ctx, a.Scope()) == db.LocaleAr {
		search = func(ctx context.Context, p dbq.SearchOrgActiveStudentsForPhdParams) ([]dbq.SearchOrgActiveStudentsForPhdRow, error) {
			rows, err := q.SearchOrgActiveStudentsForPhdAr(ctx, dbq.SearchOrgActiveStudentsForPhdArParams(p))
			out := make([]dbq.SearchOrgActiveStudentsForPhdRow, len(rows))
			for i, x := range rows {
				out[i] = dbq.SearchOrgActiveStudentsForPhdRow(x)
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

// searchProfessors answers GET /app/phd/professors?q=.
func (s *Service) searchProfessors(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	pattern, err := parseSearchPattern(r)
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
	rows, err := q.SearchOrgActiveProfessors(ctx, dbq.SearchOrgActiveProfessorsParams{
		OrgID:   a.ActiveOrgID,
		Pattern: pattern,
		Lim:     SearchLimit,
	})
	if err != nil {
		return err
	}
	out := make([]ProfessorOption, 0, len(rows))
	for _, x := range rows {
		out = append(out, ProfessorOption{
			ID:          x.ID,
			DisplayName: x.DisplayName,
			AltName:     names.Alt(x.AltName),
			Email:       x.Email,
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]ProfessorOption{"professors": out})
}

// addCosupervisor answers POST /app/phd/{id}/cosupervisors {professor_id}.
func (s *Service) addCosupervisor(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		ProfessorID uuid.UUID `json:"professor_id"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, maxJSONBody); err != nil {
		return err
	}
	if in.ProfessorID == uuid.Nil {
		return httpx.BadRequest("invalid_account", "professor_id is required")
	}

	ctx := r.Context()
	q := dbq.New(tx)
	rec, err := s.lockSupervisorPhd(ctx, q, id, a.ActiveOrgID, a.AccountID)
	if err != nil {
		return err
	}
	if rec.State == "archived" {
		return httpx.Conflict("phd_archived", "unarchive this PhD record before linking co-supervisors")
	}
	if in.ProfessorID == rec.SupervisorID {
		return httpx.BadRequest("cannot_cosupervise_self", "the supervisor cannot be added as a co-supervisor")
	}
	if err := validateActiveProfessor(ctx, q, in.ProfessorID, rec.OrgID); err != nil {
		return err
	}
	linked, err := q.IsPhdCosupervisor(ctx, dbq.IsPhdCosupervisorParams{
		PhdID:       id,
		OrgID:       rec.OrgID,
		ProfessorID: in.ProfessorID,
	})
	if err != nil {
		return err
	}
	if linked {
		return httpx.Conflict("already_linked", "this professor is already a co-supervisor on this PhD record")
	}
	cnt, err := q.CountPhdCosupervisors(ctx, dbq.CountPhdCosupervisorsParams{
		PhdID: id,
		OrgID: rec.OrgID,
	})
	if err != nil {
		return err
	}
	if cnt >= MaxCosupervisors {
		return httpx.Conflict("too_many_cosupervisors", "a PhD record has at most 3 co-supervisors")
	}
	if _, err := q.AddPhdCosupervisor(ctx, dbq.AddPhdCosupervisorParams{
		PhdID:       id,
		OrgID:       rec.OrgID,
		ProfessorID: in.ProfessorID,
	}); err != nil {
		return err
	}
	if err := q.TouchPhdRecordUpdated(ctx, dbq.TouchPhdRecordUpdatedParams{ID: id, OrgID: rec.OrgID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, rec.OrgID, "phd.cosupervisor_added", "phd", id, map[string]any{
		"professor": in.ProfessorID,
	}); err != nil {
		return err
	}
	v, err := s.loadProfessorPhd(ctx, q, id, rec.OrgID, a.AccountID)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]View{"phd": v})
}

// removeCosupervisor answers DELETE /app/phd/{id}/cosupervisors/{professorId}.
func (s *Service) removeCosupervisor(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	professorID, err := pathUUID(r, "professorId")
	if err != nil {
		return err
	}

	ctx := r.Context()
	q := dbq.New(tx)
	rec, err := s.lockSupervisorPhd(ctx, q, id, a.ActiveOrgID, a.AccountID)
	if err != nil {
		return err
	}
	if rec.State == "archived" {
		return httpx.Conflict("phd_archived", "unarchive this PhD record before unlinking co-supervisors")
	}
	n, err := q.RemovePhdCosupervisor(ctx, dbq.RemovePhdCosupervisorParams{
		PhdID:       id,
		OrgID:       rec.OrgID,
		ProfessorID: professorID,
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return httpx.NotFound("not_found")
	}
	if err := q.TouchPhdRecordUpdated(ctx, dbq.TouchPhdRecordUpdatedParams{ID: id, OrgID: rec.OrgID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, rec.OrgID, "phd.cosupervisor_removed", "phd", id, map[string]any{
		"professor": professorID,
	}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// listMine answers GET /app/me/phd?limit=&cursor= for a PhD student.
func (s *Service) listMine(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	lim, beforeAt, beforeID, err := parsePageParams(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	rows, err := q.ListMyPhdRecords(ctx, dbq.ListMyPhdRecordsParams{
		OrgID:     a.ActiveOrgID,
		StudentID: a.AccountID,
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
	cosups, err := loadCosupervisorsMap(ctx, q, a.ActiveOrgID, ids, false)
	if err != nil {
		return err
	}
	out := struct {
		PhDs []View `json:"phds"`
		Next string `json:"next"`
	}{PhDs: make([]View, 0, len(rows))}
	for _, row := range rows {
		out.PhDs = append(out.PhDs, buildView(metaFromListMy(row), cosups[row.ID], false))
	}
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		out.Next = cursor(last.CreatedAt, last.ID)
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

// getMine answers GET /app/me/phd/{id} for a PhD student.
func (s *Service) getMine(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	row, err := q.GetMyPhdRecord(ctx, dbq.GetMyPhdRecordParams{
		ID:        id,
		OrgID:     a.ActiveOrgID,
		StudentID: a.AccountID,
	})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	cosups, err := loadCosupervisorsMap(ctx, q, a.ActiveOrgID, []uuid.UUID{id}, false)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]View{"phd": buildView(metaFromGetMy(row), cosups[id], false)})
}
