package chat_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/chat"
	"github.com/jadliaissam/kourassa/backend/internal/db"
)

// TestChatSameClientIDConcurrent: parallel sends of one client_id store one
// message and one event, and every reply carries its id (one 201).
func TestChatSameClientIDConcurrent(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	const n = 10
	var (
		wg      sync.WaitGroup
		created atomic.Int32
		mu      sync.Mutex
		ids     = map[uuid.UUID]int{}
	)
	for range n {
		wg.Go(func() {
			rec := f.post(c.channel, "same-1", "Bonjour", c.amalC)
			if rec.Code == http.StatusCreated {
				created.Add(1)
			} else if rec.Code != http.StatusOK {
				t.Errorf("send: %d %s", rec.Code, rec.Body)
				return
			}
			var v struct{ Message chat.Message }
			_ = json.Unmarshal(rec.Body.Bytes(), &v)
			mu.Lock()
			ids[v.Message.ID]++
			mu.Unlock()
		})
	}
	wg.Wait()
	if created.Load() != 1 || len(ids) != 1 {
		t.Errorf("%d created, ids %v", created.Load(), ids)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_messages`); n != 1 {
		t.Errorf("rows: %d", n)
	}
	if n := f.events(t, c.class, chat.EventMessage); n != 1 {
		t.Errorf("events: %d", n)
	}
}

// TestChatClientIDTwoChannelsConcurrent: one client_id sent into two
// channels at once: one 201, one 409 client_id_reused.
func TestChatClientIDTwoChannelsConcurrent(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES (gen_random_uuid(), $1, $2, $3, 'active')`, f.w.A.Org.ID, c.other, c.amal)
	other := f.turn(t, c.other, true)
	for round := range 5 {
		cid := fmt.Sprintf("both-%d", round)
		codes := make([]int, 2)
		var wg sync.WaitGroup
		for i, ch := range []uuid.UUID{c.channel, other} {
			wg.Go(func() {
				rec := f.post(ch, cid, "Bonjour", c.amalC)
				codes[i] = rec.Code
				if rec.Code == http.StatusConflict && errCode(rec) != "client_id_reused" {
					t.Errorf("409: %s", rec.Body)
				}
			})
		}
		wg.Wait()
		slices.Sort(codes)
		if codes[0] != http.StatusCreated || codes[1] != http.StatusConflict {
			t.Errorf("round %d: %v", round, codes)
		}
		if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE client_id = $1`, cid); n != 1 {
			t.Errorf("round %d: %d rows", round, n)
		}
	}
}

// TestChatAfterSkipsNothing: three writers send at once while a reader
// follows the channel with ?after= its last id; the reader ends with every
// message, in id order, none skipped.
func TestChatAfterSkipsNothing(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		sent []uuid.UUID
	)
	for _, who := range []*http.Cookie{c.amalC, c.badrC, f.w.ProfA} {
		wg.Go(func() {
			for i := range 8 {
				rec := f.post(c.channel, fmt.Sprintf("p-%s-%d", uuid.NewString()[:8], i), "x", who)
				var v struct{ Message chat.Message }
				if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
					t.Errorf("send: %d %s", rec.Code, rec.Body)
					return
				}
				mu.Lock()
				sent = append(sent, v.Message.ID)
				mu.Unlock()
			}
		})
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	var (
		seen []uuid.UUID
		last = uuid.Nil
	)
	read := func() {
		for {
			p := pageOf(t, f.do("GET", msgsPath(c.channel)+"?after="+last.String(), "", c.badrC))
			for _, m := range p.Messages {
				seen = append(seen, m.ID)
				last = m.ID
			}
			if !p.More {
				return
			}
		}
	}
	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
		}
		read()
	}
	read()
	if !slices.IsSortedFunc(seen, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) }) {
		t.Error("pages out of order")
	}
	slices.SortFunc(sent, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	if !slices.Equal(seen, sent) {
		t.Errorf("the reader saw %d of %d messages (or others)", len(seen), len(sent))
	}
}

// TestChatDMChannelRefused: a DM channel (M8-T02) is 404 on every route
// and tells nothing on the class topic.
func TestChatDMChannelRefused(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	var member uuid.UUID
	if err := f.owner.QueryRow(t.Context(), `SELECT id FROM class_members WHERE class_id = $1 AND account_id = $2`, c.class, c.amal).Scan(&member); err != nil {
		t.Fatal(err)
	}
	dm, msg := db.NewID(), db.NewID()
	f.exec(t, `INSERT INTO chat_channels (id, org_id, class_id, kind, member_id) VALUES ($1, $2, $3, 'dm', $4)`, dm, f.w.A.Org.ID, c.class, member)
	f.exec(t, `INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body) VALUES ($1, $2, $3, $4, $5, 'dm-1', 'Privé')`,
		msg, f.w.A.Org.ID, c.class, dm, f.w.A.Professor.ID)
	for who, ck := range map[string]*http.Cookie{"student": c.amalC, "professor": f.w.ProfA} {
		want(t, who+" reads", f.do("GET", msgsPath(dm), "", ck), http.StatusNotFound, "not_found")
		want(t, who+" sends", f.post(dm, "dm-x", "x", ck), http.StatusNotFound, "not_found")
	}
	want(t, "professor deletes", f.do("DELETE", "/app/chat/messages/"+msg.String(), "", f.w.ProfA), http.StatusNotFound, "not_found")
	if n := f.count(t, `SELECT count(*) FROM events WHERE topic LIKE 'class:%' AND type LIKE 'chat.%' AND type <> 'chat.settings'`); n != 0 {
		t.Errorf("class events: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE channel_id = $1 AND deleted_at IS NULL`, dm); n != 1 {
		t.Error("the DM message changed")
	}
}

// TestChatDeletedAccount: a message whose sender's account is gone reads
// as a tombstone without a sender (deleted.by "account").
func TestChatDeletedAccount(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	m := msgOf(t, f.post(c.channel, "gone-1", "Bonjour", c.amalC))
	f.exec(t, `UPDATE chat_messages SET body = '', deleted_at = now(), sender_id = NULL WHERE id = $1`, m.ID)
	p := pageOf(t, f.do("GET", msgsPath(c.channel), "", c.badrC))
	if len(p.Messages) != 1 || p.Messages[0].Sender != nil || p.Messages[0].Mine || p.Messages[0].Deleted == nil || p.Messages[0].Deleted.By != "account" || p.Messages[0].Body != "" {
		t.Errorf("%+v", p.Messages)
	}
	// The table refuses a live message without a sender.
	if _, err := f.owner.Exec(t.Context(), `INSERT INTO chat_messages (id, org_id, class_id, channel_id, client_id, body) VALUES ($1, $2, $3, $4, 'orphan', 'x')`,
		db.NewID(), f.w.A.Org.ID, c.class, c.channel); err == nil {
		t.Error("a live message without a sender was stored")
	}
}

func TestNextID(t *testing.T) {
	check := func(name string, last, got uuid.UUID) {
		t.Helper()
		if bytes.Compare(got[:], last[:]) <= 0 || got[6]>>4 != 7 || got[8]&0xc0 != 0x80 {
			t.Errorf("%s: %s after %s", name, got, last)
		}
	}
	if id := chat.NextID(nil); id.Version() != 7 {
		t.Errorf("no last: %s", id)
	}
	// A last id from the future (a clock step back): last plus one.
	last := chat.NextID(nil)
	for i := range 6 {
		last[i] = 0xfe
	}
	got := chat.NextID(&last)
	check("future", last, got)
	want := last
	want[15]++
	if got != want {
		t.Errorf("future: %s, want %s", got, want)
	}
	// The low bytes at 0xff carry into byte 8's random bits.
	last[8] = 0x80 | 0x3e
	for i := 9; i < 16; i++ {
		last[i] = 0xff
	}
	got = chat.NextID(&last)
	check("carry", last, got)
	if got[8] != 0xbf || !bytes.Equal(got[9:], make([]byte, 7)) || !bytes.Equal(got[:8], last[:8]) {
		t.Errorf("carry: %x", got[:])
	}
}
