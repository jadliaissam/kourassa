// Package academic serves academic years and their semesters: the platform
// admin manages them per org, professors read their active org's.
package academic

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

const (
	dateLayout  = "2006-01-02"
	maxLabelLen = 100
	// A year spans at most two calendar years' worth of days, a semester at
	// most one: a typo in a year ("2062") is caught instead of stored.
	maxYearDays     = 731
	maxSemesterDays = 366
)

// Service serves the academic year routes on the request pool.
type Service struct {
	pool *pgxpool.Pool
}

// New returns a Service on pool, the request pool.
func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// Routes registers the admin CRUD and the professors' read endpoint.
func (s *Service) Routes(reg *authz.Registry) {
	const years = "/app/admin/orgs/{orgId}/years"
	reg.Handle("GET "+years, authz.Platform, s.admin(authz.Read, 0, s.list))
	reg.Handle("POST "+years, authz.Platform, s.admin(authz.Create, maxYearDays, s.createYear))
	reg.Handle("PUT "+years+"/{yearId}", authz.Platform, s.admin(authz.Update, maxYearDays, s.updateYear))
	reg.Handle("DELETE "+years+"/{yearId}", authz.Platform, s.admin(authz.Delete, 0, s.deleteYear))
	reg.Handle("POST "+years+"/{yearId}/semesters", authz.Platform, s.admin(authz.Create, maxSemesterDays, s.createSemester))
	reg.Handle("PUT "+years+"/{yearId}/semesters/{semesterId}", authz.Platform, s.admin(authz.Update, maxSemesterDays, s.updateSemester))
	reg.Handle("DELETE "+years+"/{yearId}/semesters/{semesterId}", authz.Platform, s.admin(authz.Delete, 0, s.deleteSemester))
	reg.Handle("GET /app/years", authz.Professor, s.HandleProfessorList)
}

// Semester is a semester as the API returns it. Dates are calendar days
// (YYYY-MM-DD), not instants.
type Semester struct {
	ID       uuid.UUID `json:"id"`
	YearID   uuid.UUID `json:"year_id"`
	Label    string    `json:"label"`
	StartsOn string    `json:"starts_on"`
	EndsOn   string    `json:"ends_on"`
}

// Year is an academic year with its semesters in date order.
type Year struct {
	ID        uuid.UUID  `json:"id"`
	Label     string     `json:"label"`
	StartsOn  string     `json:"starts_on"`
	EndsOn    string     `json:"ends_on"`
	Semesters []Semester `json:"semesters"`
}

func day(t time.Time) string { return t.Format(dateLayout) }

func semesterView(s dbq.Semester) Semester {
	return Semester{ID: s.ID, YearID: s.YearID, Label: s.Label, StartsOn: day(s.StartsOn), EndsOn: day(s.EndsOn)}
}

func yearView(y dbq.AcademicYear, sems []dbq.Semester) Year {
	v := Year{ID: y.ID, Label: y.Label, StartsOn: day(y.StartsOn), EndsOn: day(y.EndsOn), Semesters: []Semester{}}
	for _, s := range sems {
		if s.YearID == y.ID {
			v.Semesters = append(v.Semesters, semesterView(s))
		}
	}
	return v
}

// Period is the body of every create and update: a label and an inclusive
// date range.
type Period struct {
	Label    string `json:"label"`
	StartsOn string `json:"starts_on"`
	EndsOn   string `json:"ends_on"`

	start, end time.Time
}

// parse trims and validates p; maxDays bounds its length.
func (p *Period) parse(maxDays int) error {
	p.Label = strings.TrimSpace(p.Label)
	if p.Label == "" || utf8.RuneCountInString(p.Label) > maxLabelLen || strings.ContainsFunc(p.Label, unicode.IsControl) {
		return httpx.BadRequest("invalid_label", "label is required, at most 100 characters")
	}
	var err1, err2 error
	p.start, err1 = time.Parse(dateLayout, p.StartsOn)
	p.end, err2 = time.Parse(dateLayout, p.EndsOn)
	if err1 != nil || err2 != nil {
		return httpx.BadRequest("invalid_dates", "starts_on and ends_on are dates (YYYY-MM-DD)")
	}
	if !p.start.Before(p.end) {
		return httpx.BadRequest("invalid_dates", "starts_on must be before ends_on")
	}
	if p.end.Sub(p.start) > time.Duration(maxDays)*24*time.Hour {
		return httpx.BadRequest("period_too_long", "the period is too long")
	}
	return nil
}

// inside reports whether [start, end] lies within [outerStart, outerEnd].
func inside(start, end, outerStart, outerEnd time.Time) bool {
	return !start.Before(outerStart) && !end.After(outerEnd)
}

// overlap turns an exclusion-constraint violation into a 409.
func overlap(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23P01" {
		switch pe.ConstraintName {
		case "academic_years_no_overlap":
			return httpx.Conflict("year_overlap", "this period overlaps another academic year")
		case "semesters_no_overlap":
			return httpx.Conflict("semester_overlap", "this period overlaps another semester of the year")
		}
	}
	return err
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	}
	return err
}

func pathUUID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		return uuid.Nil, httpx.NotFound("not_found")
	}
	return id, nil
}

// adminReq is what an admin handler gets: the request, its actor, the org
// from the URL and queries running in that org's scope.
type adminReq struct {
	r     *http.Request
	actor auth.Actor
	org   uuid.UUID
	q     *dbq.Queries
	// p is the decoded, validated body of a create or update.
	p Period
}

type adminHandler func(w http.ResponseWriter, x adminReq) error

// admin runs h in a transaction scoped to the org in the URL: the platform
// admin manages one org's years at a time, and RLS (org_id = app_org_id())
// holds for this transaction like for any other. With maxDays > 0 the body
// is a Period, decoded and validated before the transaction starts, so a slow
// or invalid request never holds a connection or a lock.
func (s *Service) admin(act authz.Action, maxDays int, h adminHandler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.PlatformData}, act); err != nil {
			return err
		}
		org, err := pathUUID(r, "orgId")
		if err != nil {
			return err
		}
		var p Period
		if maxDays > 0 {
			if err := httpx.DecodeJSON(w, r, &p); err != nil {
				return err
			}
			if err := p.parse(maxDays); err != nil {
				return err
			}
		}
		scope := db.Scope{OrgID: org, AccountID: a.AccountID, Role: db.RolePlatformAdmin, ReadOnly: !act.IsWrite()}
		return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error {
			q := dbq.New(tx)
			if _, err := q.GetOrg(r.Context(), org); err != nil {
				return notFound(err)
			}
			return h(w, adminReq{r: r, actor: a, org: org, q: q, p: p})
		})
	}
}

// listYears loads every year of the org with its semesters (two bounded
// queries, no N+1).
func listYears(ctx context.Context, q *dbq.Queries, org uuid.UUID) ([]Year, error) {
	years, err := q.ListAcademicYears(ctx, org)
	if err != nil {
		return nil, err
	}
	sems, err := q.ListSemesters(ctx, org)
	if err != nil {
		return nil, err
	}
	// Fetched newest first (see the query); shown in date order.
	slices.Reverse(sems)
	out := make([]Year, 0, len(years))
	for _, y := range years {
		out = append(out, yearView(y, sems))
	}
	return out, nil
}

func (s *Service) list(w http.ResponseWriter, x adminReq) error {
	years, err := listYears(x.r.Context(), x.q, x.org)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]Year{"years": years})
}

// HandleProfessorList answers GET /app/years: the years and semesters of the
// professor's active org, read-only.
func (s *Service) HandleProfessorList(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Read); err != nil {
		return err
	}
	var years []Year
	scope := a.Scope()
	scope.ReadOnly = true
	err := db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) (err error) {
		years, err = listYears(r.Context(), dbq.New(tx), a.ActiveOrgID)
		return err
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]Year{"years": years})
}

func (s *Service) createYear(w http.ResponseWriter, x adminReq) error {
	p := x.p
	y, err := x.q.CreateAcademicYear(x.r.Context(), dbq.CreateAcademicYearParams{
		ID: db.NewID(), OrgID: x.org, Label: p.Label, StartsOn: p.start, EndsOn: p.end,
	})
	if err != nil {
		return overlap(err)
	}
	if err := audit.Org(x.r.Context(), x.q, x.actor, x.org, "academic_year.created", "academic_year", y.ID, nil); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]Year{"year": yearView(y, nil)})
}

// changed lists which of label/starts_on/ends_on differ, for the audit row.
func changed(label string, start, end time.Time, p Period) []string {
	var f []string
	if label != p.Label {
		f = append(f, "label")
	}
	if !start.Equal(p.start) {
		f = append(f, "starts_on")
	}
	if !end.Equal(p.end) {
		f = append(f, "ends_on")
	}
	return f
}

func (s *Service) updateYear(w http.ResponseWriter, x adminReq) error {
	id, err := pathUUID(x.r, "yearId")
	if err != nil {
		return err
	}
	p := x.p
	ctx := x.r.Context()
	// The lock serializes this with semester writes of the same year.
	before, err := x.q.GetAcademicYearForUpdate(ctx, dbq.GetAcademicYearForUpdateParams{ID: id, OrgID: x.org})
	if err != nil {
		return notFound(err)
	}
	sems, err := x.q.ListSemestersOfYear(ctx, dbq.ListSemestersOfYearParams{OrgID: x.org, YearID: id})
	if err != nil {
		return err
	}
	for _, sem := range sems {
		if !inside(sem.StartsOn, sem.EndsOn, p.start, p.end) {
			return httpx.Conflict("semesters_outside_year", "a semester of this year would fall outside the new dates")
		}
	}
	fields := changed(before.Label, before.StartsOn, before.EndsOn, p)
	y := before
	if len(fields) > 0 {
		if y, err = x.q.UpdateAcademicYear(ctx, dbq.UpdateAcademicYearParams{
			ID: id, OrgID: x.org, Label: p.Label, StartsOn: p.start, EndsOn: p.end,
		}); err != nil {
			return overlap(err)
		}
		if err := audit.Org(ctx, x.q, x.actor, x.org, "academic_year.updated", "academic_year", id, map[string]any{"fields": fields}); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]Year{"year": yearView(y, sems)})
}

func (s *Service) deleteYear(w http.ResponseWriter, x adminReq) error {
	id, err := pathUUID(x.r, "yearId")
	if err != nil {
		return err
	}
	ctx := x.r.Context()
	if _, err := x.q.GetAcademicYearForUpdate(ctx, dbq.GetAcademicYearForUpdateParams{ID: id, OrgID: x.org}); err != nil {
		return notFound(err)
	}
	sems, err := x.q.ListSemestersOfYear(ctx, dbq.ListSemestersOfYearParams{OrgID: x.org, YearID: id})
	if err != nil {
		return err
	}
	if len(sems) > 0 {
		return httpx.Conflict("year_has_semesters", "delete the year's semesters first")
	}
	if _, err := x.q.DeleteAcademicYear(ctx, dbq.DeleteAcademicYearParams{ID: id, OrgID: x.org}); err != nil {
		return err
	}
	if err := audit.Org(ctx, x.q, x.actor, x.org, "academic_year.deleted", "academic_year", id, nil); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// lockedYear loads and locks the year in the URL, for a semester write.
func lockedYear(x adminReq) (dbq.AcademicYear, error) {
	id, err := pathUUID(x.r, "yearId")
	if err != nil {
		return dbq.AcademicYear{}, err
	}
	y, err := x.q.GetAcademicYearForUpdate(x.r.Context(), dbq.GetAcademicYearForUpdateParams{ID: id, OrgID: x.org})
	return y, notFound(err)
}

func outsideYear() error {
	return httpx.BadRequest("semester_outside_year", "a semester must lie within its academic year")
}

func (s *Service) createSemester(w http.ResponseWriter, x adminReq) error {
	y, err := lockedYear(x)
	if err != nil {
		return err
	}
	p := x.p
	if !inside(p.start, p.end, y.StartsOn, y.EndsOn) {
		return outsideYear()
	}
	sem, err := x.q.CreateSemester(x.r.Context(), dbq.CreateSemesterParams{
		ID: db.NewID(), OrgID: x.org, YearID: y.ID, Label: p.Label, StartsOn: p.start, EndsOn: p.end,
	})
	if err != nil {
		return overlap(err)
	}
	meta := map[string]any{"year": y.ID}
	if err := audit.Org(x.r.Context(), x.q, x.actor, x.org, "semester.created", "semester", sem.ID, meta); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]Semester{"semester": semesterView(sem)})
}

func (s *Service) updateSemester(w http.ResponseWriter, x adminReq) error {
	y, err := lockedYear(x)
	if err != nil {
		return err
	}
	id, err := pathUUID(x.r, "semesterId")
	if err != nil {
		return err
	}
	p := x.p
	ctx := x.r.Context()
	before, err := x.q.GetSemesterForUpdate(ctx, dbq.GetSemesterForUpdateParams{ID: id, OrgID: x.org, YearID: y.ID})
	if err != nil {
		return notFound(err)
	}
	if !inside(p.start, p.end, y.StartsOn, y.EndsOn) {
		return outsideYear()
	}
	fields := changed(before.Label, before.StartsOn, before.EndsOn, p)
	sem := before
	if len(fields) > 0 {
		if sem, err = x.q.UpdateSemester(ctx, dbq.UpdateSemesterParams{
			ID: id, OrgID: x.org, YearID: y.ID, Label: p.Label, StartsOn: p.start, EndsOn: p.end,
		}); err != nil {
			return overlap(err)
		}
		meta := map[string]any{"year": y.ID, "fields": fields}
		if err := audit.Org(ctx, x.q, x.actor, x.org, "semester.updated", "semester", id, meta); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]Semester{"semester": semesterView(sem)})
}

func (s *Service) deleteSemester(w http.ResponseWriter, x adminReq) error {
	y, err := lockedYear(x)
	if err != nil {
		return err
	}
	id, err := pathUUID(x.r, "semesterId")
	if err != nil {
		return err
	}
	n, err := x.q.DeleteSemester(x.r.Context(), dbq.DeleteSemesterParams{ID: id, OrgID: x.org, YearID: y.ID})
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23503" && pe.ConstraintName == "classes_semester_fkey" {
		// A class (M1-T02) points at it.
		return httpx.Conflict("semester_has_classes", "classes use this semester")
	}
	if err != nil {
		return err
	}
	if n == 0 {
		return httpx.NotFound("not_found")
	}
	if err := audit.Org(x.r.Context(), x.q, x.actor, x.org, "semester.deleted", "semester", id, map[string]any{"year": y.ID}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
