package attempts_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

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
