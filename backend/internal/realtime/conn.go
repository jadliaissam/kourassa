package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// conn is one socket. readLoop handles client messages in order, one at a
// time; writeLoop owns writes; heartbeat pings and revalidates the session.
type conn struct {
	hub   *Hub
	ws    *websocket.Conn
	token string // the session cookie, to re-resolve the session
	// upgrade is the upgrade request's address and headers (Request).
	upgrade *http.Request
	ctx     context.Context
	cancel  context.CancelFunc
	send    chan []byte
	// stored carries stored events and resume acks from the pump (events.go)
	// to writeLoop, at the socket's pace.
	stored chan []byte
	wake   chan struct{}

	// revalMu serialises revalidations (heartbeat, dispatch, Resubscribe), so
	// an older session read never overwrites a newer one's actor and topics.
	revalMu sync.Mutex

	mu      sync.Mutex
	act     auth.Actor
	checked time.Time // last session resolve
	closed  bool

	// Token bucket (readLoop only).
	tokens float64
	refill time.Time

	// last is when a throttled action of this connection last passed
	// (Throttle; guarded by mu).
	last map[string]time.Time

	// Guarded by hub.mu: the subscribed topics, the computed ones among them
	// and the ephemeral channels handlers attached (slot → topic, Attach).
	topics   map[string]struct{}
	computed []string
	channels map[string]string

	// seqMu guards the connection's stored-topic positions and the resume
	// acks the pump sends next (events.go).
	seqMu  sync.Mutex
	seqs   map[string]*topicState
	outbox [][]byte
}

func (c *conn) actor() auth.Actor {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.act
}

func (c *conn) setActor(a auth.Actor) {
	c.mu.Lock()
	c.act, c.checked = a, c.hub.now()
	c.mu.Unlock()
}

// close ends the connection with code (once). The context is not cancelled
// here: a cancelled Read makes the library drop the TCP connection without
// a close frame (the peer would see 1006). The close handshake ends
// readLoop, and Serve then cancels the rest.
func (c *conn) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

func (c *conn) close(code websocket.StatusCode, reason string) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	c.mu.Unlock()
	go func() { _ = c.ws.Close(code, reason) }()
}

// enqueue queues b without blocking; a full queue closes the connection
// (slow consumer) and reports false.
func (c *conn) enqueue(b []byte) bool {
	select {
	case <-c.ctx.Done():
		return false
	default:
	}
	select {
	case c.send <- b:
		return true
	default:
		c.close(CloseResync, "resync required")
		return false
	}
}

func (c *conn) writeLoop() {
	for {
		select {
		case <-c.ctx.Done():
			return
		case b := <-c.send:
			if !c.write(b) {
				return
			}
		case b := <-c.stored:
			if !c.write(b) {
				return
			}
		}
	}
}

func (c *conn) write(b []byte) bool {
	ctx, cancel := context.WithTimeout(c.ctx, c.hub.opts.WriteTimeout)
	err := c.ws.Write(ctx, websocket.MessageText, b)
	cancel()
	if err != nil {
		c.close(websocket.StatusGoingAway, "write failed")
		return false
	}
	return true
}

func (c *conn) heartbeat() {
	t := time.NewTicker(c.hub.opts.Heartbeat)
	defer t.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-t.C:
		}
		ctx, cancel := context.WithTimeout(c.ctx, c.hub.opts.PongTimeout)
		err := c.ws.Ping(ctx)
		cancel()
		if err != nil {
			c.close(websocket.StatusGoingAway, "no pong")
			return
		}
		c.mu.Lock()
		due := c.hub.now().Sub(c.checked) >= c.hub.opts.Revalidate
		c.mu.Unlock()
		if due {
			ctx, cancel := context.WithTimeout(c.ctx, c.hub.opts.HandlerTimeout)
			c.revalidate(ctx, false)
			cancel()
		}
	}
}

// revalidate re-resolves the session: an ended session closes the socket; a
// changed actor (org switch, membership loss) or force recomputes the topics.
// It reports whether the connection is still authorized.
//
// Peek, not Resolve: an open socket does not slide the session's expiry (an
// idle tab must not keep it alive, and the browser cookie could not follow).
func (c *conn) revalidate(ctx context.Context, force bool) bool {
	c.revalMu.Lock()
	defer c.revalMu.Unlock()
	a, err := c.hub.authn.Peek(ctx, c.token)
	if errors.Is(err, auth.ErrNoSession) {
		c.close(CloseUnauthorized, "session ended")
		return false
	}
	if err != nil {
		return true // a database hiccup is not a revocation; next time
	}
	before := c.actor()
	c.setActor(a)
	if !force && before.ActiveOrgID == a.ActiveOrgID {
		return true
	}
	if before.ActiveOrgID != a.ActiveOrgID {
		// A channel was granted in the old org.
		c.hub.dropChannels(c)
	}
	topics, err := c.hub.topics(ctx, a)
	if err != nil {
		if force {
			// A membership changed and the new topics are unknown: keeping
			// the old ones could keep a removed member subscribed. Reconnect.
			c.close(CloseResync, "resync required")
			return false
		}
		return true
	}
	changed, err := c.subscribe(ctx, topics)
	if err != nil {
		// The new topics' seqs are unknown: reconnect and resume.
		c.close(CloseResync, "resync required")
		return false
	}
	if changed {
		c.sendSubscribed(topics)
	}
	return true
}

func (c *conn) sendSubscribed(topics []string) {
	sorted := slices.Sorted(slices.Values(topics))
	data, _ := json.Marshal(map[string][]string{"topics": sorted})
	c.sendEnvelope(Envelope{Type: "subscribed", Data: data})
}

func (c *conn) sendEnvelope(e Envelope) {
	e.V, e.TS = ProtocolVersion, c.hub.now().UTC()
	b, _ := json.Marshal(e)
	c.enqueue(b)
}

func (c *conn) ack(id string, data json.RawMessage, aerr *AckError) []byte {
	ok := aerr == nil
	b, _ := json.Marshal(Envelope{V: ProtocolVersion, Type: "ack", ID: id, OK: &ok, Data: data, Error: aerr, TS: c.hub.now().UTC()})
	return b
}

func (c *conn) fail(id, code, message string) {
	c.enqueue(c.ack(id, nil, &AckError{Code: code, Message: message}))
}

// allow takes a token from the connection's bucket.
func (c *conn) allow() bool {
	now := c.hub.now()
	o := c.hub.opts
	c.tokens = min(float64(o.Burst), c.tokens+now.Sub(c.refill).Seconds()*o.RatePerSec)
	c.refill = now
	if c.tokens < 1 {
		return false
	}
	c.tokens--
	return true
}

func (c *conn) readLoop() {
	for {
		// Over MaxMessageBytes the library closes with 1009 itself.
		typ, b, err := c.ws.Read(c.ctx)
		if err != nil || c.isClosed() {
			return // closing: frames still arriving are not run
		}
		var m clientMsg
		if typ == websocket.MessageText {
			if err := json.Unmarshal(b, &m); err != nil {
				m = clientMsg{}
			}
		}
		if len(m.ID) > maxMsgIDLen {
			m.ID = "" // never echo an oversized id
		}
		if !c.allow() {
			c.fail(m.ID, "rate_limited", "too many messages")
			continue
		}
		if m.ID == "" || m.Type == "" {
			c.fail(m.ID, "bad_message", "a message is a JSON text frame {id, type, data} with an id of 1 to 64 characters")
			continue
		}
		if m.Type == "resume" {
			ctx, cancel := context.WithTimeout(c.ctx, c.hub.opts.HandlerTimeout)
			if c.revalidate(ctx, false) {
				c.resume(ctx, m.ID, m.Data)
			}
			cancel()
			if c.isClosed() {
				return
			}
			continue
		}
		hd, known := c.hub.handlers[m.Type]
		if !known {
			c.fail(m.ID, "unknown_type", "unknown message type")
			continue
		}
		if !c.dispatch(m, hd) {
			return
		}
	}
}

// dispatch runs one message: the session is re-resolved (a revoked one
// closes the socket), the actor guarded, the ack deduplicated if asked. It
// reports whether the connection stays open.
func (c *conn) dispatch(m clientMsg, hd Handler) bool {
	ctx, cancel := context.WithTimeout(c.ctx, c.hub.opts.HandlerTimeout)
	defer cancel()
	if !c.revalidate(ctx, false) {
		return false
	}
	a := c.actor()
	if err := authz.Guard(a, hd.Access, hd.Write, hd.ImpersonationWrite); err != nil {
		e, _ := errorOf(ctx, m.Type, err)
		c.fail(m.ID, e.Code, e.Message)
		return true
	}
	if hd.Dedupe {
		prev, claimed, err := c.claim(ctx, a, m.ID)
		switch {
		case err != nil:
			e, _ := errorOf(ctx, m.Type, err)
			c.fail(m.ID, e.Code, e.Message)
			return true
		case !claimed && prev != nil:
			c.enqueue(prev) // the stored ack, byte for byte
			return true
		case !claimed:
			c.fail(m.ID, "in_progress", "this message is still being handled")
			return true
		}
	}
	var (
		data  json.RawMessage
		aerr  *AckError
		final = true
	)
	res, err := hd.Run(context.WithValue(ctx, connKey{}, granted{c, a.ActiveOrgID}), a, m.Data)
	if err = authz.ReadOnlyRefusal(ctx, a, m.Type, err); err != nil {
		aerr, final = errorOf(ctx, m.Type, err)
	} else if res != nil {
		if data, err = json.Marshal(res); err != nil {
			aerr, final = errorOf(ctx, m.Type, err)
		}
	}
	b := c.ack(m.ID, data, aerr)
	if hd.Dedupe {
		// A fresh context: the outcome is recorded even if Run used up ctx.
		sctx, scancel := context.WithTimeout(context.WithoutCancel(c.ctx), c.hub.opts.HandlerTimeout)
		c.settle(sctx, a, m.ID, b, final)
		scancel()
	}
	c.enqueue(b)
	return true
}

// claim takes (account, id) for this message. claimed=false is a duplicate:
// prev is its stored ack, or nil while the first copy still runs.
func (c *conn) claim(ctx context.Context, a auth.Actor, id string) (prev []byte, claimed bool, err error) {
	err = db.InTx(ctx, c.hub.pool, db.Scope{}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		n, err := q.ClaimWSDedupe(ctx, dbq.ClaimWSDedupeParams{AccountID: a.AccountID, MsgID: id})
		if err != nil || n == 1 {
			claimed = n == 1
			return err
		}
		prev, err = q.GetWSDedupe(ctx, dbq.GetWSDedupeParams{AccountID: a.AccountID, MsgID: id})
		if errors.Is(err, pgx.ErrNoRows) { // released or pruned meanwhile: a retry may run
			return nil
		}
		return err
	})
	return prev, claimed, err
}

// settle stores a final ack, or frees the claim after a non-final outcome
// (timeout, internal error) so a retry runs again.
func (c *conn) settle(ctx context.Context, a auth.Actor, id string, b []byte, final bool) {
	err := db.InTx(ctx, c.hub.pool, db.Scope{}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if final {
			return q.SetWSDedupeResult(ctx, dbq.SetWSDedupeResultParams{AccountID: a.AccountID, MsgID: id, Result: b})
		}
		return q.ReleaseWSDedupe(ctx, dbq.ReleaseWSDedupeParams{AccountID: a.AccountID, MsgID: id})
	})
	if err != nil {
		slog.ErrorContext(ctx, "realtime: dedupe settle", "err", err)
	}
}
