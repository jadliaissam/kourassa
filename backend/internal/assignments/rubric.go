package assignments

// Attaching a rubric (M5-T03b): the class's owner attaches one of their
// rubrics to an assignment, a draft or an open one. The assignment keeps a
// snapshot (rubrics.Snapshot); editing or deleting the library rubric later
// changes nothing. Detaching or replacing it is refused once the
// assignment's column holds a grade or an override for any student (409
// rubric_in_use): the gradebook's cell writes hold the class's lock, as
// these do, so a grade and a detach never cross. Spec: docs/specs/rubrics.md
// (Attaching a rubric).

import (
	"net/http"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/rubrics"
)

// setRubric answers PUT /app/classes/{id}/assignments/{aid}/rubric
// {rubric_id} and DELETE … (no body): {rubric, item_points, graded}.
// rubric_id is one of the professor's rubrics (404 rubric_not_found); the
// same rubric unchanged since it was attached writes nothing; detaching none
// writes nothing.
func (s *Service) setRubric(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	remove := r.Method == http.MethodDelete
	var in rubrics.AttachInput
	if !remove {
		if err := httpx.DecodeJSON(w, r, &in); err != nil {
			return err
		}
	}
	// The class's lock, the column's, the assignment's row: the gradebook's
	// cell writes take the class's first.
	c, col, _, err := locked(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	cur, err := q.GetAssignment(ctx, dbq.GetAssignmentParams{ID: col.ID, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	graded := func() (bool, error) {
		return q.AssignmentGraded(ctx, dbq.AssignmentGradedParams{ID: col.ID, OrgID: c.OrgID})
	}
	var ch rubrics.Change
	if remove {
		ch, err = rubrics.Detach(cur.Rubric, graded)
	} else {
		ch, err = rubrics.Attach(ctx, q, a.AccountID, in, cur.Rubric, s.now(), graded)
	}
	if err != nil {
		return err
	}
	stored := cur.Rubric
	if ch.Changed {
		stored = ch.Stored
		if err := q.SetAssignmentRubric(ctx, dbq.SetAssignmentRubricParams{ID: col.ID, ClassID: c.ID, OrgID: c.OrgID, Rubric: stored}); err != nil {
			return err
		}
		action := "assignment.rubric_attached"
		if remove {
			action = "assignment.rubric_detached"
		}
		if err := audit.Org(ctx, q, a, c.OrgID, action, "assessment", col.ID, ch.Meta(nil)); err != nil {
			return err
		}
	}
	g, err := graded()
	if err != nil {
		return err
	}
	return rubrics.Answer(w, r, q, a.AccountID, stored, col.MaxPoints, g)
}

// setShowRubric answers PUT /app/classes/{id}/assignments/{aid}/show-rubric
// {show_rubric}: {assignment}. "Montrer la grille" (M5-T05): once the
// assignment's grades are published, its students read each criterion's
// level, points and comment beside their overall comment; off (the
// default), the total and the comment only. Allowed with or without a
// rubric attached, before or after the publication (a student sees the
// change at their next read). The same value again writes nothing.
func (s *Service) setShowRubric(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		ShowRubric *bool `json:"show_rubric"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.ShowRubric == nil {
		return httpx.BadRequest("invalid_show_rubric", "show_rubric is true or false")
	}
	c, col, _, err := locked(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	n, err := q.SetAssignmentShowRubric(ctx, dbq.SetAssignmentShowRubricParams{ShowRubric: *in.ShowRubric, ID: col.ID, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if n > 0 {
		if err := audit.Org(ctx, q, a, c.OrgID, "assignment.show_rubric_set", "assessment", col.ID, map[string]any{"show_rubric": *in.ShowRubric}); err != nil {
			return err
		}
	}
	return s.answer(w, r, q, c, col.ID, http.StatusOK)
}
