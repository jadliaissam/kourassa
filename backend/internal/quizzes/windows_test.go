package quizzes_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/quizzes"
)

// events lists the class's window events, in order, as "type:quiz".
func (f fixture) events(t *testing.T, class fmt.Stringer) []string {
	t.Helper()
	rows, err := f.owner.Query(context.Background(), `SELECT type, payload->>'quiz' FROM events WHERE topic = $1 AND type LIKE 'quiz.%' ORDER BY seq`, "class:"+class.String())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var typ, quiz string
		if err := rows.Scan(&typ, &quiz); err != nil {
			t.Fatal(err)
		}
		out = append(out, typ+":"+quiz)
	}
	return out
}

// TestWindowEvents (M3-T10): a quiz's opening and closing reach its class
// once each: the sweeper announces the ones the clock brings; a close by hand
// and a publish of a quiz already open announce at once; a close moved while
// open is announced again; a return to draft forgets.
func TestWindowEvents(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	class, _, qs := f.setup(t)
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
	// 09:00 local: A opens at 10:00 and closes at 12:00; B is already open (since 08:30).
	a := mk("A", "2026-04-06T10:00", "2026-04-06T12:00")
	b := mk("B", "2026-04-06T08:30", "2026-04-06T11:00")
	if got := f.events(t, class); len(got) != 1 || got[0] != quizzes.QuizOpened+":"+b {
		t.Fatalf("publish of an open quiz: %v", got)
	}
	run := func() {
		if err := f.svc.AnnounceDue(ctx); err != nil {
			t.Fatal(err)
		}
	}
	run()
	if got := f.events(t, class); len(got) != 1 {
		t.Fatalf("nothing new before 10:00: %v", got)
	}
	// 10:00 local (09:00 UTC): A opens; twice changes nothing.
	*f.now = time.Date(2026, 4, 6, 9, 0, 0, 0, time.UTC)
	run()
	run()
	if got := f.events(t, class); len(got) != 2 || got[1] != quizzes.QuizOpened+":"+a {
		t.Fatalf("A opens: %v", got)
	}
	// B's close moves later while open: announced again.
	if rec := f.do("PUT", root+"/"+b, body("B", "null", "2026-04-06T08:30", "2026-04-06T11:30", "null", 1), w.ProfA); rec.Code != 200 {
		t.Fatalf("move B's close: %d %s", rec.Code, rec.Body)
	}
	// A is closed by hand: at once, and the sweeper does not say it again.
	if rec := f.do("POST", root+"/"+a+"/close", "", w.ProfA); rec.Code != 200 {
		t.Fatalf("close A: %d %s", rec.Code, rec.Body)
	}
	run()
	// 11:30 local: B closes with the clock.
	*f.now = time.Date(2026, 4, 6, 10, 31, 0, 0, time.UTC)
	run()
	run()
	want := []string{"quiz.opened:" + b, "quiz.opened:" + a, "quiz.opened:" + b, "quiz.closed:" + a, "quiz.closed:" + b}
	if got := f.events(t, class); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("events:\n got %v\nwant %v", got, want)
	}
	// A scheduled quiz back to draft, then published again later, opens once.
	*f.now = time.Date(2026, 4, 6, 10, 40, 0, 0, time.UTC)
	c := mk("C", "2026-04-06T12:00", "2026-04-06T13:00")
	if rec := f.do("POST", root+"/"+c+"/unpublish", "", w.ProfA); rec.Code != 200 {
		t.Fatalf("unpublish: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", root+"/"+c+"/publish", "", w.ProfA); rec.Code != 200 {
		t.Fatalf("publish again: %d %s", rec.Code, rec.Body)
	}
	*f.now = time.Date(2026, 4, 6, 11, 0, 0, 0, time.UTC)
	run()
	if got := f.events(t, class); len(got) != 6 || got[5] != "quiz.opened:"+c {
		t.Errorf("C: %v", got)
	}
}

// TestOpenQuizBadges: the student's class list carries the quizzes open now,
// each closing at its close plus the student's extension (the list reads the
// real clock: this quiz is open around now).
func TestOpenQuizBadges(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, member, qs := f.setup(t)
	*f.now = time.Now()
	root := "/app/classes/" + class.String() + "/quizzes"
	z := quiz(t, f.do("POST", root, `{"title":"Ouvert"}`, w.ProfA))
	one := root + "/" + z.ID.String()
	f.do("PUT", one+"/items", fmt.Sprintf(`{"items":[{"question_id":%q,"points":1}]}`, qs[0]), w.ProfA)
	day := func(d int) string { return time.Now().AddDate(0, 0, d).Format("2006-01-02") }
	if rec := f.do("PUT", one, body("Ouvert", "null", day(-1)+"T08:00", day(1)+"T20:00", "null", 1), w.ProfA); rec.Code != 200 {
		t.Fatalf("settings: %d %s", rec.Code, rec.Body)
	}
	list := func() []classes.MyClass {
		var v struct{ Classes []classes.MyClass }
		_ = json.Unmarshal(f.do("GET", "/app/me/classes", "", w.StudentAC).Body.Bytes(), &v)
		return v.Classes
	}
	if got := list(); len(got) != 1 || len(got[0].OpenQuizzes) != 0 {
		t.Fatalf("a draft: %+v", got)
	}
	f.do("POST", one+"/publish", "", w.ProfA)
	got := list()
	if len(got) != 1 || len(got[0].OpenQuizzes) != 1 || got[0].OpenQuizzes[0].ID != z.ID {
		t.Fatalf("open: %+v", got)
	}
	closes := got[0].OpenQuizzes[0].ClosesAt
	f.do("PUT", one+"/extensions/"+member.String(), `{"minutes":30}`, w.ProfA)
	if got = list(); !got[0].OpenQuizzes[0].ClosesAt.Equal(closes.Add(30 * time.Minute)) {
		t.Errorf("with the extension: %+v", got[0].OpenQuizzes)
	}
	f.do("POST", one+"/close", "", w.ProfA)
	// Closed by hand: now, plus the 30 minutes for this student.
	if got = list(); len(got[0].OpenQuizzes) != 1 {
		t.Errorf("closed, the extension still running: %+v", got[0].OpenQuizzes)
	}
	if _, err := f.owner.Exec(context.Background(), `DELETE FROM assessment_extensions WHERE member_id = $1`, member); err != nil {
		t.Fatal(err)
	}
	if got = list(); len(got[0].OpenQuizzes) != 0 {
		t.Errorf("closed: %+v", got[0].OpenQuizzes)
	}
}

// TestAnnounceGuard: an announcement is written only while it is true as the
// row stands (a sweeper run that listed a quiz before a reschedule or a
// return to draft committed writes nothing).
func TestAnnounceGuard(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	class, _, qs := f.setup(t)
	root := "/app/classes/" + class.String() + "/quizzes"
	z := quiz(t, f.do("POST", root, `{"title":"G"}`, w.ProfA))
	one := root + "/" + z.ID.String()
	f.do("PUT", one+"/items", fmt.Sprintf(`{"items":[{"question_id":%q,"points":1}]}`, qs[0]), w.ProfA)
	f.do("PUT", one, body("G", "null", "2026-04-06T10:00", "2026-04-06T12:00", "null", 1), w.ProfA)
	q := dbq.New(f.owner)
	try := func(event string, at time.Time) int64 {
		n, err := q.AnnounceQuizWindow(ctx, dbq.AnnounceQuizWindowParams{ID: z.ID, OrgID: w.A.Org.ID, Event: event, Now: at})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	open := time.Date(2026, 4, 6, 9, 30, 0, 0, time.UTC)
	if n := try("opened", open); n != 0 {
		t.Error("a draft announced opened")
	}
	if n := try("closed", open); n != 0 {
		t.Error("a draft announced closed")
	}
	f.do("POST", one+"/publish", "", w.ProfA)
	if n := try("opened", time.Date(2026, 4, 6, 8, 30, 0, 0, time.UTC)); n != 0 {
		t.Error("opened before its opening")
	}
	if n := try("closed", open); n != 0 {
		t.Error("closed while open")
	}
	if n := try("opened", open); n != 1 {
		t.Error("opened while open")
	}
}
