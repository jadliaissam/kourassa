package grading

// The gradebook's aggregates and rules of UX11-T01s: each column's
// readiness for publication, the class's summary (the KPIs and the grid's
// filter counts), a column left out of the averages, and the automatic
// release of fully graded manual columns. Spec: docs/specs/gradebook.md
// (Aggregates, Excluding a column, Publishing).

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// A column's readiness for publication, the first that applies.
const (
	// ReadinessToGrade: work waits for the professor's grade.
	ReadinessToGrade = "to_grade"
	// ReadinessEmpty: no graded and no missing cell.
	ReadinessEmpty = "empty"
	// ReadinessCheck: no graded cell, only absences counting 0 (a closed
	// quiz nobody sat).
	ReadinessCheck = "check"
	// ReadinessPending: some students have nothing yet and are not due.
	ReadinessPending = "pending"
	// ReadinessReady: every student graded, absent (0) or excused.
	ReadinessReady = "ready"
)

// AutoSettle is how long a draft manual column of a class in auto mode
// stays as it is after its last write before the automatic release checks
// it: a grade is never sent while it is being typed.
const AutoSettle = classes.AutoReleaseSettle

// readiness is the column's readiness from its counts. A rattrapage column
// is never pending: a student without a rattrapage grade did not sit it.
func readiness(c BookColumnView, rattrapage bool) string {
	switch {
	case c.ToGrade > 0:
		return ReadinessToGrade
	case c.Graded == 0 && c.Missing == 0:
		return ReadinessEmpty
	case c.Graded == 0:
		return ReadinessCheck
	case c.Pending > 0 && !rattrapage:
		return ReadinessPending
	}
	return ReadinessReady
}

// BookSummary is the gradebook's KPIs and the grid's filter counts.
type BookSummary struct {
	// Students listed (the active ones, within the bounds).
	Students int `json:"students"`
	// ClassAverage: the mean of the students' exact finals, cleaned at the
	// millionth; null without any final.
	ClassAverage *float64 `json:"class_average"`
	WithFinal    int      `json:"with_final"`
	// Validated: the students whose rounded final reaches the pass mark.
	Validated int `json:"validated"`
	// WithToGrade: students with a cell waiting for a grade; WithMissing:
	// students with a missing cell (an absence counting 0) in any column.
	WithToGrade int `json:"with_to_grade"`
	WithMissing int `json:"with_missing"`
	// ToGrade: the columns' cells waiting for a grade, summed.
	ToGrade int `json:"to_grade"`
	// Drafts: the columns not published; Ready: those of them whose
	// readiness is ready.
	Drafts int `json:"drafts"`
	Ready  int `json:"ready"`
	// Provisional: the columns not added to the gradebook as final (GF-T01);
	// ProvisionalReady: those of them whose readiness is ready.
	Provisional      int `json:"provisional"`
	ProvisionalReady int `json:"provisional_ready"`
	// CountedCategories: the categories where at least one student has a
	// counted cell, in the categories' order (never null).
	CountedCategories []uuid.UUID `json:"counted_categories"`
}

// summarize computes the book's summary from its columns and lines.
func summarize(b Book) BookSummary {
	out := BookSummary{Students: len(b.Students), CountedCategories: []uuid.UUID{}}
	for _, c := range b.Columns {
		out.ToGrade += c.ToGrade
		if c.Provisional {
			out.Provisional++
			if c.Readiness == ReadinessReady {
				out.ProvisionalReady++
			}
		}
		if c.PublishedAt == nil {
			out.Drafts++
			if c.Readiness == ReadinessReady {
				out.Ready++
			}
		}
	}
	counted := make([]bool, len(b.Categories))
	sum := 0.0
	for _, row := range b.Students {
		if row.Final != nil {
			out.WithFinal++
			sum += *row.Final
		}
		if row.Passed != nil && *row.Passed {
			out.Validated++
		}
		toGrade, missing := false, false
		for _, cell := range row.Cells {
			toGrade = toGrade || cell.ToGrade
			missing = missing || cell.Status == Missing
		}
		if toGrade {
			out.WithToGrade++
		}
		if missing {
			out.WithMissing++
		}
		for i, avg := range row.Averages {
			counted[i] = counted[i] || avg != nil
		}
	}
	if out.WithFinal > 0 {
		avg := clean(sum / float64(out.WithFinal))
		out.ClassAverage = &avg
	}
	for i, c := range b.Categories {
		if counted[i] {
			out.CountedCategories = append(out.CountedCategories, c.ID)
		}
	}
	return out
}

func ptr[T any](v T) *T { return &v }

// ArmAutoRelease sets the automatic release's check of column col, a draft
// manual column of c, at now + AutoSettle, when c is in auto mode (UX11-T01s).
// Called in the transaction of each write that may complete the column (a
// grade, an override, the column's save); a rattrapage, a published or a
// withdrawn column is left alone by the query.
func ArmAutoRelease(ctx context.Context, q *dbq.Queries, c dbq.Class, col uuid.UUID, now time.Time) error {
	if c.GradeRelease != ReleaseAuto {
		return nil
	}
	return q.ArmAutoRelease(ctx, dbq.ArmAutoReleaseParams{At: ptr(now.Add(AutoSettle)), ID: col, OrgID: c.OrgID})
}

// setExcluded answers PUT /app/classes/{id}/gradebook/columns/{aid}/excluded
// {excluded}: 200, the gradebook. Any column of the gradebook but a
// rattrapage (409 rattrapage_column: it follows its exam). The same value
// again writes nothing.
func (s *Service) setExcluded(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		Excluded *bool `json:"excluded"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Excluded == nil {
		return httpx.BadRequest("invalid_excluded", "excluded is true or false")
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
	x, err := column(r, q, c, false)
	if err != nil {
		return err
	}
	if x.ReplacesAssessmentID != nil {
		return httpx.Conflict("rattrapage_column", "a rattrapage column follows its exam: exclude the exam")
	}
	n, err := q.SetColumnExcluded(ctx, dbq.SetColumnExcludedParams{Excluded: *in.Excluded, ID: x.ID, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if n > 0 {
		if err := audit.Org(ctx, q, a, c.OrgID, "gradebook.column_excluded", "class", c.ID, map[string]any{"assessment": x.ID, "excluded": *in.Excluded}); err != nil {
			return err
		}
	}
	return s.book(w, r, q, c, http.StatusOK)
}
