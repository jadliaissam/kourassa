package academic_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/academic"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

type fixture struct {
	h     http.Handler
	owner *pgxpool.Pool
	world *authztest.World
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	academic.New(api).Routes(reg)
	return fixture{h: mux, owner: owner, world: authztest.NewWorld(t, svc, owner)}
}

func (f fixture) as(c *http.Cookie, method, path, body string) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, body, c)
}

func (f fixture) admin(method, path, body string) *httptest.ResponseRecorder {
	return f.as(f.world.AdminC, method, path, body)
}

func period(label, start, end string) string {
	return fmt.Sprintf(`{"label":%q,"starts_on":%q,"ends_on":%q}`, label, start, end)
}

func errCode(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return v
}

func yearsPath(org uuid.UUID) string { return "/app/admin/orgs/" + org.String() + "/years" }

func (f fixture) createYear(t *testing.T, org uuid.UUID, label, start, end string) academic.Year {
	t.Helper()
	rec := f.admin("POST", yearsPath(org), period(label, start, end))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create year %s: %d %s", label, rec.Code, rec.Body)
	}
	return decode[struct{ Year academic.Year }](t, rec).Year
}

func (f fixture) createSemester(t *testing.T, org uuid.UUID, y academic.Year, label, start, end string) academic.Semester {
	t.Helper()
	rec := f.admin("POST", yearsPath(org)+"/"+y.ID.String()+"/semesters", period(label, start, end))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create semester %s: %d %s", label, rec.Code, rec.Body)
	}
	return decode[struct{ Semester academic.Semester }](t, rec).Semester
}

func (f fixture) actions(t *testing.T, org uuid.UUID) []string {
	t.Helper()
	rows, err := f.owner.Query(context.Background(),
		`SELECT action FROM audit_log WHERE org_id = $1 AND action LIKE 'academic_year.%' OR org_id = $1 AND action LIKE 'semester.%' ORDER BY at, id`, org)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			t.Fatal(err)
		}
		out = append(out, a)
	}
	return out
}

func TestYearCRUDAndOverlap(t *testing.T) {
	f := newFixture(t)
	org := f.world.A.Org.ID
	y := f.createYear(t, org, " 2025-2026 ", "2025-09-01", "2026-08-31")
	if y.Label != "2025-2026" || y.StartsOn != "2025-09-01" || y.EndsOn != "2026-08-31" || len(y.Semesters) != 0 {
		t.Errorf("created year: %+v", y)
	}
	// The next day starts a new year: no overlap.
	next := f.createYear(t, org, "2026-2027", "2026-09-01", "2027-08-31")

	for body, code := range map[string]string{
		period("Clash", "2026-08-31", "2027-01-01"):                            "year_overlap", // shares one day (inclusive)
		period("", "2028-09-01", "2029-08-31"):                                 "invalid_label",
		period("X", "2028-09-01", "2028-09-01"):                                "invalid_dates",
		period("X", "2029-09-01", "2028-09-01"):                                "invalid_dates",
		period("X", "2028-02-30", "2028-09-01"):                                "invalid_dates",
		period("X", "2028-09-01", "2031-09-01"):                                "period_too_long",
		`{"label":"A\u0000B","starts_on":"2028-09-01","ends_on":"2029-08-31"}`: "invalid_label",
	} {
		if rec := f.admin("POST", yearsPath(org), body); errCode(rec) != code {
			t.Errorf("%s: %d %s, want %s", body, rec.Code, rec.Body, code)
		}
	}

	rec := f.admin("PUT", yearsPath(org)+"/"+next.ID.String(), period("2026/2027", "2026-09-15", "2027-07-31"))
	if rec.Code != http.StatusOK || decode[struct{ Year academic.Year }](t, rec).Year.StartsOn != "2026-09-15" {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	// The same values again: no change, no audit row.
	if rec := f.admin("PUT", yearsPath(org)+"/"+next.ID.String(), period("2026/2027", "2026-09-15", "2027-07-31")); rec.Code != http.StatusOK {
		t.Fatalf("no-op update: %d %s", rec.Code, rec.Body)
	}
	if rec := f.admin("PUT", yearsPath(org)+"/"+next.ID.String(), period("2026/2027", "2026-08-01", "2027-07-31")); errCode(rec) != "year_overlap" {
		t.Errorf("update into another year: %d %s", rec.Code, rec.Body)
	}

	rec = f.admin("GET", yearsPath(org), "")
	years := decode[struct{ Years []academic.Year }](t, rec).Years
	if len(years) != 2 || years[0].ID != next.ID || years[1].ID != y.ID {
		t.Errorf("list (newest first): %+v", years)
	}

	if rec := f.admin("DELETE", yearsPath(org)+"/"+next.ID.String(), ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if rec := f.admin("DELETE", yearsPath(org)+"/"+next.ID.String(), ""); rec.Code != http.StatusNotFound {
		t.Errorf("delete again: %d", rec.Code)
	}
	want := []string{"academic_year.created", "academic_year.created", "academic_year.updated", "academic_year.deleted"}
	if got := f.actions(t, org); !slices.Equal(got, want) {
		t.Errorf("audit %v, want %v", got, want)
	}
}

func TestSemesters(t *testing.T) {
	f := newFixture(t)
	org := f.world.A.Org.ID
	y := f.createYear(t, org, "2025-2026", "2025-09-01", "2026-08-31")
	base := yearsPath(org) + "/" + y.ID.String()
	s1 := f.createSemester(t, org, y, "S1", "2025-09-15", "2026-01-31")
	f.createSemester(t, org, y, "S2", "2026-02-01", "2026-06-30")

	for body, code := range map[string]string{
		period("S3", "2026-06-30", "2026-07-15"): "semester_overlap",
		period("S0", "2025-08-01", "2025-09-30"): "semester_outside_year",
		period("S9", "2026-07-01", "2026-09-30"): "semester_outside_year",
	} {
		if rec := f.admin("POST", base+"/semesters", body); errCode(rec) != code {
			t.Errorf("%s: %d %s, want %s", body, rec.Code, rec.Body, code)
		}
	}

	rec := f.admin("PUT", base+"/semesters/"+s1.ID.String(), period("Semestre 1", "2025-09-08", "2026-01-31"))
	if rec.Code != http.StatusOK || decode[struct{ Semester academic.Semester }](t, rec).Semester.Label != "Semestre 1" {
		t.Fatalf("update semester: %d %s", rec.Code, rec.Body)
	}

	// The year cannot shrink past its semesters, nor be deleted while it has any.
	if rec := f.admin("PUT", base, period("2025-2026", "2025-10-01", "2026-08-31")); errCode(rec) != "semesters_outside_year" {
		t.Errorf("shrink: %d %s", rec.Code, rec.Body)
	}
	if rec := f.admin("DELETE", base, ""); errCode(rec) != "year_has_semesters" {
		t.Errorf("delete with semesters: %d %s", rec.Code, rec.Body)
	}

	years := decode[struct{ Years []academic.Year }](t, f.admin("GET", yearsPath(org), "")).Years
	if len(years) != 1 || len(years[0].Semesters) != 2 || years[0].Semesters[0].Label != "Semestre 1" {
		t.Errorf("list with semesters: %+v", years)
	}

	for _, s := range years[0].Semesters {
		if rec := f.admin("DELETE", base+"/semesters/"+s.ID.String(), ""); rec.Code != http.StatusNoContent {
			t.Fatalf("delete semester: %d %s", rec.Code, rec.Body)
		}
	}
	var semDeleted int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = 'semester.deleted'`).Scan(&semDeleted); err != nil || semDeleted != len(years[0].Semesters) {
		t.Errorf("semester.deleted audits: %d %v", semDeleted, err)
	}
	if rec := f.admin("DELETE", base, ""); rec.Code != http.StatusNoContent {
		t.Errorf("delete emptied year: %d %s", rec.Code, rec.Body)
	}
}

// Ids of another org are 404 under this org's path, whatever the route.
func TestOrgIsolation(t *testing.T) {
	f := newFixture(t)
	a, b := f.world.A.Org.ID, f.world.B.Org.ID
	yb := f.createYear(t, b, "B year", "2025-09-01", "2026-08-31")
	sb := f.createSemester(t, b, yb, "B S1", "2025-09-15", "2026-01-31")
	f.createYear(t, a, "A year", "2025-09-01", "2026-08-31") // same dates, other org: fine

	viaA := yearsPath(a) + "/" + yb.ID.String()
	for _, req := range [][3]string{
		{"PUT", viaA, period("Hijack", "2025-09-01", "2026-08-31")},
		{"DELETE", viaA, ""},
		{"POST", viaA + "/semesters", period("Hijack", "2025-10-01", "2025-11-01")},
		{"PUT", viaA + "/semesters/" + sb.ID.String(), period("Hijack", "2025-10-01", "2025-11-01")},
		{"DELETE", viaA + "/semesters/" + sb.ID.String(), ""},
		{"GET", yearsPath(uuid.New()), ""},
		{"GET", "/app/admin/orgs/not-a-uuid/years", ""},
	} {
		if rec := f.admin(req[0], req[1], req[2]); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: %d %s, want 404", req[0], req[1], rec.Code, rec.Body)
		}
	}
	years := decode[struct{ Years []academic.Year }](t, f.admin("GET", yearsPath(a), "")).Years
	if len(years) != 1 || years[0].Label != "A year" {
		t.Errorf("A's years: %+v", years)
	}
	if got := decode[struct{ Years []academic.Year }](t, f.admin("GET", yearsPath(b), "")).Years; len(got) != 1 || got[0].Semesters[0].Label != "B S1" {
		t.Errorf("B's data changed: %+v", got)
	}
}

// The task's acceptance check: a professor can read (their own org) but not write.
func TestProfessorReadsButCannotWrite(t *testing.T) {
	f := newFixture(t)
	a, b := f.world.A.Org.ID, f.world.B.Org.ID
	ya := f.createYear(t, a, "A year", "2025-09-01", "2026-08-31")
	f.createSemester(t, a, ya, "S1", "2025-09-15", "2026-01-31")
	f.createYear(t, b, "B year", "2025-09-01", "2026-08-31")

	rec := f.as(f.world.ProfA, "GET", "/app/years", "")
	years := decode[struct{ Years []academic.Year }](t, rec).Years
	if rec.Code != http.StatusOK || len(years) != 1 || years[0].Label != "A year" || len(years[0].Semesters) != 1 {
		t.Errorf("professor A reads: %d %s", rec.Code, rec.Body)
	}

	for _, c := range []*http.Cookie{f.world.ProfA, f.world.StudentAC, f.world.ImpersonatingA} {
		for _, req := range [][3]string{
			{"GET", yearsPath(a), ""},
			{"POST", yearsPath(a), period("X", "2027-09-01", "2028-08-31")},
			{"PUT", yearsPath(a) + "/" + ya.ID.String(), period("X", "2025-09-01", "2026-08-31")},
			{"DELETE", yearsPath(a) + "/" + ya.ID.String(), ""},
		} {
			if rec := f.as(c, req[0], req[1], req[2]); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s: %d, want 403", req[0], req[1], rec.Code)
			}
		}
	}
	for _, c := range []*http.Cookie{f.world.AdminC, f.world.StudentAC} {
		if rec := f.as(c, "GET", "/app/years", ""); rec.Code != http.StatusForbidden {
			t.Errorf("GET /app/years as non-professor: %d, want 403", rec.Code)
		}
	}
	if got := decode[struct{ Years []academic.Year }](t, f.admin("GET", yearsPath(a), "")).Years; len(got) != 1 || got[0].Label != "A year" {
		t.Errorf("A's years changed by a denied request: %+v", got)
	}
}

// A semester that classes use cannot be deleted (M1-T02): 409, not a 500.
func TestSemesterWithClasses(t *testing.T) {
	f := newFixture(t)
	org := f.world.A.Org.ID
	y := f.createYear(t, org, "2025-2026", "2025-09-01", "2026-08-31")
	s := f.createSemester(t, org, y, "S1", "2025-09-01", "2026-01-31")
	ctx := context.Background()
	course := db.NewID()
	if _, err := f.owner.Exec(ctx, `INSERT INTO courses (id, owner_id, title, language) VALUES ($1, $2, 'Algo', 'fr')`, course, f.world.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code)
		VALUES ($1, $2, $3, $4, $5, 'L3', 'ABCDEFGH')`, db.NewID(), org, course, s.ID, f.world.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	rec := f.admin("DELETE", yearsPath(org)+"/"+y.ID.String()+"/semesters/"+s.ID.String(), "")
	if rec.Code != http.StatusConflict || errCode(rec) != "semester_has_classes" {
		t.Errorf("delete a used semester: %d %s", rec.Code, rec.Body)
	}
}
