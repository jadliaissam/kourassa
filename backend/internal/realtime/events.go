package realtime

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// Stored events (ROADMAP 2.5, M0-T18): only user:{id} and class:{id}
// topics have them. Everything else is ephemeral (Publish).

const (
	// ReplayWindow is how long events are kept for resume; older ones are
	// pruned (sweeper task events.prune) and a resume from before them gets
	// a resync.
	ReplayWindow = 7 * 24 * time.Hour
	// eventsChannel is the LISTEN/NOTIFY channel (migration 00011).
	eventsChannel = "events"
	// eventPage bounds one load of a topic's events.
	eventPage = 500
)

// IsStored reports whether a topic keeps events (user: and class: topics).
func IsStored(topic string) bool {
	return strings.HasPrefix(topic, "user:") || strings.HasPrefix(topic, "class:")
}

// Emit writes an event in tx, the transaction that makes the change, and
// returns its seq. The event goes out after the commit (one NOTIFY per
// transaction); a rollback drops it with the change. payload holds IDs and
// kinds only: the client refetches over REST.
func Emit(ctx context.Context, tx pgx.Tx, topic, typ string, payload any) (int64, error) {
	if !IsStored(topic) || strings.Contains(topic, ",") {
		return 0, fmt.Errorf("realtime: %q is not a stored-event topic", topic)
	}
	if payload == nil {
		payload = struct{}{}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return 0, fmt.Errorf("realtime: event payload: %w", err)
	}
	q := dbq.New(tx)
	seq, err := q.NextTopicSeq(ctx, topic)
	if err != nil {
		return 0, err
	}
	if err := q.InsertEvent(ctx, dbq.InsertEventParams{ID: db.NewID(), Topic: topic, Seq: seq, Type: typ, Payload: raw}); err != nil {
		return 0, err
	}
	// The topics of this transaction, each once: the payload of its NOTIFY.
	_, err = tx.Exec(ctx, `SELECT set_config('app.event_topics',
		CASE WHEN coalesce(current_setting('app.event_topics', true), '') = '' THEN $1::text
		     WHEN $1::text = ANY(string_to_array(current_setting('app.event_topics', true), ',')) THEN current_setting('app.event_topics', true)
		     ELSE current_setting('app.event_topics', true) || ',' || $1::text END, true)`, topic)
	return seq, err
}

// PruneEvents deletes events older than the replay window (sweeper task
// events.prune). Platform table: an empty scope suffices.
func (h *Hub) PruneEvents(ctx context.Context) error {
	return db.InTx(ctx, h.pool, db.Scope{}, func(tx pgx.Tx) error {
		_, err := dbq.New(tx).PruneEvents(ctx, h.now().Add(-ReplayWindow))
		return err
	})
}

// Connect opens the dedicated connection the listener LISTENs on.
type Connect func(ctx context.Context) (*pgx.Conn, error)

// Listen delivers stored events until ctx ends: it LISTENs on a dedicated
// connection and, per notification, catches up the named topics. After a
// (re)connect it catches up every subscribed topic, so events committed
// while it was not listening are not lost.
func (h *Hub) Listen(ctx context.Context, connect Connect) {
	backoff := 100 * time.Millisecond
	for ctx.Err() == nil {
		conn, err := connect(ctx)
		if err == nil {
			if _, err = conn.Exec(ctx, "LISTEN "+eventsChannel); err != nil {
				_ = conn.Close(context.WithoutCancel(ctx))
			}
		}
		if err != nil {
			if ctx.Err() == nil {
				slog.WarnContext(ctx, "realtime: listener cannot connect", "err", err, "retry_in", backoff.String())
			}
			select {
			case <-ctx.Done():
			case <-time.After(backoff):
			}
			backoff = min(2*backoff, 10*time.Second)
			continue
		}
		backoff = 100 * time.Millisecond
		h.catchUp(ctx, nil)
		for {
			n, err := conn.WaitForNotification(ctx)
			if err != nil {
				if ctx.Err() == nil {
					slog.WarnContext(ctx, "realtime: listener lost its connection; catching up after reconnect", "err", err)
				}
				break
			}
			var topics []string
			if n.Payload != "*" {
				topics = strings.Split(n.Payload, ",")
			}
			h.catchUp(ctx, topics)
		}
		_ = conn.Close(context.WithoutCancel(ctx))
	}
}

// catchUp delivers the new events of topics (nil: every subscribed stored
// topic) to their subscribers. A topic is loaded once, from the lowest seq
// any subscriber has; each connection takes the events past its own.
func (h *Hub) catchUp(ctx context.Context, topics []string) {
	h.mu.RLock()
	if topics == nil {
		for t := range h.byTopic {
			topics = append(topics, t)
		}
	}
	subs := map[string][]*conn{}
	for _, t := range topics {
		if !IsStored(t) {
			continue
		}
		for c := range h.byTopic[t] {
			subs[t] = append(subs[t], c)
		}
	}
	h.mu.RUnlock()
	for t, conns := range subs {
		from := int64(-1)
		for _, c := range conns {
			if s, ok := c.lastSeq(t); ok && (from < 0 || s < from) {
				from = s
			}
		}
		if from < 0 {
			continue // every subscriber is still starting; they read the seq themselves
		}
		for {
			evs, err := h.eventsAfter(ctx, t, from)
			if err != nil {
				slog.ErrorContext(ctx, "realtime: load events", "topic", t, "err", err)
				break
			}
			for _, c := range conns {
				c.deliverStored(t, evs)
			}
			if len(evs) < eventPage {
				break
			}
			from = evs[len(evs)-1].Seq
		}
	}
}

func (h *Hub) eventsAfter(ctx context.Context, topic string, after int64) (evs []dbq.EventsAfterRow, err error) {
	err = db.InTx(ctx, h.pool, db.Scope{}, func(tx pgx.Tx) error {
		evs, err = dbq.New(tx).EventsAfter(ctx, dbq.EventsAfterParams{Topic: topic, After: after, Lim: eventPage})
		return err
	})
	return evs, err
}

// lastSeqs reads the current seq of each stored topic (0: no event yet).
func (h *Hub) lastSeqs(ctx context.Context, topics []string) (map[string]int64, error) {
	out := map[string]int64{}
	var stored []string
	for _, t := range topics {
		if IsStored(t) {
			stored = append(stored, t)
			out[t] = 0
		}
	}
	if len(stored) == 0 {
		return out, nil
	}
	err := db.InTx(ctx, h.pool, db.Scope{}, func(tx pgx.Tx) error {
		rows, err := dbq.New(tx).TopicLastSeqs(ctx, stored)
		for _, r := range rows {
			out[r.Topic] = r.LastSeq
		}
		return err
	})
	return out, err
}

// subscribe sets the connection's topics and, for stored topics it did not
// have, starts it at the topic's current seq. seqMu is held throughout, so
// the listener (which reads lastSeq under seqMu) waits until the starting
// seq is known: an event committed meanwhile is delivered, not skipped.
func (c *conn) subscribe(ctx context.Context, topics []string) (changed bool, err error) {
	c.seqMu.Lock()
	defer c.seqMu.Unlock()
	changed = c.hub.setTopics(c, topics)
	keep := map[string]bool{}
	var fresh []string
	for _, t := range topics {
		keep[t] = true
		if _, ok := c.seqs[t]; !ok && IsStored(t) {
			fresh = append(fresh, t)
		}
	}
	for t := range c.seqs {
		if !keep[t] {
			delete(c.seqs, t)
		}
	}
	if len(fresh) == 0 {
		return changed, nil
	}
	cur, err := c.hub.lastSeqs(ctx, fresh)
	for t, s := range cur {
		c.seqs[t] = s
	}
	return changed, err
}

func (c *conn) lastSeq(topic string) (int64, bool) {
	c.seqMu.Lock()
	defer c.seqMu.Unlock()
	s, ok := c.seqs[topic]
	return s, ok
}

// deliverStored sends, in order, the events of evs past the connection's
// seq for topic. Events are contiguous per topic, so a hole means they were
// pruned: the client gets a resync.
func (c *conn) deliverStored(topic string, evs []dbq.EventsAfterRow) {
	c.seqMu.Lock()
	defer c.seqMu.Unlock()
	last, ok := c.seqs[topic]
	if !ok {
		return // no longer subscribed
	}
	for _, e := range evs {
		switch {
		case e.Seq <= last:
			continue
		case e.Seq > last+1:
			c.sendResync(topic, evs[len(evs)-1].Seq)
			c.seqs[topic] = evs[len(evs)-1].Seq
			return
		}
		c.sendEvent(topic, e)
		last = e.Seq
	}
	c.seqs[topic] = last
}

func (c *conn) sendEvent(topic string, e dbq.EventsAfterRow) {
	b, _ := json.Marshal(Envelope{V: ProtocolVersion, Type: e.Type, Topic: topic, Seq: e.Seq, ID: e.ID.String(), TS: e.CreatedAt.UTC(), Data: e.Payload})
	c.enqueue(b)
}

// sendResync tells the client to refetch topic over REST; it continues from seq.
func (c *conn) sendResync(topic string, seq int64) {
	c.sendEnvelope(Envelope{Type: "resync", Topic: topic, Seq: seq})
}

// resumeMsg is {type:"resume", topics:{topic: last_seq}}.
type resumeMsg struct {
	Topics map[string]int64 `json:"topics"`
}

// resume replays, per subscribed stored topic, the events after the client's
// last seq, or sends a resync when that seq is beyond the replay window (or
// ahead of the server, after a restore). Topics the connection is not
// subscribed to are ignored: the client cannot widen its topics.
func (c *conn) resume(ctx context.Context, id string, data json.RawMessage) {
	var m resumeMsg
	if err := json.Unmarshal(data, &m); err != nil {
		c.fail(id, "bad_message", "resume data is {topics: {topic: last_seq}}")
		return
	}
	var replayed int
	resync, ignored := []string{}, []string{}
	for topic, from := range m.Topics {
		if !c.isSubscribed(topic) || !IsStored(topic) || from < 0 {
			ignored = append(ignored, topic)
			continue
		}
		n, ok, err := c.replay(ctx, topic, from)
		if err != nil {
			e, _ := errorOf(ctx, "resume", err)
			c.fail(id, e.Code, e.Message)
			return
		}
		replayed += n
		if !ok {
			resync = append(resync, topic)
		}
	}
	data, _ = json.Marshal(map[string]any{"replayed": replayed, "resync": resync, "ignored": ignored})
	ok := true
	b, _ := json.Marshal(Envelope{V: ProtocolVersion, Type: "ack", ID: id, OK: &ok, Data: data, TS: c.hub.now().UTC()})
	c.enqueue(b)
}

// replay moves the connection to from and sends what follows; ok=false means
// a resync was sent instead.
func (c *conn) replay(ctx context.Context, topic string, from int64) (n int, ok bool, err error) {
	c.seqMu.Lock()
	defer c.seqMu.Unlock()
	if _, sub := c.seqs[topic]; !sub {
		return 0, true, nil
	}
	var first, current int64
	err = db.InTx(ctx, c.hub.pool, db.Scope{}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if first, err = q.TopicFirstSeq(ctx, topic); err != nil {
			return err
		}
		rows, err := q.TopicLastSeqs(ctx, []string{topic})
		if len(rows) == 1 {
			current = rows[0].LastSeq
		}
		return err
	})
	if err != nil {
		return 0, false, err
	}
	// Beyond the window: events after from were pruned (or there is none left
	// though the topic moved on), or the client is ahead of the server.
	if from > current || (from < current && (first == 0 || first > from+1)) {
		c.sendResync(topic, current)
		c.seqs[topic] = current
		return 0, false, nil
	}
	last := from
	for {
		var evs []dbq.EventsAfterRow
		if err := db.InTx(ctx, c.hub.pool, db.Scope{}, func(tx pgx.Tx) error {
			evs, err = dbq.New(tx).EventsAfter(ctx, dbq.EventsAfterParams{Topic: topic, After: last, Lim: eventPage})
			return err
		}); err != nil {
			return n, false, err
		}
		for _, e := range evs {
			c.sendEvent(topic, e)
			last = e.Seq
			n++
		}
		if len(evs) < eventPage {
			break
		}
	}
	c.seqs[topic] = last
	return n, true, nil
}

func (c *conn) isSubscribed(topic string) bool {
	c.hub.mu.RLock()
	defer c.hub.mu.RUnlock()
	_, ok := c.topics[topic]
	return ok
}
