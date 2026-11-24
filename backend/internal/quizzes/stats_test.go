package quizzes_test

// UX8-T01s: the class list's quiz stats and one quiz's results, on a small
// seeded class (attempts written straight into the tables).

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/quizzes"
)

type statsWorld struct {
	f       fixture
	class   uuid.UUID
	members map[string]uuid.UUID // by first name
	qs      [4]uuid.UUID         // true_false, true_false, multiple (partial), essay
}

var (
	t0     = time.Date(2026, 4, 6, 6, 0, 0, 0, time.UTC)
	qPoint = [4]float64{6, 6, 4, 4} // 20 points
	qSnap  = [4]string{
		`{"kind":"true_false","prompt_md":"p","data":{},"key":{"value":true}}`,
		`{"kind":"true_false","prompt_md":"p","data":{},"key":{"value":true}}`,
		`{"kind":"multiple","prompt_md":"p","data":{"choices":[{"id":"a","text":"A"},{"id":"b","text":"B"},{"id":"c","text":"C"}],"partial_credit":true},"key":{"correct":["a","b"]}}`,
		`{"kind":"essay","prompt_md":"p","data":{},"key":{}}`,
	}
)

// newStatsWorld: the class of setup (its student renamed Zineb) with Amine,
// Bouchra, Chaimae, Driss, Elmehdi and Fatima: seven active students.
func newStatsWorld(t *testing.T) statsWorld {
	t.Helper()
	f := newFixture(t)
	class, zineb, _ := f.setup(t)
	w := statsWorld{f: f, class: class, members: map[string]uuid.UUID{"Zineb": zineb}}
	f.exec(t, `UPDATE accounts SET display_name = 'Zineb' WHERE id = $1`, f.w.StudentA.ID)
	for _, n := range []string{"Amine", "Bouchra", "Chaimae", "Driss", "Elmehdi", "Fatima"} {
		acc, m := db.NewID(), db.NewID()
		f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name) VALUES ($1, 'student', $2, $3, $4)`, acc, f.w.A.Org.ID, acc.String()+"@etu.test", n)
		f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, m, f.w.A.Org.ID, class, acc)
		w.members[n] = m
	}
	for i := range w.qs {
		w.qs[i] = db.NewID()
	}
	return w
}

func (f fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.owner.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%v: %s", err, sql)
	}
}

// quiz inserts a published quiz of the class: window in days around
// 2026-04-06 (closed: ended on the 2nd; open: now inside; scheduled: opens on
// the 10th) with the policy; "draft" has no window.
func (w statsWorld) quiz(t *testing.T, title, when, policy string, published bool) uuid.UUID {
	t.Helper()
	id := db.NewID()
	org := w.f.w.A.Org.ID
	switch when {
	case "draft":
		w.f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, state, scoring_policy) VALUES ($1, $2, $3, 'quiz', $4, 20, 'draft', $5)`, id, org, w.class, title, policy)
		return id
	case "closed":
		w.f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, state, opens_at, closes_at, scoring_policy) VALUES ($1, $2, $3, 'quiz', $4, 20, 'closed', '2026-04-01T08:00Z', '2026-04-02T08:00Z', $5)`, id, org, w.class, title, policy)
	case "open":
		w.f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, state, opens_at, closes_at, scoring_policy) VALUES ($1, $2, $3, 'quiz', $4, 20, 'scheduled', '2026-04-06T07:00Z', '2026-04-06T12:00Z', $5)`, id, org, w.class, title, policy)
	case "scheduled":
		w.f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, state, opens_at, closes_at, scoring_policy) VALUES ($1, $2, $3, 'quiz', $4, 20, 'scheduled', '2026-04-10T08:00Z', '2026-04-10T10:00Z', $5)`, id, org, w.class, title, policy)
	}
	if published {
		w.f.exec(t, `UPDATE assessments SET grades_published_at = now() WHERE id = $1`, id)
	}
	return id
}

// attempt inserts a student's attempt of the quiz with the four questions
// (the grades by question: nil for no answer): started at t0 + start
// minutes, submitted dur seconds later (state in_progress: not submitted).
type ans [4]string

func (w statsWorld) attempt(t *testing.T, quiz uuid.UUID, member string, no int, state string, score float64, dur int, timedOut bool, a ans) uuid.UUID {
	t.Helper()
	id := db.NewID()
	org := w.f.w.A.Org.ID
	started := t0
	deadline := started.Add(time.Hour)
	var submitted *time.Time
	if state != "in_progress" {
		s := started.Add(time.Duration(dur) * time.Second)
		if timedOut {
			deadline = s
		}
		submitted = &s
	}
	var sc *float64
	if state == "scored" {
		sc = &score
	}
	w.f.exec(t, `INSERT INTO attempts (id, org_id, class_id, assessment_id, member_id, attempt_no, started_at, deadline_at, state, submitted_at, score)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`, id, org, w.class, quiz, w.members[member], no, started, deadline, state, submitted, sc)
	for i := range w.qs {
		w.f.exec(t, `INSERT INTO attempt_questions (attempt_id, org_id, position, question_id, points, snapshot) VALUES ($1, $2, $3, $4, $5, $6)`, id, org, i, w.qs[i], qPoint[i], qSnap[i])
		if a[i] != "" {
			w.f.exec(t, `INSERT INTO attempt_answers (attempt_id, org_id, question_id, rev, answer) VALUES ($1, $2, $3, 1, $4)`, id, org, w.qs[i], a[i])
		}
	}
	return id
}

func (w statsWorld) results(t *testing.T, quiz uuid.UUID) quizzes.Results {
	t.Helper()
	rec := w.f.do("GET", "/app/classes/"+w.class.String()+"/quizzes/"+quiz.String()+"/results", "", w.f.w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("results: %d %s", rec.Code, rec.Body)
	}
	var r quizzes.Results
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func ptr(v float64) *float64 { return &v }

func same(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	d := *a - *b
	return d < 1e-9 && d > -1e-9
}

func str(v any) string { b, _ := json.Marshal(v); return string(b) }

// seedMain: the "best" quiz of the tests. Scored: Amine 10 (the edge of a
// bin), Bouchra 20 (the last, inclusive bin), Chaimae 6 then 14 (best 14),
// Driss 9.99; Elmehdi waits for grading; Fatima and Zineb are absent.
func (w statsWorld) seedMain(t *testing.T, published bool) uuid.UUID {
	t.Helper()
	z := w.quiz(t, "Algo 1", "closed", "best", published)
	w.attempt(t, z, "Amine", 1, "scored", 10, 1200, false, ans{`"true"`, `"false"`, `["a"]`, `"texte"`})
	w.attempt(t, z, "Bouchra", 1, "scored", 20, 600, true, ans{`"true"`, `"true"`, `["a","b"]`, `"texte"`})
	w.attempt(t, z, "Chaimae", 1, "scored", 6, 400, false, ans{`"false"`, `"false"`, "", ""})
	w.attempt(t, z, "Chaimae", 2, "scored", 14, 300, false, ans{`"true"`, "", "", ""})
	w.attempt(t, z, "Driss", 1, "scored", 9.99, 900, false, ans{`"false"`, `"true"`, "", ""})
	w.attempt(t, z, "Elmehdi", 1, "grading", 0, 100, false, ans{`"true"`, `"true"`, "", `"texte"`})
	return z
}

func TestQuizResults(t *testing.T) {
	w := newStatsWorld(t)
	*w.f.now = time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC)
	z := w.seedMain(t, false)
	r := w.results(t, z)
	if r.Quiz.ID != z || r.Quiz.State != "closed" || r.Quiz.ScoringPolicy != "best" {
		t.Errorf("quiz: %+v", r.Quiz)
	}
	k := r.KPIs
	// Scores 9.99, 10, 14, 20: an even count, the median is between 10 and 14.
	if k.Submitted != 5 || k.Absent != 2 || k.Total != 7 || !same(k.Average, ptr(13.5)) || !same(k.Median, ptr(12)) || k.Under10 != 1 {
		t.Errorf("kpis: %s", str(k))
	}
	// Durations (the counted attempt of each): 1200, 600, 300 (Chaimae's best), 900, 100.
	if !same(k.MedianDurationS, ptr(600)) {
		t.Errorf("median duration: %s", str(k))
	}
	want := map[int]int{4: 1, 5: 1, 7: 1, 9: 1}
	if len(r.Histogram) != 10 {
		t.Fatalf("histogram: %s", str(r.Histogram))
	}
	for i, b := range r.Histogram {
		if b.From != 2*i || b.To != 2*i+2 || b.Count != want[i] {
			t.Errorf("bin %d: %+v (want %d)", i, b, want[i])
		}
	}
	// Per question, over the counted attempts (Amine, Bouchra, Chaimae's
	// best, Driss, Elmehdi's grading one).
	q := r.Questions
	if len(q) != 4 {
		t.Fatalf("questions: %s", str(q))
	}
	for i, x := range q {
		if x.QuestionID != w.qs[i] || x.Position != int32(i) {
			t.Errorf("question %d: %+v", i, x)
		}
	}
	// q1 right for Amine, Bouchra, Chaimae (best), Elmehdi; wrong for Driss.
	// q2: Amine wrong; Bouchra, Driss, Elmehdi right (4 answered).
	// q3 partial: Amine ["a"] earns half, Bouchra everything.
	if q[0].Answered != 5 || !same(q[0].CorrectRate, ptr(0.8)) || q[0].Kind != "true_false" {
		t.Errorf("q1: %s", str(q[0]))
	}
	if q[1].Answered != 4 || !same(q[1].CorrectRate, ptr(0.75)) {
		t.Errorf("q2: %s", str(q[1]))
	}
	if q[2].Answered != 2 || !same(q[2].CorrectRate, ptr(0.75)) || q[2].Kind != "multiple" {
		t.Errorf("q3 (partial credit): %s", str(q[2]))
	}
	if q[3].Answered != 3 || q[3].CorrectRate != nil || q[3].Kind != "essay" {
		t.Errorf("essay: %s", str(q[3]))
	}
	// The students, by name.
	byName := map[string]quizzes.StudentResult{}
	for _, s := range r.Students {
		byName[s.Name] = s
	}
	if len(r.Students) != 7 || r.Students[0].Name != "Amine" || r.Students[6].Name != "Zineb" {
		t.Errorf("students: %s", str(r.Students))
	}
	if s := byName["Amine"]; s.Status != "submitted" || !same(s.Score, ptr(10)) || s.DurationS == nil || *s.DurationS != 1200 || s.AttemptID == nil || s.SubmittedAt == nil || s.Attempts != 1 {
		t.Errorf("Amine: %s", str(s))
	}
	if s := byName["Bouchra"]; s.Status != "timed_out" || !same(s.Score, ptr(20)) {
		t.Errorf("Bouchra: %s", str(s))
	}
	if s := byName["Chaimae"]; s.Status != "submitted" || !same(s.Score, ptr(14)) || s.Attempts != 2 || *s.DurationS != 300 {
		t.Errorf("Chaimae (best of two): %s", str(s))
	}
	if s := byName["Elmehdi"]; s.Score != nil || !s.Grading || s.Status != "submitted" || s.AttemptID == nil {
		t.Errorf("Elmehdi (grading): %s", str(s))
	}
	for _, n := range []string{"Fatima", "Zineb"} {
		if s := byName[n]; s.Status != "absent" || !same(s.Score, ptr(0)) || s.AttemptID != nil || s.SubmittedAt != nil || s.DurationS != nil {
			t.Errorf("%s (absent): %s", n, str(s))
		}
	}
}

// TestQuizResultsPolicies: a retake under each scoring policy (14, then 6).
func TestQuizResultsPolicies(t *testing.T) {
	w := newStatsWorld(t)
	for policy, want := range map[string]float64{"best": 14, "last": 6, "average": 10} {
		z := w.quiz(t, policy, "closed", policy, false)
		w.attempt(t, z, "Amine", 1, "scored", 14, 500, false, ans{})
		w.attempt(t, z, "Amine", 2, "scored", 6, 400, false, ans{})
		r := w.results(t, z)
		var got *float64
		for _, s := range r.Students {
			if s.Name == "Amine" {
				got = s.Score
			}
		}
		if !same(got, ptr(want)) || !same(r.KPIs.Average, ptr(want)) || !same(r.KPIs.Median, ptr(want)) {
			t.Errorf("%s: score %v, kpis %s (want %v)", policy, got, str(r.KPIs), want)
		}
	}
}

// TestQuizResultsOddAndEmpty: an odd count's median is the middle score; a
// quiz with no attempt has no numbers, only absent students; an attempt in
// progress is not a submission; 20 falls in the last bin.
func TestQuizResultsOddAndEmpty(t *testing.T) {
	w := newStatsWorld(t)
	odd := w.quiz(t, "Impair", "closed", "best", false)
	w.attempt(t, odd, "Amine", 1, "scored", 20, 100, false, ans{})
	w.attempt(t, odd, "Bouchra", 1, "scored", 4, 200, false, ans{})
	w.attempt(t, odd, "Chaimae", 1, "scored", 8, 300, false, ans{})
	w.attempt(t, odd, "Driss", 1, "in_progress", 0, 0, false, ans{})
	r := w.results(t, odd)
	if r.KPIs.Submitted != 3 || r.KPIs.Absent != 4 || !same(r.KPIs.Median, ptr(8)) || r.KPIs.Under10 != 2 || !same(r.KPIs.MedianDurationS, ptr(200)) {
		t.Errorf("odd: %s", str(r.KPIs))
	}
	if r.Histogram[9].Count != 1 || r.Histogram[2].Count != 1 || r.Histogram[4].Count != 1 {
		t.Errorf("odd bins: %s", str(r.Histogram))
	}
	for _, s := range r.Students {
		if s.Name == "Driss" && s.Status != "absent" {
			t.Errorf("an attempt in progress is not a submission: %s", str(s))
		}
	}
	empty := w.quiz(t, "Vide", "closed", "best", false)
	e := w.results(t, empty)
	if e.KPIs.Submitted != 0 || e.KPIs.Absent != 7 || e.KPIs.Total != 7 || e.KPIs.Average != nil || e.KPIs.Median != nil || e.KPIs.MedianDurationS != nil || e.KPIs.Under10 != 0 {
		t.Errorf("empty: %s", str(e.KPIs))
	}
	if len(e.Histogram) != 10 || e.Questions == nil || len(e.Questions) != 0 || len(e.Students) != 7 {
		t.Errorf("empty: %s", str(e))
	}
	for _, b := range e.Histogram {
		if b.Count != 0 {
			t.Errorf("empty bins: %s", str(e.Histogram))
		}
	}
}

func TestQuizResultsAccess(t *testing.T) {
	w := newStatsWorld(t)
	z := w.seedMain(t, false)
	f := w.f
	path := "/app/classes/" + w.class.String() + "/quizzes/" + z.String() + "/results"
	for name, req := range map[string]struct {
		path string
		c    *http.Cookie
		code int
	}{
		"owner":                   {path, f.w.ProfA, http.StatusOK},
		"an impersonation reads":  {path, f.w.ImpersonatingA, http.StatusOK},
		"another org's professor": {path, f.w.ProfB, http.StatusNotFound},
		"a student":               {path, f.w.StudentAC, http.StatusForbidden},
		"the admin":               {path, f.w.AdminC, http.StatusForbidden},
		"signed out":              {path, nil, http.StatusUnauthorized},
		"an unknown quiz":         {"/app/classes/" + w.class.String() + "/quizzes/" + uuid.NewString() + "/results", f.w.ProfA, http.StatusNotFound},
		"not a uuid":              {"/app/classes/" + w.class.String() + "/quizzes/x/results", f.w.ProfA, http.StatusNotFound},
		"another class":           {"/app/classes/" + uuid.NewString() + "/quizzes/" + z.String() + "/results", f.w.ProfA, http.StatusNotFound},
	} {
		if rec := f.do("GET", req.path, "", req.c); rec.Code != req.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// A colleague of the same org who does not own the class: 404.
	ctx := context.Background()
	p, err := dbq.New(f.owner).CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleProfessor, Email: "colleague@world-a.test", DisplayName: "Collègue"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dbq.New(f.owner).AddOrgMembership(ctx, dbq.AddOrgMembershipParams{OrgID: f.w.A.Org.ID, ProfessorID: p.ID}); err != nil {
		t.Fatal(err)
	}
	sess, _, err := auth.New(config.Default(), f.api).StartSession(ctx, p, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	colleague := &http.Cookie{Name: auth.CookieName, Value: sess.Token}
	if rec := f.do("GET", path, "", colleague); rec.Code != http.StatusNotFound {
		t.Errorf("a colleague of the same org: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", "/app/classes/"+w.class.String()+"/quizzes", "", colleague); rec.Code != http.StatusNotFound {
		t.Errorf("a colleague lists: %d", rec.Code)
	}
	// An archived class reads its results.
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, w.class)
	if rec := f.do("GET", path, "", f.w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("results of an archived class: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", "/app/classes/"+w.class.String()+"/quizzes", "", f.w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("list of an archived class: %d", rec.Code)
	}
	// No key or answer leaks into the body.
	body := f.do("GET", path, "", f.w.ProfA).Body.String()
	for _, secret := range []string{"answer_key", `"key"`, "snapshot", "prompt_md", "texte"} {
		if strings.Contains(body, secret) {
			t.Errorf("the results carry %q", secret)
		}
	}
}

type listBody struct {
	Quizzes []struct {
		quizzes.Summary
		Stats quizzes.ListStats `json:"stats"`
	} `json:"quizzes"`
	Counts quizzes.ListCounts `json:"counts"`
	KPIs   quizzes.ListKPIs   `json:"kpis"`
}

func (w statsWorld) list(t *testing.T) listBody {
	t.Helper()
	rec := w.f.do("GET", "/app/classes/"+w.class.String()+"/quizzes", "", w.f.w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	var l listBody
	if err := json.Unmarshal(rec.Body.Bytes(), &l); err != nil {
		t.Fatal(err)
	}
	return l
}

func TestQuizListStats(t *testing.T) {
	w := newStatsWorld(t)
	*w.f.now = time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC)
	// Nothing yet: no quiz, no KPI.
	if l := w.list(t); len(l.Quizzes) != 0 || l.Counts != (quizzes.ListCounts{}) || l.KPIs.ParticipationAvg != nil || l.KPIs.ClassAverage != nil || l.KPIs.NextQuiz != nil {
		t.Errorf("empty class: %+v", l)
	}
	main := w.seedMain(t, true)
	last := w.quiz(t, "Dernier", "closed", "last", false)
	w.attempt(t, last, "Amine", 1, "scored", 14, 500, false, ans{})
	w.attempt(t, last, "Amine", 2, "scored", 6, 400, false, ans{})
	draft := w.quiz(t, "Brouillon", "draft", "best", false)
	open := w.quiz(t, "En cours", "open", "best", false)
	w.attempt(t, open, "Fatima", 1, "in_progress", 0, 0, false, ans{})
	soon := w.quiz(t, "Bientôt", "scheduled", "best", false)
	w.quiz(t, "Plus tard", "scheduled", "best", false)
	w.f.exec(t, `UPDATE assessments SET opens_at = '2026-04-20T08:00Z', closes_at = '2026-04-20T10:00Z' WHERE title = 'Plus tard'`)
	l := w.list(t)
	if len(l.Quizzes) != 6 {
		t.Fatalf("quizzes: %d", len(l.Quizzes))
	}
	by := map[uuid.UUID]int{}
	for i, x := range l.Quizzes {
		by[x.ID] = i
	}
	x := l.Quizzes[by[main]]
	if x.State != "closed" || x.Stats.Submitted != 5 || x.Stats.Total != 7 || x.Stats.ToGrade != 1 || !same(x.Stats.Average, ptr(13.5)) || !x.Stats.Published {
		t.Errorf("main: %s", str(x))
	}
	x = l.Quizzes[by[last]]
	if x.Stats.Submitted != 1 || !same(x.Stats.Average, ptr(6)) || x.Stats.Published || x.Stats.ToGrade != 0 {
		t.Errorf("last policy: %s", str(x))
	}
	x = l.Quizzes[by[open]]
	// An attempt in progress is not submitted.
	if x.State != "open" || x.Stats.Submitted != 0 || x.Stats.Average != nil || x.Stats.Total != 7 {
		t.Errorf("open: %s", str(x))
	}
	if x = l.Quizzes[by[draft]]; x.State != "draft" || x.Stats != (quizzes.ListStats{}) {
		t.Errorf("draft: %s", str(x))
	}
	if l.Counts != (quizzes.ListCounts{Total: 6, Draft: 1, Scheduled: 2, Open: 1, Closed: 2, ToGrade: 1}) {
		t.Errorf("counts: %+v", l.Counts)
	}
	// Participation over the two closed quizzes: (5/7 + 1/7) / 2; the class
	// average over the quizzes' averages: (13.5 + 6) / 2.
	k := l.KPIs
	if !same(k.ParticipationAvg, ptr(0.4286)) || !same(k.ClassAverage, ptr(9.75)) || k.ToGrade != 1 || k.NextQuiz == nil || k.NextQuiz.ID != soon || k.NextQuiz.Title != "Bientôt" {
		t.Errorf("kpis: %s", str(k))
	}
	// The existing contract: every old field still there.
	rec := w.f.do("GET", "/app/classes/"+w.class.String()+"/quizzes", "", w.f.w.ProfA)
	var raw struct {
		Quizzes []map[string]any `json:"quizzes"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &raw)
	for _, f := range []string{"id", "title", "state", "category_id", "opens_at", "closes_at", "time_limit_minutes", "max_attempts", "questions", "max_points", "updated_at", "stats"} {
		if _, ok := raw.Quizzes[0][f]; !ok {
			t.Errorf("field %s missing", f)
		}
	}
	// A student of another org or the admin never reads it; another
	// professor's class is a 404.
	path := "/app/classes/" + w.class.String() + "/quizzes"
	if rec := w.f.do("GET", path, "", w.f.w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another professor: %d", rec.Code)
	}
	if rec := w.f.do("GET", path, "", w.f.w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("an impersonation reads: %d", rec.Code)
	}
}

// TestQuizListGradingCounts: to_grade counts the essay and code answers
// awaiting a grade, not attempts, and falls as answers are graded.
func TestQuizListGradingCounts(t *testing.T) {
	w := newStatsWorld(t)
	z := w.quiz(t, "Essais", "closed", "best", false)
	a1 := w.attempt(t, z, "Amine", 1, "grading", 0, 100, false, ans{`"true"`, "", "", `"texte"`})
	w.attempt(t, z, "Bouchra", 1, "grading", 0, 100, false, ans{})
	// A student who left the class is not counted.
	w.attempt(t, z, "Chaimae", 1, "grading", 0, 100, false, ans{})
	w.f.exec(t, `UPDATE class_members SET status = 'removed' WHERE id = $1`, w.members["Chaimae"])
	if got := w.list(t).Quizzes[0].Stats.ToGrade; got != 2 {
		t.Errorf("two attempts waiting, one essay each: %d", got)
	}
	w.f.exec(t, `INSERT INTO answer_grades (attempt_id, question_id, org_id, class_id, points, graded_by) VALUES ($1, $2, $3, $4, 3, $5)`,
		a1, w.qs[3], w.f.w.A.Org.ID, w.class, w.f.w.A.Professor.ID)
	if l := w.list(t); l.Quizzes[0].Stats.ToGrade != 1 || l.KPIs.ToGrade != 1 || l.Counts.ToGrade != 1 {
		t.Errorf("one graded: %+v", l)
	}
}

// TestQuizResultsExcusedAndSubmitted: the gradebook's excusal and override
// show on the row; an excused student is counted apart (not absent, not in
// the average); an attempt submitted but not scored yet reads as grading.
func TestQuizResultsExcusedAndSubmitted(t *testing.T) {
	w := newStatsWorld(t)
	z := w.quiz(t, "Excuses", "closed", "best", false)
	w.attempt(t, z, "Amine", 1, "scored", 12, 600, false, ans{`"true"`, "", "", ""})
	w.attempt(t, z, "Bouchra", 1, "scored", 20, 600, false, ans{})
	w.attempt(t, z, "Chaimae", 1, "submitted", 0, 300, false, ans{`"true"`, `"true"`, "", `"texte"`})
	ov := func(member string, value *float64, excused bool) {
		w.f.exec(t, `INSERT INTO grade_overrides (assessment_id, member_id, org_id, class_id, value, excused, reason, updated_by) VALUES ($1, $2, $3, $4, $5, $6, 'test', $7)`,
			z, w.members[member], w.f.w.A.Org.ID, w.class, value, excused, w.f.w.A.Professor.ID)
	}
	ov("Amine", ptr(15), false)
	ov("Bouchra", nil, true)
	ov("Fatima", nil, true)
	r := w.results(t, z)
	k := r.KPIs
	if k.Submitted != 2 || k.Absent != 3 || k.Excused != 2 || k.Total != 7 || !same(k.Average, ptr(12)) || !same(k.Median, ptr(12)) || k.Under10 != 0 {
		t.Errorf("kpis: %s", str(k))
	}
	by := map[string]quizzes.StudentResult{}
	for _, s := range r.Students {
		by[s.Name] = s
	}
	if s := by["Amine"]; !same(s.Score, ptr(12)) || !same(s.Override, ptr(15)) || s.Excused || s.Status != "submitted" {
		t.Errorf("Amine (override): %s", str(s))
	}
	if s := by["Bouchra"]; !s.Excused || s.Status != "excused" || s.Override != nil {
		t.Errorf("Bouchra (excused with an attempt): %s", str(s))
	}
	if s := by["Fatima"]; !s.Excused || s.Status != "excused" || s.Score != nil || s.AttemptID != nil {
		t.Errorf("Fatima (excused): %s", str(s))
	}
	if s := by["Chaimae"]; !s.Grading || s.Score != nil || s.Status != "submitted" || s.AttemptID == nil {
		t.Errorf("Chaimae (submitted, not scored): %s", str(s))
	}
	if s := by["Driss"]; s.Status != "absent" || s.Excused {
		t.Errorf("Driss: %s", str(s))
	}
	if r.Histogram[6].Count != 1 || r.Histogram[9].Count != 0 {
		t.Errorf("bins: %s", str(r.Histogram))
	}
}
