package attempts

// Quiz review modes (M5-T06, M5 decision 8). Per quiz, the professor picks
// what a student sees of their attempts once the review is open: the score
// only (ReviewScore, the default), their answers with the points earned and
// the professor's comments (ReviewAnswers), or the same with the right
// answers (ReviewKey). The review is open for a quiz when it is not
// "score", the quiz is closed for everyone (its close plus the longest
// extension is past), no attempt of it is in progress, and its grades are
// published (app_quiz_review_open, migration 00080: the one definition, used
// by the results list, the review route and the image definer). A student
// reads their own submitted attempts, each from its own copy of the
// questions. Never the grading notes, never another student's attempt,
// never an attempt in progress; in "answers" mode no key at all. Spec:
// docs/specs/attempts.md (Review modes).

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/questions"
	"github.com/jadliaissam/kourassa/backend/internal/rubrics"
)

// The review modes of a quiz (assessments.review_mode).
const (
	ReviewScore   = "score"
	ReviewAnswers = "answers"
	ReviewKey     = "key"
)

// ReviewModes lists them.
var ReviewModes = []string{ReviewScore, ReviewAnswers, ReviewKey}

// OpenReview is a quiz whose review is open, and what it shows.
type OpenReview struct {
	Title      string
	Mode       string
	ShowRubric bool
}

// OpenReviews is the one place the server decides which quizzes of a class
// have their review open at now (the server's clock): the results list and
// the review route both read it. The rule itself is app_quiz_review_open.
func OpenReviews(ctx context.Context, q *dbq.Queries, org, class uuid.UUID, now time.Time) (map[uuid.UUID]OpenReview, error) {
	rows, err := q.OpenQuizReviews(ctx, dbq.OpenQuizReviewsParams{ClassID: class, OrgID: org, Now: now})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]OpenReview, len(rows))
	for _, x := range rows {
		out[x.ID] = OpenReview{Title: x.Title, Mode: x.ReviewMode, ShowRubric: x.ShowRubric}
	}
	return out, nil
}

// ReviewKeyView is a question's key as the review shows it in "key" mode:
// the right choices (single, multiple: their ids in this attempt), the
// true/false value, the numeric answer and its tolerance, the accepted
// short answers, the right word per blank (its id). Never the grading notes
// nor the partial-credit flag.
type ReviewKeyView struct {
	Correct   []string `json:"correct,omitempty"`
	Value     *bool    `json:"value,omitempty"`
	Number    *float64 `json:"number,omitempty"`
	Tolerance *float64 `json:"tolerance,omitempty"`
	Accepted  []string `json:"accepted,omitempty"`
	Blanks    []string `json:"blanks,omitempty"`
	// Pairs (matching: premise id to its response's id) and Order (ordering:
	// the item ids in the right order), in this attempt's ids (M10-T02a).
	Pairs map[string]string `json:"pairs,omitempty"`
	Order []string          `json:"order,omitempty"`
	// Cloze: per blank, the accepted answers (typed) or the right option's
	// ID (list), in this attempt's ids (M10-T03a).
	Cloze []questions.ClozeKey `json:"cloze,omitempty"`
}

// keyView reduces a snapshot's key to what the student may read.
func keyView(kind string, k questions.Key) *ReviewKeyView {
	switch kind {
	case questions.Single, questions.Multiple:
		return &ReviewKeyView{Correct: k.Correct}
	case questions.TrueFalse:
		return &ReviewKeyView{Value: k.Value}
	case questions.Numeric:
		tol := k.Tolerance
		return &ReviewKeyView{Number: k.Number, Tolerance: &tol}
	case questions.ShortText:
		return &ReviewKeyView{Accepted: k.Accepted}
	case questions.WordBag:
		return &ReviewKeyView{Blanks: k.Blanks}
	case questions.Matching:
		return &ReviewKeyView{Pairs: k.Pairs}
	case questions.Ordering:
		return &ReviewKeyView{Order: k.Order}
	case questions.Cloze:
		return &ReviewKeyView{Cloze: k.Cloze}
	}
	return nil // essay and code: no key (their notes are the professor's)
}

// ReviewItem is one question of an attempt as its student reviews it: as
// the attempt froze it (the shape of GET /app/attempts/{id}), their saved
// answer (null: none), the points earned (an essay or code answer: its
// grade's, null while ungraded), the professor's comment and, with
// "Montrer la grille", the rubric's detail; the key in "key" mode only.
type ReviewItem struct {
	QuestionID uuid.UUID               `json:"question_id"`
	Position   int32                   `json:"position"`
	Kind       string                  `json:"kind"`
	PromptMD   string                  `json:"prompt_md"`
	Points     float64                 `json:"points"`
	Choices    []questions.Choice      `json:"choices,omitempty"`
	Blanks     int                     `json:"blanks,omitempty"`
	Words      []questions.Choice      `json:"words,omitempty"`
	Premises   []questions.Choice      `json:"premises,omitempty"`
	Responses  []questions.Choice      `json:"responses,omitempty"`
	Items      []questions.Choice      `json:"items,omitempty"`
	Cloze      []questions.ClozeBlank  `json:"cloze,omitempty"`
	MaxWords   int                     `json:"max_words,omitempty"`
	Language   string                  `json:"language,omitempty"`
	Answer     json.RawMessage         `json:"answer"`
	Earned     *float64                `json:"earned"`
	Comment    string                  `json:"comment,omitempty"`
	Rubric     *rubrics.RubricFeedback `json:"rubric,omitempty"`
	Key        *ReviewKeyView          `json:"key,omitempty"`
}

// ReviewAttempt is one submitted attempt of the student's. Score is on 20,
// once scored (null while submitted or grading).
type ReviewAttempt struct {
	ID          uuid.UUID    `json:"id"`
	AttemptNo   int32        `json:"attempt_no"`
	State       string       `json:"state"`
	SubmittedAt *time.Time   `json:"submitted_at"`
	Score       *float64     `json:"score"`
	Questions   []ReviewItem `json:"questions"`
}

// StudentReview answers the review route.
type StudentReview struct {
	QuizID   uuid.UUID       `json:"quiz_id"`
	Title    string          `json:"title"`
	Mode     string          `json:"mode"`
	Attempts []ReviewAttempt `json:"attempts"`
}

// myReview answers GET /app/me/classes/{id}/quizzes/{qid}/review: {review},
// the student's own submitted attempts of the quiz, the latest first, while
// its review is open. 404 otherwise, whatever the reason (another class or
// quiz, not a member, the mode "score", not closed for everyone, an attempt
// in progress, not published), so nothing says which.
func (s *Service) myReview(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	qid, err := pathID(r, "qid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	org := a.ActiveOrgID
	now := s.now()
	open, err := OpenReviews(ctx, q, org, cid, now)
	if err != nil {
		return err
	}
	o, ok := open[qid]
	if !ok {
		return httpx.NotFound("not_found")
	}
	ts, err := q.MyReviewAttempts(ctx, dbq.MyReviewAttemptsParams{ClassID: cid, OrgID: org, AccountID: a.AccountID, QuizID: qid})
	if err != nil {
		return err
	}
	if len(ts) == 0 {
		return httpx.NotFound("not_found")
	}
	ids := make([]uuid.UUID, 0, len(ts))
	for _, t := range ts {
		ids = append(ids, t.ID)
	}
	qs, err := q.ReviewQuestions(ctx, dbq.ReviewQuestionsParams{Ids: ids, OrgID: org})
	if err != nil {
		return err
	}
	as, err := q.ScoringAnswers(ctx, dbq.ScoringAnswersParams{Ids: ids, OrgID: org})
	if err != nil {
		return err
	}
	gs, err := q.ReviewGrades(ctx, dbq.ReviewGradesParams{Ids: ids, OrgID: org})
	if err != nil {
		return err
	}
	type key struct{ attempt, question uuid.UUID }
	answers := make(map[key][]byte, len(as))
	for _, x := range as {
		answers[key{x.AttemptID, x.QuestionID}] = x.Answer
	}
	grades := make(map[key]dbq.ReviewGradesRow, len(gs))
	for _, g := range gs {
		grades[key{g.AttemptID, g.QuestionID}] = g
	}
	// The rubric detail only with "Montrer la grille": otherwise not read at all.
	snaps := map[uuid.UUID]*rubrics.Snapshot{}
	if o.ShowRubric {
		rs, err := q.ReviewRubrics(ctx, dbq.ReviewRubricsParams{QuizID: qid, OrgID: org, AccountID: a.AccountID, Now: now})
		if err != nil {
			return err
		}
		for _, x := range rs {
			snap, err := rubrics.Decode(x.Rubric)
			if err != nil {
				return err
			}
			snaps[x.QuestionID] = snap
		}
	}
	byAttempt := make(map[uuid.UUID][]ReviewItem, len(ts))
	for _, x := range qs {
		var sn snapshot
		if err := json.Unmarshal(x.Snapshot, &sn); err != nil {
			return err
		}
		k := key{x.AttemptID, x.QuestionID}
		v := ReviewItem{QuestionID: x.QuestionID, Position: x.Position, Kind: sn.Kind, PromptMD: sn.PromptMD, Points: x.Points, Answer: json.RawMessage("null")}
		switch sn.Kind {
		case questions.Single, questions.Multiple:
			v.Choices = sn.Data.Choices
		case questions.WordBag:
			v.Blanks, v.Words = sn.Data.Blanks, sn.Data.Words
		case questions.Matching:
			v.Premises, v.Responses = sn.Data.Premises, sn.Data.Responses
		case questions.Ordering:
			v.Items = sn.Data.Items
		case questions.Cloze:
			v.Cloze = sn.Data.Cloze
		case questions.Essay:
			v.MaxWords = sn.Data.MaxWords
		case questions.Code:
			v.Language = sn.Data.Language
		}
		if ans := answers[k]; len(ans) > 0 {
			v.Answer = ans
		}
		if questions.Manual(sn.Kind) {
			if g, ok := grades[k]; ok {
				p := g.Points
				v.Earned, v.Comment = &p, g.Comment
				if o.ShowRubric {
					sc, err := rubrics.DecodeScores(g.RubricScores)
					if err != nil {
						return err
					}
					v.Rubric = rubrics.Feedback(snaps[x.QuestionID], sc, x.Points)
				}
			}
		} else {
			p, err := Points(x.Snapshot, x.Points, answers[k])
			if err != nil {
				return err
			}
			shown := math.Round(p*100) / 100
			v.Earned = &shown
		}
		if o.Mode == ReviewKey {
			v.Key = keyView(sn.Kind, sn.Key)
		}
		byAttempt[x.AttemptID] = append(byAttempt[x.AttemptID], v)
	}
	out := StudentReview{QuizID: qid, Title: o.Title, Mode: o.Mode, Attempts: make([]ReviewAttempt, 0, len(ts))}
	for _, t := range ts {
		v := ReviewAttempt{ID: t.ID, AttemptNo: t.AttemptNo, State: t.State, SubmittedAt: t.SubmittedAt, Questions: byAttempt[t.ID]}
		if v.Questions == nil {
			v.Questions = []ReviewItem{}
		}
		if t.State == Scored {
			on20 := math.Round(grading.On20(t.Score, t.MaxPoints)*100) / 100
			v.Score = &on20
		}
		out.Attempts = append(out.Attempts, v)
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]StudentReview{"review": out})
}
