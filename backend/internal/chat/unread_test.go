package chat_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/chat"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

func readPath(ch uuid.UUID) string        { return "/app/chat/channels/" + ch.String() + "/read" }
func presencePath(class uuid.UUID) string { return "/app/classes/" + class.String() + "/chat/presence" }
func chatPath(class uuid.UUID) string     { return "/app/classes/" + class.String() + "/chat" }
func readBody(id uuid.UUID) string        { return `{"last_read_id":"` + id.String() + `"}` }
func (f fixture) mark(ch, id uuid.UUID, c *http.Cookie) *httptest.ResponseRecorder {
	return f.do("PUT", readPath(ch), readBody(id), c)
}

func readOf(t *testing.T, rec *httptest.ResponseRecorder) chat.Read {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("read: %d %s", rec.Code, rec.Body)
	}
	var v struct{ Read chat.Read }
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v.Read
}

// unreadOf is the caller's chat list's unread per channel kind.
func (f fixture) unreadOf(t *testing.T, class uuid.UUID, c *http.Cookie) map[string]int {
	t.Helper()
	rec := f.do("GET", chatPath(class), "", c)
	if rec.Code != http.StatusOK {
		t.Fatalf("chat: %d %s", rec.Code, rec.Body)
	}
	out := map[string]int{}
	for _, ch := range chatOf(t, rec).Channels {
		out[ch.Kind] = ch.Unread
	}
	return out
}

type unreadAnswer struct {
	Classes []chat.ClassUnread
	Total   int
}

func (f fixture) totals(t *testing.T, c *http.Cookie) (map[uuid.UUID]int, int) {
	t.Helper()
	rec := f.do("GET", "/app/chat/unread", "", c)
	if rec.Code != http.StatusOK {
		t.Fatalf("unread: %d %s", rec.Code, rec.Body)
	}
	var v unreadAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	out := map[uuid.UUID]int{}
	for _, x := range v.Classes {
		if x.Unread <= 0 {
			t.Errorf("a class without unread is listed: %s", rec.Body)
		}
		out[x.ClassID] = x.Unread
	}
	return out, v.Total
}

// dmUnread is the owner's DM list's unread per member.
func (f fixture) dmUnread(t *testing.T, class uuid.UUID) map[uuid.UUID]int {
	t.Helper()
	out := map[uuid.UUID]int{}
	for _, d := range dmPageOf(t, f.do("GET", dmsPath(class), "", f.w.ProfA)).DMs {
		out[d.MemberID] = d.Unread
	}
	return out
}

// TestChatRead: the mark moves forward only (a lower or equal id is a
// no-op answering the stored one), is told chat.read on the reader's own
// user: topic once per move (never on the class topic nor anyone else's),
// needs a message of that channel, and follows the channel's rules; an
// impersonation is refused.
func TestChatRead(t *testing.T) {
	f := newFixture(t)
	w := f.w
	c := f.cohort(t)
	m1 := msgOf(t, f.post(c.channel, "a-1", "Un", c.amalC))
	m2 := msgOf(t, f.post(c.channel, "a-2", "Deux", c.amalC))
	m3 := msgOf(t, f.post(c.channel, "p-1", "Trois", w.ProfA))

	if r := readOf(t, f.mark(c.channel, m2.ID, c.badrC)); r.ChannelID != c.channel || r.LastReadID != m2.ID {
		t.Errorf("first mark: %+v", r)
	}
	if n := f.userEvents(t, c.badr, chat.EventRead); n != 1 {
		t.Errorf("chat.read on her topic: %d", n)
	}
	var payload string
	if err := f.owner.QueryRow(t.Context(), `SELECT payload::text FROM events WHERE topic = $1 AND type = $2`, realtime.UserTopic(c.badr), chat.EventRead).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	var p map[string]uuid.UUID
	if err := json.Unmarshal([]byte(payload), &p); err != nil || len(p) != 2 || p["channel"] != c.channel || p["last_read_id"] != m2.ID {
		t.Errorf("chat.read payload: %s", payload)
	}
	// Back or the same: nothing moves, nothing is told.
	for _, id := range []uuid.UUID{m1.ID, m2.ID} {
		if r := readOf(t, f.mark(c.channel, id, c.badrC)); r.LastReadID != m2.ID {
			t.Errorf("mark %s moved back: %+v", id, r)
		}
	}
	if n := f.userEvents(t, c.badr, chat.EventRead); n != 1 {
		t.Errorf("chat.read after no-ops: %d", n)
	}
	if r := readOf(t, f.mark(c.channel, m3.ID, c.badrC)); r.LastReadID != m3.ID {
		t.Errorf("forward: %+v", r)
	}
	if n := f.userEvents(t, c.badr, chat.EventRead); n != 2 {
		t.Errorf("chat.read after a move: %d", n)
	}
	// Only her topic: no class event, nobody else's.
	if n := f.events(t, c.class, chat.EventRead); n != 0 {
		t.Errorf("chat.read on the class topic: %d", n)
	}
	if f.userEvents(t, c.amal, chat.EventRead)+f.userEvents(t, w.A.Professor.ID, chat.EventRead) != 0 {
		t.Error("chat.read on another's topic")
	}
	// Parallel marks keep the largest.
	var wg sync.WaitGroup
	ids := []uuid.UUID{m1.ID, m3.ID, m2.ID, m3.ID, m1.ID}
	for _, id := range ids {
		wg.Go(func() { f.mark(c.channel, id, c.amalC) })
	}
	wg.Wait()
	if r := readOf(t, f.mark(c.channel, m1.ID, c.amalC)); r.LastReadID != m3.ID {
		t.Errorf("parallel marks: %+v", r)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_reads WHERE account_id = $1`, c.amal); n != 1 {
		t.Errorf("her rows: %d", n)
	}

	// The target must be a message of the channel.
	f.dmSwitch(t, c.class, true)
	dm := f.dmOf(t, c.class, nil, c.amalC, http.StatusCreated)
	dmMsg := msgOf(t, f.post(dm.ID, "dm-1", "Privé", c.amalC))
	want(t, "another channel's message", f.mark(c.channel, dmMsg.ID, c.amalC), http.StatusBadRequest, "invalid_last_read_id")
	want(t, "unknown message", f.mark(c.channel, uuid.New(), c.amalC), http.StatusBadRequest, "invalid_last_read_id")
	want(t, "no id", f.do("PUT", readPath(c.channel), `{}`, c.amalC), http.StatusBadRequest, "invalid_last_read_id")
	want(t, "bad id", f.do("PUT", readPath(c.channel), `{"last_read_id":"x"}`, c.amalC), http.StatusBadRequest, "")
	// A tombstone may be the newest on screen.
	if rec := f.do("DELETE", delPath(m3.ID), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
	readOf(t, f.mark(c.channel, m3.ID, w.ProfA))
	// The owner marks a DM; the student hers.
	readOf(t, f.mark(dm.ID, dmMsg.ID, w.ProfA))
	readOf(t, f.mark(dm.ID, dmMsg.ID, c.amalC))

	// The channel's rules: a classmate on the DM, another class's student,
	// a removed member and a colleague 404; the admin 403; an impersonation
	// 403; a student while off 403; the owner while off and an archived
	// class read and mark.
	want(t, "classmate on the DM", f.mark(dm.ID, dmMsg.ID, c.badrC), http.StatusNotFound, "not_found")
	want(t, "stranger", f.mark(c.channel, m1.ID, c.strangerC), http.StatusNotFound, "not_found")
	want(t, "removed", f.mark(c.channel, m1.ID, c.remC), http.StatusNotFound, "not_found")
	want(t, "colleague", f.mark(c.channel, m1.ID, f.colleague(t)), http.StatusNotFound, "not_found")
	want(t, "other org", f.mark(c.channel, m1.ID, w.ProfB), http.StatusNotFound, "not_found")
	want(t, "admin", f.mark(c.channel, m1.ID, w.AdminC), http.StatusForbidden, authz.CodeForbidden)
	w.EnsureImpersonation(t)
	before := f.count(t, `SELECT count(*) FROM chat_reads`)
	want(t, "impersonation", f.mark(c.channel, m2.ID, w.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)
	if n := f.count(t, `SELECT count(*) FROM chat_reads`); n != before {
		t.Errorf("an impersonation wrote a mark: %d → %d", before, n)
	}
	f.turn(t, c.class, false)
	want(t, "student while off", f.mark(c.channel, m1.ID, c.badrC), http.StatusForbidden, "chat_disabled")
	readOf(t, f.mark(c.channel, m1.ID, w.ProfA))
	f.turn(t, c.class, true)
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, c.class)
	readOf(t, f.mark(c.channel, m3.ID, c.amalC))
}

// TestChatUnread: the counts on the channel list, on the owner's DM list
// and per class (GET /app/chat/unread) are others' live messages above the
// reader's mark: one's own and deleted messages never count; a mark lowers
// them; they cap at 100; a switch off or an archived class leaves the
// student's (and the archived class's) totals.
func TestChatUnread(t *testing.T) {
	f := newFixture(t)
	w := f.w
	c := f.cohort(t)
	f.dmSwitch(t, c.class, true)
	amalMember := memberOf(t, f, c.class, c.amal)
	badrMember := memberOf(t, f, c.class, c.badr)
	dm := f.dmOf(t, c.class, nil, c.amalC, http.StatusCreated)
	badrDM := f.dmOf(t, c.class, nil, c.badrC, http.StatusCreated)

	// Nothing yet.
	if u := f.unreadOf(t, c.class, c.amalC); u["class"] != 0 || u["dm"] != 0 {
		t.Errorf("empty: %v", u)
	}
	if m, total := f.totals(t, c.amalC); len(m) != 0 || total != 0 {
		t.Errorf("empty totals: %v %d", m, total)
	}

	a1 := msgOf(t, f.post(c.channel, "a-1", "Amal 1", c.amalC))
	p1 := msgOf(t, f.post(c.channel, "p-1", "Prof 1", w.ProfA))
	msgOf(t, f.post(c.channel, "b-1", "Badr 1", c.badrC))
	b2 := msgOf(t, f.post(c.channel, "b-2", "Badr 2", c.badrC))
	// A deleted message never counts.
	if rec := f.do("DELETE", delPath(b2.ID), "", c.badrC); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
	pdm := msgOf(t, f.post(dm.ID, "dm-p1", "Prof privé", w.ProfA))
	msgOf(t, f.post(dm.ID, "dm-a1", "Amal privé", c.amalC))
	da2 := msgOf(t, f.post(dm.ID, "dm-a2", "Amal privé 2", c.amalC))
	db1 := msgOf(t, f.post(badrDM.ID, "dm-b1", "Badr privé", c.badrC))

	// A send moves the sender's own mark to her message (never told).
	for _, x := range []struct {
		ch, account, at uuid.UUID
	}{{c.channel, c.amal, a1.ID}, {c.channel, w.A.Professor.ID, p1.ID}, {c.channel, c.badr, b2.ID}, {dm.ID, w.A.Professor.ID, pdm.ID},
		{dm.ID, c.amal, da2.ID}, {badrDM.ID, c.badr, db1.ID}} {
		if n := f.count(t, `SELECT count(*) FROM chat_reads WHERE channel_id = $1 AND account_id = $2 AND last_read_id = $3`, x.ch, x.account, x.at); n != 1 {
			t.Errorf("own mark of %s in %s: not at %s", x.account, x.ch, x.at)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM events WHERE type = $1`, chat.EventRead); n != 0 {
		t.Errorf("a send told chat.read: %d", n)
	}

	// Amal: Prof 1 and Badr 1 above her own (not the tombstone); her DM:
	// nothing after her last.
	if u := f.unreadOf(t, c.class, c.amalC); u["class"] != 2 || u["dm"] != 0 {
		t.Errorf("amal: %v", u)
	}
	// Badr wrote last: nothing.
	if u := f.unreadOf(t, c.class, c.badrC); u["class"] != 0 || u["dm"] != 0 {
		t.Errorf("badr: %v", u)
	}
	// The owner: Badr 1 above his own; per DM the student's after his.
	if u := f.unreadOf(t, c.class, w.ProfA); u["class"] != 1 {
		t.Errorf("owner: %v", u)
	}
	if d := f.dmUnread(t, c.class); d[amalMember] != 2 || d[badrMember] != 1 {
		t.Errorf("owner's DMs: %v", d)
	}
	// Per class: the student's class channel and DM; the owner's class
	// channel and all DMs.
	if m, total := f.totals(t, c.amalC); m[c.class] != 2 || len(m) != 1 || total != 2 {
		t.Errorf("amal's totals: %v %d", m, total)
	}
	if m, total := f.totals(t, w.ProfA); m[c.class] != 4 || len(m) != 1 || total != 4 {
		t.Errorf("owner's totals: %v %d", m, total)
	}
	// Another class's student sees nothing of it.
	if m, _ := f.totals(t, c.strangerC); len(m) != 0 {
		t.Errorf("stranger's totals: %v", m)
	}
	// Without a mark, one's own messages still never count.
	f.exec(t, `DELETE FROM chat_reads WHERE channel_id = $1 AND account_id = $2`, c.channel, c.amal)
	if u := f.unreadOf(t, c.class, c.amalC); u["class"] != 2 {
		t.Errorf("amal without a mark: %v", u)
	}

	// Marks lower the counts.
	readOf(t, f.mark(c.channel, a1.ID, c.amalC))
	if u := f.unreadOf(t, c.class, c.amalC); u["class"] != 2 {
		t.Errorf("marked at her own: %v", u)
	}
	readOf(t, f.mark(c.channel, b2.ID, c.amalC))
	readOf(t, f.mark(dm.ID, da2.ID, w.ProfA))
	msgOf(t, f.post(dm.ID, "dm-p2", "Prof privé 2", w.ProfA))
	if u := f.unreadOf(t, c.class, c.amalC); u["class"] != 0 || u["dm"] != 1 {
		t.Errorf("after her mark: %v", u)
	}
	if d := f.dmUnread(t, c.class); d[amalMember] != 0 || d[badrMember] != 1 {
		t.Errorf("owner's DMs after his mark: %v", d)
	}
	if m, total := f.totals(t, w.ProfA); m[c.class] != 2 || total != 2 {
		t.Errorf("owner's totals after his mark: %v %d", m, total)
	}

	// The cap: 120 more from Badr.
	f.exec(t, `INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body)
		SELECT app_uuid_v7(), $1, $2, $3, $4, 'bulk-' || g, 'x' FROM generate_series(1, 120) g`, w.A.Org.ID, c.class, c.channel, c.badr)
	if u := f.unreadOf(t, c.class, c.amalC); u["class"] != chat.MaxUnread {
		t.Errorf("capped: %v", u)
	}
	if m, total := f.totals(t, c.amalC); m[c.class] != chat.MaxUnread || total != chat.MaxUnread {
		t.Errorf("capped totals: %v %d", m, total)
	}

	// Two classes: the totals list both, the total caps.
	other := f.class(t, "M2")
	ochan := f.turn(t, other, true)
	msgOf(t, f.post(ochan, "o-1", "Autre", w.ProfA))
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES (gen_random_uuid(), $1, $2, $3, 'active')`, w.A.Org.ID, other, c.amal)
	if m, total := f.totals(t, c.amalC); m[c.class] != chat.MaxUnread || m[other] != 1 || total != chat.MaxUnread {
		t.Errorf("two classes: %v %d", m, total)
	}

	// Switches off: the student's totals leave the channel; the owner's
	// stay (he keeps the history).
	f.turn(t, c.class, false)
	f.dmSwitch(t, c.class, false)
	if m, _ := f.totals(t, c.amalC); m[c.class] != 0 {
		t.Errorf("amal's totals while off: %v", m)
	}
	if m, _ := f.totals(t, w.ProfA); m[c.class] == 0 {
		t.Errorf("owner's totals while off: %v", m)
	}
	f.dmSwitch(t, c.class, true)
	if m, _ := f.totals(t, c.amalC); m[c.class] != 1 {
		t.Errorf("amal's totals with the DM on: %v", m)
	}
	// An archived class leaves the navigation (its chat list still counts).
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, c.class)
	if m, _ := f.totals(t, c.amalC); m[c.class] != 0 || m[other] != 1 {
		t.Errorf("archived: %v", m)
	}
	if m, _ := f.totals(t, w.ProfA); m[c.class] != 0 {
		t.Errorf("owner archived: %v", m)
	}
	if u := f.unreadOf(t, c.class, c.amalC); u["dm"] != 1 {
		t.Errorf("archived chat list: %v", u)
	}
	// An archived org leaves the navigation too.
	f.exec(t, `UPDATE classes SET archived_at = NULL WHERE id = $1`, c.class)
	if m, _ := f.totals(t, c.amalC); m[c.class] != 1 {
		t.Errorf("unarchived: %v", m)
	}
	f.exec(t, `UPDATE orgs SET archived_at = now() WHERE id = $1`, w.A.Org.ID)
	if m, _ := f.totals(t, c.amalC); len(m) != 0 {
		t.Errorf("archived org, student: %v", m)
	}
	if m, _ := f.totals(t, w.ProfA); len(m) != 0 {
		t.Errorf("archived org, owner: %v", m)
	}
	f.exec(t, `UPDATE orgs SET archived_at = NULL WHERE id = $1`, w.A.Org.ID)
	// A removed member's channels leave her totals; the owner's DM list
	// drops her DM.
	f.exec(t, `UPDATE class_members SET status = 'removed' WHERE class_id = $1 AND account_id = $2`, c.class, c.badr)
	if m, _ := f.totals(t, c.badrC); len(m) != 0 {
		t.Errorf("removed: %v", m)
	}
	if d := f.dmUnread(t, c.class); len(d) != 1 {
		t.Errorf("owner's DMs after a removal: %v", d)
	}
}

// TestChatUnreadAccess: the IDOR suite on the three routes; a colleague,
// another org, a removed member 404; the admin 403; every route's access
// class (CheckRegistry).
func TestChatUnreadAccess(t *testing.T) {
	f := newFixture(t)
	w := f.w
	c := f.cohort(t)
	m := msgOf(t, f.post(c.channel, "a-1", "SECRET-TEXT", c.amalC))
	for who, cookie := range map[string]*http.Cookie{
		"other org": w.ProfB, "colleague": f.colleague(t), "another class's student": c.strangerC,
		"pending": c.pendC, "removed": c.remC, "rejected": c.rejC, "student of org A without class": w.StudentAC,
	} {
		t.Run(who, func(t *testing.T) {
			authztest.RunIDOR(t, f.h, cookie, []authztest.IDORCase{
				{Name: "read", Method: "PUT", Path: readPath(c.channel), Body: readBody(m.ID), Leak: "SECRET"},
				{Name: "presence", Method: "GET", Path: presencePath(c.class), Leak: "online"},
			})
			// Their totals never hold the class.
			if got, _ := f.totals(t, cookie); got[c.class] != 0 {
				t.Errorf("totals leak the class: %v", got)
			}
		})
	}
	// Only Amal's own mark (her send's).
	if n := f.count(t, `SELECT count(*) FROM chat_reads WHERE account_id <> $1`, c.amal); n != 0 {
		t.Errorf("an intruder wrote a mark: %d", n)
	}
	want(t, "admin unread", f.do("GET", "/app/chat/unread", "", w.AdminC), http.StatusForbidden, authz.CodeForbidden)
	want(t, "admin presence", f.do("GET", presencePath(c.class), "", w.AdminC), http.StatusForbidden, authz.CodeForbidden)
	if n := authztest.CheckRegistry(t, f.h, w, f.reg.Routes()); n < 14 {
		t.Errorf("checked %d routes", n)
	}
}

// typing sends chat.typing and returns its ack.
func typing(t *testing.T, c *client, channel uuid.UUID) wsMsg {
	t.Helper()
	id := uuid.NewString()
	b, _ := json.Marshal(map[string]any{"id": id, "type": chat.TypingMessage, "data": map[string]any{"channel_id": channel}})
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

type typingEvent struct {
	Channel   uuid.UUID `json:"channel"`
	AccountID uuid.UUID `json:"account_id"`
	Name      string    `json:"name"`
	NameAr    *string   `json:"name_ar"`
}

// typingFrom reads until account's typing in channel (skipping the rest).
func typingFrom(t *testing.T, c *client, channel, account uuid.UUID) wsMsg {
	t.Helper()
	for {
		e := next(t, c, chat.EventTyping)
		var p typingEvent
		if err := json.Unmarshal(e.Data, &p); err != nil {
			t.Fatal(err)
		}
		if p.Channel == channel && p.AccountID == account {
			return e
		}
	}
}

// quietTyping fails when c gets account's typing within a short wait.
func quietTyping(t *testing.T, c *client, account uuid.UUID) {
	t.Helper()
	for {
		m, ok := c.read(400 * time.Millisecond)
		if !ok {
			return
		}
		var p typingEvent
		if m.Type == chat.EventTyping && json.Unmarshal(m.Data, &p) == nil && p.AccountID == account {
			t.Errorf("unexpected typing: %s", m.raw)
		}
	}
}

func typingOK(t *testing.T, m wsMsg) {
	t.Helper()
	if m.OK == nil || !*m.OK || len(m.Data) != 0 {
		t.Errorf("typing ack: %s", m.raw)
	}
}

// TestChatTyping: chat.typing reaches the channel's audience only (the
// class topic for the class channel, both participants' user: topics for a
// DM; never another class's student, never a classmate for a DM), ephemeral
// (nothing stored), at most once per 3 s per channel and connection (extra
// acked ok and dropped); refused like a send while off, on a read-only
// class, muted in the class channel (her DM still types), without access,
// and under impersonation.
func TestChatTyping(t *testing.T) {
	f := newFixture(t)
	w := f.w
	dial, do := f.sockets(t)
	c := f.cohort(t)
	f.dmSwitch(t, c.class, true)
	dm := f.dmOf(t, c.class, nil, c.amalC, http.StatusCreated)
	// Both versions of her name in the one payload (docs/plans/NAMES.md
	// decision 7); Badr has no Arabic name: null.
	f.exec(t, `UPDATE accounts SET display_name = 'Amal Idrissi', display_name_ar = 'أمل الإدريسي' WHERE id = $1`, c.amal)
	amal, badr, prof, stranger := dial(c.amalC), dial(c.badrC), dial(w.ProfA), dial(c.strangerC)
	events := f.count(t, `SELECT count(*) FROM events`)

	typingOK(t, typing(t, amal, c.channel))
	for _, cl := range []*client{badr, prof} {
		e := typingFrom(t, cl, c.channel, c.amal)
		var p typingEvent
		if err := json.Unmarshal(e.Data, &p); err != nil || p.Name != "Amal Idrissi" || p.NameAr == nil || *p.NameAr != "أمل الإدريسي" ||
			e.Topic != classes.ClassTopic(c.class) || e.Seq != 0 || strings.Count(string(e.Data), ":") != 4 {
			t.Errorf("typing event: %s", e.raw)
		}
	}
	quiet(t, stranger, chat.EventTyping)
	// Again at once: acked, dropped.
	typingOK(t, typing(t, amal, c.channel))
	quietTyping(t, badr, c.amal)
	quietTyping(t, prof, c.amal)
	// Another channel has its own budget: her DM reaches the professor
	// (his user: topic), never the classmate.
	typingOK(t, typing(t, amal, dm.ID))
	if e := typingFrom(t, prof, dm.ID, c.amal); e.Topic != realtime.UserTopic(w.A.Professor.ID) {
		t.Errorf("DM typing topic: %s", e.raw)
	}
	quietTyping(t, badr, c.amal)
	quiet(t, stranger, chat.EventTyping)
	// The professor types in her DM: she gets it on her user: topic.
	typingOK(t, typing(t, prof, dm.ID))
	if e := typingFrom(t, amal, dm.ID, w.A.Professor.ID); e.Topic != realtime.UserTopic(c.amal) {
		t.Errorf("professor's DM typing: %s", e.raw)
	}
	quietTyping(t, badr, w.A.Professor.ID)
	// Nothing is stored.
	if n := f.count(t, `SELECT count(*) FROM events`); n != events {
		t.Errorf("typing stored events: %d → %d", events, n)
	}
	// After the 3 s, the class channel again.
	time.Sleep(chat.TypingEvery + 100*time.Millisecond)
	typingOK(t, typing(t, amal, c.channel))
	typingFrom(t, badr, c.channel, c.amal)

	// Refusals, with the send's codes.
	if a := typing(t, badr, dm.ID); ackCode(a) != "not_found" {
		t.Errorf("classmate on the DM: %s", a.raw)
	}
	if a := typing(t, stranger, c.channel); ackCode(a) != "not_found" {
		t.Errorf("stranger: %s", a.raw)
	}
	for who, ck := range map[string]*http.Cookie{"removed": c.remC, "pending": c.pendC} {
		if a := typing(t, dial(ck), c.channel); ackCode(a) != "not_found" {
			t.Errorf("%s: %s", who, a.raw)
		}
	}
	quietTyping(t, amal, c.badr)
	quietTyping(t, prof, c.badr)
	if code := do("PUT", mutePath(c.class, memberOf(t, f, c.class, c.badr)), `{"muted":true}`, w.ProfA); code != http.StatusOK {
		t.Fatalf("mute: %d", code)
	}
	if a := typing(t, badr, c.channel); ackCode(a) != "chat_muted" {
		t.Errorf("muted in the class channel: %s", a.raw)
	}
	// A refusal does not use the slot: unmuted, he types at once.
	if code := do("PUT", mutePath(c.class, memberOf(t, f, c.class, c.badr)), `{"muted":false}`, w.ProfA); code != http.StatusOK {
		t.Fatalf("unmute: %d", code)
	}
	typingOK(t, typing(t, badr, c.channel))
	typingFrom(t, amal, c.channel, c.badr)
	if code := do("PUT", mutePath(c.class, memberOf(t, f, c.class, c.badr)), `{"muted":true}`, w.ProfA); code != http.StatusOK {
		t.Fatalf("mute again: %d", code)
	}
	badrDM := f.dmOf(t, c.class, nil, c.badrC, http.StatusCreated)
	typingOK(t, typing(t, badr, badrDM.ID))
	typingFrom(t, prof, badrDM.ID, c.badr)
	quietTyping(t, amal, c.badr)

	// Off (her class channel's slot is taken by her last typing, which
	// would ack ok unchecked: her DM's is free, as is the owner's).
	f.turn(t, c.class, false)
	f.dmSwitch(t, c.class, false)
	if a := typing(t, amal, dm.ID); ackCode(a) != "chat_disabled" {
		t.Errorf("student while off: %s", a.raw)
	}
	if a := typing(t, prof, c.channel); ackCode(a) != "chat_disabled" {
		t.Errorf("owner while off: %s", a.raw)
	}
	f.turn(t, c.class, true)
	f.dmSwitch(t, c.class, true)
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, c.class)
	if a := typing(t, amal, dm.ID); ackCode(a) != "class_read_only" {
		t.Errorf("archived: %s", a.raw)
	}
	f.exec(t, `UPDATE classes SET archived_at = NULL WHERE id = $1`, c.class)
	if a := typing(t, amal, uuid.Nil); ackCode(a) != "invalid_message" {
		t.Errorf("no channel: %s", a.raw)
	}
	w.EnsureImpersonation(t)
	imp := dial(w.ImpersonatingA)
	if a := typing(t, imp, c.channel); ackCode(a) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation: %s", a.raw)
	}
	quietTyping(t, amal, w.A.Professor.ID)
}

type presenceAnswer struct {
	ProfessorOnline *bool       `json:"professor_online"`
	OnlineMemberIDs []uuid.UUID `json:"online_member_ids"`
	OnlineCount     int         `json:"online_count"`
	raw             string
}

func (f fixture) presenceOf(t *testing.T, class uuid.UUID, c *http.Cookie) presenceAnswer {
	t.Helper()
	rec := f.do("GET", presencePath(class), "", c)
	if rec.Code != http.StatusOK {
		t.Fatalf("presence: %d %s", rec.Code, rec.Body)
	}
	var p presenceAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	p.raw = rec.Body.String()
	return p
}

// eventually retries cond for a moment (a socket's end reaches the hub
// after the client closes).
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for range 50 {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Errorf("never: %s", what)
}

// TestChatPresence: the owner sees which of the class's active students
// have a socket now; a student sees only whether the professor has one
// (never a classmate); an impersonation's socket is nobody's presence;
// both switches off refuse a student; anyone else 404.
func TestChatPresence(t *testing.T) {
	f := newFixture(t)
	w := f.w
	dial, _ := f.sockets(t)
	c := f.cohort(t)
	amalMember := memberOf(t, f, c.class, c.amal)

	if p := f.presenceOf(t, c.class, w.ProfA); p.OnlineMemberIDs == nil || len(p.OnlineMemberIDs) != 0 || p.OnlineCount != 0 || p.ProfessorOnline != nil {
		t.Errorf("owner, nobody online: %s", p.raw)
	}
	if p := f.presenceOf(t, c.class, c.badrC); p.ProfessorOnline == nil || *p.ProfessorOnline || p.OnlineMemberIDs != nil {
		t.Errorf("student, professor offline: %s", p.raw)
	}
	amal := dial(c.amalC)
	dial(c.remC)      // a removed member's socket: not listed
	dial(c.strangerC) // another class's student: not listed
	if p := f.presenceOf(t, c.class, w.ProfA); len(p.OnlineMemberIDs) != 1 || p.OnlineMemberIDs[0] != amalMember || p.OnlineCount != 1 {
		t.Errorf("owner, amal online: %s", p.raw)
	}
	// A classmate learns nothing of Amal: only the professor's state.
	if p := f.presenceOf(t, c.class, c.badrC); strings.Contains(p.raw, c.amal.String()) || strings.Contains(p.raw, amalMember.String()) ||
		strings.Count(p.raw, ":") != 2 || *p.ProfessorOnline || p.OnlineCount != 1 {
		t.Errorf("student sees a classmate: %s", p.raw)
	}
	// The impersonation of the professor is not the professor.
	w.EnsureImpersonation(t)
	dial(w.ImpersonatingA)
	if p := f.presenceOf(t, c.class, c.badrC); *p.ProfessorOnline || p.OnlineCount != 1 {
		t.Errorf("impersonation counted: %s", p.raw)
	}
	dial(w.ProfA)
	if p := f.presenceOf(t, c.class, c.badrC); !*p.ProfessorOnline || p.OnlineCount != 2 {
		t.Errorf("professor online (and Amal, not the removed member nor the stranger): %s", p.raw)
	}
	// Amal leaves.
	_ = amal.ws.Close(websocket.StatusNormalClosure, "")
	eventually(t, "amal offline", func() bool { return len(f.presenceOf(t, c.class, w.ProfA).OnlineMemberIDs) == 0 })

	// Both switches off: a student is refused, the owner reads.
	f.turn(t, c.class, false)
	want(t, "student while off", f.do("GET", presencePath(c.class), "", c.badrC), http.StatusForbidden, "chat_disabled")
	f.presenceOf(t, c.class, w.ProfA)
	f.dmSwitch(t, c.class, true)
	f.presenceOf(t, c.class, c.badrC)

	// Anyone else 404.
	for who, cookie := range map[string]*http.Cookie{"colleague": f.colleague(t), "other org": w.ProfB, "stranger": c.strangerC, "removed": c.remC, "pending": c.pendC} {
		want(t, who, f.do("GET", presencePath(c.class), "", cookie), http.StatusNotFound, "not_found")
	}
	want(t, "unknown class", f.do("GET", presencePath(uuid.New()), "", w.ProfA), http.StatusNotFound, "not_found")
}

// TestChatSendMarksRead: a send over the socket moves the sender's own
// mark to the new message, as REST does (TestChatUnread), without a
// chat.read; a resend moves nothing.
func TestChatSendMarksRead(t *testing.T) {
	f := newFixture(t)
	dial, _ := f.sockets(t)
	c := f.cohort(t)
	amal := dial(c.amalC)
	m := ackMessage(t, send(t, amal, c.channel, "s-1", "Bonjour"))
	if n := f.count(t, `SELECT count(*) FROM chat_reads WHERE channel_id = $1 AND account_id = $2 AND last_read_id = $3`, c.channel, c.amal, m.ID); n != 1 {
		t.Errorf("socket send's mark: %d", n)
	}
	later := msgOf(t, f.post(c.channel, "b-1", "Badr", c.badrC))
	readOf(t, f.mark(c.channel, later.ID, c.amalC))
	ackMessage(t, send(t, amal, c.channel, "s-1", "Bonjour")) // a resend
	if r := readOf(t, f.mark(c.channel, m.ID, c.amalC)); r.LastReadID != later.ID {
		t.Errorf("a resend moved the mark back: %+v", r)
	}
	if n := f.userEvents(t, c.amal, chat.EventRead); n != 1 {
		t.Errorf("chat.read: %d, want only her own mark's", n)
	}
	quietTyping(t, amal, c.amal)
}
