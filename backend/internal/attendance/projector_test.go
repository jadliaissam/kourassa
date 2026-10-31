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
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

type wsMsg struct {
	realtime.Envelope
	raw string
}

// socket connects c to the fixture's hub and skips the first subscribed.
func (f fixture) socket(t *testing.T, srv *httptest.Server, c *http.Cookie) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/app/ws?v=1",
		&websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {c.String()}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ws.CloseNow() })
	if m, err := readWS(ws, 5*time.Second); err != nil || m.Type != "subscribed" {
		t.Fatalf("first message %+v %v", m, err)
	}
	return ws
}

func readWS(ws *websocket.Conn, wait time.Duration) (wsMsg, error) {
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	_, b, err := ws.Read(ctx)
	if err != nil {
		return wsMsg{}, err
	}
	m := wsMsg{raw: string(b)}
	err = json.Unmarshal(b, &m.Envelope)
	return m, err
}

// ask sends a projector request and returns its ack, skipping other messages.
func ask(t *testing.T, ws *websocket.Conn, session uuid.UUID) wsMsg {
	t.Helper()
	id := uuid.NewString()
	b, _ := json.Marshal(map[string]any{"id": id, "type": attendance.ProjectorMessage, "data": map[string]any{"session_id": session}})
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

// next returns the next message of type typ, skipping others.
func next(t *testing.T, ws *websocket.Conn, typ string) wsMsg {
	t.Helper()
	for {
		m, err := readWS(ws, 5*time.Second)
		if err != nil {
			t.Fatalf("waiting for %s: %v", typ, err)
		}
		if m.Type == typ {
			return m
		}
	}
}

func TestProjectorStream(t *testing.T) {
	f := newFixture(t)
	w := f.world
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	class, td1, _ := f.class(t, 0, 0)
	x := f.start(t, class, fmt.Sprintf(`{"group_id":%q,"late_after_minutes":5}`, td1))
	st, _ := f.namedStudent(t, class, td1, "active", "Amina  Benali")

	proj := f.socket(t, srv, w.ProfA)
	stuWS := f.socket(t, srv, st)
	m := ask(t, proj, x.ID)
	if m.OK == nil || !*m.OK {
		t.Fatalf("projector: %s", m.raw)
	}
	var p attendance.Projector
	if err := json.Unmarshal(m.Data, &p); err != nil {
		t.Fatal(err)
	}
	if p.Code == nil || p.URL != "https://kourassa.test/c/"+x.ID.String()+"#t="+p.Code.Token || p.Status != "open" || !p.ShowNames ||
		p.GroupName != "TD1" || p.ClassTitle != "L3" || p.Present != 0 || len(p.Ticker) != 0 || p.LateAfterMinutes != 5 {
		t.Fatalf("projector state: %+v", p)
	}
	token, code := p.Code.Token, p.Code.Code

	// A check-in reaches the projector with the name shortened.
	if rec := f.checkIn(st, x.ID, "token", token); rec.Code != http.StatusOK {
		t.Fatalf("check-in: %d %s", rec.Code, rec.Body)
	}
	push := next(t, proj, attendance.ProjectorCheckedIn)
	var got struct {
		SessionID uuid.UUID       `json:"session_id"`
		Tick      attendance.Tick `json:"tick"`
	}
	if err := json.Unmarshal(push.Data, &got); err != nil || push.Topic != attendance.ProjectorTopic(x.ID) || push.Seq != 0 ||
		got.SessionID != x.ID || got.Tick.Name != "Amina B." || got.Tick.Status != "present" {
		t.Errorf("push %s %v", push.raw, err)
	}
	// A repeat pushes nothing; the next request has the count and the ticker.
	f.checkIn(st, x.ID, "token", token)
	m = ask(t, proj, x.ID)
	_ = json.Unmarshal(m.Data, &p)
	if p.Present != 1 || len(p.Ticker) != 1 || p.Ticker[0].Name != "Amina B." {
		t.Errorf("after the check-in: %+v", p)
	}

	// Names hidden: the push and the ticker carry none.
	if _, err := f.owner.Exec(context.Background(), `UPDATE classes SET projector_show_names = false WHERE id = $1`, class); err != nil {
		t.Fatal(err)
	}
	other, _ := f.student(t, class, td1, "active")
	if rec := f.checkIn(other, x.ID, "code", code); rec.Code != http.StatusOK {
		t.Fatalf("check-in: %d %s", rec.Code, rec.Body)
	}
	push = next(t, proj, attendance.ProjectorCheckedIn)
	if strings.Contains(push.raw, `"name"`) {
		t.Errorf("hidden names pushed: %s", push.raw)
	}
	m = ask(t, proj, x.ID)
	_ = json.Unmarshal(m.Data, &p)
	if p.ShowNames || p.Present != 2 || strings.Contains(m.raw, "Amina") {
		t.Errorf("hidden names: %s", m.raw)
	}

	// The student's connection: a projector request is refused, and nothing
	// it received carries a token or code; neither does any stored event.
	m = ask(t, stuWS, x.ID)
	if m.OK == nil || *m.OK || m.Error == nil || m.Error.Code != "forbidden" {
		t.Errorf("student projector: %s", m.raw)
	}
	for {
		s, err := readWS(stuWS, 300*time.Millisecond)
		if err != nil {
			break
		}
		if strings.Contains(s.raw, token) || strings.Contains(s.raw, code) || s.Topic == attendance.ProjectorTopic(x.ID) {
			t.Errorf("student connection got %s", s.raw)
		}
	}
	var leaks int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM events WHERE payload::text LIKE '%' || $1 || '%' OR payload::text LIKE '%' || $2 || '%'`,
		token, code).Scan(&leaks); err != nil || leaks != 0 {
		t.Errorf("%d stored events carry the token or code (%v)", leaks, err)
	}

	// Another org's professor gets not found; a closed session has no code.
	b := f.socket(t, srv, w.ProfB)
	if m := ask(t, b, x.ID); m.OK == nil || *m.OK || m.Error.Code != "not_found" {
		t.Errorf("other professor: %s", m.raw)
	}
	if rec := f.do("POST", sessionsPath(class)+"/"+x.ID.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	m = ask(t, proj, x.ID)
	if strings.Contains(m.raw, `"code"`) || !strings.Contains(m.raw, `"status":"closed"`) {
		t.Errorf("closed projector: %s", m.raw)
	}
}

func TestTickerName(t *testing.T) {
	for in, want := range map[string]string{"Amina Benali": "Amina B.", "  Youssef  El Idrissi ": "Youssef I.", "Salma": "Salma", "": "", "Ali Ébrahim": "Ali É.", "سارة العلوي": "سارة ا."} {
		if got := attendance.TickerName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
