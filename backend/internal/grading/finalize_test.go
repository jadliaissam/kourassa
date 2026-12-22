package grading_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/grading"
)

// Final grades apart from their publication (GF-T01): the engine, the
// student's view and the routes.

// TestProvisionalEngine: a provisional column counts in nothing, whatever
// its publication; a provisional rattrapage replaces nothing.
func TestProvisionalEngine(t *testing.T) {
	two := []grading.BookStudent{{MemberID: student, Name: "Amina", Status: "active"}, {MemberID: student2, Name: "Bilal", Status: "active"}}
	cols := []grading.BookColumn{manual(10, &catA, 20, nil), manual(11, &catA, 20, nil), ratt(12, 10, 20), manual(13, &catB, 20, nil)}
	f := grading.Facts{Grades: map[grading.CellKey]float64{
		key(10, student): 6, key(11, student): 2, key(12, student): 18, key(13, student): 10,
		key(10, student2): 8, key(11, student2): 12,
	}}
	// Everything final: Amina's CC is (18 + 2) / 2 = 10 with the rattrapage.
	b := grading.Compute(grading.DefaultConfig(), cats(1, 1), cols, two, f, bookNow)
	if !same(b.Students[0].Averages[0], 10) || !same(b.Students[0].Final, 10) {
		t.Fatalf("all final: %+v", b.Students[0])
	}
	at := func(b grading.Book, n int) int {
		for j, c := range b.Columns {
			if c.ID == bid(n) {
				return j
			}
		}
		t.Fatalf("no column %d", n)
		return -1
	}
	// Column 11 provisional: shown, counted in nothing; its numbers are its own.
	cols[1].Provisional = true
	b = grading.Compute(grading.DefaultConfig(), cats(1, 1), cols, two, f, bookNow)
	j := at(b, 11)
	if !cellIs(b.Students[0].Cells[j], grading.Graded, 2) || !same(b.Students[0].Averages[0], 18) || !same(b.Students[0].Final, 14) {
		t.Errorf("a provisional column: %+v", b.Students[0])
	}
	if b.Columns[j].Graded != 2 || !same(b.Columns[j].Mean, 7) || b.Columns[j].Excluded || b.Summary.Provisional != 1 {
		t.Errorf("the provisional column's numbers: %+v %+v", b.Columns[j], b.Summary)
	}
	// The rattrapage provisional too: the exam counts for its own grade.
	cols[2].Provisional = true
	b = grading.Compute(grading.DefaultConfig(), cats(1, 1), cols, two, f, bookNow)
	if b.Students[0].Cells[at(b, 10)].Counts != nil || !same(b.Students[0].Averages[0], 6) || !same(b.Students[0].Final, 8) || b.Summary.Provisional != 2 {
		t.Errorf("a provisional rattrapage: %+v", b.Students[0])
	}
	// The exam provisional, its rattrapage final: the exam counts in nothing.
	cols[0].Provisional, cols[1].Provisional, cols[2].Provisional = true, false, false
	b = grading.Compute(grading.DefaultConfig(), cats(1, 1), cols, two, f, bookNow)
	if b.Students[0].Cells[at(b, 10)].Counts != nil || !same(b.Students[0].Averages[0], 2) || !same(b.Students[1].Final, 12) {
		t.Errorf("a provisional exam: %+v", b.Students)
	}
	// Drop-lowest: a provisional column neither competes nor is dropped.
	cols = []grading.BookColumn{manual(10, &catA, 20, nil), manual(11, &catA, 20, nil), manual(14, &catA, 20, nil)}
	cols[1].Provisional = true
	f.Grades[key(14, student)] = 16
	dc := cats(1)
	dc[0].DropLowest = 1
	b = grading.Compute(grading.DefaultConfig(), dc, cols, two, f, bookNow)
	if b.Students[0].Cells[1].Dropped || !b.Students[0].Cells[0].Dropped || !same(b.Students[0].Averages[0], 16) {
		t.Errorf("drop-lowest with a provisional column: %+v", b.Students[0])
	}
}

// TestProvisionalStudentView: students see published columns only; a
// published provisional column is flagged and counts in nothing; a final
// draft holds the final back.
func TestProvisionalStudentView(t *testing.T) {
	two := []grading.BookStudent{{MemberID: student, Name: "Amina", Status: "active"}, {MemberID: student2, Name: "Bilal", Status: "active"}}
	pub := bookNow
	cols := []grading.BookColumn{manual(10, &catA, 20, nil), manual(11, &catA, 20, nil)}
	f := grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 14, key(11, student): 4}}
	cols[0].PublishedAt = &pub
	// 11 final and a draft: hidden, and it holds the final back.
	b := grading.Compute(grading.DefaultConfig(), cats(1), cols, two, f, bookNow)
	v, ok := grading.StudentGrades(b, student)
	if !ok || len(v.Columns) != 1 || v.FinalReady || v.Final != nil || v.Categories[0].Complete || v.Categories[0].Average != nil {
		t.Errorf("a final draft: %+v", v)
	}
	// 11 provisional and a draft: hidden, holds nothing back.
	cols[1].Provisional = true
	b = grading.Compute(grading.DefaultConfig(), cats(1), cols, two, f, bookNow)
	if v, _ = grading.StudentGrades(b, student); len(v.Columns) != 1 || !v.FinalReady || !same(v.Final, 14) || v.Columns[0].Provisional {
		t.Errorf("a provisional draft: %+v", v)
	}
	// 11 provisional and published: shown, flagged, counted in nothing.
	cols[1].PublishedAt = &pub
	b = grading.Compute(grading.DefaultConfig(), cats(1), cols, two, f, bookNow)
	if v, _ = grading.StudentGrades(b, student); len(v.Columns) != 2 || !v.Columns[1].Provisional || !same(v.Columns[1].Cell.Value, 4) || !same(v.Final, 14) {
		t.Errorf("a provisional published column: %+v", v)
	}
}

// TestFinalizeRoutes: finalize and unfinalize, independent of publishing.
func TestFinalizeRoutes(t *testing.T) {
	f := newBookFixture(t)
	w := f.w
	cat := f.category(t, "Examen", 1, 0)
	amina := f.member(t, "Amina", "active")
	other := f.manual(t, &cat, 20, nil)
	f.grade(t, other, amina, 10)

	// A column created through the API starts provisional.
	v := bookOf(t, f.do("POST", f.cols(), fmt.Sprintf(`{"title": "Écrit", "category_id": %q, "max_points": 20}`, cat), w.ProfA), http.StatusCreated)
	var col grading.BookColumnView
	for _, c := range v.Columns {
		if c.ID != other {
			col = c
		}
	}
	if col.FinalAt != nil || col.PublishedAt != nil || v.Summary.Provisional != 1 {
		t.Fatalf("a new column: %+v %+v", col, v.Summary)
	}
	cellOf(t, f.do("PUT", f.gradePath(col.ID, amina), `{"value": 20}`, w.ProfA))
	if b, _ := f.read(t); !same(b.Students[0].Final, 10) {
		t.Errorf("a provisional column counted: %+v", b.Students[0])
	}

	path := func(op string) string { return f.path() + "/" + op }
	ids := fmt.Sprintf(`{"assessment_ids": [%q]}`, col.ID)
	for name, body := range map[string]string{
		"nothing":     `{}`,
		"both":        fmt.Sprintf(`{"assessment_ids": [%q], "all": true}`, col.ID),
		"unknown":     fmt.Sprintf(`{"assessment_ids": [%q]}`, f.class),
		"all, undone": `{"all": true}`,
	} {
		op := "finalize"
		if name == "all, undone" {
			op = "unfinalize"
		}
		if rec := f.do("POST", path(op), body, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_columns" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := f.do("POST", path("finalize"), ids, w.StudentAC); rec.Code != http.StatusForbidden {
		t.Errorf("a student: %d", rec.Code)
	}
	if rec := f.do("POST", path("finalize"), ids, w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another professor: %d", rec.Code)
	}

	// Final, not published: the professor's final counts it, students see nothing.
	rec := f.do("POST", path("finalize"), ids, w.ProfA)
	b := bookOf(t, rec, http.StatusOK)
	if !same(b.Students[0].Final, 15) || f.audits(t, "gradebook.finalized") != 1 {
		t.Errorf("finalized: %+v", b.Students[0])
	}
	for _, c := range b.Columns {
		if c.ID == col.ID && (c.FinalAt == nil || c.PublishedAt != nil) {
			t.Errorf("finalized column: %+v", c)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM grade_publications WHERE class_id = $1`, f.class); n != 0 {
		t.Errorf("finalizing published something: %d", n)
	}
	// The same again changes nothing.
	f.do("POST", path("finalize"), ids, w.ProfA)
	if f.audits(t, "gradebook.finalized") != 1 {
		t.Error("finalized twice")
	}

	// Published, then taken back to provisional: still published.
	f.publishColumn(t, col.ID)
	b = bookOf(t, f.do("POST", path("unfinalize"), ids, w.ProfA), http.StatusOK)
	if !same(b.Students[0].Final, 10) || f.audits(t, "gradebook.unfinalized") != 1 {
		t.Errorf("unfinalized: %+v", b.Students[0])
	}
	for _, c := range b.Columns {
		if c.ID == col.ID && (c.FinalAt != nil || c.PublishedAt == nil) {
			t.Errorf("unfinalized column: %+v", c)
		}
	}
	// All: every provisional column of the class.
	b = bookOf(t, f.do("POST", path("finalize"), `{"all": true}`, w.ProfA), http.StatusOK)
	if b.Summary.Provisional != 0 || !same(b.Students[0].Final, 15) {
		t.Errorf("all finalized: %+v", b.Summary)
	}

	// Work waiting for a grade: refused unless confirmed.
	f.exec(t, `UPDATE assessments SET grades_final_at = NULL WHERE id = $1`, col.ID)
	f.exec(t, `INSERT INTO assignments (assessment_id, org_id, class_id, state) VALUES ($1, $2, $3, 'open')`, col.ID, f.org, f.class)
	bilal := f.member(t, "Bilal", "active")
	f.exec(t, `INSERT INTO assignment_submissions (id, org_id, class_id, assessment_id, member_id, rev, created_at, updated_at) VALUES (gen_random_uuid(), $1, $2, $3, $4, 1, $5, $5)`,
		f.org, f.class, col.ID, bilal, f.now.Add(-time.Hour))
	if rec := f.do("POST", path("finalize"), ids, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "ungraded_work" {
		t.Errorf("ungraded work: %d %s", rec.Code, rec.Body)
	}
	bookOf(t, f.do("POST", path("finalize"), fmt.Sprintf(`{"assessment_ids": [%q], "confirm_ungraded": true}`, col.ID), w.ProfA), http.StatusOK)
}
