package attendance_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/attendance"
)

// sendCheckIn sends attendance.check_in and returns its ack, skipping other
// messages.
func sendCheckIn(t *testing.T, ws *websocket.Conn, data map[string]any) wsMsg {
	t.Helper()
	id := uuid.NewString()
	b, _ := json.Marshal(map[string]any{"id": id, "type": attendance.CheckInMessage, "data": data})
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

func ackCode(m wsMsg) string {
	if m.Error == nil {
		return ""
	}
	return m.Error.Code
}

// TestSocketCheckIn: the check-in over the socket (M1-T13) answers as the
// REST route, records the upgrade request's notes, reaches the projector,
// and its throttle answers too_many_attempts (not the socket's own
// rate_limited, which the client resends).
func TestSocketCheckIn(t *testing.T) {
	f := newFixture(t)
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	class, td1, _ := f.class(t, 0, 0)
	td2 := decode[struct{ Group struct{ ID uuid.UUID } }](t,
		f.do("POST", "/app/classes/"+class.String()+"/groups", `{"kind":"td","name":"TD2"}`, f.world.ProfA)).Group.ID
	x := f.start(t, class, `{"group_id":"`+td1.String()+`"}`)
	st, member := f.namedStudent(t, class, td1, "active", "Amina Benali")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/app/ws?v=1",
		&websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {st.String()}, "User-Agent": {"Phone/2.0"}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ws.CloseNow() })
	if m := next(t, ws, "subscribed"); m.Type != "subscribed" {
		t.Fatal(m.raw)
	}
	proj := f.socket(t, srv, f.world.ProfA)
	if m := ask(t, proj, x.ID); m.OK == nil || !*m.OK {
		t.Fatalf("projector: %s", m.raw)
	}

	// No credential, or two.
	if m := sendCheckIn(t, ws, map[string]any{"session_id": x.ID}); ackCode(m) != "invalid_check_in" {
		t.Errorf("no credential: %s", m.raw)
	}
	c := f.code(t, class, x.ID).Code
	if m := sendCheckIn(t, ws, map[string]any{"session_id": x.ID, "code": c.Code, "token": c.Token}); ackCode(m) != "invalid_check_in" {
		t.Errorf("two credentials: %s", m.raw)
	}

	m := sendCheckIn(t, ws, map[string]any{"session_id": x.ID, "code": strings.ToLower(c.Code)})
	if m.OK == nil || !*m.OK {
		t.Fatalf("check-in: %s", m.raw)
	}
	var got checkInResp
	if err := json.Unmarshal(m.Data, &got); err != nil {
		t.Fatal(err)
	}
	if got.CheckIn.Status != "present" || got.CheckIn.Source != "code" || got.CheckIn.GroupName != "TD1" || got.CheckIn.ClassTitle != "L3" {
		t.Errorf("check-in: %+v", got.CheckIn)
	}
	// The REST repeat answers the same record.
	rec := f.checkIn(st, x.ID, "token", c.Token)
	if r := decode[checkInResp](t, rec).CheckIn; rec.Code != http.StatusOK || !r.CheckedInAt.Equal(*got.CheckIn.CheckedInAt) || r.Source != "code" {
		t.Errorf("REST repeat: %d %s", rec.Code, rec.Body)
	}
	var ua string
	var ip *string
	if err := f.owner.QueryRow(context.Background(), `SELECT host(check_in_ip), check_in_user_agent FROM attendance_records WHERE member_id = $1`, member).
		Scan(&ip, &ua); err != nil || ip == nil || ua != "Phone/2.0" {
		t.Errorf("advisory notes: %v %q %v", ip, ua, err)
	}
	push := next(t, proj, attendance.ProjectorCheckedIn)
	if !strings.Contains(push.raw, `"name":"Amina B."`) {
		t.Errorf("projector push: %s", push.raw)
	}

	// The roster gate and the throttle answer as REST does.
	other, _ := f.student(t, class, td2, "active")
	ows := f.socket(t, srv, other)
	if m := sendCheckIn(t, ows, map[string]any{"session_id": x.ID, "code": c.Code}); ackCode(m) != "not_in_group" {
		t.Errorf("other group: %s", m.raw)
	}
	for i := range 5 {
		if m := sendCheckIn(t, ows, map[string]any{"session_id": x.ID, "code": "ZZZZZZ"}); ackCode(m) != "wrong_code" {
			t.Fatalf("wrong code %d: %s", i, m.raw)
		}
	}
	m = sendCheckIn(t, ows, map[string]any{"session_id": x.ID, "code": c.Code})
	if ackCode(m) != "too_many_attempts" || m.Error.Message == "" || m.Error.Message == "0" {
		t.Errorf("throttled: %s", m.raw)
	}

	// A professor's socket is refused the student's message.
	if m := sendCheckIn(t, proj, map[string]any{"session_id": x.ID, "code": c.Code}); m.OK != nil && *m.OK {
		t.Errorf("professor check-in: %s", m.raw)
	}
}

// TestMyOpenSessions: the student's class page lists the open sessions of
// their groups (or the whole class) with their own record; nothing for
// another group, a pending member, a planned, closed or due session.
func TestMyOpenSessions(t *testing.T) {
	f := newFixture(t)
	class, td1, _ := f.class(t, 0, 0)
	td2 := decode[struct{ Group struct{ ID uuid.UUID } }](t,
		f.do("POST", "/app/classes/"+class.String()+"/groups", `{"kind":"td","name":"TD2"}`, f.world.ProfA)).Group.ID
	st, _ := f.student(t, class, td1, "active")
	pending, _ := f.student(t, class, td1, "pending")
	path := "/app/me/classes/" + class.String() + "/attendance"
	type resp struct {
		Sessions []attendance.MySession `json:"sessions"`
	}
	list := func(c *http.Cookie) []attendance.MySession {
		t.Helper()
		rec := f.do("GET", path, "", c)
		if rec.Code != http.StatusOK {
			t.Fatalf("list: %d %s", rec.Code, rec.Body)
		}
		return decode[resp](t, rec).Sessions
	}
	if got := list(st); len(got) != 0 {
		t.Fatalf("before any session: %+v", got)
	}
	mine := f.start(t, class, `{"group_id":"`+td1.String()+`","late_after_minutes":7}`)
	f.start(t, class, `{"group_id":"`+td2.String()+`"}`)
	whole := f.start(t, class, `{}`)
	f.start(t, class, `{"group_id":"`+td1.String()+`","planned_for":"`+f.clock.now().Add(48*time.Hour).In(time.UTC).Format("2006-01-02T15:04")+`"}`)

	got := list(st)
	if len(got) != 2 || got[0].ID != mine.ID || got[1].ID != whole.ID || got[0].GroupName != "TD1" || got[0].GroupKind != "td" ||
		got[0].LateAfterMinutes != 7 || got[1].GroupName != "" || got[0].CheckIn != nil {
		t.Fatalf("open sessions: %+v", got)
	}
	if strings.Contains(f.do("GET", path, "", st).Body.String(), "secret") {
		t.Error("the secret is in the answer")
	}
	if rec := f.checkIn(st, mine.ID, "code", f.code(t, class, mine.ID).Code.Code); rec.Code != http.StatusOK {
		t.Fatalf("check-in: %d %s", rec.Code, rec.Body)
	}
	if got := list(st); got[0].CheckIn == nil || got[0].CheckIn.Status != "present" || got[0].CheckIn.Source != "code" || got[1].CheckIn != nil {
		t.Errorf("after check-in: %+v", got)
	}
	if got := list(pending); len(got) != 0 {
		t.Errorf("pending member: %+v", got)
	}
	// Another class's id, or one that is not a uuid.
	if got := list(f.world.StudentAC); len(got) != 0 {
		t.Errorf("a student of the org outside the class: %+v", got)
	}
	if rec := f.do("GET", "/app/me/classes/nope/attendance", "", st); rec.Code != http.StatusNotFound {
		t.Errorf("bad id: %d", rec.Code)
	}
	if rec := f.do("GET", path, "", f.world.ProfA); rec.Code != http.StatusForbidden {
		t.Errorf("professor: %d", rec.Code)
	}
	// Closed, then due: gone.
	if rec := f.do("POST", sessionsPath(class)+"/"+whole.ID.String()+"/close", "", f.world.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("close: %d", rec.Code)
	}
	if got := list(st); len(got) != 1 {
		t.Errorf("after close: %+v", got)
	}
	f.clock.set(mine.EndsAt.Add(time.Second))
	if got := list(st); len(got) != 0 {
		t.Errorf("due session: %+v", got)
	}
}
