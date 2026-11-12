package attempts_test

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/attempts"
)

// TestPoints (M3-T09 acceptance): the scoring table, each kind from the
// answer as saved (the attempt's own IDs).
func TestPoints(t *testing.T) {
	single := `{"kind":"single","data":{"choices":[{"id":"a","text":"O(n)"},{"id":"b","text":"O(n log n)"}]},"key":{"correct":["b"]}}`
	multi := `{"kind":"multiple","data":{"choices":[{"id":"a"},{"id":"b"},{"id":"c"}]},"key":{"correct":["a","c"]}}`
	partial := `{"kind":"multiple","data":{"choices":[{"id":"a"},{"id":"b"},{"id":"c"}],"partial_credit":true},"key":{"correct":["a","c"]}}`
	tf := `{"kind":"true_false","data":{},"key":{"value":true}}`
	num := `{"kind":"numeric","data":{},"key":{"number":2.5,"tolerance":0.1}}`
	text := `{"kind":"short_text","data":{},"key":{"accepted":["Tri rapide"]}}`
	bag := `{"kind":"word_bag","data":{"blanks":2,"words":[{"id":"w1","text":"fusion"},{"id":"w2","text":"log"},{"id":"w3","text":"bulles"}]},"key":{"blanks":["w1","w2"]}}`
	for _, tc := range []struct {
		name, snap string
		points     float64
		answer     string
		want       float64
	}{
		{"single, right", single, 2, `"b"`, 2},
		{"single, wrong", single, 2, `"a"`, 0},
		{"single, none", single, 2, `null`, 0},
		{"multiple, the set", multi, 3, `["c","a"]`, 3},
		{"multiple, half", multi, 3, `["a"]`, 0},
		{"multiple, partial: one of two right", partial, 4, `["a"]`, 2},
		{"multiple, partial: one right one wrong", partial, 4, `["a","b"]`, 0},
		{"multiple, partial: all ticked", partial, 4, `["a","b","c"]`, 2},
		{"multiple, empty", multi, 3, `[]`, 0},
		{"true/false, right", tf, 1, `"true"`, 1},
		{"true/false, wrong", tf, 1, `"false"`, 0},
		{"numeric, comma", num, 1, `"2,5"`, 1},
		{"numeric, within the tolerance", num, 1, `"2.59"`, 1},
		{"numeric, outside", num, 1, `"2.7"`, 0},
		{"numeric, not a number", num, 1, `"deux"`, 0},
		{"short text, normalized", text, 1, `"  tri   RAPIDE "`, 1},
		{"short text, other", text, 1, `"fusion"`, 0},
		{"word bag, both", bag, 2, `["w1","w2"]`, 2},
		{"word bag, one", bag, 2, `["w1",""]`, 1},
		{"word bag, swapped", bag, 2, `["w2","w1"]`, 0},
		{"cleared", tf, 1, `null`, 0},
	} {
		got, err := attempts.Points([]byte(tc.snap), tc.points, []byte(tc.answer))
		if err != nil || math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("%s: %v %v", tc.name, got, err)
		}
	}
}

// TestQuizScore: the policy across attempts, then the quiz's rounding.
func TestQuizScore(t *testing.T) {
	at := []float64{12.5, 15.125, 9.875}
	for _, tc := range []struct {
		policy   string
		rounding float64
		want     float64
	}{
		{"best", 0, 15.13}, {"last", 0, 9.88}, {"average", 0, 12.5},
		{"best", 0.25, 15.25}, {"last", 0.5, 10}, {"average", 1, 13},
	} {
		if got := attempts.QuizScore(tc.policy, at, tc.rounding); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("%s at %v: %v", tc.policy, tc.rounding, got)
		}
	}
	if got := attempts.QuizScore("best", []float64{14}, 0); got != 14 {
		t.Errorf("one attempt: %v", got)
	}
}

type results struct {
	Results []attempts.Result `json:"results"`
}

// TestScoredResults: a submit is scored at once; the student sees the
// score (on 20, by the quiz's policy and rounding) only once the class
// releases grades; a scored event reaches them.
func TestScoredResults(t *testing.T) {
	f := newFixture(t)
	w := f.w
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	x := f.world(t, false)
	ctx := context.Background()
	list := "/app/me/classes/" + x.class.String() + "/quiz-results"
	*f.now = at(9, 30)
	a := attempt(t, f.do("POST", x.start, "", w.StudentAC))
	s := f.socket(t, srv, w.StudentAC)
	// Questions 1 to 4 are worth 1 to 4 points (10 in all): the single (1) and
	// the word bag (4) right, half the multiple's partial credit (2 × 1/2).
	for _, q := range a.Questions {
		var ans any
		switch q.Kind {
		case "single":
			ans = q.Choices[1].ID // O(n log n), in the attempt's order (no shuffle)
		case "multiple":
			ans = []string{q.Choices[0].ID}
		case "word_bag":
			ids := map[string]string{}
			for _, wd := range q.Words {
				ids[wd.Text] = wd.ID
			}
			ans = []string{ids["fusion"], ids["log"]}
		default:
			continue
		}
		if r := s.rev(s.save(a.ID, q.QuestionID, 1, ans)); r != 1 {
			t.Fatalf("save %s: %d", q.Kind, r)
		}
	}
	if b := attempt(t, f.do("POST", "/app/attempts/"+a.ID.String()+"/submit", `{"revs":{}}`, w.StudentAC)); b.State != attempts.Scored {
		t.Fatalf("submit: %+v", b)
	}
	var score float64
	if err := f.owner.QueryRow(ctx, `SELECT score FROM attempts WHERE id = $1`, a.ID).Scan(&score); err != nil || score != 6 {
		t.Fatalf("score: %v %v", score, err)
	}
	var events int
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM events WHERE topic = $1 AND type = $2`, "user:"+w.StudentA.ID.String(), attempts.ScoredEvent).Scan(&events)
	if events != 1 {
		t.Errorf("scored events: %d", events)
	}

	// Manual release: listed, no score.
	var got results
	_ = json.Unmarshal(f.do("GET", list, "", w.StudentAC).Body.Bytes(), &got)
	if len(got.Results) != 1 || got.Results[0].Released || got.Results[0].Score != nil || got.Results[0].Attempts != 1 {
		t.Fatalf("manual: %+v", got)
	}
	// Auto release: 6/10 is 12/20.
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET grade_release = 'auto' WHERE id = $1`, x.class); err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal(f.do("GET", list, "", w.StudentAC).Body.Bytes(), &got)
	if len(got.Results) != 1 || !got.Results[0].Released || got.Results[0].Score == nil || *got.Results[0].Score != 12 || got.Results[0].Scale != 20 {
		t.Fatalf("auto: %+v", got)
	}
	// A second attempt with nothing right; best keeps 12, last says 0, average 6.
	*f.now = at(9, 40)
	b := attempt(t, f.do("POST", x.start, "", w.StudentAC))
	f.do("POST", "/app/attempts/"+b.ID.String()+"/submit", `{"revs":{}}`, w.StudentAC)
	for policy, want := range map[string]float64{"best": 12, "last": 0, "average": 6} {
		if _, err := f.owner.Exec(ctx, `UPDATE assessments SET scoring_policy = $2 WHERE id = $1`, x.quiz, policy); err != nil {
			t.Fatal(err)
		}
		_ = json.Unmarshal(f.do("GET", list, "", w.StudentAC).Body.Bytes(), &got)
		if len(got.Results) != 1 || got.Results[0].Attempts != 2 || *got.Results[0].Score != want {
			t.Errorf("%s: %+v", policy, got.Results)
		}
	}
	// A student removed from the class sees nothing any more.
	if _, err := f.owner.Exec(ctx, `UPDATE class_members SET status = 'removed' WHERE id = $1`, x.member); err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal(f.do("GET", list, "", w.StudentAC).Body.Bytes(), &got)
	if len(got.Results) != 0 {
		t.Errorf("removed: %+v", got.Results)
	}
	// Nothing for a professor or another class.
	if rec := f.do("GET", list, "", w.ProfA); rec.Code != http.StatusForbidden {
		t.Errorf("professor: %d", rec.Code)
	}
	_ = json.Unmarshal(f.do("GET", "/app/me/classes/"+uuid.NewString()+"/quiz-results", "", w.StudentAC).Body.Bytes(), &got)
	if len(got.Results) != 0 {
		t.Errorf("another class: %+v", got)
	}
}

// TestSubmitDue (M3-T09 acceptance): 300 attempts expiring together are all
// submitted and scored within 5 s by the sweeper's task, from their saved
// answers; one a save holds waits for the next run.
func TestSubmitDue(t *testing.T) {
	f := newFixture(t)
	w := f.w
	x := f.world(t, false)
	ctx := context.Background()
	*f.now = at(9, 30)
	a := attempt(t, f.do("POST", x.start, "", w.StudentAC))
	single := a.Questions[0]
	// 299 classmates, each with a copy of the attempt and the single question right.
	if _, err := f.owner.Exec(ctx, `
		WITH acc AS (
		  INSERT INTO accounts (id, kind, org_id, email, display_name)
		  SELECT gen_random_uuid(), 'student', $1, 'load' || g || '@etu.test', 'Étudiant ' || g FROM generate_series(1, 299) g
		  RETURNING id),
		mem AS (
		  INSERT INTO class_members (id, org_id, class_id, account_id, status)
		  SELECT gen_random_uuid(), $1, $2, acc.id, 'active' FROM acc
		  RETURNING id),
		att AS (
		  INSERT INTO attempts (id, org_id, class_id, assessment_id, member_id, attempt_no, started_at, deadline_at)
		  SELECT gen_random_uuid(), $1, $2, $3, mem.id, 1, $4, $5 FROM mem
		  RETURNING id)
		INSERT INTO attempt_questions (attempt_id, org_id, position, question_id, points, snapshot)
		SELECT att.id, q.org_id, q.position, q.question_id, q.points, q.snapshot FROM att CROSS JOIN attempt_questions q WHERE q.attempt_id = $6`,
		w.A.Org.ID, x.class, x.quiz, a.StartedAt, a.DeadlineAt, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `
		INSERT INTO attempt_answers (attempt_id, org_id, question_id, rev, answer)
		SELECT t.id, t.org_id, $2, 1, to_jsonb($3::text) FROM attempts t WHERE t.assessment_id = $1`,
		x.quiz, single.QuestionID, single.Choices[1].ID); err != nil {
		t.Fatal(err)
	}
	// Not due yet: nothing happens.
	if err := f.att.SubmitDue(ctx); err != nil {
		t.Fatal(err)
	}
	count := func(state string) (n int) {
		_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM attempts WHERE assessment_id = $1 AND state = $2`, x.quiz, state).Scan(&n)
		return n
	}
	if n := count("in_progress"); n != 300 {
		t.Fatalf("before the deadline: %d in progress", n)
	}
	// One is held by a save in flight (a transaction holding its row).
	held, err := f.owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := held.Exec(ctx, `SELECT 1 FROM attempts WHERE id = $1 FOR UPDATE`, a.ID); err != nil {
		t.Fatal(err)
	}
	*f.now = a.DeadlineAt.Add(time.Second)
	start := time.Now()
	if err := f.att.SubmitDue(ctx); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("300 attempts took %s", d)
	}
	if n := count("scored"); n != 299 {
		t.Errorf("scored: %d", n)
	}
	// Each student is told (attempt.scored on their user topic).
	var told int
	_ = f.owner.QueryRow(ctx, `SELECT count(DISTINCT e.topic) FROM events e WHERE e.type = $1 AND e.topic IN (
		SELECT 'user:' || m.account_id FROM attempts t JOIN class_members m ON m.id = t.member_id WHERE t.assessment_id = $2 AND t.state = 'scored')`,
		attempts.ScoredEvent, x.quiz).Scan(&told)
	if told != 299 {
		t.Errorf("students told: %d", told)
	}
	var wrong int
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM attempts WHERE assessment_id = $1 AND state = 'scored' AND (score <> 1 OR submitted_at <> deadline_at)`, x.quiz).Scan(&wrong)
	if wrong != 0 {
		t.Errorf("%d attempts scored wrong or submitted at another time", wrong)
	}
	_ = held.Rollback(ctx)
	// The next run takes the one that was held.
	if err := f.att.SubmitDue(ctx); err != nil {
		t.Fatal(err)
	}
	if n := count("scored"); n != 300 {
		t.Errorf("after the next run: %d", n)
	}
	// A start's own submit of an expired attempt (state submitted) is scored too.
	if _, err := f.owner.Exec(ctx, `UPDATE attempts SET state = 'submitted', score = NULL WHERE id = $1`, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.att.SubmitDue(ctx); err != nil || count("submitted") != 0 {
		t.Errorf("submitted, then scored: %v %d", err, count("submitted"))
	}
}
