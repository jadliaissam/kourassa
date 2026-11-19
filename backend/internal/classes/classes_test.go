package classes_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/academic"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

type fixture struct {
	h          http.Handler
	owner      *pgxpool.Pool
	api        *pgxpool.Pool
	world      *authztest.World
	semA, semB uuid.UUID // a semester of org A, of org B
	authn      *auth.Service
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	return newFixtureWith(t, owner, api, auth.New(config.Default(), api))
}

func newFixtureWith(t *testing.T, owner, api *pgxpool.Pool, svc *auth.Service) fixture {
	t.Helper()
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	reg.Handle("POST /app/me/active-org", authz.Professor, svc.HandleSwitchOrg)
	classes.New(api).WithAI(true).Routes(reg)
	courses.New(api).Routes(reg)
	academic.New(api).Routes(reg)
	w := authztest.NewWorld(t, svc, owner)
	return fixture{h: mux, owner: owner, api: api, world: w, semA: semester(t, owner, w.A.Org.ID), semB: semester(t, owner, w.B.Org.ID), authn: svc}
}

func semester(t *testing.T, owner *pgxpool.Pool, org uuid.UUID) uuid.UUID {
	t.Helper()
	q := dbq.New(owner)
	start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
	y, err := q.CreateAcademicYear(context.Background(), dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: org, Label: "2025-2026", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
	if err != nil {
		t.Fatal(err)
	}
	s, err := q.CreateSemester(context.Background(), dbq.CreateSemesterParams{ID: db.NewID(), OrgID: org, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
	if err != nil {
		t.Fatal(err)
	}
	return s.ID
}

func (f fixture) do(method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, body, c)
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return v
}

func errCode(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

type one struct {
	Class classes.View `json:"class"`
}

type page struct {
	Classes []classes.View `json:"classes"`
	Next    string         `json:"next"`
}

func (f fixture) course(t *testing.T, c *http.Cookie, title string) uuid.UUID {
	t.Helper()
	rec := f.do("POST", "/app/courses", fmt.Sprintf(`{"title":%q,"language":"fr"}`, title), c)
	if rec.Code != http.StatusCreated {
		t.Fatalf("course: %d %s", rec.Code, rec.Body)
	}
	return decode[struct{ Course courses.View }](t, rec).Course.ID
}

func body(title string, course, sem uuid.UUID, extra string) string {
	return fmt.Sprintf(`{"title":%q,"course_id":%q,"semester_id":%q%s}`, title, course, sem, extra)
}

func (f fixture) create(t *testing.T, c *http.Cookie, b string) classes.View {
	t.Helper()
	rec := f.do("POST", "/app/classes", b, c)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	return decode[one](t, rec).Class
}

func (f fixture) audits(t *testing.T, action string) []string {
	t.Helper()
	rows, err := f.owner.Query(context.Background(), `SELECT meta::text FROM audit_log WHERE action = $1 ORDER BY at`, action)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

func TestClassJourney(t *testing.T) {
	f := newFixture(t)
	a := f.world.ProfA
	algo := f.course(t, a, "Algo")
	otherCourse := f.course(t, f.world.ProfB, "B's course")

	for _, c := range []struct{ body, code string }{
		{body(" ", algo, f.semA, ""), "invalid_title"},
		{body("L3", otherCourse, f.semA, ""), "invalid_course"},
		{body("L3", algo, f.semB, ""), "invalid_semester"},
		{body("L3", algo, f.semA, `,"qr_step_seconds":5`), "invalid_qr_step_seconds"},
		{body("L3", algo, f.semA, `,"default_session_minutes":600`), "invalid_session_minutes"},
		{body("L3", algo, f.semA, `,"default_late_after_minutes":-1`), "invalid_late_after_minutes"},
		{body("L3", algo, f.semA, `,"grade_release":"never"`), "invalid_grade_release"},
	} {
		if rec := f.do("POST", "/app/classes", c.body, a); rec.Code != http.StatusBadRequest || errCode(rec) != c.code {
			t.Errorf("%s: %d %s", c.code, rec.Code, rec.Body)
		}
	}

	// Defaults from ROADMAP 2.6 for what the body leaves out.
	c := f.create(t, a, body(" L3 Info ", algo, f.semA, ""))
	if c.Title != "L3 Info" || c.CourseTitle != "Algo" || c.SemesterLabel != "S1" || !c.JoinEnabled || c.JoinAutoApprove ||
		!c.ProjectorShowNames || c.DefaultSessionMinutes != 120 || c.DefaultLateAfterMinutes != 10 || c.QrStepSeconds != 20 || c.GradeRelease != "manual" {
		t.Errorf("created: %+v", c)
	}
	if len(c.JoinCode) != 8 || strings.Trim(c.JoinCode, classes.JoinCodeAlphabet) != "" {
		t.Errorf("join code %q", c.JoinCode)
	}
	if got := decode[one](t, f.do("GET", "/app/classes/"+c.ID.String(), "", a)).Class; got.ID != c.ID || got.CourseTitle != "Algo" {
		t.Errorf("get: %+v", got)
	}

	// Unchanged: nothing written. Then a partial body keeps the other settings.
	path := "/app/classes/" + c.ID.String()
	f.do("PUT", path, body("L3 Info", algo, f.semA, ""), a)
	rec := f.do("PUT", path, `{"title":"L3 Informatique","join_auto_approve":true,"qr_step_seconds":30}`, a)
	if rec.Code != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	u := decode[one](t, rec).Class
	if u.Title != "L3 Informatique" || !u.JoinAutoApprove || u.QrStepSeconds != 30 || u.CourseID != algo || u.DefaultSessionMinutes != 120 {
		t.Errorf("updated: %+v", u)
	}
	if got := f.audits(t, "class.updated"); len(got) != 1 || got[0] != `{"fields": ["title", "join_auto_approve", "qr_step_seconds"]}` {
		t.Errorf("class.updated: %v", got)
	}

	// A new join code replaces the old one.
	rec = f.do("POST", path+"/join-code", "", a)
	if rec.Code != http.StatusOK || decode[one](t, rec).Class.JoinCode == c.JoinCode {
		t.Errorf("regenerate: %d %s", rec.Code, rec.Body)
	}
	if got := f.audits(t, "class.join_code_regenerated"); len(got) != 1 {
		t.Errorf("join code audit: %v", got)
	}
	if got := f.audits(t, "class.created"); len(got) != 1 {
		t.Errorf("class.created: %v", got)
	}

	// Archive (M1-T22): read-only for writes, purged a year later, audited.
	rec = f.do("POST", path+"/archive", "", a)
	if rec.Code != http.StatusOK {
		t.Fatalf("archive: %d %s", rec.Code, rec.Body)
	}
	ar := decode[one](t, rec).Class
	if ar.ArchivedAt == nil || ar.PurgeAt == nil || !ar.PurgeAt.Equal(ar.ArchivedAt.AddDate(1, 0, 0)) {
		t.Errorf("archived: %v %v", ar.ArchivedAt, ar.PurgeAt)
	}
	// Again: nothing changes, nothing audited.
	if again := decode[one](t, f.do("POST", path+"/archive", "", a)).Class; !again.ArchivedAt.Equal(*ar.ArchivedAt) {
		t.Errorf("archived again: %v", again.ArchivedAt)
	}
	if got := f.audits(t, "class.archived"); len(got) != 1 {
		t.Errorf("class.archived: %v", got)
	}
	for _, m := range []string{"PUT", "POST"} {
		p := path
		if m == "POST" {
			p += "/join-code"
		}
		if rec := f.do(m, p, `{"title":"x"}`, a); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
			t.Errorf("%s on an archived class: %d %s", m, rec.Code, rec.Body)
		}
	}
	// Not while the org is archived; then unarchive restores writes.
	ctx := context.Background()
	if _, err := f.owner.Exec(ctx, `UPDATE orgs SET archived_at = now() WHERE id = $1`, f.world.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("POST", path+"/unarchive", "", a); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("unarchive in an archived org: %d %s", rec.Code, rec.Body)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE orgs SET archived_at = NULL WHERE id = $1`, f.world.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	rec = f.do("POST", path+"/unarchive", "", a)
	if rec.Code != http.StatusOK {
		t.Fatalf("unarchive: %d %s", rec.Code, rec.Body)
	}
	if un := decode[one](t, rec).Class; un.ArchivedAt != nil || un.PurgeAt != nil {
		t.Errorf("unarchived: %+v", un)
	}
	if got := f.audits(t, "class.unarchived"); len(got) != 1 {
		t.Errorf("class.unarchived: %v", got)
	}
	if rec := f.do("PUT", path, `{"title":"L3 again"}`, a); rec.Code != http.StatusOK {
		t.Errorf("write after unarchive: %d %s", rec.Code, rec.Body)
	}
}

func TestListPages(t *testing.T) {
	f := newFixture(t)
	algo := f.course(t, f.world.ProfA, "Algo")
	for i := range 3 {
		f.create(t, f.world.ProfA, body(fmt.Sprintf("C%d", i), algo, f.semA, ""))
	}
	first := decode[page](t, f.do("GET", "/app/classes?limit=2", "", f.world.ProfA))
	if len(first.Classes) != 2 || first.Next == "" || first.Classes[0].Title != "C2" || first.Classes[0].SemesterLabel != "S1" {
		t.Fatalf("first page: %+v", first)
	}
	second := decode[page](t, f.do("GET", "/app/classes?limit=2&cursor="+first.Next, "", f.world.ProfA))
	if len(second.Classes) != 1 || second.Next != "" || second.Classes[0].Title != "C0" {
		t.Errorf("second page: %+v", second)
	}
}

// IDOR and tenancy: a class is its owner's, in its org, and visible only
// while that org is active.
func TestAccess(t *testing.T) {
	f := newFixture(t)
	w := f.world
	c := f.create(t, w.ProfA, body("L3", f.course(t, w.ProfA, "Algo"), f.semA, ""))
	path := "/app/classes/" + c.ID.String()

	// Another org's professor.
	for _, m := range []string{"GET", "PUT"} {
		if rec := f.do(m, path, `{"title":"x"}`, w.ProfB); rec.Code != http.StatusNotFound {
			t.Errorf("other org %s: %d", m, rec.Code)
		}
	}
	if rec := f.do("POST", path+"/join-code", "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("other org join code: %d", rec.Code)
	}
	for _, op := range []string{"/archive", "/unarchive"} {
		if rec := f.do("POST", path+op, "", w.ProfB); rec.Code != http.StatusNotFound {
			t.Errorf("other org %s: %d", op, rec.Code)
		}
	}
	// Another professor of the same org.
	ctx := context.Background()
	if _, err := f.owner.Exec(ctx, `INSERT INTO org_memberships (org_id, professor_id, status) VALUES ($1, $2, 'active')`, w.A.Org.ID, w.B.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("POST", "/app/me/active-org", fmt.Sprintf(`{"org_id":%q}`, w.A.Org.ID), w.ProfB); rec.Code != http.StatusOK {
		t.Fatalf("B switches to A: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", path, "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("same-org professor get: %d", rec.Code)
	}
	if got := decode[page](t, f.do("GET", "/app/classes", "", w.ProfB)).Classes; len(got) != 0 {
		t.Errorf("same-org professor lists %+v", got)
	}
	// The owner in another active org: not visible there.
	if _, err := f.owner.Exec(ctx, `INSERT INTO org_memberships (org_id, professor_id, status) VALUES ($1, $2, 'active')`, w.B.Org.ID, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("POST", "/app/me/active-org", fmt.Sprintf(`{"org_id":%q}`, w.B.Org.ID), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("A switches to B: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", path, "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("owner in another org: %d", rec.Code)
	}
	if got := decode[page](t, f.do("GET", "/app/classes", "", w.ProfA)).Classes; len(got) != 0 {
		t.Errorf("owner lists in another org: %+v", got)
	}
	f.do("POST", "/app/me/active-org", fmt.Sprintf(`{"org_id":%q}`, w.A.Org.ID), w.ProfA)

	for name, ck := range map[string]*http.Cookie{"admin": w.AdminC, "student": w.StudentAC} {
		if rec := f.do("GET", "/app/classes", "", ck); rec.Code != http.StatusForbidden {
			t.Errorf("%s list: %d", name, rec.Code)
		}
	}
	w.EnsureImpersonation(t)
	if rec := f.do("GET", path, "", w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("impersonation get: %d %s", rec.Code, rec.Body)
	}
	for _, m := range []struct{ method, path string }{{"POST", "/app/classes"}, {"PUT", path}, {"POST", path + "/join-code"}} {
		if rec := f.do(m.method, m.path, `{"title":"x"}`, w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
			t.Errorf("impersonation %s %s: %d %s", m.method, m.path, rec.Code, rec.Body)
		}
	}
}

func TestReadOnlyPredicate(t *testing.T) {
	now := time.Now()
	active := dbq.Org{}
	for _, c := range []struct {
		class  dbq.Class
		org    dbq.Org
		status string
		want   string
	}{
		{dbq.Class{}, active, "active", ""},
		{dbq.Class{ArchivedAt: &now}, active, "active", "class_archived"},
		{dbq.Class{}, dbq.Org{ArchivedAt: &now}, "active", "org_archived"},
		{dbq.Class{}, active, "disabled", "owner_inactive"},
		{dbq.Class{}, active, "pending_deletion", "owner_inactive"},
		{dbq.Class{ArchivedAt: &now}, dbq.Org{ArchivedAt: &now}, "disabled", "class_archived"},
	} {
		if got := classes.ReadOnlyReason(c.class, c.org, c.status); got != c.want || classes.ReadOnly(c.class, c.org, c.status) != (c.want != "") {
			t.Errorf("%+v %+v %s: %q, want %q", c.class.ArchivedAt, c.org.ArchivedAt, c.status, got, c.want)
		}
	}
}

func TestJoinCodes(t *testing.T) {
	seen := map[string]bool{}
	for range 2000 {
		c, err := classes.NewJoinCode()
		if err != nil {
			t.Fatal(err)
		}
		if len(c) != 8 || strings.Trim(c, classes.JoinCodeAlphabet) != "" || strings.ContainsAny(c, "01IO") {
			t.Fatalf("code %q", c)
		}
		seen[c] = true
	}
	if len(seen) < 1990 {
		t.Errorf("only %d distinct codes in 2000", len(seen))
	}
}
