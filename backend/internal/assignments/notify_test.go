package assignments_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/notify"
	nt "github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
)

// TestAssignmentExtensionNotifications (M7-T01c): an extension granted or
// moved tells that student once each time (the assignment's title and the
// date); the same date again and a removal tell nothing; a disabled account
// and a student who does not see the assignment yet (its opening to come)
// nothing; never the professor.
func TestAssignmentExtensionNotifications(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, member := f.class(t)
	org := w.A.Org.ID
	off, offMember := nt.Student(t, f.owner, org, class, "active", "disabled")
	base := "/app/classes/" + class.String() + "/assignments"
	mk := func(title string) string {
		t.Helper()
		rec := f.do("POST", base, `{"title":"`+title+`","max_points":20,"category_id":null,"opens_at":"","closes_at":"2026-04-10T18:00","body_md":""}`, w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", rec.Code, rec.Body)
		}
		one := base + "/" + assignment(t, rec).ID.String()
		if rec := f.do("POST", one+"/open", "", w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("open: %d %s", rec.Code, rec.Body)
		}
		return one
	}
	set := func(one string, m uuid.UUID, until string) {
		t.Helper()
		if rec := f.do("PUT", one+"/extensions/"+m.String(), `{"until":"`+until+`"}`, w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("extend: %d %s", rec.Code, rec.Body)
		}
	}
	one := mk("Devoir 1")
	set(one, member, "2026-04-12T18:00")
	set(one, member, "2026-04-12T18:00")
	set(one, member, "2026-04-13T18:00")
	if rec := f.do("DELETE", one+"/extensions/"+member.String(), "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	set(one, offMember, "2026-04-12T18:00")
	p := nt.Payloads(t, f.owner, w.StudentA.ID, notify.AssignmentExtension)
	if len(p) != 2 || nt.Told(t, f.owner, w.StudentA.ID, notify.AssignmentExtension) != 2 {
		t.Fatalf("granted then moved: %v", p)
	}
	nt.Keys(t, p[0], "class", "class_title", "assignment", "assignment_title", "until")
	// 18:00 in Casablanca (UTC+1 then) is 17:00 UTC.
	if p[0]["assignment_title"] != "Devoir 1" || p[0]["until"] != "2026-04-12T17:00:00Z" || p[1]["until"] != "2026-04-13T17:00:00Z" || p[0]["class"] != class.String() {
		t.Errorf("payloads: %v", p)
	}
	if n := len(nt.Payloads(t, f.owner, off, notify.AssignmentExtension)) + len(nt.Payloads(t, f.owner, w.A.Professor.ID, notify.AssignmentExtension)); n != 0 {
		t.Errorf("a disabled account or the professor told: %d", n)
	}
	// An assignment the student does not see yet (its opening to come): no bell.
	two := mk("Devoir 2")
	f.exec(t, `UPDATE assignments SET opens_at = now() + interval '1 day' WHERE assessment_id = $1`, uuid.MustParse(two[len(base)+1:]))
	set(two, member, "2026-04-12T18:00")
	if n := len(nt.Payloads(t, f.owner, w.StudentA.ID, notify.AssignmentExtension)); n != 2 {
		t.Errorf("an unseen assignment's extension told: %d", n)
	}
}
