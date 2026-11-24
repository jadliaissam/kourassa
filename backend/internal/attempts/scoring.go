package attempts

// Scoring (M3-T09). An attempt is scored from its own copy of the questions
// (the snapshot: the key, the points) and its saved answers, through
// questions.Grade: its score is the points earned, stored exact to the
// hundredth. The REST submit scores at once; the sweeper (SubmitDue, every
// second) submits the attempts left in progress at their deadline, as they
// stood, and scores them with any submitted one not scored yet, in batches
// per org. The student gets attempt.scored (no payload) on their user topic.
// A quiz's result for a student is on 20: each scored attempt's points over
// its total, combined by the quiz's policy (best, last, average), rounded
// by the quiz's rounding (M3-T04a). The student sees it once the class
// releases grades (grade_release auto; manual publishing is M3-T16): the
// score only, never answers or keys. Spec: docs/specs/attempts.md.

import (
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/questions"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// ScoredEvent tells a student one of their attempts was scored (no payload:
// the client reads its results again).
const ScoredEvent = "attempt.scored"

// SubmitEvery is the sweeper task's interval: an attempt is submitted at
// most this long after its deadline (ROADMAP: ≤ 1 s).
const SubmitEvery = time.Second

// scoreBatch is how many attempts one transaction scores.
const scoreBatch = 100

// dueLimit is how many attempts one run looks at (each kind).
const dueLimit = 2000

// asAnswer reads a saved answer (attempt_answers.answer) for grading.
func asAnswer(kind string, raw []byte) questions.Answer {
	var a questions.Answer
	switch kind {
	case questions.Single:
		var v string
		if json.Unmarshal(raw, &v) == nil && v != "" {
			a.Choices = []string{v}
		}
	case questions.Multiple:
		_ = json.Unmarshal(raw, &a.Choices)
	case questions.TrueFalse:
		var v string
		if json.Unmarshal(raw, &v) == nil && (v == "true" || v == "false") {
			b := v == "true"
			a.Value = &b
		}
	case questions.Numeric, questions.ShortText:
		_ = json.Unmarshal(raw, &a.Text)
	case questions.WordBag:
		_ = json.Unmarshal(raw, &a.Blanks)
	case questions.Matching:
		_ = json.Unmarshal(raw, &a.Pairs)
	case questions.Ordering:
		_ = json.Unmarshal(raw, &a.Order)
	case questions.Cloze:
		_ = json.Unmarshal(raw, &a.Cloze)
	}
	return a
}

// Points is what an answer earns on a question worth points: its share
// (questions.Grade) of them. No answer earns 0.
func Points(sn []byte, points float64, answer []byte) (float64, error) {
	var s snapshot
	if err := json.Unmarshal(sn, &s); err != nil {
		return 0, err
	}
	return PointsOf(s.Kind, s.Data, s.Key, points, answer), nil
}

// PointsOf is Points for a question already decoded: kind, data and key.
func PointsOf(kind string, data questions.Data, key questions.Key, points float64, answer []byte) float64 {
	if len(answer) == 0 || string(answer) == "null" {
		return 0
	}
	return points * questions.Grade(kind, data, key, asAnswer(kind, answer))
}

// scoreAttempts submits (when due) and scores the attempts of ids in org,
// through q (the caller's transaction); one another transaction holds is
// skipped. It returns how many it scored.
func scoreAttempts(ctx context.Context, q *dbq.Queries, org uuid.UUID, ids []uuid.UUID, now time.Time) (int, error) {
	n, _, _, err := scoreLocked(ctx, q, org, ids, now)
	return n, err
}

// scoreLocked is scoreAttempts, with the attempts it scored and those of
// them left grading (an essay or a code question, M5-T01b).
func scoreLocked(ctx context.Context, q *dbq.Queries, org uuid.UUID, ids []uuid.UUID, now time.Time) (int, []dbq.LockAttemptsToScoreRow, map[uuid.UUID]bool, error) {
	locked, err := q.LockAttemptsToScore(ctx, dbq.LockAttemptsToScoreParams{Ids: ids, OrgID: org, Now: now})
	if err != nil || len(locked) == 0 {
		return 0, nil, nil, err
	}
	got := make([]uuid.UUID, 0, len(locked))
	for _, l := range locked {
		got = append(got, l.ID)
	}
	qs, err := q.ScoringQuestions(ctx, dbq.ScoringQuestionsParams{Ids: got, OrgID: org})
	if err != nil {
		return 0, nil, nil, err
	}
	as, err := q.ScoringAnswers(ctx, dbq.ScoringAnswersParams{Ids: got, OrgID: org})
	if err != nil {
		return 0, nil, nil, err
	}
	type key struct{ attempt, question uuid.UUID }
	answers := make(map[key][]byte, len(as))
	for _, a := range as {
		answers[key{a.AttemptID, a.QuestionID}] = a.Answer
	}
	scores := make(map[uuid.UUID]float64, len(got))
	// An attempt with an essay or a code question waits for the professor
	// (M5-T01b): scored on its other questions, its state is grading.
	manual := make(map[uuid.UUID]bool, len(got))
	for _, x := range qs {
		var sn snapshot
		if err := json.Unmarshal(x.Snapshot, &sn); err != nil {
			return 0, nil, nil, err
		}
		if questions.Manual(sn.Kind) {
			manual[x.AttemptID] = true
		}
		p, err := Points(x.Snapshot, x.Points, answers[key{x.AttemptID, x.QuestionID}])
		if err != nil {
			return 0, nil, nil, err
		}
		scores[x.AttemptID] += p
	}
	list := make([]float64, 0, len(got))
	waiting := make([]bool, 0, len(got))
	topics := make([]string, 0, len(locked))
	for _, l := range locked {
		list = append(list, math.Round(scores[l.ID]*100)/100)
		waiting = append(waiting, manual[l.ID])
		topics = append(topics, realtime.UserTopic(l.AccountID))
	}
	if err := q.ScoreAttempts(ctx, dbq.ScoreAttemptsParams{Ids: got, Scores: list, Grading: waiting, OrgID: org, Now: now}); err != nil {
		return 0, nil, nil, err
	}
	// Last in the transaction (the topics' rows stay locked until the commit).
	if err := realtime.EmitEach(ctx, q, topics, ScoredEvent, nil); err != nil {
		return 0, nil, nil, err
	}
	return len(got), locked, manual, nil
}

// SubmitDue is the sweeper task: the attempts past their deadline are
// submitted as they stood and scored, with the submitted ones not scored
// yet, in batches per org.
func (s *Service) SubmitDue(ctx context.Context) error {
	now := s.now()
	var due []dbq.DueAttemptsRow
	if err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) error {
		var err error
		due, err = dbq.New(tx).DueAttempts(ctx, dbq.DueAttemptsParams{Now: now, Lim: dueLimit})
		return err
	}); err != nil || len(due) == 0 {
		return err
	}
	byOrg := map[uuid.UUID][]uuid.UUID{}
	for _, d := range due {
		byOrg[d.OrgID] = append(byOrg[d.OrgID], d.ID)
	}
	var first error
	scored := 0
	for org, ids := range byOrg {
		for start := 0; start < len(ids); start += scoreBatch {
			batch := ids[start:min(start+scoreBatch, len(ids))]
			n, err := s.scoreIn(ctx, org, batch, now)
			if err != nil && len(batch) > 1 {
				// One attempt that fails must not hold the others: one at a time.
				n, err = 0, nil
				for _, id := range batch {
					m, e := s.scoreIn(ctx, org, []uuid.UUID{id}, now)
					n += m
					if e != nil {
						slog.ErrorContext(ctx, "attempts: scoring failed", "org", org, "attempt", id, "err", e)
						err = e
					}
				}
			} else if err != nil {
				slog.ErrorContext(ctx, "attempts: scoring failed", "org", org, "attempt", batch[0], "err", err)
			}
			scored += n
			if err != nil && first == nil {
				first = err
			}
		}
	}
	if scored > 0 {
		slog.InfoContext(ctx, "attempts: scored", "count", scored)
	}
	return first
}

// scoreIn scores ids in org's scope, in one transaction.
func (s *Service) scoreIn(ctx context.Context, org uuid.UUID, ids []uuid.UUID, now time.Time) (int, error) {
	n := 0
	var done []dbq.LockAttemptsToScoreRow
	var grading map[uuid.UUID]bool
	err := db.InTx(ctx, s.pool, db.Scope{OrgID: org}, func(tx pgx.Tx) error {
		var err error
		n, done, grading, err = scoreLocked(ctx, dbq.New(tx), org, ids, now)
		return err
	})
	if err != nil {
		return 0, err
	}
	// The professors watching see each one scored (M3-T11).
	// The submit time is the one ScoreAttempts keeps (least(now, deadline)
	// for one still in progress).
	for _, d := range done {
		id, no, at := d.ID, d.AttemptNo, d.SubmittedAt
		if at == nil {
			t := d.DeadlineAt
			if now.Before(t) {
				t = now
			}
			at = &t
		}
		state := Scored
		if grading[d.ID] {
			state = Grading // essay or code answers to grade (M5-T01b)
		}
		s.push(d.AssessmentID, Progress{MemberID: d.MemberID, AttemptID: &id, AttemptNo: &no, State: state, SubmittedAt: at})
	}
	return n, nil
}

// Result is a quiz's result as its student sees it: on 20, once released.
type Result struct {
	QuizID uuid.UUID `json:"quiz_id"`
	Title  string    `json:"title"`
	// Attempts is how many attempts are submitted: scored, or waiting for
	// grading (Grading of them).
	Attempts int `json:"attempts"`
	// Grading is how many attempts wait for the professor's grading of
	// their essay and code answers (M5-T01b): not in Score until graded.
	Grading int `json:"grading"`
	// Released: the quiz's grades are published (M3-T16); Score, the
	// student's own result from their attempts, is null otherwise.
	Released bool     `json:"released"`
	Score    *float64 `json:"score"`
	// Override: on a published quiz, the grade the professor set in place of
	// the result (on 20); Excused: the professor excused the student. The
	// student sees both their result and the override (owner, 2026-11-12),
	// never its reason.
	Override *float64 `json:"override"`
	Excused  bool     `json:"excused"`
	// Scale is 20.
	Scale         float64 `json:"scale"`
	ScoringPolicy string  `json:"scoring_policy"`
	// SubmittedAt: the last scored attempt's; null without an attempt (a
	// quiz listed for its override only).
	SubmittedAt *time.Time `json:"submitted_at"`
	// Review: the quiz's review is open (M5-T06: OpenReviews) and the
	// student has a submitted attempt to review.
	Review bool `json:"review"`
}

// QuizScore combines a student's attempts (each on 20, in order) by the
// quiz's policy, then rounds it by the quiz's rounding: grading.QuizScore,
// which the gradebook shares.
func QuizScore(policy string, on20 []float64, rounding float64) float64 {
	return grading.QuizScore(policy, on20, rounding)
}

// results answers GET /app/me/classes/{id}/quiz-results: {results}, the
// student's quizzes with a scored attempt, by opening; the score only once
// the quiz's grades are published, with the professor's override next to
// it when there is one. Empty for anyone who is not an active member.
func (s *Service) results(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	rows, err := q.MyQuizResults(r.Context(), dbq.MyQuizResultsParams{ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
	if err != nil {
		return err
	}
	out := []Result{}
	var on20 []float64
	flush := func(last dbq.MyQuizResultsRow) {
		res := &out[len(out)-1]
		res.Attempts = len(on20) + res.Grading
		res.Released = last.GradesPublishedAt != nil
		if res.Released && len(on20) > 0 {
			v := QuizScore(last.ScoringPolicy, on20, last.ScoreRounding)
			res.Score = &v
		}
	}
	for i, x := range rows {
		if i == 0 || rows[i-1].QuizID != x.QuizID {
			if i > 0 {
				flush(rows[i-1])
			}
			out = append(out, Result{QuizID: x.QuizID, Title: x.Title, Scale: grading.Scale, ScoringPolicy: x.ScoringPolicy})
			on20 = on20[:0]
		}
		if x.Grading {
			out[len(out)-1].Grading++
		} else {
			on20 = append(on20, grading.On20(x.Score, x.MaxPoints))
		}
		if x.SubmittedAt != nil {
			out[len(out)-1].SubmittedAt = x.SubmittedAt
		}
	}
	if len(rows) > 0 {
		flush(rows[len(rows)-1])
	}
	// The professor's overrides on published quizzes: next to the result, or
	// alone for a quiz the student did not take.
	overrides, err := q.MyQuizOverrides(r.Context(), dbq.MyQuizOverridesParams{ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
	if err != nil {
		return err
	}
	for _, o := range overrides {
		i := slices.IndexFunc(out, func(x Result) bool { return x.QuizID == o.QuizID })
		if i < 0 {
			out = append(out, Result{QuizID: o.QuizID, Title: o.Title, Scale: grading.Scale, ScoringPolicy: o.ScoringPolicy, Released: true})
			i = len(out) - 1
		}
		if o.Excused {
			out[i].Excused = true
		} else {
			v := o.Value
			out[i].Override = &v
		}
	}
	// The review (M5-T06), from the one rule the review route reads too.
	if len(out) > 0 {
		open, err := OpenReviews(r.Context(), q, a.ActiveOrgID, cid, s.now())
		if err != nil {
			return err
		}
		for i := range out {
			_, ok := open[out[i].QuizID]
			out[i].Review = ok && out[i].Attempts > 0
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"results": out})
}
