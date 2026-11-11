package grading_test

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
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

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
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, authn)
	grading.New(api).Routes(reg)
	return fixture{h: mux, owner: owner, api: api, w: authztest.NewWorld(t, authn, owner)}
}

func (f fixture) do(method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, body, c)
}

func view(t *testing.T, rec *httptest.ResponseRecorder) grading.View {
	t.Helper()
	var v grading.View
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

// class makes a class of org for owner (a course and a semester with it).
func (f fixture) class(t *testing.T, org, owner uuid.UUID) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(f.owner)
	course, err := q.CreateCourse(ctx, dbq.CreateCourseParams{ID: db.NewID(), OwnerID: owner, Title: "Algo", Language: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
	y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: org, Label: "Y" + uuid.NewString()[:6], StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
	if err != nil {
		t.Fatal(err)
	}
	sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: org, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
	if err != nil {
		t.Fatal(err)
	}
	code := strings.ToUpper(strings.NewReplacer("0", "A", "1", "B", "i", "C", "o", "D", "l", "E").Replace(strings.ReplaceAll(uuid.NewString(), "-", "")))[:8]
	c, err := q.CreateClass(ctx, dbq.CreateClassParams{ID: db.NewID(), OrgID: org, CourseID: course.ID, SemesterID: sem.ID, OwnerID: owner,
		Title: "L3", JoinCode: code, DefaultSessionMinutes: 120, DefaultLateAfterMinutes: 10, QrStepSeconds: 20, GradeRelease: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	return c.ID
}

func (f fixture) audits(t *testing.T, action string) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = $1`, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestGradingRules: a class starts with the defaults; the rules are checked,
// saved and audited by the names of what changed.
func TestGradingRules(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class := f.class(t, w.A.Org.ID, w.A.Professor.ID)
	base := "/app/classes/" + class.String() + "/grading"
	got := view(t, f.do("GET", base, "", w.ProfA))
	if got.Rules != (grading.Rules{Scale: 20, PassMark: 10, RattrapageRule: "best_of_two", FinalRounding: 0.25, GradeRelease: "manual"}) || len(got.Categories) != 0 {
		t.Fatalf("defaults: %+v", got)
	}
	rec := f.do("PUT", base, `{"pass_mark":12,"rattrapage_rule":"capped_at_pass","final_rounding":0.5,"grade_release":"auto"}`, w.ProfA)
	if got := view(t, rec); rec.Code != http.StatusOK || got.Rules != (grading.Rules{Scale: 20, PassMark: 12, RattrapageRule: "capped_at_pass", FinalRounding: 0.5, GradeRelease: "auto"}) {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	if got := view(t, f.do("GET", base, "", w.ProfA)).Rules; got.PassMark != 12 || got.GradeRelease != "auto" {
		t.Errorf("after update: %+v", got)
	}
	var meta string
	_ = f.owner.QueryRow(context.Background(), `SELECT meta::text FROM audit_log WHERE action = 'class.grading_updated'`).Scan(&meta)
	for _, name := range []string{"pass_mark", "rattrapage_rule", "final_rounding", "grade_release"} {
		if !strings.Contains(meta, name) {
			t.Errorf("audit meta %s lacks %s", meta, name)
		}
	}
	// The same save again writes nothing; rounding 0 (exact) is a value, not "missing".
	f.do("PUT", base, `{"pass_mark":12,"rattrapage_rule":"capped_at_pass","final_rounding":0.5,"grade_release":"auto"}`, w.ProfA)
	if n := f.audits(t, "class.grading_updated"); n != 1 {
		t.Errorf("%d audits after an unchanged save", n)
	}
	if rec := f.do("PUT", base, `{"pass_mark":10,"rattrapage_rule":"replace_exam","final_rounding":0,"grade_release":"manual"}`, w.ProfA); rec.Code != http.StatusOK || view(t, rec).Rules.FinalRounding != 0 {
		t.Errorf("exact rounding: %d %s", rec.Code, rec.Body)
	}
	for name, tc := range map[string]struct{ body, code string }{
		"no pass mark":   {`{"rattrapage_rule":"best_of_two","final_rounding":0.25,"grade_release":"manual"}`, "invalid_pass_mark"},
		"pass mark 0":    {`{"pass_mark":0,"rattrapage_rule":"best_of_two","final_rounding":0.25,"grade_release":"manual"}`, "invalid_pass_mark"},
		"pass mark 21":   {`{"pass_mark":21,"rattrapage_rule":"best_of_two","final_rounding":0.25,"grade_release":"manual"}`, "invalid_pass_mark"},
		"three decimals": {`{"pass_mark":9.995,"rattrapage_rule":"best_of_two","final_rounding":0.25,"grade_release":"manual"}`, "invalid_pass_mark"},
		"rule":           {`{"pass_mark":10,"rattrapage_rule":"average","final_rounding":0.25,"grade_release":"manual"}`, "invalid_rattrapage_rule"},
		"rounding":       {`{"pass_mark":10,"rattrapage_rule":"best_of_two","final_rounding":0.1,"grade_release":"manual"}`, "invalid_rounding"},
		"no rounding":    {`{"pass_mark":10,"rattrapage_rule":"best_of_two","grade_release":"manual"}`, "invalid_rounding"},
		"release":        {`{"pass_mark":10,"rattrapage_rule":"best_of_two","final_rounding":0.25,"grade_release":"never"}`, "invalid_grade_release"},
		"a scale":        {`{"scale":100,"pass_mark":10,"rattrapage_rule":"best_of_two","final_rounding":0.25,"grade_release":"manual"}`, "bad_request"},
	} {
		if rec := f.do("PUT", base, tc.body, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != tc.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// The stored config keeps the scale at 20.
	var raw string
	_ = f.owner.QueryRow(context.Background(), `SELECT grading_config::text FROM classes WHERE id = $1`, class).Scan(&raw)
	if !strings.Contains(raw, `"scale": 20`) || !strings.Contains(raw, `"replace_exam"`) {
		t.Errorf("stored config: %s", raw)
	}
}

// TestGradeCategories: created, renamed, weighed, reordered, deleted; weights
// are positive and shown as shares; names are once per class; access and org
// RLS as for the rest of a class.
func TestGradeCategories(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	class := f.class(t, w.A.Org.ID, w.A.Professor.ID)
	root := "/app/classes/" + class.String()
	cats := root + "/grade-categories"
	create := func(body string) (int, grading.View, string) {
		rec := f.do("POST", cats, body, w.ProfA)
		if rec.Code != http.StatusCreated {
			return rec.Code, grading.View{}, errCode(rec)
		}
		return rec.Code, view(t, rec), ""
	}
	create(`{"name":" Contrôle  continu ","weight":40}`)
	_, v, _ := create(`{"name":"Examen","weight":60}`)
	if len(v.Categories) != 2 || v.Categories[0].Name != "Contrôle continu" || v.Categories[0].Share != 0.4 || v.Categories[1].Share != 0.6 || v.Categories[1].Position != 1 {
		t.Fatalf("created: %+v", v.Categories)
	}
	cc, exam := v.Categories[0], v.Categories[1]
	// Weights are relative: a third category changes every share.
	_, v, _ = create(`{"name":"TP","weight":25}`)
	if s := v.Categories[0].Share + v.Categories[1].Share + v.Categories[2].Share; len(v.Categories) != 3 || s < 0.999999 || s > 1.000001 || v.Categories[2].Share != 0.2 {
		t.Fatalf("three: %+v", v.Categories)
	}
	tp := v.Categories[2]
	for name, tc := range map[string]struct {
		body string
		code int
		err  string
	}{
		"no name":         {`{"name":" ","weight":1}`, 400, "invalid_name"},
		"a long name":     {fmt.Sprintf(`{"name":%q,"weight":1}`, strings.Repeat("é", 61)), 400, "invalid_name"},
		"no weight":       {`{"name":"Oral"}`, 400, "invalid_weight"},
		"weight 0":        {`{"name":"Oral","weight":0}`, 400, "invalid_weight"},
		"negative weight": {`{"name":"Oral","weight":-5}`, 400, "invalid_weight"},
		"a fine weight":   {`{"name":"Oral","weight":33.333}`, 400, "invalid_weight"},
		"a huge weight":   {`{"name":"Oral","weight":1000.5}`, 400, "invalid_weight"},
		"the same name":   {`{"name":"examen","weight":1}`, 409, "name_taken"},
	} {
		if code, _, e := create(tc.body); code != tc.code || e != tc.err {
			t.Errorf("%s: %d %s", name, code, e)
		}
	}
	// Update: the name and the weight; its own name is not "taken"; an unchanged save writes nothing.
	rec := f.do("PUT", cats+"/"+exam.ID.String(), `{"name":"Examen final","weight":50}`, w.ProfA)
	if v := view(t, rec); rec.Code != http.StatusOK || v.Categories[1].Name != "Examen final" || v.Categories[1].Weight != 50 {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	f.do("PUT", cats+"/"+exam.ID.String(), `{"name":"Examen final","weight":50}`, w.ProfA)
	if n := f.audits(t, "class.grade_category_updated"); n != 1 {
		t.Errorf("%d update audits, want 1", n)
	}
	if rec := f.do("PUT", cats+"/"+exam.ID.String(), `{"name":"tp","weight":50}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "name_taken" {
		t.Errorf("rename to a taken name: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", cats+"/"+uuid.NewString(), `{"name":"x","weight":1}`, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("unknown category: %d", rec.Code)
	}
	// Reorder: exactly the class's categories.
	if rec := f.do("PUT", cats+"/order", fmt.Sprintf(`{"ids":[%q,%q]}`, tp.ID, cc.ID), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_order" {
		t.Errorf("partial order: %d %s", rec.Code, rec.Body)
	}
	rec = f.do("PUT", cats+"/order", fmt.Sprintf(`{"ids":[%q,%q,%q]}`, tp.ID, cc.ID, exam.ID), w.ProfA)
	if v := view(t, rec); rec.Code != http.StatusOK || v.Categories[0].ID != tp.ID || v.Categories[2].ID != exam.ID || v.Categories[2].Position != 2 {
		t.Fatalf("order: %d %s", rec.Code, rec.Body)
	}
	// Delete: the ones after move up.
	rec = f.do("DELETE", cats+"/"+tp.ID.String(), "", w.ProfA)
	if v := view(t, rec); rec.Code != http.StatusOK || len(v.Categories) != 2 || v.Categories[0].ID != cc.ID || v.Categories[0].Position != 0 || v.Categories[1].Position != 1 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", cats+"/"+tp.ID.String(), "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("second delete: %d", rec.Code)
	}
	for _, action := range []string{"class.grade_category_created", "class.grade_category_updated", "class.grade_categories_reordered", "class.grade_category_deleted"} {
		if f.audits(t, action) == 0 {
			t.Errorf("no %s audit", action)
		}
	}
	var withName int
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action LIKE 'class.grade_categor%' AND meta::text LIKE '%Examen%'`).Scan(&withName)
	if withName != 0 {
		t.Error("an audit row holds a category's name")
	}

	// The cap.
	for i := 0; i < grading.MaxCategories-2; i++ {
		if code, _, e := create(fmt.Sprintf(`{"name":"C%d","weight":1}`, i)); code != http.StatusCreated {
			t.Fatalf("category %d: %d %s", i, code, e)
		}
	}
	if code, _, e := create(`{"name":"De trop","weight":1}`); code != http.StatusConflict || e != "too_many" {
		t.Errorf("past the cap: %d %s", code, e)
	}

	// Access: the class's owner only, in the class's org.
	other := f.class(t, w.B.Org.ID, w.B.Professor.ID)
	for name, req := range map[string]struct {
		c            *http.Cookie
		method, path string
		code         int
	}{
		"another professor reads":          {w.ProfB, "GET", root + "/grading", http.StatusNotFound},
		"another professor writes":         {w.ProfB, "POST", cats, http.StatusNotFound},
		"another professor's rules":        {w.ProfB, "PUT", root + "/grading", http.StatusNotFound},
		"a category through another class": {w.ProfB, "PUT", "/app/classes/" + other.String() + "/grade-categories/" + cc.ID.String(), http.StatusNotFound},
		"a student reads":                  {w.StudentAC, "GET", root + "/grading", http.StatusForbidden},
		"a student writes":                 {w.StudentAC, "POST", cats, http.StatusForbidden},
		"the admin":                        {w.AdminC, "GET", root + "/grading", http.StatusForbidden},
		"an impersonation writes":          {w.ImpersonatingA, "POST", cats, http.StatusForbidden},
		"an impersonation deletes":         {w.ImpersonatingA, "DELETE", cats + "/" + cc.ID.String(), http.StatusForbidden},
		"signed out":                       {nil, "GET", root + "/grading", http.StatusUnauthorized},
	} {
		body := `{"name":"x","weight":1}`
		if strings.HasSuffix(req.path, "/grading") {
			body = `{"pass_mark":10,"rattrapage_rule":"best_of_two","final_rounding":0.25,"grade_release":"manual"}`
		}
		if rec := f.do(req.method, req.path, body, req.c); rec.Code != req.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := f.do("GET", root+"/grading", "", w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("an impersonation reads: %d", rec.Code)
	}
	// Org RLS on the table: another org's scope sees and changes nothing.
	for name, scope := range map[string]db.Scope{
		"org B's professor": {AccountID: w.B.Professor.ID, OrgID: w.B.Org.ID, Role: db.RoleProfessor},
		"no scope":          {},
	} {
		seen, touched := -1, int64(-1)
		err := db.InTx(ctx, f.api, scope, func(tx pgx.Tx) error {
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM grade_categories`).Scan(&seen); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `UPDATE grade_categories SET weight = 999`)
			touched = tag.RowsAffected()
			return err
		})
		if err != nil || seen != 0 || touched != 0 {
			t.Errorf("%s: sees %d, changes %d (%v)", name, seen, touched, err)
		}
	}
	// Org B cannot put a category into org A's class, under either org id.
	for _, org := range []uuid.UUID{w.A.Org.ID, w.B.Org.ID} {
		err := db.InTx(ctx, f.api, db.Scope{AccountID: w.B.Professor.ID, OrgID: w.B.Org.ID, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO grade_categories (id, org_id, class_id, name, weight, position) VALUES ($1, $2, $3, 'x', 1, 99)`, db.NewID(), org, class)
			return err
		})
		if err == nil {
			t.Errorf("org B wrote a category into org A's class (org %s)", org)
		}
	}
	// The database refuses a weight of 0 and a category moved to another class.
	if _, err := f.owner.Exec(ctx, `UPDATE grade_categories SET weight = 0 WHERE id = $1`, cc.ID); err == nil {
		t.Error("the database took a weight of 0")
	}
	if err := db.InTx(ctx, f.api, db.Scope{AccountID: w.A.Professor.ID, OrgID: w.A.Org.ID, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE grade_categories SET class_id = $1 WHERE id = $2`, other, cc.ID)
		return err
	}); err == nil {
		t.Error("the app role moved a category to another class")
	}
}

// TestGradingReadOnlyClass: an archived class keeps its rules readable and
// refuses changes.
func TestGradingReadOnlyClass(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class := f.class(t, w.A.Org.ID, w.A.Professor.ID)
	root := "/app/classes/" + class.String()
	rec := f.do("POST", root+"/grade-categories", `{"name":"Examen","weight":1}`, w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatal(rec.Body)
	}
	cat := view(t, rec).Categories[0].ID.String()
	if _, err := f.owner.Exec(context.Background(), `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, class); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("GET", root+"/grading", "", w.ProfA); rec.Code != http.StatusOK || len(view(t, rec).Categories) != 1 {
		t.Errorf("read: %d %s", rec.Code, rec.Body)
	}
	writes := [][3]string{
		{"POST", root + "/grade-categories", `{"name":"TP","weight":1}`},
		{"PUT", root + "/grade-categories/" + cat, `{"name":"Examen","weight":2}`},
		{"PUT", root + "/grade-categories/order", `{"ids":["` + cat + `"]}`},
		{"DELETE", root + "/grade-categories/" + cat, ""},
		{"PUT", root + "/grading", `{"pass_mark":12,"rattrapage_rule":"best_of_two","final_rounding":0.25,"grade_release":"manual"}`},
	}
	refused := func(why string) {
		t.Helper()
		for _, req := range writes {
			if rec := f.do(req[0], req[1], req[2], w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
				t.Errorf("%s %s (%s): %d %s", req[0], req[1], why, rec.Code, rec.Body)
			}
		}
	}
	refused("archived class")
	// An archived org makes its classes read-only too.
	ctx := context.Background()
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET archived_at = NULL, purge_at = NULL WHERE id = $1`, class); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE orgs SET archived_at = now() WHERE id = $1`, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	refused("archived org")
}
