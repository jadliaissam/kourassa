package attempts

// Grading essay and code answers (M5-T01c). The class's owner reads one
// attempt of a quiz (each question as the attempt froze it, with its key,
// the student's answer and what it earned) and grades its essay and code
// answers: points (0 to the question's points in the attempt, two decimals)
// and a comment. The attempt's score is its other questions' points plus
// the grades given; it is scored once each essay and code answer is graded,
// grading until then. A regrade changes the score. Spec:
// docs/specs/attempts.md (Grading essay and code answers).

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/questions"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
	"github.com/jadliaissam/kourassa/backend/internal/rubrics"
)

// MaxGradeComment bounds a grade's comment, in characters.
const MaxGradeComment = rubrics.MaxGradeComment

// gradeBodyLimit: a grade with its rubric scores (20 criteria, a comment of
// 1,000 characters each, escaped).
const gradeBodyLimit = 1 << 20

// AnswerGrade is the professor's grade of an essay or a code answer: its
// rubric scores (M5-T04a) when it was made with the question's rubric (null:
// plain points, also a grade given before a rubric was attached).
type AnswerGrade struct {
	Points       float64         `json:"points"`
	Comment      string          `json:"comment"`
	RubricScores *rubrics.Scores `json:"rubric_scores"`
	GradedAt     time.Time       `json:"graded_at"`
}

// ReviewQuestion is one question of an attempt as its professor reads it:
// the attempt's own copy (data with the choices or words in the attempt's
// order, the key, the grading notes), the student's answer as stored (null:
// none) and the points it earned (an essay or a code answer: its grade's,
// null while ungraded).
type ReviewQuestion struct {
	QuestionID uuid.UUID       `json:"question_id"`
	Position   int32           `json:"position"`
	Kind       string          `json:"kind"`
	PromptMD   string          `json:"prompt_md"`
	Points     float64         `json:"points"`
	Data       questions.Data  `json:"data"`
	Key        questions.Key   `json:"key"`
	Answer     json.RawMessage `json:"answer"`
	Earned     *float64        `json:"earned"`
	Grade      *AnswerGrade    `json:"grade"`
	// PoolTitle: the title of the draw the question was drawn from (M10-T01c);
	// null for a hand-picked question, "" for a draw without a title.
	PoolTitle *string `json:"pool_title"`
}

// Review is an attempt as its professor reads it. Score: the points so far
// (an attempt still grading: without its ungraded answers); MaxPoints the
// attempt's total.
type Review struct {
	ID          uuid.UUID        `json:"id"`
	MemberID    uuid.UUID        `json:"member_id"`
	Name        string           `json:"name"`
	AttemptNo   int32            `json:"attempt_no"`
	State       string           `json:"state"`
	StartedAt   time.Time        `json:"started_at"`
	SubmittedAt *time.Time       `json:"submitted_at"`
	Score       float64          `json:"score"`
	MaxPoints   float64          `json:"max_points"`
	Ungraded    int              `json:"ungraded"`
	Questions   []ReviewQuestion `json:"questions"`
	account     uuid.UUID        // the student's, for the event
}

// noRows turns a missing row into 404 not_found.
func noRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	}
	return err
}

// ownedQuiz checks that the quiz of the path is the class's and the class
// the caller's (404 otherwise). write: the class's row lock, and a
// read-only class 409.
func ownedQuiz(r *http.Request, a auth.Actor, q *dbq.Queries, write bool) (cid, qid, aid uuid.UUID, err error) {
	if cid, qid, err = quizOf(r, a, q, write); err != nil {
		return
	}
	aid, err = pathID(r, "aid")
	return
}

// quizOf checks the class and the quiz of the path (ownedQuiz without an attempt).
func quizOf(r *http.Request, a auth.Actor, q *dbq.Queries, write bool) (cid, qid uuid.UUID, err error) {
	if cid, err = pathID(r, "id"); err != nil {
		return
	}
	if qid, err = pathID(r, "qid"); err != nil {
		return
	}
	ctx := r.Context()
	if write {
		if _, err = classes.Locked(ctx, q, a, cid); err != nil {
			return
		}
	}
	x, err := q.OwnedQuiz(ctx, dbq.OwnedQuizParams{ID: qid, OrgID: a.ActiveOrgID, OwnerID: a.AccountID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && x.ClassID != cid) {
		return cid, qid, httpx.NotFound("not_found")
	}
	return cid, qid, err
}

// review reads an attempt for its professor: its questions, answers and
// grades, and the score they make (sum).
func review(ctx context.Context, q *dbq.Queries, org, qid, aid uuid.UUID) (Review, error) {
	t, err := q.ProfessorAttempt(ctx, dbq.ProfessorAttemptParams{ID: aid, QuizID: qid, OrgID: org})
	if err != nil {
		return Review{}, noRows(err)
	}
	rows, err := q.ReviewAttemptQuestions(ctx, dbq.ReviewAttemptQuestionsParams{AttemptID: aid, OrgID: org})
	if err != nil {
		return Review{}, err
	}
	as, err := q.AttemptAnswers(ctx, dbq.AttemptAnswersParams{AttemptID: aid, OrgID: org})
	if err != nil {
		return Review{}, err
	}
	answers := make(map[uuid.UUID][]byte, len(as))
	for _, x := range as {
		answers[x.QuestionID] = x.Answer
	}
	gs, err := q.AnswerGrades(ctx, dbq.AnswerGradesParams{AttemptID: aid, OrgID: org})
	if err != nil {
		return Review{}, err
	}
	grades := make(map[uuid.UUID]AnswerGrade, len(gs))
	for _, g := range gs {
		sc, err := rubrics.DecodeScores(g.RubricScores)
		if err != nil {
			return Review{}, err
		}
		grades[g.QuestionID] = AnswerGrade{Points: g.Points, Comment: g.Comment, RubricScores: sc, GradedAt: g.UpdatedAt}
	}
	out := Review{ID: t.ID, MemberID: t.MemberID, Name: t.DisplayName, AttemptNo: t.AttemptNo, State: t.State, StartedAt: t.StartedAt,
		SubmittedAt: t.SubmittedAt, Questions: make([]ReviewQuestion, 0, len(rows)), account: t.AccountID}
	// The raw points, rounded once at the end, as the sweeper scores
	// (rounding each question first would move a score of partial credits).
	sum := 0.0
	for _, x := range rows {
		var sn snapshot
		if err := json.Unmarshal(x.Snapshot, &sn); err != nil {
			return Review{}, err
		}
		v := ReviewQuestion{QuestionID: x.QuestionID, Position: x.Position, Kind: sn.Kind, PromptMD: sn.PromptMD, Points: x.Points, Data: sn.Data, Key: sn.Key,
			Answer: json.RawMessage("null"), PoolTitle: x.PoolTitle}
		if a := answers[x.QuestionID]; len(a) > 0 {
			v.Answer = a
		}
		out.MaxPoints += x.Points
		if questions.Manual(sn.Kind) {
			if g, ok := grades[x.QuestionID]; ok {
				g := g
				v.Grade, v.Earned = &g, &g.Points
				sum += g.Points
			} else {
				out.Ungraded++
			}
		} else {
			p, err := Points(x.Snapshot, x.Points, answers[x.QuestionID])
			if err != nil {
				return Review{}, err
			}
			sum += p
			shown := math.Round(p*100) / 100
			v.Earned = &shown
		}
		out.Questions = append(out.Questions, v)
	}
	out.Score = math.Round(sum*100) / 100
	return out, nil
}

// getReview answers GET /app/classes/{id}/quizzes/{qid}/attempts/{aid}:
// {attempt: Review}, for the class's owner (another professor's 404).
func (s *Service) getReview(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	_, qid, aid, err := ownedQuiz(r, a, q, false)
	if err != nil {
		return err
	}
	v, err := review(r.Context(), q, a.ActiveOrgID, qid, aid)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]Review{"attempt": v})
}

// setGrade answers PUT …/attempts/{aid}/grades/{questionId} {points,
// comment, rubric_scores}: {attempt: Review}. With rubric_scores (M5-T04a),
// the points are the server's total of them, capped at the question's
// points (points sent beside them must be that total: 400 points_mismatch);
// the question's rubric is read under its grade lock (none: 400 no_rubric;
// another snapshot: 409 rubric_changed). Without, plain points (also with a
// rubric attached) and no scores stored. Only an essay or a code answer (400
// not_manual), of a submitted attempt (409 attempt_open while in progress or
// not yet scored); points 0 to the question's points, two decimals (400
// invalid_points); a comment of 2,000 characters at most (400
// invalid_comment). The attempt's score follows; scored once every essay
// and code answer is graded. The student is told (attempt.scored), the
// professors watching too (attempt.progress).
func (s *Service) setGrade(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		Points       *float64        `json:"points"`
		Comment      string          `json:"comment"`
		RubricScores *rubrics.Scores `json:"rubric_scores"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, gradeBodyLimit); err != nil {
		return err
	}
	cid, qid, aid, err := ownedQuiz(r, a, q, true)
	if err != nil {
		return err
	}
	questionID, err := pathID(r, "questionId")
	if err != nil {
		return err
	}
	ctx := r.Context()
	state, err := q.LockAttemptForGrade(ctx, dbq.LockAttemptForGradeParams{ID: aid, QuizID: qid, OrgID: a.ActiveOrgID})
	if err != nil {
		return noRows(err)
	}
	if state != Grading && state != Scored {
		return httpx.Conflict("attempt_open", "the attempt is not submitted and scored yet")
	}
	before, err := review(ctx, q, a.ActiveOrgID, qid, aid)
	if err != nil {
		return err
	}
	var target *ReviewQuestion
	for i := range before.Questions {
		if before.Questions[i].QuestionID == questionID {
			target = &before.Questions[i]
		}
	}
	if target == nil {
		return httpx.NotFound("not_found")
	}
	if !questions.Manual(target.Kind) {
		return httpx.BadRequest("not_manual", "only an essay or a code answer is graded by hand")
	}
	badPoints := httpx.BadRequest("invalid_points", "points are 0 to the question's points, with two decimals at most")
	if in.Points != nil && (math.IsNaN(*in.Points) || *in.Points < 0 || *in.Points > target.Points || math.Abs(*in.Points*100-math.Round(*in.Points*100)) > 1e-6) {
		return badPoints
	}
	if in.Points == nil && in.RubricScores == nil {
		return badPoints
	}
	comment, ok := rubrics.CleanComment(in.Comment, MaxGradeComment)
	if !ok {
		return httpx.BadRequest("invalid_comment", "a comment has at most 2,000 characters")
	}
	var points float64
	if in.Points != nil {
		points = math.Round(*in.Points*100) / 100
	}
	// The question's grade lock, held shared while the grade is written
	// (after the class's and the attempt's locks): its rubric (M5-T03b) is
	// not detached or replaced meanwhile; that takes the lock exclusive and
	// then sees this grade. Keyed by the question's id alone, so it holds
	// whoever grades (no RLS on an advisory lock), and a question deleted
	// meanwhile needs no special case.
	if err := q.LockQuestionForGrade(ctx, questionID); err != nil {
		return err
	}
	var scores []byte
	if in.RubricScores != nil {
		// The question's rubric as it is under the lock (its owner: the
		// class's; a question gone or not theirs has none).
		raw, err := q.QuestionRubricForGrade(ctx, dbq.QuestionRubricForGradeParams{ID: questionID, OwnerID: a.AccountID})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		snap, err := rubrics.Decode(raw)
		if err != nil {
			return err
		}
		stored, total, err := rubrics.Score(snap, *in.RubricScores, target.Points)
		if err != nil {
			return err
		}
		if in.Points != nil && !rubrics.SameTotal(points, total) {
			return httpx.BadRequest("points_mismatch", "the points are the rubric's total")
		}
		points, scores = total, stored
	}
	if err := q.SetAnswerGrade(ctx, dbq.SetAnswerGradeParams{AttemptID: aid, QuestionID: questionID, OrgID: a.ActiveOrgID, ClassID: cid,
		Points: points, Comment: comment, RubricScores: scores, GradedBy: a.AccountID}); err != nil {
		return err
	}
	after, err := review(ctx, q, a.ActiveOrgID, qid, aid)
	if err != nil {
		return err
	}
	next := Grading
	if after.Ungraded == 0 {
		next = Scored
	}
	if err := q.SetGradedAttempt(ctx, dbq.SetGradedAttemptParams{ID: aid, OrgID: a.ActiveOrgID, State: next, Score: after.Score}); err != nil {
		return err
	}
	after.State = next
	if err := audit.Org(ctx, q, a, a.ActiveOrgID, "quiz.answer_graded", "assessment", qid, map[string]any{"attempt": aid, "question": questionID}); err != nil {
		return err
	}
	// The student's results and the class page follow (no payload).
	if err := realtime.EmitEach(ctx, q, []string{realtime.UserTopic(after.account)}, ScoredEvent, nil); err != nil {
		return err
	}
	// The panel's row is the student's latest attempt: an older one graded
	// pushes nothing (the panels read their rows again on their own).
	latest, err := q.LatestAttemptID(ctx, dbq.LatestAttemptIDParams{QuizID: qid, MemberID: after.MemberID, OrgID: a.ActiveOrgID})
	if err != nil {
		return err
	}
	if latest == aid {
		id, no, at := aid, after.AttemptNo, after.SubmittedAt
		afterCommit(ctx, func() {
			s.push(qid, Progress{MemberID: after.MemberID, AttemptID: &id, AttemptNo: &no, State: next, SubmittedAt: at})
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]Review{"attempt": after})
}
