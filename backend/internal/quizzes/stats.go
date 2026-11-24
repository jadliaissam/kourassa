package quizzes

// Quiz stats (UX8-T01s): the class list's per-quiz numbers, counts and KPIs,
// and one quiz's results for its professor. Reads only, on the class
// owner's own data; nothing is hidden (the privacy rule that holds class
// stats under 5 graded concerns the students' views).
// Spec: docs/specs/quizzes.md (Stats).

import (
	"encoding/json"
	"math"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/attempts"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/questions"
)

// ListStats is a quiz's numbers in the class's list. Submitted: students
// with at least one submitted, grading or scored attempt; Total: the class's
// active students; ToGrade: essay and code answers of attempts in grading
// without a grade; Average (on 20): the students' quiz scores (the quiz's
// policy, as the gradebook) over those with a scored attempt, null when
// none; Published: the quiz's grades are published.
type ListStats struct {
	Submitted int      `json:"submitted"`
	Total     int      `json:"total"`
	ToGrade   int      `json:"to_grade"`
	Average   *float64 `json:"average"`
	Published bool     `json:"published"`
}

// ListItem is a quiz of the list: its summary and its stats.
type ListItem struct {
	Summary
	Stats ListStats `json:"stats"`
}

// ListCounts are the quizzes by effective state; ToGrade sums the quizzes'.
type ListCounts struct {
	Total     int `json:"total"`
	Draft     int `json:"draft"`
	Scheduled int `json:"scheduled"`
	Open      int `json:"open"`
	Closed    int `json:"closed"`
	ToGrade   int `json:"to_grade"`
}

// NextQuiz is the scheduled quiz opening first.
type NextQuiz struct {
	ID      uuid.UUID `json:"id"`
	Title   string    `json:"title"`
	OpensAt time.Time `json:"opens_at"`
}

// ListKPIs: ParticipationAvg is the mean of submitted / total (0 to 1) over
// the closed quizzes of a class with students (null: none); ClassAverage the
// mean of the quizzes' averages (null: none).
type ListKPIs struct {
	ParticipationAvg *float64  `json:"participation_avg"`
	ClassAverage     *float64  `json:"class_average"`
	ToGrade          int       `json:"to_grade"`
	NextQuiz         *NextQuiz `json:"next_quiz"`
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func mean(v []float64) *float64 {
	if len(v) == 0 {
		return nil
	}
	s := 0.0
	for _, x := range v {
		s += x
	}
	m := round2(s / float64(len(v)))
	return &m
}

// median of v (the mean of the two middle values for an even count); null
// for none. v is not changed.
func median(v []float64) *float64 {
	if len(v) == 0 {
		return nil
	}
	s := slices.Clone(v)
	slices.Sort(s)
	m := s[len(s)/2]
	if len(s)%2 == 0 {
		m = (s[len(s)/2-1] + s[len(s)/2]) / 2
	}
	m = round2(m)
	return &m
}

// quizScore is a student's score on a quiz (on 20) from their scored
// attempts in order, by the quiz's policy and rounding.
func quizScore(policy string, rounding float64, scores, totals []float64) float64 {
	on20 := make([]float64, len(scores))
	for i := range scores {
		on20[i] = grading.On20(scores[i], totals[i])
	}
	return grading.QuizScore(policy, on20, rounding)
}

// listStats builds the list's per-quiz stats, counts and KPIs from the
// quizzes' rows: three more reads for the whole class, none per quiz.
func (s *Service) listStats(r *http.Request, q *dbq.Queries, c dbq.Class, rows []dbq.ListQuizzesRow) ([]ListItem, ListCounts, ListKPIs, error) {
	ctx := r.Context()
	var ids []uuid.UUID // the published quizzes: the attempts' reads are for these
	for _, x := range rows {
		if x.State != Draft {
			ids = append(ids, x.ID)
		}
	}
	total, err := q.QuizListStudents(ctx, dbq.QuizListStudentsParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return nil, ListCounts{}, ListKPIs{}, err
	}
	att, err := q.QuizListAttempts(ctx, dbq.QuizListAttemptsParams{ClassID: c.ID, OrgID: c.OrgID, Ids: ids})
	if err != nil {
		return nil, ListCounts{}, ListKPIs{}, err
	}
	grd, err := q.QuizListGrading(ctx, dbq.QuizListGradingParams{ClassID: c.ID, OrgID: c.OrgID, Ids: ids})
	if err != nil {
		return nil, ListCounts{}, ListKPIs{}, err
	}
	byQuiz := map[uuid.UUID][]dbq.QuizListAttemptsRow{}
	for _, a := range att {
		byQuiz[a.AssessmentID] = append(byQuiz[a.AssessmentID], a)
	}
	toGrade := map[uuid.UUID]int{}
	for _, g := range grd {
		toGrade[g.AssessmentID] = int(g.ToGrade)
	}
	now := s.now()
	out := make([]ListItem, 0, len(rows))
	counts := ListCounts{Total: len(rows)}
	var kpis ListKPIs
	var participation, averages []float64
	for _, x := range rows {
		state := Effective(x.State, x.OpensAt, x.ClosesAt, now)
		st := ListStats{Total: int(total), ToGrade: toGrade[x.ID], Published: x.GradesPublishedAt != nil}
		if state == Draft {
			st = ListStats{} // a draft has no students yet, nothing submitted
		}
		var scored []float64
		for _, a := range byQuiz[x.ID] {
			if a.Submitted > 0 {
				st.Submitted++
			}
			if len(a.Scores) > 0 {
				scored = append(scored, quizScore(x.ScoringPolicy, x.ScoreRounding, a.Scores, a.Totals))
			}
		}
		st.Average = mean(scored)
		if st.Average != nil {
			averages = append(averages, *st.Average)
		}
		switch state {
		case Draft:
			counts.Draft++
		case Scheduled:
			counts.Scheduled++
			if x.OpensAt != nil && (kpis.NextQuiz == nil || x.OpensAt.Before(kpis.NextQuiz.OpensAt)) {
				kpis.NextQuiz = &NextQuiz{ID: x.ID, Title: x.Title, OpensAt: *x.OpensAt}
			}
		case Open:
			counts.Open++
		case Closed:
			counts.Closed++
			if total > 0 {
				participation = append(participation, float64(st.Submitted)/float64(total))
			}
		}
		counts.ToGrade += st.ToGrade
		out = append(out, ListItem{Summary: Summary{ID: x.ID, Title: x.Title, State: state, CategoryID: x.CategoryID,
			OpensAt: x.OpensAt, ClosesAt: x.ClosesAt, TimeLimit: minutes(x.TimeLimitS), MaxAttempts: x.MaxAttempts, Questions: x.Questions,
			MaxPoints: x.MaxPoints, UpdatedAt: x.UpdatedAt}, Stats: st})
	}
	kpis.ToGrade = counts.ToGrade
	if len(participation) > 0 {
		// A ratio keeps four decimals (a percentage is a display choice).
		sum := 0.0
		for _, v := range participation {
			sum += v
		}
		p := math.Round(sum/float64(len(participation))*1e4) / 1e4
		kpis.ParticipationAvg = &p
	}
	kpis.ClassAverage = mean(averages)
	return out, counts, kpis, nil
}

// Bin is a histogram bar: scores from From (included) to To (excluded; the
// last bin includes 20).
type Bin struct {
	From  int `json:"from"`
	To    int `json:"to"`
	Count int `json:"count"`
}

// ResultsKPIs of one quiz. Average, Median and Under10 are over the
// students with a score (a scored attempt), the median duration over those
// who submitted; Absent students (no
// submitted attempt) and Excused ones (the gradebook's excusal, with or
// without an attempt) are counted apart and in none of them:
// Submitted + Absent + Excused = Total.
type ResultsKPIs struct {
	Submitted       int      `json:"submitted"`
	Absent          int      `json:"absent"`
	Excused         int      `json:"excused"`
	Total           int      `json:"total"`
	Average         *float64 `json:"average"`
	Median          *float64 `json:"median"`
	Under10         int      `json:"under_10"`
	MedianDurationS *float64 `json:"median_duration_s"`
}

// QuestionStat is a question's success. Answered: counted attempts with an
// answer; CorrectRate: earned / points over them (partial credit counts as
// its share), null for an essay or a code question or without an answer.
type QuestionStat struct {
	QuestionID  uuid.UUID `json:"question_id"`
	Position    int32     `json:"position"`
	Kind        string    `json:"kind"`
	Answered    int       `json:"answered"`
	CorrectRate *float64  `json:"correct_rate"`
}

// Status of a student's row.
const (
	StatusSubmitted = "submitted"
	StatusTimedOut  = "timed_out"
	StatusAbsent    = "absent"
	StatusExcused   = "excused"
)

// StudentResult is a student's row. Score is on 20: the policy's, null while
// their attempts wait for grading, 0 for an absent student. The attempt, the
// time and the duration are those of the attempt that counts (the best
// scored one under the "best" policy, else the last).
type StudentResult struct {
	MemberID    uuid.UUID  `json:"member_id"`
	Name        string     `json:"name"`
	Score       *float64   `json:"score"`
	SubmittedAt *time.Time `json:"submitted_at"`
	DurationS   *int64     `json:"duration_s"`
	Status      string     `json:"status"`
	Excused     bool       `json:"excused"`
	Override    *float64   `json:"override"`
	AttemptID   *uuid.UUID `json:"attempt_id"`
	Attempts    int        `json:"attempts"`
	Grading     bool       `json:"grading"`
}

// Results is the answer of GET /app/classes/{id}/quizzes/{qid}/results.
type Results struct {
	Quiz struct {
		ID            uuid.UUID `json:"id"`
		Title         string    `json:"title"`
		State         string    `json:"state"`
		ScoringPolicy string    `json:"scoring_policy"`
	} `json:"quiz"`
	KPIs      ResultsKPIs     `json:"kpis"`
	Histogram []Bin           `json:"histogram"`
	Questions []QuestionStat  `json:"questions"`
	Students  []StudentResult `json:"students"`
}

// answered: a saved answer that says something.
func answered(a []byte) bool {
	switch string(a) {
	case "", "null", `""`, "[]", "{}":
		return false
	}
	return true
}

type resultAttempt struct {
	id                        uuid.UUID
	no                        int32
	state                     string
	started, deadline, submit *time.Time
	score, total              float64
}

// results answers GET /app/classes/{id}/quizzes/{qid}/results.
func (s *Service) results(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, qid, err := target(r, a, q, false)
	if err != nil {
		return err
	}
	ctx := r.Context()
	z, err := q.GetQuiz(ctx, dbq.GetQuizParams{ID: qid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	rows, err := q.QuizResultsRows(ctx, dbq.QuizResultsRowsParams{QuizID: z.ID, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	ovr, err := q.QuizResultsOverrides(ctx, dbq.QuizResultsOverridesParams{QuizID: z.ID, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	overrides := make(map[uuid.UUID]dbq.QuizResultsOverridesRow, len(ovr))
	for _, o := range ovr {
		overrides[o.MemberID] = o
	}
	out := Results{Histogram: make([]Bin, 10), Questions: []QuestionStat{}, Students: []StudentResult{}}
	out.Quiz.ID, out.Quiz.Title, out.Quiz.ScoringPolicy = z.ID, z.Title, z.ScoringPolicy
	out.Quiz.State = Effective(z.State, z.OpensAt, z.ClosesAt, s.now())
	for i := range out.Histogram {
		out.Histogram[i] = Bin{From: 2 * i, To: 2*i + 2}
	}
	var scores, durations []float64
	var counted []uuid.UUID // the attempts that count, for the questions
	for i := 0; i < len(rows); {
		j := i
		for j < len(rows) && rows[j].MemberID == rows[i].MemberID {
			j++
		}
		var list []resultAttempt
		for _, x := range rows[i:j] {
			if x.AttemptID != nil && x.SubmittedAt != nil {
				list = append(list, resultAttempt{*x.AttemptID, x.AttemptNo, x.State, x.StartedAt, x.DeadlineAt, x.SubmittedAt, x.Score, x.Total})
			}
		}
		st := StudentResult{MemberID: rows[i].MemberID, Name: rows[i].DisplayName, Status: StatusAbsent, Attempts: len(list)}
		i = j
		o, over := overrides[st.MemberID]
		st.Excused = over && o.Excused
		if over && !o.Excused {
			v := o.Value
			st.Override = &v
		}
		if len(list) == 0 {
			if st.Excused {
				st.Status = StatusExcused
				out.KPIs.Excused++
			} else {
				zero := 0.0
				st.Score = &zero
				out.KPIs.Absent++
			}
			out.Students = append(out.Students, st)
			continue
		}
		var on20, sc, tot []float64
		pick, best := len(list)-1, -1.0
		for k, x := range list {
			switch x.state {
			case "scored":
				sc, tot = append(sc, x.score), append(tot, x.total)
				on20 = append(on20, grading.On20(x.score, x.total))
				if z.ScoringPolicy == grading.PolicyBest && on20[len(on20)-1] >= best {
					pick, best = k, on20[len(on20)-1]
				}
			default: // submitted, not scored yet, or waiting for the professor's grade
				st.Grading = true
			}
		}
		x := list[pick]
		st.AttemptID, st.SubmittedAt, st.Status = &x.id, x.submit, StatusSubmitted
		if x.deadline != nil && !x.submit.Before(*x.deadline) {
			st.Status = StatusTimedOut
		}
		var dur *float64
		if x.started != nil {
			d := int64(x.submit.Sub(*x.started) / time.Second)
			st.DurationS = &d
			f := float64(d)
			dur = &f
		}
		if len(on20) > 0 {
			v := quizScore(z.ScoringPolicy, z.ScoreRounding, sc, tot)
			st.Score = &v
		}
		if x.state == "submitted" || x.state == "grading" || x.state == "scored" {
			counted = append(counted, x.id)
		}
		if st.Excused {
			st.Status = StatusExcused
			out.KPIs.Excused++
			out.Students = append(out.Students, st)
			continue
		}
		if st.Score != nil {
			scores = append(scores, *st.Score)
			out.Histogram[max(min(int(*st.Score/2), 9), 0)].Count++
			if *st.Score < 10 {
				out.KPIs.Under10++
			}
		}
		if dur != nil {
			durations = append(durations, *dur)
		}
		out.KPIs.Submitted++
		out.Students = append(out.Students, st)
	}
	out.KPIs.Total = len(out.Students)
	out.KPIs.Average, out.KPIs.Median = mean(scores), median(scores)
	if m := median(durations); m != nil {
		d := math.Round(*m*10) / 10
		out.KPIs.MedianDurationS = &d
	}
	if out.Questions, err = s.questionStats(r, q, c, counted); err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

// questionStats grades each question over the counted attempts.
func (s *Service) questionStats(r *http.Request, q *dbq.Queries, c dbq.Class, ids []uuid.UUID) ([]QuestionStat, error) {
	out := []QuestionStat{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.QuizResultsAnswers(r.Context(), dbq.QuizResultsAnswersParams{Ids: ids, OrgID: c.OrgID})
	if err != nil {
		return nil, err
	}
	type acc struct {
		stat  QuestionStat
		share float64
	}
	type frozen struct {
		Kind string         `json:"kind"`
		Data questions.Data `json:"data"`
		Key  questions.Key  `json:"key"`
	}
	byQ := map[uuid.UUID]*acc{}
	var order []uuid.UUID
	for _, x := range rows {
		var sn frozen
		if err := json.Unmarshal(x.Snapshot, &sn); err != nil {
			return nil, err
		}
		a := byQ[x.QuestionID]
		if a == nil {
			a = &acc{stat: QuestionStat{QuestionID: x.QuestionID, Position: x.Position, Kind: sn.Kind}}
			byQ[x.QuestionID] = a
			order = append(order, x.QuestionID)
		}
		a.stat.Position = min(a.stat.Position, x.Position)
		if !answered(x.Answer) {
			continue
		}
		a.stat.Answered++
		if questions.Manual(sn.Kind) {
			continue
		}
		if x.Points > 0 {
			a.share += attempts.PointsOf(sn.Kind, sn.Data, sn.Key, x.Points, x.Answer) / x.Points
		}
	}
	for _, id := range order {
		a := byQ[id]
		if a.stat.Answered > 0 && !questions.Manual(a.stat.Kind) {
			v := math.Round(a.share/float64(a.stat.Answered)*1e4) / 1e4
			a.stat.CorrectRate = &v
		}
		out = append(out, a.stat)
	}
	slices.SortStableFunc(out, func(x, y QuestionStat) int {
		if x.Position != y.Position {
			return int(x.Position - y.Position)
		}
		return slices.Compare(x.QuestionID[:], y.QuestionID[:])
	})
	return out, nil
}
