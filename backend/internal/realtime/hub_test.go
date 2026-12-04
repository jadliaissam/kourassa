package realtime_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

type fixture struct {
	srv   *httptest.Server
	hub   *realtime.Hub
	owner *pgxpool.Pool
	api   *pgxpool.Pool
	world *authztest.World
}

// newFixture serves the hub at /app/ws; register adds message handlers.
func newFixture(t *testing.T, topics realtime.Topics, opts realtime.Options, register func(*realtime.Hub)) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	cfg := config.Default()
	cfg.CookieSecure = false
	authn := auth.New(cfg, api)
	hub := realtime.New(api, authn, topics, opts)
	if register != nil {
		register(hub)
	}
	mux := http.NewServeMux()
	authz.NewRegistry(mux, authn).Handle("GET /app/ws", authz.Self, hub.Serve)
	// The production server's deadlines, shortened: the hub must clear them.
	srv := httptest.NewUnstartedServer(mux)
	srv.Config.ReadTimeout, srv.Config.WriteTimeout = 300*time.Millisecond, 300*time.Millisecond
	srv.Start()
	t.Cleanup(func() { shutdown(hub); srv.Close() })
	return fixture{srv: srv, hub: hub, owner: owner, api: api, world: authztest.NewWorld(t, authn, owner)}
}

func shutdown(h *realtime.Hub) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	h.Shutdown(ctx)
}

func (f fixture) dial(t *testing.T, c *http.Cookie, header http.Header) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	if header == nil {
		header = http.Header{}
	}
	if c != nil {
		header.Set("Cookie", c.String())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(f.srv.URL, "http")+"/app/ws?v=1", &websocket.DialOptions{HTTPHeader: header})
	if ws != nil {
		ws.SetReadLimit(4 << 20)
		t.Cleanup(func() { _ = ws.CloseNow() })
	}
	return ws, resp, err
}

func (f fixture) connect(t *testing.T, c *http.Cookie) *websocket.Conn {
	t.Helper()
	ws, _, err := f.dial(t, c, nil)
	if err != nil {
		t.Fatal(err)
	}
	if e := read(t, ws); e.Type != "subscribed" {
		t.Fatalf("first message %+v, want subscribed", e)
	}
	return ws
}

type env struct {
	realtime.Envelope
}

func read(t *testing.T, ws *websocket.Conn) env {
	t.Helper()
	e, err := tryRead(ws, 5*time.Second)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return e
}

func tryRead(ws *websocket.Conn, wait time.Duration) (env, error) {
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	_, b, err := ws.Read(ctx)
	if err != nil {
		return env{}, err
	}
	var e env
	err = json.Unmarshal(b, &e)
	return e, err
}

func send(t *testing.T, ws *websocket.Conn, id, typ string, data any) {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"id": id, "type": typ, "data": data})
	if err := ws.Write(context.Background(), websocket.MessageText, b); err != nil {
		t.Fatal(err)
	}
}

// ack sends a message and returns its ack.
func ack(t *testing.T, ws *websocket.Conn, id, typ string, data any) env {
	t.Helper()
	send(t, ws, id, typ, data)
	e := read(t, ws)
	if e.Type != "ack" || e.ID != id || e.OK == nil {
		t.Fatalf("got %+v, want the ack of %s", e, id)
	}
	return e
}

func code(e env) string {
	if e.Error == nil {
		return ""
	}
	return e.Error.Code
}

// closedWith waits for the server to close ws and returns the close code.
func closedWith(t *testing.T, ws *websocket.Conn) websocket.StatusCode {
	t.Helper()
	for {
		_, err := tryRead(ws, 5*time.Second)
		if err == nil {
			continue
		}
		var ce websocket.CloseError
		if !errors.As(err, &ce) {
			t.Fatalf("connection ended without a close frame: %v", err)
		}
		return ce.Code
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for range 200 {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met in 2 s")
}

func (f fixture) endSessions(t *testing.T, id uuid.UUID) {
	t.Helper()
	if _, err := f.owner.Exec(context.Background(), `DELETE FROM sessions WHERE account_id = $1`, id); err != nil {
		t.Fatal(err)
	}
}

func TestUpgrade(t *testing.T) {
	f := newFixture(t, nil, realtime.Options{}, nil)
	if _, resp, err := f.dial(t, nil, nil); err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("without a session: %v %v", resp, err)
	}
	if _, resp, err := f.dial(t, f.world.ProfA, http.Header{"Origin": {"https://evil.example"}}); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Errorf("cross-site origin: %v %v", resp, err)
	}
	ctx := context.Background()
	_, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(f.srv.URL, "http")+"/app/ws?v=2", &websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {f.world.ProfA.String()}}})
	if err == nil || resp == nil || resp.StatusCode != http.StatusBadRequest {
		t.Errorf("v=2: %v %v", resp, err)
	}

	ws, _, err := f.dial(t, f.world.ProfA, http.Header{"Origin": {f.srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	e := read(t, ws)
	var d struct{ Topics []string }
	_ = json.Unmarshal(e.Data, &d)
	if e.Type != "subscribed" || e.V != 1 || len(d.Topics) != 1 || d.Topics[0] != realtime.UserTopic(f.world.A.Professor.ID) {
		t.Errorf("hello: %+v %s", e, e.Data)
	}
	waitFor(t, func() bool { return f.hub.Connections() == 1 })
	_ = ws.Close(websocket.StatusNormalClosure, "")
	waitFor(t, func() bool { return f.hub.Connections() == 0 })

	// The session cookie under its plain-http (and pre-M8-T09) name.
	f.connect(t, &http.Cookie{Name: auth.PlainCookieName, Value: f.world.ProfA.Value})
}

// Topic authorization: topics are the server's choice, a client cannot ask
// for one, and a publish reaches only the subscribers of its topic.
func TestTopicAuthorization(t *testing.T) {
	f := newFixture(t, nil, realtime.Options{}, nil)
	a := f.connect(t, f.world.ProfA)
	b := f.connect(t, f.world.ProfB)

	if e := ack(t, a, "m1", "subscribe", map[string]string{"topic": realtime.UserTopic(f.world.B.Professor.ID)}); *e.OK || code(e) != "unknown_type" {
		t.Errorf("client subscribe: %+v", e)
	}
	if n := f.hub.Publish(realtime.UserTopic(f.world.B.Professor.ID), "test.ping", map[string]int{"n": 1}); n != 1 {
		t.Errorf("published to %d connections, want 1", n)
	}
	if e := read(t, b); e.Type != "test.ping" || e.Topic != realtime.UserTopic(f.world.B.Professor.ID) {
		t.Errorf("B got %+v", e)
	}
	if e, err := tryRead(a, 200*time.Millisecond); err == nil {
		t.Errorf("A received B's message: %+v", e)
	}
	if n := f.hub.Publish("class:"+uuid.NewString(), "test.ping", nil); n != 0 {
		t.Errorf("a topic nobody holds reached %d", n)
	}
}

// The impersonation suite on a live socket: every registered write type is
// refused (read_only_impersonation) unless allow-listed, reads run, and a
// "read that writes" is stopped by the read-only transaction.
func TestImpersonationRefusesEveryWriteType(t *testing.T) {
	var api *pgxpool.Pool
	noop := func(context.Context, auth.Actor, json.RawMessage) (any, error) { return nil, nil }
	f := newFixture(t, nil, realtime.Options{}, func(h *realtime.Hub) {
		h.Register("t.read", realtime.Handler{Access: authz.Academic, Run: noop})
		h.Register("t.write", realtime.Handler{Access: authz.Academic, Write: true, Run: noop})
		h.Register("t.prof", realtime.Handler{Access: authz.Professor, Write: true, Run: noop})
		h.Register("t.self", realtime.Handler{Access: authz.Self, Write: true, Run: noop})
		h.Register("t.dedupe", realtime.Handler{Access: authz.Academic, Write: true, Dedupe: true, Run: noop})
		h.Register("t.allowed", realtime.Handler{Access: authz.Self, Write: true, ImpersonationWrite: true, Run: noop})
		// Declared a read, but writes: the impersonation's READ ONLY scope refuses it.
		h.Register("t.sneaky", realtime.Handler{Access: authz.Academic, Run: func(ctx context.Context, a auth.Actor, _ json.RawMessage) (any, error) {
			return nil, db.InTx(ctx, api, a.Scope(), func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, `INSERT INTO ws_dedupe (account_id, msg_id) VALUES ($1, 'sneaky')`, a.AccountID)
				return err
			})
		}})
	})
	api = f.api
	imp := f.connect(t, f.world.ImpersonatingA)
	var writes int
	for typ, hd := range f.hub.Handlers() {
		e := ack(t, imp, "m-"+typ, typ, nil)
		switch {
		case typ == "t.sneaky":
			if *e.OK || code(e) != authz.CodeReadOnlyImpersonation {
				t.Errorf("a read that writes during impersonation: %+v", e)
			}
		case hd.Write && !hd.ImpersonationWrite:
			writes++
			if *e.OK || code(e) != authz.CodeReadOnlyImpersonation {
				t.Errorf("%s during impersonation: %+v", typ, e)
			}
		default:
			if !*e.OK {
				t.Errorf("%s (read or allow-listed) during impersonation: %+v", typ, e)
			}
		}
	}
	if writes != 4 {
		t.Errorf("%d write types checked", writes)
	}
	// The same read that writes runs for the professor's own session.
	if e := ack(t, f.connect(t, f.world.ProfA), "s1", "t.sneaky", nil); !*e.OK {
		t.Errorf("professor: %+v", e)
	}
}

func TestPerMessageAuthorization(t *testing.T) {
	var calls atomic.Int32
	f := newFixture(t, nil, realtime.Options{}, func(h *realtime.Hub) {
		h.Register("test.write", realtime.Handler{Access: authz.Professor, Write: true, Run: func(_ context.Context, a auth.Actor, data json.RawMessage) (any, error) {
			calls.Add(1)
			return map[string]string{"by": a.AccountID.String()}, nil
		}})
		h.Register("test.allowed", realtime.Handler{Access: authz.Professor, Write: true, ImpersonationWrite: true, Run: func(context.Context, auth.Actor, json.RawMessage) (any, error) { return nil, nil }})
	})
	prof := f.connect(t, f.world.ProfA)
	if e := ack(t, prof, "w1", "test.write", nil); !*e.OK || !strings.Contains(string(e.Data), f.world.A.Professor.ID.String()) {
		t.Errorf("professor write: %+v %s", e, e.Data)
	}
	if e := ack(t, f.connect(t, f.world.StudentAC), "w1", "test.write", nil); *e.OK || code(e) != authz.CodeForbidden {
		t.Errorf("student write: %+v", e)
	}
	imp := f.connect(t, f.world.ImpersonatingA)
	if e := ack(t, imp, "w1", "test.write", nil); *e.OK || code(e) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation write: %+v", e)
	}
	if e := ack(t, imp, "w2", "test.allowed", nil); !*e.OK {
		t.Errorf("an allow-listed write during impersonation: %+v", e)
	}
	if e := ack(t, prof, "bad", "", nil); *e.OK || code(e) != "bad_message" {
		t.Errorf("message without a type: %+v", e)
	}
	// The session is re-read per message: once it ends, the next message
	// closes the socket instead of running.
	f.endSessions(t, f.world.A.Professor.ID)
	send(t, prof, "w2", "test.write", nil)
	if c := closedWith(t, prof); c != realtime.CloseUnauthorized {
		t.Errorf("close code %d, want %d", c, realtime.CloseUnauthorized)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("handler ran %d times, want 1", n)
	}
}

func TestIdempotentAck(t *testing.T) {
	var calls atomic.Int32
	f := newFixture(t, nil, realtime.Options{}, func(h *realtime.Hub) {
		h.Register("test.count", realtime.Handler{Access: authz.Academic, Write: true, Dedupe: true, Run: func(context.Context, auth.Actor, json.RawMessage) (any, error) {
			return map[string]int32{"n": calls.Add(1)}, nil
		}})
	})
	ws := f.connect(t, f.world.ProfA)
	first := ack(t, ws, "same-id", "test.count", nil)
	// A retry (here on a new connection, as after a reconnect) gets the same ack.
	again := ack(t, f.connect(t, f.world.ProfA), "same-id", "test.count", nil)
	if string(first.Data) != `{"n":1}` || string(again.Data) != `{"n":1}` || again.TS != first.TS || calls.Load() != 1 {
		t.Errorf("first %s, retry %s, %d runs", first.Data, again.Data, calls.Load())
	}
	if e := ack(t, ws, "other-id", "test.count", nil); string(e.Data) != `{"n":2}` {
		t.Errorf("a new id: %s", e.Data)
	}
	// Another account's same id is its own message.
	if e := ack(t, f.connect(t, f.world.ProfB), "same-id", "test.count", nil); string(e.Data) != `{"n":3}` {
		t.Errorf("another account: %s", e.Data)
	}
	if _, err := f.owner.Exec(context.Background(), `UPDATE ws_dedupe SET created_at = now() - interval '2 days'`); err != nil {
		t.Fatal(err)
	}
	if err := f.hub.PruneDedupe(context.Background()); err != nil {
		t.Fatal(err)
	}
	var left int
	_ = f.owner.QueryRow(context.Background(), `SELECT count(*) FROM ws_dedupe`).Scan(&left)
	if left != 0 {
		t.Errorf("%d acks left after the TTL", left)
	}
}

// A duplicate that arrives while the first copy runs (a retry on a new
// connection) does not run: it gets in_progress, then the stored ack.
func TestConcurrentDuplicateRunsOnce(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	f := newFixture(t, nil, realtime.Options{}, func(h *realtime.Hub) {
		h.Register("test.slow", realtime.Handler{Access: authz.Academic, Write: true, Dedupe: true, Run: func(context.Context, auth.Actor, json.RawMessage) (any, error) {
			calls.Add(1)
			<-release
			return map[string]bool{"done": true}, nil
		}})
	})
	first := f.connect(t, f.world.ProfA)
	send(t, first, "dup", "test.slow", nil)
	waitFor(t, func() bool { return calls.Load() == 1 })
	second := f.connect(t, f.world.ProfA)
	if e := ack(t, second, "dup", "test.slow", nil); *e.OK || code(e) != "in_progress" {
		t.Errorf("concurrent duplicate: %+v", e)
	}
	close(release)
	if e := read(t, first); e.Type != "ack" || !*e.OK {
		t.Errorf("first copy: %+v", e)
	}
	if e := ack(t, second, "dup", "test.slow", nil); !*e.OK || string(e.Data) != `{"done":true}` {
		t.Errorf("retry after the first finished: %+v", e)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("ran %d times", n)
	}
}

// A non-final outcome (an unexpected error) is not stored: a retry runs.
func TestNonFinalOutcomeIsRetried(t *testing.T) {
	var calls atomic.Int32
	f := newFixture(t, nil, realtime.Options{}, func(h *realtime.Hub) {
		h.Register("test.flaky", realtime.Handler{Access: authz.Academic, Write: true, Dedupe: true, Run: func(context.Context, auth.Actor, json.RawMessage) (any, error) {
			if calls.Add(1) == 1 {
				return nil, errors.New("database hiccup")
			}
			return nil, httpx.Conflict("closed", "the session is closed")
		}})
	})
	ws := f.connect(t, f.world.ProfA)
	if e := ack(t, ws, "f1", "test.flaky", nil); code(e) != "internal" {
		t.Errorf("first try: %+v", e)
	}
	// A 4xx-style error is final: stored, and replayed.
	for range 2 {
		if e := ack(t, ws, "f1", "test.flaky", nil); code(e) != "closed" {
			t.Errorf("retry: %+v", e)
		}
	}
	if n := calls.Load(); n != 2 {
		t.Errorf("ran %d times, want 2", n)
	}
}

func TestRateLimit(t *testing.T) {
	f := newFixture(t, nil, realtime.Options{Burst: 3, RatePerSec: 0.01}, func(h *realtime.Hub) {
		h.Register("test.read", realtime.Handler{Access: authz.Self, Run: func(context.Context, auth.Actor, json.RawMessage) (any, error) { return nil, nil }})
	})
	ws := f.connect(t, f.world.ProfA)
	for i, want := range []string{"", "", "", "rate_limited", "rate_limited"} {
		if e := ack(t, ws, "r"+string(rune('a'+i)), "test.read", nil); code(e) != want {
			t.Errorf("message %d: %+v, want %q", i+1, e, want)
		}
	}
}

// A client that does not read fills its bounded queue and is closed with the
// resync code; other connections are unaffected.
func TestSlowConsumer(t *testing.T) {
	f := newFixture(t, nil, realtime.Options{SendQueue: 2}, nil)
	slow := f.connect(t, f.world.ProfA)
	other := f.connect(t, f.world.ProfB)
	// Small frames, many of them: publishing outpaces the writer, so the
	// queue of 2 overflows, and the backlog before the close frame stays small
	// (the close handshake has a 5 s window).
	payload := strings.Repeat("x", 1<<10)
	topic := realtime.UserTopic(f.world.A.Professor.ID)
	// Publish until the hub drops the slow connection (a publish reaches 0
	// connections): on a fast runner the writer can keep up with 2000 frames,
	// so a fixed count made this test flaky.
	const max = 100000
	dropped := false
	for range max {
		if f.hub.Publish(topic, "test.burst", payload) == 0 {
			dropped = true
			break
		}
	}
	if !dropped {
		t.Fatal("every message was queued: the queue is not bounded")
	}
	if c := closedWith(t, slow); c != realtime.CloseResync {
		t.Errorf("close code %d, want %d", c, realtime.CloseResync)
	}
	f.hub.Publish(realtime.UserTopic(f.world.B.Professor.ID), "test.ping", nil)
	if e := read(t, other); e.Type != "test.ping" {
		t.Errorf("other connection: %+v", e)
	}
}

// Resubscribe recomputes topics from the session (an org switch, a
// membership change); the heartbeat revalidation closes a connection whose
// session ended even if the client sends nothing.
func TestResubscribeAndRevalidation(t *testing.T) {
	var mu sync.Mutex
	extra := "class:one"
	topics := func(_ context.Context, a auth.Actor) ([]string, error) {
		mu.Lock()
		defer mu.Unlock()
		return []string{realtime.UserTopic(a.AccountID), extra}, nil
	}
	f := newFixture(t, topics, realtime.Options{Heartbeat: 50 * time.Millisecond, Revalidate: time.Millisecond}, nil)
	ws := f.connect(t, f.world.ProfA)
	if n := f.hub.Publish("class:one", "test.ping", nil); n != 1 {
		t.Fatalf("class:one reached %d", n)
	}
	read(t, ws)

	mu.Lock()
	extra = "class:two"
	mu.Unlock()
	f.hub.Resubscribe(context.Background(), f.world.A.Professor.ID)
	if e := read(t, ws); e.Type != "subscribed" || !strings.Contains(string(e.Data), "class:two") || strings.Contains(string(e.Data), "class:one") {
		t.Errorf("after resubscribe: %+v %s", e, e.Data)
	}
	if n := f.hub.Publish("class:one", "test.ping", nil); n != 0 {
		t.Errorf("the old topic still reaches %d", n)
	}

	f.endSessions(t, f.world.A.Professor.ID)
	if c := closedWith(t, ws); c != realtime.CloseUnauthorized {
		t.Errorf("close code %d, want %d", c, realtime.CloseUnauthorized)
	}
	waitFor(t, func() bool { return f.hub.Connections() == 0 })
}

func TestShutdownClosesSockets(t *testing.T) {
	f := newFixture(t, nil, realtime.Options{}, nil)
	ws := f.connect(t, f.world.ProfA)
	// The client reads (as a browser does), so it answers the close handshake.
	got := make(chan websocket.StatusCode, 1)
	go func() { got <- closedWith(t, ws) }()
	shutdown(f.hub) // waits for the socket to end
	if n := f.hub.Connections(); n != 0 {
		t.Errorf("%d connections after shutdown", n)
	}
	if c := <-got; c != websocket.StatusGoingAway {
		t.Errorf("close code %d, want going away", c)
	}
	// A socket opened after the shutdown started is closed at once.
	late, _, err := f.dial(t, f.world.ProfB, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c := closedWith(t, late); c != websocket.StatusGoingAway {
		t.Errorf("late socket: close code %d", c)
	}
}

// The server's read/write deadlines (300 ms in the fixture, 30 s in
// production) are cleared: a socket outlives them, and a message still runs.
func TestSocketOutlivesServerDeadlines(t *testing.T) {
	f := newFixture(t, nil, realtime.Options{Heartbeat: 50 * time.Millisecond}, func(h *realtime.Hub) {
		h.Register("test.read", realtime.Handler{Access: authz.Self, Run: func(context.Context, auth.Actor, json.RawMessage) (any, error) { return nil, nil }})
	})
	ws := f.connect(t, f.world.ProfA)
	time.Sleep(time.Second)
	if e := ack(t, ws, "late", "test.read", nil); !*e.OK {
		t.Errorf("after the deadlines: %+v", e)
	}
}

func TestOversizedMessage(t *testing.T) {
	f := newFixture(t, nil, realtime.Options{MaxMessageBytes: 1024}, nil)
	ws := f.connect(t, f.world.ProfA)
	send(t, ws, "big", "test.read", strings.Repeat("x", 4096))
	if c := closedWith(t, ws); c != websocket.StatusMessageTooBig {
		t.Errorf("close code %d, want 1009", c)
	}
}

// An open socket re-checks its session without sliding the expiry: only
// requests that can reissue the cookie (REST, the upgrade) extend it.
func TestRevalidationDoesNotSlideTheSession(t *testing.T) {
	f := newFixture(t, nil, realtime.Options{Heartbeat: 50 * time.Millisecond, Revalidate: time.Millisecond}, nil)
	ctx := context.Background()
	f.connect(t, f.world.ProfA)
	// Due for a touch: a sliding resolve would move expires_at now.
	if _, err := f.owner.Exec(ctx, `UPDATE sessions SET last_used_at = now() - interval '1 hour' WHERE account_id = $1`, f.world.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	var before time.Time
	_ = f.owner.QueryRow(ctx, `SELECT max(expires_at) FROM sessions WHERE account_id = $1`, f.world.A.Professor.ID).Scan(&before)
	time.Sleep(400 * time.Millisecond)
	var after time.Time
	_ = f.owner.QueryRow(ctx, `SELECT max(expires_at) FROM sessions WHERE account_id = $1`, f.world.A.Professor.ID).Scan(&after)
	if !after.Equal(before) {
		t.Errorf("the socket slid the session: %v -> %v", before, after)
	}
}

// A membership change whose new topics cannot be read closes the socket for a
// resync: keeping the old topics could keep a removed member subscribed.
func TestMembershipChangeWithoutTopicsResyncs(t *testing.T) {
	var fail atomic.Bool
	topics := func(_ context.Context, a auth.Actor) ([]string, error) {
		if fail.Load() {
			return nil, errors.New("database down")
		}
		return []string{realtime.UserTopic(a.AccountID), "class:one"}, nil
	}
	f := newFixture(t, topics, realtime.Options{}, nil)
	f.listen(t, f.connectConfig)
	ws := f.connect(t, f.world.ProfA)
	fail.Store(true)
	f.emit(t, [2]string{realtime.UserTopic(f.world.A.Professor.ID), realtime.MembershipChanged})
	if e := read(t, ws); e.Type != realtime.MembershipChanged {
		t.Fatalf("got %+v", e)
	}
	if c := closedWith(t, ws); c != realtime.CloseResync {
		t.Errorf("close code %d, want %d", c, realtime.CloseResync)
	}
}

func TestAttachChannel(t *testing.T) {
	f := newFixture(t, nil, realtime.Options{}, func(h *realtime.Hub) {
		h.Register("t.attach", realtime.Handler{Access: authz.Professor, Run: func(ctx context.Context, _ auth.Actor, data json.RawMessage) (any, error) {
			var topic string
			_ = json.Unmarshal(data, &topic)
			return nil, realtime.Attach(ctx, "slot", topic)
		}})
		h.Register("t.detach", realtime.Handler{Access: authz.Professor, Run: func(ctx context.Context, _ auth.Actor, _ json.RawMessage) (any, error) {
			return nil, realtime.Detach(ctx, "slot")
		}})
	})
	ws := f.connect(t, f.world.ProfA)
	other := f.connect(t, f.world.ProfB)
	if e := ack(t, ws, "a1", "t.attach", "session:x:projector"); !*e.OK {
		t.Fatalf("attach: %+v", e)
	}
	if n := f.hub.Publish("session:x:projector", "t.push", 1); n != 1 {
		t.Fatalf("published to %d connections, want 1", n)
	}
	if e := read(t, ws); e.Type != "t.push" || e.Topic != "session:x:projector" {
		t.Fatalf("push: %+v", e)
	}
	if e, err := tryRead(other, 200*time.Millisecond); err == nil {
		t.Errorf("another connection got %+v", e)
	}
	// The channel outlives a recomputation of the topics...
	f.hub.Resubscribe(context.Background(), f.world.A.Professor.ID)
	if n := f.hub.Publish("session:x:projector", "t.push", 2); n != 1 {
		t.Errorf("after resubscribe: %d", n)
	}
	read(t, ws)
	// ...and the slot holds one topic.
	ack(t, ws, "a2", "t.attach", "session:y:projector")
	if n := f.hub.Publish("session:x:projector", "t.push", 3); n != 0 {
		t.Errorf("replaced channel still published to %d", n)
	}
	if n := f.hub.Publish("session:y:projector", "t.push", 4); n != 1 {
		t.Errorf("new channel: %d", n)
	}
	read(t, ws)
	// Detach empties the slot.
	ack(t, ws, "a4", "t.detach", nil)
	if n := f.hub.Publish("session:y:projector", "t.push", 5); n != 0 {
		t.Errorf("detached channel still published to %d", n)
	}
	// A stored topic is never attached.
	if e := ack(t, ws, "a3", "t.attach", "class:"+uuid.NewString()); *e.OK || e.Error.Code != "internal" {
		t.Errorf("stored topic: %+v", e)
	}
}
