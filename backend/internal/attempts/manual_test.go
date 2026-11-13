package attempts_test

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/attempts"
)

// TestManualAnswers (M5-T01b): an essay and a code question in a quiz: the
// student reads their limit and language (never the professor's notes),
// answers them in text (an essay over its word limit, an answer over 10,000
// characters refused), resumes them; the submit scores the other questions
// and leaves the attempt grading: the sweeper never scores it again, the
// student's result waits (even published), the progress says so.
func TestManualAnswers(t *testing.T) {
	f := newFixture(t)
	w := f.w
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	ctx := context.Background()
	x := f.world(t, false, [3]string{"essay", "Comparez les tris.", `{"max_words":5}`}, [3]string{"code", "Écrivez tri().", `{"language":"python"}`},
		[3]string{"essay", "Libre.", `{}`})
	*f.now = at(9, 30)
	rec := f.do("POST", x.start, "", w.StudentAC)
	if strings.Contains(rec.Body.String(), "NOTES-PROF") || strings.Contains(rec.Body.String(), "guidance") {
		t.Fatalf("the professor's notes reached the student: %s", rec.Body)
	}
	a := attempt(t, rec)
	essay, cq := byKind(a, "essay"), byKind(a, "code")
	var free attempts.Question
	for _, q := range a.Questions {
		if q.Kind == "essay" && q.MaxWords == 0 {
			free = q
		}
	}
	if free.QuestionID == essay.QuestionID {
		essay, free = free, essay
	}
	if essay.MaxWords != 5 || essay.Language != "" || cq.Language != "python" || cq.MaxWords != 0 {
		t.Fatalf("questions: %+v %+v", essay, cq)
	}
	s := f.socket(t, srv, w.StudentAC)
	tf := byKind(a, "true_false")
	if r := s.rev(s.save(a.ID, tf.QuestionID, 1, "true")); r != 1 {
		t.Fatal("true/false save")
	}
	if m := s.save(a.ID, essay.QuestionID, 1, "un deux trois quatre cinq six"); code(m) != "too_many_words" {
		t.Errorf("over the word limit: %s", code(m))
	}
	if r := s.rev(s.save(a.ID, essay.QuestionID, 1, "  Fusion\n stable,  rapide non. ")); r != 1 {
		t.Errorf("essay save: %d", r)
	}
	if m := s.save(a.ID, cq.QuestionID, 1, strings.Repeat("x", attempts.MaxLongAnswer+1)); code(m) != "invalid_answer" {
		t.Errorf("too long: %s", code(m))
	}
	if m := s.save(a.ID, cq.QuestionID, 1, []string{"x"}); code(m) != "invalid_answer" {
		t.Errorf("not a text: %s", code(m))
	}
	// An essay without a limit of its own takes 1,500 words at most (the bank's highest limit).
	if m := s.save(a.ID, free.QuestionID, 1, strings.TrimSpace(strings.Repeat("mot ", 1501))); code(m) != "too_many_words" {
		t.Errorf("1,501 words: %s", code(m))
	}
	if r := s.rev(s.save(a.ID, free.QuestionID, 1, strings.TrimSpace(strings.Repeat("mot ", 1500)))); r != 1 {
		t.Errorf("1,500 words: %d", r)
	}
	// The longest answer at its heaviest (each character escaped to 6 bytes
	// by JSON: about 90 KB) goes through the socket without closing it.
	if r := s.rev(s.save(a.ID, cq.QuestionID, 1, strings.Repeat("\x01", attempts.MaxLongAnswer))); r != 1 {
		t.Errorf("the heaviest answer: %d", r)
	}
	src := "def tri(t):\n    return sorted(t)  # « très » simple\n"
	if r := s.rev(s.save(a.ID, cq.QuestionID, 2, src)); r != 2 {
		t.Errorf("code save: %d", r)
	}
	// Resumed: the text as typed.
	if rev, stored := storedAnswer(attempt(t, f.do("GET", "/app/attempts/"+a.ID.String(), "", w.StudentAC)), cq.QuestionID); rev != 2 || stored != mustJSON(src) {
		t.Errorf("resume: %d %s", rev, stored)
	}

	// Submitted: the true/false (3 points) scored, the essay and the code wait.
	b := attempt(t, f.do("POST", "/app/attempts/"+a.ID.String()+"/submit", `{"revs":{}}`, w.StudentAC))
	if b.State != attempts.Grading {
		t.Fatalf("submit: %+v", b)
	}
	var score float64
	var state string
	if err := f.owner.QueryRow(ctx, `SELECT score, state FROM attempts WHERE id = $1`, a.ID).Scan(&score, &state); err != nil || score != 3 || state != "grading" {
		t.Fatalf("stored: %v %s %v", score, state, err)
	}
	// The sweeper leaves it alone.
	*f.now = at(11, 30)
	if err := f.att.SubmitDue(ctx); err != nil {
		t.Fatal(err)
	}
	if err := f.owner.QueryRow(ctx, `SELECT state FROM attempts WHERE id = $1`, a.ID).Scan(&state); err != nil || state != "grading" {
		t.Fatalf("after the sweeper: %s %v", state, err)
	}
	// The result waits, even once the grades are published.
	if _, err := f.owner.Exec(ctx, `UPDATE assessments SET grades_published_at = now() WHERE id = $1`, x.quiz); err != nil {
		t.Fatal(err)
	}
	var res results
	_ = json.Unmarshal(f.do("GET", "/app/me/classes/"+x.class.String()+"/quiz-results", "", w.StudentAC).Body.Bytes(), &res)
	if len(res.Results) != 1 || res.Results[0].Grading != 1 || res.Results[0].Attempts != 1 || res.Results[0].Score != nil || !res.Results[0].Released {
		t.Fatalf("results: %+v", res.Results)
	}
	// The professor's progress shows it grading.
	prog := f.do("GET", "/app/classes/"+x.class.String()+"/quizzes/"+x.quiz.String()+"/progress", "", w.ProfA)
	if !strings.Contains(prog.Body.String(), `"state":"grading"`) {
		t.Errorf("progress: %s", prog.Body)
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

type reviewResp struct {
	Attempt attempts.Review `json:"attempt"`
}

// TestGradeManualAnswers (M5-T01c): the class's owner reads a submitted
// attempt (each question with its key, notes, answer and points earned) and
// grades its essay and code answers; the attempt is scored once each is
// graded, its score the other questions' points plus the grades; a regrade
// moves it; the student's result follows. Refusals: another kind, points
// out of range, a long comment, an attempt in progress, another professor,
// a student, an impersonation.
func TestGradeManualAnswers(t *testing.T) {
	f := newFixture(t)
	w := f.w
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	ctx := context.Background()
	// Points: single 1, multiple 2, true/false 3, word bag 4, essay 5, code 6.
	x := f.world(t, false, [3]string{"essay", "Comparez les tris.", `{"max_words":50}`}, [3]string{"code", "Écrivez tri().", `{"language":"python"}`})
	*f.now = at(9, 30)
	a := attempt(t, f.do("POST", x.start, "", w.StudentAC))
	s := f.socket(t, srv, w.StudentAC)
	essay, cq, tf := byKind(a, "essay"), byKind(a, "code"), byKind(a, "true_false")
	base := "/app/classes/" + x.class.String() + "/quizzes/" + x.quiz.String() + "/attempts/" + a.ID.String()
	grade := func(q uuid.UUID, body string, c *http.Cookie) *httptest.ResponseRecorder {
		return f.do("PUT", base+"/grades/"+q.String(), body, c)
	}
	// In progress: nothing to grade yet.
	if rec := grade(essay.QuestionID, `{"points":1}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "attempt_open" {
		t.Errorf("in progress: %d %s", rec.Code, rec.Body)
	}
	s.save(a.ID, tf.QuestionID, 1, "true")
	s.save(a.ID, essay.QuestionID, 1, "Le tri fusion est stable.")
	f.do("POST", "/app/attempts/"+a.ID.String()+"/submit", `{"revs":{}}`, w.StudentAC)

	rec := f.do("GET", base, "", w.ProfA)
	var v reviewResp
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
		t.Fatalf("review: %d %s", rec.Code, rec.Body)
	}
	r := v.Attempt
	if r.State != attempts.Grading || r.Score != 3 || r.MaxPoints != 21 || r.Ungraded != 2 || r.Name == "" || len(r.Questions) != 6 {
		t.Fatalf("review: %+v", r)
	}
	for _, q := range r.Questions {
		switch q.Kind {
		case "true_false":
			if q.Earned == nil || *q.Earned != 3 || q.Key.Value == nil || string(q.Answer) != `"true"` {
				t.Errorf("true/false: %+v", q)
			}
		case "essay":
			if q.Earned != nil || q.Grade != nil || q.Key.Guidance != "NOTES-PROF" || string(q.Answer) != `"Le tri fusion est stable."` || q.Data.MaxWords != 50 {
				t.Errorf("essay: %+v", q)
			}
		case "code":
			if q.Earned != nil || string(q.Answer) != "null" || q.Data.Language != "python" {
				t.Errorf("code (no answer): %+v", q)
			}
		}
	}
	// Refusals; nothing written.
	for name, tc := range map[string]struct {
		q            uuid.UUID
		body, status string
	}{
		"another kind":     {tf.QuestionID, `{"points":1}`, "400 not_manual"},
		"no points":        {essay.QuestionID, `{"comment":"x"}`, "400 invalid_points"},
		"negative":         {essay.QuestionID, `{"points":-1}`, "400 invalid_points"},
		"over the points":  {essay.QuestionID, `{"points":5.5}`, "400 invalid_points"},
		"three decimals":   {essay.QuestionID, `{"points":2.125}`, "400 invalid_points"},
		"long comment":     {essay.QuestionID, `{"points":1,"comment":"` + strings.Repeat("a", attempts.MaxGradeComment+1) + `"}`, "400 invalid_comment"},
		"unknown question": {uuid.New(), `{"points":1}`, "404 not_found"},
	} {
		if rec := grade(tc.q, tc.body, w.ProfA); rec.Code != map[string]int{"400": 400, "404": 404}[tc.status[:3]] || errCode(rec) != tc.status[4:] {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	for name, c := range map[string]*http.Cookie{"another org's professor": w.ProfB} {
		if rec := f.do("GET", base, "", c); rec.Code != http.StatusNotFound {
			t.Errorf("%s reads: %d", name, rec.Code)
		}
		if rec := grade(essay.QuestionID, `{"points":1}`, c); rec.Code != http.StatusNotFound {
			t.Errorf("%s grades: %d", name, rec.Code)
		}
	}
	for name, c := range map[string]*http.Cookie{"the student": w.StudentAC, "the admin": w.AdminC} {
		if rec := grade(essay.QuestionID, `{"points":1}`, c); rec.Code != http.StatusForbidden {
			t.Errorf("%s grades: %d", name, rec.Code)
		}
	}

	// The essay graded: still grading (the code is not), the score moves.
	rec = grade(essay.QuestionID, `{"points":4.5,"comment":" Bien.\r\nPensez à la mémoire. "}`, w.ProfA)
	_ = json.Unmarshal(rec.Body.Bytes(), &v)
	if rec.Code != http.StatusOK || v.Attempt.State != attempts.Grading || v.Attempt.Score != 7.5 || v.Attempt.Ungraded != 1 {
		t.Fatalf("essay graded: %d %+v", rec.Code, v.Attempt)
	}
	// The code (unanswered) graded 0: scored.
	rec = grade(cq.QuestionID, `{"points":0}`, w.ProfA)
	_ = json.Unmarshal(rec.Body.Bytes(), &v)
	if v.Attempt.State != attempts.Scored || v.Attempt.Score != 7.5 || v.Attempt.Ungraded != 0 {
		t.Fatalf("all graded: %+v", v.Attempt)
	}
	var state, comment string
	var score float64
	if err := f.owner.QueryRow(ctx, `SELECT t.state, t.score, g.comment FROM attempts t JOIN answer_grades g ON g.attempt_id = t.id AND g.question_id = $2 WHERE t.id = $1`, a.ID, essay.QuestionID).Scan(&state, &score, &comment); err != nil ||
		state != "scored" || score != 7.5 || comment != "Bien.\nPensez à la mémoire." {
		t.Fatalf("stored: %s %v %q %v", state, score, comment, err)
	}
	// Regraded: the score follows.
	if rec := grade(essay.QuestionID, `{"points":5}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("regrade: %d", rec.Code)
	}
	if err := f.owner.QueryRow(ctx, `SELECT score FROM attempts WHERE id = $1`, a.ID).Scan(&score); err != nil || score != 8 {
		t.Errorf("regraded score: %v %v", score, err)
	}
	// Published: the student's result is the attempt's, on 20 (8 / 21 × 20).
	if _, err := f.owner.Exec(ctx, `UPDATE assessments SET grades_published_at = now() WHERE id = $1`, x.quiz); err != nil {
		t.Fatal(err)
	}
	var res results
	_ = json.Unmarshal(f.do("GET", "/app/me/classes/"+x.class.String()+"/quiz-results", "", w.StudentAC).Body.Bytes(), &res)
	if len(res.Results) != 1 || res.Results[0].Grading != 0 || res.Results[0].Score == nil || math.Abs(*res.Results[0].Score-8.0/21*20) > 0.01 {
		t.Errorf("results: %+v", res.Results)
	}
	if n := f.audits(t, "quiz.answer_graded"); n != 3 {
		t.Errorf("audits: %d", n)
	}
}

func (f fixture) audits(t *testing.T, action string) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = $1`, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
