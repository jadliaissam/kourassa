package quizzes

// Quiz review modes (M5-T06): the professor picks what the students see of
// their attempts once the quiz's review is open (closed for everyone,
// extensions included, no attempt in progress, grades published): the
// score only (the default), their answers, or their answers and the key;
// and, for the essay and code answers graded with a rubric, whether the
// rubric's detail is shown ("Montrer la grille", assessments.show_rubric,
// M5-T05's setting). Allowed in every state, like the title. Spec:
// docs/specs/attempts.md (Review modes), docs/specs/quizzes.md.

import (
	"net/http"
	"slices"

	"github.com/jadliaissam/kourassa/backend/internal/attempts"
	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// setReview answers PUT /app/classes/{id}/quizzes/{qid}/review
// {review_mode, show_rubric}: 200 {quiz}. Either field may be left out (it
// keeps its value); review_mode is score, answers or key (400
// invalid_review_mode); show_rubric a boolean (400 invalid_review when
// neither is given). Any state; a read-only class 409, another professor's
// 404. The same values again write nothing. Audit quiz.review_set.
func (s *Service) setReview(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		ReviewMode *string `json:"review_mode"`
		ShowRubric *bool   `json:"show_rubric"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.ReviewMode == nil && in.ShowRubric == nil {
		return httpx.BadRequest("invalid_review", "review_mode or show_rubric is required")
	}
	if in.ReviewMode != nil && !slices.Contains(attempts.ReviewModes, *in.ReviewMode) {
		return httpx.BadRequest("invalid_review_mode", "review_mode is score, answers or key")
	}
	c, qid, err := target(r, a, q, true)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if _, err := q.LockQuiz(ctx, dbq.LockQuizParams{ID: qid, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
		return noRows(err)
	}
	x, err := q.GetQuiz(ctx, dbq.GetQuizParams{ID: qid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	mode, show := x.ReviewMode, x.ShowRubric
	if in.ReviewMode != nil {
		mode = *in.ReviewMode
	}
	if in.ShowRubric != nil {
		show = *in.ShowRubric
	}
	n, err := q.SetQuizReview(ctx, dbq.SetQuizReviewParams{ReviewMode: mode, ShowRubric: show, ID: qid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if n > 0 {
		if err := audit.Org(ctx, q, a, c.OrgID, "quiz.review_set", "assessment", qid, map[string]any{"review_mode": mode, "show_rubric": show}); err != nil {
			return err
		}
	}
	return s.answer(w, r, a, q, c, qid, http.StatusOK)
}
