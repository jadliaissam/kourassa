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
//
// A category may leave out each student's lowest N counted cells
// (drop_lowest, M10-T05): graded and missing-as-zero cells compete, excused
// and pending ones never do, a rattrapage's counts is the value compared,
// one cell at least always stays, and on a tie the earlier column of the
// book is the one dropped.
//
// A rattrapage column (M3-T15) is a manual column that replaces another
// one: where a student has a rattrapage grade, the replaced column counts
// for what the class's rule makes of the two (Config.Rattrapage); the
// rattrapage column itself counts in nothing.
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
	// DropLowest: how many of a student's lowest counted cells the
	// category's average leaves out (0: none). Capped at compute time so
	// that one cell at least always counts.
	DropLowest int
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
	// PublishedAt: when the column's grades were published (M3-T16); nil: a
	// draft, students see nothing of it.
	PublishedAt *time.Time
	// FinalAt: when the professor added the column's marks to the gradebook
	// as final (GF-T01), shown; Provisional: they are not (FinalAt nil in
	// the database), the column counts in nothing. Independent of
	// PublishedAt.
	FinalAt     *time.Time
	Provisional bool
	// Replaces: the column this one is the rattrapage of (a manual column
	// only); nil for an ordinary column.
	Replaces *uuid.UUID
	// LabID: the lab whose grade this manual column is (M4-T07); its
	// ClosesAt is then the lab's end (labDue). Nothing else differs.
	LabID *uuid.UUID
	// Excluded: the professor left the column out of the averages
	// (UX11-T01s); its cells are shown and count in nothing.
	Excluded bool
	// WrittenExam: the manual column is a written exam (WE-T01), whose
	// copies' scans its page keeps. Nothing else differs.
	WrittenExam bool
	// Presentation: presentations feed the manual column (PR-T05): its
	// cells come from their marks (Facts.Grades, filled by LoadBook), never
	// typed; a student assigned to none of them is outside it.
	Presentation bool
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
	// Grading: a submitted attempt waits for the professor's grade of an
	// essay or code answer.
	Grading bool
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
	// Submitted: the student submitted to the column's assignment (M5-T02b):
	// without a grade the cell waits for it (pending), never missing.
	Submitted map[CellKey]bool
	// Until: the student's extension of the column's assignment (M5-T02c):
	// before it ends an empty cell is not missing yet.
	Until map[CellKey]time.Time
	// Assigned: the student is assigned to a presentation that feeds the
	// column (PR-T05); a presentation column's other cells are outside it.
	Assigned map[CellKey]bool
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
	// Counts: on a column that has a rattrapage, for a student with a
	// rattrapage grade, what the cell counts for in place of Value (the
	// class's rule applied to the two), on 20. Absent otherwise.
	Counts *float64 `json:"counts,omitempty"`
	// ToGrade: a pending cell whose work is handed in and waits for the
	// professor's grade (a submitted assignment, an attempt with an essay
	// or code answer). Left out of the averages and the final until graded:
	// the grid marks it and a publication warns (M5-T02d).
	ToGrade bool `json:"to_grade,omitempty"`
	// Dropped: the cell is counted but is one of the category's lowest and
	// is left out of its average and the final (the category's DropLowest).
	// Its Value stays what it is.
	Dropped bool `json:"dropped,omitempty"`
	// Outside: a presentation column's cell (PR-T05) of a student assigned
	// to none of its presentations, with no override: pending for ever,
	// counted in nothing, and not shown to the student.
	Outside bool `json:"outside,omitempty"`
}

// BookColumnView is a column as the book lists it.
type BookColumnView struct {
	ID    uuid.UUID `json:"id"`
	Kind  string    `json:"kind"`
	Title string    `json:"title"`
	// CategoryID: a rattrapage column is listed under the category of the
	// column it replaces, right after it.
	CategoryID *uuid.UUID `json:"category_id"`
	// ReplacesID: the column this one is the rattrapage of; null otherwise.
	ReplacesID *uuid.UUID `json:"replaces_id"`
	MaxPoints  float64    `json:"max_points"`
	// State at the book's time: a quiz is scheduled, open or closed (as
	// quizzes.Effective); a manual column is open until its date, then
	// closed (its empty cells count as 0).
	State    string     `json:"state"`
	ClosesAt *time.Time `json:"closes_at"`
	// PublishedAt: when its grades were published; null: a draft.
	PublishedAt *time.Time `json:"published_at"`
	// FinalAt: when its marks were added to the gradebook as final (GF-T01);
	// null: provisional, shown and counted in nothing. A rattrapage's own
	// switch: its grades replace nothing while it is provisional.
	FinalAt *time.Time `json:"final_at"`
	// Provisional: the column's marks are not final (FinalAt null in the
	// database); not sent, FinalAt says it.
	Provisional bool `json:"-"`
	// LabID: the lab whose grade this manual column is (M4-T07); null
	// otherwise. Its title, category and date are the lab's matter.
	LabID *uuid.UUID `json:"lab_id"`
	// WrittenExam: the column is a written exam (WE-T01).
	WrittenExam bool `json:"written_exam"`
	// Presentation: presentations feed the column (PR-T05): its cells are
	// their marks on 20, never typed in the gradebook.
	Presentation bool `json:"presentation"`
	// Graded counts the listed students' graded cells; Mean is their mean
	// on 20 (null without any). Missing, excused and pending cells are out.
	Graded int      `json:"graded"`
	Mean   *float64 `json:"mean"`
	// ToGrade counts the listed students' cells waiting for a grade
	// (Cell.ToGrade).
	ToGrade int `json:"to_grade"`
	// Excluded: left out of the averages and the final (UX11-T01s); a
	// rattrapage follows its exam.
	Excluded bool `json:"excluded"`
	// Missing and Pending count the listed students' cells of that status.
	Missing int `json:"missing"`
	Pending int `json:"pending"`
	// Readiness: what publishing the column would give (Readiness*).
	Readiness string `json:"readiness"`
}

// BookCategoryView is a category as the book lists it.
type BookCategoryView struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Weight   float64   `json:"weight"`
	Position int32     `json:"position"`
	// DropLowest as stored (the cap for a student is applied per cell).
	DropLowest int `json:"drop_lowest"`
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
	Summary    BookSummary        `json:"summary"`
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
		book.Categories[i] = BookCategoryView{ID: c.ID, Name: c.Name, Weight: c.Weight, Position: c.Position, DropLowest: c.DropLowest}
	}

	// The columns that count, in order; catOf[j] is column j's category
	// index, -1 without one (shown, not counted in the final).
	kept := make([]BookColumn, 0, len(cols))
	for _, c := range cols {
		if c.Kind == KindManual || (c.Kind == KindQuiz && c.State != stateDraft) {
			kept = append(kept, c)
		}
	}
	// A rattrapage column goes where the column it replaces is, right after
	// it; one whose column is not listed (a quiz back in draft) is an
	// ordinary column without a category: shown, counted in nothing.
	byID := make(map[uuid.UUID]BookColumn, len(kept))
	for _, c := range kept {
		byID[c.ID] = c
	}
	anchor := func(c BookColumn) (BookColumn, bool) {
		if c.Kind == KindManual && c.Replaces != nil {
			if x, ok := byID[*c.Replaces]; ok && x.Replaces == nil {
				return x, true
			}
			c.CategoryID = nil
		}
		return c, false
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
		x, ra := anchor(a)
		y, rb := anchor(b)
		return cmp.Or(cmp.Compare(of(x), of(y)), x.CreatedAt.Compare(y.CreatedAt), strings.Compare(x.ID.String(), y.ID.String()),
			cmp.Compare(btoi(ra), btoi(rb)))
	})
	index := make(map[uuid.UUID]int, len(kept))
	for j, c := range kept {
		index[c.ID] = j
	}
	// catOf[j]: the category column j counts in, -1 for none (no category, or
	// a rattrapage column). rattOf[j]: the rattrapage column of column j, -1
	// without one.
	catOf, rattOf := make([]int, len(kept)), make([]int, len(kept))
	isRattOf := make([]bool, len(kept))
	// uncounted[j]: column j counts in nothing, excluded by the professor
	// (a rattrapage follows its exam) or provisional (its own FinalAt).
	uncounted := make([]bool, len(kept))
	for j := range rattOf {
		rattOf[j] = -1
	}
	for j, c := range kept {
		x, isRatt := anchor(c)
		catOf[j] = of(x)
		view := BookColumnView{ID: c.ID, Kind: c.Kind, Title: c.Title, CategoryID: x.CategoryID,
			MaxPoints: c.MaxPoints, State: columnState(c, now), ClosesAt: c.ClosesAt, PublishedAt: c.PublishedAt, FinalAt: c.FinalAt, Provisional: c.Provisional, LabID: c.LabID,
			WrittenExam: c.WrittenExam, Presentation: c.Presentation, Excluded: x.Excluded}
		if x.Excluded || c.Provisional {
			// Shown under its category, counted in nothing.
			catOf[j] = -1
			uncounted[j] = true
		}
		if catOf[j] == len(cats) {
			catOf[j] = -1
			view.CategoryID = nil
		}
		isRattOf[j] = c.Kind == KindManual && c.Replaces != nil
		if isRatt {
			catOf[j] = -1
			rattOf[index[x.ID]] = j
			view.ReplacesID = c.Replaces
		}
		book.Columns = append(book.Columns, view)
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

	colSum, exact := make([]float64, len(kept)), make([]float64, len(kept))
	sums, counts, counted := make([]float64, len(cats)), make([]int, len(cats)), make([]bool, len(cats))
	// members[i]: the columns that count in category i for the student, in
	// column order, with their counted values in use.
	members, use := make([][]int, len(cats)), make([]float64, len(kept))
	for _, s := range live {
		row := BookRow{MemberID: s.MemberID, Name: s.Name, GroupIDs: append([]uuid.UUID{}, s.GroupIDs...), Cells: make([]Cell, len(kept)), Averages: make([]*float64, len(cats))}
		// One block for the row's numbers: value, points, raw and counts of
		// each cell.
		nums := make([]float64, 4*len(kept))
		clear(sums)
		clear(counts)
		for i := range members {
			members[i] = members[i][:0]
		}
		for j, c := range kept {
			cell, v := cellOf(c, CellKey{Assessment: c.ID, Member: s.MemberID}, f, now, nums[4*j:4*j+3])
			row.Cells[j], exact[j] = cell, v
			if cell.Status == Graded {
				book.Columns[j].Graded++
				colSum[j] += v
			}
			if cell.ToGrade {
				book.Columns[j].ToGrade++
			}
			switch cell.Status {
			case Missing:
				book.Columns[j].Missing++
			case Pending:
				book.Columns[j].Pending++
			}
		}
		for j := range kept {
			cell := &row.Cells[j]
			has := cell.Status == Graded || cell.Status == Missing
			v := exact[j]
			// A rattrapage grade: the column counts for what the rule makes
			// of the two, even where the student has nothing in it.
			if r := rattOf[j]; r >= 0 && row.Cells[r].Status == Graded && !uncounted[j] && !uncounted[r] {
				var own *float64
				if has {
					own = &exact[j]
				}
				v = cfg.Rattrapage(own, exact[r])
				nums[4*j+3] = clean(v)
				cell.Counts = &nums[4*j+3]
				has = true
			}
			if i := catOf[j]; i >= 0 && has {
				sums[i] += v
				counts[i]++
				members[i] = append(members[i], j)
				use[j] = v
			}
		}
		// Drop-lowest: the category's lowest N counted cells leave its
		// average, at least one cell always staying. Ties: the earlier
		// column (book order) is dropped first. Excused and pending cells
		// are not in members, so never dropped.
		for i, cat := range cats {
			n := min(cat.DropLowest, len(members[i])-1)
			if n <= 0 {
				continue
			}
			order := slices.Clone(members[i])
			slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(use[a], use[b]) })
			for _, j := range order[:n] {
				row.Cells[j].Dropped = true
				sums[i] -= use[j]
				counts[i]--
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
		book.Columns[j].Readiness = readiness(book.Columns[j], isRattOf[j])
	}
	book.Summary = summarize(book)
	return book
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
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
		} else if c.Replaces == nil && due(c, 0, now) && !f.Submitted[k] && !now.Before(f.Until[k]) {
			// A rattrapage is not owed: without a grade, the student did not sit it.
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
	if cell.Status == Pending && c.Presentation && !cell.Overridden && !f.Assigned[k] {
		cell.Outside = true
		return cell, 0
	}
	if cell.Status == Pending {
		// Handed in and not graded: it waits for the professor.
		cell.ToGrade = (c.Kind == KindManual && f.Submitted[k]) || (c.Kind != KindManual && f.Attempts[k].Grading)
		return cell, 0
	}
	nums[0] = clean(value)
	cell.Value = &nums[0]
	return cell, value
}
