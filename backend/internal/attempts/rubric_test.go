package attempts_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/rubrics"
)

// questionRubricBody: two criteria, 0–2 and 0–6 points (8).
const questionRubricBody = `{"title":"GRILLE-SECRETE","description":"","criteria":[
	{"title":"Idée","description":"","levels":[{"title":"Non","description":"","points":0},{"title":"Oui","description":"","points":2}]},
	{"title":"Code","description":"","levels":[{"title":"Non","description":"","points":0},{"title":"Oui","description":"","points":6}]}]}`

func (f fixture) newRubric(t *testing.T, c *http.Cookie) rubrics.View {
	t.Helper()
	rec := f.do("POST", "/app/rubrics", questionRubricBody, c)
	var v struct{ Rubric rubrics.View }
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
		t.Fatalf("rubric: %d %s", rec.Code, rec.Body)
	}
	return v.Rubric
}

type questionRubricResp struct {
	Rubric     *rubrics.Attached `json:"rubric"`
	ItemPoints float64           `json:"item_points"`
	Graded     bool              `json:"graded"`
}

func decodeRubric(t *testing.T, rec *httptest.ResponseRecorder) questionRubricResp {
	t.Helper()
	var v questionRubricResp
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %d %s: %v", rec.Code, rec.Body, err)
	}
	return v
}

// TestQuestionRubric (M5-T03b): the course's owner attaches one of their
// rubrics to an essay and a code question of the bank (any other kind 409
// rubric_wrong_kind) as a snapshot that editing or deleting the library
// rubric leaves as it was; once an answer to the question is graded, its
// rubric is neither detached nor replaced; another question is. Another
// professor's rubric or course 404; a student, the admin and an
// impersonation 403. The student's attempt never carries it.
func TestQuestionRubric(t *testing.T) {
	f := newFixture(t)
	w := f.w
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	ctx := context.Background()
	x := f.world(t, false, [3]string{"essay", "Comparez les tris.", `{"max_words":50}`}, [3]string{"code", "Écrivez tri().", `{"language":"python"}`})
	single, essay, code := x.questions[0], x.questions[4], x.questions[5]
	bank := "/app/courses/" + x.course.String() + "/questions/"
	path := func(q uuid.UUID) string { return bank + q.String() + "/rubric" }
	attach := func(q, r uuid.UUID, c *http.Cookie) *httptest.ResponseRecorder {
		return f.do("PUT", path(q), `{"rubric_id":"`+r.String()+`"}`, c)
	}
	read := func(q uuid.UUID) courses.Question {
		t.Helper()
		var v struct{ Question courses.Question }
		rec := f.do("GET", bank+q.String(), "", w.ProfA)
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
			t.Fatalf("read: %d %s", rec.Code, rec.Body)
		}
		return v.Question
	}
	r1, r2, rb := f.newRubric(t, w.ProfA), f.newRubric(t, w.ProfA), f.newRubric(t, w.ProfB)
	audits := func() int { return f.audits(t, "question.rubric_attached") + f.audits(t, "question.rubric_detached") }

	// Refusals: another kind, another professor's course or rubric, the
	// wrong callers; nothing written.
	if rec := attach(single, r1.ID, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "rubric_wrong_kind" {
		t.Errorf("a single-choice question: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", path(single), "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "rubric_wrong_kind" {
		t.Errorf("detach from a single-choice question: %d %s", rec.Code, rec.Body)
	}
	if rec := attach(essay, r1.ID, w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another professor's course: %d %s", rec.Code, rec.Body)
	}
	if rec := attach(essay, rb.ID, w.ProfA); rec.Code != http.StatusNotFound || errCode(rec) != "rubric_not_found" {
		t.Errorf("another professor's rubric: %d %s", rec.Code, rec.Body)
	}
	if rec := attach(uuid.New(), r1.ID, w.ProfA); rec.Code != http.StatusNotFound || errCode(rec) != "not_found" {
		t.Errorf("an unknown question: %d %s", rec.Code, rec.Body)
	}
	for name, c := range map[string]*http.Cookie{"a student": w.StudentAC, "the admin": w.AdminC, "an impersonation": w.ImpersonatingA} {
		if rec := attach(essay, r1.ID, c); rec.Code != http.StatusForbidden {
			t.Errorf("%s attaches: %d %s", name, rec.Code, rec.Body)
		}
		if rec := f.do("DELETE", path(essay), "", c); rec.Code != http.StatusForbidden {
			t.Errorf("%s detaches: %d %s", name, rec.Code, rec.Body)
		}
	}
	if audits() != 0 {
		t.Fatal("refusals audited")
	}

	// Attached to the essay and the code question: the question's default points beside the total.
	for _, q := range []uuid.UUID{essay, code} {
		rec := attach(q, r1.ID, w.ProfA)
		v := decodeRubric(t, rec)
		if rec.Code != http.StatusOK || v.Rubric == nil || v.Rubric.SourceID != r1.ID || v.Rubric.TotalPoints != 8 || v.ItemPoints != 1 || v.Graded ||
			v.Rubric.Criteria[0].ID != r1.Criteria[0].ID || v.Rubric.Criteria[0].Levels[0].ID != r1.Criteria[0].Levels[0].ID {
			t.Fatalf("attach: %d %s", rec.Code, rec.Body)
		}
	}
	// The same again: nothing written.
	if rec := attach(essay, r1.ID, w.ProfA); rec.Code != http.StatusOK || audits() != 2 {
		t.Errorf("the same again: %d (%d audits)", rec.Code, audits())
	}
	var meta map[string]string
	if err := f.owner.QueryRow(ctx, `SELECT meta FROM audit_log WHERE action = 'question.rubric_attached' AND target_type = 'question' AND target_id = $1`, essay).Scan(&meta); err != nil ||
		meta["rubric"] != r1.ID.String() || meta["course"] != x.course.String() || len(meta) != 2 {
		t.Errorf("attach meta: %v %v", meta, err)
	}
	if q := read(essay); q.Rubric == nil || q.Rubric.Source != rubrics.SourceSame || q.Graded {
		t.Fatalf("read: %+v", q.Rubric)
	}
	// The single-choice question reads none.
	if q := read(single); q.Rubric != nil {
		t.Errorf("single: %+v", q.Rubric)
	}

	// The library rubric edited, then deleted: the snapshots stay.
	edit := strings.Replace(questionRubricBody, "GRILLE-SECRETE", "Autre titre", 1)
	if rec := f.do("PUT", "/app/rubrics/"+r1.ID.String(), `{"rev":1,`+edit[1:], w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("library edit: %d %s", rec.Code, rec.Body)
	}
	if q := read(essay); q.Rubric.Title != "GRILLE-SECRETE" || q.Rubric.Source != rubrics.SourceChanged {
		t.Fatalf("after the edit: %+v", q.Rubric)
	}
	if rec := f.do("DELETE", "/app/rubrics/"+r1.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatal(rec.Code)
	}
	if q := read(code); q.Rubric == nil || q.Rubric.Title != "GRILLE-SECRETE" || q.Rubric.TotalPoints != 8 || q.Rubric.Source != rubrics.SourceDeleted {
		t.Fatalf("after the delete: %+v", q.Rubric)
	}
	// The question's own edit keeps it.
	if rec := f.do("PUT", bank+essay.String(), `{"prompt_md":"Comparez les tris, encore.","max_words":50,"guidance":"NOTES-PROF"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("question edit: %d %s", rec.Code, rec.Body)
	} else if q := read(essay); q.Rubric == nil || q.Rubric.SourceID != r1.ID {
		t.Fatalf("after the question's edit: %+v", q.Rubric)
	}

	// The student's attempt carries no rubric; graded, the essay's rubric stays.
	*f.now = at(9, 30)
	rec := f.do("POST", x.start, "", w.StudentAC)
	if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	if b := rec.Body.String(); strings.Contains(b, "rubric") || strings.Contains(b, "GRILLE") {
		t.Fatalf("the rubric reached the student: %s", b)
	}
	a := attempt(t, rec)
	s := f.socket(t, srv, w.StudentAC)
	s.save(a.ID, essay, 1, "Le tri fusion est stable.")
	f.do("POST", "/app/attempts/"+a.ID.String()+"/submit", `{"revs":{}}`, w.StudentAC)
	for _, p := range []string{"/app/me/classes/" + x.class.String() + "/quizzes", "/app/me/classes/" + x.class.String() + "/quiz-results"} {
		if rec := f.do("GET", p, "", w.StudentAC); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "rubric") || strings.Contains(rec.Body.String(), "GRILLE") {
			t.Errorf("student %s: %d %s", p, rec.Code, rec.Body)
		}
	}
	grade := "/app/classes/" + x.class.String() + "/quizzes/" + x.quiz.String() + "/attempts/" + a.ID.String() + "/grades/" + essay.String()
	if rec := f.do("PUT", grade, `{"points":3}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("grade: %d %s", rec.Code, rec.Body)
	}
	before := audits()
	if rec := f.do("DELETE", path(essay), "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "rubric_in_use" {
		t.Errorf("detach a graded question's: %d %s", rec.Code, rec.Body)
	}
	if rec := attach(essay, r2.ID, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "rubric_in_use" {
		t.Errorf("replace a graded question's: %d %s", rec.Code, rec.Body)
	}
	if audits() != before {
		t.Fatal("refusals audited")
	}
	if q := read(essay); !q.Graded || q.Rubric == nil {
		t.Errorf("graded read: %+v", q)
	}
	// The code question, ungraded: replaced (attached_at is the service's clock).
	if v := decodeRubric(t, attach(code, r2.ID, w.ProfA)); v.Rubric == nil || v.Rubric.SourceID != r2.ID || v.Graded || !v.Rubric.AttachedAt.Equal(*f.now) {
		t.Errorf("replace the code's: %+v", v)
	}
	// A grade in flight (its lock held shared, its row written, not yet
	// committed): the detach waits for it, then sees it.
	tx, err := f.owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// On a failure below, the transaction (and its lock) goes, so the
	// waiting detach returns and the database can be dropped.
	defer func() { _ = tx.Rollback(context.Background()) }()
	if err := dbq.New(tx).LockQuestionForGrade(ctx, code); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO answer_grades (attempt_id, question_id, org_id, class_id, points, graded_by) VALUES ($1, $2, $3, $4, 1, $5)`,
		a.ID, code, w.A.Org.ID, x.class, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- f.do("DELETE", path(code), "", w.ProfA) }()
	select {
	case rec := <-done:
		t.Errorf("the detach did not wait for the grade: %d %s", rec.Code, rec.Body)
		return
	case <-time.After(300 * time.Millisecond):
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if rec := <-done; rec.Code != http.StatusConflict || errCode(rec) != "rubric_in_use" {
		t.Fatalf("the detach after the grade: %d %s", rec.Code, rec.Body)
	}
	if _, err := f.owner.Exec(ctx, `DELETE FROM answer_grades WHERE attempt_id = $1 AND question_id = $2`, a.ID, code); err != nil {
		t.Fatal(err)
	}
	// Ungraded again: detached.
	rec = f.do("DELETE", path(code), "", w.ProfA)
	if v := decodeRubric(t, rec); rec.Code != http.StatusOK || v.Rubric != nil {
		t.Errorf("detach the code's: %d %s", rec.Code, rec.Body)
	}
	if n := f.audits(t, "question.rubric_detached"); n != 1 {
		t.Errorf("detach audits: %d", n)
	}
	// Once the attempt (and its grade) is gone, the essay's rubric is free again.
	if _, err := f.owner.Exec(ctx, `DELETE FROM attempts WHERE id = $1`, a.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("DELETE", path(essay), "", w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("detach once ungraded: %d %s", rec.Code, rec.Body)
	}
	// The database refuses a rubric on another kind.
	if _, err := f.owner.Exec(ctx, `UPDATE questions SET rubric = '{}' WHERE id = $1`, single); err == nil {
		t.Error("a single-choice question took a rubric")
	}
}
