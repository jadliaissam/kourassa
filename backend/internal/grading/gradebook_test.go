package grading_test

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/grading"
)

// The pure gradebook engine (M3-T13): every rule of docs/specs/gradebook.md.

var (
	bookNow  = time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	null     = math.NaN() // "no value" in the expectations below
	catA     = bid(101)
	catB     = bid(102)
	catC     = bid(103)
	student  = bid(1)
	student2 = bid(2)
)

func bid(n int) uuid.UUID { return uuid.UUID{0: byte(n >> 8), 1: byte(n), 15: 1} }

func at(d time.Duration) *time.Time { t := bookNow.Add(d); return &t }

func key(col int, member uuid.UUID) grading.CellKey {
	return grading.CellKey{Assessment: bid(col), Member: member}
}

// quiz is a published quiz, column n, created n minutes after the epoch of
// the test, whose window ended closes ago (negative: still open).
func quiz(n int, cat *uuid.UUID, policy string, rounding float64, closes time.Duration) grading.BookColumn {
	return grading.BookColumn{ID: bid(n), Kind: grading.KindQuiz, Title: "Q", CategoryID: cat, MaxPoints: 10, State: "scheduled",
		OpensAt: at(-48 * time.Hour), ClosesAt: at(-closes), Policy: policy, Rounding: rounding, CreatedAt: bookNow.Add(time.Duration(n) * time.Minute)}
}

// manual is a manual column n over max points; closes nil: no date.
func manual(n int, cat *uuid.UUID, max float64, closes *time.Time) grading.BookColumn {
	return grading.BookColumn{ID: bid(n), Kind: grading.KindManual, Title: "M", CategoryID: cat, MaxPoints: max, State: "draft",
		ClosesAt: closes, CreatedAt: bookNow.Add(time.Duration(n) * time.Minute)}
}

// labCol is a lab's column (M4-T07): a manual column over 20 points that
// names its lab; closes is the lab's end as LoadBook maps it (labDue).
func labCol(n int, cat *uuid.UUID, closes *time.Time) grading.BookColumn {
	c := manual(n, cat, 20, closes)
	lab := bid(900 + n)
	c.LabID = &lab
	return c
}

func scored(on20 ...float64) grading.Attempts { return grading.Attempts{On20: on20} }

type wantCell struct {
	status string
	value  float64 // null: none
}

func same(got *float64, want float64) bool {
	if math.IsNaN(want) {
		return got == nil
	}
	return got != nil && math.Abs(*got-want) < 1e-9
}

func one(m uuid.UUID) []grading.BookStudent {
	return []grading.BookStudent{{MemberID: m, Name: "Amina", Status: "active"}}
}

func cats(weights ...float64) []grading.BookCategory {
	ids := []uuid.UUID{catA, catB, catC}
	out := make([]grading.BookCategory, len(weights))
	for i, w := range weights {
		out[i] = grading.BookCategory{ID: ids[i], Name: string(rune('A' + i)), Weight: w, Position: int32(i)}
	}
	return out
}

// TestGradebookRules: one student's line under each rule.
func TestGradebookRules(t *testing.T) {
	past, future := at(-time.Hour), at(time.Hour)
	hour := time.Hour
	for _, tc := range []struct {
		name  string
		cfg   grading.Config
		cats  []grading.BookCategory
		cols  []grading.BookColumn
		facts grading.Facts
		cells []wantCell
		avgs  []float64
		// final and rounded: null when the student has no counted cell.
		final, rounded float64
		passed         bool
	}{
		// Quiz cells: the policy over the scored attempts, then the quiz's rounding.
		{name: "quiz best", cats: cats(1), cols: []grading.BookColumn{quiz(10, &catA, "best", 0, hour)},
			facts: grading.Facts{Attempts: map[grading.CellKey]grading.Attempts{key(10, student): scored(10, 15, 12)}},
			cells: []wantCell{{"graded", 15}}, avgs: []float64{15}, final: 15, rounded: 15, passed: true},
		{name: "quiz last", cats: cats(1), cols: []grading.BookColumn{quiz(10, &catA, "last", 0, hour)},
			facts: grading.Facts{Attempts: map[grading.CellKey]grading.Attempts{key(10, student): scored(10, 15, 12)}},
			cells: []wantCell{{"graded", 12}}, avgs: []float64{12}, final: 12, rounded: 12, passed: true},
		{name: "quiz average, two decimals", cats: cats(1), cols: []grading.BookColumn{quiz(10, &catA, "average", 0, hour)},
			facts: grading.Facts{Attempts: map[grading.CellKey]grading.Attempts{key(10, student): scored(10, 15, 12)}},
			cells: []wantCell{{"graded", 12.33}}, avgs: []float64{12.33}, final: 12.33, rounded: 12.33, passed: true},
		{name: "quiz rounded to the quarter", cats: cats(1), cols: []grading.BookColumn{quiz(10, &catA, "average", 0.25, hour)},
			facts: grading.Facts{Attempts: map[grading.CellKey]grading.Attempts{key(10, student): scored(10, 15, 12)}},
			cells: []wantCell{{"graded", 12.25}}, avgs: []float64{12.25}, final: 12.25, rounded: 12.25, passed: true},
		{name: "quiz rounded to the half", cats: cats(1), cols: []grading.BookColumn{quiz(10, &catA, "average", 0.5, hour)},
			facts: grading.Facts{Attempts: map[grading.CellKey]grading.Attempts{key(10, student): scored(10, 15, 12)}},
			cells: []wantCell{{"graded", 12.5}}, avgs: []float64{12.5}, final: 12.5, rounded: 12.5, passed: true},
		{name: "quiz rounded to the point", cats: cats(1), cols: []grading.BookColumn{quiz(10, &catA, "average", 1, hour)},
			facts: grading.Facts{Attempts: map[grading.CellKey]grading.Attempts{key(10, student): scored(10, 15, 12)}},
			cells: []wantCell{{"graded", 12}}, avgs: []float64{12}, final: 12, rounded: 12, passed: true},
		{name: "quiz: a scored attempt counts while a later one runs", cats: cats(1), cols: []grading.BookColumn{quiz(10, &catA, "last", 0, -hour)},
			facts: grading.Facts{Attempts: map[grading.CellKey]grading.Attempts{key(10, student): {On20: []float64{9}, Unfinished: true}}},
			cells: []wantCell{{"graded", 9}}, avgs: []float64{9}, final: 9, rounded: 9, passed: false},

		// Manual cells: the grade over the column's points.
		{name: "manual scaled to 20", cats: cats(1), cols: []grading.BookColumn{manual(10, &catA, 40, nil), manual(11, &catA, 10, nil)},
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 30, key(11, student): 7}},
			cells: []wantCell{{"graded", 15}, {"graded", 14}}, avgs: []float64{14.5}, final: 14.5, rounded: 14.5, passed: true},
		{name: "manual: thirds stay exact", cats: cats(1), cols: []grading.BookColumn{manual(10, &catA, 3, nil), manual(11, &catA, 3, nil)},
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 1, key(11, student): 2}},
			cells: []wantCell{{"graded", 6.666667}, {"graded", 13.333333}}, avgs: []float64{10}, final: 10, rounded: 10, passed: true},
		{name: "manual over 0 points is 0", cats: cats(1), cols: []grading.BookColumn{manual(10, &catA, 0, nil)},
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 0}},
			cells: []wantCell{{"graded", 0}}, avgs: []float64{0}, final: 0, rounded: 0, passed: false},

		// Overrides.
		{name: "override on a quiz is on 20", cats: cats(1), cols: []grading.BookColumn{quiz(10, &catA, "best", 0, hour)},
			facts: grading.Facts{Attempts: map[grading.CellKey]grading.Attempts{key(10, student): scored(8)},
				Overrides: map[grading.CellKey]grading.Override{key(10, student): {Value: 12, Reason: "r"}}},
			cells: []wantCell{{"graded", 12}}, avgs: []float64{12}, final: 12, rounded: 12, passed: true},
		{name: "override on a quiz not taken", cats: cats(1), cols: []grading.BookColumn{quiz(10, &catA, "best", 0, -hour)},
			facts: grading.Facts{Overrides: map[grading.CellKey]grading.Override{key(10, student): {Value: 11, Reason: "r"}}},
			cells: []wantCell{{"graded", 11}}, avgs: []float64{11}, final: 11, rounded: 11, passed: true},
		{name: "override on a manual column is in its points", cats: cats(1), cols: []grading.BookColumn{manual(10, &catA, 40, nil)},
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 10},
				Overrides: map[grading.CellKey]grading.Override{key(10, student): {Value: 30, Reason: "r"}}},
			cells: []wantCell{{"graded", 15}}, avgs: []float64{15}, final: 15, rounded: 15, passed: true},
		{name: "override on a missing cell", cats: cats(1), cols: []grading.BookColumn{manual(10, &catA, 20, past)},
			facts: grading.Facts{Overrides: map[grading.CellKey]grading.Override{key(10, student): {Value: 13, Reason: "r"}}},
			cells: []wantCell{{"graded", 13}}, avgs: []float64{13}, final: 13, rounded: 13, passed: true},
		{name: "excused is left out", cats: cats(1), cols: []grading.BookColumn{quiz(10, &catA, "best", 0, hour), manual(11, &catA, 20, nil)},
			facts: grading.Facts{Attempts: map[grading.CellKey]grading.Attempts{key(10, student): scored(4)},
				Grades:    map[grading.CellKey]float64{key(11, student): 16},
				Overrides: map[grading.CellKey]grading.Override{key(10, student): {Excused: true, Reason: "malade"}}},
			cells: []wantCell{{"excused", null}, {"graded", 16}}, avgs: []float64{16}, final: 16, rounded: 16, passed: true},
		{name: "excused instead of missing", cats: cats(1), cols: []grading.BookColumn{quiz(10, &catA, "best", 0, hour), manual(11, &catA, 20, past)},
			facts: grading.Facts{Overrides: map[grading.CellKey]grading.Override{key(10, student): {Excused: true, Reason: "r"}, key(11, student): {Excused: true, Reason: "r"}}},
			cells: []wantCell{{"excused", null}, {"excused", null}}, avgs: []float64{null}, final: null, rounded: null},

		// Pending or missing: a quiz.
		{name: "quiz before its close: pending", cats: cats(1), cols: []grading.BookColumn{quiz(10, &catA, "best", 0, -hour)},
			cells: []wantCell{{"pending", null}}, avgs: []float64{null}, final: null, rounded: null},
		{name: "quiz at its close: missing", cats: cats(1), cols: []grading.BookColumn{quiz(10, &catA, "best", 0, 0)},
			cells: []wantCell{{"missing", 0}}, avgs: []float64{0}, final: 0, rounded: 0},
		{name: "quiz after its close: missing", cats: cats(1), cols: []grading.BookColumn{quiz(10, &catA, "best", 0, hour)},
			cells: []wantCell{{"missing", 0}}, avgs: []float64{0}, final: 0, rounded: 0},
		{name: "quiz closed, the student's extension still running: pending", cats: cats(1), cols: []grading.BookColumn{quiz(10, &catA, "best", 0, 5*time.Minute)},
			facts: grading.Facts{Extensions: map[grading.CellKey]time.Duration{key(10, student): 10 * time.Minute}},
			cells: []wantCell{{"pending", null}}, avgs: []float64{null}, final: null, rounded: null},
		{name: "quiz closed, the extension over: missing", cats: cats(1), cols: []grading.BookColumn{quiz(10, &catA, "best", 0, 10*time.Minute)},
			facts: grading.Facts{Extensions: map[grading.CellKey]time.Duration{key(10, student): 10 * time.Minute}},
			cells: []wantCell{{"missing", 0}}, avgs: []float64{0}, final: 0, rounded: 0},
		{name: "quiz closed, another student's extension: missing", cats: cats(1), cols: []grading.BookColumn{quiz(10, &catA, "best", 0, 5*time.Minute)},
			facts: grading.Facts{Extensions: map[grading.CellKey]time.Duration{key(10, student2): 10 * time.Minute}},
			cells: []wantCell{{"missing", 0}}, avgs: []float64{0}, final: 0, rounded: 0},
		{name: "quiz closed, an attempt in progress or not scored yet: pending", cats: cats(1), cols: []grading.BookColumn{quiz(10, &catA, "best", 0, hour)},
			facts: grading.Facts{Attempts: map[grading.CellKey]grading.Attempts{key(10, student): {Unfinished: true}}},
			cells: []wantCell{{"pending", null}}, avgs: []float64{null}, final: null, rounded: null},
		{name: "quiz closed by hand: missing", cats: cats(1), cols: []grading.BookColumn{func() grading.BookColumn {
			c := quiz(10, &catA, "best", 0, time.Minute) // the hand close moved closes_at to that instant
			c.State = "closed"
			return c
		}()},
			cells: []wantCell{{"missing", 0}}, avgs: []float64{0}, final: 0, rounded: 0},
		{name: "quiz closed by hand, an extension still running: pending", cats: cats(1), cols: []grading.BookColumn{func() grading.BookColumn {
			c := quiz(10, &catA, "best", 0, time.Minute)
			c.State = "closed"
			return c
		}()},
			facts: grading.Facts{Extensions: map[grading.CellKey]time.Duration{key(10, student): 5 * time.Minute}},
			cells: []wantCell{{"pending", null}}, avgs: []float64{null}, final: null, rounded: null},

		// Pending or missing: a manual column.
		{name: "manual without a date: pending", cats: cats(1), cols: []grading.BookColumn{manual(10, &catA, 20, nil)},
			cells: []wantCell{{"pending", null}}, avgs: []float64{null}, final: null, rounded: null},
		{name: "manual, its date to come: pending", cats: cats(1), cols: []grading.BookColumn{manual(10, &catA, 20, future)},
			cells: []wantCell{{"pending", null}}, avgs: []float64{null}, final: null, rounded: null},
		{name: "manual past its date: missing", cats: cats(1), cols: []grading.BookColumn{manual(10, &catA, 20, past)},
			cells: []wantCell{{"missing", 0}}, avgs: []float64{0}, final: 0, rounded: 0},
		{name: "manual: an extension is a quiz's matter", cats: cats(1), cols: []grading.BookColumn{manual(10, &catA, 20, past)},
			facts: grading.Facts{Extensions: map[grading.CellKey]time.Duration{key(10, student): 8 * time.Hour}},
			cells: []wantCell{{"missing", 0}}, avgs: []float64{0}, final: 0, rounded: 0},

		// An assignment's column (M5-T02b): submitted and not graded yet waits, past its date too.
		{name: "assignment submitted, past its date: pending", cats: cats(1), cols: []grading.BookColumn{manual(10, &catA, 20, past)},
			facts: grading.Facts{Submitted: map[grading.CellKey]bool{key(10, student): true}},
			cells: []wantCell{{"pending", null}}, avgs: []float64{null}, final: null, rounded: null},
		{name: "assignment submitted and graded", cats: cats(1), cols: []grading.BookColumn{manual(10, &catA, 20, past)},
			facts: grading.Facts{Submitted: map[grading.CellKey]bool{key(10, student): true}, Grades: map[grading.CellKey]float64{key(10, student): 13}},
			cells: []wantCell{{"graded", 13}}, avgs: []float64{13}, final: 13, rounded: 13, passed: true},

		// An assignment's extension (M5-T02c): the student's empty cell is not missing before it ends.
		{name: "assignment extended, past its date: pending", cats: cats(1), cols: []grading.BookColumn{manual(10, &catA, 20, past)},
			facts: grading.Facts{Until: map[grading.CellKey]time.Time{key(10, student): bookNow.Add(time.Minute)}},
			cells: []wantCell{{"pending", null}}, avgs: []float64{null}, final: null, rounded: null},
		{name: "assignment extension over: missing", cats: cats(1), cols: []grading.BookColumn{manual(10, &catA, 20, past)},
			facts: grading.Facts{Until: map[grading.CellKey]time.Time{key(10, student): bookNow}},
			cells: []wantCell{{"missing", 0}}, avgs: []float64{0}, final: 0, rounded: 0},
		{name: "assignment extended and graded", cats: cats(1), cols: []grading.BookColumn{manual(10, &catA, 20, past)},
			facts: grading.Facts{Until: map[grading.CellKey]time.Time{key(10, student): bookNow.Add(time.Minute)}, Grades: map[grading.CellKey]float64{key(10, student): 9}},
			cells: []wantCell{{"graded", 9}}, avgs: []float64{9}, final: 9, rounded: 9},

		// A lab's column (M4-T07): a manual column, its date the lab's end.
		{name: "lab column before the lab's end: pending", cats: cats(1), cols: []grading.BookColumn{labCol(10, &catA, future)},
			cells: []wantCell{{"pending", null}}, avgs: []float64{null}, final: null, rounded: null},
		{name: "lab column of a lab without an end: pending", cats: cats(1), cols: []grading.BookColumn{labCol(10, &catA, nil)},
			cells: []wantCell{{"pending", null}}, avgs: []float64{null}, final: null, rounded: null},
		{name: "lab column after the lab's end: missing", cats: cats(1), cols: []grading.BookColumn{labCol(10, &catA, past)},
			cells: []wantCell{{"missing", 0}}, avgs: []float64{0}, final: 0, rounded: 0},
		{name: "lab column graded on 20", cats: cats(1), cols: []grading.BookColumn{labCol(10, &catA, past)},
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 14.5}},
			cells: []wantCell{{"graded", 14.5}}, avgs: []float64{14.5}, final: 14.5, rounded: 14.5, passed: true},
		{name: "lab column overridden", cats: cats(1), cols: []grading.BookColumn{labCol(10, &catA, past)},
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 8},
				Overrides: map[grading.CellKey]grading.Override{key(10, student): {Value: 12, Reason: "r"}}},
			cells: []wantCell{{"graded", 12}}, avgs: []float64{12}, final: 12, rounded: 12, passed: true},
		{name: "lab column excused after its end", cats: cats(1), cols: []grading.BookColumn{labCol(10, &catA, past)},
			facts: grading.Facts{Overrides: map[grading.CellKey]grading.Override{key(10, student): {Excused: true, Reason: "r"}}},
			cells: []wantCell{{"excused", null}}, avgs: []float64{null}, final: null, rounded: null},
		{name: "lab column beside a manual one in the category", cats: cats(1), cols: []grading.BookColumn{manual(10, &catA, 40, nil), labCol(11, &catA, past)},
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 30, key(11, student): 11}},
			cells: []wantCell{{"graded", 15}, {"graded", 11}}, avgs: []float64{13}, final: 13, rounded: 13, passed: true},

		// Category averages and the final.
		{name: "category mean over graded and missing, pending out", cats: cats(1),
			cols:  []grading.BookColumn{manual(10, &catA, 20, nil), manual(11, &catA, 20, nil), manual(12, &catA, 20, past), manual(13, &catA, 20, future)},
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 10, key(11, student): 14}},
			cells: []wantCell{{"graded", 10}, {"graded", 14}, {"missing", 0}, {"pending", null}}, avgs: []float64{8}, final: 8, rounded: 8},
		{name: "two categories 40 / 60", cats: cats(40, 60), cols: []grading.BookColumn{manual(10, &catA, 20, nil), manual(11, &catB, 20, nil)},
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 10, key(11, student): 15}},
			cells: []wantCell{{"graded", 10}, {"graded", 15}}, avgs: []float64{10, 15}, final: 13, rounded: 13, passed: true},
		{name: "a category without a counted cell is left out", cats: cats(40, 60), cols: []grading.BookColumn{manual(10, &catA, 20, nil), manual(11, &catB, 20, nil)},
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 10}},
			cells: []wantCell{{"graded", 10}, {"pending", null}}, avgs: []float64{10, null}, final: 10, rounded: 10, passed: true},
		{name: "a category only excused is left out", cats: cats(40, 60), cols: []grading.BookColumn{manual(10, &catA, 20, nil), manual(11, &catB, 20, past)},
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 12},
				Overrides: map[grading.CellKey]grading.Override{key(11, student): {Excused: true, Reason: "r"}}},
			cells: []wantCell{{"graded", 12}, {"excused", null}}, avgs: []float64{12, null}, final: 12, rounded: 12, passed: true},
		{name: "weights as coefficients 1 / 2 / 1", cats: cats(1, 2, 1),
			cols:  []grading.BookColumn{manual(10, &catA, 20, nil), manual(11, &catB, 20, nil), manual(12, &catC, 20, nil)},
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 10, key(11, student): 14, key(12, student): 18}},
			cells: []wantCell{{"graded", 10}, {"graded", 14}, {"graded", 18}}, avgs: []float64{10, 14, 18}, final: 14, rounded: 14, passed: true},
		{name: "a column without a category is shown, not counted", cats: cats(1), cols: []grading.BookColumn{manual(10, &catA, 20, nil), manual(11, nil, 20, nil)},
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 10, key(11, student): 20}},
			cells: []wantCell{{"graded", 10}, {"graded", 20}}, avgs: []float64{10}, final: 10, rounded: 10, passed: true},
		{name: "only a column without a category: no final", cats: cats(1), cols: []grading.BookColumn{manual(11, nil, 20, nil)},
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(11, student): 20}},
			cells: []wantCell{{"graded", 20}}, avgs: []float64{null}, final: null, rounded: null},
		{name: "no category at all: no final", cols: []grading.BookColumn{manual(11, nil, 20, past)},
			cells: []wantCell{{"missing", 0}}, avgs: []float64{}, final: null, rounded: null},
		{name: "no counted cell: no final", cats: cats(1, 1), cols: []grading.BookColumn{manual(10, &catA, 20, nil), quiz(11, &catB, "best", 0, -hour)},
			cells: []wantCell{{"pending", null}, {"pending", null}}, avgs: []float64{null, null}, final: null, rounded: null},

		// The class's rounding of the final, and the pass mark on the rounded value.
		{name: "final 9.875 at two decimals: 9.88, failed", cfg: grading.Config{PassMark: 10, FinalRounding: 0}, cats: cats(1), cols: []grading.BookColumn{manual(10, &catA, 20, nil)},
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 9.875}},
			cells: []wantCell{{"graded", 9.875}}, avgs: []float64{9.875}, final: 9.875, rounded: 9.88, passed: false},
		{name: "final 9.875 at the quarter: 10, passed", cfg: grading.Config{PassMark: 10, FinalRounding: 0.25}, cats: cats(1), cols: []grading.BookColumn{manual(10, &catA, 20, nil)},
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 9.875}},
			cells: []wantCell{{"graded", 9.875}}, avgs: []float64{9.875}, final: 9.875, rounded: 10, passed: true},
		{name: "final 9.74 at the half: 9.5, failed", cfg: grading.Config{PassMark: 10, FinalRounding: 0.5}, cats: cats(1), cols: []grading.BookColumn{manual(10, &catA, 20, nil)},
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 9.74}},
			cells: []wantCell{{"graded", 9.74}}, avgs: []float64{9.74}, final: 9.74, rounded: 9.5, passed: false},
		{name: "final 9.75 at the half: 10, passed", cfg: grading.Config{PassMark: 10, FinalRounding: 0.5}, cats: cats(1), cols: []grading.BookColumn{manual(10, &catA, 20, nil)},
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 9.75}},
			cells: []wantCell{{"graded", 9.75}}, avgs: []float64{9.75}, final: 9.75, rounded: 10, passed: true},
		{name: "final 9.5 at the point: 10, passed", cfg: grading.Config{PassMark: 10, FinalRounding: 1}, cats: cats(1), cols: []grading.BookColumn{manual(10, &catA, 20, nil)},
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 9.5}},
			cells: []wantCell{{"graded", 9.5}}, avgs: []float64{9.5}, final: 9.5, rounded: 10, passed: true},
		{name: "final 9.49 at the point: 9, failed", cfg: grading.Config{PassMark: 10, FinalRounding: 1}, cats: cats(1), cols: []grading.BookColumn{manual(10, &catA, 20, nil)},
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 9.49}},
			cells: []wantCell{{"graded", 9.49}}, avgs: []float64{9.49}, final: 9.49, rounded: 9, passed: false},
		{name: "pass at the boundary: 9.995 is 10.00", cfg: grading.Config{PassMark: 10, FinalRounding: 0}, cats: cats(1), cols: []grading.BookColumn{manual(10, &catA, 20, nil)},
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 9.995}},
			cells: []wantCell{{"graded", 9.995}}, avgs: []float64{9.995}, final: 9.995, rounded: 10, passed: true},
		{name: "fail under the boundary: 9.994 is 9.99", cfg: grading.Config{PassMark: 10, FinalRounding: 0}, cats: cats(1), cols: []grading.BookColumn{manual(10, &catA, 20, nil)},
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 9.994}},
			cells: []wantCell{{"graded", 9.994}}, avgs: []float64{9.994}, final: 9.994, rounded: 9.99, passed: false},
		{name: "the class's own pass mark", cfg: grading.Config{PassMark: 12, FinalRounding: 0}, cats: cats(1), cols: []grading.BookColumn{manual(10, &catA, 20, nil)},
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 11.99}},
			cells: []wantCell{{"graded", 11.99}}, avgs: []float64{11.99}, final: 11.99, rounded: 11.99, passed: false},
		{name: "the final is rounded once, from the exact value", cfg: grading.Config{PassMark: 10, FinalRounding: 0.5}, cats: cats(1, 1),
			// 9.7 and 9.8 would each round to 10 at the half; their exact mean 9.75 rounds to 10, and 9.7 with 9.6 (9.65) to 9.5.
			cols:  []grading.BookColumn{manual(10, &catA, 20, nil), manual(11, &catB, 20, nil)},
			facts: grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 9.7, key(11, student): 9.6}},
			cells: []wantCell{{"graded", 9.7}, {"graded", 9.6}}, avgs: []float64{9.7, 9.6}, final: 9.65, rounded: 9.5, passed: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := tc.cfg
			if cfg.PassMark == 0 {
				cfg = grading.DefaultConfig()
			}
			b := grading.Compute(cfg, tc.cats, tc.cols, one(student), tc.facts, bookNow)
			if len(b.Students) != 1 || len(b.Columns) != len(tc.cells) {
				t.Fatalf("book: %d students, %d columns", len(b.Students), len(b.Columns))
			}
			row := b.Students[0]
			for i, want := range tc.cells {
				if got := row.Cells[i]; got.Status != want.status || !same(got.Value, want.value) {
					t.Errorf("cell %d: %s %v, want %s %v", i, got.Status, deref(got.Value), want.status, want.value)
				}
			}
			if len(row.Averages) != len(tc.avgs) {
				t.Fatalf("averages: %d, want %d", len(row.Averages), len(tc.avgs))
			}
			for i, want := range tc.avgs {
				if !same(row.Averages[i], want) {
					t.Errorf("average %d: %v, want %v", i, deref(row.Averages[i]), want)
				}
			}
			if !same(row.Final, tc.final) || !same(row.FinalRounded, tc.rounded) {
				t.Errorf("final %v rounded %v, want %v and %v", deref(row.Final), deref(row.FinalRounded), tc.final, tc.rounded)
			}
			if math.IsNaN(tc.final) != (row.Passed == nil) || (row.Passed != nil && *row.Passed != tc.passed) {
				t.Errorf("passed %v, want %v (final %v)", row.Passed, tc.passed, tc.final)
			}
		})
	}
}

func deref(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

// TestGradebookOverrideDetail: an overridden cell tells what it replaces.
func TestGradebookOverrideDetail(t *testing.T) {
	hour := time.Hour
	cols := []grading.BookColumn{
		quiz(10, &catA, "best", 0, hour),      // scored 8, overridden to 12
		quiz(11, &catA, "best", 0, -hour),     // nothing yet, overridden to 11
		manual(12, &catA, 40, nil),            // 10 / 40, overridden to 30 / 40
		manual(13, &catA, 40, at(-time.Hour)), // missing, excused
		manual(14, &catA, 40, nil),            // 30 / 40, no override
		quiz(15, &catA, "best", 0, hour),      // scored 6, excused
	}
	f := grading.Facts{
		Attempts: map[grading.CellKey]grading.Attempts{key(10, student): scored(8), key(15, student): scored(6)},
		Grades:   map[grading.CellKey]float64{key(12, student): 10, key(14, student): 30},
		Overrides: map[grading.CellKey]grading.Override{
			key(10, student): {Value: 12, Reason: "erreur de barème"},
			key(11, student): {Value: 11, Reason: "oral"},
			key(12, student): {Value: 30, Reason: "recompté"},
			key(13, student): {Excused: true, Reason: "certificat"},
			key(15, student): {Excused: true, Reason: "triche"},
		},
	}
	cells := grading.Compute(grading.DefaultConfig(), cats(1), cols, one(student), f, bookNow).Students[0].Cells
	for i, want := range []struct {
		status     string
		value, raw float64
		points     float64
		overridden bool
		reason     string
	}{
		{"graded", 12, 8, null, true, "erreur de barème"},
		{"graded", 11, null, null, true, "oral"},
		{"graded", 15, 5, 30, true, "recompté"},
		{"excused", null, 0, null, true, "certificat"},
		{"graded", 15, null, 30, false, ""},
		{"excused", null, 6, null, true, "triche"},
	} {
		got := cells[i]
		if got.Status != want.status || !same(got.Value, want.value) || !same(got.Raw, want.raw) || !same(got.Points, want.points) ||
			got.Overridden != want.overridden || got.Reason != want.reason {
			t.Errorf("cell %d: %+v (value %v raw %v points %v), want %+v", i, got, deref(got.Value), deref(got.Raw), deref(got.Points), want)
		}
	}
	// The JSON of a plain cell is small: no override fields.
	raw, _ := json.Marshal(cells[4])
	if string(raw) != `{"status":"graded","value":15,"points":30}` {
		t.Errorf("plain cell: %s", raw)
	}
}

// TestGradebookShape: which columns and students are listed, in which order,
// each student with their own normalization, and the columns' numbers.
func TestGradebookShape(t *testing.T) {
	hour := time.Hour
	draft := quiz(20, &catA, "best", 0, hour)
	draft.State = "draft"
	draft.OpensAt, draft.ClosesAt = nil, nil
	scheduled := quiz(24, &catA, "best", 0, -hour)
	scheduled.OpensAt = at(30 * time.Minute)
	cols := []grading.BookColumn{
		manual(25, nil, 20, nil),          // no category: last
		quiz(23, &catB, "best", 0, -hour), // category B (second), open
		draft,                             // not a column
		manual(22, &catA, 20, at(-time.Hour)),
		quiz(21, &catA, "best", 0, hour),
		scheduled,
	}
	// Categories given out of order: A is first by position.
	categories := []grading.BookCategory{{ID: catB, Name: "Examen", Weight: 60, Position: 1}, {ID: catA, Name: "CC", Weight: 40, Position: 0}}
	gone, waiting := bid(3), bid(4)
	students := []grading.BookStudent{
		{MemberID: student2, Name: "zineb", Status: "active"},
		{MemberID: gone, Name: "Bachir", Status: "removed"},
		{MemberID: waiting, Name: "Chafik", Status: "pending"},
		{MemberID: student, Name: "Amina", Status: "active"},
	}
	f := grading.Facts{
		Attempts: map[grading.CellKey]grading.Attempts{
			key(21, student): scored(12), key(21, student2): scored(16), key(21, gone): scored(20),
			key(23, student): scored(18),
			key(20, student): scored(20), // the draft's: ignored
		},
		Grades: map[grading.CellKey]float64{key(22, student): 8, key(25, student2): 5, key(22, gone): 20},
	}
	b := grading.Compute(grading.DefaultConfig(), categories, cols, students, f, bookNow)

	if len(b.Categories) != 2 || b.Categories[0].ID != catA || b.Categories[1].ID != catB || b.Categories[1].Weight != 60 {
		t.Fatalf("categories: %+v", b.Categories)
	}
	var order []uuid.UUID
	var states []string
	for _, c := range b.Columns {
		order = append(order, c.ID)
		states = append(states, c.State)
	}
	// Category A by creation (21, 22, 24), then B (23), then no category (25); the draft is out.
	wantOrder := []uuid.UUID{bid(21), bid(22), bid(24), bid(23), bid(25)}
	if len(order) != len(wantOrder) {
		t.Fatalf("columns: %v", order)
	}
	for i := range wantOrder {
		if order[i] != wantOrder[i] {
			t.Fatalf("column %d: %v, want %v", i, order[i], wantOrder[i])
		}
	}
	if got := strings.Join(states, ","); got != "closed,closed,scheduled,open,open" {
		t.Errorf("states: %s", got)
	}

	// Active members only, by name whatever the case.
	if len(b.Students) != 2 || b.Students[0].MemberID != student || b.Students[1].MemberID != student2 {
		t.Fatalf("students: %+v", b.Students)
	}
	amina, zineb := b.Students[0], b.Students[1]
	// Amina: CC (12 + 8) / 2 = 10, Examen 18: 0.4 × 10 + 0.6 × 18 = 14.8.
	if !same(amina.Averages[0], 10) || !same(amina.Averages[1], 18) || !same(amina.Final, 14.8) || !*amina.Passed {
		t.Errorf("amina: %v %v %v", deref(amina.Averages[0]), deref(amina.Averages[1]), deref(amina.Final))
	}
	// Zineb: CC (16 + 0 missing) / 2 = 8; nothing counted in Examen (open, pending): the final is CC alone.
	// Her 5 in the column without a category does not count.
	if !same(zineb.Averages[0], 8) || zineb.Averages[1] != nil || !same(zineb.Final, 8) || *zineb.Passed {
		t.Errorf("zineb: %v %v %v", deref(zineb.Averages[0]), zineb.Averages[1], deref(zineb.Final))
	}
	if got := zineb.Cells[1]; got.Status != "missing" || !same(got.Value, 0) {
		t.Errorf("zineb's missing cell: %+v", got)
	}
	// The columns' numbers: graded cells of the listed students only; a missing one is out.
	for i, want := range []struct {
		graded int
		mean   float64
	}{{2, 14}, {1, 8}, {0, null}, {1, 18}, {1, 5}} {
		if c := b.Columns[i]; c.Graded != want.graded || !same(c.Mean, want.mean) {
			t.Errorf("column %d: graded %d mean %v, want %+v", i, c.Graded, deref(c.Mean), want)
		}
	}

	// Nothing at all is an empty book with empty lists (never null).
	raw, _ := json.Marshal(grading.Compute(grading.DefaultConfig(), nil, nil, nil, grading.Facts{}, bookNow))
	if string(raw) != `{"categories":[],"columns":[],"students":[],"summary":{"students":0,"class_average":null,"with_final":0,"validated":0,"with_to_grade":0,"with_missing":0,"to_grade":0,"drafts":0,"ready":0,"provisional":0,"provisional_ready":0,"counted_categories":[]}}` {
		t.Errorf("empty book: %s", raw)
	}
}

// TestQuizScoreAndOn20: the parts the student's results share.
func TestQuizScoreAndOn20(t *testing.T) {
	if got := grading.On20(7.5, 10); got != 15 {
		t.Errorf("On20: %v", got)
	}
	if got := grading.On20(3, 0); got != 0 {
		t.Errorf("On20 over 0: %v", got)
	}
	if got := grading.QuizScore("best", nil, 0); got != 0 {
		t.Errorf("no attempt: %v", got)
	}
	// An unknown policy reads as last.
	if got := grading.QuizScore("", []float64{4, 6}, 0); got != 6 {
		t.Errorf("default policy: %v", got)
	}
}

// TestGradebookSize: 500 students × 60 columns compute well under a second
// (the bound is loose: a slow machine under -race still passes).
func TestGradebookSize(t *testing.T) {
	const students, columns = 500, 60
	categories := cats(1, 2, 1)
	ids := []uuid.UUID{catA, catB, catC}
	var cols []grading.BookColumn
	var members []grading.BookStudent
	f := grading.Facts{Attempts: map[grading.CellKey]grading.Attempts{}, Grades: map[grading.CellKey]float64{}, Overrides: map[grading.CellKey]grading.Override{}}
	for s := range students {
		members = append(members, grading.BookStudent{MemberID: bid(1000 + s), Name: "S" + bid(1000+s).String(), Status: "active"})
	}
	for c := range columns {
		cat := &ids[c%3]
		if c%2 == 0 {
			cols = append(cols, quiz(100+c, cat, "average", 0.25, time.Hour))
		} else {
			cols = append(cols, manual(100+c, cat, 40, nil))
		}
		for s := range students {
			k := grading.CellKey{Assessment: bid(100 + c), Member: bid(1000 + s)}
			if c%2 == 0 {
				f.Attempts[k] = scored(float64(s%21), float64((s+c)%21))
			} else {
				f.Grades[k] = float64((s * c) % 41)
			}
			if (s+c)%50 == 0 {
				f.Overrides[k] = grading.Override{Excused: true, Reason: "r"}
			}
		}
	}
	start := time.Now()
	b := grading.Compute(grading.DefaultConfig(), categories, cols, members, f, bookNow)
	took := time.Since(start)
	if len(b.Students) != students || len(b.Columns) != columns || len(b.Students[0].Cells) != columns || b.Students[0].Final == nil {
		t.Fatalf("book: %d × %d", len(b.Students), len(b.Columns))
	}
	if took > 2*time.Second {
		t.Errorf("500 × 60 took %v", took)
	}
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("500 × 60: computed in %v, %d KiB of JSON", took, len(raw)/1024)
}

// Work handed in and not graded (M5-T02d): the pending cell says so and its
// column counts it; a grade, an override, or nothing handed in: not.
func TestToGrade(t *testing.T) {
	catA := bid(100)
	past := bookNow.Add(-time.Hour)
	cols := []grading.BookColumn{manual(10, &catA, 20, &past), quiz(11, &catA, "best", 0, time.Hour), manual(12, &catA, 20, &past), manual(13, &catA, 20, &past), quiz(14, &catA, "best", 0, time.Hour), manual(15, &catA, 20, &past)}
	f := grading.Facts{
		// 10: submitted; 12: submitted and graded; 13: submitted and excused; 15: nothing.
		Submitted: map[grading.CellKey]bool{key(10, student): true, key(12, student): true, key(13, student): true},
		Grades:    map[grading.CellKey]float64{key(12, student): 12},
		Overrides: map[grading.CellKey]grading.Override{key(13, student): {Excused: true, Reason: "r"}},
		// 11: an attempt waiting for an essay's grade; 14: one in progress.
		Attempts: map[grading.CellKey]grading.Attempts{key(11, student): {Unfinished: true, Grading: true}, key(14, student): {Unfinished: true}},
	}
	b := grading.Compute(grading.DefaultConfig(), cats(1), cols, one(student), f, bookNow)
	if len(b.Columns) != 6 || len(b.Students) != 1 {
		t.Fatalf("book: %d columns, %d students", len(b.Columns), len(b.Students))
	}
	want := map[uuid.UUID]bool{bid(10): true, bid(11): true}
	for j, c := range b.Columns {
		cell := b.Students[0].Cells[j]
		if cell.ToGrade != want[c.ID] || (c.ToGrade == 1) != want[c.ID] {
			t.Errorf("column %s: cell %s to_grade %v, column %d, want %v", c.Title, cell.Status, cell.ToGrade, c.ToGrade, want[c.ID])
		}
		if cell.ToGrade && cell.Status != grading.Pending {
			t.Errorf("column %s: to grade and %s", c.Title, cell.Status)
		}
	}
}
