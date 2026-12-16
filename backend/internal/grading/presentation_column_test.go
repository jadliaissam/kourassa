package grading_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/presentations"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// newPresFixture: the gradebook's routes and the presentations' on one mux.
func newPresFixture(t *testing.T) *bookFixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, authn)
	counted, queries := testdb.Counting(t, api)
	f := &bookFixture{queries: queries, now: time.Now().UTC()}
	f.svc = grading.New(counted).WithClock(func() time.Time { return f.now })
	f.svc.Routes(reg)
	presentations.New(api).Routes(reg)
	f.fixture = fixture{h: mux, owner: owner, api: api, w: authztest.NewWorld(t, authn, owner)}
	f.org = f.w.A.Org.ID
	f.class = f.class2(t)
	return f
}

func pres(t *testing.T, rec *httptest.ResponseRecorder, want int) presentations.Presentation {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("want %d, got %d %s", want, rec.Code, rec.Body)
	}
	var v struct{ Presentation presentations.Presentation }
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %s: %v", rec.Body, err)
	}
	return v.Presentation
}

// colCells reads the gradebook: column col's view and its cells by member.
func (f *bookFixture) colCells(t *testing.T, col uuid.UUID) (*grading.BookColumnView, map[uuid.UUID]grading.Cell) {
	t.Helper()
	v, _ := f.read(t)
	for j, c := range v.Columns {
		if c.ID == col {
			cells := map[uuid.UUID]grading.Cell{}
			for _, r := range v.Students {
				cells[r.MemberID] = r.Cells[j]
			}
			return &v.Columns[j], cells
		}
	}
	return nil, nil
}

// TestPresentationColumn (PR-T05): a presentation feeds a gradebook column;
// its cells come from the marks; the column's own rules; unlinking.
func TestPresentationColumn(t *testing.T) {
	f := newPresFixture(t)
	w := f.w
	amina, bilal, chaima := f.member(t, "Amina", "active"), f.member(t, "Bilal", "active"), f.member(t, "Chaima", "active")
	dave, _, daveC := f.memberOf(t, f.class, "Dave", "active")
	base := "/app/classes/" + f.class.String() + "/presentations"

	p1 := pres(t, f.do("POST", base, `{"title":"Les index"}`, w.ProfA), http.StatusCreated)
	pp1 := base + "/" + p1.ID.String()
	pres(t, f.do("PUT", pp1+"/assignees", fmt.Sprintf(`{"member_ids":[%q,%q]}`, amina, bilal), w.ProfA), http.StatusOK)
	p1 = pres(t, f.do("PUT", pp1+"/categories", `{"categories":[{"name":"Fond","max_points":12},{"name":"Forme","max_points":8}]}`, w.ProfA), http.StatusOK)
	fond, forme := p1.Categories[0].ID, p1.Categories[1].ID

	// Not linked: no gradebook column.
	if p1.Gradebook != nil {
		t.Fatalf("linked at creation: %+v", p1.Gradebook)
	}
	// A new column: validation, then linked.
	if rec := f.do("PUT", pp1+"/gradebook", `{"title":"  "}`, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_title" {
		t.Errorf("empty title: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", pp1+"/gradebook", fmt.Sprintf(`{"category_id":%q}`, uuid.New()), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_category" {
		t.Errorf("unknown category: %d %s", rec.Code, rec.Body)
	}
	cc := f.category(t, "Oral", 30, 0)
	p1 = pres(t, f.do("PUT", pp1+"/gradebook", fmt.Sprintf(`{"title":"Exposés","category_id":%q}`, cc), w.ProfA), http.StatusOK)
	if g := p1.Gradebook; g == nil || g.Title != "Exposés" || g.CategoryID == nil || *g.CategoryID != cc || g.Presentations != 1 || g.FinalAt != nil || g.PublishedAt != nil {
		t.Fatalf("linked: %+v", p1.Gradebook)
	}
	col := p1.Gradebook.ColumnID
	// The same column again: nothing changes.
	if p := pres(t, f.do("PUT", pp1+"/gradebook", fmt.Sprintf(`{"column_id":%q}`, col), w.ProfA), http.StatusOK); p.Gradebook.ColumnID != col {
		t.Errorf("same column: %+v", p.Gradebook)
	}

	view, cells := f.colCells(t, col)
	if view == nil || !view.Presentation || view.Kind != grading.KindManual || view.MaxPoints != 20 || view.ClosesAt != nil {
		t.Fatalf("column: %+v", view)
	}
	if c := cells[amina]; c.Status != grading.Pending || c.Outside || c.ToGrade {
		t.Errorf("amina, nothing marked: %+v", c)
	}
	if c := cells[chaima]; c.Status != grading.Pending || !c.Outside {
		t.Errorf("chaima, not assigned: %+v", c)
	}

	// Marks: Amina complete (16/20), Bilal half; once done, Bilal is to grade.
	pres(t, f.do("PUT", pp1+"/marks", fmt.Sprintf(`{"marks":[{"member_id":%q,"category_id":%q,"value":10},{"member_id":%q,"category_id":%q,"value":6},{"member_id":%q,"category_id":%q,"value":9}]}`,
		amina, fond, amina, forme, bilal, fond), w.ProfA), http.StatusOK)
	_, cells = f.colCells(t, col)
	if c := cells[amina]; !cellIs(c, grading.Graded, 16) || c.Points == nil || *c.Points != 16 {
		t.Errorf("amina: %+v", c)
	}
	if c := cells[bilal]; c.Status != grading.Pending || c.ToGrade {
		t.Errorf("bilal before done: %+v", c)
	}
	pres(t, f.do("PUT", pp1+"/status", `{"status":"done"}`, w.ProfA), http.StatusOK)
	if _, cells = f.colCells(t, col); !cells[bilal].ToGrade {
		t.Errorf("bilal after done: %+v", cells[bilal])
	}

	// A second presentation into the same column: the mean of the two.
	p2 := pres(t, f.do("POST", base, `{"title":"Le hachage"}`, w.ProfA), http.StatusCreated)
	pp2 := base + "/" + p2.ID.String()
	pres(t, f.do("PUT", pp2+"/assignees", fmt.Sprintf(`{"member_ids":[%q,%q]}`, amina, chaima), w.ProfA), http.StatusOK)
	p2 = pres(t, f.do("PUT", pp2+"/categories", `{"categories":[{"name":"Tout","max_points":10}]}`, w.ProfA), http.StatusOK)
	tout := p2.Categories[0].ID
	pres(t, f.do("PUT", pp2+"/marks", fmt.Sprintf(`{"marks":[{"member_id":%q,"category_id":%q,"value":7},{"member_id":%q,"category_id":%q,"value":5}]}`,
		amina, tout, chaima, tout), w.ProfA), http.StatusOK)
	other := f.manual(t, nil, 20, nil)
	if rec := f.do("PUT", pp2+"/gradebook", fmt.Sprintf(`{"column_id":%q}`, other), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_column" {
		t.Errorf("an ordinary column: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", pp2+"/gradebook", fmt.Sprintf(`{"column_id":%q}`, uuid.New()), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_column" {
		t.Errorf("an unknown column: %d %s", rec.Code, rec.Body)
	}
	p2 = pres(t, f.do("PUT", pp2+"/gradebook", fmt.Sprintf(`{"column_id":%q}`, col), w.ProfA), http.StatusOK)
	if p2.Gradebook == nil || p2.Gradebook.Presentations != 2 {
		t.Fatalf("second link: %+v", p2.Gradebook)
	}
	_, cells = f.colCells(t, col)
	if !cellIs(cells[amina], grading.Graded, 15) || !cellIs(cells[chaima], grading.Graded, 10) || cells[chaima].Outside || !cells[bilal].ToGrade || !cells[dave].Outside {
		t.Errorf("two presentations: amina %+v chaima %+v bilal %+v dave %+v", cells[amina], cells[chaima], cells[bilal], cells[dave])
	}

	// The gradebook's own rules: no typed cell, 20 points and no date.
	if rec := f.do("PUT", f.gradePath(col, amina), `{"value": 12}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "presentation_column" {
		t.Errorf("typed cell: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", f.cols()+"/"+col.String(), `{"title":"Exposés","max_points":10}`, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "presentation_column" {
		t.Errorf("10 points: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", f.cols()+"/"+col.String(), `{"title":"Exposés","max_points":20,"closes_at":"2027-01-01T00:00:00Z"}`, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "presentation_column" {
		t.Errorf("a date: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", f.cols()+"/"+col.String(), fmt.Sprintf(`{"title":"Oraux","max_points":20,"category_id":%q}`, cc), w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("renamed: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", f.overridePath(col, bilal), `{"value": 18, "reason": "rattrapé à l'oral"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("override: %d %s", rec.Code, rec.Body)
	}
	if _, cells = f.colCells(t, col); !cellIs(cells[bilal], grading.Graded, 18) || !cells[bilal].Overridden {
		t.Errorf("bilal overridden: %+v", cells[bilal])
	}

	// The student's view: published, Dave (assigned to none) does not see it.
	if rec := f.do("POST", f.path()+"/publish", `{"assessment_ids": ["`+col.String()+`"]}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	rec := f.do("GET", f.gradesPath(), "", daveC)
	var mine grading.StudentGradesView
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &mine) != nil {
		t.Fatalf("dave's grades: %d %s", rec.Code, rec.Body)
	}
	for _, c := range mine.Columns {
		if c.ID == col {
			t.Errorf("dave sees the column: %+v", c)
		}
	}
	if p := pres(t, f.do("GET", pp1, "", w.ProfA), http.StatusOK); p.Gradebook == nil || p.Gradebook.PublishedAt == nil || p.Gradebook.Title != "Oraux" {
		t.Errorf("published link: %+v", p.Gradebook)
	}

	// Unlinking: the column stays while another presentation feeds it, then
	// is refused while it holds an override.
	if p := pres(t, f.do("DELETE", pp2+"/gradebook", "", w.ProfA), http.StatusOK); p.Gradebook != nil {
		t.Errorf("unlinked: %+v", p.Gradebook)
	}
	if v, _ := f.colCells(t, col); v == nil {
		t.Fatal("column gone with p1 still on it")
	}
	if rec := f.do("DELETE", pp1+"/gradebook", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "has_grades" {
		t.Errorf("held: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", f.overridePath(col, bilal), "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("override removed: %d %s", rec.Code, rec.Body)
	}
	pres(t, f.do("DELETE", pp1+"/gradebook", "", w.ProfA), http.StatusOK)
	if v, _ := f.colCells(t, col); v != nil {
		t.Errorf("column left: %+v", v)
	}
	// Not linked: nothing changes.
	pres(t, f.do("DELETE", pp1+"/gradebook", "", w.ProfA), http.StatusOK)

	// Moving to a new column deletes the old one; deleting a presentation
	// keeps a column that holds an override, as an ordinary column.
	first := pres(t, f.do("PUT", pp1+"/gradebook", `{}`, w.ProfA), http.StatusOK).Gradebook.ColumnID
	if g := pres(t, f.do("PUT", pp1+"/gradebook", `{"title":"Oral 2"}`, w.ProfA), http.StatusOK).Gradebook; g.ColumnID == first || g.Title != "Oral 2" {
		t.Errorf("moved: %+v", g)
	}
	if v, _ := f.colCells(t, first); v != nil {
		t.Errorf("old column left: %+v", v)
	}
	kept := pres(t, f.do("GET", pp1, "", w.ProfA), http.StatusOK).Gradebook.ColumnID
	if rec := f.do("PUT", f.overridePath(kept, amina), `{"value": 12, "reason": "x"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("override: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", pp1, "", w.ProfA); rec.Code != http.StatusNoContent && rec.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if v, cells := f.colCells(t, kept); v == nil || v.Presentation || !cellIs(cells[amina], grading.Graded, 12) || cells[dave].Outside {
		t.Errorf("kept column: %+v %+v", v, cells)
	}

	// Another org's professor and a student reach none of it.
	if rec := f.do("PUT", pp2+"/gradebook", `{}`, w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another org: %d", rec.Code)
	}
	if rec := f.do("PUT", pp2+"/gradebook", `{}`, w.StudentAC); rec.Code != http.StatusForbidden {
		t.Errorf("a student: %d", rec.Code)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action IN ('presentation.gradebook_linked', 'presentation.gradebook_unlinked')`); n < 5 {
		t.Errorf("%d audit rows", n)
	}
}
