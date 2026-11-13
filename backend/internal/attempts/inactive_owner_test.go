package attempts_test

import (
	"context"
	"net/http"
	"testing"
)

// TestDeactivatedProfessorClosesQuizzes (M3-T19b acceptance): once the
// class's professor is deactivated, the sweeper closes their open quiz; the
// attempt in progress ends then (after the student's extension) and is
// submitted and scored; the class and
// the student are told; audited once. An active professor's quiz is left
// alone.
func TestDeactivatedProfessorClosesQuizzes(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	x := f.world(t, false)
	// 10:05 local: the quiz is open (10:00–12:00), 20 minutes.
	*f.now = at(9, 5)
	a := attempt(t, f.do("POST", x.start, "", w.StudentAC))
	if !a.DeadlineAt.Equal(at(9, 25)) {
		t.Fatalf("deadline: %s", a.DeadlineAt)
	}
	state := func() (string, string) {
		t.Helper()
		var quiz, att string
		if err := f.owner.QueryRow(ctx, `SELECT q.state, t.state FROM assessments q JOIN attempts t ON t.assessment_id = q.id WHERE q.id = $1 AND t.id = $2`, x.quiz, a.ID).Scan(&quiz, &att); err != nil {
			t.Fatal(err)
		}
		return quiz, att
	}
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := f.owner.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// The professor is active: nothing closes.
	if err := f.quiz.CloseInactiveOwners(ctx); err != nil {
		t.Fatal(err)
	}
	if q, s := state(); q != "scheduled" || s != "in_progress" {
		t.Fatalf("active professor: quiz %s, attempt %s", q, s)
	}

	// 15 more minutes for the student (an accommodation): kept by the close.
	*f.now = at(9, 7)
	ext := "/app/classes/" + x.class.String() + "/quizzes/" + x.quiz.String() + "/extensions/" + x.member.String()
	if rec := f.do("PUT", ext, `{"minutes":15}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("extension: %d %s", rec.Code, rec.Body)
	}
	// Deactivated (the admin's route: internal/professors), at 10:10.
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET status = 'disabled' WHERE id = $1`, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	*f.now = at(9, 10)
	if err := f.quiz.CloseInactiveOwners(ctx); err != nil {
		t.Fatal(err)
	}
	if q, _ := state(); q != "closed" {
		t.Fatalf("quiz after the deactivation: %s", q)
	}
	b := attempt(t, f.do("GET", "/app/attempts/"+a.ID.String(), "", w.StudentAC))
	// The close plus the extension (was 10:40 with it).
	if !b.DeadlineAt.Equal(at(9, 25)) {
		t.Errorf("the attempt's deadline: %s", b.DeadlineAt)
	}
	if err := f.att.SubmitDue(ctx); err != nil {
		t.Fatal(err)
	}
	if _, s := state(); s != "in_progress" {
		t.Errorf("the attempt within its extension: %s", s)
	}
	// Past it: submitted as it stood, and scored.
	*f.now = at(9, 26)
	if err := f.att.SubmitDue(ctx); err != nil {
		t.Fatal(err)
	}
	if _, s := state(); s != "scored" {
		t.Errorf("the attempt: %s", s)
	}
	if rec := f.do("POST", x.start, "", w.StudentAC); rec.Code == http.StatusOK || rec.Code == http.StatusCreated {
		t.Errorf("a new attempt once closed: %d", rec.Code)
	}
	// Told: the class (the badge goes), the student (their attempt moved).
	if n := count(`SELECT count(*) FROM events WHERE topic = $1 AND type = 'quiz.closed'`, "class:"+x.class.String()); n != 1 {
		t.Errorf("quiz.closed events: %d", n)
	}
	// (the extension told them once, the close once more)
	if n := count(`SELECT count(*) FROM events WHERE topic = $1 AND type = 'attempt.updated'`, "user:"+w.StudentA.ID.String()); n != 2 {
		t.Errorf("attempt.updated events: %d", n)
	}
	// Once: a second run finds nothing.
	*f.now = at(9, 27)
	if err := f.quiz.CloseInactiveOwners(ctx); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM audit_log WHERE action = 'quiz.close' AND target_id = $1 AND actor_id IS NULL AND org_id = $2 AND meta->>'reason' = 'owner_inactive'`, x.quiz, w.A.Org.ID); n != 1 {
		t.Errorf("audit rows: %d", n)
	}
}
