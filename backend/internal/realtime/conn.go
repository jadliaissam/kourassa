package realtime

import (
	"context"
	"encoding/json"
	"errors"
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
	hub    *Hub
	ws     *websocket.Conn
	token  string // the session cookie, to re-resolve the session
	ctx    context.Context
	cancel context.CancelFunc
	send   chan []byte

	mu      sync.Mutex
	act     auth.Actor
	checked time.Time // last session resolve
	closed  bool

	// Token bucket (readLoop only).
	tokens float64
	refill time.Time

	topics map[string]struct{} // guarded by hub.mu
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
// here: a cancelled Read makes the library close with its own code first.
// The close handshake ends readLoop, and Serve then cancels the rest.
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
			ctx, cancel := context.WithTimeout(c.ctx, c.hub.opts.WriteTimeout)
			err := c.ws.Write(ctx, websocket.MessageText, b)
			cancel()
			if err != nil {
				c.close(websocket.StatusGoingAway, "write failed")
				return
			}
		}
	}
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
			c.revalidate(c.ctx, false)
		}
	}
}

// revalidate re-resolves the session: an ended session closes the socket; a
// changed actor (org switch, membership loss) or force recomputes the topics.
// It reports whether the connection is still authorized.
func (c *conn) revalidate(ctx context.Context, force bool) bool {
	a, _, err := c.hub.authn.Resolve(ctx, c.token)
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
	topics, err := c.hub.topics(ctx, a)
	if err != nil {
		return true
	}
	if c.hub.setTopics(c, topics) {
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
		typ, b, err := c.ws.Read(c.ctx)
		if err != nil {
			if websocket.CloseStatus(err) == websocket.StatusMessageTooBig {
				c.close(websocket.StatusMessageTooBig, "message too big")
			}
			return
		}
		if typ != websocket.MessageText {
			c.fail("", "bad_message", "text frames only")
			continue
		}
		var m clientMsg
		if err := json.Unmarshal(b, &m); err != nil || m.ID == "" || len(m.ID) > maxMsgIDLen || m.Type == "" {
			c.fail(m.ID, "bad_message", "a message is {id, type, data} with an id of 1 to 64 characters")
			continue
		}
		if !c.allow() {
			c.fail(m.ID, "rate_limited", "too many messages")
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
		if prev, err := c.storedAck(ctx, a, m.ID); err == nil && prev != nil {
			c.enqueue(prev)
			return true
		}
	}
	var (
		data  json.RawMessage
		aerr  *AckError
		final = true
	)
	res, err := hd.Run(ctx, a, m.Data)
	if err != nil {
		aerr, final = errorOf(ctx, m.Type, err)
	} else if res != nil {
		if data, err = json.Marshal(res); err != nil {
			aerr, final = errorOf(ctx, m.Type, err)
		}
	}
	b := c.ack(m.ID, data, aerr)
	if hd.Dedupe && final {
		if stored, err := c.storeAck(ctx, a, m.ID, b); err == nil {
			b = stored // a concurrent duplicate's ack wins, so both agree
		}
	}
	c.enqueue(b)
	return true
}

func (c *conn) storedAck(ctx context.Context, a auth.Actor, id string) (b []byte, err error) {
	err = db.InTx(ctx, c.hub.pool, db.Scope{}, func(tx pgx.Tx) error {
		b, err = dbq.New(tx).GetWSDedupe(ctx, dbq.GetWSDedupeParams{AccountID: a.AccountID, MsgID: id})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return b, err
}

// storeAck records b and returns the ack stored for (account, id): b, or the
// one a concurrent duplicate stored first.
func (c *conn) storeAck(ctx context.Context, a auth.Actor, id string, b []byte) (out []byte, err error) {
	err = db.InTx(ctx, c.hub.pool, db.Scope{}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		n, err := q.PutWSDedupe(ctx, dbq.PutWSDedupeParams{AccountID: a.AccountID, MsgID: id, Result: b})
		if err != nil || n == 1 {
			out = b
			return err
		}
		out, err = q.GetWSDedupe(ctx, dbq.GetWSDedupeParams{AccountID: a.AccountID, MsgID: id})
		return err
	})
	return out, err
}
