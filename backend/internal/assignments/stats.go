package assignments

// Assignment stats (UX9-T01s): per assignment, over the class's active
// students, computed from one read of the submissions, extensions, cells and
// overrides of the class's assignments. Spec: docs/specs/assignments.md
// (Stats, reminders and the late penalty).

import (
	"context"
	"math"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// Stats are an assignment's numbers over the class's active students.
//   - Submitted: handed in (on time or late); Late: of them, saved last past
//     the student's deadline (the due date, or their extension's end when
//     later).
//   - Graded: of the submitted, with a grade or an override in the column;
//     ToGrade: the others (the grading queue's ungraded).
//   - NotSubmitted: Students - Submitted; NotSubmittedExpired: of them, with
//     an extension that ended.
//   - Extensions: the students extended past the due date (running or over,
//     submitted or not).
//   - Average: the provisional average of the graded submissions in the
//     assignment's points (an override's value in place of the cell; an
//     excused one left out), over Averaged of them; null: none.
type Stats struct {
	Students            int      `json:"students"`
	Submitted           int      `json:"submitted"`
	Late                int      `json:"late"`
	Graded              int      `json:"graded"`
	ToGrade             int      `json:"to_grade"`
	NotSubmitted        int      `json:"not_submitted"`
	NotSubmittedExpired int      `json:"not_submitted_expired"`
	Extensions          int      `json:"extensions"`
	Average             *float64 `json:"average"`
	Averaged            int      `json:"averaged"`
}

// Counts are the list's filters: every assignment, those with submissions to
// grade, open before their due date, open past it, published, drafts.
type Counts struct {
	All       int `json:"all"`
	ToGrade   int `json:"to_grade"`
	Open      int `json:"open"`
	PastDue   int `json:"past_due"`
	Published int `json:"published"`
	Drafts    int `json:"drafts"`
}

// due is an assignment's due date by id, for the stats.
type due map[uuid.UUID]*time.Time

// stats computes the stats of the class's assignments in ds (one read and the
// class's student count).
func stats(ctx context.Context, q *dbq.Queries, c dbq.Class, ds due, now time.Time) (map[uuid.UUID]*Stats, error) {
	out := make(map[uuid.UUID]*Stats, len(ds))
	if len(ds) == 0 {
		return out, nil
	}
	n, err := q.AssignmentStudents(ctx, dbq.AssignmentStudentsParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(ds))
	sums := make(map[uuid.UUID]float64, len(ds))
	for id := range ds {
		ids = append(ids, id)
		out[id] = &Stats{Students: int(n)}
	}
	rows, err := q.AssignmentStatsRows(ctx, dbq.AssignmentStatsRowsParams{Ids: ids, OrgID: c.OrgID, ClassID: c.ID})
	if err != nil {
		return nil, err
	}
	for _, x := range rows {
		st, ok := out[x.AssessmentID]
		if !ok {
			continue
		}
		closes := ds[x.AssessmentID]
		extended := x.ExtensionUntil != nil && closes != nil && x.ExtensionUntil.After(*closes)
		if extended {
			st.Extensions++
		}
		if x.SubmittedAt == nil {
			if extended && !x.ExtensionUntil.After(now) {
				st.NotSubmittedExpired++
			}
			continue
		}
		st.Submitted++
		if Lateness(x.SubmittedAt, closes, x.ExtensionUntil) > 0 {
			st.Late++
		}
		if !x.Graded && !x.Overridden {
			st.ToGrade++
			continue
		}
		st.Graded++
		switch {
		case x.Overridden && x.HasOverrideValue:
			sums[x.AssessmentID] += x.OverrideValue
			st.Averaged++
		case x.Overridden:
			// Excused (or an override without a value): not averaged.
		default:
			sums[x.AssessmentID] += x.Value
			st.Averaged++
		}
	}
	for id, st := range out {
		st.NotSubmitted = max(0, st.Students-st.Submitted)
		if st.Averaged > 0 {
			v := math.Round(sums[id]/float64(st.Averaged)*100) / 100
			st.Average = &v
		}
	}
	return out, nil
}

// countsOf counts the list's filters.
func countsOf(list []Summary, now time.Time) Counts {
	c := Counts{All: len(list)}
	for _, x := range list {
		if x.Stats != nil && x.Stats.ToGrade > 0 {
			c.ToGrade++
		}
		if x.PublishedAt != nil {
			c.Published++
		}
		switch {
		case x.State == Draft:
			c.Drafts++
		case x.ClosesAt != nil && !x.ClosesAt.After(now):
			c.PastDue++
		default:
			c.Open++
		}
	}
	return c
}
