package attempts_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/attempts"
	"github.com/jadliaissam/kourassa/backend/internal/rubrics"
)

// smallRubricBody: two criteria, 0–1 and 0–2 points (3).
const smallRubricBody = `{"title":"PETITE","description":"","criteria":[
	{"title":"A","description":"","levels":[{"title":"Non","description":"","points":0},{"title":"Oui","description":"","points":1}]},
	{"title":"B","description":"","levels":[{"title":"Non","description":"","points":0},{"title":"Oui","description":"","points":2}]}]}`

// scoresOf writes a rubric scores document for snapshot s: a level per
// criterion (by index) and overrides by criterion index.
func scoresOf(s rubrics.Snapshot, levels []int, points map[int]string) string {
	parts := make([]string, 0, len(s.Criteria))
	for i, c := range s.Criteria {
		p := "null"
		if v, ok := points[i]; ok {
			p = v
		}
		parts = append(parts, fmt.Sprintf(`{"criterion_id":%q,"level_id":%q,"points":%s,"comment":"CRIT-SECRET"}`, c.ID, c.Levels[levels[i]].ID, p))
	}
	return fmt.Sprintf(`{"source_id":%q,"attached_at":%q,"criteria":[%s]}`, s.SourceID, s.AttachedAt.Format(time.RFC3339Nano), strings.Join(parts, ","))
}

func questionQueue(t *testing.T, rec *httptest.ResponseRecorder) attempts.QuestionQueue {
	t.Helper()
	var v attempts.QuestionQueue
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
		t.Fatalf("queue: %d %s", rec.Code, rec.Body)
	}
	return v
}

// TestQuestionRubricGrades (M5-T04a): an essay or code answer is graded
// with the question's rubric (the server's total, capped at the question's
// points in the attempt) or with plain points; the question's grading
// queue lists every submitted attempt that holds it (older ones too) with
// its answer and grade, and counts the ungraded. Refusals: no rubric, a
// stale snapshot, unknown ids, an override out of range, points that are
// not the total; another professor, a student, the admin; nothing reaches
// the student.
func TestQuestionRubricGrades(t *testing.T) {
	f := newFixture(t)
	w := f.w
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	// Points: essay 5, code 6.
	x := f.world(t, false, [3]string{"essay", "Comparez les tris.", `{"max_words":50}`}, [3]string{"code", "Écrivez tri().", `{"language":"python"}`})
	single, essay, code := x.questions[0], x.questions[4], x.questions[5]
	*f.now = at(9, 30)
	a1 := attempt(t, f.do("POST", x.start, "", w.StudentAC))
	s := f.socket(t, srv, w.StudentAC)
	s.save(a1.ID, essay, 1, "Le tri fusion est stable.")
	f.do("POST", "/app/attempts/"+a1.ID.String()+"/submit", `{"revs":{}}`, w.StudentAC)
	quiz := "/app/classes/" + x.class.String() + "/quizzes/" + x.quiz.String()
	grade := func(a, q uuid.UUID, body string) *httptest.ResponseRecorder {
		return f.do("PUT", quiz+"/attempts/"+a.String()+"/grades/"+q.String(), body, w.ProfA)
	}
	queueOf := func(q uuid.UUID, c *http.Cookie) *httptest.ResponseRecorder {
		return f.do("GET", quiz+"/questions/"+q.String()+"/grading", "", c)
	}

	// Before any rubric: the code graded with points (a "mixed" grade later); scores refused.
	if rec := grade(a1.ID, code, `{"points":2,"comment":"COMMENT-SECRET"}`); rec.Code != http.StatusOK {
		t.Fatalf("plain: %d %s", rec.Code, rec.Body)
	}
	bogus := `{"source_id":"` + uuid.NewString() + `","attached_at":"2026-01-01T00:00:00Z","criteria":[]}`
	if rec := grade(a1.ID, essay, `{"rubric_scores":`+bogus+`}`); rec.Code != http.StatusBadRequest || errCode(rec) != "no_rubric" {
		t.Errorf("no rubric: %d %s", rec.Code, rec.Body)
	}
	// The rubrics: 8 points on the essay (5: capped), 3 on the code (6: below).
	attach := func(q uuid.UUID, body string) rubrics.Snapshot {
		rec := f.do("POST", "/app/rubrics", body, w.ProfA)
		var v struct{ Rubric rubrics.View }
		if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
			t.Fatalf("rubric: %d %s", rec.Code, rec.Body)
		}
		rec = f.do("PUT", "/app/courses/"+x.course.String()+"/questions/"+q.String()+"/rubric", `{"rubric_id":"`+v.Rubric.ID.String()+`"}`, w.ProfA)
		if rec.Code != http.StatusOK {
			t.Fatalf("attach: %d %s", rec.Code, rec.Body)
		}
		return decodeRubric(t, rec).Rubric.Snapshot
	}
	big, small := attach(essay, questionRubricBody), attach(code, smallRubricBody)

	// Refusals; nothing written.
	stale := big
	stale.AttachedAt = stale.AttachedAt.Add(time.Second)
	full := scoresOf(big, []int{1, 1}, nil)
	for name, tc := range map[string]struct{ body, want string }{
		"a stale snapshot":     {`{"rubric_scores":` + scoresOf(stale, []int{1, 1}, nil) + `}`, "409 rubric_changed"},
		"another question's":   {`{"rubric_scores":` + scoresOf(small, []int{1, 1}, nil) + `}`, "409 rubric_changed"},
		"an unknown level":     {`{"rubric_scores":` + strings.Replace(full, big.Criteria[1].Levels[1].ID.String(), uuid.NewString(), 1) + `}`, "400 invalid_rubric_scores"},
		"an override over":     {`{"rubric_scores":` + scoresOf(big, []int{1, 1}, map[int]string{1: "6.01"}) + `}`, "400 invalid_rubric_points"},
		"points not the total": {`{"points":4,"rubric_scores":` + full + `}`, "400 points_mismatch"},
		"points over":          {`{"points":5.5,"rubric_scores":` + full + `}`, "400 invalid_points"},
		"neither":              {`{"comment":"x"}`, "400 invalid_points"},
		"no snapshot named":    {`{"rubric_scores":{"criteria":[]}}`, "400 invalid_rubric_scores"},
	} {
		rec := grade(a1.ID, essay, tc.body)
		if got := fmt.Sprintf("%d %s", rec.Code, errCode(rec)); got != tc.want {
			t.Errorf("%s: %s, want %s (%s)", name, got, tc.want, rec.Body)
		}
	}
	if n := f.audits(t, "quiz.answer_graded"); n != 1 {
		t.Fatalf("refusals audited: %d", n)
	}

	// The essay with the rubric: 2 + 6 = 8, capped at 5; the attempt scored.
	var v reviewResp
	rec := grade(a1.ID, essay, `{"points":5,"comment":"COMMENT-SECRET","rubric_scores":`+full+`}`)
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
		t.Fatalf("scored: %d %s", rec.Code, rec.Body)
	}
	if v.Attempt.State != attempts.Scored || v.Attempt.Score != 7 {
		t.Fatalf("attempt: %+v", v.Attempt)
	}
	for _, q := range v.Attempt.Questions {
		if q.QuestionID == essay && (q.Grade == nil || q.Grade.Points != 5 || q.Grade.RubricScores == nil || q.Grade.RubricScores.Criteria[0].Comment != "CRIT-SECRET") {
			t.Errorf("the essay's grade: %+v", q.Grade)
		}
		if q.QuestionID == code && (q.Grade == nil || q.Grade.RubricScores != nil || q.Grade.Points != 2) {
			t.Errorf("the code's plain grade: %+v", q.Grade)
		}
	}
	// Below the cap: an override (1 of the first, 1.5 of the second's 2): 2.5 on the code's 6.
	rec = grade(a1.ID, code, `{"rubric_scores":`+scoresOf(small, []int{1, 1}, map[int]string{1: "1.5"})+`}`)
	_ = json.Unmarshal(rec.Body.Bytes(), &v)
	if rec.Code != http.StatusOK || v.Attempt.Score != 7.5 {
		t.Fatalf("code scored: %d %s", rec.Code, rec.Body)
	}
	// Plain points again (a rubric attached): no scores kept.
	rec = grade(a1.ID, code, `{"points":2}`)
	_ = json.Unmarshal(rec.Body.Bytes(), &v)
	for _, q := range v.Attempt.Questions {
		if q.QuestionID == code && (q.Grade.RubricScores != nil || q.Grade.Points != 2) {
			t.Errorf("plain over scores: %+v", q.Grade)
		}
	}
	// Scored: the rubric is kept (T03b's rule).
	if rec := f.do("DELETE", "/app/courses/"+x.course.String()+"/questions/"+essay.String()+"/rubric", "", w.ProfA); rec.Code != http.StatusConflict {
		t.Errorf("detach once scored: %d", rec.Code)
	}

	// A second attempt, submitted, ungraded.
	*f.now = at(9, 55)
	a2 := attempt(t, f.do("POST", x.start, "", w.StudentAC))
	if a2.ID == a1.ID {
		t.Fatal("no second attempt")
	}
	s.save(a2.ID, essay, 1, "Deuxième essai.")
	f.do("POST", "/app/attempts/"+a2.ID.String()+"/submit", `{"revs":{}}`, w.StudentAC)

	// The essay's queue: both attempts, the older first, one ungraded.
	q := questionQueue(t, queueOf(essay, w.ProfA))
	if q.Question.Kind != "essay" || q.Question.ID != essay || q.Question.Data.MaxWords != 50 || q.Question.Key.Guidance != "NOTES-PROF" || q.Rubric == nil ||
		q.Rubric.SourceID != big.SourceID || len(q.Answers) != 2 || q.Ungraded != 1 {
		t.Fatalf("essay queue: %+v", q)
	}
	if a := q.Answers[0]; a.AttemptID != a1.ID || a.Latest || a.Points != 5 || a.Answer == nil || *a.Answer != "Le tri fusion est stable." || a.Grade == nil ||
		a.Grade.RubricScores == nil || a.Grade.Points != 5 || a.Name != "Student A" {
		t.Errorf("the first attempt: %+v", a)
	}
	if a := q.Answers[1]; a.AttemptID != a2.ID || !a.Latest || a.Grade != nil || a.Answer == nil || *a.Answer != "Deuxième essai." || a.State != attempts.Grading {
		t.Errorf("the second attempt: %+v", a)
	}
	// The code's queue: a plain grade shows as points; the unanswered code has no text.
	q = questionQueue(t, queueOf(code, w.ProfA))
	if len(q.Answers) != 2 || q.Ungraded != 1 || q.Answers[0].Grade == nil || q.Answers[0].Grade.RubricScores != nil || q.Answers[0].Grade.Points != 2 ||
		q.Answers[0].Answer != nil || q.Question.Data.Language != "python" || q.Rubric == nil || q.Rubric.TotalPoints != 3 {
		t.Errorf("code queue: %+v", q)
	}
	// Not in the queue: an attempt in progress, a removed student's
	// submitted attempt, another quiz's attempt at the same question.
	ctx := t.Context()
	inProgress := f.newStudent(t, w.A.Org.ID, &x.class, "en-cours@world-a.test")
	if rec := f.do("POST", x.start, "", inProgress); rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	removed := f.newStudent(t, w.A.Org.ID, &x.class, "parti@world-a.test")
	ar := attempt(t, f.do("POST", x.start, "", removed))
	f.socket(t, srv, removed).save(ar.ID, essay, 1, "Parti.")
	f.do("POST", "/app/attempts/"+ar.ID.String()+"/submit", `{"revs":{}}`, removed)
	if _, err := f.owner.Exec(ctx, `UPDATE class_members SET status = 'removed' WHERE account_id = (SELECT id FROM accounts WHERE email = 'parti@world-a.test')`); err != nil {
		t.Fatal(err)
	}
	var z struct{ Quiz struct{ ID uuid.UUID } }
	_ = json.Unmarshal(f.do("POST", "/app/classes/"+x.class.String()+"/quizzes", `{"title":"Quiz 2"}`, w.ProfA).Body.Bytes(), &z)
	quiz2 := "/app/classes/" + x.class.String() + "/quizzes/" + z.Quiz.ID.String()
	for _, step := range [][2]string{
		{"PUT", `{"items":[{"question_id":"` + essay.String() + `","points":4}]}`},
		{"PUT", `{"title":"Quiz 2","category_id":null,"opens_at":"2026-04-06T10:00","closes_at":"2026-04-06T12:00","time_limit_minutes":20,"max_attempts":1,"scoring_policy":"best","navigation":"free","shuffle_questions":false,"shuffle_choices":false}`},
		{"POST", ""},
	} {
		path := quiz2
		switch {
		case strings.HasPrefix(step[1], `{"items"`):
			path += "/items"
		case step[0] == "POST":
			path += "/publish"
		}
		if rec := f.do(step[0], path, step[1], w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("quiz 2 %s: %d %s", path, rec.Code, rec.Body)
		}
	}
	start2 := "/app/me/classes/" + x.class.String() + "/quizzes/" + z.Quiz.ID.String() + "/attempts"
	a3 := attempt(t, f.do("POST", start2, "", w.StudentAC))
	s.save(a3.ID, essay, 1, "Autre quiz.")
	f.do("POST", "/app/attempts/"+a3.ID.String()+"/submit", `{"revs":{}}`, w.StudentAC)
	var states []string
	if err := f.owner.QueryRow(ctx, `SELECT array_agg(state ORDER BY state) FROM attempts WHERE id = ANY($1)`, []uuid.UUID{ar.ID, a3.ID}).Scan(&states); err != nil || len(states) != 2 || states[0] != "grading" || states[1] != "grading" {
		t.Fatalf("the removed student's and quiz 2's attempts: %v %v", states, err)
	}
	if q = questionQueue(t, queueOf(essay, w.ProfA)); len(q.Answers) != 2 || q.Ungraded != 1 {
		t.Errorf("the queue took another attempt: %+v", q.Answers)
	}
	if q = questionQueue(t, f.do("GET", quiz2+"/questions/"+essay.String()+"/grading", "", w.ProfA)); len(q.Answers) != 1 || q.Answers[0].AttemptID != a3.ID ||
		q.Answers[0].Points != 4 || q.Ungraded != 1 {
		t.Errorf("quiz 2's queue: %+v", q)
	}

	// Graded: the count follows.
	if rec := grade(a2.ID, essay, `{"points":3}`); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if q = questionQueue(t, queueOf(essay, w.ProfA)); q.Ungraded != 0 {
		t.Errorf("ungraded after: %d", q.Ungraded)
	}

	// Who may: another professor 404; a student and the admin 403; an
	// impersonation reads; another kind 400; unknown 404.
	if rec := queueOf(essay, w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another professor: %d", rec.Code)
	}
	for name, c := range map[string]*http.Cookie{"a student": w.StudentAC, "the admin": w.AdminC} {
		if rec := queueOf(essay, c); rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	if rec := queueOf(essay, w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("an impersonation: %d", rec.Code)
	}
	if rec := queueOf(single, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "not_manual" {
		t.Errorf("a single-choice question: %d %s", rec.Code, rec.Body)
	}
	if rec := queueOf(uuid.New(), w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown question: %d", rec.Code)
	}
	if rec := f.do("GET", "/app/classes/"+uuid.NewString()+"/quizzes/"+x.quiz.String()+"/questions/"+essay.String()+"/grading", "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("another class: %d", rec.Code)
	}

	// Nothing reaches the student: their attempt and results (published).
	if _, err := f.owner.Exec(t.Context(), `UPDATE assessments SET grades_published_at = now() WHERE id = $1`, x.quiz); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/app/attempts/" + a1.ID.String(), "/app/me/classes/" + x.class.String() + "/quiz-results", "/app/me/classes/" + x.class.String() + "/quizzes"} {
		rec := f.do("GET", p, "", w.StudentAC)
		if b := rec.Body.String(); rec.Code != http.StatusOK || strings.Contains(b, "SECRET") || strings.Contains(b, "rubric") {
			t.Errorf("student %s: %d %s", p, rec.Code, b)
		}
	}
}
