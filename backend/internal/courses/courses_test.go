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
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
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
	if names(got) != "Graphes@0,Introduction@1,Algorithmes de tri@2" || names(*got[1].Chapters) != "Notation@0,Histoire@1" || len(*got[0].Chapters) != 0 {
		t.Errorf("outline: %s / %s", names(got), names(*got[1].Chapters))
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

type itemResp struct {
	Item courses.Item `json:"item"`
}

// TestItems (M2-T03): pages and links in a section or chapter: created last,
// read (a page with its body; the list without), updated (kind fixed),
// reordered, deleted; URLs are http(s) only; deleting a section deletes its
// items; owner RLS and access as for sections.
func TestItems(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	course := decode[one](t, f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course.ID.String()
	sec := decode[struct{ Section courses.Section }](t, f.do("POST", "/app/courses/"+course+"/sections", `{"title":"Tris"}`, w.ProfA)).Section
	base := "/app/courses/" + course
	items := base + "/sections/" + sec.ID.String() + "/items"
	create := func(body string) (int, courses.Item, string) {
		rec := f.do("POST", items, body, w.ProfA)
		if rec.Code != http.StatusCreated {
			return rec.Code, courses.Item{}, errCode(rec)
		}
		return rec.Code, decode[itemResp](t, rec).Item, ""
	}
	_, page, _ := create(`{"kind":"page","title":"Tri fusion","body_md":"# Tri fusion\r\n\r\nDiviser pour régner.\r\n"}`)
	_, link, _ := create(`{"kind":"link","title":"Visualgo","url":" https://visualgo.net/fr/sorting "}`)
	if page.Position != 0 || link.Position != 1 || page.BodyMD == nil || *page.BodyMD != "# Tri fusion\n\nDiviser pour régner." || *link.URL != "https://visualgo.net/fr/sorting" || link.BodyMD != nil {
		t.Fatalf("created: %+v %+v", page, link)
	}
	for name, tc := range map[string]struct{ body, code string }{
		"javascript url": {`{"kind":"link","title":"x","url":"javascript:alert(1)"}`, "invalid_url"},
		"no host":        {`{"kind":"link","title":"x","url":"https://"}`, "invalid_url"},
		"credentials":    {`{"kind":"link","title":"x","url":"https://u:p@evil.test"}`, "invalid_url"},
		"spaces":         {`{"kind":"link","title":"x","url":"https://a.test/b c"}`, "invalid_url"},
		"ftp":            {`{"kind":"link","title":"x","url":"ftp://a.test"}`, "invalid_url"},
		"kind":           {`{"kind":"audio","title":"x"}`, "invalid_kind"},
		"title":          {`{"kind":"page","title":" "}`, "invalid_title"},
		"long page":      {fmt.Sprintf(`{"kind":"page","title":"x","body_md":%q}`, strings.Repeat("é", 100001)), "invalid_body"},
	} {
		if code, _, e := create(tc.body); code != http.StatusBadRequest || e != tc.code {
			t.Errorf("%s: %d %s", name, code, e)
		}
	}
	// The list leaves the bodies out; one item has it.
	if body := f.do("GET", items, "", w.ProfA).Body.String(); strings.Contains(body, "Diviser") || !strings.Contains(body, "visualgo") {
		t.Errorf("list: %s", body)
	}
	if got := decode[itemResp](t, f.do("GET", base+"/items/"+page.ID.String(), "", w.ProfA)).Item; got.BodyMD == nil || !strings.Contains(*got.BodyMD, "Diviser") {
		t.Errorf("get: %+v", got)
	}
	// An upper-case scheme (a phone keyboard) is stored lower case.
	if code, l, e := create(`{"kind":"link","title":"Moodle","url":"HTTPS://moodle.test/c/1"}`); code != http.StatusCreated || *l.URL != "https://moodle.test/c/1" {
		t.Errorf("upper-case scheme: %d %s %+v", code, e, l)
	} else {
		f.do("DELETE", base+"/items/"+l.ID.String(), "", w.ProfA)
	}
	// A title-only update keeps the page's body.
	if got := decode[itemResp](t, f.do("PUT", base+"/items/"+page.ID.String(), `{"title":"Le tri fusion"}`, w.ProfA)).Item; got.BodyMD == nil || !strings.Contains(*got.BodyMD, "Diviser") {
		t.Errorf("title-only update: %+v", got)
	}
	// Update: the body; the kind stays.
	if rec := f.do("PUT", base+"/items/"+page.ID.String(), `{"title":"Tri fusion","body_md":"Nouveau"}`, w.ProfA); rec.Code != http.StatusOK || *decode[itemResp](t, rec).Item.BodyMD != "Nouveau" {
		t.Errorf("update: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", base+"/items/"+page.ID.String(), `{"kind":"link","title":"x","url":"https://a.test"}`, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_kind" {
		t.Errorf("kind change: %d %s", rec.Code, rec.Body)
	}
	// Reorder: exactly the items.
	if rec := f.do("PUT", items+"/order", fmt.Sprintf(`{"ids":[%q]}`, page.ID), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_order" {
		t.Errorf("partial order: %d", rec.Code)
	}
	rec := f.do("PUT", items+"/order", fmt.Sprintf(`{"ids":[%q,%q]}`, link.ID, page.ID), w.ProfA)
	if got := decode[struct{ Items []courses.Item }](t, rec).Items; rec.Code != http.StatusOK || len(got) != 2 || got[0].ID != link.ID || got[1].Position != 1 {
		t.Errorf("order: %d %+v", rec.Code, got)
	}
	// The outline counts them.
	if o := decode[outlineResp](t, f.do("GET", base+"/sections", "", w.ProfA)).Sections; len(o) != 1 || o[0].Items != 2 {
		t.Errorf("outline count: %+v", o)
	}
	// Delete one: the other moves up; delete the section: its items go.
	if rec := f.do("DELETE", base+"/items/"+link.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
	if got := decode[itemResp](t, f.do("GET", base+"/items/"+page.ID.String(), "", w.ProfA)).Item; got.Position != 0 {
		t.Errorf("gap: %+v", got)
	}
	f.do("DELETE", base+"/sections/"+sec.ID.String(), "", w.ProfA)
	var n int
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM course_items WHERE course_id = $1`, course).Scan(&n)
	if n != 0 {
		t.Errorf("items left after the section's delete: %d", n)
	}
	for _, action := range []string{"course.item_created", "course.item_updated", "course.items_reordered", "course.item_deleted"} {
		if len(f.audits(t, action)) == 0 {
			t.Errorf("no %s audit", action)
		}
	}
	// Access and owner RLS.
	sec2 := decode[struct{ Section courses.Section }](t, f.do("POST", base+"/sections", `{"title":"Graphes"}`, w.ProfA)).Section
	_, p2, _ := func() (int, courses.Item, string) {
		rec := f.do("POST", base+"/sections/"+sec2.ID.String()+"/items", `{"kind":"page","title":"BFS","body_md":"x"}`, w.ProfA)
		return rec.Code, decode[itemResp](t, rec).Item, ""
	}()
	for name, req := range map[string]struct {
		c            *http.Cookie
		method, path string
		code         int
	}{
		"another professor reads":  {w.ProfB, "GET", base + "/items/" + p2.ID.String(), http.StatusNotFound},
		"another professor writes": {w.ProfB, "POST", base + "/sections/" + sec2.ID.String() + "/items", http.StatusNotFound},
		"a student":                {w.StudentAC, "GET", base + "/items/" + p2.ID.String(), http.StatusForbidden},
		"an impersonation writes":  {w.ImpersonatingA, "PUT", base + "/items/" + p2.ID.String(), http.StatusForbidden},
	} {
		if rec := f.do(req.method, req.path, `{"kind":"page","title":"x"}`, req.c); rec.Code != req.code {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	var seen int
	if err := db.InTx(ctx, f.api, db.Scope{AccountID: w.B.Professor.ID, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM course_items`).Scan(&seen)
	}); err != nil || seen != 0 {
		t.Errorf("professor B sees %d items (%v)", seen, err)
	}
	// The database keeps a link's URL http(s), whatever the code does.
	if _, err := f.owner.Exec(ctx, `UPDATE course_items SET kind = 'link', body_md = '', url = 'javascript:alert(1)' WHERE id = $1`, p2.ID); err == nil {
		t.Error("the database took a javascript: link")
	}
}

// TestVideoItems (M2-T05): a video item stores the provider's embed URL
// (YouTube through youtube-nocookie.com); unknown hosts are refused by the
// API and by the database.
func TestVideoItems(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	course := decode[one](t, f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course.ID.String()
	sec := decode[struct{ Section courses.Section }](t, f.do("POST", "/app/courses/"+course+"/sections", `{"title":"Tris"}`, w.ProfA)).Section
	items := "/app/courses/" + course + "/sections/" + sec.ID.String() + "/items"
	rec := f.do("POST", items, `{"kind":"video","title":"Le tri rapide","url":"https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=5s"}`, w.ProfA)
	v := decode[itemResp](t, rec).Item
	if rec.Code != http.StatusCreated || v.Kind != "video" || v.URL == nil || *v.URL != "https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ" {
		t.Fatalf("video: %d %s", rec.Code, rec.Body)
	}
	for _, url := range []string{"https://evil.test/v/1", "https://www.youtube.com/watch?v=x", "javascript:alert(1)"} {
		if rec := f.do("POST", items, fmt.Sprintf(`{"kind":"video","title":"x","url":%q}`, url), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_video" {
			t.Errorf("%s: %d %s", url, rec.Code, rec.Body)
		}
	}
	// Updated with a Vimeo address: the embed URL changes, the kind stays.
	rec = f.do("PUT", "/app/courses/"+course+"/items/"+v.ID.String(), `{"title":"Le tri rapide","url":"https://vimeo.com/76979871"}`, w.ProfA)
	if got := decode[itemResp](t, rec).Item; rec.Code != http.StatusOK || *got.URL != "https://player.vimeo.com/video/76979871" {
		t.Errorf("update: %d %s", rec.Code, rec.Body)
	}
	// The database keeps a video on the embed hosts.
	if _, err := f.owner.Exec(ctx, `UPDATE course_items SET url = 'https://evil.test/embed/x' WHERE id = $1`, v.ID); err == nil {
		t.Error("the database took a video on another host")
	}
}

type questionResp struct {
	Question courses.Question `json:"question"`
}

type bankResp struct {
	Questions []courses.QuestionRow `json:"questions"`
	Tags      []string              `json:"tags"`
	Next      string                `json:"next"`
}

// TestQuestions (M3-T01): the bank's questions are created, listed (tag and
// kind filters, pages), read with their key, updated and deleted; a choice's
// ID is the server's and survives edits; owner RLS and access as for the
// rest of a course.
func TestQuestions(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	course := decode[one](t, f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course.ID.String()
	base := "/app/courses/" + course + "/questions"
	create := func(body string) (int, courses.Question, string) {
		rec := f.do("POST", base, body, w.ProfA)
		if rec.Code != http.StatusCreated {
			return rec.Code, courses.Question{}, errCode(rec)
		}
		return rec.Code, decode[questionResp](t, rec).Question, ""
	}
	_, single, _ := create(`{"kind":"single","prompt_md":"Complexité du **tri fusion** ?\r\n","choices":[{"text":"O(n)"},{"text":"O(n log n)","correct":true},{"text":"O(n²)"}],"tags":["Tris"," tris ","Chapitre 1"],"points":2}`)
	if single.Kind != "single" || single.PromptMD != "Complexité du **tri fusion** ?" || len(single.Choices) != 3 || !single.Choices[1].Correct || single.Choices[0].Correct ||
		single.Points != 2 || strings.Join(single.Tags, "|") != "Tris|Chapitre 1" || single.Value != nil {
		t.Fatalf("single: %+v", single)
	}
	for _, c := range single.Choices {
		if _, err := uuid.Parse(c.ID); err != nil {
			t.Fatalf("choice id %q: %v", c.ID, err)
		}
	}
	_, multi, _ := create(`{"kind":"multiple","prompt_md":"Lesquels sont stables ?","choices":[{"text":"Fusion","correct":true},{"text":"Rapide"},{"text":"Insertion","correct":true}],"partial_credit":true,"tags":["Tris"]}`)
	_, tf, _ := create(`{"kind":"true_false","prompt_md":"Un tas est un arbre binaire complet.","value":true,"tags":["Structures"]}`)
	if !multi.PartialCredit || multi.Points != 1 || tf.Value == nil || !*tf.Value || len(tf.Choices) != 0 {
		t.Fatalf("multiple, true/false: %+v %+v", multi, tf)
	}
	for name, tc := range map[string]struct{ body, code string }{
		"kind":             {`{"kind":"fill","prompt_md":"x"}`, "invalid_kind"},
		"no blank":         {`{"kind":"word_bag","prompt_md":"x"}`, "invalid_blanks"},
		"distractor":       {`{"kind":"word_bag","prompt_md":"[[a]]","distractors":["a"]}`, "invalid_distractors"},
		"no number":        {`{"kind":"numeric","prompt_md":"x"}`, "invalid_answer"},
		"tolerance":        {`{"kind":"numeric","prompt_md":"x","number":1,"tolerance":-1}`, "invalid_tolerance"},
		"no accepted":      {`{"kind":"short_text","prompt_md":"x","accepted":[" "]}`, "invalid_answer"},
		"no prompt":        {`{"kind":"true_false","prompt_md":" ","value":true}`, "invalid_prompt"},
		"long prompt":      {fmt.Sprintf(`{"kind":"true_false","prompt_md":%q,"value":true}`, strings.Repeat("é", 20001)), "invalid_prompt"},
		"no right choice":  {`{"kind":"single","prompt_md":"x","choices":[{"text":"a"},{"text":"b"}]}`, "invalid_answer"},
		"a client's id":    {`{"kind":"single","prompt_md":"x","choices":[{"id":"mine","text":"a","correct":true},{"text":"b"}]}`, "invalid_choices"},
		"same choices":     {`{"kind":"single","prompt_md":"x","choices":[{"text":"a","correct":true},{"text":"a"}]}`, "duplicate_choices"},
		"no value":         {`{"kind":"true_false","prompt_md":"x"}`, "invalid_answer"},
		"points":           {`{"kind":"true_false","prompt_md":"x","value":true,"points":0}`, "invalid_points"},
		"tags":             {`{"kind":"true_false","prompt_md":"x","value":true,"tags":["a,b"]}`, "invalid_tags"},
		"an unknown field": {`{"kind":"true_false","prompt_md":"x","value":true,"owner_id":"x"}`, "bad_request"},
	} {
		if code, _, e := create(tc.body); code != http.StatusBadRequest || e != tc.code {
			t.Errorf("%s: %d %s", name, code, e)
		}
	}

	// Numeric and short text (M3-T02): the key comes back to the professor;
	// accepted answers that compare equal are one.
	_, num, _ := create(`{"kind":"numeric","prompt_md":"Valeur de π à 0,01 près ?","number":3.14,"tolerance":0.01}`)
	_, short, _ := create(`{"kind":"short_text","prompt_md":"Capitale du Maroc ?","accepted":[" Rabat ","rabat","الرباط","الرِّباط"]}`)
	if num.Number == nil || *num.Number != 3.14 || num.Tolerance != 0.01 || strings.Join(short.Accepted, "|") != "Rabat|الرباط" || len(short.Choices) != 0 {
		t.Fatalf("numeric, short text: %+v %+v", num, short)
	}
	rec0 := f.do("PUT", base+"/"+num.ID.String(), `{"prompt_md":"Valeur de π ?","number":3.1416}`, w.ProfA)
	if got := decode[questionResp](t, rec0).Question; rec0.Code != http.StatusOK || *got.Number != 3.1416 || got.Tolerance != 0 {
		t.Errorf("numeric update: %d %s", rec0.Code, rec0.Body)
	}
	// Word bag (M3-T03): the professor reads the prompt as written; the
	// stored prompt and the stored bag do not tell the answers; the words
	// kept keep their IDs.
	_, bag, _ := create(`{"kind":"word_bag","prompt_md":"Le tri [[fusion]] est en O(n [[log]] n).","distractors":["bulles","tas"]}`)
	if bag.PromptMD != "Le tri [[fusion]] est en O(n [[log]] n)." || strings.Join(bag.Distractors, "|") != "bulles|tas" || len(bag.Choices) != 0 {
		t.Fatalf("word bag: %+v", bag)
	}
	var bagPrompt, bagData, bagKey string
	if err := f.owner.QueryRow(ctx, `SELECT prompt_md, data::text, answer_key::text FROM questions WHERE id = $1`, bag.ID).Scan(&bagPrompt, &bagData, &bagKey); err != nil {
		t.Fatal(err)
	}
	var bd struct {
		Blanks int
		Words  []struct{ ID, Text string }
	}
	if err := json.Unmarshal([]byte(bagData), &bd); err != nil {
		t.Fatal(err)
	}
	if bagPrompt != "Le tri [[1]] est en O(n [[2]] n)." || bd.Blanks != 2 || len(bd.Words) != 4 || bd.Words[0].Text != "bulles" || bd.Words[1].Text != "fusion" {
		t.Errorf("stored word bag: %q %s", bagPrompt, bagData)
	}
	// The bag's IDs are random: sorted, they do not give the right words first.
	for _, bw := range bd.Words {
		if id, err := uuid.Parse(bw.ID); err != nil || id.Version() != 4 {
			t.Errorf("word id %s: not a random UUID (%v)", bw.ID, err)
		}
	}
	if body := f.do("GET", base, "", w.ProfA).Body.String(); strings.Contains(body, "fusion]]") || !strings.Contains(body, "[[1]]") {
		t.Errorf("the list shows a word bag's answers: %s", body)
	}
	recBag := f.do("PUT", base+"/"+bag.ID.String(), `{"prompt_md":"En O(n [[log]] n) : le tri [[fusion]] et le tri [[rapide]].","distractors":["tas"]}`, w.ProfA)
	if got := decode[questionResp](t, recBag).Question; recBag.Code != http.StatusOK || got.PromptMD != "En O(n [[log]] n) : le tri [[fusion]] et le tri [[rapide]]." || strings.Join(got.Distractors, "|") != "tas" {
		t.Errorf("word bag update: %d %s", recBag.Code, recBag.Body)
	}
	var bagKey2 string
	_ = f.owner.QueryRow(ctx, `SELECT answer_key::text FROM questions WHERE id = $1`, bag.ID).Scan(&bagKey2)
	if !strings.Contains(bagKey2, bd.Words[1].ID) || !strings.Contains(bagKey, bd.Words[1].ID) || strings.Contains(bagKey2, bd.Words[0].ID) {
		t.Errorf("word bag ids across the update: %s then %s", bagKey, bagKey2)
	}
	for _, id := range []uuid.UUID{num.ID, short.ID, bag.ID} {
		if rec := f.do("DELETE", base+"/"+id.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
			t.Fatalf("delete: %d", rec.Code)
		}
	}

	// The list: newest first, no choices and no key; the tags of the bank;
	// the filters; pages.
	rec := f.do("GET", base, "", w.ProfA)
	bank := decode[bankResp](t, rec)
	if len(bank.Questions) != 3 || bank.Questions[0].ID != tf.ID || bank.Questions[2].ID != single.ID || bank.Questions[2].Points != 2 ||
		strings.Join(bank.Tags, "|") != "Chapitre 1|Structures|Tris" || bank.Next != "" {
		t.Fatalf("list: %s", rec.Body)
	}
	if body := rec.Body.String(); strings.Contains(body, "correct") || strings.Contains(body, "O(n log n)") || !strings.Contains(body, "tri fusion") {
		t.Errorf("the list shows choices or the key: %s", body)
	}
	if got := decode[bankResp](t, f.do("GET", base+"?tag=Tris", "", w.ProfA)).Questions; len(got) != 2 || got[0].ID != multi.ID {
		t.Errorf("tag filter: %+v", got)
	}
	if got := decode[bankResp](t, f.do("GET", base+"?kind=true_false&tag=Tris", "", w.ProfA)).Questions; len(got) != 0 {
		t.Errorf("tag and kind filters: %+v", got)
	}
	p1 := decode[bankResp](t, f.do("GET", base+"?limit=2", "", w.ProfA))
	if len(p1.Questions) != 2 || p1.Next == "" {
		t.Fatalf("page 1: %+v", p1)
	}
	if p2 := decode[bankResp](t, f.do("GET", base+"?limit=2&cursor="+p1.Next, "", w.ProfA)); len(p2.Questions) != 1 || p2.Questions[0].ID != single.ID || p2.Next != "" {
		t.Errorf("page 2: %+v", p2)
	}
	// The tag filter ignores the case; pages hold with a filter.
	if got := decode[bankResp](t, f.do("GET", base+"?tag=tris", "", w.ProfA)).Questions; len(got) != 2 {
		t.Errorf("tag filter, another case: %+v", got)
	}
	f1 := decode[bankResp](t, f.do("GET", base+"?tag=Tris&limit=1", "", w.ProfA))
	if len(f1.Questions) != 1 || f1.Questions[0].ID != multi.ID || f1.Next == "" {
		t.Fatalf("filtered page 1: %+v", f1)
	}
	if f2 := decode[bankResp](t, f.do("GET", base+"?tag=Tris&limit=1&cursor="+f1.Next, "", w.ProfA)); len(f2.Questions) != 1 || f2.Questions[0].ID != single.ID || f2.Next != "" {
		t.Errorf("filtered page 2: %+v", f2)
	}
	for _, bad := range []string{"?limit=0", "?limit=51", "?cursor=x", "?kind=fill", "?tag=%00", "?tag=%ff", "?tag=a,b", "?tag=" + strings.Repeat("x", 41)} {
		if rec := f.do("GET", base+bad, "", w.ProfA); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, rec.Code)
		}
	}

	// An update: the choices reordered, one reworded, one dropped, one new.
	// The kept ones keep their IDs, and the key follows them.
	qone := base + "/" + single.ID.String()
	a, b, c := single.Choices[0], single.Choices[1], single.Choices[2]
	rec = f.do("PUT", qone, fmt.Sprintf(`{"prompt_md":"Complexité du tri fusion ?","choices":[{"id":%q,"text":"n log n","correct":true},{"text":"O(1)"},{"id":%q,"text":"O(n)"}],"tags":["Tris"],"points":1.5}`, b.ID, a.ID), w.ProfA)
	got := decode[questionResp](t, rec).Question
	if rec.Code != http.StatusOK || len(got.Choices) != 3 || got.Choices[0].ID != b.ID || !got.Choices[0].Correct || got.Choices[0].Text != "n log n" ||
		got.Choices[2].ID != a.ID || got.Choices[2].Correct || got.Choices[1].ID == c.ID || got.Choices[1].ID == "" || got.Points != 1.5 {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	if again := decode[questionResp](t, f.do("GET", qone, "", w.ProfA)).Question; again.Choices[0].ID != b.ID || again.Choices[1].ID != got.Choices[1].ID {
		t.Errorf("get after update: %+v", again)
	}
	// The dropped choice's ID is not taken back; the kind stays.
	if rec := f.do("PUT", qone, fmt.Sprintf(`{"prompt_md":"x","choices":[{"id":%q,"text":"a","correct":true},{"text":"b"}]}`, c.ID), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_choices" {
		t.Errorf("a dropped id: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", qone, `{"kind":"true_false","prompt_md":"x","value":true}`, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_kind" {
		t.Errorf("kind change: %d %s", rec.Code, rec.Body)
	}
	// The stored key names IDs, apart from what a student may see.
	var data, key string
	if err := f.owner.QueryRow(ctx, `SELECT data::text, answer_key::text FROM questions WHERE id = $1`, single.ID).Scan(&data, &key); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(data, "correct") || !strings.Contains(key, b.ID) || strings.Contains(key, a.ID) {
		t.Errorf("stored: data %s key %s", data, key)
	}

	// Access and owner RLS.
	otherCourse := decode[one](t, f.do("POST", "/app/courses", `{"title":"BDD","language":"fr"}`, w.ProfA)).Course.ID.String()
	for name, req := range map[string]struct {
		c            *http.Cookie
		method, path string
		code         int
	}{
		"another professor lists":   {w.ProfB, "GET", base, http.StatusNotFound},
		"another professor reads":   {w.ProfB, "GET", qone, http.StatusNotFound},
		"another professor writes":  {w.ProfB, "POST", base, http.StatusNotFound},
		"another professor deletes": {w.ProfB, "DELETE", qone, http.StatusNotFound},
		"through another course":    {w.ProfA, "GET", "/app/courses/" + otherCourse + "/questions/" + single.ID.String(), http.StatusNotFound},
		"a student":                 {w.StudentAC, "GET", qone, http.StatusForbidden},
		"a student lists":           {w.StudentAC, "GET", base, http.StatusForbidden},
		"an impersonation writes":   {w.ImpersonatingA, "PUT", qone, http.StatusForbidden},
		"signed out":                {nil, "GET", base, http.StatusUnauthorized},
	} {
		if rec := f.do(req.method, req.path, `{"kind":"true_false","prompt_md":"x","value":true}`, req.c); rec.Code != req.code {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	var seen int
	for name, scope := range map[string]db.Scope{
		"professor B":          {AccountID: w.B.Professor.ID, Role: db.RoleProfessor},
		"professor B, A's org": {AccountID: w.B.Professor.ID, OrgID: w.A.Org.ID, Role: db.RoleProfessor},
		"a student":            {AccountID: w.StudentA.ID, OrgID: w.A.Org.ID, Role: db.RoleStudent},
		"the admin":            {AccountID: w.Admin.ID, Role: db.RolePlatformAdmin},
		"the admin, A's org":   {AccountID: w.Admin.ID, OrgID: w.A.Org.ID, Role: db.RolePlatformAdmin},
		"no scope":             {},
	} {
		seen = -1
		if err := db.InTx(ctx, f.api, scope, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM questions`).Scan(&seen)
		}); err != nil || seen != 0 {
			t.Errorf("%s sees %d questions (%v)", name, seen, err)
		}
	}
	var gone int64
	if err := db.InTx(ctx, f.api, db.Scope{AccountID: w.B.Professor.ID, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM questions`)
		gone = tag.RowsAffected()
		return err
	}); err != nil || gone != 0 {
		t.Errorf("professor B deleted %d questions (%v)", gone, err)
	}
	// Professor B cannot write into A's course, nor take A's question.
	err := db.InTx(ctx, f.api, db.Scope{AccountID: w.B.Professor.ID, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, answer_key) VALUES ($1, $2, $3, 'true_false', 'x', '{"value":true}')`,
			db.NewID(), course, w.A.Professor.ID)
		return err
	})
	if err == nil {
		t.Error("professor B wrote a question as professor A")
	}
	err = db.InTx(ctx, f.api, db.Scope{AccountID: w.B.Professor.ID, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, answer_key) VALUES ($1, $2, $3, 'true_false', 'x', '{"value":true}')`,
			db.NewID(), course, w.B.Professor.ID)
		return err
	})
	if err == nil {
		t.Error("professor B wrote a question into professor A's course")
	}
	var moved int64
	if err := db.InTx(ctx, f.api, db.Scope{AccountID: w.B.Professor.ID, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE questions SET prompt_md = 'taken'`)
		moved = tag.RowsAffected()
		return err
	}); err != nil || moved != 0 {
		t.Errorf("professor B updated %d questions (%v)", moved, err)
	}
	// The app role cannot move a question to another owner, course or kind.
	if err := db.InTx(ctx, f.api, db.Scope{AccountID: w.A.Professor.ID, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE questions SET kind = 'multiple' WHERE id = $1`, tf.ID)
		return err
	}); err == nil {
		t.Error("the app role changed a question's kind")
	}

	// The bank's cap.
	if _, err := f.owner.Exec(ctx, `INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, answer_key)
		SELECT gen_random_uuid(), $1, $2, 'true_false', 'x', '{"value":true}' FROM generate_series(1, $3)`, otherCourse, w.A.Professor.ID, courses.MaxQuestions); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("POST", "/app/courses/"+otherCourse+"/questions", `{"kind":"true_false","prompt_md":"x","value":true}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "too_many" {
		t.Errorf("past the cap: %d %s", rec.Code, rec.Body)
	}

	// Delete; the audit rows name IDs only.
	if rec := f.do("DELETE", qone, "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec := f.do("GET", qone, "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("get after delete: %d", rec.Code)
	}
	if rec := f.do("DELETE", qone, "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("second delete: %d", rec.Code)
	}
	for _, action := range []string{"course.question_created", "course.question_updated", "course.question_deleted"} {
		rows := f.audits(t, action)
		if len(rows) == 0 {
			t.Errorf("no %s audit", action)
		}
		for _, meta := range rows {
			if strings.Contains(meta, "tri fusion") || strings.Contains(meta, "O(n") {
				t.Errorf("%s audit holds content: %s", action, meta)
			}
		}
	}
}

// TestManualQuestionKinds (M5-T01a): essay and code questions in the bank:
// created, read with their grading notes (the professor's), listed and
// filtered, updated; the kind stays; each check refused.
func TestManualQuestionKinds(t *testing.T) {
	f := newFixture(t)
	w := f.world
	course := decode[one](t, f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course.ID.String()
	base := "/app/courses/" + course + "/questions"
	rec := f.do("POST", base, `{"kind":"essay","prompt_md":"Comparez le tri fusion et le tri rapide.","max_words":300,"guidance":"Stabilité, mémoire, pire cas.","points":4}`, w.ProfA)
	essay := decode[questionResp](t, rec).Question
	if rec.Code != http.StatusCreated || essay.Kind != "essay" || essay.MaxWords != 300 || essay.Guidance != "Stabilité, mémoire, pire cas." || essay.Language != "" || essay.Points != 4 {
		t.Fatalf("essay: %d %+v", rec.Code, essay)
	}
	rec = f.do("POST", base, `{"kind":"code","prompt_md":"Écrivez `+"`tri(t)`"+`.","language":"python"}`, w.ProfA)
	code := decode[questionResp](t, rec).Question
	if rec.Code != http.StatusCreated || code.Language != "python" || code.MaxWords != 0 || code.Guidance != "" {
		t.Fatalf("code: %d %+v", rec.Code, code)
	}
	if got := decode[questionResp](t, f.do("GET", base+"/"+essay.ID.String(), "", w.ProfA)).Question; got.Guidance != essay.Guidance || got.MaxWords != 300 {
		t.Errorf("read: %+v", got)
	}
	if got := decode[bankResp](t, f.do("GET", base+"?kind=code", "", w.ProfA)).Questions; len(got) != 1 || got[0].ID != code.ID {
		t.Errorf("filter: %+v", got)
	}
	rec = f.do("PUT", base+"/"+code.ID.String(), `{"prompt_md":"Écrivez tri(t) en C.","language":"c","guidance":"Pas de malloc."}`, w.ProfA)
	if got := decode[questionResp](t, rec).Question; rec.Code != http.StatusOK || got.Language != "c" || got.Guidance != "Pas de malloc." || got.Kind != "code" {
		t.Errorf("update: %d %+v", rec.Code, got)
	}
	if rec := f.do("PUT", base+"/"+code.ID.String(), `{"kind":"essay","prompt_md":"x"}`, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_kind" {
		t.Errorf("kind change: %d %s", rec.Code, rec.Body)
	}
	for name, tc := range map[string]struct{ body, code string }{
		"no language":     {`{"kind":"code","prompt_md":"x"}`, "invalid_language"},
		"other language":  {`{"kind":"code","prompt_md":"x","language":"cobol"}`, "invalid_language"},
		"essay language":  {`{"kind":"essay","prompt_md":"x","language":"c"}`, "invalid_language"},
		"negative limit":  {`{"kind":"essay","prompt_md":"x","max_words":-5}`, "invalid_max_words"},
		"code word limit": {`{"kind":"code","prompt_md":"x","language":"c","max_words":10}`, "invalid_max_words"},
		"long notes":      {fmt.Sprintf(`{"kind":"essay","prompt_md":"x","guidance":%q}`, strings.Repeat("a", 5001)), "invalid_guidance"},
	} {
		if rec := f.do("POST", base, tc.body, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != tc.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// Another professor reads nothing of it.
	if rec := f.do("GET", base+"/"+essay.ID.String(), "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another professor: %d", rec.Code)
	}
}

// TestLinkedClasses (UX6-T04): the owner's classes that use the course, with
// their students, and the tabs' counters on the course; nobody else reads them.
func TestLinkedClasses(t *testing.T) {
	f := newFixture(t)
	w := f.world
	c := decode[one](t, f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course
	path := "/app/courses/" + c.ID.String()
	if got := decode[one](t, f.do("GET", path, "", w.ProfA)).Course; got.ClassCount == nil || *got.ClassCount != 0 || got.QuestionCount == nil || *got.QuestionCount != 0 {
		t.Errorf("empty counters: %+v", got)
	}
	class := seedClass(t, f.owner, w.A.Org.ID, w.A.Professor.ID, c.ID)
	if _, err := dbq.New(f.owner).CreateClassMember(context.Background(), dbq.CreateClassMemberParams{ID: db.NewID(), OrgID: w.A.Org.ID, ClassID: class, AccountID: w.StudentA.ID, Status: "active"}); err != nil {
		t.Fatal(err)
	}
	type resp struct {
		Classes []courses.LinkedClass `json:"classes"`
	}
	rec := f.do("GET", path+"/classes", "", w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("classes: %d %s", rec.Code, rec.Body)
	}
	got := decode[resp](t, rec).Classes
	if len(got) != 1 || got[0].ID != class || got[0].OrgID != w.A.Org.ID || got[0].Students != 1 || got[0].SemesterLabel != "S1" || got[0].Archived {
		t.Errorf("classes: %+v", got)
	}
	if v := decode[one](t, f.do("GET", path, "", w.ProfA)).Course; v.ClassCount == nil || *v.ClassCount != 1 {
		t.Errorf("class_count: %+v", v.ClassCount)
	}
	// Another professor's course, a student, an admin: nothing.
	if rec := f.do("GET", path+"/classes", "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("other professor: %d", rec.Code)
	}
	for name, ck := range map[string]*http.Cookie{"admin": w.AdminC, "student": w.StudentAC} {
		if rec := f.do("GET", path+"/classes", "", ck); rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	// B's own course lists none of A's classes.
	cb := decode[one](t, f.do("POST", "/app/courses", `{"title":"B","language":"fr"}`, w.ProfB)).Course
	if got := decode[resp](t, f.do("GET", "/app/courses/"+cb.ID.String()+"/classes", "", w.ProfB)).Classes; len(got) != 0 {
		t.Errorf("B's course: %+v", got)
	}
	w.EnsureImpersonation(t)
	if rec := f.do("GET", path+"/classes", "", w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("impersonation: %d", rec.Code)
	}
}
