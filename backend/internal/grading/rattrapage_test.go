package grading_test

import (
	"fmt"
	"math"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
)

// Rattrapage (M3-T15): a manual column that replaces another one, combined
// with it by the class's rule.

// ratt is the rattrapage column n of column of, over max points.
func ratt(n, of int, max float64) grading.BookColumn {
	c := manual(n, nil, max, nil)
	id := bid(of)
	c.Replaces = &id
	return c
}

func TestRattrapageRule(t *testing.T) {
	v := func(x float64) *float64 { return &x }
	for _, tc := range []struct {
		rule string
		exam *float64
		ratt float64
		want float64
	}{
		{grading.BestOfTwo, v(8), 12, 12},
		{grading.BestOfTwo, v(8), 5, 8},
		{grading.BestOfTwo, v(0), 0, 0},
		{grading.BestOfTwo, nil, 5, 5},
		{grading.ReplaceExam, v(8), 12, 12},
		{grading.ReplaceExam, v(8), 5, 5},
		{grading.ReplaceExam, v(15), 0, 0},
		{grading.ReplaceExam, nil, 14, 14},
		{grading.CappedAtPass, v(8), 15, 10},
		{grading.CappedAtPass, v(8), 9, 9},
		{grading.CappedAtPass, v(8), 5, 8},
		{grading.CappedAtPass, v(12), 18, 12},
		{grading.CappedAtPass, v(10), 10, 10},
		{grading.CappedAtPass, nil, 16, 10},
		{grading.CappedAtPass, nil, 7, 7},
		// An unknown rule is the default one.
		{"", v(8), 12, 12},
	} {
		cfg := grading.Config{Scale: 20, PassMark: 10, RattrapageRule: tc.rule}
		if got := cfg.Rattrapage(tc.exam, tc.ratt); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("%s exam %v rattrapage %v: %v, want %v", tc.rule, deref(tc.exam), tc.ratt, got, tc.want)
		}
	}
	// The cap is the class's own pass mark.
	cfg := grading.Config{Scale: 20, PassMark: 12, RattrapageRule: grading.CappedAtPass}
	if got := cfg.Rattrapage(v(8), 15); got != 12 {
		t.Errorf("capped at the class's pass mark: %v", got)
	}
}

// TestGradebookRattrapage: one student's line with an exam (column 10, in
// category A with a second column 11) and its rattrapage (column 12), under
// each rule. Columns come out as exam, rattrapage, the other one.
func TestGradebookRattrapage(t *testing.T) {
	past := at(-time.Hour)
	rules := []string{grading.BestOfTwo, grading.ReplaceExam, grading.CappedAtPass}
	type want struct {
		counts float64 // what the exam counts for (null: its own value, or nothing)
		avg    float64 // category A's average (null: none)
	}
	for _, tc := range []struct {
		name  string
		exam  grading.BookColumn
		facts grading.Facts
		// exam's own cell
		status string
		value  float64
		// by rule, in the order of rules
		want [3]want
	}{
		{name: "no rattrapage grade: the exam stands", exam: manual(10, &catA, 20, nil),
			facts:  grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 8, key(11, student): 14}},
			status: "graded", value: 8, want: [3]want{{null, 11}, {null, 11}, {null, 11}}},
		{name: "a better rattrapage", exam: manual(10, &catA, 20, nil),
			facts:  grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 8, key(11, student): 14, key(12, student): 16}},
			status: "graded", value: 8, want: [3]want{{16, 15}, {16, 15}, {10, 12}}},
		{name: "a lower rattrapage", exam: manual(10, &catA, 20, nil),
			facts:  grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 8, key(11, student): 14, key(12, student): 4}},
			status: "graded", value: 8, want: [3]want{{8, 11}, {4, 9}, {8, 11}}},
		{name: "a rattrapage under the pass mark, above the exam", exam: manual(10, &catA, 20, nil),
			facts:  grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 6, key(11, student): 14, key(12, student): 9}},
			status: "graded", value: 6, want: [3]want{{9, 11.5}, {9, 11.5}, {9, 11.5}}},
		{name: "an exam already above the pass mark", exam: manual(10, &catA, 20, nil),
			facts:  grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 13, key(11, student): 14, key(12, student): 18}},
			status: "graded", value: 13, want: [3]want{{18, 16}, {18, 16}, {13, 13.5}}},
		{name: "an exam over 40: 16 / 40 is 8", exam: manual(10, &catA, 40, nil),
			facts:  grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 16, key(11, student): 14, key(12, student): 12}},
			status: "graded", value: 8, want: [3]want{{12, 13}, {12, 13}, {10, 12}}},
		{name: "a missing exam (0) and a rattrapage", exam: manual(10, &catA, 20, past),
			facts:  grading.Facts{Grades: map[grading.CellKey]float64{key(11, student): 14, key(12, student): 12}},
			status: "missing", value: 0, want: [3]want{{12, 13}, {12, 13}, {10, 12}}},
		{name: "no exam grade yet: the rattrapage alone", exam: manual(10, &catA, 20, nil),
			facts:  grading.Facts{Grades: map[grading.CellKey]float64{key(11, student): 14, key(12, student): 12}},
			status: "pending", value: null, want: [3]want{{12, 13}, {12, 13}, {10, 12}}},
		{name: "excused from the exam, then a rattrapage", exam: manual(10, &catA, 20, nil),
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 3, key(11, student): 14, key(12, student): 12},
				Overrides: map[grading.CellKey]grading.Override{key(10, student): {Excused: true, Reason: "r"}}},
			status: "excused", value: null, want: [3]want{{12, 13}, {12, 13}, {10, 12}}},
		{name: "excused from the rattrapage: as without one", exam: manual(10, &catA, 20, nil),
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 8, key(11, student): 14, key(12, student): 16},
				Overrides: map[grading.CellKey]grading.Override{key(12, student): {Excused: true, Reason: "r"}}},
			status: "graded", value: 8, want: [3]want{{null, 11}, {null, 11}, {null, 11}}},
		{name: "an overridden exam and an overridden rattrapage", exam: manual(10, &catA, 20, nil),
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 2, key(11, student): 14},
				Overrides: map[grading.CellKey]grading.Override{key(10, student): {Value: 8, Reason: "r"}, key(12, student): {Value: 16, Reason: "r"}}},
			status: "graded", value: 8, want: [3]want{{16, 15}, {16, 15}, {10, 12}}},
		{name: "the rattrapage of a quiz", exam: quiz(10, &catA, "best", 0, time.Hour),
			facts: grading.Facts{Attempts: map[grading.CellKey]grading.Attempts{key(10, student): scored(7)},
				Grades: map[grading.CellKey]float64{key(11, student): 14, key(12, student): 11}},
			status: "graded", value: 7, want: [3]want{{11, 12.5}, {11, 12.5}, {10, 12}}},
	} {
		for i, rule := range rules {
			t.Run(tc.name+", "+rule, func(t *testing.T) {
				cfg := grading.Config{Scale: 20, PassMark: 10, RattrapageRule: rule}
				cols := []grading.BookColumn{ratt(12, 10, 20), manual(11, &catA, 20, nil), tc.exam}
				b := grading.Compute(cfg, cats(1), cols, one(student), tc.facts, bookNow)
				if len(b.Columns) != 3 || b.Columns[0].ID != bid(10) || b.Columns[1].ID != bid(12) || b.Columns[2].ID != bid(11) {
					t.Fatalf("columns: %+v", b.Columns)
				}
				// The rattrapage is listed under the exam's category and names it.
				if c := b.Columns[1]; c.ReplacesID == nil || *c.ReplacesID != bid(10) || c.CategoryID == nil || *c.CategoryID != catA || b.Columns[0].ReplacesID != nil {
					t.Errorf("the rattrapage column: %+v", c)
				}
				row := b.Students[0]
				exam, r := row.Cells[0], row.Cells[1]
				if exam.Status != tc.status || !same(exam.Value, tc.value) {
					t.Errorf("the exam's own cell: %s %v, want %s %v", exam.Status, deref(exam.Value), tc.status, tc.value)
				}
				if !same(exam.Counts, tc.want[i].counts) {
					t.Errorf("counts %v, want %v", deref(exam.Counts), tc.want[i].counts)
				}
				if r.Counts != nil || r.Status == grading.Missing {
					t.Errorf("the rattrapage's cell: %+v", r)
				}
				if !same(row.Averages[0], tc.want[i].avg) || !same(row.Final, tc.want[i].avg) {
					t.Errorf("average %v final %v, want %v", deref(row.Averages[0]), deref(row.Final), tc.want[i].avg)
				}
			})
		}
	}
}

// TestGradebookRattrapageShape: what a rattrapage column is in the book
// beyond one student's numbers.
func TestGradebookRattrapageShape(t *testing.T) {
	two := []grading.BookStudent{{MemberID: student, Name: "Amina", Status: "active"}, {MemberID: student2, Name: "Bilal", Status: "active"}}
	cfg := grading.DefaultConfig()

	// Only the rattrapage, nothing in the exam or elsewhere: it counts alone.
	b := grading.Compute(cfg, cats(1), []grading.BookColumn{manual(10, &catA, 20, at(time.Hour)), ratt(12, 10, 20)}, two,
		grading.Facts{Grades: map[grading.CellKey]float64{key(12, student): 11}}, bookNow)
	if a, bl := b.Students[0], b.Students[1]; !same(a.Final, 11) || !same(a.Cells[0].Counts, 11) || bl.Final != nil || bl.Cells[1].Status != grading.Pending {
		t.Errorf("a rattrapage alone: %+v / %+v", a, bl)
	}
	// The rattrapage is on its own scale: 15 / 30 is 10.
	b = grading.Compute(cfg, cats(1), []grading.BookColumn{manual(10, &catA, 40, nil), ratt(12, 10, 30)}, one(student),
		grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 12, key(12, student): 15}}, bookNow)
	if c := b.Students[0].Cells; !same(c[0].Value, 6) || !same(c[1].Value, 10) || !same(c[1].Points, 15) || !same(c[0].Counts, 10) {
		t.Errorf("own scales: %+v", c)
	}
	// The columns' own numbers are their own grades, not the combined ones.
	b = grading.Compute(cfg, cats(1), []grading.BookColumn{manual(10, &catA, 20, nil), ratt(12, 10, 20)}, two,
		grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 6, key(10, student2): 12, key(12, student): 14}}, bookNow)
	if e, r := b.Columns[0], b.Columns[1]; e.Graded != 2 || !same(e.Mean, 9) || r.Graded != 1 || !same(r.Mean, 14) {
		t.Errorf("column numbers: %+v / %+v", e, r)
	}
	if !same(b.Students[0].Final, 14) || !same(b.Students[1].Final, 12) || b.Students[1].Cells[0].Counts != nil {
		t.Errorf("finals: %+v", b.Students)
	}
	// An exam without a category: its rattrapage sits with it, and neither counts.
	b = grading.Compute(cfg, cats(1), []grading.BookColumn{manual(9, &catA, 20, nil), ratt(12, 10, 20), manual(10, nil, 20, nil)}, one(student),
		grading.Facts{Grades: map[grading.CellKey]float64{key(9, student): 10, key(10, student): 5, key(12, student): 15}}, bookNow)
	if b.Columns[1].ID != bid(10) || b.Columns[2].ID != bid(12) || b.Columns[2].CategoryID != nil || !same(b.Students[0].Final, 10) {
		t.Errorf("without a category: %+v, final %v", b.Columns, deref(b.Students[0].Final))
	}
	// A rattrapage whose column is not listed (a draft quiz), or that points
	// at another rattrapage: an ordinary column without a category.
	draft := quiz(10, &catA, "best", 0, time.Hour)
	draft.State = "draft"
	b = grading.Compute(cfg, cats(1), []grading.BookColumn{draft, ratt(12, 10, 20), ratt(13, 12, 20), manual(11, &catA, 20, nil)}, one(student),
		grading.Facts{Grades: map[grading.CellKey]float64{key(11, student): 9, key(12, student): 15, key(13, student): 18}}, bookNow)
	if len(b.Columns) != 3 || b.Columns[0].ID != bid(11) || b.Columns[1].CategoryID != nil || b.Columns[1].ReplacesID != nil || !same(b.Students[0].Final, 9) {
		t.Errorf("an orphan rattrapage: %+v, final %v", b.Columns, deref(b.Students[0].Final))
	}
	for _, c := range b.Students[0].Cells {
		if c.Counts != nil {
			t.Errorf("an orphan counted: %+v", c)
		}
	}
}

// TestRattrapageColumns: the routes. A rattrapage column is created for a
// manual column or a closed quiz, once; it has no category and no date; what
// it replaces never changes; the replaced column is not deleted before it;
// the gradebook combines them by the class's rule.
func TestRattrapageColumns(t *testing.T) {
	f := newBookFixture(t)
	w := f.w
	cat := f.category(t, "Examens", 1, 0)
	amina, bilal := f.member(t, "Amina", "active"), f.member(t, "Bilal", "active")
	exam := f.manual(t, &cat, 40, nil)
	closed := f.quiz(t, nil, "scheduled", "best", 0, f.now.Add(-time.Hour))
	open := f.quiz(t, nil, "scheduled", "best", 0, f.now.Add(time.Hour))
	draft := f.quiz(t, nil, "draft", "best", 0, f.now)
	body := func(of uuid.UUID, extra string) string {
		return fmt.Sprintf(`{"title": "Rattrapage", "max_points": 20, "replaces_id": %q%s}`, of, extra)
	}
	for name, b := range map[string]string{
		"an open quiz":      body(open, ""),
		"a draft quiz":      body(draft, ""),
		"an unknown column": body(uuid.New(), ""),
		"with a category":   body(exam, fmt.Sprintf(`, "category_id": %q`, cat)),
		"with a date":       body(exam, `, "closes_at": "2026-06-01T00:00:00Z"`),
	} {
		if rec := f.do("POST", f.cols(), b, w.ProfA); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	v := bookOf(t, f.do("POST", f.cols(), body(exam, ""), w.ProfA), http.StatusCreated)
	// exam, its rattrapage, then the quizzes.
	if len(v.Columns) != 4 || v.Columns[0].ID != exam || v.Columns[1].ReplacesID == nil || *v.Columns[1].ReplacesID != exam ||
		v.Columns[1].CategoryID == nil || *v.Columns[1].CategoryID != cat || v.Columns[1].Kind != "manual" {
		t.Fatalf("created: %+v", v.Columns)
	}
	r := v.Columns[1].ID
	if v.Columns[1].FinalAt != nil {
		t.Errorf("a new rattrapage column is final: %+v", v.Columns[1])
	}
	// Added to the gradebook: its grades replace the exam's from now on.
	bookOf(t, f.do("POST", f.path()+"/finalize", fmt.Sprintf(`{"assessment_ids": [%q]}`, r), w.ProfA), http.StatusOK)
	if f.audits(t, "gradebook.column_created") != 1 {
		t.Error("creation not audited")
	}
	if rec := f.do("POST", f.cols(), body(exam, ""), w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "rattrapage_exists" {
		t.Errorf("a second rattrapage: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", f.cols(), body(r, ""), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_replaces" {
		t.Errorf("the rattrapage of a rattrapage: %d %s", rec.Code, rec.Body)
	}
	// A closed quiz has one too.
	bookOf(t, f.do("POST", f.cols(), body(closed, ""), w.ProfA), http.StatusCreated)

	// Amina: 12 / 40 at the exam (6), 14 at the rattrapage. Bilal: 30 / 40, no rattrapage.
	cellOf(t, f.do("PUT", f.gradePath(exam, amina), `{"value": 12}`, w.ProfA))
	cellOf(t, f.do("PUT", f.gradePath(exam, bilal), `{"value": 30}`, w.ProfA))
	cv := cellOf(t, f.do("PUT", f.gradePath(r, amina), `{"value": 14}`, w.ProfA))
	if c := cv.Student.Cells[0]; !cellIs(c, grading.Graded, 6) || !same(c.Counts, 14) || !same(cv.Student.Final, 14) || !same(cv.Student.Averages[0], 14) {
		t.Fatalf("best of two: %+v", cv.Student)
	}
	if c := cv.Student.Cells[1]; !cellIs(c, grading.Graded, 14) || c.Counts != nil || cv.Column.ID != r || cv.Column.Graded != 1 {
		t.Fatalf("the rattrapage's cell: %+v %+v", c, cv.Column)
	}
	// Every student takes a rattrapage grade, also one above the pass mark.
	if cv = cellOf(t, f.do("PUT", f.gradePath(r, bilal), `{"value": 9}`, w.ProfA)); !same(cv.Student.Final, 15) || !same(cv.Student.Cells[0].Counts, 15) {
		t.Fatalf("a lower rattrapage, best of two: %+v", cv.Student)
	}
	// The class's rule decides: read again under each.
	for rule, want := range map[string][2]float64{"best_of_two": {14, 15}, "replace_exam": {14, 9}, "capped_at_pass": {10, 15}} {
		rec := f.do("PUT", "/app/classes/"+f.class.String()+"/grading", fmt.Sprintf(`{"pass_mark": 10, "rattrapage_rule": %q, "final_rounding": 0, "grade_release": "manual"}`, rule), w.ProfA)
		if rec.Code != http.StatusOK {
			t.Fatalf("rule %s: %d %s", rule, rec.Code, rec.Body)
		}
		book, took := f.read(t)
		if took > maxBookQueries {
			t.Errorf("%d statements", took)
		}
		if !same(book.Students[0].Final, want[0]) || !same(book.Students[1].Final, want[1]) || book.Rules.RattrapageRule != rule {
			t.Errorf("%s: finals %v and %v, want %v", rule, deref(book.Students[0].Final), deref(book.Students[1].Final), want)
		}
	}
	// An excusal from the rattrapage: as without one.
	if cv = cellOf(t, f.do("PUT", f.overridePath(r, bilal), `{"excused": true, "reason": "r"}`, w.ProfA)); !same(cv.Student.Final, 15) || cv.Student.Cells[0].Counts != nil {
		t.Errorf("excused from the rattrapage: %+v", cv.Student)
	}

	// Its title and points change; a category, a date or another column do not come.
	upd := f.cols() + "/" + r.String()
	if rec := f.do("PUT", upd, fmt.Sprintf(`{"title": "R", "max_points": 20, "category_id": %q}`, cat), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_rattrapage" {
		t.Errorf("a category on a rattrapage: %d %s", rec.Code, rec.Body)
	}
	v = bookOf(t, f.do("PUT", upd, fmt.Sprintf(`{"title": "Rattrapage écrit", "max_points": 40, "replaces_id": %q}`, closed), w.ProfA), http.StatusOK)
	if c := v.Columns[1]; c.Title != "Rattrapage écrit" || c.MaxPoints != 40 || c.ReplacesID == nil || *c.ReplacesID != exam {
		t.Errorf("updated: %+v", c)
	}
	// The app role cannot move the link either.
	ctx := t.Context()
	prof := db.Scope{AccountID: w.A.Professor.ID, OrgID: w.A.Org.ID, Role: db.RoleProfessor}
	if err := db.InTx(ctx, f.api, prof, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE assessments SET replaces_assessment_id = NULL WHERE id = $1`, r)
		return err
	}); err == nil {
		t.Error("the app role changed what a rattrapage replaces")
	}

	// The exam is not deleted before its rattrapage.
	if rec := f.do("DELETE", f.cols()+"/"+exam.String(), "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "has_rattrapage" {
		t.Errorf("deleting the exam: %d %s", rec.Code, rec.Body)
	}
	bookOf(t, f.do("DELETE", upd, "", w.ProfA), http.StatusOK)
	v = bookOf(t, f.do("DELETE", f.cols()+"/"+exam.String(), "", w.ProfA), http.StatusOK)
	if len(v.Columns) != 3 {
		t.Errorf("after both deletes: %+v", v.Columns)
	}

	// The database's own checks.
	other := f.manual(t, &cat, 20, nil)
	ins := `INSERT INTO assessments (id, org_id, class_id, kind, title, replaces_assessment_id, category_id, closes_at) VALUES (gen_random_uuid(), $1, $2, $3, 'x', $4, $5, $6)`
	for name, args := range map[string][]any{
		"a quiz as a rattrapage":       {f.org, f.class, "quiz", other, nil, nil},
		"a rattrapage with a category": {f.org, f.class, "manual", other, cat, nil},
		"a rattrapage with a date":     {f.org, f.class, "manual", other, nil, f.now},
		"a second rattrapage":          {f.org, f.class, "manual", closed, nil, nil},
		"an unknown column":            {f.org, f.class, "manual", uuid.New(), nil, nil},
	} {
		if _, err := f.owner.Exec(ctx, ins, args...); err == nil {
			t.Errorf("%s: stored", name)
		}
	}
	// What the checks refuse is otherwise fine.
	if _, err := f.owner.Exec(ctx, ins, f.org, f.class, "manual", other, nil, nil); err != nil {
		t.Errorf("a plain rattrapage: %v", err)
	}
}
