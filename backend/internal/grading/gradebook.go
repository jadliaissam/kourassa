package grading

// The gradebook engine (M3-T13): a class's grades computed from plain
// inputs, with no database here (gradebook_api.go loads them and serves the
// route). Every cell is on 20:
//   - a quiz cell is the student's result as their results endpoint shows it:
//     each scored attempt on 20, combined by the quiz's policy, rounded by
//     the quiz's rounding (QuizScore);
//   - a manual cell is the grade over the column's points;
//   - an override replaces the cell (on 20 for a quiz, in the column's
//     points for a manual column) or excuses it.
//
// A cell without a value is pending (left out) until its column is over for
// that student, then missing (it counts as 0). A category's average is the
// mean of the student's counted cells; the final is the categories' averages
// weighted by their shares over the categories where that student has a
// counted cell (Shares), kept exact, then rounded by the class's rule.
// Spec: docs/specs/gradebook.md.

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// A cell's status.
const (
	Graded  = "graded"  // it has a value
	Excused = "excused" // left out by the professor
	Missing = "missing" // nothing after the column is over: counts as 0
	Pending = "pending" // nothing yet, and not due: left out
)

// The kinds of column, and the stored states the engine reads.
const (
	KindQuiz    = "quiz"
	KindManual  = "manual"
	stateDraft  = "draft"
	stateClosed = "closed"
	memberLive  = "active"
)

// The scoring policies of a quiz.
const (
	PolicyBest    = "best"
	PolicyLast    = "last"
	PolicyAverage = "average"
)

// On20 puts points earned over a total on 20; a total of 0 gives 0.
func On20(points, total float64) float64 {
	if total <= 0 {
		return 0
	}
	return points / total * Scale
}

// QuizScore combines a student's scored attempts (each on 20, in order) by
// the quiz's policy (best, last, average), then rounds it by the quiz's
// rounding. The student's results (internal/attempts) and the gradebook
// share it.
func QuizScore(policy string, on20 []float64, rounding float64) float64 {
	if len(on20) == 0 {
		return 0
	}
	v := on20[len(on20)-1] // last
	switch policy {
	case PolicyBest:
		v = on20[0]
		for _, x := range on20 {
			v = math.Max(v, x)
		}
	case PolicyAverage:
		sum := 0.0
		for _, x := range on20 {
			sum += x
		}
		v = sum / float64(len(on20))
	}
	return RoundFinal(v, rounding)
}

// BookCategory is a grade category of the class.
type BookCategory struct {
	ID       uuid.UUID
	Name     string
	Weight   float64
	Position int32
}

// BookColumn is an assessment of the class as stored. A draft quiz is not a
// column; a manual column always is.
type BookColumn struct {
	ID         uuid.UUID
	Kind       string // KindQuiz or KindManual
	Title      string
	CategoryID *uuid.UUID
	// MaxPoints: a manual column's points (its grades are over them); a
	// quiz's is informative (each attempt has its own total).
	MaxPoints float64
	// State is the stored one (draft, scheduled, open, closed).
	State string
	// ClosesAt: the end of a quiz's window (a close by hand moves it to
	// that instant), or the date after which a manual column's empty cells
	// count as 0 (none: never).
	OpensAt, ClosesAt *time.Time
	Policy            string  // a quiz's scoring policy
	Rounding          float64 // a quiz's score_rounding
	CreatedAt         time.Time
}

// BookStudent is a member of the class; only active ones are listed.
type BookStudent struct {
	MemberID uuid.UUID
	Name     string
	Status   string
	// GroupIDs: the student's groups (the grid's filter); not read by the
	// computation.
	GroupIDs []uuid.UUID
}

// CellKey names a cell.
type CellKey struct {
	Assessment, Member uuid.UUID
}

// Attempts is what a student did on a quiz.
type Attempts struct {
	// On20 holds the scored attempts, each on 20, in the order they were
	// started.
	On20 []float64
	// Unfinished: an attempt is in progress, or submitted and not scored
	// yet.
	Unfinished bool
}

// Override is a professor's override of a cell: a value (on 20 for a quiz,
// in the column's points for a manual column) or an excusal.
type Override struct {
	Value   float64
	Excused bool
	Reason  string
}

// Facts are the cells' stored facts. A missing key is nothing.
type Facts struct {
	Attempts   map[CellKey]Attempts
	Extensions map[CellKey]time.Duration // a student's extra time on a quiz
	Grades     map[CellKey]float64       // a manual cell, in the column's points
	Overrides  map[CellKey]Override
}

// Decimals is the precision of the numbers a Book carries: the millionth.
// The computation itself is exact (float64); the final is rounded by the
// class's rule from the exact value.
const Decimals = 6

func clean(v float64) float64 { return math.Round(v*1e6) / 1e6 }

// Cell is one student's cell in one column. Cells are positional: cell i of
// a student is column i of the book.
type Cell struct {
	Status string `json:"status"`
	// Value is what the cell counts for, on 20: its grade, 0 when missing,
	// null when pending or excused.
	Value *float64 `json:"value"`
	// Points is a manual cell's entry in the column's points (the grade, or
	// the override's value); absent on a quiz and on an empty cell.
	Points *float64 `json:"points,omitempty"`
	// Overridden: the professor's override decides this cell. Raw is then
	// what the cell would be without it, on 20 (absent: pending), and
	// Reason the override's.
	Overridden bool     `json:"overridden,omitempty"`
	Raw        *float64 `json:"raw,omitempty"`
	Reason     string   `json:"reason,omitempty"`
}

// BookColumnView is a column as the book lists it.
type BookColumnView struct {
	ID         uuid.UUID  `json:"id"`
	Kind       string     `json:"kind"`
	Title      string     `json:"title"`
	CategoryID *uuid.UUID `json:"category_id"`
	MaxPoints  float64    `json:"max_points"`
	// State at the book's time: a quiz is scheduled, open or closed (as
	// quizzes.Effective); a manual column is open until its date, then
	// closed (its empty cells count as 0).
	State    string     `json:"state"`
	ClosesAt *time.Time `json:"closes_at"`
	// Graded counts the listed students' graded cells; Mean is their mean
	// on 20 (null without any). Missing, excused and pending cells are out.
	Graded int      `json:"graded"`
	Mean   *float64 `json:"mean"`
}

// BookCategoryView is a category as the book lists it.
type BookCategoryView struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Weight   float64   `json:"weight"`
	Position int32     `json:"position"`
}

// BookRow is a student's line.
type BookRow struct {
	MemberID uuid.UUID `json:"member_id"`
	Name     string    `json:"name"`
	// GroupIDs are the student's groups of the class (never null).
	GroupIDs []uuid.UUID `json:"group_ids"`
	// Cells are positional by the book's columns.
	Cells []Cell `json:"cells"`
	// Averages are positional by the book's categories: the mean of the
	// student's counted cells of each, on 20; null without any.
	Averages []*float64 `json:"averages"`
	// Final is the exact final grade on 20, FinalRounded the class's
	// rounding of it and Passed whether that reaches the pass mark; all
	// null while the student has no counted cell in any category.
	Final        *float64 `json:"final"`
	FinalRounded *float64 `json:"final_rounded"`
	Passed       *bool    `json:"passed"`
}

// Book is a class's gradebook.
type Book struct {
	Categories []BookCategoryView `json:"categories"`
	Columns    []BookColumnView   `json:"columns"`
	Students   []BookRow          `json:"students"`
}

// columnState is a column's state at now.
func columnState(c BookColumn, now time.Time) string {
	if c.Kind == KindManual {
		if c.ClosesAt != nil && !now.Before(*c.ClosesAt) {
			return stateClosed
		}
		return "open"
	}
	switch {
	case c.State == stateClosed || c.ClosesAt == nil || !now.Before(*c.ClosesAt):
		return stateClosed
	case c.OpensAt != nil && now.Before(*c.OpensAt):
		return "scheduled"
	}
	return "open"
}

// due reports whether the column is over for a student with ext more time:
// an empty cell then counts as 0.
func due(c BookColumn, ext time.Duration, now time.Time) bool {
	if c.ClosesAt == nil {
		return false
	}
	end := *c.ClosesAt
	if c.Kind == KindQuiz {
		end = end.Add(ext)
	}
	return !now.Before(end)
}

// Compute builds the class's gradebook at now. cats, cols and students come
// in any order: the categories are listed by position, the columns by their
// category's position then their creation (those without a category last),
// the active students by name. Draft quizzes and members who are not active
// are left out.
func Compute(cfg Config, cats []BookCategory, cols []BookColumn, students []BookStudent, f Facts, now time.Time) Book {
	cats = slices.Clone(cats)
	slices.SortStableFunc(cats, func(a, b BookCategory) int {
		return cmp.Or(cmp.Compare(a.Position, b.Position), strings.Compare(a.ID.String(), b.ID.String()))
	})
	catIndex := make(map[uuid.UUID]int, len(cats))
	weights := make([]float64, len(cats))
	book := Book{Categories: make([]BookCategoryView, len(cats)), Columns: []BookColumnView{}, Students: []BookRow{}}
	for i, c := range cats {
		catIndex[c.ID] = i
		weights[i] = c.Weight
		book.Categories[i] = BookCategoryView{ID: c.ID, Name: c.Name, Weight: c.Weight, Position: c.Position}
	}

	// The columns that count, in order; catOf[j] is column j's category
	// index, -1 without one (shown, not counted in the final).
	kept := make([]BookColumn, 0, len(cols))
	for _, c := range cols {
		if c.Kind == KindManual || (c.Kind == KindQuiz && c.State != stateDraft) {
			kept = append(kept, c)
		}
	}
	of := func(c BookColumn) int {
		if c.CategoryID != nil {
			if i, ok := catIndex[*c.CategoryID]; ok {
				return i
			}
		}
		return len(cats)
	}
	slices.SortStableFunc(kept, func(a, b BookColumn) int {
		return cmp.Or(cmp.Compare(of(a), of(b)), a.CreatedAt.Compare(b.CreatedAt), strings.Compare(a.ID.String(), b.ID.String()))
	})
	catOf := make([]int, len(kept))
	for j, c := range kept {
		catOf[j] = of(c)
		if catOf[j] == len(cats) {
			catOf[j] = -1
		}
		book.Columns = append(book.Columns, BookColumnView{ID: c.ID, Kind: c.Kind, Title: c.Title, CategoryID: c.CategoryID,
			MaxPoints: c.MaxPoints, State: columnState(c, now), ClosesAt: c.ClosesAt})
	}

	live := make([]BookStudent, 0, len(students))
	for _, s := range students {
		if s.Status == memberLive {
			live = append(live, s)
		}
	}
	slices.SortStableFunc(live, func(a, b BookStudent) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.MemberID.String(), b.MemberID.String()))
	})

	colSum := make([]float64, len(kept))
	sums, counts, counted := make([]float64, len(cats)), make([]int, len(cats)), make([]bool, len(cats))
	for _, s := range live {
		row := BookRow{MemberID: s.MemberID, Name: s.Name, GroupIDs: append([]uuid.UUID{}, s.GroupIDs...), Cells: make([]Cell, len(kept)), Averages: make([]*float64, len(cats))}
		// One block for the row's numbers: value, points and raw of each cell.
		nums := make([]float64, 3*len(kept))
		clear(sums)
		clear(counts)
		for j, c := range kept {
			cell, exact := cellOf(c, CellKey{Assessment: c.ID, Member: s.MemberID}, f, now, nums[3*j:3*j+3])
			row.Cells[j] = cell
			if cell.Status == Graded {
				book.Columns[j].Graded++
				colSum[j] += exact
			}
			if i := catOf[j]; i >= 0 && (cell.Status == Graded || cell.Status == Missing) {
				sums[i] += exact
				counts[i]++
			}
		}
		some := false
		for i := range cats {
			counted[i] = counts[i] > 0
			some = some || counted[i]
		}
		if some {
			shares := Shares(weights, counted)
			final := 0.0
			avgs := make([]float64, len(cats))
			for i := range cats {
				if counted[i] {
					avg := sums[i] / float64(counts[i])
					final += shares[i] * avg
					avgs[i] = clean(avg)
					row.Averages[i] = &avgs[i]
				}
			}
			out, rounded, passed := clean(final), RoundFinal(final, cfg.FinalRounding), cfg.Passed(final)
			row.Final, row.FinalRounded, row.Passed = &out, &rounded, &passed
		}
		book.Students = append(book.Students, row)
	}
	for j := range kept {
		if n := book.Columns[j].Graded; n > 0 {
			mean := clean(colSum[j] / float64(n))
			book.Columns[j].Mean = &mean
		}
	}
	return book
}

// cellOf computes one cell and its exact value on 20 (0 unless graded or
// missing). nums holds the cell's three numbers (value, points, raw).
func cellOf(c BookColumn, k CellKey, f Facts, now time.Time, nums []float64) (Cell, float64) {
	// What the cell is without an override.
	status, value := Pending, 0.0
	var points *float64
	if c.Kind == KindManual {
		if g, ok := f.Grades[k]; ok {
			status, value = Graded, On20(g, c.MaxPoints)
			nums[1] = g
			points = &nums[1]
		} else if due(c, 0, now) {
			status = Missing
		}
	} else {
		a := f.Attempts[k]
		switch {
		case len(a.On20) > 0:
			status, value = Graded, QuizScore(c.Policy, a.On20, c.Rounding)
		case !a.Unfinished && due(c, f.Extensions[k], now):
			status = Missing
		}
	}
	cell := Cell{Status: status, Points: points}
	if o, ok := f.Overrides[k]; ok {
		cell.Overridden, cell.Reason = true, o.Reason
		if status != Pending {
			nums[2] = clean(value)
			cell.Raw = &nums[2]
		}
		if o.Excused {
			cell.Status = Excused
			return cell, 0
		}
		cell.Status, value = Graded, o.Value
		if c.Kind == KindManual {
			value = On20(o.Value, c.MaxPoints)
			nums[1] = o.Value
			cell.Points = &nums[1]
		}
	}
	if cell.Status == Pending {
		return cell, 0
	}
	nums[0] = clean(value)
	cell.Value = &nums[0]
	return cell, value
}
