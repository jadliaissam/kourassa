package attempts

// The grading queue of a quiz's essay or code question (M5-T04a), read by
// the class's owner for the speed grader (M5-T04c): every submitted attempt
// (grading or scored) that holds the question, older attempts included (an
// older attempt still grading is otherwise reached only by its address), by
// the student's name, then the attempt; each with the answer, the question's
// points in that attempt and its grade; the question's rubric snapshot.
// Spec: docs/specs/rubrics.md (Rubric grades and feedback).

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/questions"
	"github.com/jadliaissam/kourassa/backend/internal/rubrics"
)

// QueueQuestion is the question of a grading queue, as the quiz's latest
// attempt froze it (none yet: the bank's), with its grading notes.
type QueueQuestion struct {
	ID       uuid.UUID      `json:"id"`
	Kind     string         `json:"kind"`
	PromptMD string         `json:"prompt_md"`
	Data     questions.Data `json:"data"`
	Key      questions.Key  `json:"key"`
}

// QueueAnswer is one attempt's answer to the question. Points: the
// question's in that attempt (the grade's most); Answer the text (null:
// none); Latest whether it is the student's latest attempt; Grade null
// while ungraded.
type QueueAnswer struct {
	AttemptID   uuid.UUID    `json:"attempt_id"`
	MemberID    uuid.UUID    `json:"member_id"`
	Name        string       `json:"name"`
	AttemptNo   int32        `json:"attempt_no"`
	Latest      bool         `json:"latest"`
	State       string       `json:"state"`
	SubmittedAt *time.Time   `json:"submitted_at"`
	Points      float64      `json:"points"`
	Answer      *string      `json:"answer"`
	Grade       *AnswerGrade `json:"grade"`
}

// QuestionQueue is the answer of GET …/questions/{questionId}/grading.
type QuestionQueue struct {
	Question QueueQuestion     `json:"question"`
	Rubric   *rubrics.Attached `json:"rubric"`
	Answers  []QueueAnswer     `json:"answers"`
	Ungraded int               `json:"ungraded"`
}

// questionQueue answers GET
// /app/classes/{id}/quizzes/{qid}/questions/{questionId}/grading:
// QuestionQueue. A question neither in the quiz's items nor in its attempts
// 404; another kind than essay or code 400 not_manual.
func (s *Service) questionQueue(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	_, qid, err := quizOf(r, a, q, false)
	if err != nil {
		return err
	}
	questionID, err := pathID(r, "questionId")
	if err != nil {
		return err
	}
	ctx := r.Context()
	out := QuestionQueue{Question: QueueQuestion{ID: questionID}, Answers: []QueueAnswer{}}
	raw, err := q.QuizQuestionSnapshot(ctx, dbq.QuizQuestionSnapshotParams{QuizID: qid, OrgID: a.ActiveOrgID, QuestionID: questionID})
	switch {
	case err == nil:
		var sn snapshot
		if err := json.Unmarshal(raw, &sn); err != nil {
			return err
		}
		out.Question.Kind, out.Question.PromptMD, out.Question.Data, out.Question.Key = sn.Kind, sn.PromptMD, sn.Data, sn.Key
	case errors.Is(err, pgx.ErrNoRows):
		x, err := q.QuizItemQuestion(ctx, dbq.QuizItemQuestionParams{OwnerID: a.AccountID, QuizID: qid, QuestionID: questionID, OrgID: a.ActiveOrgID})
		if err != nil {
			return noRows(err)
		}
		out.Question.Kind, out.Question.PromptMD = x.Kind, x.PromptMd
		if err := json.Unmarshal(x.Data, &out.Question.Data); err != nil {
			return err
		}
	default:
		return err
	}
	if !questions.Manual(out.Question.Kind) {
		return httpx.BadRequest("not_manual", "only an essay or a code question is graded by hand")
	}
	stored, err := q.QuestionRubricForGrade(ctx, dbq.QuestionRubricForGradeParams{ID: questionID, OwnerID: a.AccountID})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if out.Rubric, err = rubrics.Describe(ctx, q, a.AccountID, stored); err != nil {
		return err
	}
	rows, err := q.QuestionGradingQueue(ctx, dbq.QuestionGradingQueueParams{QuestionID: questionID, QuizID: qid, OrgID: a.ActiveOrgID})
	if err != nil {
		return err
	}
	for _, x := range rows {
		v := QueueAnswer{AttemptID: x.AttemptID, MemberID: x.MemberID, Name: x.DisplayName, AttemptNo: x.AttemptNo, Latest: x.Latest, State: x.State,
			SubmittedAt: x.SubmittedAt, Points: x.Points}
		if len(x.Answer) > 0 {
			var text string
			if json.Unmarshal(x.Answer, &text) == nil {
				v.Answer = &text
			}
		}
		if x.Graded {
			sc, err := rubrics.DecodeScores(x.RubricScores)
			if err != nil {
				return err
			}
			g := AnswerGrade{Points: x.GradePoints, RubricScores: sc}
			if x.GradeComment != nil {
				g.Comment = *x.GradeComment
			}
			if x.GradedAt != nil {
				g.GradedAt = *x.GradedAt
			}
			v.Grade = &g
		} else {
			out.Ungraded++
		}
		out.Answers = append(out.Answers, v)
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}
