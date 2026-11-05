package courses_test

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jadliaissam/kourassa/backend/internal/db"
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
	api   *pgxpool.Pool
	world *authztest.World
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	courses.New(api).Routes(reg)
	return fixture{h: mux, owner: owner, api: api, world: authztest.NewWorld(t, svc, owner)}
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

type outlineResp struct {
	Sections []courses.Section `json:"sections"`
}

// TestSections (M2-T02 acceptance): sections and one level of chapters,
// created last, renamed, reordered (exactly the siblings), deleted (the
// chapters with it, the gap closed); a chapter under a chapter is refused by
// the API and by the database; owner RLS keeps them from anyone else.
func TestSections(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	newCourse := func(c *http.Cookie, title string) string {
		return decode[one](t, f.do("POST", "/app/courses", fmt.Sprintf(`{"title":%q,"language":"fr"}`, title), c)).Course.ID.String()
	}
	course := newCourse(w.ProfA, "Algo")
	path := "/app/courses/" + course + "/sections"
	create := func(title string, parent *uuid.UUID) (int, courses.Section, string) {
		body := fmt.Sprintf(`{"title":%q}`, title)
		if parent != nil {
			body = fmt.Sprintf(`{"title":%q,"parent_id":%q}`, title, *parent)
		}
		rec := f.do("POST", path, body, w.ProfA)
		if rec.Code != http.StatusCreated {
			return rec.Code, courses.Section{}, errCode(rec)
		}
		return rec.Code, decode[struct{ Section courses.Section }](t, rec).Section, ""
	}
	_, a, _ := create(" Introduction ", nil)
	_, b, _ := create("Tris", nil)
	_, c, _ := create("Graphes", nil)
	_, a1, _ := create("Histoire", &a.ID)
	_, a2, _ := create("Notation", &a.ID)
	if a.Title != "Introduction" || a.Position != 0 || c.Position != 2 || a2.Position != 1 || a2.ParentID == nil || *a2.ParentID != a.ID {
		t.Fatalf("created: %+v %+v %+v", a, c, a2)
	}
	// One nesting level: a chapter's chapter, another course's section, an unknown one.
	other := newCourse(w.ProfA, "Réseaux")
	otherSec := decode[struct{ Section courses.Section }](t, f.do("POST", "/app/courses/"+other+"/sections", `{"title":"X"}`, w.ProfA)).Section
	for name, parent := range map[string]uuid.UUID{"a chapter": a1.ID, "another course's": otherSec.ID, "unknown": uuid.New()} {
		if code, _, e := create("Trop profond", &parent); code != http.StatusBadRequest || e != "invalid_parent" {
			t.Errorf("parent %s: %d %s", name, code, e)
		}
	}
	// The database refuses it too, whatever the code does.
	if _, err := f.owner.Exec(ctx, `INSERT INTO course_sections (id, course_id, owner_id, parent_id, title, position) VALUES ($1, $2, $3, $4, 'x', 9)`,
		uuid.New(), course, w.A.Professor.ID, a1.ID); err == nil {
		t.Error("the database took a chapter under a chapter")
	}
	if _, err := f.owner.Exec(ctx, `INSERT INTO course_sections (id, course_id, owner_id, title, position) VALUES ($1, $2, $3, 'x', 9)`,
		uuid.New(), course, w.B.Professor.ID); err == nil {
		t.Error("the database took a section owned by someone else in this course")
	}
	for name, body := range map[string]string{"empty": `{"title":"  "}`, "bidi": `{"title":"a\u202eb"}`} {
		if rec := f.do("POST", path, body, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_title" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}

	// Rename; reorder the sections, then a section's chapters.
	if rec := f.do("PUT", path+"/"+b.ID.String(), `{"title":"Algorithmes de tri"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body)
	}
	order := func(parent *uuid.UUID, ids ...uuid.UUID) *httptest.ResponseRecorder {
		p := "null"
		if parent != nil {
			p = fmt.Sprintf("%q", *parent)
		}
		js := make([]string, len(ids))
		for i, id := range ids {
			js[i] = fmt.Sprintf("%q", id)
		}
		return f.do("PUT", path+"/order", fmt.Sprintf(`{"parent_id":%s,"ids":[%s]}`, p, strings.Join(js, ",")), w.ProfA)
	}
	for name, ids := range map[string][]uuid.UUID{"missing": {c.ID, a.ID}, "extra": {c.ID, a.ID, b.ID, a1.ID}, "twice": {c.ID, a.ID, a.ID}} {
		if rec := order(nil, ids...); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_order" {
			t.Errorf("order %s: %d %s", name, rec.Code, rec.Body)
		}
	}
	rec := order(nil, c.ID, a.ID, b.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("order: %d %s", rec.Code, rec.Body)
	}
	if rec := order(&a.ID, a2.ID, a1.ID); rec.Code != http.StatusOK {
		t.Fatalf("order chapters: %d %s", rec.Code, rec.Body)
	}
	got := decode[outlineResp](t, f.do("GET", path, "", w.ProfA)).Sections
	names := func(xs []courses.Section) string {
		out := []string{}
		for _, x := range xs {
			out = append(out, fmt.Sprintf("%s@%d", x.Title, x.Position))
		}
		return strings.Join(out, ",")
	}
	if names(got) != "Graphes@0,Introduction@1,Algorithmes de tri@2" || names(got[1].Chapters) != "Notation@0,Histoire@1" || len(got[0].Chapters) != 0 {
		t.Errorf("outline: %s / %s", names(got), names(got[1].Chapters))
	}

	// Delete Introduction: its chapters go, the next section moves up.
	if rec := f.do("DELETE", path+"/"+a.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	got = decode[outlineResp](t, f.do("GET", path, "", w.ProfA)).Sections
	var n int
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM course_sections WHERE course_id = $1`, course).Scan(&n)
	if names(got) != "Graphes@0,Algorithmes de tri@1" || n != 2 {
		t.Errorf("after the delete: %s (%d rows)", names(got), n)
	}
	for _, action := range []string{"course.section_created", "course.section_renamed", "course.sections_reordered", "course.section_deleted"} {
		if len(f.audits(t, action)) == 0 {
			t.Errorf("no %s audit", action)
		}
	}

	// Access: another professor and the admin get nothing; a student and an
	// impersonation cannot write.
	for name, req := range map[string]struct {
		c      *http.Cookie
		method string
		code   int
	}{
		"another professor reads":  {w.ProfB, "GET", http.StatusNotFound},
		"another professor writes": {w.ProfB, "POST", http.StatusNotFound},
		"a student":                {w.StudentAC, "GET", http.StatusForbidden},
		"the admin":                {w.AdminC, "GET", http.StatusForbidden},
		"an impersonation writes":  {w.ImpersonatingA, "POST", http.StatusForbidden},
	} {
		if rec := f.do(req.method, path, `{"title":"x"}`, req.c); rec.Code != req.code {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	// Owner RLS itself: B's and the admin's scopes see none of A's rows.
	for name, scope := range map[string]db.Scope{
		"professor B": {AccountID: w.B.Professor.ID, Role: db.RoleProfessor},
		"the admin":   {AccountID: w.Admin.ID, Role: db.RolePlatformAdmin},
	} {
		var seen int
		if err := db.InTx(ctx, f.api, scope, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM course_sections`).Scan(&seen)
		}); err != nil || seen != 0 {
			t.Errorf("%s sees %d sections (%v)", name, seen, err)
		}
	}
}
