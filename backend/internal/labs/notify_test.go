package labs_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/notify"
	nt "github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
)

func (f fixture) accountOfMember(t *testing.T, member uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT account_id FROM class_members WHERE id = $1`, member).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// TestLabOpenedNotifications (M7-T01c): a normal lab's students are told
// once, when they first see it open: opened with no opening date (at once),
// opened with a future date (nothing; the sweeper at the date, once), its
// date moved into the past (at once); never a draft, a closed lab, the
// professor, a pending member or a disabled account. The payload holds ids
// and titles only.
func TestLabOpenedNotifications(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	class, _, _, _ := f.class(t, "LBNTFQPA")
	org := w.A.Org.ID
	_, amalID := f.liveMember(t, class, nil)
	amal := f.accountOfMember(t, amalID)
	badr, _ := nt.Student(t, f.owner, org, class, "active", "active")
	pending, _ := nt.Student(t, f.owner, org, class, "pending", "active")
	disabled, _ := nt.Student(t, f.owner, org, class, "active", "disabled")
	base := "/app/classes/" + class.String() + "/labs"
	create := func(title string) uuid.UUID {
		t.Helper()
		rec := f.do("POST", base, fmt.Sprintf(`{"title":%q,"kind":"normal"}`, title), w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", rec.Code, rec.Body)
		}
		return lab(t, rec).ID
	}
	open := func(id uuid.UUID) {
		t.Helper()
		if rec := f.do("POST", base+"/"+id.String()+"/open", "", w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("open: %d %s", rec.Code, rec.Body)
		}
	}
	dates := func(id uuid.UUID, title, opens string) {
		t.Helper()
		if rec := f.do("PUT", base+"/"+id.String(), fmt.Sprintf(`{"title":%q,"body_md":"","opens_at":%q,"closes_at":""}`, title, opens), w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("dates: %d %s", rec.Code, rec.Body)
		}
	}
	told := func(want int) {
		t.Helper()
		for _, acc := range []uuid.UUID{amal, badr} {
			if n, e := len(nt.Payloads(t, f.owner, acc, notify.LabOpened)), nt.Told(t, f.owner, acc, notify.LabOpened); n != want || e != want {
				t.Errorf("student %s: %d notifications, %d events; want %d", acc, n, e, want)
			}
		}
		for _, acc := range []uuid.UUID{pending, disabled, w.A.Professor.ID} {
			if n := len(nt.Payloads(t, f.owner, acc, notify.LabOpened)); n != 0 {
				t.Errorf("not told %s: %d", acc, n)
			}
		}
	}
	run := func() {
		t.Helper()
		if err := f.svc.AnnounceOpenings(ctx); err != nil {
			t.Fatal(err)
		}
	}
	// A draft: nothing. Opened with no date: at once, once.
	now := create("TP Index")
	dates(now, "TP Index", "")
	told(0)
	open(now)
	open(now)
	run()
	told(1)
	p := nt.Payloads(t, f.owner, badr, notify.LabOpened)[0]
	nt.Keys(t, p, "class", "class_title", "lab", "lab_title")
	if p["lab"] != now.String() || p["lab_title"] != "TP Index" || p["class"] != class.String() || p["class_title"] != "L3" {
		t.Errorf("payload: %v", p)
	}
	// Opened before its date: nothing until the sweeper finds the date past.
	later := create("TP Plus tard")
	dates(later, "TP Plus tard", wall(t, 24*time.Hour))
	open(later)
	run()
	told(1)
	f.exec(t, `UPDATE labs SET opens_at = now() - interval '1 minute' WHERE id = $1`, later)
	before := f.classEvents(t, class, "lab.opened")
	run()
	run()
	told(2)
	if n := f.classEvents(t, class, "lab.opened"); n != before+1 {
		t.Errorf("the sweeper's opening on the class topic: %d, want %d", n, before+1)
	}
	// Its date moved again (past, then future, then past): never again.
	dates(later, "TP Plus tard", wall(t, 2*time.Hour))
	dates(later, "TP Plus tard", wall(t, -2*time.Hour))
	run()
	told(2)
	// Opened with a future date, then the date moved into the past: at once.
	moved := create("TP Avancé")
	dates(moved, "TP Avancé", wall(t, 24*time.Hour))
	open(moved)
	told(2)
	dates(moved, "TP Avancé", wall(t, -time.Hour))
	told(3)
	run()
	told(3)
	// Closed before its date: never told.
	never := create("TP Annulé")
	dates(never, "TP Annulé", wall(t, 24*time.Hour))
	open(never)
	if rec := f.do("POST", base+"/"+never.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("close: %d %s", rec.Code, rec.Body)
	}
	f.exec(t, `UPDATE labs SET opens_at = now() - interval '1 minute' WHERE id = $1`, never)
	run()
	told(3)
}

// TestLiveLabOpenedNotifications (M7-T01c): a live lab opened while its
// session is planned tells nobody; the session's opening tells its group's
// active students, once; a live lab opened while its session is open tells
// them at once.
func TestLiveLabOpenedNotifications(t *testing.T) {
	f := filesFixture(t)
	w := f.w
	class, planned, open, _ := f.class(t, "LBNTFLVA")
	org := w.A.Org.ID
	_, inID := f.liveMember(t, class, nil)
	_, outID := f.liveMember(t, class, nil)
	in, out := f.accountOfMember(t, inID), f.accountOfMember(t, outID)
	g := nt.Group(t, f.owner, org, class, inID)
	f.exec(t, `UPDATE attendance_sessions SET group_id = $1 WHERE id = $2`, g, planned)
	base := "/app/classes/" + class.String() + "/labs"
	live := func(title string, session uuid.UUID) uuid.UUID {
		t.Helper()
		rec := f.do("POST", base, fmt.Sprintf(`{"title":%q,"kind":"live","session_id":%q}`, title, session), w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", rec.Code, rec.Body)
		}
		id := lab(t, rec).ID
		if rec := f.do("POST", base+"/"+id.String()+"/open", "", w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("open: %d %s", rec.Code, rec.Body)
		}
		return id
	}
	count := func(acc uuid.UUID) int { return len(nt.Payloads(t, f.owner, acc, notify.LabOpened)) }
	// The open session (no group): at once, to everyone.
	live("TP Direct", open)
	if count(in) != 1 || count(out) != 1 {
		t.Fatalf("an open session's lab: %d %d", count(in), count(out))
	}
	// Two labs of the planned TD session: nothing yet; its opening, the group only, once per lab.
	a := live("TP TD 1", planned)
	live("TP TD 2", planned)
	if count(in) != 1 {
		t.Fatalf("a planned session's lab told: %d", count(in))
	}
	f.exec(t, `UPDATE attendance_sessions SET status = 'closed', closed_at = now() WHERE id = $1`, open)
	if rec := f.do("POST", "/app/classes/"+class.String()+"/attendance/sessions/"+planned.String()+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("open the session: %d %s", rec.Code, rec.Body)
	}
	// Two notifications, one notification.created event (one refresh of the bell).
	if count(in) != 3 || count(out) != 1 || nt.Told(t, f.owner, in, notify.LabOpened) != 2 {
		t.Fatalf("the session's opening: in %d, out %d", count(in), count(out))
	}
	// A lab added and opened to the open session afterwards: at once, the group.
	live("TP TD 3", planned)
	if count(in) != 4 || count(out) != 1 {
		t.Errorf("a lab of the opened session: in %d, out %d", count(in), count(out))
	}
	if p := nt.Payloads(t, f.owner, in, notify.LabOpened)[1]; p["lab"] != a.String() || p["lab_title"] != "TP TD 1" {
		t.Errorf("payload: %v", p)
	}
}

// TestLabExtensionNotifications (M7-T01c): a reopen granted or moved tells
// that student once each time (the lab's title and the date); the same
// date again and a removal tell nothing; a disabled account nothing.
func TestLabExtensionNotifications(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, _, _, _ := f.class(t, "LBNTFEXA")
	base := "/app/classes/" + class.String() + "/labs"
	rec := f.do("POST", base, `{"title":"TP Reprise","kind":"normal"}`, w.ProfA)
	lid := lab(t, rec).ID
	one := base + "/" + lid.String()
	f.do("POST", one+"/open", "", w.ProfA)
	_, amalID := f.liveMember(t, class, nil)
	_, offID := f.liveMember(t, class, nil)
	amal, off := f.accountOfMember(t, amalID), f.accountOfMember(t, offID)
	f.exec(t, `UPDATE accounts SET status = 'disabled' WHERE id = $1`, off)
	set := func(member uuid.UUID, until string) {
		t.Helper()
		if rec := f.do("PUT", one+"/extensions/"+member.String(), fmt.Sprintf(`{"until":%q}`, until), w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("reopen: %d %s", rec.Code, rec.Body)
		}
	}
	d1, d2 := wall(t, 48*time.Hour), wall(t, 72*time.Hour)
	set(amalID, d1)
	set(amalID, d1)
	set(amalID, d2)
	if rec := f.do("DELETE", one+"/extensions/"+amalID.String(), "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	set(offID, d1)
	p := nt.Payloads(t, f.owner, amal, notify.LabExtension)
	if len(p) != 2 || nt.Told(t, f.owner, amal, notify.LabExtension) != 2 {
		t.Fatalf("granted then moved: %v", p)
	}
	nt.Keys(t, p[0], "class", "class_title", "lab", "lab_title", "until")
	until, err := time.Parse(time.RFC3339, fmt.Sprint(p[1]["until"]))
	loc, _ := time.LoadLocation("Africa/Casablanca")
	if err != nil || until.In(loc).Format("2006-01-02T15:04") != d2 || p[0]["lab"] != lid.String() || p[0]["lab_title"] != "TP Reprise" {
		t.Errorf("payloads: %v (%v)", p, err)
	}
	if n := len(nt.Payloads(t, f.owner, off, notify.LabExtension)); n != 0 {
		t.Errorf("a disabled account told: %d", n)
	}
}

// TestLabFeedbackNotifications (M7-T01c): a mark given or changed tells the
// student once each time, with the lab and the exercise only (never the
// comment nor the mark); the same mark again, a comment-only edit, a
// removal and a student out of a live lab's group tell nothing.
func TestLabFeedbackNotifications(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, planned, _, _ := f.class(t, "LBNTFFBA")
	base := "/app/classes/" + class.String() + "/labs"
	lid := lab(t, f.do("POST", base, `{"title":"TP SQL","kind":"normal"}`, w.ProfA)).ID
	one := base + "/" + lid.String()
	eid := lab(t, f.do("POST", one+"/exercises", `{"title":"Jointures","body_md":""}`, w.ProfA)).Items[0].ID
	f.do("POST", one+"/open", "", w.ProfA)
	amal, amalID := f.liveMember(t, class, nil)
	acc := f.accountOfMember(t, amalID)
	if rec := f.do("PUT", "/app/me/classes/"+class.String()+"/labs/"+lid.String()+"/exercises/"+eid.String()+"/submission", `{"rev":0,"text_md":"réponse","file_ids":[]}`, amal); rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	var sid uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT id FROM lab_submissions WHERE lab_id = $1`, lid).Scan(&sid); err != nil {
		t.Fatal(err)
	}
	path := one + "/submissions/" + sid.String() + "/feedback"
	mark := func(body string) {
		t.Helper()
		if rec := f.do("PUT", path, body, w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("feedback: %d %s", rec.Code, rec.Body)
		}
	}
	mark(`{"status":"redo","comment":"Revoir la clause ON secrète","rev":1}`)
	mark(`{"status":"redo","comment":"Revoir la clause ON secrète","rev":1}`)
	mark(`{"status":"redo","comment":"Revoir la clause ON, et le WHERE","rev":1}`)
	mark(`{"status":"ok","comment":"","rev":1}`)
	if rec := f.do("DELETE", path, "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	p := nt.Payloads(t, f.owner, acc, notify.LabFeedback)
	if len(p) != 2 || nt.Told(t, f.owner, acc, notify.LabFeedback) != 2 {
		t.Fatalf("given then changed: %v", p)
	}
	nt.Keys(t, p[0], "class", "class_title", "lab", "lab_title", "exercise", "exercise_title")
	if p[0]["lab"] != lid.String() || p[0]["lab_title"] != "TP SQL" || p[0]["exercise"] != eid.String() || p[0]["exercise_title"] != "Jointures" {
		t.Errorf("payload: %v", p[0])
	}
	if n := len(nt.Payloads(t, f.owner, w.A.Professor.ID, notify.LabFeedback)); n != 0 {
		t.Errorf("the professor told: %d", n)
	}
	// The lab now a live one of a session for another group (the student
	// left it): a new mark tells nothing; the student no longer sees it.
	_, otherID := f.liveMember(t, class, nil)
	g := nt.Group(t, f.owner, w.A.Org.ID, class, otherID)
	f.exec(t, `UPDATE attendance_sessions SET group_id = $1 WHERE id = $2`, g, planned)
	f.exec(t, `UPDATE labs SET kind = 'live', session_id = $1, opens_at = NULL, closes_at = NULL WHERE id = $2`, planned, lid)
	mark(`{"status":"redo","comment":"","rev":1}`)
	if n := nt.Told(t, f.owner, acc, notify.LabFeedback); n != 2 {
		t.Errorf("out of the group, told: %d", n)
	}
}
