package attendance_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/attendance"
)

type gridResp struct {
	Sessions  []attendance.GridSession
	Students  []attendance.GridRow
	Truncated map[string]bool
}

type pastResp struct {
	Sessions []attendance.Session
	Next     string
}

// TestHistoryAndGrid (M1-T18): the past sessions (closed, newest first, a
// group's with the whole class's) and the grid's cells; a correction shows
// in the grid.
func TestHistoryAndGrid(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class, td1, _ := f.class(t, 0, 0)
	td2 := decode[struct{ Group struct{ ID uuid.UUID } }](t,
		f.do("POST", "/app/classes/"+class.String()+"/groups", `{"kind":"td","name":"TD2"}`, w.ProfA)).Group.ID
	a1, a1ID := f.namedStudent(t, class, td1, "active", "Amina Benali")
	_, b1ID := f.namedStudent(t, class, td1, "active", "Badr Alaoui")
	c2, c2ID := f.namedStudent(t, class, td2, "active", "Chaima Tazi")
	base := f.clock.now()
	closeIt := func(id uuid.UUID) {
		if rec := f.do("POST", sessionsPath(class)+"/"+id.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("close: %d %s", rec.Code, rec.Body)
		}
	}
	// 1: the whole class (Amina checks in); 2: TD1; 3: TD2, open (Chaima checks in).
	whole := f.start(t, class, `{}`)
	f.checkIn(a1, whole.ID, "code", f.code(t, class, whole.ID).Code.Code)
	closeIt(whole.ID)
	f.clock.set(base.Add(time.Hour))
	td1s := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	closeIt(td1s.ID)
	f.clock.set(base.Add(2 * time.Hour))
	td2s := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td2))
	f.checkIn(c2, td2s.ID, "code", f.code(t, class, td2s.ID).Code.Code)
	f.start(t, class, fmt.Sprintf(`{"group_id":%q,"planned_for":%q}`, td1, f.clock.now().Add(72*time.Hour).UTC().Format("2006-01-02T15:04")))

	past := decode[pastResp](t, f.do("GET", "/app/classes/"+class.String()+"/attendance/past", "", w.ProfA))
	if len(past.Sessions) != 2 || past.Sessions[0].ID != td1s.ID || past.Sessions[1].ID != whole.ID || past.Next != "" ||
		past.Sessions[1].Present != 1 || past.Sessions[1].Absent != 2 {
		t.Errorf("past: %+v", past)
	}
	if p := decode[pastResp](t, f.do("GET", "/app/classes/"+class.String()+"/attendance/past?group_id="+td2.String(), "", w.ProfA)); len(p.Sessions) != 1 || p.Sessions[0].ID != whole.ID {
		t.Errorf("past of TD2: %+v", p)
	}

	g := decode[gridResp](t, f.do("GET", "/app/classes/"+class.String()+"/attendance/grid", "", w.ProfA))
	if len(g.Sessions) != 3 || g.Sessions[0].ID != whole.ID || g.Sessions[2].ID != td2s.ID || g.Truncated["sessions"] || g.Truncated["students"] {
		t.Fatalf("grid sessions: %+v", g)
	}
	cells := map[uuid.UUID]string{}
	for _, r := range g.Students {
		cells[r.MemberID] = r.Cells
	}
	// Columns: whole (closed), TD1 (closed), TD2 (open).
	if cells[a1ID] != "PA." || cells[b1ID] != "AA." || cells[c2ID] != "A.P" || g.Students[0].Name != "Amina Benali" {
		t.Errorf("cells: %v", cells)
	}
	// TD1's grid: TD1's and the whole class's sessions, TD1's students.
	g1 := decode[gridResp](t, f.do("GET", "/app/classes/"+class.String()+"/attendance/grid?group_id="+td1.String(), "", w.ProfA))
	if len(g1.Sessions) != 2 || len(g1.Students) != 2 {
		t.Errorf("TD1 grid: %+v", g1)
	}
	// A student who joined after the closes is not concerned by them (".",
	// not counted as expected), only by the open session of their group.
	_, lateID := f.namedStudent(t, class, td2, "active", "Zineb Late")
	g = decode[gridResp](t, f.do("GET", "/app/classes/"+class.String()+"/attendance/grid", "", w.ProfA))
	for _, r := range g.Students {
		if r.MemberID == lateID && r.Cells != "..-" {
			t.Errorf("a newcomer's cells: %s", r.Cells)
		}
	}
	// A group of another class is refused.
	other, otherGroup, _ := f.class(t, 0, 0)
	_ = other
	for _, p := range []string{"/past", "/grid"} {
		if rec := f.do("GET", "/app/classes/"+class.String()+"/attendance"+p+"?group_id="+otherGroup.String(), "", w.ProfA); rec.Code != http.StatusBadRequest {
			t.Errorf("another class's group %s: %d", p, rec.Code)
		}
	}
	// A cell edit is a correction; the grid follows.
	if rec := f.correct(class, td1s.ID, b1ID, `{"status":"excused","reason":"Certificat"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("correct: %d %s", rec.Code, rec.Body)
	}
	g = decode[gridResp](t, f.do("GET", "/app/classes/"+class.String()+"/attendance/grid", "", w.ProfA))
	for _, r := range g.Students {
		if r.MemberID == b1ID && r.Cells != "AE." {
			t.Errorf("after the correction: %s", r.Cells)
		}
	}

	// Access and validation.
	for _, p := range []string{"/past", "/grid"} {
		path := "/app/classes/" + class.String() + "/attendance" + p
		if rec := f.do("GET", path, "", w.ProfB); rec.Code != http.StatusNotFound {
			t.Errorf("other org %s: %d", p, rec.Code)
		}
		if rec := f.do("GET", path, "", f.otherProfessor(t)); rec.Code != http.StatusNotFound {
			t.Errorf("same-org professor %s: %d", p, rec.Code)
		}
		if rec := f.do("GET", path, "", w.StudentAC); rec.Code != http.StatusForbidden {
			t.Errorf("student %s: %d", p, rec.Code)
		}
		if rec := f.do("GET", path, "", w.ImpersonatingA); rec.Code != http.StatusOK {
			t.Errorf("impersonation %s: %d", p, rec.Code)
		}
		if rec := f.do("GET", path+"?group_id=nope", "", w.ProfA); rec.Code != http.StatusBadRequest {
			t.Errorf("bad group %s: %d", p, rec.Code)
		}
	}
}

// TestPastPages: 51 closed sessions come in two pages, without a gap or a
// repeat although they all opened at the same instant (the keyset ties on
// the id).
func TestPastPages(t *testing.T) {
	f := newFixture(t)
	class, _, _ := f.class(t, 0, 0)
	f.clock.set(f.clock.now().Add(-2 * time.Hour))
	for i := range 51 {
		x := f.start(t, class, `{}`)
		if rec := f.do("POST", sessionsPath(class)+"/"+x.ID.String()+"/close", "", f.world.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("close %d: %d", i, rec.Code)
		}
	}
	path := "/app/classes/" + class.String() + "/attendance/past"
	p1 := decode[pastResp](t, f.do("GET", path, "", f.world.ProfA))
	if len(p1.Sessions) != 50 || p1.Next == "" {
		t.Fatalf("page 1: %d %q", len(p1.Sessions), p1.Next)
	}
	p2 := decode[pastResp](t, f.do("GET", path+"?before="+p1.Next, "", f.world.ProfA))
	if len(p2.Sessions) != 1 || p2.Next != "" {
		t.Errorf("page 2: %+v", p2)
	}
	seen := map[uuid.UUID]bool{}
	for _, x := range append(p1.Sessions, p2.Sessions...) {
		if seen[x.ID] {
			t.Errorf("repeated: %s", x.ID)
		}
		seen[x.ID] = true
	}
	if len(seen) != 51 {
		t.Errorf("sessions seen: %d", len(seen))
	}
	if rec := f.do("GET", path+"?before=x", "", f.world.ProfA); rec.Code != http.StatusBadRequest {
		t.Errorf("bad cursor: %d", rec.Code)
	}
}
