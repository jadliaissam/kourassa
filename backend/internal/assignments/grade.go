package assignments

// Rubric grades and feedback (M5-T04a). An assignment's grade stays its
// gradebook cell (grades); beside it the professor writes feedback: an
// overall comment and, with the assignment's rubric, each criterion's score
// (assignment_feedback). One write sets both, under the class's lock, the
// column's and the assignment's (the rubric's attach and detach take the
// same, so a grade and a detach never cross). The grading queue lists the
// class's students with their submission, cell and feedback for the speed
// grader (M5-T04b). Students receive none of it yet (M5-T05). Spec:
// docs/specs/rubrics.md (Rubric grades and feedback).

import (
	"context"
	"math"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/rubrics"
)

// gradeBodyLimit: a grade with its rubric scores (20 criteria, a comment of
// 1,000 characters each, escaped).
const gradeBodyLimit = 1 << 20

// Override is an override of a student's cell (the gradebook's): a value
// or excused.
type Override struct {
	Value   *float64 `json:"value"`
	Excused bool     `json:"excused"`
}

// GradingRow is a student of the class in the grading queue: their
// submission's latest revision (null: none), extension, cell (value null:
// empty), override (null: none; it wins over the cell) and feedback.
// Ungraded: submitted, without a value or an override.
type GradingRow struct {
	MemberID       uuid.UUID       `json:"member_id"`
	Name           string          `json:"name"`
	Submission     *Submitted      `json:"submission"`
	ExtensionUntil *time.Time      `json:"extension_until"`
	Value          *float64        `json:"value"`
	GradedAt       *time.Time      `json:"graded_at"`
	Override       *Override       `json:"override"`
	Comment        string          `json:"comment"`
	RubricScores   *rubrics.Scores `json:"rubric_scores"`
	FeedbackAt     *time.Time      `json:"feedback_at"`
	Ungraded       bool            `json:"ungraded"`
	// The late penalty (UX9-T01s). LateMinutes: how late the latest save is
	// (rounded up; 0 on time or none). RulePenalty: the points the class's
	// rule takes off for it now, what a grade written now gets (null: none).
	// LatePenalty and PointsBefore: the penalty applied to the cell's value
	// and the grade before it (null: none).
	LateMinutes  int      `json:"late_minutes"`
	RulePenalty  *float64 `json:"rule_penalty"`
	LatePenalty  *float64 `json:"late_penalty"`
	PointsBefore *float64 `json:"points_before"`
}

// GradingAssignment is the assignment of the queue.
type GradingAssignment struct {
	ID        uuid.UUID  `json:"id"`
	Title     string     `json:"title"`
	State     string     `json:"state"`
	MaxPoints float64    `json:"max_points"`
	ClosesAt  *time.Time `json:"closes_at"`
}

// GradingQueue is the answer of GET …/{aid}/grading, with the class's
// late-penalty rule (UX9-T01s; null: none).
type GradingQueue struct {
	Assignment  GradingAssignment `json:"assignment"`
	Rubric      *rubrics.Attached `json:"rubric"`
	Students    []GradingRow      `json:"students"`
	Ungraded    int               `json:"ungraded"`
	LatePenalty *LatePenalty      `json:"late_penalty"`
}

// lateOf is what a row's late penalty is read against: the class's rule and
// the assignment's due date and points.
type lateOf struct {
	rule      *LatePenalty
	due       *time.Time
	maxPoints float64
}

// queue reads the grading queue of assignment x of class c.
func queue(ctx context.Context, q *dbq.Queries, c dbq.Class, x dbq.GetAssignmentRow) (GradingQueue, error) {
	out := GradingQueue{Assignment: GradingAssignment{ID: x.ID, Title: x.Title, State: x.State, MaxPoints: x.MaxPoints, ClosesAt: x.ClosesAt},
		Students: []GradingRow{}, LatePenalty: RuleOf(c)}
	lo := lateOf{rule: out.LatePenalty, due: x.ClosesAt, maxPoints: x.MaxPoints}
	var err error
	if out.Rubric, err = rubrics.Describe(ctx, q, c.OwnerID, x.Rubric); err != nil {
		return out, err
	}
	fs, err := q.AssignmentLatestFiles(ctx, dbq.AssignmentLatestFilesParams{AssessmentID: x.ID, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return out, err
	}
	files := map[uuid.UUID][]File{}
	for _, f := range fs {
		files[f.MemberID] = append(files[f.MemberID], fileView(f.ID, f.Name, f.Mime, f.Size))
	}
	rows, err := q.AssignmentGradingQueue(ctx, dbq.AssignmentGradingQueueParams{AssessmentID: x.ID, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return out, err
	}
	for _, y := range rows {
		v, err := gradingRow(y, files[y.MemberID], lo)
		if err != nil {
			return out, err
		}
		if v.Ungraded {
			out.Ungraded++
		}
		out.Students = append(out.Students, v)
	}
	return out, nil
}

// gradingRow builds a student's row of the queue.
func gradingRow(y dbq.AssignmentGradingQueueRow, files []File, lo lateOf) (GradingRow, error) {
	v := GradingRow{MemberID: y.MemberID, Name: y.DisplayName, ExtensionUntil: y.ExtensionUntil, GradedAt: y.GradedAt, FeedbackAt: y.FeedbackAt}
	if y.SubmissionID != nil {
		sub := Submitted{ID: *y.SubmissionID, Files: files}
		if sub.Files == nil {
			sub.Files = []File{}
		}
		if y.Rev != nil {
			sub.Rev = *y.Rev
		}
		if y.TextMd != nil {
			sub.TextMD = *y.TextMd
		}
		if y.SubmittedAt != nil {
			sub.UpdatedAt = *y.SubmittedAt
		}
		v.Submission = &sub
	}
	if y.Graded {
		val := y.Value
		v.Value = &val
	}
	if y.Overridden {
		o := Override{Excused: y.OverrideExcused}
		if y.HasOverrideValue {
			val := y.OverrideValue
			o.Value = &val
		}
		v.Override = &o
	}
	if y.Comment != nil {
		v.Comment = *y.Comment
	}
	var err error
	if v.RubricScores, err = rubrics.DecodeScores(y.RubricScores); err != nil {
		return v, err
	}
	v.Ungraded = v.Submission != nil && !y.Graded && !y.Overridden
	late := Lateness(y.SubmittedAt, lo.due, y.ExtensionUntil)
	v.LateMinutes = lateMinutes(late)
	if d := lo.rule.Deduction(late, lo.maxPoints); d > 0 {
		v.RulePenalty = &d
	}
	if y.LatePenalty > 0 {
		p, b := y.LatePenalty, y.PointsBefore
		v.LatePenalty, v.PointsBefore = &p, &b
	}
	return v, nil
}

// gradingQueue answers GET /app/classes/{id}/assignments/{aid}/grading:
// GradingQueue, the class's active students by name (then id).
func (s *Service) gradingQueue(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, err := class(r, a, q, false)
	if err != nil {
		return err
	}
	id, err := pathID(r, "aid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	x, err := q.GetAssignment(ctx, dbq.GetAssignmentParams{ID: id, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	out, err := queue(ctx, q, c, x)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

// setGrade answers PUT /app/classes/{id}/assignments/{aid}/grades/{memberId}
// {points, comment, rubric_scores}: {student: GradingRow, ungraded}. The
// body is the whole grade: with rubric_scores, the cell is their total
// (capped at the column's points; points sent beside them must be it, 400
// points_mismatch); else points (0 to the column's points, two decimals,
// 400 invalid_points); neither: the cell is emptied (the gradebook's empty
// value). The comment (at most 2,000 characters, 400 invalid_comment) is
// kept beside it; an empty comment without scores leaves no feedback. An
// active student of the class (404 otherwise); a cell under an override
// 409 grade_overridden (the override wins: remove it in the gradebook
// first). Nothing changed writes nothing.
//
// The late penalty (UX9-T01s): a grade of a submission saved past the
// student's deadline, in a class with a late-penalty rule, is the body's
// points (or the rubric's total) minus the rule's deduction (at least 0);
// the grade before and the deduction are kept in the feedback (the row's
// points_before and late_penalty). Written again, it is computed again.
func (s *Service) setGrade(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		Points       *float64        `json:"points"`
		Comment      string          `json:"comment"`
		RubricScores *rubrics.Scores `json:"rubric_scores"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, gradeBodyLimit); err != nil {
		return err
	}
	mid, err := pathID(r, "memberId")
	if err != nil {
		return err
	}
	// The class's lock, the column's, the assignment's row (the rubric's
	// attach and detach, and the gradebook's cell writes, take the class's
	// first).
	c, col, _, err := locked(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	cell, err := q.AssignmentCell(ctx, dbq.AssignmentCellParams{AssessmentID: col.ID, MemberID: mid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	if in.Points != nil && !grading.ValidEntry(*in.Points, col.MaxPoints) {
		return httpx.BadRequest("invalid_points", "points are 0 to the assignment's points, with two decimals at most")
	}
	comment, ok := rubrics.CleanComment(in.Comment, rubrics.MaxGradeComment)
	if !ok {
		return httpx.BadRequest("invalid_comment", "a comment has at most 2,000 characters")
	}
	x, err := q.GetAssignment(ctx, dbq.GetAssignmentParams{ID: col.ID, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	var (
		value  *float64
		scores []byte
	)
	if in.Points != nil {
		v := math.Round(*in.Points*100) / 100
		value = &v
	}
	if in.RubricScores != nil {
		snap, err := rubrics.Decode(x.Rubric)
		if err != nil {
			return err
		}
		stored, total, err := rubrics.Score(snap, *in.RubricScores, col.MaxPoints)
		if err != nil {
			return err
		}
		if value != nil && !rubrics.SameTotal(*value, total) {
			return httpx.BadRequest("points_mismatch", "the points are the rubric's total")
		}
		value, scores = &total, stored
	}
	if cell.Overridden {
		return httpx.Conflict("grade_overridden", "this grade is overridden in the gradebook: remove the override first")
	}
	var before, penalty *float64
	if value != nil {
		// At most the points the grade has: the stored penalty is what was lost.
		if d := math.Min(RuleOf(c).Deduction(Lateness(cell.SubmittedAt, col.ClosesAt, cell.ExtensionUntil), col.MaxPoints), *value); d > 0 {
			b, after := *value, apply(*value, d)
			before, penalty, value = &b, &d, &after
		}
	}
	var n int64
	if value == nil {
		n, err = q.DeleteGrade(ctx, dbq.DeleteGradeParams{AssessmentID: col.ID, MemberID: mid, OrgID: c.OrgID})
	} else {
		n, err = q.UpsertGrade(ctx, dbq.UpsertGradeParams{AssessmentID: col.ID, MemberID: mid, OrgID: c.OrgID, ClassID: c.ID, Value: *value, UpdatedBy: a.AccountID})
	}
	if err != nil {
		return err
	}
	var m int64
	if comment == "" && scores == nil && penalty == nil {
		m, err = q.DeleteAssignmentFeedback(ctx, dbq.DeleteAssignmentFeedbackParams{AssessmentID: col.ID, MemberID: mid, OrgID: c.OrgID})
	} else {
		m, err = q.SetAssignmentFeedback(ctx, dbq.SetAssignmentFeedbackParams{AssessmentID: col.ID, MemberID: mid, OrgID: c.OrgID, ClassID: c.ID,
			Comment: comment, RubricScores: scores, UpdatedBy: a.AccountID, PointsBefore: before, LatePenalty: penalty})
	}
	if err != nil {
		return err
	}
	if n+m > 0 {
		// IDs only: never the points or the comment (docs/specs/audit.md).
		if err := audit.Org(ctx, q, a, c.OrgID, "assignment.graded", "assessment", col.ID, map[string]any{"member": mid}); err != nil {
			return err
		}
	}
	if n > 0 {
		// The grade may complete the column: the automatic release checks
		// it later (UX11-T01s).
		if err := grading.ArmAutoRelease(ctx, q, c, col.ID, s.now()); err != nil {
			return err
		}
	}
	// The student's row and the assignment's ungraded count, as the queue reads them.
	y, err := q.AssignmentGradingRow(ctx, dbq.AssignmentGradingRowParams{AssessmentID: col.ID, MemberID: mid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	fs, err := q.AssignmentLatestFiles(ctx, dbq.AssignmentLatestFilesParams{AssessmentID: col.ID, ClassID: c.ID, OrgID: c.OrgID, MemberID: &mid})
	if err != nil {
		return err
	}
	files := make([]File, 0, len(fs))
	for _, f := range fs {
		files = append(files, fileView(f.ID, f.Name, f.Mime, f.Size))
	}
	v, err := gradingRow(dbq.AssignmentGradingQueueRow(y), files, lateOf{rule: RuleOf(c), due: col.ClosesAt, maxPoints: col.MaxPoints})
	if err != nil {
		return err
	}
	ungraded, err := q.AssignmentUngraded(ctx, dbq.AssignmentUngradedParams{AssessmentID: col.ID, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"student": v, "ungraded": ungraded})
}
