// Package realtime is the WebSocket hub (ROADMAP 2.5, M0-T17): one
// multiplexed socket per client at GET /app/ws?v=1, authenticated by the
// session cookie at upgrade, with server-driven topic subscriptions, an
// ephemeral publish API and a dispatcher for the few client messages that
// write (check-in, quiz autosave). Design: docs/specs/realtime.md.
package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// ProtocolVersion is the v query parameter and the envelope's v.
const ProtocolVersion = 1

// Close codes (4000-4999 are the application's).
const (
	// CloseResync: the client fell behind (its send queue filled up). It
	// reconnects and refetches what it shows over REST.
	CloseResync websocket.StatusCode = 4000
	// CloseUnauthorized: the session ended (logout, revocation, deactivation).
	CloseUnauthorized websocket.StatusCode = 4401
)

// Options tune the hub; zero fields take the defaults below.
type Options struct {
	SendQueue       int           // messages buffered per connection (64)
	Heartbeat       time.Duration // ping interval (25 s, under CapRover's 60 s proxy timeout)
	PongTimeout     time.Duration // wait for the pong (15 s)
	Revalidate      time.Duration // re-check the session of an idle connection (1 min)
	RatePerSec      float64       // client messages per second, sustained (10)
	Burst           int           // client messages in a burst (20)
	MaxMessageBytes int64         // largest client message (128 KiB: an essay of 15,000 characters, M5-T01b)
	HandlerTimeout  time.Duration // per client message (5 s)
	WriteTimeout    time.Duration // per frame sent (10 s)
	DedupeTTL       time.Duration // how long a deduplicated ack is kept (24 h)
}

func (o Options) withDefaults() Options {
	def := func(d *time.Duration, v time.Duration) {
		if *d <= 0 {
			*d = v
		}
	}
	if o.SendQueue <= 0 {
		o.SendQueue = 64
	}
	def(&o.Heartbeat, 25*time.Second)
	def(&o.PongTimeout, 15*time.Second)
	def(&o.Revalidate, time.Minute)
	if o.RatePerSec <= 0 {
		o.RatePerSec = 10
	}
	if o.Burst <= 0 {
		o.Burst = 20
	}
	if o.MaxMessageBytes <= 0 {
		o.MaxMessageBytes = 128 << 10
	}
	def(&o.HandlerTimeout, 5*time.Second)
	def(&o.WriteTimeout, 10*time.Second)
	def(&o.DedupeTTL, 24*time.Hour)
	return o
}

// Topics computes the topics an actor's connection is subscribed to. Clients
// never choose topics: the server recomputes them at connect, on Resubscribe
// (membership change, org switch) and when a revalidation finds the session
// changed.
type Topics func(ctx context.Context, a auth.Actor) ([]string, error)

// UserTopics subscribes every account to its own user:{id} topic, the M0 set.
func UserTopics(_ context.Context, a auth.Actor) ([]string, error) {
	return []string{UserTopic(a.AccountID)}, nil
}

// MembershipChanged is the stored event type, on an account's user: topic,
// that makes its connections recompute their topics (a class membership
// changed: removed, joined, approved). It travels like any stored event, so
// every instance's connections see it.
const MembershipChanged = "membership.changed"

// ContentUpdated is the stored event type, on a class: topic, that says the
// course the class reads changed (M2-T10a): an edit of the course, or the
// class linked to another course. Its payload is empty; the students'
// open pages refetch (docs/specs/materials.md).
const ContentUpdated = "content.updated"

// UserTopic is the topic of one account's own events.
func UserTopic(id uuid.UUID) string { return "user:" + id.String() }

// Handler serves one client message type. It is guarded per message, as a
// REST route is per request: authz.Guard(actor, Access, Write,
// ImpersonationWrite) on the freshly re-resolved session, then the handler
// itself runs authz.Authorize on the resource it loads.
type Handler struct {
	Access             authz.Access
	Write              bool
	ImpersonationWrite bool
	// Dedupe claims (account, message id) before running and keeps the ack
	// for DedupeTTL: a retry, even a concurrent one, never runs again (it gets
	// the stored ack, or in_progress while the first copy runs). Use it when
	// the write has no natural idempotency key. Ids must be random per
	// message (the key has no type). Acks hold IDs and codes only.
	Dedupe bool
	Run    func(ctx context.Context, a auth.Actor, data json.RawMessage) (any, error)
}

// Hub holds the live connections.
type Hub struct {
	pool   *pgxpool.Pool
	authn  *auth.Service
	topics Topics
	opts   Options
	now    func() time.Time

	handlers map[string]Handler

	serving sync.WaitGroup // Serve calls past the upgrade

	mu      sync.RWMutex
	closing bool // Shutdown started: new sockets are closed at once
	conns   map[*conn]struct{}
	byTopic map[string]map[*conn]struct{}
	count   atomic.Int64
}

// New returns a hub. topics nil means UserTopics.
func New(pool *pgxpool.Pool, authn *auth.Service, topics Topics, opts Options) *Hub {
	if topics == nil {
		topics = UserTopics
	}
	return &Hub{
		pool: pool, authn: authn, topics: topics, opts: opts.withDefaults(), now: time.Now,
		handlers: map[string]Handler{},
		conns:    map[*conn]struct{}{},
		byTopic:  map[string]map[*conn]struct{}{},
	}
}

// Register adds the handler for a client message type. Register every
// handler before serving.
func (h *Hub) Register(typ string, hd Handler) {
	if _, dup := h.handlers[typ]; dup || typ == "" || typ == "resume" || hd.Run == nil {
		panic(fmt.Sprintf("realtime: bad or duplicate handler %q", typ))
	}
	if hd.Access == authz.Public {
		panic(fmt.Sprintf("realtime: %s: messages need a session", typ))
	}
	h.handlers[typ] = hd
}

// Handlers lists the registered message types and their handlers (a copy),
// so the impersonation suite can check every write type.
func (h *Hub) Handlers() map[string]Handler { return maps.Clone(h.handlers) }

// Connections is the number of open sockets (the connection-count metric).
func (h *Hub) Connections() int { return int(h.count.Load()) }

// Envelope is every server message.
type Envelope struct {
	V     int             `json:"v"`
	Type  string          `json:"type"`
	Topic string          `json:"topic,omitempty"`
	Seq   int64           `json:"seq,omitempty"`
	ID    string          `json:"id,omitempty"`
	TS    time.Time       `json:"ts"`
	OK    *bool           `json:"ok,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
	Error *AckError       `json:"error,omitempty"`
}

// AckError is the error of a failed client message (the REST error codes).
type AckError struct {
	Code    string `json:"code"`
	Message string `json:"message,omitempty"`
}

// clientMsg is every client message.
type clientMsg struct {
	ID   string          `json:"id"`
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

// maxMsgIDLen bounds the client's message ids (they key ws_dedupe).
const maxMsgIDLen = 64

// Publish sends an ephemeral message (never stored) to every connection
// subscribed to topic, and reports how many it was queued for. A connection
// whose queue is full is closed with CloseResync.
func (h *Hub) Publish(topic, typ string, data any) int {
	raw, err := json.Marshal(data)
	if err != nil {
		slog.Error("realtime: publish: marshal", "type", typ, "err", err)
		return 0
	}
	b, _ := json.Marshal(Envelope{V: ProtocolVersion, Type: typ, Topic: topic, TS: h.now().UTC(), Data: raw})
	h.mu.RLock()
	targets := make([]*conn, 0, len(h.byTopic[topic]))
	for c := range h.byTopic[topic] {
		targets = append(targets, c)
	}
	h.mu.RUnlock()
	n := 0
	for _, c := range targets {
		if c.enqueue(b) {
			n++
		}
	}
	return n
}

// Online reports which of accounts have a live socket in org now, for
// presence (M8-T05a): a connection counts while it is open and its actor
// works in org, never an impersonation's (the platform admin's socket is
// not the account's presence). Computed from the connections on each call,
// never stored.
func (h *Hub) Online(org uuid.UUID, accounts []uuid.UUID) map[uuid.UUID]bool {
	out := make(map[uuid.UUID]bool, len(accounts))
	if len(accounts) == 0 || org == uuid.Nil {
		return out
	}
	want := make(map[uuid.UUID]struct{}, len(accounts))
	for _, id := range accounts {
		want[id] = struct{}{}
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.conns {
		a := c.actor()
		if _, ok := want[a.AccountID]; !ok || a.ActiveOrgID != org || a.Impersonating() || c.isClosed() {
			continue
		}
		out[a.AccountID] = true
	}
	return out
}

// Throttle reports whether the connection running the current client
// message (ctx is the handler's) may do key now: at most once per every,
// per connection. A refused one is for the handler to drop silently (an
// ephemeral signal such as chat.typing). Outside a client message it
// allows. Keys older than every are forgotten, so the map stays small.
func Throttle(ctx context.Context, key string, every time.Duration) bool {
	g, ok := ctx.Value(connKey{}).(granted)
	if !ok {
		return true
	}
	c := g.c
	now := c.hub.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if t, seen := c.last[key]; seen && now.Sub(t) < every {
		return false
	}
	if c.last == nil {
		c.last = map[string]time.Time{}
	}
	if len(c.last) >= 64 {
		for k, t := range c.last {
			if now.Sub(t) >= every {
				delete(c.last, k)
			}
		}
	}
	c.last[key] = now
	return true
}

// Unthrottle forgets key on the connection running the current client
// message: the action Throttle let through was refused, so the next one is
// checked again rather than dropped.
func Unthrottle(ctx context.Context, key string) {
	g, ok := ctx.Value(connKey{}).(granted)
	if !ok {
		return
	}
	g.c.mu.Lock()
	delete(g.c.last, key)
	g.c.mu.Unlock()
}

// Resubscribe recomputes the topics of every connection of an account (after
// a membership change or an org switch), re-reading its session; a
// connection whose session ended is closed.
func (h *Hub) Resubscribe(ctx context.Context, accountID uuid.UUID) {
	h.mu.RLock()
	var mine []*conn
	for c := range h.conns {
		if c.actor().AccountID == accountID {
			mine = append(mine, c)
		}
	}
	h.mu.RUnlock()
	for _, c := range mine {
		c.revalidate(ctx, true)
	}
}

// Shutdown closes every connection ("going away"), and any that arrives
// later, then waits until they have ended or ctx does; clients reconnect to
// the next instance. Call it after http.Server.Shutdown, which neither closes
// nor waits for hijacked connections.
func (h *Hub) Shutdown(ctx context.Context) {
	h.mu.Lock()
	h.closing = true
	all := make([]*conn, 0, len(h.conns))
	for c := range h.conns {
		all = append(all, c)
	}
	h.mu.Unlock()
	for _, c := range all {
		c.close(websocket.StatusGoingAway, "server restarting")
	}
	done := make(chan struct{})
	go func() { h.serving.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// PruneDedupe deletes stored acks older than DedupeTTL (sweeper task
// ws.dedupe_prune). ws_dedupe has no RLS: an empty scope suffices.
func (h *Hub) PruneDedupe(ctx context.Context) error {
	return db.InTx(ctx, h.pool, db.Scope{}, func(tx pgx.Tx) error {
		_, err := dbq.New(tx).PruneWSDedupe(ctx, h.now().Add(-h.opts.DedupeTTL))
		return err
	})
}

// Serve upgrades GET /app/ws?v=1. Register it as authz.Self: the registry
// has authenticated the cookie before this runs.
func (h *Hub) Serve(w http.ResponseWriter, r *http.Request) error {
	a, ok := auth.ActorFrom(r.Context())
	if !ok {
		return httpx.Unauthorized("unauthenticated")
	}
	if r.URL.Query().Get("v") != fmt.Sprint(ProtocolVersion) {
		return httpx.BadRequest("bad_version", "this server speaks v=1")
	}
	// A cross-site page could open a socket with the user's cookie (it is
	// sent on WebSocket upgrades): same check as mutating REST routes;
	// websocket.Accept also requires Origin to match the host.
	if err := authz.CheckOrigin(r); err != nil {
		return err
	}
	cookie, err := r.Cookie(auth.CookieName)
	if err != nil {
		return httpx.Unauthorized("unauthenticated")
	}
	topics, err := h.topics(r.Context(), a)
	if err != nil {
		return err
	}
	// The server's 30 s read/write deadlines would cut the socket: clear them
	// on the connection before it is hijacked.
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Time{})
	_ = rc.SetWriteDeadline(time.Time{})
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return nil // Accept has answered the request
	}
	// Counted under mu, so no Add races Shutdown's Wait; a socket upgraded
	// after Shutdown started is turned away at once.
	h.mu.Lock()
	closing := h.closing
	if !closing {
		h.serving.Add(1)
	}
	h.mu.Unlock()
	if closing {
		_ = ws.Close(websocket.StatusGoingAway, "server restarting")
		return nil
	}
	defer h.serving.Done()
	ws.SetReadLimit(h.opts.MaxMessageBytes)

	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	c := &conn{
		hub: h, ws: ws, token: cookie.Value, ctx: ctx, cancel: cancel,
		upgrade: upgradeInfo(r),
		send:    make(chan []byte, h.opts.SendQueue),
		stored:  make(chan []byte),
		wake:    make(chan struct{}, 1),
		seqs:    map[string]*topicState{},
		tokens:  float64(h.opts.Burst),
		refill:  h.now(),
		checked: h.now(),
	}
	c.setActor(a)
	h.add(c)
	defer h.remove(c)
	if _, err := c.subscribe(ctx, topics); err != nil {
		slog.ErrorContext(ctx, "realtime: subscribe", "err", err)
		_ = ws.Close(websocket.StatusInternalError, "try again")
		cancel()
		return nil
	}
	c.sendSubscribed(topics)

	var wg sync.WaitGroup
	wg.Go(c.writeLoop)
	wg.Go(c.pump)
	wg.Go(c.heartbeat)
	c.readLoop()
	cancel()
	wg.Wait()
	c.close(websocket.StatusNormalClosure, "")
	return nil
}

func (h *Hub) add(c *conn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.conns[c] = struct{}{}
	h.count.Add(1)
	if h.closing {
		c.close(websocket.StatusGoingAway, "server restarting")
	}
}

func (h *Hub) remove(c *conn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.conns[c]; !ok {
		return
	}
	delete(h.conns, c)
	c.channels = nil
	h.setTopicsLocked(c, nil)
	h.count.Add(-1)
}

// setTopics replaces c's subscriptions and reports whether they changed.
func (h *Hub) setTopics(c *conn, topics []string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, live := h.conns[c]; !live {
		return false
	}
	return h.setTopicsLocked(c, topics)
}

// setTopicsLocked subscribes c to topics (its computed set) and to the
// ephemeral channels a handler attached it to (Attach).
func (h *Hub) setTopicsLocked(c *conn, topics []string) bool {
	c.computed = topics
	next := make(map[string]struct{}, len(topics)+len(c.channels))
	for _, t := range topics {
		next[t] = struct{}{}
	}
	for _, t := range c.channels {
		next[t] = struct{}{}
	}
	changed := len(next) != len(c.topics)
	for t := range c.topics {
		if _, keep := next[t]; keep {
			continue
		}
		changed = true
		delete(h.byTopic[t], c)
		if len(h.byTopic[t]) == 0 {
			delete(h.byTopic, t)
		}
	}
	for t := range next {
		if h.byTopic[t] == nil {
			h.byTopic[t] = map[*conn]struct{}{}
		}
		h.byTopic[t][c] = struct{}{}
	}
	c.topics = next
	return changed
}

type connKey struct{}

// granted is the connection running a client message and the org its actor
// had when the message was authorized.
type granted struct {
	c   *conn
	org uuid.UUID
}

// upgradeInfo keeps the upgrade request's address and the headers that
// advisory notes read (auth.ClientIP, the user agent); never the cookie.
func upgradeInfo(r *http.Request) *http.Request {
	h := http.Header{}
	for _, k := range []string{"User-Agent", "X-Real-Ip", "X-Forwarded-For", "Forwarded"} {
		if v := r.Header.Values(k); len(v) > 0 {
			h[k] = slices.Clone(v)
		}
	}
	return &http.Request{RemoteAddr: r.RemoteAddr, Header: h}
}

// Request is the upgrade request of the connection running the current
// client message (ctx is the handler's): its remote address and headers
// only, for advisory notes such as the client's IP and user agent. Nil
// outside a client message.
func Request(ctx context.Context) *http.Request {
	g, ok := ctx.Value(connKey{}).(granted)
	if !ok {
		return nil
	}
	return g.c.upgrade
}

// Attach subscribes the connection running the current client message
// (ctx is the handler's) to an ephemeral topic, in a named slot: attaching
// another topic to the slot replaces it. The handler authorizes the topic
// first: clients still never pick topics, a handler grants one. A channel
// lasts as long as the socket and is dropped when its actor's org changes
// (one granted in an org the connection has meanwhile left is not attached);
// it is never stored, so a reconnecting client asks again.
func Attach(ctx context.Context, slot, topic string) error {
	if IsStored(topic) {
		return fmt.Errorf("realtime: Attach: %s is a stored topic", topic)
	}
	return setChannel(ctx, slot, topic)
}

// Detach empties a slot of the connection running the current client message.
func Detach(ctx context.Context, slot string) error { return setChannel(ctx, slot, "") }

func setChannel(ctx context.Context, slot, topic string) error {
	g, ok := ctx.Value(connKey{}).(granted)
	if !ok {
		return errors.New("realtime: channel outside a client message")
	}
	c, h := g.c, g.c.hub
	h.mu.Lock()
	defer h.mu.Unlock()
	// setActor runs before dropChannels takes h.mu: an org switch since the
	// grant is seen here.
	if _, live := h.conns[c]; !live || (topic != "" && c.actor().ActiveOrgID != g.org) {
		return nil
	}
	if topic == "" {
		delete(c.channels, slot)
	} else {
		if c.channels == nil {
			c.channels = map[string]string{}
		}
		c.channels[slot] = topic
	}
	h.setTopicsLocked(c, c.computed)
	return nil
}

// dropChannels ends c's attached channels (its org changed).
func (h *Hub) dropChannels(c *conn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, live := h.conns[c]; !live || len(c.channels) == 0 {
		return
	}
	c.channels = nil
	h.setTopicsLocked(c, c.computed)
}

// errorOf maps a handler error to the ack error (REST codes); an unexpected
// error is logged and reported as internal, and is not deduplicated.
func errorOf(ctx context.Context, typ string, err error) (e *AckError, final bool) {
	var he *httpx.Error
	switch {
	case errors.As(err, &he):
		return &AckError{Code: he.Code, Message: he.Message}, true
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return &AckError{Code: "timeout", Message: "the server is busy, try again"}, false
	case httpx.IsReadOnlyTx(err):
		slog.ErrorContext(ctx, "realtime: write in a read-only transaction", "type", typ, "err", err)
		return &AckError{Code: httpx.CodeReadOnly, Message: "forbidden"}, true
	default:
		slog.ErrorContext(ctx, "realtime: handler error", "type", typ, "err", err)
		return &AckError{Code: "internal", Message: "internal error"}, false
	}
}
