package grading

// The gradebook's writes (M3-T14): manual columns (a paper exam, an oral…),
// their cells, and the override of any cell with its reason. Every write
// takes the class's row lock (classes.Locked), so two of them never cross,
// and is audited by IDs. Column routes answer the whole gradebook; cell
// routes answer the student's line and the column's numbers, computed from
// the class as it stands after the write. Spec: docs/specs/gradebook.md.

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/rubrics"
)

// Bounds of the gradebook's writes.
const (
	MaxManualColumns = 100
	MaxColumnTitle   = 200
	MaxColumnPoints  = 1000
	MaxReasonLen     = 500
)

// twoDecimals reports whether v has two decimals at most.
func twoDecimals(v float64) bool {
	return math.Abs(v*100-math.Round(v*100)) < 1e-6
}

// ValidEntry reports whether v is a grade a cell over max points takes: 0 to
// max, two decimals at most.
func ValidEntry(v, max float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 && v <= max && twoDecimals(v)
}

type columnInput struct {
	Title      string     `json:"title"`
	CategoryID *uuid.UUID `json:"category_id"`
	MaxPoints  *float64   `json:"max_points"`
	// ClosesAt: the instant from which the column's empty cells count as 0;
	// null: never.
	ClosesAt *time.Time `json:"closes_at"`
	// ReplacesID (M3-T15): the column this new one is the rattrapage of. Read
	// at creation only: the link never changes. A rattrapage column has no
	// category and no date (both must be null).
	ReplacesID *uuid.UUID `json:"replaces_id"`
}

func (in *columnInput) check() error {
	in.Title = strings.Join(strings.Fields(in.Title), " ")
	if in.Title == "" || utf8.RuneCountInString(in.Title) > MaxColumnTitle ||
		strings.ContainsFunc(in.Title, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) {
		return httpx.BadRequest("invalid_title", "a title of 1 to 200 characters is required")
	}
	if in.MaxPoints == nil || math.IsNaN(*in.MaxPoints) || *in.MaxPoints <= 0 || *in.MaxPoints > MaxColumnPoints || !twoDecimals(*in.MaxPoints) {
		return httpx.BadRequest("invalid_max_points", "max_points is more than 0 and at most 1000, with two decimals at most")
	}
	*in.MaxPoints = math.Round(*in.MaxPoints*100) / 100
	if in.ClosesAt != nil {
		// As stored: the microsecond.
		t := in.ClosesAt.UTC().Truncate(time.Microsecond)
		if t.Year() < 2000 || t.Year() > 2200 {
			return httpx.BadRequest("invalid_closes_at", "closes_at is a date between 2000 and 2200")
		}
		in.ClosesAt = &t
	}
	return nil
}

func (in *columnInput) categoryOf(r *http.Request, q *dbq.Queries, c dbq.Class) error {
	if in.CategoryID == nil {
		return nil
	}
	ok, err := q.GradeCategoryExists(r.Context(), dbq.GradeCategoryExistsParams{ID: *in.CategoryID, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if !ok {
		return httpx.BadRequest("invalid_category", "category_id is not one of the class's categories")
	}
	return nil
}

// book writes the class's whole gradebook as it stands now.
func (s *Service) book(w http.ResponseWriter, r *http.Request, q *dbq.Queries, c dbq.Class, status int) error {
	now := s.now()
	b, err := LoadBook(r.Context(), q, c, now)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, status, GradebookView{Rules: rulesOf(c), Book: b, ServerTime: now})
}

// createColumn answers POST /app/classes/{id}/gradebook/columns {title,
// category_id, max_points, closes_at}: 201, the gradebook with the new
// manual column. 409 too_many.
func (s *Service) createColumn(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in columnInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if err := in.check(); err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := classes.Locked(ctx, q, a, id)
	if err != nil {
		return err
	}
	if err := in.categoryOf(r, q, c); err != nil {
		return err
	}
	if in.ReplacesID != nil {
		if err := s.replaced(r, q, c, in); err != nil {
			return err
		}
	}
	n, err := q.CountManualColumns(ctx, dbq.CountManualColumnsParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if int(n) >= MaxManualColumns {
		return httpx.Conflict("too_many", "a class has at most 100 manual columns")
	}
	if _, err := insertManual(ctx, q, a, c, in); err != nil {
		return err
	}
	return s.book(w, r, q, c, http.StatusCreated)
}

// insertManual writes a checked manual column and audits it.
func insertManual(ctx context.Context, q *dbq.Queries, a auth.Actor, c dbq.Class, in columnInput) (uuid.UUID, error) {
	col := db.NewID()
	if err := q.CreateManualColumn(ctx, dbq.CreateManualColumnParams{ID: col, OrgID: c.OrgID, ClassID: c.ID, Title: in.Title,
		CategoryID: in.CategoryID, MaxPoints: *in.MaxPoints, ClosesAt: in.ClosesAt, ReplacesAssessmentID: in.ReplacesID}); err != nil {
		return uuid.Nil, err
	}
	meta := map[string]any{"assessment": col, "max_points": *in.MaxPoints}
	if in.ReplacesID != nil {
		meta["replaces"] = *in.ReplacesID
	}
	return col, audit.Org(ctx, q, a, c.OrgID, "gradebook.column_created", "class", c.ID, meta)
}

// ManualColumn is a manual column's fields as another feature sets them
// (an assignment, M5-T02a): its title, category, points and date.
type ManualColumn struct {
	Title      string
	CategoryID *uuid.UUID
	MaxPoints  float64
	ClosesAt   *time.Time
}

func (m ManualColumn) input() columnInput {
	p := m.MaxPoints
	return columnInput{Title: m.Title, CategoryID: m.CategoryID, MaxPoints: &p, ClosesAt: m.ClosesAt}
}

// CreateManual checks and creates a manual column of class c (locked by the
// caller), as POST …/gradebook/columns does: 400 invalid_title,
// invalid_max_points, invalid_closes_at, invalid_category; 409 too_many.
func CreateManual(r *http.Request, q *dbq.Queries, a auth.Actor, c dbq.Class, m ManualColumn) (uuid.UUID, error) {
	in := m.input()
	if err := in.check(); err != nil {
		return uuid.Nil, err
	}
	if err := in.categoryOf(r, q, c); err != nil {
		return uuid.Nil, err
	}
	n, err := q.CountManualColumns(r.Context(), dbq.CountManualColumnsParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return uuid.Nil, err
	}
	if int(n) >= MaxManualColumns {
		return uuid.Nil, httpx.Conflict("too_many", "a class has at most 100 manual columns")
	}
	return insertManual(r.Context(), q, a, c, in)
}

// UpdateManual checks and writes a manual column's fields, as PUT
// …/gradebook/columns/{aid} does (409 grades_above_max for points under a
// grade it holds); it answers whether something changed. The column is
// locked by the caller.
func UpdateManual(r *http.Request, q *dbq.Queries, a auth.Actor, c dbq.Class, x dbq.LockGradebookColumnRow, m ManualColumn) (bool, error) {
	in := m.input()
	if err := in.check(); err != nil {
		return false, err
	}
	if err := in.categoryOf(r, q, c); err != nil {
		return false, err
	}
	return writeManual(r.Context(), q, a, c, x, in)
}

// writeManual writes a checked input over column x, audited; false when
// nothing changed.
func writeManual(ctx context.Context, q *dbq.Queries, a auth.Actor, c dbq.Class, x dbq.LockGradebookColumnRow, in columnInput) (bool, error) {
	var changed []string
	add := func(diff bool, name string) {
		if diff {
			changed = append(changed, name)
		}
	}
	add(in.Title != x.Title, "title")
	add(!sameID(in.CategoryID, x.CategoryID), "category")
	add(*in.MaxPoints != x.MaxPoints, "max_points")
	add(!sameInstant(in.ClosesAt, x.ClosesAt), "closes_at")
	if len(changed) == 0 {
		return false, nil
	}
	if *in.MaxPoints < x.MaxPoints {
		top, err := q.MaxColumnEntry(ctx, dbq.MaxColumnEntryParams{AssessmentID: x.ID, OrgID: c.OrgID})
		if err != nil {
			return false, err
		}
		if top > *in.MaxPoints {
			return false, httpx.Conflict("grades_above_max", "the column holds a grade above these points")
		}
	}
	if err := q.UpdateManualColumn(ctx, dbq.UpdateManualColumnParams{ID: x.ID, ClassID: c.ID, OrgID: c.OrgID, Title: in.Title,
		CategoryID: in.CategoryID, MaxPoints: *in.MaxPoints, ClosesAt: in.ClosesAt}); err != nil {
		return false, err
	}
	if *in.MaxPoints != x.MaxPoints {
		if err := rescoreRubricGrades(ctx, q, a, c, x.ID, *in.MaxPoints); err != nil {
			return false, err
		}
	}
	return true, audit.Org(ctx, q, a, c.OrgID, "gradebook.column_updated", "class", c.ID, map[string]any{"assessment": x.ID, "changed": changed})
}

// rescoreRubricGrades computes again an assignment's rubric-graded cells
// (M5-T04a) once its column's points changed: each is its scores' total
// capped at the new points (a cap reached before may now be passed, or
// one reached now). The scores stay. A column without an assignment has
// none.
func rescoreRubricGrades(ctx context.Context, q *dbq.Queries, a auth.Actor, c dbq.Class, col uuid.UUID, max float64) error {
	rows, err := q.AssignmentRubricGrades(ctx, dbq.AssignmentRubricGradesParams{AssessmentID: col, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	for _, x := range rows {
		snap, err := rubrics.Decode(x.Rubric)
		if err != nil {
			return err
		}
		sc, err := rubrics.DecodeScores(x.RubricScores)
		if err != nil {
			return err
		}
		v, ok := rubrics.Sum(snap, sc, max)
		if !ok {
			continue
		}
		// A late penalty applied (UX9-T01s) stays: the cell is the new total
		// minus it (at least 0), the total its grade before the penalty.
		if x.LatePenalty > 0 {
			if err := q.SetAssignmentPointsBefore(ctx, dbq.SetAssignmentPointsBeforeParams{PointsBefore: v, AssessmentID: col, MemberID: x.MemberID, OrgID: c.OrgID}); err != nil {
				return err
			}
			v = math.Max(0, math.Round((v-x.LatePenalty)*1000)/1000)
		}
		if _, err := q.SetRubricGradeValue(ctx, dbq.SetRubricGradeValueParams{Value: v, UpdatedBy: a.AccountID, AssessmentID: col, MemberID: x.MemberID, OrgID: c.OrgID}); err != nil {
			return err
		}
	}
	return nil
}

// rattrapageOnly refuses a category or a date on a rattrapage column: it
// counts through the column it replaces, and is never owed.
func rattrapageOnly(in columnInput) error {
	if in.CategoryID != nil || in.ClosesAt != nil {
		return httpx.BadRequest("invalid_rattrapage", "a rattrapage column has no category and no date")
	}
	return nil
}

// replaced checks the column a new rattrapage column replaces, and locks it:
// a column of the class's gradebook that is not itself a rattrapage, a
// manual column or a quiz that is closed (400 invalid_replaces), without a
// rattrapage yet (409 rattrapage_exists).
func (s *Service) replaced(r *http.Request, q *dbq.Queries, c dbq.Class, in columnInput) error {
	if err := rattrapageOnly(in); err != nil {
		return err
	}
	bad := httpx.BadRequest("invalid_replaces", "replaces_id is a manual column or a closed quiz of the class that is not a rattrapage")
	x, err := q.LockGradebookColumn(r.Context(), dbq.LockGradebookColumnParams{ID: *in.ReplacesID, ClassID: c.ID, OrgID: c.OrgID})
	if errors.Is(err, pgx.ErrNoRows) {
		return bad
	}
	if err != nil {
		return err
	}
	if x.ReplacesAssessmentID != nil {
		return bad
	}
	if x.Kind == KindQuiz && columnState(BookColumn{Kind: x.Kind, State: x.State, ClosesAt: x.ClosesAt}, s.now()) != stateClosed {
		return bad
	}
	has, err := q.ColumnHasRattrapage(r.Context(), dbq.ColumnHasRattrapageParams{AssessmentID: &x.ID, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if has {
		return httpx.Conflict("rattrapage_exists", "this column already has its rattrapage")
	}
	return nil
}

// column locks a column of the class's gradebook (404 otherwise): a manual
// column, or a published quiz unless manualOnly.
func column(r *http.Request, q *dbq.Queries, c dbq.Class, manualOnly bool) (dbq.LockGradebookColumnRow, error) {
	aid, err := pathID(r, "aid")
	if err != nil {
		return dbq.LockGradebookColumnRow{}, err
	}
	x, err := q.LockGradebookColumn(r.Context(), dbq.LockGradebookColumnParams{ID: aid, ClassID: c.ID, OrgID: c.OrgID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && manualOnly && x.Kind != KindManual) {
		return dbq.LockGradebookColumnRow{}, httpx.NotFound("not_found")
	}
	return x, err
}

// notLab refuses to change or delete a lab's column (M4-T07) from the
// gradebook (409 lab_column): its title, category and date follow the lab,
// and it goes when the lab is no longer graded. Its cells are written as any
// manual column's.
func notLab(x dbq.LockGradebookColumnRow) error {
	if x.LabID != nil {
		return httpx.Conflict("lab_column", "this column is a lab's grade: change it from the lab")
	}
	return nil
}

// presentationShape keeps a presentation column (PR-T05) over 20 points and
// without a date (400 presentation_column): its cells are its presentations'
// marks on 20, and a student assigned to none of them is never missing.
func presentationShape(x dbq.LockGradebookColumnRow, in columnInput) error {
	if x.Presentation && (*in.MaxPoints != Scale || in.ClosesAt != nil) {
		return httpx.BadRequest("presentation_column", "a presentation column stays over 20 points, with no date")
	}
	return nil
}

// notPresentation refuses to type a cell of a presentation column (PR-T05,
// 409 presentation_column): its cells are its presentations' marks; an
// override sets one.
func notPresentation(x dbq.LockGradebookColumnRow) error {
	if x.Presentation {
		return httpx.Conflict("presentation_column", "this column's marks come from its presentations: mark them there, or override the cell")
	}
	return nil
}

func sameInstant(a, b *time.Time) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && a.Equal(*b))
}

func sameID(a, b *uuid.UUID) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

// updateColumn answers PUT /app/classes/{id}/gradebook/columns/{aid}
// {title, category_id, max_points, closes_at}: 200, the gradebook. A manual
// column only (a quiz has its builder). Its points cannot go under a grade
// it holds (409 grades_above_max). An unchanged save writes nothing. What a
// rattrapage column replaces does not change (replaces_id is not read).
func (s *Service) updateColumn(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in columnInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if err := in.check(); err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := classes.Locked(ctx, q, a, id)
	if err != nil {
		return err
	}
	x, err := column(r, q, c, true)
	if err != nil {
		return err
	}
	if err := notLab(x); err != nil {
		return err
	}
	if err := presentationShape(x, in); err != nil {
		return err
	}
	if x.ReplacesAssessmentID != nil {
		if err := rattrapageOnly(in); err != nil {
			return err
		}
	}
	if err := in.categoryOf(r, q, c); err != nil {
		return err
	}
	// An assignment's column (M5-T02a): its row locked, so the saves in
	// flight finish first (a due date moved earlier then holds for every
	// later save); it keeps a due date: submissions close at it.
	if _, err := q.LockAssignmentOfColumn(ctx, dbq.LockAssignmentOfColumnParams{AssessmentID: x.ID, OrgID: c.OrgID}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if in.ClosesAt == nil {
		if is, err := q.IsAssignment(ctx, dbq.IsAssignmentParams{AssessmentID: x.ID, OrgID: c.OrgID}); err != nil {
			return err
		} else if is {
			return httpx.BadRequest("assignment_due", "an assignment's column keeps its due date")
		}
	}
	if _, err := writeManual(ctx, q, a, c, x, in); err != nil {
		return err
	}
	// An assignment closed by hand (owner 2026-12-05) whose due date moves
	// ahead again reopens, as the assignment's own editor does; a date
	// still past leaves it closed.
	if in.ClosesAt != nil && in.ClosesAt.After(s.now()) {
		n, err := q.ReopenAssignment(ctx, dbq.ReopenAssignmentParams{ID: x.ID, ClassID: c.ID, OrgID: c.OrgID})
		if err != nil {
			return err
		}
		if n > 0 {
			if err := audit.Org(ctx, q, a, c.OrgID, "assignment.reopened", "assessment", x.ID, nil); err != nil {
				return err
			}
		}
	}
	return s.book(w, r, q, c, http.StatusOK)
}

// deleteColumn answers DELETE /app/classes/{id}/gradebook/columns/{aid}:
// 200, the gradebook without the manual column; its grades and overrides go
// with it. A column that has a rattrapage column is refused (409
// has_rattrapage): the rattrapage goes first.
func (s *Service) deleteColumn(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := classes.Locked(ctx, q, a, id)
	if err != nil {
		return err
	}
	x, err := column(r, q, c, true)
	if err != nil {
		return err
	}
	if err := notLab(x); err != nil {
		return err
	}
	// An assignment's column (M5-T02a) goes with its assignment, and only
	// while no student has submitted (their work would go with it): its row
	// locked first, so a save in flight is seen.
	if _, err := q.LockAssignmentOfColumn(ctx, dbq.LockAssignmentOfColumnParams{AssessmentID: x.ID, OrgID: c.OrgID}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if subs, err := q.AssignmentHasSubmissions(ctx, dbq.AssignmentHasSubmissionsParams{AssessmentID: x.ID, OrgID: c.OrgID}); err != nil {
		return err
	} else if subs {
		return httpx.Conflict("has_submissions", "students have submitted to this assignment")
	}
	has, err := q.ColumnHasRattrapage(ctx, dbq.ColumnHasRattrapageParams{AssessmentID: &x.ID, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if has {
		return httpx.Conflict("has_rattrapage", "the column has a rattrapage column: delete it first")
	}
	if n, err := q.DeleteManualColumn(ctx, dbq.DeleteManualColumnParams{ID: x.ID, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
		return err
	} else if n == 0 {
		return httpx.NotFound("not_found")
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "gradebook.column_deleted", "class", c.ID, map[string]any{"assessment": x.ID}); err != nil {
		return err
	}
	return s.book(w, r, q, c, http.StatusOK)
}

// CellView is the answer of a cell's write: the student's line and the
// column's numbers after it.
type CellView struct {
	Student BookRow        `json:"student"`
	Column  BookColumnView `json:"column"`
	// ColumnIDs: the columns the line's cells are positional by, in order.
	// A client whose copy lists others reads the gradebook again.
	ColumnIDs []uuid.UUID `json:"column_ids"`
	// Summary: the gradebook's KPIs after the write (UX11-T01s).
	Summary BookSummary `json:"summary"`
}

// cellTarget locks the class and the column and checks the member: an active
// member of the class (404 otherwise).
func cellTarget(r *http.Request, a auth.Actor, q *dbq.Queries, manualOnly bool) (dbq.Class, dbq.LockGradebookColumnRow, uuid.UUID, error) {
	var none dbq.LockGradebookColumnRow
	id, err := pathID(r, "id")
	if err != nil {
		return dbq.Class{}, none, uuid.Nil, err
	}
	mid, err := pathID(r, "mid")
	if err != nil {
		return dbq.Class{}, none, uuid.Nil, err
	}
	c, err := classes.Locked(r.Context(), q, a, id)
	if err != nil {
		return dbq.Class{}, none, uuid.Nil, err
	}
	x, err := column(r, q, c, manualOnly)
	if err != nil {
		return dbq.Class{}, none, uuid.Nil, err
	}
	ok, err := q.ActiveClassMember(r.Context(), dbq.ActiveClassMemberParams{ID: mid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return dbq.Class{}, none, uuid.Nil, err
	}
	if !ok {
		return dbq.Class{}, none, uuid.Nil, httpx.NotFound("not_found")
	}
	return c, x, mid, nil
}

// cell writes the student's line and the column's numbers as they stand now.
func (s *Service) cell(w http.ResponseWriter, r *http.Request, q *dbq.Queries, c dbq.Class, col, member uuid.UUID) error {
	b, err := LoadBook(r.Context(), q, c, s.now())
	if err != nil {
		return err
	}
	out := CellView{ColumnIDs: make([]uuid.UUID, len(b.Columns)), Summary: b.Summary}
	found := 0
	for j, x := range b.Columns {
		out.ColumnIDs[j] = x.ID
		if x.ID == col {
			out.Column = x
			found++
		}
	}
	for _, x := range b.Students {
		if x.MemberID == member {
			out.Student = x
			found++
			break
		}
	}
	if found != 2 {
		// Beyond the gradebook's bounds (2,000 students, 500 columns).
		return httpx.NotFound("not_found")
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

// setGrade answers PUT /app/classes/{id}/gradebook/columns/{aid}/grades/{mid}
// {value}: 200 {student, column}. A manual column's cell, in the column's
// points (0 to max_points, two decimals at most); null empties it. A save of
// the stored value writes nothing.
func (s *Service) setGrade(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		Value *float64 `json:"value"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	c, x, mid, err := cellTarget(r, a, q, true)
	if err != nil {
		return err
	}
	if err := notPresentation(x); err != nil {
		return err
	}
	ctx := r.Context()
	var n int64
	action := "gradebook.grade_set"
	if in.Value == nil {
		action = "gradebook.grade_cleared"
		n, err = q.DeleteGrade(ctx, dbq.DeleteGradeParams{AssessmentID: x.ID, MemberID: mid, OrgID: c.OrgID})
	} else {
		if !ValidEntry(*in.Value, x.MaxPoints) {
			return httpx.BadRequest("invalid_value", "value is from 0 to the column's points, with two decimals at most")
		}
		n, err = q.UpsertGrade(ctx, dbq.UpsertGradeParams{AssessmentID: x.ID, MemberID: mid, OrgID: c.OrgID, ClassID: c.ID,
			Value: math.Round(*in.Value*100) / 100, UpdatedBy: a.AccountID})
	}
	if err != nil {
		return err
	}
	if n > 0 {
		if err := audit.Org(ctx, q, a, c.OrgID, action, "class", c.ID, map[string]any{"assessment": x.ID, "member": mid}); err != nil {
			return err
		}
		// An assignment's cell (M5-T04a): a value typed here is no longer
		// its rubric's total, so the rubric's scores go; the comment stays.
		if err := q.DropAssignmentRubricScores(ctx, dbq.DropAssignmentRubricScoresParams{AssessmentID: x.ID, MemberID: mid, OrgID: c.OrgID, UpdatedBy: a.AccountID}); err != nil {
			return err
		}
		if err := q.DeleteBlankAssignmentFeedback(ctx, dbq.DeleteBlankAssignmentFeedbackParams{AssessmentID: x.ID, MemberID: mid, OrgID: c.OrgID}); err != nil {
			return err
		}
		if err := ArmAutoRelease(ctx, q, c, x.ID, s.now()); err != nil {
			return err
		}
	}
	return s.cell(w, r, q, c, x.ID, mid)
}

// setOverride answers PUT
// /app/classes/{id}/gradebook/columns/{aid}/overrides/{mid} {value, excused,
// reason}: 200 {student, column}. Any cell, a quiz's or a manual column's:
// either a value (on 20 for a quiz, in the column's points for a manual
// column) or excused, with a reason of 1 to 500 characters.
func (s *Service) setOverride(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		Value   *float64 `json:"value"`
		Excused bool     `json:"excused"`
		Reason  string   `json:"reason"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	in.Reason = strings.Join(strings.Fields(in.Reason), " ")
	if in.Reason == "" || utf8.RuneCountInString(in.Reason) > MaxReasonLen ||
		strings.ContainsFunc(in.Reason, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) {
		return httpx.BadRequest("invalid_reason", "a reason of 1 to 500 characters is required")
	}
	if in.Excused == (in.Value != nil) {
		return httpx.BadRequest("invalid_override", "an override is either a value or excused")
	}
	c, x, mid, err := cellTarget(r, a, q, false)
	if err != nil {
		return err
	}
	if in.Value != nil {
		max := float64(Scale)
		if x.Kind == KindManual {
			max = x.MaxPoints
		}
		if !ValidEntry(*in.Value, max) {
			return httpx.BadRequest("invalid_value", "value is from 0 to 20 for a quiz, to the column's points for a manual column, with two decimals at most")
		}
		v := math.Round(*in.Value*100) / 100
		in.Value = &v
	}
	ctx := r.Context()
	n, err := q.UpsertGradeOverride(ctx, dbq.UpsertGradeOverrideParams{AssessmentID: x.ID, MemberID: mid, OrgID: c.OrgID, ClassID: c.ID,
		Value: in.Value, Excused: in.Excused, Reason: in.Reason, UpdatedBy: a.AccountID})
	if err != nil {
		return err
	}
	if n > 0 {
		if err := audit.Org(ctx, q, a, c.OrgID, "gradebook.override_set", "class", c.ID, map[string]any{"assessment": x.ID, "member": mid, "excused": in.Excused}); err != nil {
			return err
		}
		if err := ArmAutoRelease(ctx, q, c, x.ID, s.now()); err != nil {
			return err
		}
	}
	return s.cell(w, r, q, c, x.ID, mid)
}

// removeOverride answers DELETE
// /app/classes/{id}/gradebook/columns/{aid}/overrides/{mid}: 200 {student,
// column}, the cell back to what it is by itself. Without an override,
// nothing is written.
func (s *Service) removeOverride(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, x, mid, err := cellTarget(r, a, q, false)
	if err != nil {
		return err
	}
	ctx := r.Context()
	n, err := q.DeleteGradeOverride(ctx, dbq.DeleteGradeOverrideParams{AssessmentID: x.ID, MemberID: mid, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if n > 0 {
		if err := audit.Org(ctx, q, a, c.OrgID, "gradebook.override_removed", "class", c.ID, map[string]any{"assessment": x.ID, "member": mid}); err != nil {
			return err
		}
		if err := ArmAutoRelease(ctx, q, c, x.ID, s.now()); err != nil {
			return err
		}
	}
	return s.cell(w, r, q, c, x.ID, mid)
}
