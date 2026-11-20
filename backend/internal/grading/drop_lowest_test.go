package grading_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/grading"
)

// Drop-lowest per category (M10-T05): docs/specs/grading.md.

// dropBook computes a one-category book where manual columns 10, 11, ... carry
// the grades (over 20); a negative grade is no grade (past the date: missing).
func dropBook(t *testing.T, drop int, grades ...float64) grading.Book {
	t.Helper()
	past := bookNow.Add(-time.Hour)
	cs := cats(1)
	cs[0].DropLowest = drop
	cols := make([]grading.BookColumn, len(grades))
	f := grading.Facts{Grades: map[grading.CellKey]float64{}}
	for i, g := range grades {
		cols[i] = manual(10+i, &catA, 20, &past)
		if g >= 0 {
			f.Grades[key(10+i, student)] = g
		}
	}
	return grading.Compute(grading.DefaultConfig(), cs, cols, one(student), f, bookNow)
}

func droppedOf(b grading.Book) []bool {
	out := make([]bool, len(b.Columns))
	for j := range out {
		out[j] = b.Students[0].Cells[j].Dropped
	}
	return out
}

func checkDrop(t *testing.T, b grading.Book, dropped []bool, avg float64) {
	t.Helper()
	got := droppedOf(b)
	for j := range dropped {
		if got[j] != dropped[j] {
			t.Errorf("dropped = %v, want %v", got, dropped)
			break
		}
	}
	row := b.Students[0]
	if !same(row.Averages[0], avg) || !same(row.Final, avg) {
		t.Errorf("average %v final %v, want %v", row.Averages[0], row.Final, avg)
	}
}

func TestDropLowest(t *testing.T) {
	// Off by default: nothing dropped.
	checkDrop(t, dropBook(t, 0, 4, 10, 16), []bool{false, false, false}, 10)
	// N = 1: the lowest leaves; the average is over the other two.
	checkDrop(t, dropBook(t, 1, 10, 4, 16), []bool{false, true, false}, 13)
	// N = 2: only the best stays.
	checkDrop(t, dropBook(t, 2, 10, 4, 16, 8), []bool{false, true, false, true}, 13)
	// A missing cell counts as 0 and is the one dropped.
	checkDrop(t, dropBook(t, 1, 10, -1, 16), []bool{false, true, false}, 13)
	// Ties: the earlier column goes first.
	checkDrop(t, dropBook(t, 1, 8, 8, 14), []bool{true, false, false}, 11)
	checkDrop(t, dropBook(t, 2, 8, 8, 8, 14), []bool{true, true, false, false}, 11)
	// The cap: all cells would drop, one counts (the last of equals).
	checkDrop(t, dropBook(t, 5, 6, 12, 9), []bool{true, false, true}, 12)
	checkDrop(t, dropBook(t, 3, 7), []bool{false}, 7)
	// A dropped cell keeps its value.
	if v := dropBook(t, 1, 10, 4, 16).Students[0].Cells[1].Value; v == nil || *v != 4 {
		t.Errorf("a dropped cell's value: %v", v)
	}
}

// Excused and pending cells are never counted nor dropped.
func TestDropLowestExcusedPending(t *testing.T) {
	past, future := bookNow.Add(-time.Hour), bookNow.Add(time.Hour)
	cs := cats(1)
	cs[0].DropLowest = 1
	cols := []grading.BookColumn{manual(10, &catA, 20, &past), manual(11, &catA, 20, &past), manual(12, &catA, 20, &future), manual(13, &catA, 20, &past)}
	f := grading.Facts{
		Grades: map[grading.CellKey]float64{key(10, student): 12, key(11, student): 2, key(13, student): 18},
		// 11 is excused: its 2 is left out whatever the drop; 12 is pending.
		Overrides: map[grading.CellKey]grading.Override{key(11, student): {Excused: true, Reason: "r"}},
	}
	b := grading.Compute(grading.DefaultConfig(), cs, cols, one(student), f, bookNow)
	got := droppedOf(b)
	// Counted: 10 (12) and 13 (18): the lowest of the two, column 10, goes.
	if want := []bool{true, false, false, false}; got[0] != want[0] || got[1] || got[2] || got[3] {
		t.Errorf("dropped = %v", got)
	}
	if avg := b.Students[0].Averages[0]; !same(avg, 18) {
		t.Errorf("average %v, want 18", avg)
	}
	// Only an excused or pending cell besides one counted: nothing to drop.
	f.Grades = map[grading.CellKey]float64{key(10, student): 12}
	b = grading.Compute(grading.DefaultConfig(), cs, cols[:3], one(student), f, bookNow)
	if got := droppedOf(b); got[0] || got[1] || got[2] || !same(b.Students[0].Averages[0], 12) {
		t.Errorf("one counted cell: %v %v", got, b.Students[0].Averages[0])
	}
}

// A rattrapage's counts is what is compared, not the exam's own grade.
func TestDropLowestRattrapage(t *testing.T) {
	past := bookNow.Add(-time.Hour)
	cs := cats(1)
	cs[0].DropLowest = 1
	exam, ratt := manual(10, &catA, 20, &past), manual(11, nil, 20, &past)
	exam.CreatedAt = bookNow.Add(time.Minute)
	r := bid(10)
	ratt.Replaces = &r
	cols := []grading.BookColumn{exam, ratt, manual(12, &catA, 20, &past), manual(13, &catA, 20, &past)}
	f := grading.Facts{Grades: map[grading.CellKey]float64{
		key(10, student): 4, key(11, student): 16, key(12, student): 10, key(13, student): 8}}
	b := grading.Compute(grading.DefaultConfig(), cs, cols, one(student), f, bookNow)
	byID := map[uuid.UUID]grading.Cell{}
	for j, c := range b.Columns {
		byID[c.ID] = b.Students[0].Cells[j]
	}
	if c := byID[bid(10)]; c.Counts == nil || *c.Counts != 16 || c.Dropped {
		t.Fatalf("exam: counts %v dropped %v", c.Counts, c.Dropped)
	}
	if byID[bid(11)].Dropped || byID[bid(12)].Dropped || !byID[bid(13)].Dropped {
		t.Errorf("dropped: ratt %v, 12 %v, 13 %v", byID[bid(11)].Dropped, byID[bid(12)].Dropped, byID[bid(13)].Dropped)
	}
	if avg := b.Students[0].Averages[0]; !same(avg, 13) {
		t.Errorf("average %v, want 13 (16 and 10)", avg)
	}
}

// Each student drops their own cells.
func TestDropLowestPerStudent(t *testing.T) {
	past := bookNow.Add(-time.Hour)
	cs := cats(1)
	cs[0].DropLowest = 1
	cols := []grading.BookColumn{manual(10, &catA, 20, &past), manual(11, &catA, 20, &past)}
	f := grading.Facts{Grades: map[grading.CellKey]float64{
		key(10, student): 5, key(11, student): 15, key(10, student2): 15, key(11, student2): 5}}
	students := []grading.BookStudent{{MemberID: student, Name: "A", Status: "active"}, {MemberID: student2, Name: "B", Status: "active"}}
	b := grading.Compute(grading.DefaultConfig(), cs, cols, students, f, bookNow)
	a, c := b.Students[0], b.Students[1]
	if !a.Cells[0].Dropped || a.Cells[1].Dropped || c.Cells[0].Dropped || !c.Cells[1].Dropped || !same(a.Averages[0], 15) || !same(c.Averages[0], 15) {
		t.Errorf("rows: %+v %+v", a, c)
	}
	// The book's column statistics are over the graded cells, drops or not.
	if m := b.Columns[0].Mean; m == nil || *m != 10 {
		t.Errorf("mean: %v", m)
	}
}

// The category's drop_lowest through the API: kept within the category's
// columns less one, read back, audited, and carried by the book.
func TestCategoryDropLowestAPI(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class := f.class(t, w.A.Org.ID, w.A.Professor.ID)
	root := "/app/classes/" + class.String()
	cats := root + "/grade-categories"
	rec := f.do("POST", cats, `{"name":"CC","weight":1,"drop_lowest":0}`, w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatal(rec.Body)
	}
	if v := view(t, rec); v.Categories[0].DropLowest != 0 {
		t.Fatalf("default: %+v", v.Categories[0])
	}
	cat := view(t, rec).Categories[0].ID.String()
	// A new category has no column: 1 is refused, as is a negative or absurd one.
	if rec := f.do("POST", cats, `{"name":"X","weight":1,"drop_lowest":1}`, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_drop_lowest" {
		t.Errorf("create with 1: %d %s", rec.Code, rec.Body)
	}
	for _, body := range []string{`{"name":"CC","weight":1,"drop_lowest":-1}`, `{"name":"CC","weight":1,"drop_lowest":100000}`, `{"name":"CC","weight":1,"drop_lowest":1}`} {
		if rec := f.do("PUT", cats+"/"+cat, body, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_drop_lowest" {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
	// With one column, still 0 only; with two, 1 fits and 2 does not.
	col := func() {
		if rec := f.do("POST", root+"/gradebook/columns", `{"title":"TP","category_id":"`+cat+`","max_points":20}`, w.ProfA); rec.Code != http.StatusCreated {
			t.Fatalf("column: %d %s", rec.Code, rec.Body)
		}
	}
	col()
	if rec := f.do("PUT", cats+"/"+cat, `{"name":"CC","weight":1,"drop_lowest":1}`, w.ProfA); rec.Code != http.StatusBadRequest {
		t.Errorf("one column, drop 1: %d", rec.Code)
	}
	col()
	if rec := f.do("PUT", cats+"/"+cat, `{"name":"CC","weight":1,"drop_lowest":2}`, w.ProfA); rec.Code != http.StatusBadRequest {
		t.Errorf("two columns, drop 2: %d", rec.Code)
	}
	rec = f.do("PUT", cats+"/"+cat, `{"name":"CC","weight":1,"drop_lowest":1}`, w.ProfA)
	if rec.Code != http.StatusOK || view(t, rec).Categories[0].DropLowest != 1 {
		t.Fatalf("two columns, drop 1: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", root+"/grading", "", w.ProfA); view(t, rec).Categories[0].DropLowest != 1 {
		t.Errorf("read back: %s", rec.Body)
	}
	// Only the drop changed: a change is audited, a repeat is not.
	f.do("PUT", cats+"/"+cat, `{"name":"CC","weight":1,"drop_lowest":1}`, w.ProfA)
	if n := f.audits(t, "class.grade_category_updated"); n != 1 {
		t.Errorf("%d update audits, want 1", n)
	}
	// Absent keeps the stored value; a stale one (the columns went since)
	// never blocks a rename or a reweigh, only a change of the value is checked.
	rec = f.do("PUT", cats+"/"+cat, `{"name":"CC","weight":2}`, w.ProfA)
	if rec.Code != http.StatusOK || view(t, rec).Categories[0].DropLowest != 1 {
		t.Fatalf("absent drop_lowest: %d %s", rec.Code, rec.Body)
	}
	if _, err := f.owner.Exec(context.Background(), `DELETE FROM assessments WHERE category_id = $1`, cat); err != nil {
		t.Fatal(err)
	}
	rec = f.do("PUT", cats+"/"+cat, `{"name":"CC2","weight":2,"drop_lowest":1}`, w.ProfA)
	if rec.Code != http.StatusOK || view(t, rec).Categories[0].DropLowest != 1 || view(t, rec).Categories[0].Name != "CC2" {
		t.Fatalf("stale unchanged value: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", cats+"/"+cat, `{"name":"CC2","weight":2,"drop_lowest":2}`, w.ProfA); rec.Code != http.StatusBadRequest {
		t.Errorf("a changed value is checked: %d", rec.Code)
	}
	// The book carries it.
	rec = f.do("GET", root+"/gradebook", "", w.ProfA)
	var book struct {
		Categories []struct {
			DropLowest int `json:"drop_lowest"`
		} `json:"categories"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &book); err != nil || len(book.Categories) != 1 || book.Categories[0].DropLowest != 1 {
		t.Errorf("book: %d %s", rec.Code, rec.Body)
	}
}
