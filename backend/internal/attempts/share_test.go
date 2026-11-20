package attempts_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/attempts"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// TestSharedEditorAndSnapshots (M10-T04a): the owner shares the course with
// a colleague as an editor; the editor's change to a question of the bank
// reaches only attempts started after it (the snapshot), and the quiz stays
// the class owner's (the editor reads none of it).
func TestSharedEditorAndSnapshots(t *testing.T) {
	f := newFixture(t)
	w := f.w
	x := f.world(t, false)
	editor, ed := f.colleague(t, "coeditor@world-a.test")
	course := "/app/courses/" + x.course.String()
	if rec := f.do("PUT", course+"/collaborators/"+editor.ID.String(), `{"role":"edit"}`, w.ProfA); rec.Code != http.StatusCreated {
		t.Fatalf("share: %d %s", rec.Code, rec.Body)
	}

	*f.now = at(9, 5)
	rec := f.do("POST", x.start, "", w.StudentAC)
	first := attempt(t, rec)
	if rec.Code != http.StatusCreated {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	tf := x.questions[2] // the true/false question
	if rec := f.do("PUT", course+"/questions/"+tf.String(), `{"prompt_md":"Changé par le co-éditeur","value":false}`, ed); rec.Code != http.StatusOK {
		t.Fatalf("the editor's change: %d %s", rec.Code, rec.Body)
	}
	prompt := func(a attempts.Attempt) string {
		for _, x := range a.Questions {
			if x.QuestionID == tf {
				return x.PromptMD
			}
		}
		return ""
	}
	if got := prompt(attempt(t, f.do("GET", "/app/attempts/"+first.ID.String(), "", w.StudentAC))); got != "Un tas est complet." {
		t.Errorf("the started attempt changed: %q", got)
	}
	// The next attempt starts after the change: it has it.
	*f.now = at(9, 40)
	rec = f.do("POST", x.start, "", w.StudentAC)
	if second := attempt(t, rec); rec.Code != http.StatusCreated || prompt(second) != "Changé par le co-éditeur" {
		t.Errorf("a later attempt: %d %q", rec.Code, prompt(second))
	}
	// The class and its quiz stay the owner's.
	for _, path := range []string{
		"/app/classes/" + x.class.String() + "/quizzes",
		"/app/classes/" + x.class.String() + "/quizzes/" + x.quiz.String(),
	} {
		if rec := f.do("GET", path, "", ed); rec.Code != http.StatusNotFound && rec.Code != http.StatusForbidden {
			t.Errorf("the editor reads %s: %d %s", path, rec.Code, rec.Body)
		}
	}
	// A used question cannot be deleted by the editor either.
	if rec := f.do("DELETE", course+"/questions/"+tf.String(), "", ed); rec.Code != http.StatusConflict || errCode(rec) != "question_in_use" {
		t.Errorf("the editor deletes a used question: %d %s", rec.Code, rec.Body)
	}
}

// colleague is another professor of org A, with a session.
func (f fixture) colleague(t *testing.T, email string) (dbq.Account, *http.Cookie) {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(f.owner)
	p, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleProfessor, Email: email, DisplayName: "Collègue"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.AddOrgMembership(ctx, dbq.AddOrgMembershipParams{OrgID: f.w.A.Org.ID, ProfessorID: p.ID}); err != nil {
		t.Fatal(err)
	}
	sess, _, err := f.authn.StartSession(ctx, p, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	return p, &http.Cookie{Name: auth.CookieName, Value: sess.Token}
}

// TestSharedQuestionRubricHidden (M10-T04a review): a share never reaches
// the owner's rubrics: a collaborator (edit too) reads an essay question
// without its rubric snapshot, which the owner still reads.
func TestSharedQuestionRubricHidden(t *testing.T) {
	f := newFixture(t)
	w := f.w
	x := f.world(t, false, [3]string{"essay", "Comparez les tris.", `{"max_words":50}`})
	essay := x.questions[4]
	bank := "/app/courses/" + x.course.String() + "/questions/" + essay.String()
	r := f.newRubric(t, w.ProfA)
	if rec := f.do("PUT", bank+"/rubric", `{"rubric_id":"`+r.ID.String()+`"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("attach: %d %s", rec.Code, rec.Body)
	}
	editor, ed := f.colleague(t, "coeditor@world-a.test")
	read := func(c *http.Cookie) (courses.Question, string) {
		t.Helper()
		rec := f.do("GET", bank, "", c)
		var v struct{ Question courses.Question }
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
			t.Fatalf("read: %d %s", rec.Code, rec.Body)
		}
		return v.Question, rec.Body.String()
	}
	if q, _ := read(w.ProfA); q.Rubric == nil {
		t.Fatal("the owner reads no rubric")
	}
	for _, role := range []string{"read", "edit"} {
		if rec := f.do("PUT", "/app/courses/"+x.course.String()+"/collaborators/"+editor.ID.String(), `{"role":"`+role+`"}`, w.ProfA); rec.Code/100 != 2 {
			t.Fatalf("share %s: %d %s", role, rec.Code, rec.Body)
		}
		q, body := read(ed)
		if q.Rubric != nil || q.Graded || strings.Contains(body, "GRILLE-SECRETE") {
			t.Errorf("%s collaborator reads the rubric: %s", role, body)
		}
		// Changing the question answers without it too.
		if role == "edit" {
			rec := f.do("PUT", bank, `{"prompt_md":"Comparez les tris, revu.","max_words":50}`, ed)
			if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "GRILLE-SECRETE") {
				t.Errorf("the editor's update: %d %s", rec.Code, rec.Body)
			}
		}
	}
}
