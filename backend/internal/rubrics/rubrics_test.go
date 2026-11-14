package rubrics_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/rubrics"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

var ctx = context.Background()

func TestMain(m *testing.M) { testdb.Main(m) }

type fixture struct {
	h     http.Handler
	owner *pgxpool.Pool
	api   *pgxpool.Pool
	w     *authztest.World
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	rubrics.New(api).Routes(reg)
	return fixture{h: mux, owner: owner, api: api, w: authztest.NewWorld(t, svc, owner)}
}

func (f fixture) do(method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, body, c)
}

func errCode(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

func one(t *testing.T, rec *httptest.ResponseRecorder) rubrics.View {
	t.Helper()
	var b struct {
		Rubric rubrics.View `json:"rubric"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return b.Rubric
}

func list(t *testing.T, f fixture, c *http.Cookie) []rubrics.Summary {
	t.Helper()
	rec := f.do("GET", "/app/rubrics", "", c)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	var b struct {
		Rubrics []rubrics.Summary `json:"rubrics"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}
	return b.Rubrics
}

func (f fixture) audits(t *testing.T, action string) []string {
	t.Helper()
	rows, err := f.owner.Query(ctx, `SELECT meta::text FROM audit_log WHERE action = $1 ORDER BY at, id`, action)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// body builds a rubric body: criteria of the given levels' points.
func body(title string, rev *int32, criteria ...[]float64) string {
	var cs []string
	for i, pts := range criteria {
		var ls []string
		for j, p := range pts {
			ls = append(ls, fmt.Sprintf(`{"title":"N%d","description":"","points":%v}`, j, p))
		}
		cs = append(cs, fmt.Sprintf(`{"title":"C%d","description":"","levels":[%s]}`, i, strings.Join(ls, ",")))
	}
	r := ""
	if rev != nil {
		r = fmt.Sprintf(`"rev":%d,`, *rev)
	}
	return fmt.Sprintf(`{%s"title":%q,"description":"","criteria":[%s]}`, r, title, strings.Join(cs, ","))
}

func rev(n int32) *int32 { return &n }

// TestRubricJourney: create (ids given, text normalized, total derived),
// read, list, a whole-document update with reorder that keeps ids, an
// unchanged save that writes nothing, a stale rev refused with the stored
// rubric, duplicate, delete; each write audited with ids and numbers only.
func TestRubricJourney(t *testing.T) {
	f := newFixture(t)
	a := f.w.ProfA
	rec := f.do("POST", "/app/rubrics", `{"title":"  Rapport ","description":"Ligne 1\r\nLigne 2","criteria":[
		{"title":"Fond","description":"","levels":[{"title":"Insuffisant","description":"","points":0},{"title":"Bien","description":"Clair","points":2.5}]},
		{"title":"Forme","description":"Orthographe","levels":[{"title":"Faible","description":"","points":1},{"title":"Soignée","description":"","points":3}]}]}`, a)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	r := one(t, rec)
	if r.Title != "Rapport" || r.Description != "Ligne 1\nLigne 2" || r.Rev != 1 || r.TotalPoints != 5.5 || len(r.Criteria) != 2 {
		t.Fatalf("created: %+v", r)
	}
	for _, c := range r.Criteria {
		if c.ID.String() == "00000000-0000-0000-0000-000000000000" {
			t.Errorf("criterion without id: %+v", c)
		}
		for _, l := range c.Levels {
			if l.ID.String() == "00000000-0000-0000-0000-000000000000" {
				t.Errorf("level without id: %+v", l)
			}
		}
	}
	path := "/app/rubrics/" + r.ID.String()
	if got := one(t, f.do("GET", path, "", a)); got.ID != r.ID || got.TotalPoints != 5.5 || got.Criteria[1].Levels[1].Title != "Soignée" {
		t.Errorf("get: %+v", got)
	}
	if got := list(t, f, a); len(got) != 1 || got[0].CriteriaCount != 2 || got[0].TotalPoints != 5.5 || got[0].Title != "Rapport" {
		t.Errorf("list: %+v", got)
	}

	// Reorder: the criteria swapped, the levels of the first reversed, a
	// new level without an id. Ids are kept.
	c0, c1 := r.Criteria[0], r.Criteria[1]
	put := fmt.Sprintf(`{"rev":1,"title":"Rapport","description":"Ligne 1\nLigne 2","criteria":[
		{"id":%q,"title":"Forme","description":"Orthographe","levels":[{"id":%q,"title":"Soignée","description":"","points":3},{"id":%q,"title":"Faible","description":"","points":1}]},
		{"id":%q,"title":"Fond","description":"","levels":[{"id":%q,"title":"Insuffisant","description":"","points":0},{"id":%q,"title":"Bien","description":"Clair","points":2.5},{"title":"Excellent","description":"","points":4.25}]}]}`,
		c1.ID, c1.Levels[1].ID, c1.Levels[0].ID, c0.ID, c0.Levels[0].ID, c0.Levels[1].ID)
	rec = f.do("PUT", path, put, a)
	if rec.Code != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	u := one(t, rec)
	if u.Rev != 2 || u.Criteria[0].ID != c1.ID || u.Criteria[0].Levels[0].ID != c1.Levels[1].ID || len(u.Criteria[1].Levels) != 3 || u.TotalPoints != 7.25 {
		t.Fatalf("updated: %+v", u)
	}
	// The same document again (now with every id): no write.
	same, _ := json.Marshal(map[string]any{"rev": 2, "title": u.Title, "description": u.Description, "criteria": u.Criteria})
	if got := one(t, f.do("PUT", path, string(same), a)); got.Rev != 2 {
		t.Errorf("unchanged save wrote: rev %d", got.Rev)
	}
	// A stale rev: 409 with the stored rubric, nothing written.
	rec = f.do("PUT", path, body("Autre", rev(1), []float64{0, 1}), a)
	if rec.Code != http.StatusConflict || errCode(rec) != "rubric_changed" {
		t.Fatalf("stale: %d %s", rec.Code, rec.Body)
	}
	if got := one(t, rec); got.Rev != 2 || got.Title != "Rapport" {
		t.Errorf("conflict carries %+v", got)
	}
	// Missing rev.
	if rec := f.do("PUT", path, body("Autre", nil, []float64{0, 1}), a); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_rev" {
		t.Errorf("no rev: %d %s", rec.Code, rec.Body)
	}

	// Duplicate: new ids, "Copie de …", the same document otherwise.
	rec = f.do("POST", path+"/duplicate", "", a)
	if rec.Code != http.StatusCreated {
		t.Fatalf("duplicate: %d %s", rec.Code, rec.Body)
	}
	d := one(t, rec)
	if d.ID == r.ID || d.Title != "Copie de Rapport" || d.Rev != 1 || d.TotalPoints != 7.25 || d.Criteria[0].ID == u.Criteria[0].ID ||
		d.Criteria[0].Levels[0].ID == u.Criteria[0].Levels[0].ID || d.Criteria[0].Title != "Forme" {
		t.Errorf("duplicate: %+v", d)
	}
	if got := list(t, f, a); len(got) != 2 || got[0].ID != d.ID {
		t.Errorf("list after duplicate (newest first): %+v", got)
	}

	// Delete.
	if rec := f.do("DELETE", path, "", a); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", path, "", a); rec.Code != http.StatusNotFound {
		t.Errorf("deleted get: %d", rec.Code)
	}
	if rec := f.do("DELETE", path, "", a); rec.Code != http.StatusNotFound {
		t.Errorf("deleted twice: %d", rec.Code)
	}

	created := f.audits(t, "rubric.created")
	if len(created) != 2 || created[0] != `{}` || created[1] != `{"copied_from": "`+r.ID.String()+`"}` {
		t.Errorf("rubric.created rows: %v", created)
	}
	if got := f.audits(t, "rubric.updated"); len(got) != 1 || got[0] != `{"rev": 2}` {
		t.Errorf("rubric.updated rows: %v", got)
	}
	if got := f.audits(t, "rubric.deleted"); len(got) != 1 || got[0] != `{}` {
		t.Errorf("rubric.deleted rows: %v", got)
	}
}

// TestRubricValidation: every bound refused with its stable code, on create
// and on update; nothing stored.
func TestRubricValidation(t *testing.T) {
	f := newFixture(t)
	a := f.w.ProfA
	long := func(n int) string { return strings.Repeat("a", n) }
	lvl := `{"title":"N","description":"","points":1}`
	crit := func(levels string) string { return `{"title":"C","description":"","levels":[` + levels + `]}` }
	doc := func(title, desc string, criteria ...string) string {
		tj, _ := json.Marshal(title)
		dj, _ := json.Marshal(desc)
		return fmt.Sprintf(`{"title":%s,"description":%s,"criteria":[%s]}`, tj, dj, strings.Join(criteria, ","))
	}
	many := func(s string, n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = s
		}
		return out
	}
	id := "0190f2a0-0000-7000-8000-000000000001"
	cases := []struct{ name, body, code string }{
		{"empty title", doc("  ", "", crit(lvl)), "invalid_title"},
		{"long title", doc(long(201), "", crit(lvl)), "invalid_title"},
		{"bidi title", doc("R‮", "", crit(lvl)), "invalid_title"},
		{"long description", doc("R", long(2001), crit(lvl)), "invalid_description"},
		{"NUL description", doc("R", "a\u0000b", crit(lvl)), "invalid_description"},
		{"no criteria", doc("R", ""), "invalid_criteria"},
		{"21 criteria", doc("R", "", many(crit(lvl), 21)...), "invalid_criteria"},
		{"criterion title", doc("R", "", `{"title":"","description":"","levels":[`+lvl+`]}`), "invalid_criterion_title"},
		{"criterion title long", doc("R", "", `{"title":"`+long(201)+`","description":"","levels":[`+lvl+`]}`), "invalid_criterion_title"},
		{"criterion description", doc("R", "", `{"title":"C","description":"`+long(1001)+`","levels":[`+lvl+`]}`), "invalid_criterion_description"},
		{"no levels", doc("R", "", crit("")), "invalid_levels"},
		{"11 levels", doc("R", "", crit(strings.Join(many(lvl, 11), ","))), "invalid_levels"},
		{"level title", doc("R", "", crit(`{"title":" ","description":"","points":1}`)), "invalid_level_title"},
		{"level title long", doc("R", "", crit(`{"title":"`+long(101)+`","description":"","points":1}`)), "invalid_level_title"},
		{"level description", doc("R", "", crit(`{"title":"N","description":"`+long(1001)+`","points":1}`)), "invalid_level_description"},
		{"negative points", doc("R", "", crit(`{"title":"N","description":"","points":-1}`)), "invalid_points"},
		{"too many points", doc("R", "", crit(`{"title":"N","description":"","points":1000.01}`)), "invalid_points"},
		{"three decimals", doc("R", "", crit(`{"title":"N","description":"","points":1.005}`)), "invalid_points"},
		{"no points", doc("R", "", crit(`{"title":"N","description":""}`)), "invalid_points"},
		{"duplicate id", doc("R", "", `{"id":"`+id+`","title":"C","description":"","levels":[{"id":"`+id+`","title":"N","description":"","points":1}]}`), "duplicate_id"},
		{"unknown field", `{"title":"R","description":"","criteria":[],"extra":1}`, "bad_request"},
		{"rev on create", `{"rev":1,"title":"R","description":"","criteria":[` + crit(lvl) + `]}`, "bad_request"},
	}
	for _, c := range cases {
		if rec := f.do("POST", "/app/rubrics", c.body, a); rec.Code != http.StatusBadRequest || errCode(rec) != c.code {
			t.Errorf("create %s: %d %s, want %s", c.name, rec.Code, rec.Body, c.code)
		}
	}
	if got := list(t, f, a); len(got) != 0 {
		t.Fatalf("refusals stored %+v", got)
	}
	// The bounds themselves are taken: 20 criteria of 10 levels, 1000 points.
	maxLvl := `{"title":"` + long(100) + `","description":"` + long(1000) + `","points":1000}`
	maxCrit := `{"title":"` + long(200) + `","description":"` + long(1000) + `","levels":[` + strings.Join(many(maxLvl, 10), ",") + `]}`
	rec := f.do("POST", "/app/rubrics", doc(long(200), long(2000), many(maxCrit, 20)...), a)
	if rec.Code != http.StatusCreated || one(t, rec).TotalPoints != 20000 {
		t.Fatalf("largest rubric: %d %.200s", rec.Code, rec.Body)
	}
	path := "/app/rubrics/" + one(t, rec).ID.String()
	for _, c := range cases[:20] {
		b := `{"rev":1,` + strings.TrimPrefix(c.body, "{")
		if rec := f.do("PUT", path, b, a); rec.Code != http.StatusBadRequest || errCode(rec) != c.code {
			t.Errorf("update %s: %d %s, want %s", c.name, rec.Code, rec.Body, c.code)
		}
	}
	if got := one(t, f.do("GET", path, "", a)); got.Rev != 1 {
		t.Errorf("refused updates wrote: rev %d", got.Rev)
	}
}

// TestRubricLimit: 200 rubrics per account, then 409 too_many_rubrics on
// create and duplicate; another professor is not counted against.
func TestRubricLimit(t *testing.T) {
	f := newFixture(t)
	var first string
	if err := func() error {
		_, err := f.owner.Exec(ctx, `INSERT INTO rubrics (id, owner_id, title, criteria)
			SELECT gen_random_uuid(), $1, 'R' || g, '[{"id":"0190f2a0-0000-7000-8000-000000000001","title":"C","description":"","levels":[{"id":"0190f2a0-0000-7000-8000-000000000002","title":"N","description":"","points":1}]}]'
			FROM generate_series(1, $2::int) g`, f.w.A.Professor.ID, rubrics.MaxRubrics)
		if err != nil {
			return err
		}
		return f.owner.QueryRow(ctx, `SELECT id::text FROM rubrics WHERE owner_id = $1 LIMIT 1`, f.w.A.Professor.ID).Scan(&first)
	}(); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("POST", "/app/rubrics", body("R", nil, []float64{0, 1}), f.w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "too_many_rubrics" {
		t.Errorf("create past the cap: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", "/app/rubrics/"+first+"/duplicate", "", f.w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "too_many_rubrics" {
		t.Errorf("duplicate past the cap: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", "/app/rubrics", body("R", nil, []float64{0, 1}), f.w.ProfB); rec.Code != http.StatusCreated {
		t.Errorf("another professor: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", "/app/rubrics/"+first, "", f.w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec := f.do("POST", "/app/rubrics", body("R", nil, []float64{0, 1}), f.w.ProfA); rec.Code != http.StatusCreated {
		t.Errorf("create under the cap again: %d %s", rec.Code, rec.Body)
	}
}

// TestRubricAccess: a rubric is its owner's only. Another professor gets 404
// on every route and an empty list; a student and the admin 403; an
// impersonation reads but never writes; RLS hides the rows from every other
// scope.
func TestRubricAccess(t *testing.T) {
	f := newFixture(t)
	w := f.w
	r := one(t, f.do("POST", "/app/rubrics", body("Secret", nil, []float64{0, 1}), w.ProfA))
	path := "/app/rubrics/" + r.ID.String()
	put := body("Volé", rev(1), []float64{0, 9})

	for _, m := range []struct{ method, path, body string }{
		{"GET", path, ""}, {"PUT", path, put}, {"DELETE", path, ""}, {"POST", path + "/duplicate", ""},
	} {
		rec := f.do(m.method, m.path, m.body, w.ProfB)
		if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "Secret") {
			t.Errorf("another professor %s %s: %d %s", m.method, m.path, rec.Code, rec.Body)
		}
	}
	if got := list(t, f, w.ProfB); len(got) != 0 {
		t.Errorf("another professor lists %+v", got)
	}
	if rec := f.do("GET", "/app/rubrics/not-a-uuid", "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("bad id: %d", rec.Code)
	}
	for name, c := range map[string]*http.Cookie{"the admin": w.AdminC, "a student": w.StudentAC} {
		for _, m := range []struct{ method, path, body string }{
			{"GET", "/app/rubrics", ""}, {"POST", "/app/rubrics", put}, {"GET", path, ""}, {"PUT", path, put},
			{"DELETE", path, ""}, {"POST", path + "/duplicate", ""},
		} {
			if rec := f.do(m.method, m.path, m.body, c); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s %s: %d", name, m.method, m.path, rec.Code)
			}
		}
	}
	w.EnsureImpersonation(t)
	if got := list(t, f, w.ImpersonatingA); len(got) != 1 {
		t.Errorf("impersonation list: %+v", got)
	}
	if rec := f.do("GET", path, "", w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("impersonation get: %d", rec.Code)
	}
	for _, m := range []struct{ method, path, body string }{
		{"POST", "/app/rubrics", put}, {"PUT", path, put}, {"DELETE", path, ""}, {"POST", path + "/duplicate", ""},
	} {
		if rec := f.do(m.method, m.path, m.body, w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
			t.Errorf("impersonation %s %s: %d %s", m.method, m.path, rec.Code, rec.Body)
		}
	}
	if got := one(t, f.do("GET", path, "", w.ProfA)); got.Rev != 1 || got.Title != "Secret" {
		t.Errorf("rubric changed by others: %+v", got)
	}

	// RLS: no other scope sees, changes or deletes the row.
	for name, scope := range map[string]db.Scope{
		"professor B":          {AccountID: w.B.Professor.ID, Role: db.RoleProfessor},
		"professor B, A's org": {AccountID: w.B.Professor.ID, OrgID: w.A.Org.ID, Role: db.RoleProfessor},
		"a student":            {AccountID: w.StudentA.ID, OrgID: w.A.Org.ID, Role: db.RoleStudent},
		"the admin":            {AccountID: w.Admin.ID, Role: db.RolePlatformAdmin},
		"the admin, A's org":   {AccountID: w.Admin.ID, OrgID: w.A.Org.ID, Role: db.RolePlatformAdmin},
		"no scope":             {},
	} {
		seen, changed := -1, int64(-1)
		if err := db.InTx(ctx, f.api, scope, func(tx pgx.Tx) error {
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM rubrics`).Scan(&seen); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `UPDATE rubrics SET title = 'x'`)
			changed = tag.RowsAffected()
			if err != nil {
				return err
			}
			tag, err = tx.Exec(ctx, `DELETE FROM rubrics`)
			changed += tag.RowsAffected()
			return err
		}); err != nil || seen != 0 || changed != 0 {
			t.Errorf("%s: sees %d, changes %d (%v)", name, seen, changed, err)
		}
	}
	err := db.InTx(ctx, f.api, db.Scope{AccountID: w.B.Professor.ID, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO rubrics (id, owner_id, title, criteria) VALUES ($1, $2, 'x', '[{}]')`, db.NewID(), w.A.Professor.ID)
		return err
	})
	if err == nil {
		t.Error("professor B wrote a rubric as professor A")
	}
}

// TestRubricNegativeZero: -0 points are taken as 0. Postgres stores 0
// either way; what -0 would break is the unchanged-save check (a spurious
// write and revision).
func TestRubricNegativeZero(t *testing.T) {
	f := newFixture(t)
	rec := f.do("POST", "/app/rubrics", `{"title":"R","description":"","criteria":[{"title":"C","description":"","levels":[{"title":"N","description":"","points":-0}]}]}`, f.w.ProfA)
	if rec.Code != http.StatusCreated || strings.Contains(rec.Body.String(), `"points":-0`) {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	r := one(t, rec)
	c, l := r.Criteria[0], r.Criteria[0].Levels[0]
	same := fmt.Sprintf(`{"rev":1,"title":"R","description":"","criteria":[{"id":%q,"title":"C","description":"","levels":[{"id":%q,"title":"N","description":"","points":-0.0}]}]}`, c.ID, l.ID)
	if got := one(t, f.do("PUT", "/app/rubrics/"+r.ID.String(), same, f.w.ProfA)); got.Rev != 1 {
		t.Errorf("-0 for 0 wrote a revision: %d", got.Rev)
	}
	if got := f.audits(t, "rubric.updated"); len(got) != 0 {
		t.Errorf("-0 for 0 audited: %v", got)
	}
}
