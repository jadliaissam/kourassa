package courses_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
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
	courses.New(api).Routes(reg)
	return fixture{h: mux, owner: owner, world: authztest.NewWorld(t, svc, owner)}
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
	Course courses.View `json:"course"`
}

type page struct {
	Courses []courses.View `json:"courses"`
	Next    string         `json:"next"`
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

func TestCourseJourney(t *testing.T) {
	f := newFixture(t)
	a := f.world.ProfA
	for _, c := range []struct{ body, code string }{
		{`{"title":"  ","language":"fr"}`, "invalid_title"},
		{`{"title":"Algo","language":"de"}`, "invalid_language"},
		{`{"title":"Algo\u202e","language":"fr"}`, "invalid_title"},
		{fmt.Sprintf(`{"title":"Algo","language":"fr","description":%q}`, strings.Repeat("a", 5001)), "invalid_description"},
	} {
		if rec := f.do("POST", "/app/courses", c.body, a); rec.Code != http.StatusBadRequest || errCode(rec) != c.code {
			t.Errorf("%s: %d %s", c.code, rec.Code, rec.Body)
		}
	}
	rec := f.do("POST", "/app/courses", `{"title":" Algorithmique ","description":"Tri\r\net\rgraphes","language":"fr"}`, a)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	c := decode[one](t, rec).Course
	if c.Title != "Algorithmique" || c.Description != "Tri\net\ngraphes" || c.Language != "fr" {
		t.Errorf("created: %+v", c)
	}
	if got := decode[one](t, f.do("GET", "/app/courses/"+c.ID.String(), "", a)).Course; got.ID != c.ID {
		t.Errorf("get: %+v", got)
	}

	// Unchanged: no write, no audit row.
	f.do("PUT", "/app/courses/"+c.ID.String(), `{"title":"Algorithmique","description":"Tri\net\ngraphes","language":"fr"}`, a)
	rec = f.do("PUT", "/app/courses/"+c.ID.String(), `{"title":"Algorithmique 2","description":"Tri\net\ngraphes","language":"ar"}`, a)
	if rec.Code != http.StatusOK || decode[one](t, rec).Course.Language != "ar" {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	if got := f.audits(t, "course.created"); len(got) != 1 {
		t.Errorf("course.created rows: %v", got)
	}
	if got := f.audits(t, "course.updated"); len(got) != 1 || got[0] != `{"fields": ["title", "language"]}` {
		t.Errorf("course.updated rows: %v", got)
	}
}

func TestListPages(t *testing.T) {
	f := newFixture(t)
	for i := range 3 {
		if rec := f.do("POST", "/app/courses", fmt.Sprintf(`{"title":"C%d","language":"fr"}`, i), f.world.ProfA); rec.Code != http.StatusCreated {
			t.Fatal(rec.Body)
		}
	}
	first := decode[page](t, f.do("GET", "/app/courses?limit=2", "", f.world.ProfA))
	if len(first.Courses) != 2 || first.Next == "" || first.Courses[0].Title != "C2" {
		t.Fatalf("first page: %+v", first)
	}
	second := decode[page](t, f.do("GET", "/app/courses?limit=2&cursor="+first.Next, "", f.world.ProfA))
	if len(second.Courses) != 1 || second.Next != "" || second.Courses[0].Title != "C0" {
		t.Errorf("second page: %+v", second)
	}
	for _, q := range []string{"limit=0", "limit=51", "cursor=@@"} {
		if rec := f.do("GET", "/app/courses?"+q, "", f.world.ProfA); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", q, rec.Code)
		}
	}
}

// Courses are their owner's: another professor gets 404, the admin and a
// student 403; the admin impersonating the owner reads but cannot write.
func TestAccess(t *testing.T) {
	f := newFixture(t)
	w := f.world
	c := decode[one](t, f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course
	path := "/app/courses/" + c.ID.String()
	body := `{"title":"x","language":"fr"}`

	if rec := f.do("GET", path, "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("other professor get: %d", rec.Code)
	}
	if rec := f.do("PUT", path, body, w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("other professor put: %d", rec.Code)
	}
	if got := decode[page](t, f.do("GET", "/app/courses", "", w.ProfB)).Courses; len(got) != 0 {
		t.Errorf("other professor lists %+v", got)
	}
	if rec := f.do("GET", "/app/courses/not-a-uuid", "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("bad id: %d", rec.Code)
	}
	for name, ck := range map[string]*http.Cookie{"admin": w.AdminC, "student": w.StudentAC} {
		for _, m := range []string{"GET /app/courses", "GET " + path} {
			method, p, _ := cut(m)
			if rec := f.do(method, p, "", ck); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s: %d", name, m, rec.Code)
			}
		}
	}

	w.EnsureImpersonation(t)
	if got := decode[page](t, f.do("GET", "/app/courses", "", w.ImpersonatingA)).Courses; len(got) != 1 {
		t.Errorf("impersonation list: %+v", got)
	}
	if rec := f.do("GET", path, "", w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("impersonation get: %d", rec.Code)
	}
	for _, m := range []string{"POST /app/courses", "PUT " + path} {
		method, p, _ := cut(m)
		if rec := f.do(method, p, body, w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
			t.Errorf("impersonation %s: %d %s", m, rec.Code, rec.Body)
		}
	}
}

func cut(m string) (string, string, bool) { return strings.Cut(m, " ") }

// TestSyllabus (M2-T01): the professor saves the syllabus (CRLF as LF,
// trailing blanks trimmed), audited once with its length only; limits and
// control characters refused; one course's answer carries it, the list does
// not; another professor, a student and an impersonation cannot write it.
func TestSyllabus(t *testing.T) {
	f := newFixture(t)
	w := f.world
	rec := f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)
	id := decode[one](t, rec).Course.ID
	path := "/app/courses/" + id.String() + "/syllabus"
	md := "# Programme\r\n\r\n| Semaine | Thème |\r\n|---|---|\r\n| 1 | Tri |\r\n\r\nالأسبوع الأول: الترتيب\r\n\r\n"
	rec = f.do("PUT", path, fmt.Sprintf(`{"syllabus_md":%q}`, md), w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	want := "# Programme\n\n| Semaine | Thème |\n|---|---|\n| 1 | Tri |\n\nالأسبوع الأول: الترتيب"
	if got := decode[one](t, rec).Course.SyllabusMD; got == nil || *got != want {
		t.Fatalf("saved: %v", got)
	}
	f.do("PUT", path, fmt.Sprintf(`{"syllabus_md":%q}`, want), w.ProfA) // unchanged: no audit
	if got := f.audits(t, "course.syllabus_updated"); len(got) != 1 || !strings.Contains(got[0], `"length": `) || strings.Contains(got[0], "Programme") {
		t.Errorf("audit: %v", got)
	}
	if got := decode[one](t, f.do("GET", "/app/courses/"+id.String(), "", w.ProfA)).Course.SyllabusMD; got == nil || *got != want {
		t.Errorf("get: %v", got)
	}
	if strings.Contains(f.do("GET", "/app/courses", "", w.ProfA).Body.String(), "syllabus_md") {
		t.Error("the list carries the syllabus")
	}
	for name, body := range map[string]string{
		"too long":  fmt.Sprintf(`{"syllabus_md":%q}`, strings.Repeat("é", 50001)),
		"a control": `{"syllabus_md":"a\u0007b"}`,
	} {
		if rec := f.do("PUT", path, body, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_syllabus" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	for name, c := range map[string]*http.Cookie{"another professor": w.ProfB, "a student": w.StudentAC, "an impersonation": w.ImpersonatingA} {
		if rec := f.do("PUT", path, `{"syllabus_md":"x"}`, c); rec.Code != http.StatusNotFound && rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
}
