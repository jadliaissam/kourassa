package grading

// The gradebook's read route (M3-T13): the class's rules, categories,
// columns and students' cells, loaded in a fixed number of queries (one each
// for the class, its categories, its columns, its students, their attempts,
// their extensions, the grades and the overrides) and computed once per
// request by Compute. The routes that write grades and overrides come with
// M3-T14. Spec: docs/specs/gradebook.md.

import (
	"context"
	"math"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// GradebookView is the answer of GET /app/classes/{id}/gradebook. Cells are
// positional by Columns, averages by Categories; grades are on 20, exact to
// the millionth (Decimals).
type GradebookView struct {
	Rules Rules `json:"rules"`
	Book
	ServerTime time.Time `json:"server_time"`
}

// LoadBook reads the class's gradebook inputs through q, in a fixed number of queries
// whatever the numbers of students, columns and attempts, and computes it at
// now. The caller has checked the class.
func LoadBook(ctx context.Context, q *dbq.Queries, c dbq.Class, now time.Time) (Book, error) {
	catRows, err := q.ListGradeCategories(ctx, dbq.ListGradeCategoriesParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return Book{}, err
	}
	colRows, err := q.GradebookColumns(ctx, dbq.GradebookColumnsParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return Book{}, err
	}
	members, err := q.GradebookStudents(ctx, dbq.GradebookStudentsParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return Book{}, err
	}
	attempts, err := q.GradebookAttempts(ctx, dbq.GradebookAttemptsParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return Book{}, err
	}
	extensions, err := q.GradebookExtensions(ctx, dbq.GradebookExtensionsParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return Book{}, err
	}
	grades, err := q.GradebookGrades(ctx, dbq.GradebookGradesParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return Book{}, err
	}
	overrides, err := q.GradebookOverrides(ctx, dbq.GradebookOverridesParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return Book{}, err
	}

	submitted, err := q.GradebookSubmissions(ctx, dbq.GradebookSubmissionsParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return Book{}, err
	}
	until, err := q.GradebookAssignmentExtensions(ctx, dbq.GradebookAssignmentExtensionsParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return Book{}, err
	}
	marks, err := q.GradebookPresentationMarks(ctx, dbq.GradebookPresentationMarksParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return Book{}, err
	}

	cats := make([]BookCategory, len(catRows))
	for i, x := range catRows {
		cats[i] = BookCategory{ID: x.ID, Name: x.Name, Weight: x.Weight, Position: x.Position, DropLowest: int(x.DropLowest)}
	}
	cols := make([]BookColumn, len(colRows))
	for i, x := range colRows {
		cols[i] = BookColumn{ID: x.ID, Kind: x.Kind, Title: x.Title, CategoryID: x.CategoryID, MaxPoints: x.MaxPoints, State: x.State,
			OpensAt: x.OpensAt, ClosesAt: x.ClosesAt, Policy: x.ScoringPolicy, Rounding: x.ScoreRounding, CreatedAt: x.CreatedAt, Replaces: x.ReplacesAssessmentID, PublishedAt: x.GradesPublishedAt, FinalAt: x.GradesFinalAt, Provisional: x.GradesFinalAt == nil, Excluded: x.ExcludedFromAverage,
			WrittenExam: x.WrittenExam, Presentation: x.Presentation}
		if x.LabID != nil {
			cols[i].LabID = x.LabID
			cols[i].ClosesAt = labDue(x)
		}
	}
	students := make([]BookStudent, len(members))
	for i, m := range members {
		students[i] = BookStudent{MemberID: m.ID, Name: m.DisplayName, Status: memberLive, GroupIDs: m.GroupIds}
	}
	f := Facts{
		Attempts:   make(map[CellKey]Attempts, len(attempts)),
		Extensions: make(map[CellKey]time.Duration, len(extensions)),
		Grades:     make(map[CellKey]float64, len(grades)),
		Overrides:  make(map[CellKey]Override, len(overrides)),
		Submitted:  make(map[CellKey]bool, len(submitted)),
		Until:      make(map[CellKey]time.Time, len(until)),
		Assigned:   make(map[CellKey]bool, len(marks)),
	}
	for _, x := range until {
		f.Until[CellKey{x.AssessmentID, x.MemberID}] = x.Until
	}
	for _, x := range submitted {
		f.Submitted[CellKey{x.AssessmentID, x.MemberID}] = true
	}
	for _, a := range attempts {
		// Each scored attempt on 20, as the student's results put it.
		on20 := make([]float64, len(a.Scores))
		for i := range a.Scores {
			total := 0.0
			if i < len(a.Totals) {
				total = a.Totals[i]
			}
			on20[i] = On20(a.Scores[i], total)
		}
		f.Attempts[CellKey{a.AssessmentID, a.MemberID}] = Attempts{On20: on20, Unfinished: a.Unfinished, Grading: a.Grading}
	}
	for _, e := range extensions {
		f.Extensions[CellKey{e.AssessmentID, e.MemberID}] = time.Duration(e.ExtensionS) * time.Second
	}
	for _, g := range grades {
		f.Grades[CellKey{g.AssessmentID, g.MemberID}] = g.Value
	}
	for _, o := range overrides {
		f.Overrides[CellKey{o.AssessmentID, o.MemberID}] = Override{Value: o.Value, Excused: o.Excused, Reason: o.Reason}
	}
	presentationCells(f, marks)
	return Compute(ParseConfig(c.GradingConfig), cats, cols, students, f, now), nil
}

// labDue is the date from which a lab's column (M4-T07) counts its empty
// cells as 0, like a manual column's date: the lab is over. A draft lab:
// never. A closed lab: from its close (labs.closed_at), or its due date if
// earlier (a sweeper running late). An
// open normal lab: its due date (none: never; the sweeper closes it then).
// An open live lab: its session's end while the session is open (a planned
// session: never; the session's close closes the lab). A student's reopen
// (M4-T06) does not hold the cell back: extensions are a quiz's matter.
func labDue(x dbq.GradebookColumnsRow) *time.Time {
	if x.LabState == nil {
		// The lab is gone (a safety net: SET NULL clears the link).
		return x.ClosesAt
	}
	switch *x.LabState {
	case "closed":
		at := x.LabClosedAt
		if x.LabClosesAt != nil && (at == nil || x.LabClosesAt.Before(*at)) {
			at = x.LabClosesAt
		}
		return at
	case "open":
		if x.LabKind != nil && *x.LabKind == "live" {
			if x.SessionStatus != nil && *x.SessionStatus == "open" {
				return x.SessionEndsAt
			}
			return nil
		}
		return x.LabClosesAt
	}
	return nil
}

// gradebook answers GET /app/classes/{id}/gradebook: {rules, categories,
// columns, students, server_time}, the class's owner only (another
// professor's class 404).
func (s *Service) gradebook(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	c, err := classes.Owned(r.Context(), q, a, id)
	if err != nil {
		return err
	}
	now := s.now()
	book, err := LoadBook(r.Context(), q, c, now)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, GradebookView{Rules: rulesOf(c), Book: book, ServerTime: now})
}

// presentationCells fills the cells of the presentation columns (PR-T05)
// from their presentations' marks. A student's mark in one presentation is
// their total on 20 once every category is marked; their cell is the mean
// of their marks in the column's presentations, in the column's 20 points
// (two decimals, as a typed grade). A presentation done with a category
// still unmarked waits for the professor (Submitted: to grade, never
// missing). Any row makes the student assigned: inside the column.
func presentationCells(f Facts, rows []dbq.GradebookPresentationMarksRow) {
	sum := map[CellKey]float64{}
	n := map[CellKey]int{}
	for _, x := range rows {
		k := CellKey{x.AssessmentID, x.MemberID}
		f.Assigned[k] = true
		switch {
		case x.Categories > 0 && x.Marked >= x.Categories && x.MaxTotal > 0:
			sum[k] += min(On20(x.Total, x.MaxTotal), 20)
			n[k]++
		case x.Status == "done":
			f.Submitted[k] = true
		}
	}
	for k, c := range n {
		f.Grades[k] = math.Round(sum[k]/float64(c)*100) / 100
		// Graded: whatever else the column holds for the student is not owed.
		delete(f.Submitted, k)
	}
}
