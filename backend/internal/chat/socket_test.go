package chat_test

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
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/chat"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

type wsMsg struct {
	realtime.Envelope
	raw string
}

// client is a socket whose messages a goroutine reads into a channel, so
// waiting for silence does not close it (a cancelled Read would).
type client struct {
	ws  *websocket.Conn
	in  chan wsMsg
	err chan error
}

func newClient(ws *websocket.Conn) *client {
	c := &client{ws: ws, in: make(chan wsMsg, 256), err: make(chan error, 1)}
	go func() {
		for {
			_, b, err := ws.Read(context.Background())
			if err != nil {
				c.err <- err
				return
			}
			m := wsMsg{raw: string(b)}
			_ = json.Unmarshal(b, &m.Envelope)
			c.in <- m
		}
	}()
	return c
}

func (c *client) read(wait time.Duration) (wsMsg, bool) {
	select {
	case m := <-c.in:
		return m, true
	case <-time.After(wait):
		return wsMsg{}, false
	}
}

// next reads until a message of type typ.
func next(t *testing.T, c *client, typ string) wsMsg {
	t.Helper()
	for {
		m, ok := c.read(5 * time.Second)
		if !ok {
			t.Fatalf("no %s", typ)
		}
		if m.Type == typ {
			return m
		}
	}
}

// quiet fails when c gets a message of type typ within a short wait.
func quiet(t *testing.T, c *client, typ string) {
	t.Helper()
	for {
		m, ok := c.read(400 * time.Millisecond)
		if !ok {
			return
		}
		if m.Type == typ {
			t.Errorf("unexpected %s: %s", typ, m.raw)
		}
	}
}

// send sends chat.send and returns its ack, skipping other messages.
func send(t *testing.T, c *client, channel uuid.UUID, clientID, body string) wsMsg {
	t.Helper()
	id := uuid.NewString()
	b, _ := json.Marshal(map[string]any{"id": id, "type": chat.SendMessage, "data": map[string]any{"channel_id": channel, "client_id": clientID, "body": body}})
	if err := c.ws.Write(context.Background(), websocket.MessageText, b); err != nil {
		t.Fatal(err)
	}
	for {
		m, ok := c.read(5 * time.Second)
		if !ok {
			t.Fatal("no ack")
		}
		if m.Type == "ack" && m.ID == id {
			return m
		}
	}
}

func ackMessage(t *testing.T, m wsMsg) chat.Message {
	t.Helper()
	if m.OK == nil || !*m.OK {
		t.Fatalf("ack: %s", m.raw)
	}
	var v struct{ Message chat.Message }
	if err := json.Unmarshal(m.Data, &v); err != nil {
		t.Fatal(err)
	}
	return v.Message
}

func ackCode(m wsMsg) string {
	if m.Error == nil {
		return ""
	}
	return m.Error.Code
}

// TestChatSocket (M8-T01a acceptance): a message sent over the socket
// reaches every active member's socket (chat.message on the class topic)
// and nobody else's; a resend stores one message; a removed member stops
// receiving at once and gets 404; the send limit counts REST and socket
// together.
func TestChatSocket(t *testing.T) {
	f := newFixture(t)
	w := f.w
	dial, do := f.sockets(t)

	c := f.cohort(t)
	topic := classes.ClassTopic(c.class)
	amal, badr, prof, stranger := dial(c.amalC), dial(c.badrC), dial(w.ProfA), dial(c.strangerC)

	m := ackMessage(t, send(t, amal, c.channel, "s-1", "Salut"))
	if m.Body != "Salut" || !m.Mine || m.ChannelID != c.channel {
		t.Errorf("ack: %+v", m)
	}
	for who, cl := range map[string]*client{"badr": badr, "prof": prof, "amal": amal} {
		e := next(t, cl, chat.EventMessage)
		var p map[string]uuid.UUID
		if err := json.Unmarshal(e.Data, &p); err != nil || e.Topic != topic || len(p) != 2 || p["channel"] != c.channel || p["id"] != m.ID {
			t.Errorf("%s got %s", who, e.raw)
		}
	}
	quiet(t, stranger, chat.EventMessage)

	// The resend (socket, then REST): the same message, no second event.
	if again := ackMessage(t, send(t, amal, c.channel, "s-1", "Salut")); again.ID != m.ID {
		t.Errorf("resend: %s, %s", again.ID, m.ID)
	}
	if code := do("POST", msgsPath(c.channel), `{"client_id":"s-1","body":"Salut"}`, c.amalC); code != http.StatusOK {
		t.Errorf("REST resend: %d", code)
	}
	if n := f.events(t, c.class, chat.EventMessage); n != 1 {
		t.Errorf("events: %d", n)
	}
	quiet(t, badr, chat.EventMessage)

	// A professor's socket sends too; a refused send is acked with its code.
	ackMessage(t, send(t, prof, c.channel, "p-1", "Bonjour"))
	if a := send(t, amal, c.channel, "s-bad", "  "); ackCode(a) != "invalid_body" {
		t.Errorf("empty body: %s", a.raw)
	}
	if a := send(t, stranger, c.channel, "x-1", "intrus"); ackCode(a) != "not_found" {
		t.Errorf("stranger: %s", a.raw)
	}
	next(t, badr, chat.EventMessage)

	// Removed: the class topic goes at once, and the channel 404s.
	if code := do("POST", "/app/classes/"+c.class.String()+"/members/"+memberOf(t, f, c.class, c.badr).String()+"/remove", "", w.ProfA); code != http.StatusNoContent {
		t.Fatalf("remove: %d", code)
	}
	next(t, badr, classes.MembershipChanged)
	if s := next(t, badr, "subscribed"); strings.Contains(string(s.Data), topic) {
		t.Fatalf("still subscribed: %s", s.raw)
	}
	ackMessage(t, send(t, amal, c.channel, "s-2", "Encore"))
	next(t, prof, chat.EventMessage)
	quiet(t, badr, chat.EventMessage)
	if code := do("GET", msgsPath(c.channel), "", c.badrC); code != http.StatusNotFound {
		t.Errorf("removed reads: %d", code)
	}
	if a := send(t, badr, c.channel, "b-1", "x"); ackCode(a) != "not_found" {
		t.Errorf("removed sends: %s", a.raw)
	}

	// The limit counts both paths: amal has 2 sends (s-1, s-2) and the
	// refused empty body did not count (checked before the limit);
	// 9 by REST and 9 by socket make 20, the 21st is refused.
	for i := range 9 {
		if code := do("POST", msgsPath(c.channel), fmt.Sprintf(`{"client_id":"r-%d","body":"x"}`, i), c.amalC); code != http.StatusCreated {
			t.Fatalf("REST %d: %d", i, code)
		}
		ackMessage(t, send(t, amal, c.channel, fmt.Sprintf("w-%d", i), "x"))
	}
	a := send(t, amal, c.channel, "w-21", "x")
	if ackCode(a) != "rate_limited" || a.Error.Message == "" || a.Error.Message == "0" {
		t.Errorf("21st: %s", a.raw)
	}
	if code := do("POST", msgsPath(c.channel), `{"client_id":"r-21","body":"x"}`, c.amalC); code != http.StatusTooManyRequests {
		t.Errorf("21st by REST: %d", code)
	}

	// Impersonation: the socket refuses the write.
	w.EnsureImpersonation(t)
	imp := dial(w.ImpersonatingA)
	if a := send(t, imp, c.channel, "i-1", "x"); ackCode(a) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation: %s", a.raw)
	}

	// The switch and the read-only class answer over the socket as on REST.
	f.turn(t, c.class, false)
	if a := send(t, prof, c.channel, "p-off", "x"); ackCode(a) != "chat_disabled" {
		t.Errorf("off: %s", a.raw)
	}
	if a := send(t, amal, c.channel, "s-off", "x"); ackCode(a) != "chat_disabled" && ackCode(a) != "rate_limited" {
		t.Errorf("student off: %s", a.raw)
	}
	f.turn(t, c.class, true)
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, c.class)
	if a := send(t, prof, c.channel, "p-ro", "x"); ackCode(a) != "class_read_only" {
		t.Errorf("read-only: %s", a.raw)
	}
}

func memberOf(t *testing.T, f fixture, class, account uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT id FROM class_members WHERE class_id = $1 AND account_id = $2`, class, account).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// sockets serves the chat routes and the hub on a test server: dial opens
// an account's socket (subscribed), do sends a REST request (its status).
func (f fixture) sockets(t *testing.T) (dial func(*http.Cookie) *client, do func(method, path, body string, c *http.Cookie) int) {
	t.Helper()
	hub := realtime.New(f.api, f.authn, classes.Topics(f.api), realtime.Options{})
	f.svc.Socket(hub)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, f.authn)
	f.svc.Routes(reg)
	classes.New(f.api).Routes(reg)
	reg.Handle("GET /app/ws", authz.Self, hub.Serve)
	srv := httptest.NewServer(mux)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		hub.Listen(ctx, func(ctx context.Context) (*pgx.Conn, error) {
			return pgx.ConnectConfig(ctx, f.api.Config().ConnConfig.Copy())
		})
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
		sctx, scancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer scancel()
		hub.Shutdown(sctx)
		srv.Close()
	})
	do = func(method, path, body string, c *http.Cookie) int {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		r.AddCookie(c)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, r)
		return rec.Code
	}
	dial = func(c *http.Cookie) *client {
		t.Helper()
		dctx, dcancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer dcancel()
		ws, _, err := websocket.Dial(dctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/app/ws?v=1",
			&websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {c.String()}}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ws.CloseNow() })
		cl := newClient(ws)
		next(t, cl, "subscribed")
		return cl
	}
	return dial, do
}
