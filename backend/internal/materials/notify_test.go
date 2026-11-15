package materials_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	nt "github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
)

// TestReleaseNotifications (M7-T01c): one content.released notification per
// release the class's students can see, to its active students of active
// accounts (never the professor, a pending member, a disabled account or
// another class of the course): a section released at once (its chapters
// with it: one notification), a chapter of a hidden section (nothing; its
// section's release later tells once), a chapter of a visible section (one),
// a scheduled release by the sweeper (once, run twice), the same release
// again (nothing); a hide then a release again is a new release.
func TestReleaseNotifications(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	org := w.A.Org.ID
	course := decode[struct{ Course courses.View }](t, f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course.ID
	sec := func(body string) uuid.UUID {
		return decode[struct{ Section courses.Section }](t, f.do("POST", "/app/courses/"+course.String()+"/sections", body, w.ProfA)).Section.ID
	}
	a, b, c := sec(`{"title":"Intro"}`), sec(`{"title":"Tris"}`), sec(`{"title":"Graphes"}`)
	a1 := sec(fmt.Sprintf(`{"title":"Histoire","parent_id":%q}`, a))
	a2 := sec(fmt.Sprintf(`{"title":"Notations","parent_id":%q}`, a))
	sem := f.semester(t)
	class, other := f.classOf(t, course, sem), f.classOf(t, course, sem)
	s1, _ := nt.Student(t, f.owner, org, class, "active", "active")
	s2, _ := nt.Student(t, f.owner, org, class, "active", "active")
	pending, _ := nt.Student(t, f.owner, org, class, "pending", "active")
	disabled, _ := nt.Student(t, f.owner, org, class, "active", "disabled")
	elsewhere, _ := nt.Student(t, f.owner, org, other, "active", "active")
	set := func(section uuid.UUID, body string) {
		t.Helper()
		if rec := f.do("PUT", "/app/classes/"+class.String()+"/materials/"+section.String(), body, w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("release: %d %s", rec.Code, rec.Body)
		}
	}
	sections := func(acc uuid.UUID) []string {
		var out []string
		for _, p := range nt.Payloads(t, f.owner, acc, notify.ContentReleased) {
			out = append(out, fmt.Sprint(p["section_title"]))
		}
		return out
	}
	check := func(want ...string) {
		t.Helper()
		for _, acc := range []uuid.UUID{s1, s2} {
			if got := sections(acc); fmt.Sprint(got) != fmt.Sprint(want) || nt.Told(t, f.owner, acc, notify.ContentReleased) != len(want) {
				t.Errorf("student %s: %v, want %v", acc, got, want)
			}
		}
		for _, acc := range []uuid.UUID{pending, disabled, elsewhere, w.A.Professor.ID} {
			if got := sections(acc); len(got) != 0 {
				t.Errorf("not told %s: %v", acc, got)
			}
		}
	}
	// A chapter of a hidden section: unseen, nothing.
	set(a1, `{"mode":"visible"}`)
	check()
	// Its section: one notification, for the section (its chapter shows with it).
	set(a, `{"mode":"visible"}`)
	check("Intro")
	p := nt.Payloads(t, f.owner, s1, notify.ContentReleased)[0]
	nt.Keys(t, p, "class", "class_title", "section", "section_title")
	if p["class"] != class.String() || p["class_title"] != "L3" || p["section"] != a.String() {
		t.Errorf("payload: %v", p)
	}
	// The same again: nothing. A chapter of the visible section: one.
	set(a, `{"mode":"visible"}`)
	set(a2, `{"mode":"visible"}`)
	check("Intro", "Notations")
	// Scheduled: nothing before its date; the sweeper at the date, once.
	set(b, `{"mode":"scheduled","opens_at":"2026-03-22T10:00"}`)
	check("Intro", "Notations")
	*f.now = time.Date(2026, 3, 22, 9, 0, 0, 0, time.UTC)
	for range 2 {
		if err := f.svc.ReleaseDue(ctx); err != nil {
			t.Fatal(err)
		}
	}
	check("Intro", "Notations", "Tris")
	if p := nt.Payloads(t, f.owner, s2, notify.ContentReleased)[2]; p["section"] != b.String() {
		t.Errorf("the sweeper's payload: %v", p)
	}
	// A scheduled date already past: released at once, one notification.
	set(c, `{"mode":"scheduled","opens_at":"2026-03-01T10:00"}`)
	check("Intro", "Notations", "Tris", "Graphes")
	// Hidden, then released again: a new release, told again.
	set(c, `{"mode":"hidden"}`)
	set(c, `{"mode":"visible"}`)
	check("Intro", "Notations", "Tris", "Graphes", "Graphes")
}
