package quizzes_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/notify"
	nt "github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
)

// TestQuizOpenedNotifications (M7-T01c): a quiz's opening notifies the
// class's active students of active accounts once (a publish of a quiz
// already open, or the sweeper at its opening, run twice), never the
// professor, a pending or removed member or a disabled account; a moved
// close, a close and a return to draft notify nothing. The payload holds
// ids and titles only.
func TestQuizOpenedNotifications(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	class, _, qs := f.setup(t)
	org := w.A.Org.ID
	other, _ := nt.Student(t, f.owner, org, class, "active", "active")
	pending, _ := nt.Student(t, f.owner, org, class, "pending", "active")
	removed, _ := nt.Student(t, f.owner, org, class, "removed", "active")
	disabled, _ := nt.Student(t, f.owner, org, class, "active", "disabled")
	leaving, _ := nt.Student(t, f.owner, org, class, "active", "pending_deletion")
	root := "/app/classes/" + class.String() + "/quizzes"
	mk := func(title, opens, closes string) string {
		z := quiz(t, f.do("POST", root, fmt.Sprintf(`{"title":%q}`, title), w.ProfA))
		one := root + "/" + z.ID.String()
		f.do("PUT", one+"/items", fmt.Sprintf(`{"items":[{"question_id":%q,"points":1}]}`, qs[0]), w.ProfA)
		if rec := f.do("PUT", one, body(title, "null", opens, closes, "null", 1), w.ProfA); rec.Code != 200 {
			t.Fatalf("settings: %d %s", rec.Code, rec.Body)
		}
		if rec := f.do("POST", one+"/publish", "", w.ProfA); rec.Code != 200 {
			t.Fatalf("publish: %d %s", rec.Code, rec.Body)
		}
		return z.ID.String()
	}
	told := func(want int) {
		t.Helper()
		for _, acc := range []uuid.UUID{w.StudentA.ID, other} {
			if n, e := len(nt.Payloads(t, f.owner, acc, notify.QuizOpened)), nt.Told(t, f.owner, acc, notify.QuizOpened); n != want || e != want {
				t.Errorf("student %s: %d notifications, %d events; want %d", acc, n, e, want)
			}
		}
		for _, acc := range []uuid.UUID{pending, removed, disabled, leaving, w.A.Professor.ID} {
			if n := len(nt.Payloads(t, f.owner, acc, notify.QuizOpened)); n != 0 {
				t.Errorf("not a told student %s: %d notifications", acc, n)
			}
		}
	}
	run := func() {
		if err := f.svc.AnnounceDue(ctx); err != nil {
			t.Fatal(err)
		}
	}
	// 09:00 local: B is open at once, A opens at 10:00.
	a := mk("A", "2026-04-06T10:00", "2026-04-06T12:00")
	told(0)
	b := mk("B <Tri & fusion>", "2026-04-06T08:30", "2026-04-06T11:00")
	told(1)
	p := nt.Payloads(t, f.owner, other, notify.QuizOpened)[0]
	nt.Keys(t, p, "class", "class_title", "quiz", "quiz_title")
	if p["class"] != class.String() || p["class_title"] != "L3" || p["quiz"] != b || p["quiz_title"] != "B <Tri & fusion>" {
		t.Errorf("payload: %v", p)
	}
	run()
	told(1)
	// 10:00: the sweeper opens A, once.
	*f.now = time.Date(2026, 4, 6, 9, 0, 0, 0, time.UTC)
	run()
	run()
	told(2)
	if p := nt.Payloads(t, f.owner, w.StudentA.ID, notify.QuizOpened); p[1]["quiz"] != a {
		t.Errorf("A's notification: %v", p)
	}
	// B's close moves, A closes by hand, B closes with the clock: nothing new.
	if rec := f.do("PUT", root+"/"+b, body("B <Tri & fusion>", "null", "2026-04-06T08:30", "2026-04-06T11:30", "null", 1), w.ProfA); rec.Code != 200 {
		t.Fatalf("move B's close: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", root+"/"+a+"/close", "", w.ProfA); rec.Code != 200 {
		t.Fatalf("close A: %d %s", rec.Code, rec.Body)
	}
	*f.now = time.Date(2026, 4, 6, 10, 31, 0, 0, time.UTC)
	run()
	told(2)
	// Scheduled, back to draft, published again: one notification at its opening.
	c := mk("C", "2026-04-06T12:00", "2026-04-06T13:00")
	if rec := f.do("POST", root+"/"+c+"/unpublish", "", w.ProfA); rec.Code != 200 {
		t.Fatalf("unpublish: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", root+"/"+c+"/publish", "", w.ProfA); rec.Code != 200 {
		t.Fatalf("publish again: %d %s", rec.Code, rec.Body)
	}
	told(2)
	*f.now = time.Date(2026, 4, 6, 11, 0, 0, 0, time.UTC)
	run()
	run()
	told(3)
	if n := nt.Count(t, f.owner, notify.QuizOpened); n != 6 {
		t.Errorf("%d quiz.opened in all, want 6 (3 quizzes × 2 students)", n)
	}
}

// TestQuizExtensionNotifications (M7-T01c): an extension granted or changed
// on a published quiz notifies that student once each time (the minutes,
// never a score); the same length again, a removal, a draft's extension and
// a disabled account's notify nothing.
func TestQuizExtensionNotifications(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, member, qs := f.setup(t)
	org := w.A.Org.ID
	off, offMember := nt.Student(t, f.owner, org, class, "active", "disabled")
	other, _ := nt.Student(t, f.owner, org, class, "active", "active")
	root := "/app/classes/" + class.String() + "/quizzes"
	z := quiz(t, f.do("POST", root, `{"title":"Partiel"}`, w.ProfA))
	one := root + "/" + z.ID.String()
	f.do("PUT", one+"/items", fmt.Sprintf(`{"items":[{"question_id":%q,"points":1}]}`, qs[0]), w.ProfA)
	f.do("PUT", one, body("Partiel", "null", "2026-04-06T10:00", "2026-04-06T12:00", "null", 1), w.ProfA)
	set := func(m uuid.UUID, minutes int) {
		t.Helper()
		if rec := f.do("PUT", one+"/extensions/"+m.String(), fmt.Sprintf(`{"minutes":%d}`, minutes), w.ProfA); rec.Code != 200 {
			t.Fatalf("extension %d: %d %s", minutes, rec.Code, rec.Body)
		}
	}
	got := func(acc uuid.UUID) []map[string]any { return nt.Payloads(t, f.owner, acc, notify.QuizExtension) }
	// A draft: the student does not see the quiz yet.
	set(member, 20)
	if n := len(got(w.StudentA.ID)); n != 0 {
		t.Fatalf("a draft's extension: %d notifications", n)
	}
	if rec := f.do("POST", one+"/publish", "", w.ProfA); rec.Code != 200 {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	set(member, 30)
	set(member, 30)
	set(member, 45)
	set(member, 0)
	set(offMember, 30)
	p := got(w.StudentA.ID)
	if len(p) != 2 || nt.Told(t, f.owner, w.StudentA.ID, notify.QuizExtension) != 2 {
		t.Fatalf("granted then changed: %v", p)
	}
	nt.Keys(t, p[0], "class", "class_title", "quiz", "quiz_title", "minutes")
	if p[0]["quiz"] != z.ID.String() || p[0]["quiz_title"] != "Partiel" || p[0]["minutes"] != float64(30) || p[1]["minutes"] != float64(45) {
		t.Errorf("payloads: %v", p)
	}
	if n := len(got(off)) + len(got(other)) + len(got(w.A.Professor.ID)); n != 0 {
		t.Errorf("a disabled account, another student or the professor told: %d", n)
	}
}
