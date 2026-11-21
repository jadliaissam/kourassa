package realtime

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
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
	// maxPending bounds the events a connection holds for one topic; past
	// it the connection reads the topic from the database at its own pace.
	maxPending = 256
)

// IsStored reports whether a topic keeps events (user: and class: topics).
func IsStored(topic string) bool {
	return strings.HasPrefix(topic, "user:") || strings.HasPrefix(topic, "class:")
}

// Emit writes an event in tx, the transaction that makes the change, and
// returns its seq. The event goes out after the commit (one NOTIFY per
// transaction); a rollback drops it with the change. payload holds IDs and
// kinds only: the client refetches over REST.
//
// Emit locks the topic's topic_seq row until the commit: emit last in the
// transaction, and when one transaction emits to several topics, in sorted
// topic order, or two transactions can deadlock on each other's topics.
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

// EmitEach writes one event of type typ with the same payload on each of
// topics, through q (bound to the transaction that makes the change), in a
// constant number of statements however many topics there are: one
// set-based insert that takes the topic_seq rows in sorted order, and the
// NOTIFY's topic list. Same rules as Emit: emit last in the transaction;
// payload holds IDs and kinds only. No topics: nothing.
func EmitEach(ctx context.Context, q *dbq.Queries, topics []string, typ string, payload any) error {
	if len(topics) == 0 {
		return nil
	}
	sorted := slices.Clone(topics)
	slices.Sort(sorted)
	sorted = slices.Compact(sorted)
	for _, t := range sorted {
		if !IsStored(t) || strings.Contains(t, ",") {
			return fmt.Errorf("realtime: %q is not a stored-event topic", t)
		}
	}
	if payload == nil {
		payload = struct{}{}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("realtime: event payload: %w", err)
	}
	// The topic_seq rows are locked in topic order because InsertEventEach
	// inserts them from a SELECT ... ORDER BY: Postgres feeds an INSERT ...
	// SELECT's rows in the order of its ORDER BY, which the SQL standard does
	// not promise. TestEmitEachConcurrent checks it holds (no deadlock, no
	// gap) for transactions that share topics.
	ids := make([]uuid.UUID, len(sorted))
	for i := range ids {
		ids[i] = db.NewID()
	}
	rows, err := q.InsertEventEach(ctx, dbq.InsertEventEachParams{Type: typ, Payload: raw, Topics: sorted, Ids: ids})
	if err != nil {
		return err
	}
	if len(rows) != len(sorted) {
		return fmt.Errorf("realtime: %d events written for %d topics", len(rows), len(sorted))
	}
	return q.AddEventTopics(ctx, sorted)
}

// LockTopics takes the topic_seq rows of topics in sorted order and holds them
// until the commit. A transaction that must emit to many topics with
// payloads that differ (one Emit per recipient) calls it first, so every row
// it will emit to is already locked in the order EmitEach uses: it can
// neither deadlock with another transaction on overlapping topics nor be the
// cause of one. Same topic rules as Emit.
func LockTopics(ctx context.Context, q *dbq.Queries, topics []string) error {
	sorted := slices.Clone(topics)
	slices.Sort(sorted)
	sorted = slices.Compact(sorted)
	if len(sorted) == 0 {
		return nil
	}
	for _, t := range sorted {
		if !IsStored(t) || strings.Contains(t, ",") {
			return fmt.Errorf("realtime: %q is not a stored-event topic", t)
		}
	}
	return q.LockTopicSeqs(ctx, sorted)
}

// PruneEvents deletes events older than the replay window (sweeper task
// events.prune). Platform table: an empty scope suffices.
func (h *Hub) PruneEvents(ctx context.Context) error {
	return db.InTx(ctx, h.pool, db.Scope{}, func(tx pgx.Tx) error {
		_, err := dbq.New(tx).PruneEvents(ctx, h.now().Add(-ReplayWindow))
		return err
	})
}

// event is a stored event as the hub loads it.
type event = dbq.EventsAfterRow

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

// catchUp hands the new events of topics (nil: every subscribed stored
// topic) to their subscribers. A topic is loaded once, from the lowest seq
// any subscriber has; each connection takes the events past its own. It
// never blocks on a connection: each one's pump sends at the socket's pace.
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
			if s, ok := c.position(t); ok && (from < 0 || s < from) {
				from = s
			}
		}
		if from < 0 { // every subscriber is starting or reading on its own
			for _, c := range conns {
				c.refetch(t)
			}
			continue
		}
		for {
			evs, err := h.eventsAfter(ctx, t, from)
			if err != nil {
				// Not lost: each subscriber reads the topic itself, with retries.
				slog.ErrorContext(ctx, "realtime: load events", "topic", t, "err", err)
				for _, c := range conns {
					c.refetch(t)
				}
				break
			}
			for _, c := range conns {
				c.offer(t, from, evs)
			}
			if len(evs) < eventPage {
				break
			}
			from = evs[len(evs)-1].Seq
		}
	}
}

func (h *Hub) eventsAfter(ctx context.Context, topic string, after int64) (evs []event, err error) {
	err = db.InTx(ctx, h.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) error {
		evs, err = dbq.New(tx).EventsAfter(ctx, dbq.EventsAfterParams{Topic: topic, After: after, Lim: eventPage})
		return err
	})
	return evs, err
}

// lastSeqs reads the current seq of each topic (0: no event yet).
func (h *Hub) lastSeqs(ctx context.Context, topics []string) (map[string]int64, error) {
	out := map[string]int64{}
	err := db.InTx(ctx, h.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) error {
		rows, err := dbq.New(tx).TopicLastSeqs(ctx, topics)
		for _, r := range rows {
			out[r.Topic] = r.LastSeq
		}
		return err
	})
	return out, err
}

// topicState is a connection's position in one stored topic, guarded by
// conn.seqMu. Events up to seq are sent or in pending, which the pump sends
// next, after a resync at resyncSeq when resync is set.
type topicState struct {
	seq       int64
	ready     bool // seq is known (subscribe has read the topic's seq)
	pending   []event
	resync    bool
	resyncSeq int64
	fetch     bool // the pump reads the events past seq from the database
	again     bool // a notification came while not ready or while fetching
	gen       int  // bumped by resume: a fetch started before it is dropped
}

// take appends the events of evs past seq. Events are contiguous per topic,
// so a hole means they were pruned: the client gets a resync.
func (ts *topicState) take(evs []event) {
	for _, e := range evs {
		switch {
		case e.Seq <= ts.seq:
			continue
		case e.Seq > ts.seq+1:
			ts.pending = nil
			ts.resync, ts.resyncSeq = true, e.Seq-1
		}
		ts.pending = append(ts.pending, e)
		ts.seq = e.Seq
	}
}

// subscribe sets the connection's topics. A stored topic it did not have
// starts at the topic's current seq, read after the connection is listed as
// a subscriber: a notification that comes before the seq is known makes the
// pump read the topic, so a concurrent event is delivered, not skipped. On
// error the new topics stay unready; the caller closes the connection.
func (c *conn) subscribe(ctx context.Context, topics []string) (changed bool, err error) {
	keep := map[string]bool{}
	var fresh []string
	c.seqMu.Lock()
	changed = c.hub.setTopics(c, topics)
	for _, t := range topics {
		keep[t] = true
		if _, ok := c.seqs[t]; !ok && IsStored(t) {
			c.seqs[t] = &topicState{}
			fresh = append(fresh, t)
		}
	}
	for t := range c.seqs {
		if !keep[t] {
			delete(c.seqs, t)
		}
	}
	c.seqMu.Unlock()
	if len(fresh) == 0 {
		return changed, nil
	}
	cur, err := c.hub.lastSeqs(ctx, fresh)
	if err != nil {
		return changed, err
	}
	c.seqMu.Lock()
	defer c.seqMu.Unlock()
	for _, t := range fresh {
		if ts := c.seqs[t]; ts != nil && !ts.ready {
			ts.seq, ts.ready = cur[t], true
			if ts.again {
				ts.again, ts.fetch = false, true
				c.wakeLocked()
			}
		}
	}
	return changed, nil
}

// position is the seq the listener loads topic from for this connection;
// false while it is starting or reading the topic itself.
func (c *conn) position(topic string) (int64, bool) {
	c.seqMu.Lock()
	defer c.seqMu.Unlock()
	ts := c.seqs[topic]
	if ts == nil || !ts.ready || ts.fetch {
		return 0, false
	}
	return ts.seq, true
}

// offer hands the connection a page of topic's events loaded after after.
func (c *conn) offer(topic string, after int64, evs []event) {
	c.seqMu.Lock()
	defer c.seqMu.Unlock()
	ts := c.seqs[topic]
	switch {
	case ts == nil:
		return // no longer subscribed
	case !ts.ready || ts.fetch:
		ts.again = true
		return
	case ts.seq < after:
		ts.fetch = true // the page starts past this connection
	default:
		ts.take(evs)
		if len(ts.pending) > maxPending {
			// A burst: read it from the database at the socket's pace.
			ts.seq, ts.pending, ts.fetch = ts.pending[0].Seq-1, nil, true
		}
	}
	c.wakeLocked()
}

// refetch makes the connection read topic from the database itself.
func (c *conn) refetch(topic string) {
	c.seqMu.Lock()
	defer c.seqMu.Unlock()
	ts := c.seqs[topic]
	switch {
	case ts == nil:
		return
	case !ts.ready || ts.fetch:
		ts.again = true
		return
	}
	ts.fetch = true
	c.wakeLocked()
}

func (c *conn) wakeLocked() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// pump sends the connection's stored events and resume acks, in order and
// at the socket's pace (writeLoop takes them from c.stored), and reads from
// the database the topics the listener could not hand over.
func (c *conn) pump() {
	backoff := 100 * time.Millisecond
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-c.wake:
		}
		for {
			more, err := c.pumpOnce()
			if err != nil {
				if c.ctx.Err() != nil {
					return
				}
				slog.WarnContext(c.ctx, "realtime: read events", "err", err, "retry_in", backoff.String())
				select {
				case <-c.ctx.Done():
					return
				case <-time.After(backoff):
				}
				backoff = min(2*backoff, 10*time.Second)
				continue
			}
			backoff = 100 * time.Millisecond
			if !more {
				break
			}
		}
	}
}

type outEvent struct {
	topic  string
	resync bool
	e      event
}

// pumpOnce sends what is queued, then reads one page of one topic that
// needs it; more reports that there may be more to do.
func (c *conn) pumpOnce() (more bool, err error) {
	c.seqMu.Lock()
	outbox := c.outbox
	c.outbox = nil
	var out []outEvent
	var topic string
	var from int64
	var gen int
	for t, ts := range c.seqs {
		if ts.resync {
			out = append(out, outEvent{topic: t, resync: true, e: event{Seq: ts.resyncSeq}})
			ts.resync = false
		}
		for _, e := range ts.pending {
			out = append(out, outEvent{topic: t, e: e})
		}
		ts.pending = nil
		if ts.fetch && topic == "" {
			topic, from, gen = t, ts.seq, ts.gen
		}
	}
	c.seqMu.Unlock()

	for _, b := range outbox {
		if !c.sendStored(b) {
			return false, nil
		}
	}
	resubscribe := false
	own := UserTopic(c.actor().AccountID)
	for _, o := range out {
		var b []byte
		if !o.resync && o.e.Type == MembershipChanged && o.topic == own {
			resubscribe = true
		}
		if o.resync {
			b, _ = json.Marshal(Envelope{V: ProtocolVersion, Type: "resync", Topic: o.topic, Seq: o.e.Seq, TS: c.hub.now().UTC()})
		} else {
			b, _ = json.Marshal(Envelope{V: ProtocolVersion, Type: o.e.Type, Topic: o.topic, Seq: o.e.Seq, ID: o.e.ID.String(), TS: o.e.CreatedAt.UTC(), Data: o.e.Payload})
		}
		if !c.sendStored(b) {
			return false, nil
		}
	}
	if resubscribe {
		// After the event went out; not on the pump goroutine, which a
		// resubscription waits on.
		go func() {
			ctx, cancel := context.WithTimeout(c.ctx, c.hub.opts.HandlerTimeout)
			defer cancel()
			c.revalidate(ctx, true)
		}()
	}
	if topic == "" {
		return false, nil
	}

	evs, err := c.hub.eventsAfter(c.ctx, topic, from)
	if err != nil {
		return true, err
	}
	c.seqMu.Lock()
	defer c.seqMu.Unlock()
	ts := c.seqs[topic]
	if ts == nil || ts.gen != gen || !ts.fetch || ts.seq != from {
		return true, nil // unsubscribed or resumed meanwhile
	}
	ts.take(evs)
	if len(evs) < eventPage {
		if ts.again {
			ts.again = false // a notification came during the read: read again
		} else {
			ts.fetch = false
		}
	}
	return true, nil
}

// sendStored blocks until writeLoop takes b; false once the connection ends.
func (c *conn) sendStored(b []byte) bool {
	select {
	case c.stored <- b:
		return true
	case <-c.ctx.Done():
		return false
	}
}

// resumeMsg is {type:"resume", topics:{topic: last_seq}}.
type resumeMsg struct {
	Topics map[string]int64 `json:"topics"`
}

// resume moves each subscribed stored topic back to the client's last seq,
// or, when that seq is beyond the replay window (or ahead of the server,
// after a restore), to the current seq with a resync. The ack goes first;
// then the pump sends the events past each last seq, in order. Topics the
// connection is not subscribed to are ignored: the client cannot widen its
// topics.
func (c *conn) resume(ctx context.Context, id string, data json.RawMessage) {
	var m resumeMsg
	if err := json.Unmarshal(data, &m); err != nil {
		c.fail(id, "bad_message", "resume data is {topics: {topic: last_seq}}")
		return
	}
	type move struct {
		topic  string
		seq    int64
		resync bool
	}
	var moves []move
	resync, ignored := []string{}, []string{}
	for topic, from := range m.Topics {
		if !c.isSubscribed(topic) || !IsStored(topic) || from < 0 {
			ignored = append(ignored, topic)
			continue
		}
		first, current, err := c.hub.topicBounds(ctx, topic)
		if err != nil {
			e, _ := errorOf(ctx, "resume", err)
			c.fail(id, e.Code, e.Message)
			return
		}
		// Beyond the window: events after from were pruned (or none is left
		// though the topic moved on), or the client is ahead of the server.
		if from > current || (from < current && (first == 0 || first > from+1)) {
			moves = append(moves, move{topic, current, true})
			resync = append(resync, topic)
			continue
		}
		moves = append(moves, move{topic, from, false})
	}
	slices.Sort(resync)
	slices.Sort(ignored)
	data, _ = json.Marshal(map[string]any{"resync": resync, "ignored": ignored})
	ok := true
	ack, _ := json.Marshal(Envelope{V: ProtocolVersion, Type: "ack", ID: id, OK: &ok, Data: data, TS: c.hub.now().UTC()})

	c.seqMu.Lock()
	defer c.seqMu.Unlock()
	for _, mv := range moves {
		ts := c.seqs[mv.topic]
		if ts == nil {
			continue // unsubscribed meanwhile
		}
		// The pump reads from the new seq: events past it (also any that
		// committed while the bounds were read) follow the ack in order.
		ts.gen++
		ts.seq, ts.ready, ts.pending, ts.again, ts.fetch = mv.seq, true, nil, false, true
		ts.resync, ts.resyncSeq = mv.resync, mv.seq
	}
	c.outbox = append(c.outbox, ack)
	c.wakeLocked()
}

// topicBounds reads the oldest stored seq (0: none) and the current seq.
func (h *Hub) topicBounds(ctx context.Context, topic string) (first, current int64, err error) {
	err = db.InTx(ctx, h.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) error {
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
	return first, current, err
}

func (c *conn) isSubscribed(topic string) bool {
	c.hub.mu.RLock()
	defer c.hub.mu.RUnlock()
	_, ok := c.topics[topic]
	return ok
}
