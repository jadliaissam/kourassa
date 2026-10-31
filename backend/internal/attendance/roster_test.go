package attendance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/attendance"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// askRoster sends attendance.roster and returns its ack.
func askRoster(t *testing.T, ws *websocket.Conn, session uuid.UUID) wsMsg {
	t.Helper()
	id := uuid.NewString()
	b, _ := json.Marshal(map[string]any{"id": id, "type": attendance.RosterMessage, "data": map[string]any{"session_id": session}})
	if err := ws.Write(context.Background(), websocket.MessageText, b); err != nil {
		t.Fatal(err)
	}
	for {
		m, err := readWS(ws, 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if m.Type == "ack" && m.ID == id {
			return m
		}
	}
}

// nextWithin returns the next message of type typ, failing after d.
func nextWithin(t *testing.T, ws *websocket.Conn, typ string, d time.Duration) wsMsg {
	t.Helper()
	deadline := time.Now().Add(d)
	for {
		m, err := readWS(ws, time.Until(deadline))
		if err != nil {
			t.Fatalf("no %s within %s: %v", typ, d, err)
		}
		if m.Type == typ {
			return m
		}
	}
}

func rosterRow(t *testing.T, m wsMsg) attendance.RosterRow {
	t.Helper()
	var r attendance.RosterRow
	if err := json.Unmarshal(m.Data, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// TestLiveRoster: the laptop and the phone (two connections of the owner)
// get the roster, then every check-in and manual mark within 1 s, as does
// the projector; a manual mark is audited once; after the close the roster
// reads closed.
func TestLiveRoster(t *testing.T) {
	f := newFixture(t)
	w := f.world
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	class, td1, _ := f.class(t, 0, 0)
	td2 := decode[struct{ Group struct{ ID uuid.UUID } }](t,
		f.do("POST", "/app/classes/"+class.String()+"/groups", `{"kind":"td","name":"TD2"}`, w.ProfA)).Group.ID
	x := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	amina, aminaID := f.namedStudent(t, class, td1, "active", "Amina Benali")
	_, omarID := f.namedStudent(t, class, td1, "active", "Omar Idrissi")
	_, otherID := f.namedStudent(t, class, td2, "active", "Sara Other")
	f.namedStudent(t, class, td1, "pending", "Pending One")

	laptop := f.socket(t, srv, w.ProfA)
	phone := f.socket(t, srv, w.ProfA)
	proj := f.socket(t, srv, w.ProfA)
	if m := ask(t, proj, x.ID); m.OK == nil || !*m.OK {
		t.Fatalf("projector: %s", m.raw)
	}
	for _, ws := range []*websocket.Conn{laptop, phone} {
		m := askRoster(t, ws, x.ID)
		var r attendance.Roster
		if err := json.Unmarshal(m.Data, &r); err != nil || m.OK == nil || !*m.OK {
			t.Fatalf("roster: %s", m.raw)
		}
		if r.Status != "open" || r.GroupName != "TD1" || len(r.Members) != 2 || r.Members[0].Name != "Amina Benali" ||
			r.Members[0].Status != nil || r.Members[1].MemberID != omarID {
			t.Fatalf("roster state: %+v", r)
		}
	}

	// A check-in reaches the projector, the laptop and the phone within 1 s.
	start := time.Now()
	if rec := f.checkIn(amina, x.ID, "code", f.code(t, class, x.ID).Code.Code); rec.Code != http.StatusOK {
		t.Fatalf("check-in: %d %s", rec.Code, rec.Body)
	}
	nextWithin(t, proj, attendance.ProjectorCheckedIn, time.Second)
	for _, ws := range []*websocket.Conn{laptop, phone} {
		r := rosterRow(t, nextWithin(t, ws, attendance.RosterUpdate, time.Second))
		if r.MemberID != aminaID || r.SessionID != x.ID || *r.Status != "present" || *r.Source != "code" || r.CheckedInAt == nil {
			t.Errorf("roster push: %+v", r)
		}
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("sync took %s", d)
	}

	// The phone marks Omar present: audited once, on every screen.
	mark := func(member uuid.UUID, c *http.Cookie) *httptest.ResponseRecorder {
		return f.do("POST", sessionsPath(class)+"/"+x.ID.String()+"/mark", fmt.Sprintf(`{"member_id":%q}`, member), c)
	}
	rec := mark(omarID, w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("mark: %d %s", rec.Code, rec.Body)
	}
	if got := decode[struct{ Record attendance.RosterRow }](t, rec).Record; *got.Status != "present" || *got.Source != "manual" {
		t.Errorf("mark answer: %+v", got)
	}
	// The projector counts it, without the name (names are shown in this class).
	if tick := nextWithin(t, proj, attendance.ProjectorCheckedIn, time.Second); strings.Contains(tick.raw, `"name"`) {
		t.Errorf("a manual mark announced a name: %s", tick.raw)
	}
	for _, ws := range []*websocket.Conn{laptop, phone} {
		if r := rosterRow(t, nextWithin(t, ws, attendance.RosterUpdate, time.Second)); r.MemberID != omarID || *r.Source != "manual" {
			t.Errorf("mark push: %+v", r)
		}
	}
	if n := f.audits(t, "attendance.marked_present"); n != 1 {
		t.Errorf("audits: %d", n)
	}
	// Again (and Amina, who checked in): the record as it is, no audit, no push.
	if rec := mark(omarID, w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("repeat: %d", rec.Code)
	}
	if got := decode[struct{ Record attendance.RosterRow }](t, mark(aminaID, w.ProfA)).Record; *got.Source != "code" {
		t.Errorf("mark over a check-in: %+v", got)
	}
	if n := f.audits(t, "attendance.marked_present"); n != 1 {
		t.Errorf("audits after repeats: %d", n)
	}

	// Refusals: another group's student, no member, an impersonation, another org.
	if rec := mark(otherID, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_member" {
		t.Errorf("other group: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", sessionsPath(class)+"/"+x.ID.String()+"/mark", `{}`, w.ProfA); rec.Code != http.StatusBadRequest {
		t.Errorf("no member: %d", rec.Code)
	}
	if rec := mark(omarID, w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation: %d %s", rec.Code, rec.Body)
	}
	if rec := mark(omarID, w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another org: %d", rec.Code)
	}

	// The close reaches both screens (the stored event); a mark then refuses.
	if rec := f.do("POST", sessionsPath(class)+"/"+x.ID.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("close: %d", rec.Code)
	}
	if rec := mark(omarID, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "session_closed" {
		t.Errorf("after close: %d %s", rec.Code, rec.Body)
	}
	// The screens ask again on the close's stored event (attendance.session,
	// class topic; delivery is realtime's): the roster is closed, the
	// records kept, and the repeats above pushed nothing.
	m := askRoster(t, phone, x.ID)
	var r attendance.Roster
	_ = json.Unmarshal(m.Data, &r)
	if r.Status != "closed" || len(r.Members) != 2 || *r.Members[0].Status != "present" {
		t.Errorf("closed roster: %s", m.raw)
	}
	for {
		m, err := readWS(laptop, 300*time.Millisecond)
		if err != nil {
			break
		}
		if m.Type == attendance.RosterUpdate {
			t.Errorf("a repeat was pushed: %s", m.raw)
		}
	}
}

// TestRosterAccess: a student, another professor of the org and another
// org's are refused and not attached; an impersonation reads; leaving
// detaches.
func TestRosterAccess(t *testing.T) {
	f := newFixture(t)
	w := f.world
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	class, td1, _ := f.class(t, 0, 0)
	x := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	st, _ := f.student(t, class, td1, "active")

	if m := askRoster(t, f.socket(t, srv, st), x.ID); m.OK != nil && *m.OK {
		t.Errorf("student: %s", m.raw)
	}
	q := dbq.New(f.owner)
	ctx := context.Background()
	prof2, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleProfessor, Email: "roster-prof2@test", DisplayName: "Prof Two"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.AddOrgMembership(ctx, dbq.AddOrgMembershipParams{OrgID: w.A.Org.ID, ProfessorID: prof2.ID}); err != nil {
		t.Fatal(err)
	}
	sess, _, err := f.authn.StartSession(ctx, prof2, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	p2 := f.socket(t, srv, &http.Cookie{Name: auth.CookieName, Value: sess.Token})
	other := f.socket(t, srv, w.ProfB)
	for name, ws := range map[string]*websocket.Conn{"same-org professor": p2, "other org": other} {
		if m := askRoster(t, ws, x.ID); m.OK == nil || *m.OK || m.Error.Code != "not_found" {
			t.Errorf("%s: %s", name, m.raw)
		}
	}
	imp := f.socket(t, srv, w.ImpersonatingA)
	if m := askRoster(t, imp, x.ID); m.OK == nil || !*m.OK {
		t.Errorf("impersonation: %s", m.raw)
	}
	owner := f.socket(t, srv, w.ProfA)
	askRoster(t, owner, x.ID)
	id := uuid.NewString()
	b, _ := json.Marshal(map[string]any{"id": id, "type": attendance.RosterLeave, "data": map[string]any{}})
	if err := owner.Write(ctx, websocket.MessageText, b); err != nil {
		t.Fatal(err)
	}
	nextWithin(t, owner, "ack", time.Second)

	f.checkIn(st, x.ID, "code", f.code(t, class, x.ID).Code.Code)
	if m := nextWithin(t, imp, attendance.RosterUpdate, time.Second); m.Type != attendance.RosterUpdate {
		t.Fatal(m.raw)
	}
	for name, ws := range map[string]*websocket.Conn{"same-org professor": p2, "other org": other, "after leave": owner} {
		for {
			m, err := readWS(ws, 300*time.Millisecond)
			if err != nil {
				break
			}
			if m.Type == attendance.RosterUpdate {
				t.Errorf("%s got %s", name, m.raw)
			}
		}
	}
}
