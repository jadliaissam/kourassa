package labs_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/labs"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// wall is an instant d from now in the fixture org's wall clock
// (Africa/Casablanca), as the API takes it (YYYY-MM-DDTHH:MM).
func wall(t *testing.T, d time.Duration) string {
	t.Helper()
	loc, err := time.LoadLocation("Africa/Casablanca")
	if err != nil {
		t.Fatal(err)
	}
	return time.Now().Add(d).In(loc).Format("2006-01-02T15:04")
}

func extensionOf(t *testing.T, rec *httptest.ResponseRecorder) *labs.Extension {
	t.Helper()
	var v struct{ Extension *labs.Extension }
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	return v.Extension
}

// userEvents returns the stored lab.extension events of an account.
func (f fixture) userEvents(t *testing.T, account uuid.UUID) []json.RawMessage {
	t.Helper()
	rows, err := f.owner.Query(context.Background(), `SELECT payload FROM events WHERE topic = $1 AND type = $2 ORDER BY seq`, "user:"+account.String(), labs.ExtensionEvent)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []json.RawMessage
	for rows.Next() {
		var p json.RawMessage
		_ = rows.Scan(&p)
		out = append(out, p)
	}
	return out
}

func (f fixture) accountOf(t *testing.T, member uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT account_id FROM class_members WHERE id = $1`, member).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// TestLabExtensions (M4-T06 acceptance, a normal lab): the owner reopens a
// closed lab for one student until a date; only that student saves, and
// only until then (the server's clock); the lab stays closed for the
// others. Granted, changed and removed, each audited and told to the
// student once (one stored event), pushed to the grid; the same again
// writes nothing. Refused: a draft, a past or malformed date, a member
// who is not an active student of the class, anyone but the owner, an
// archived class.
func TestLabExtensions(t *testing.T) {
	f := newFixture(t)
	w := f.w
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	class, _, _, _ := f.class(t, "LBEXTNAA")
	base := "/app/classes/" + class.String() + "/labs"
	rec := f.do("POST", base, `{"title":"TP","kind":"normal","session_id":null}`, w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	lid := lab(t, rec).ID
	one := base + "/" + lid.String()
	eid := lab(t, f.do("POST", one+"/exercises", `{"title":"Ex 1","body_md":""}`, w.ProfA)).Items[0].ID
	amal, amalID := f.liveMember(t, class, nil)
	badr, badrID := f.liveMember(t, class, nil)
	amalAcc, badrAcc := f.accountOf(t, amalID), f.accountOf(t, badrID)
	ext := func(member uuid.UUID) string { return one + "/extensions/" + member.String() }
	body := func(until string) string { return fmt.Sprintf(`{"until":%q}`, until) }
	mine := "/app/me/classes/" + class.String() + "/labs/" + lid.String()
	save := func(c *http.Cookie, rev int) (int, string) {
		t.Helper()
		rec := f.do("PUT", mine+"/exercises/"+eid.String()+"/submission", fmt.Sprintf(`{"rev":%d,"text_md":"réponse %d","file_ids":[]}`, rev, rev), c)
		return rec.Code, errCode(rec)
	}

	// A draft is not reopened.
	if rec := f.do("PUT", ext(amalID), body(wall(t, 24*time.Hour)), w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "lab_draft" {
		t.Errorf("a draft: %d %s", rec.Code, rec.Body)
	}
	f.do("POST", one+"/open", "", w.ProfA)
	if code, _ := save(amal, 0); code != http.StatusOK {
		t.Fatalf("open: %d", code)
	}
	f.do("POST", one+"/close", "", w.ProfA)
	if code, e := save(amal, 1); code != http.StatusConflict || e != "lab_closed" {
		t.Fatalf("closed: %d %s", code, e)
	}

	// The owner's grid watches its channel.
	prof := f.socket(t, srv, w.ProfA)
	if code := prof.send(labs.GridWatch, map[string]any{"lab_id": lid}); code != "" {
		t.Fatal(code)
	}
	// The next lab.extension_set (a student's save pushes too).
	nextSet := func() realtime.Envelope {
		t.Helper()
		for {
			if m := prof.pushed(); m.Type == labs.ExtensionSet {
				return m
			}
		}
	}

	// Dates: malformed, past, too far.
	for name, until := range map[string]string{"malformed": "demain", "empty": "", "past": wall(t, -time.Hour), "two years": wall(t, 2*365*24*time.Hour)} {
		if rec := f.do("PUT", ext(amalID), body(until), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_until" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}

	// Granted to Amal until tomorrow.
	tomorrow := wall(t, 24*time.Hour)
	rec = f.do("PUT", ext(amalID), body(tomorrow), w.ProfA)
	e := extensionOf(t, rec)
	if rec.Code != http.StatusOK || e == nil || e.MemberID != amalID || e.Until.Before(time.Now().Add(23*time.Hour)) {
		t.Fatalf("granted: %d %s", rec.Code, rec.Body)
	}
	until := e.Until
	if n := f.audits(t, "lab.extension_granted"); n != 1 {
		t.Errorf("audits: %d", n)
	}
	ev := f.userEvents(t, amalAcc)
	if len(ev) != 1 {
		t.Fatalf("events: %d", len(ev))
	}
	var payload map[string]any
	_ = json.Unmarshal(ev[0], &payload)
	if got := slices.Sorted(maps.Keys(payload)); !slices.Equal(got, []string{"class_id", "lab_id", "until"}) || payload["lab_id"] != lid.String() || payload["class_id"] != class.String() || payload["until"] == nil {
		t.Errorf("event payload: %s", ev[0])
	}
	m := nextSet()
	var push labs.ExtensionPush
	_ = json.Unmarshal(m.Data, &push)
	if m.Topic != labs.Topic(lid) || push.MemberID != amalID || push.Until == nil || !push.Until.Equal(until) {
		t.Errorf("grid push: %s %s %s", m.Topic, m.Type, m.Data)
	}
	if got := keys(t, m); !slices.Equal(got, []string{"lab_id", "member_id", "until"}) {
		t.Errorf("grid push payload: %v", got)
	}
	// The same again: nothing written, audited, told or pushed.
	if rec := f.do("PUT", ext(amalID), body(tomorrow), w.ProfA); rec.Code != http.StatusOK || extensionOf(t, rec) == nil {
		t.Errorf("same again: %d %s", rec.Code, rec.Body)
	}
	// (Nothing pushed: the next push is the change below.)
	if n := f.audits(t, "lab.extension_granted"); n != 1 || len(f.userEvents(t, amalAcc)) != 1 {
		t.Errorf("same again: %d audits, %d events", n, len(f.userEvents(t, amalAcc)))
	}

	// Only Amal saves; the lab stays closed for everyone.
	if code, e := save(amal, 1); code != http.StatusOK {
		t.Errorf("Amal reopened: %d %s", code, e)
	}
	if code, e := save(badr, 0); code != http.StatusConflict || e != "lab_closed" {
		t.Errorf("Badr: %d %s", code, e)
	}
	if s := f.labState(t, lid); s != labs.Closed {
		t.Errorf("state: %s", s)
	}
	// The student's views: Amal's reopen, none for Badr.
	if code, v := myLab(t, f, class, lid, amal); code != http.StatusOK || v.State != labs.Closed || v.ExtensionUntil == nil || !v.ExtensionUntil.Equal(until) {
		t.Errorf("Amal's lab: %d %+v", code, v.ExtensionUntil)
	}
	if _, v := myLab(t, f, class, lid, badr); v.ExtensionUntil != nil {
		t.Errorf("Badr's lab: %+v", v.ExtensionUntil)
	}
	if got := myLabs(t, f, class, amal); len(got) != 1 || got[0].ExtensionUntil == nil {
		t.Errorf("Amal's list: %+v", got)
	}
	if got := myLabs(t, f, class, badr); len(got) != 1 || got[0].ExtensionUntil != nil {
		t.Errorf("Badr's list: %+v", got)
	}
	// The grid's rows.
	var g gridList
	_ = json.Unmarshal(f.do("GET", one+"/submissions", "", w.ProfA).Body.Bytes(), &g)
	rows := map[uuid.UUID]labs.GridStudent{}
	for _, s := range g.Students {
		rows[s.MemberID] = s
	}
	if r := rows[amalID]; r.ExtensionUntil == nil || !r.ExtensionUntil.Equal(until) || rows[badrID].ExtensionUntil != nil {
		t.Errorf("grid rows: %+v", g.Students)
	}

	// Past the date (the server's clock): refused again, and gone from the
	// student's views; the grid still shows it.
	f.svc.WithClock(func() time.Time { return time.Now().Add(48 * time.Hour) })
	if code, e := save(amal, 2); code != http.StatusConflict || e != "lab_closed" {
		t.Errorf("after the date: %d %s", code, e)
	}
	if _, v := myLab(t, f, class, lid, amal); v.ExtensionUntil != nil {
		t.Errorf("after the date, the lab: %+v", v.ExtensionUntil)
	}
	f.svc.WithClock(time.Now)

	// Changed: audited and told again.
	rec = f.do("PUT", ext(amalID), body(wall(t, 72*time.Hour)), w.ProfA)
	changed := extensionOf(t, rec)
	if rec.Code != http.StatusOK || changed == nil || !changed.Until.After(until) {
		t.Fatalf("changed: %d %s", rec.Code, rec.Body)
	}
	if n := f.audits(t, "lab.extension_granted"); n != 2 || len(f.userEvents(t, amalAcc)) != 2 {
		t.Errorf("changed: %d audits, %d events", n, len(f.userEvents(t, amalAcc)))
	}
	m = nextSet()
	push = labs.ExtensionPush{}
	_ = json.Unmarshal(m.Data, &push)
	if m.Type != labs.ExtensionSet || push.Until == nil || !push.Until.Equal(changed.Until) {
		t.Errorf("changed pushed (the same again pushed nothing): %s %s", m.Type, m.Data)
	}

	// Removed: told once (until null); removing none changes nothing.
	rec = f.do("DELETE", ext(amalID), "", w.ProfA)
	if rec.Code != http.StatusOK || extensionOf(t, rec) != nil {
		t.Errorf("removed: %d %s", rec.Code, rec.Body)
	}
	m = nextSet()
	push = labs.ExtensionPush{}
	_ = json.Unmarshal(m.Data, &push)
	if m.Type != labs.ExtensionSet || push.MemberID != amalID || push.Until != nil {
		t.Errorf("removal pushed: %s %s", m.Type, m.Data)
	}
	f.do("DELETE", ext(amalID), "", w.ProfA)
	ev = f.userEvents(t, amalAcc)
	if n := f.audits(t, "lab.extension_removed"); n != 1 || len(ev) != 3 {
		t.Errorf("removal: %d audits, %d events", n, len(ev))
	}
	payload = nil
	_ = json.Unmarshal(ev[len(ev)-1], &payload)
	if v, ok := payload["until"]; !ok || v != nil {
		t.Errorf("removal event: %s", ev[len(ev)-1])
	}
	if code, e := save(amal, 2); code != http.StatusConflict || e != "lab_closed" {
		t.Errorf("after the removal: %d %s", code, e)
	}

	// Nobody else: a colleague and another org 404; a student, the admin,
	// an impersonation of the owner 403.
	in := body(tomorrow)
	for name, c := range map[string]*http.Cookie{"colleague": f.colleague(t), "another org": w.ProfB} {
		for _, method := range []string{"PUT", "DELETE"} {
			if rec := f.do(method, ext(badrID), in, c); rec.Code != http.StatusNotFound {
				t.Errorf("%s %s: %d", name, method, rec.Code)
			}
		}
	}
	w.EnsureImpersonation(t)
	for name, c := range map[string]*http.Cookie{"student": amal, "admin": w.AdminC, "impersonation": w.ImpersonatingA} {
		for _, method := range []string{"PUT", "DELETE"} {
			if rec := f.do(method, ext(badrID), in, c); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s: %d", name, method, rec.Code)
			}
		}
	}
	// Not an active student of the class: unknown, pending, removed, of
	// another class: 404.
	pending, removed, elsewhere := uuid.New(), uuid.New(), uuid.New()
	other, _, _, _ := f.class(t, "LBEXTNBB")
	for member, row := range map[uuid.UUID]struct {
		class  uuid.UUID
		status string
	}{pending: {class, "pending"}, removed: {class, "removed"}, elsewhere: {other, "active"}} {
		acc := uuid.New()
		f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name) VALUES ($1, 'student', $2, $3, 'X')`, acc, w.A.Org.ID, acc.String()+"@etu.test")
		f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, $5)`, member, w.A.Org.ID, row.class, acc, row.status)
	}
	for name, member := range map[string]uuid.UUID{"unknown": uuid.New(), "pending": pending, "removed": removed, "another class's": elsewhere} {
		if rec := f.do("PUT", ext(member), in, w.ProfA); rec.Code != http.StatusNotFound {
			t.Errorf("%s member: %d %s", name, rec.Code, rec.Body)
		}
	}
	// Another class's lab under this class: 404, both ways.
	rec = f.do("POST", "/app/classes/"+other.String()+"/labs", `{"title":"Ailleurs","kind":"normal","session_id":null}`, w.ProfA)
	otherLab := lab(t, rec).ID
	f.do("POST", "/app/classes/"+other.String()+"/labs/"+otherLab.String()+"/open", "", w.ProfA)
	for _, method := range []string{"PUT", "DELETE"} {
		if rec := f.do(method, base+"/"+otherLab.String()+"/extensions/"+badrID.String(), in, w.ProfA); rec.Code != http.StatusNotFound {
			t.Errorf("another class's lab under this class, %s: %d %s", method, rec.Code, rec.Body)
		}
	}
	// An unknown member's removal: nothing to remove, 200.
	if rec := f.do("DELETE", ext(uuid.New()), "", w.ProfA); rec.Code != http.StatusOK || extensionOf(t, rec) != nil {
		t.Errorf("an unknown member's removal: %d %s", rec.Code, rec.Body)
	}
	if n := f.audits(t, "lab.extension_granted"); n != 2 || len(f.userEvents(t, badrAcc)) != 0 {
		t.Errorf("refused: %d audits; Badr got %d events", n, len(f.userEvents(t, badrAcc)))
	}

	// A disabled account (a deleted student's "former" member): reopened,
	// not told.
	f.exec(t, `UPDATE accounts SET status = 'disabled' WHERE id = $1`, badrAcc)
	if rec := f.do("PUT", ext(badrID), in, w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("a disabled account: %d %s", rec.Code, rec.Body)
	}
	if n := len(f.userEvents(t, badrAcc)); n != 0 {
		t.Errorf("a disabled account told: %d", n)
	}
	// Pushed to the grid all the same; the next push after the removal (the
	// removal of none and the refusals pushed nothing).
	m = nextSet()
	push = labs.ExtensionPush{}
	_ = json.Unmarshal(m.Data, &push)
	if m.Type != labs.ExtensionSet || push.MemberID != badrID || push.Until == nil {
		t.Errorf("the next push: %s %s", m.Type, m.Data)
	}
	// A member removed since keeps the row: the grid no longer lists them
	// but still gives their reopen; its removal is not told.
	f.exec(t, `UPDATE accounts SET status = 'active' WHERE id = $1`, badrAcc)
	f.exec(t, `UPDATE class_members SET status = 'removed' WHERE id = $1`, badrID)
	g = gridList{}
	_ = json.Unmarshal(f.do("GET", one+"/submissions", "", w.ProfA).Body.Bytes(), &g)
	if len(g.Students) != 1 || len(g.Extensions) != 1 || g.Extensions[0].MemberID != badrID || g.Extensions[0].Name == "" {
		t.Errorf("a removed member's reopen in the grid: %+v %+v", g.Students, g.Extensions)
	}
	if rec := f.do("DELETE", ext(badrID), "", w.ProfA); rec.Code != http.StatusOK || extensionOf(t, rec) != nil {
		t.Errorf("a removed member's reopen removed: %d %s", rec.Code, rec.Body)
	}
	if n := len(f.userEvents(t, badrAcc)); n != 0 {
		t.Errorf("a removed member told: %d", n)
	}

	// An archived class: read only.
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, class)
	for _, method := range []string{"PUT", "DELETE"} {
		if rec := f.do(method, ext(amalID), in, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
			t.Errorf("archived %s: %d %s", method, rec.Code, rec.Body)
		}
	}
	if len(f.userEvents(t, amalAcc)) != 3 {
		t.Errorf("events at the end: %d", len(f.userEvents(t, amalAcc)))
	}
}

// TestLabExtensionAdvance: a reopen granted while a normal lab is open
// runs past its due date and the sweeper's close.
func TestLabExtensionAdvance(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, _, _, _ := f.class(t, "LBEXTNAD")
	base := "/app/classes/" + class.String() + "/labs"
	lid := lab(t, f.do("POST", base, `{"title":"TP","kind":"normal","session_id":null}`, w.ProfA)).ID
	one := base + "/" + lid.String()
	eid := lab(t, f.do("POST", one+"/exercises", `{"title":"Ex 1","body_md":""}`, w.ProfA)).Items[0].ID
	if rec := f.do("POST", one+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("open: %d %s", rec.Code, rec.Body)
	}
	amal, amalID := f.liveMember(t, class, nil)
	badr, _ := f.liveMember(t, class, nil)
	if rec := f.do("PUT", one+"/extensions/"+amalID.String(), fmt.Sprintf(`{"until":%q}`, wall(t, 48*time.Hour)), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("granted in advance: %d %s", rec.Code, rec.Body)
	}
	// The due date passes; the sweeper closes the lab.
	f.exec(t, `UPDATE labs SET closes_at = now() - interval '1 minute' WHERE id = $1`, lid)
	if err := f.svc.CloseDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := f.labState(t, lid); s != labs.Closed {
		t.Fatalf("state: %s", s)
	}
	path := "/app/me/classes/" + class.String() + "/labs/" + lid.String() + "/exercises/" + eid.String() + "/submission"
	if rec := f.do("PUT", path, `{"rev":0,"text_md":"après","file_ids":[]}`, amal); rec.Code != http.StatusOK {
		t.Errorf("Amal after the due date: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", path, `{"rev":0,"text_md":"après","file_ids":[]}`, badr); rec.Code != http.StatusConflict || errCode(rec) != "lab_closed" {
		t.Errorf("Badr after the due date: %d %s", rec.Code, rec.Body)
	}
}

// TestLiveLabExtension (M4-T06 acceptance, a live lab): a reopen lifts the
// presence rule for that student (an excused absence), before and after
// the close; another absent student is still refused; the release rule
// stays. A group's session: only that group's members are reopened for.
func TestLiveLabExtension(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, _, open, _ := f.class(t, "LBEXTNLV")
	base := "/app/classes/" + class.String() + "/labs"
	l := lab(t, f.do("POST", base, fmt.Sprintf(`{"title":"En direct","kind":"live","session_id":%q}`, open), w.ProfA))
	one := base + "/" + l.ID.String()
	released := lab(t, f.do("POST", one+"/exercises", `{"title":"Ex 1","body_md":""}`, w.ProfA)).Items[0].ID
	hidden := lab(t, f.do("POST", one+"/exercises", `{"title":"Ex 2","body_md":""}`, w.ProfA)).Items[1].ID
	f.do("POST", one+"/exercises/"+released.String()+"/release", "", w.ProfA)
	if rec := f.do("POST", one+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("open: %d %s", rec.Code, rec.Body)
	}
	present, presentID := f.liveMember(t, class, nil)
	absent, absentID := f.liveMember(t, class, nil)
	other, otherID := f.liveMember(t, class, nil)
	f.record(t, class, open, presentID, "present", "qr")
	f.record(t, class, open, absentID, "absent", "manual")
	f.record(t, class, open, otherID, "absent", "manual")
	save := func(c *http.Cookie, eid uuid.UUID, rev int) (int, string) {
		t.Helper()
		rec := f.do("PUT", "/app/me/classes/"+class.String()+"/labs/"+l.ID.String()+"/exercises/"+eid.String()+"/submission",
			fmt.Sprintf(`{"rev":%d,"text_md":"réponse %d","file_ids":[]}`, rev, rev), c)
		return rec.Code, errCode(rec)
	}
	if code, e := save(absent, released, 0); code != http.StatusForbidden || e != "not_present" {
		t.Fatalf("absent: %d %s", code, e)
	}
	if rec := f.do("PUT", one+"/extensions/"+absentID.String(), fmt.Sprintf(`{"until":%q}`, wall(t, 24*time.Hour)), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("granted: %d %s", rec.Code, rec.Body)
	}
	// Open: the excused student answers, the other absent one does not.
	if code, e := save(absent, released, 0); code != http.StatusOK {
		t.Errorf("excused while open: %d %s", code, e)
	}
	if code, e := save(other, released, 0); code != http.StatusForbidden || e != "not_present" {
		t.Errorf("another absent student: %d %s", code, e)
	}
	// Closed: the excused student still answers; the present one no longer.
	f.do("POST", one+"/close", "", w.ProfA)
	if code, e := save(absent, released, 1); code != http.StatusOK {
		t.Errorf("excused after the close: %d %s", code, e)
	}
	if code, e := save(present, released, 0); code != http.StatusConflict || e != "lab_closed" {
		t.Errorf("present after the close: %d %s", code, e)
	}
	// The release rule stays: an unreleased exercise is neither sent nor saved.
	if code, _ := save(absent, hidden, 0); code != http.StatusNotFound {
		t.Errorf("an unreleased exercise: %d", code)
	}
	if code, v := myLab(t, f, class, l.ID, absent); code != http.StatusOK || len(v.Exercises) != 1 || v.ExtensionUntil == nil || v.Present == nil || *v.Present {
		t.Errorf("the excused student's lab: %d %+v", code, v)
	}

	// A group's session: another group's member is not reopened for.
	td1, td2 := uuid.New(), uuid.New()
	f.exec(t, `INSERT INTO class_groups (id, org_id, class_id, kind, name) VALUES ($1, $3, $4, 'td', 'TD1'), ($2, $3, $4, 'td', 'TD2')`, td1, td2, w.A.Org.ID, class)
	session := uuid.New()
	f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, group_id, status, opened_at, ends_at, late_after_minutes, secret, created_by)
		VALUES ($1, $2, $3, $4, 'open', now(), now() + interval '2 hours', 10, decode(repeat('ab', 32), 'hex'), $5)`, session, w.A.Org.ID, class, td1, w.A.Professor.ID)
	gl := lab(t, f.do("POST", base, fmt.Sprintf(`{"title":"TD1","kind":"live","session_id":%q}`, session), w.ProfA))
	f.do("POST", base+"/"+gl.ID.String()+"/open", "", w.ProfA)
	_, inID := f.liveMember(t, class, &td1)
	_, outID := f.liveMember(t, class, &td2)
	in := fmt.Sprintf(`{"until":%q}`, wall(t, 24*time.Hour))
	if rec := f.do("PUT", base+"/"+gl.ID.String()+"/extensions/"+outID.String(), in, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("another group's member: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", base+"/"+gl.ID.String()+"/extensions/"+absentID.String(), in, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("a member of no group: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", base+"/"+gl.ID.String()+"/extensions/"+inID.String(), in, w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("the group's member: %d %s", rec.Code, rec.Body)
	}
}
