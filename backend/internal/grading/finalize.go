package grading

// Final grades, apart from their publication (GF-T01). A column's marks are
// provisional until the professor adds them to the gradebook as final: the
// professor sees them, and they count in no average and no final. Final and
// published are two switches: a column may be final and not published (the
// professor's gradebook counts it, students see nothing), published and not
// final (students see the marks, marked as not counting yet), both or none.
// Spec: docs/specs/gradebook.md (Final, then published).

import (
	"net/http"
	"slices"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// FinalizeView is the answer of the finalize routes: the gradebook, and the
// columns the action changed.
type FinalizeView struct {
	GradebookView
	Changed int `json:"changed"`
}

// finalizeRoute answers POST /app/classes/{id}/gradebook/finalize
// {assessment_ids} or {all: true}, and POST …/unfinalize {assessment_ids}
// (final false): 200 {the gradebook, changed}. Finalizing adds the columns'
// marks to the gradebook (its averages and its final); unfinalizing takes
// them back to provisional. Nobody is told: students see only what is
// published, whatever its switch. Columns already so are left as they are;
// ids that are not columns of the class's gradebook are refused (400
// invalid_columns). Finalizing a column with work waiting for a grade is
// refused (409 ungraded_work) unless confirm_ungraded.
func (s *Service) finalizeRoute(final bool) handler {
	return func(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
		var in struct {
			AssessmentIDs   []uuid.UUID `json:"assessment_ids"`
			All             bool        `json:"all"`
			ConfirmUngraded bool        `json:"confirm_ungraded"`
		}
		if err := httpx.DecodeJSON(w, r, &in); err != nil {
			return err
		}
		if (in.All && !final) || in.All == (len(in.AssessmentIDs) > 0) || len(in.AssessmentIDs) > MaxPublishColumns {
			return httpx.BadRequest("invalid_columns", "give assessment_ids (1 to 600 columns of the gradebook), or all to finalize every column")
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
		ids := in.AssessmentIDs
		if in.All {
			if ids, err = q.ProvisionalColumnIDs(ctx, dbq.ProvisionalColumnIDsParams{ClassID: c.ID, OrgID: c.OrgID}); err != nil {
				return err
			}
		} else {
			seen := make(map[uuid.UUID]bool, len(ids))
			for _, x := range ids {
				seen[x] = true
			}
			n, err := q.CountGradebookColumns(ctx, dbq.CountGradebookColumnsParams{Ids: ids, ClassID: c.ID, OrgID: c.OrgID})
			if err != nil {
				return err
			}
			if int(n) != len(seen) {
				return httpx.BadRequest("invalid_columns", "assessment_ids are columns of the class's gradebook")
			}
		}
		now := s.now()
		if final && !in.ConfirmUngraded && len(ids) > 0 {
			// Work handed in and not graded is left out of the averages: the
			// professor says so before the column counts.
			book, err := LoadBook(ctx, q, c, now)
			if err != nil {
				return err
			}
			for _, col := range book.Columns {
				if col.ToGrade > 0 && col.Provisional && slices.Contains(ids, col.ID) {
					return httpx.Conflict("ungraded_work", "work waits for a grade in these columns: grade it, or confirm with confirm_ungraded")
				}
			}
		}
		var done []uuid.UUID
		if len(ids) > 0 {
			if final {
				done, err = q.FinalizeGrades(ctx, dbq.FinalizeGradesParams{Now: &now, Ids: ids, ClassID: c.ID, OrgID: c.OrgID})
			} else {
				done, err = q.UnfinalizeGrades(ctx, dbq.UnfinalizeGradesParams{Ids: ids, ClassID: c.ID, OrgID: c.OrgID})
			}
			if err != nil {
				return err
			}
		}
		if len(done) > 0 {
			action := "gradebook.finalized"
			if !final {
				action = "gradebook.unfinalized"
			}
			if err := audit.Org(ctx, q, a, c.OrgID, action, "class", c.ID, map[string]any{"assessments": done}); err != nil {
				return err
			}
		}
		b, err := LoadBook(ctx, q, c, now)
		if err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "no-store")
		return httpx.JSON(w, http.StatusOK, FinalizeView{GradebookView: GradebookView{Rules: rulesOf(c), Book: b, ServerTime: now}, Changed: len(done)})
	}
}
