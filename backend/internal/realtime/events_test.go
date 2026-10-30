package realtime_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// emit writes events in one transaction, as a service would.
func (f fixture) emit(t *testing.T, events ...[2]string) {
	t.Helper()
	if err := db.InTx(context.Background(), f.api, db.Scope{}, func(tx pgx.Tx) error {
		for _, e := range events {
			if _, err := realtime.Emit(context.Background(), tx, e[0], e[1], map[string]string{"id": "x"}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) connectConfig(ctx context.Context) (*pgx.Conn, error) {
	return pgx.ConnectConfig(ctx, f.api.Config().ConnConfig.Copy())
}

// listen runs the hub's listener until the test ends.
func (f fixture) listen(t *testing.T, connect realtime.Connect) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { f.hub.Listen(ctx, connect); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
}

// readStored reads messages until n stored events (or resyncs) arrived and
// returns them as "type@topic#seq".
func readStored(t *testing.T, ws *websocket.Conn, n int) []string {
	t.Helper()
	var got []string
	for len(got) < n {
		e := read(t, ws)
		if e.Seq == 0 && e.Type != "resync" {
			continue // acks, subscribed
		}
		got = append(got, e.Type+"@"+e.Topic+"#"+itoa(e.Seq))
	}
	return got
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

func TestEmitNotifiesOncePerTransaction(t *testing.T) {
	f := newFixture(t, nil, realtime.Options{}, nil)
	ctx := context.Background()
	l, err := f.connectConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close(ctx)
	if _, err := l.Exec(ctx, "LISTEN events"); err != nil {
		t.Fatal(err)
	}
	a, b := realtime.UserTopic(f.world.A.Professor.ID), "class:c1"
	f.emit(t, [2]string{a, "x.one"}, [2]string{b, "x.two"}, [2]string{a, "x.three"})

	wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	n, err := l.WaitForNotification(wctx)
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Split(n.Payload, ","); !slices.Equal(got, []string{a, b}) {
		t.Errorf("payload %q, want each topic once", n.Payload)
	}
	wctx, cancel = context.WithTimeout(ctx, 300*time.Millisecond)
	if n, err := l.WaitForNotification(wctx); err == nil {
		t.Errorf("a second notification for the same transaction: %q", n.Payload)
	}
	cancel()
	var seqs []int64
	rows, _ := f.owner.Query(ctx, `SELECT seq FROM events WHERE topic = $1 ORDER BY seq`, a)
	for rows.Next() {
		var s int64
		_ = rows.Scan(&s)
		seqs = append(seqs, s)
	}
	if !slices.Equal(seqs, []int64{1, 2}) {
		t.Errorf("seqs of %s: %v", a, seqs)
	}

	// A rollback drops the event and its notification with the change.
	_ = db.InTx(ctx, f.api, db.Scope{}, func(tx pgx.Tx) error {
		if _, err := realtime.Emit(ctx, tx, a, "x.lost", nil); err != nil {
			t.Fatal(err)
		}
		return errors.New("rollback")
	})
	wctx, cancel = context.WithTimeout(ctx, 300*time.Millisecond)
	if n, err := l.WaitForNotification(wctx); err == nil {
		t.Errorf("a rolled-back event was announced: %q", n.Payload)
	}
	cancel()
	if err := db.InTx(ctx, f.api, db.Scope{}, func(tx pgx.Tx) error {
		_, err := realtime.Emit(ctx, tx, "session:s1", "x", nil)
		return err
	}); err == nil {
		t.Error("an ephemeral topic got a stored event")
	}
}

func TestLiveDeliveryInOrder(t *testing.T) {
	f := newFixture(t, nil, realtime.Options{}, nil)
	f.listen(t, f.connectConfig)
	a := f.connect(t, f.world.ProfA)
	b := f.connect(t, f.world.ProfB)
	topic := realtime.UserTopic(f.world.A.Professor.ID)
	f.emit(t, [2]string{topic, "x.one"}, [2]string{topic, "x.two"})
	f.emit(t, [2]string{topic, "x.three"})
	want := []string{"x.one@" + topic + "#1", "x.two@" + topic + "#2", "x.three@" + topic + "#3"}
	if got := readStored(t, a, 3); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if e, err := tryRead(b, 300*time.Millisecond); err == nil {
		t.Errorf("B received A's event: %+v", e)
	}
}

func TestResume(t *testing.T) {
	f := newFixture(t, nil, realtime.Options{}, nil)
	f.listen(t, f.connectConfig)
	topic := realtime.UserTopic(f.world.A.Professor.ID)
	ws := f.connect(t, f.world.ProfA)
	f.emit(t, [2]string{topic, "x.a"}, [2]string{topic, "x.b"})
	readStored(t, ws, 2)
	_ = ws.Close(websocket.StatusNormalClosure, "")

	// Offline: two more events.
	f.emit(t, [2]string{topic, "x.c"})
	f.emit(t, [2]string{topic, "x.d"})

	ws = f.connect(t, f.world.ProfA)
	other := realtime.UserTopic(f.world.B.Professor.ID)
	send(t, ws, "r1", "resume", map[string]any{"topics": map[string]int64{topic: 2, other: 0}})
	// The ack first, then the replay.
	e := read(t, ws)
	var d struct {
		Resync  []string
		Ignored []string
	}
	_ = json.Unmarshal(e.Data, &d)
	if e.Type != "ack" || e.ID != "r1" || len(d.Resync) != 0 || !slices.Equal(d.Ignored, []string{other}) {
		t.Errorf("resume ack: %+v %s", e, e.Data)
	}
	if got := readStored(t, ws, 2); !slices.Equal(got, []string{"x.c@" + topic + "#3", "x.d@" + topic + "#4"}) {
		t.Errorf("replay: %v", got)
	}
	// Live events continue after the replayed ones, without repeats.
	f.emit(t, [2]string{topic, "x.e"})
	if got := readStored(t, ws, 1); !slices.Equal(got, []string{"x.e@" + topic + "#5"}) {
		t.Errorf("after resume: %v", got)
	}
}

// A resume from before the oldest stored event (pruned: beyond the replay
// window), or from ahead of the server, gets a resync and continues from
// the current seq.
func TestResumeGapGetsResync(t *testing.T) {
	f := newFixture(t, nil, realtime.Options{}, nil)
	f.listen(t, f.connectConfig)
	topic := realtime.UserTopic(f.world.A.Professor.ID)
	for range 5 {
		f.emit(t, [2]string{topic, "x"})
	}
	if _, err := f.owner.Exec(context.Background(), `DELETE FROM events WHERE topic = $1 AND seq <= 3`, topic); err != nil {
		t.Fatal(err)
	}
	ws := f.connect(t, f.world.ProfA)
	for _, tc := range []struct {
		from int64
		want []string
	}{
		{1, []string{"resync@" + topic + "#5"}},
		{99, []string{"resync@" + topic + "#5"}},
		{3, []string{"x@" + topic + "#4", "x@" + topic + "#5"}},
	} {
		send(t, ws, "g"+itoa(tc.from), "resume", map[string]any{"topics": map[string]int64{topic: tc.from}})
		if e := read(t, ws); e.Type != "ack" {
			t.Fatalf("resume from %d: want the ack first, got %+v", tc.from, e)
		}
		if got := readStored(t, ws, len(tc.want)); !slices.Equal(got, tc.want) {
			t.Errorf("resume from %d: %v, want %v", tc.from, got, tc.want)
		}
	}
}

// Events committed while the listener is down are delivered once it has
// reconnected: it catches up every subscribed topic.
func TestNoLostEventsAcrossListenerRestart(t *testing.T) {
	f := newFixture(t, nil, realtime.Options{}, nil)
	var connects atomic.Int32
	gate := make(chan struct{})
	f.listen(t, func(ctx context.Context) (*pgx.Conn, error) {
		if connects.Add(1) > 1 {
			select {
			case <-gate:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return f.connectConfig(ctx)
	})
	topic := realtime.UserTopic(f.world.A.Professor.ID)
	ws := f.connect(t, f.world.ProfA)
	f.emit(t, [2]string{topic, "x.before"})
	readStored(t, ws, 1)

	ctx := context.Background()
	if _, err := f.owner.Exec(ctx, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity
		WHERE datname = current_database() AND query = 'LISTEN events' AND pid <> pg_backend_pid()`); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return connects.Load() > 1 }) // down, waiting at the gate
	f.emit(t, [2]string{topic, "x.during1"})
	f.emit(t, [2]string{topic, "x.during2"})
	close(gate)
	if got := readStored(t, ws, 2); !slices.Equal(got, []string{"x.during1@" + topic + "#2", "x.during2@" + topic + "#3"}) {
		t.Errorf("after the restart: %v", got)
	}
}

// More events than the send queue holds, live (one transaction) or replayed
// (offline), arrive in order without closing the socket.
func TestBurstsLargerThanTheSendQueue(t *testing.T) {
	f := newFixture(t, nil, realtime.Options{SendQueue: 8}, nil)
	f.listen(t, f.connectConfig)
	topic := realtime.UserTopic(f.world.A.Professor.ID)
	ws := f.connect(t, f.world.ProfA)
	burst := func(n int) {
		events := make([][2]string, n)
		for i := range events {
			events[i] = [2]string{topic, "x"}
		}
		f.emit(t, events...)
	}
	want := func(from, to int64) []string {
		var w []string
		for s := from; s <= to; s++ {
			w = append(w, "x@"+topic+"#"+itoa(s))
		}
		return w
	}
	burst(700) // past maxPending and past one page
	if got := readStored(t, ws, 700); !slices.Equal(got, want(1, 700)) {
		t.Fatalf("live burst: %d events, first %v", len(got), got[:min(3, len(got))])
	}
	_ = ws.Close(websocket.StatusNormalClosure, "")

	burst(600)
	ws = f.connect(t, f.world.ProfA)
	send(t, ws, "r", "resume", map[string]any{"topics": map[string]int64{topic: 700}})
	if got := readStored(t, ws, 600); !slices.Equal(got, want(701, 1300)) {
		t.Fatalf("replay: %d events, first %v", len(got), got[:min(3, len(got))])
	}
}

// Concurrent transactions on one topic reach a subscriber in seq order, none
// skipped.
func TestConcurrentEmittersInOrder(t *testing.T) {
	f := newFixture(t, nil, realtime.Options{}, nil)
	f.listen(t, f.connectConfig)
	topic := realtime.UserTopic(f.world.A.Professor.ID)
	ws := f.connect(t, f.world.ProfA)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 25 {
				f.emit(t, [2]string{topic, "x"})
			}
		})
	}
	got := readStored(t, ws, 200)
	wg.Wait()
	for i, g := range got {
		if w := "x@" + topic + "#" + itoa(int64(i+1)); g != w {
			t.Fatalf("event %d: %s, want %s", i, g, w)
		}
	}
}

// Events pruned before the listener delivered them leave a hole: the
// subscriber gets a resync, then the events after it.
func TestLiveHoleGetsResync(t *testing.T) {
	f := newFixture(t, nil, realtime.Options{}, nil)
	var connects atomic.Int32
	gate := make(chan struct{})
	f.listen(t, func(ctx context.Context) (*pgx.Conn, error) {
		if connects.Add(1) > 1 {
			select {
			case <-gate:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return f.connectConfig(ctx)
	})
	topic := realtime.UserTopic(f.world.A.Professor.ID)
	ws := f.connect(t, f.world.ProfA)
	f.emit(t, [2]string{topic, "x"})
	readStored(t, ws, 1)
	ctx := context.Background()
	if _, err := f.owner.Exec(ctx, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity
		WHERE datname = current_database() AND query = 'LISTEN events' AND pid <> pg_backend_pid()`); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return connects.Load() > 1 })
	for range 3 {
		f.emit(t, [2]string{topic, "x"})
	}
	if _, err := f.owner.Exec(ctx, `DELETE FROM events WHERE topic = $1 AND seq IN (2, 3)`, topic); err != nil {
		t.Fatal(err)
	}
	close(gate)
	if got := readStored(t, ws, 2); !slices.Equal(got, []string{"resync@" + topic + "#3", "x@" + topic + "#4"}) {
		t.Errorf("after the hole: %v", got)
	}
}

// A transaction whose topic list does not fit a notification announces "*":
// subscribers still get their events.
func TestOversizedNotificationCatchesUpAll(t *testing.T) {
	f := newFixture(t, nil, realtime.Options{}, nil)
	f.listen(t, f.connectConfig)
	topic := realtime.UserTopic(f.world.A.Professor.ID)
	ws := f.connect(t, f.world.ProfA)
	events := [][2]string{}
	for i := range 250 {
		events = append(events, [2]string{"class:" + strings.Repeat("c", 30) + itoa(int64(i)), "x"})
	}
	events = append(events, [2]string{topic, "x.mine"})
	f.emit(t, events...)
	if got := readStored(t, ws, 1); !slices.Equal(got, []string{"x.mine@" + topic + "#1"}) {
		t.Errorf("got %v", got)
	}
}

func TestPruneEvents(t *testing.T) {
	f := newFixture(t, nil, realtime.Options{}, nil)
	ctx := context.Background()
	topic := realtime.UserTopic(f.world.A.Professor.ID)
	f.emit(t, [2]string{topic, "x.old"}, [2]string{topic, "x.new"})
	if _, err := f.owner.Exec(ctx, `UPDATE events SET created_at = now() - interval '8 days' WHERE seq = 1 AND topic = $1`, topic); err != nil {
		t.Fatal(err)
	}
	if err := f.hub.PruneEvents(ctx); err != nil {
		t.Fatal(err)
	}
	var left, last int64
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM events WHERE topic = $1`, topic).Scan(&left)
	_ = f.owner.QueryRow(ctx, `SELECT last_seq FROM topic_seq WHERE topic = $1`, topic).Scan(&last)
	if left != 1 || last != 2 {
		t.Errorf("after prune: %d events, last_seq %d; want 1 and 2", left, last)
	}
}
