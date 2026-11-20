package attempts_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/attempts"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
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
	ctx := context.Background()
	x := f.world(t, false)
	q := dbq.New(f.owner)
	editor, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleProfessor, Email: "coeditor@world-a.test", DisplayName: "Co-éditeur"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.AddOrgMembership(ctx, dbq.AddOrgMembershipParams{OrgID: w.A.Org.ID, ProfessorID: editor.ID}); err != nil {
		t.Fatal(err)
	}
	sess, _, err := f.authn.StartSession(ctx, editor, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	ed := &http.Cookie{Name: auth.CookieName, Value: sess.Token}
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
