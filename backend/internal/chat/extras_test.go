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

	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/chat"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// UX3-T01s: reactions, replies, pins, accepted answers.

func reactPath(m uuid.UUID) string  { return "/app/chat/messages/" + m.String() + "/reaction" }
func pinPath(m uuid.UUID) string    { return "/app/chat/messages/" + m.String() + "/pin" }
func answerPath(m uuid.UUID) string { return "/app/chat/messages/" + m.String() + "/answer" }
func pinsPath(ch uuid.UUID) string  { return "/app/chat/channels/" + ch.String() + "/pins" }

const thumbs, heart = "👍", "❤️"

func (f fixture) react(m uuid.UUID, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return f.do("PUT", reactPath(m), body, c)
}

func (f fixture) reply(ch uuid.UUID, cid, body string, parent uuid.UUID, c *http.Cookie) *httptest.ResponseRecorder {
	b, _ := json.Marshal(map[string]any{"client_id": cid, "body": body, "reply_to": parent})
	return f.do("POST", msgsPath(ch), string(b), c)
}

func (f fixture) read(t *testing.T, ch uuid.UUID, c *http.Cookie) map[uuid.UUID]chat.Message {
	t.Helper()
	out := map[uuid.UUID]chat.Message{}
	for _, m := range pageOf(t, f.do("GET", msgsPath(ch), "", c)).Messages {
		out[m.ID] = m
	}
	return out
}

func reactionsOf(t *testing.T, rec *httptest.ResponseRecorder) []chat.Reaction {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("reaction: %d %s", rec.Code, rec.Body)
	}
	var v struct{ Reactions []chat.Reaction }
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v.Reactions
}

func (f fixture) payloads(t *testing.T, topic, typ string) []string {
	t.Helper()
	rows, err := f.owner.Query(context.Background(), `SELECT payload::text FROM events WHERE topic = $1 AND type = $2 ORDER BY seq`, topic, typ)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

// TestChatReactions: one reaction per account and emoji, a toggle; counts
// and "mine" per reader in every read; the emoji set is fixed; a repeat tells
// nothing; muted, read-only, off, deleted, other class and org, pending and
// removed members, impersonation are refused; the event carries what the web
// applies.
func TestChatReactions(t *testing.T) {
	f := newFixture(t)
	w := f.w
	c := f.cohort(t)
	m := msgOf(t, f.post(c.channel, "m-1", "Question ?", c.amalC))
	// The class's list carries the emoji set.
	if ch := chatOf(t, f.do("GET", "/app/classes/"+c.class.String()+"/chat", "", c.badrC)); len(ch.ReactionEmojis) != len(chat.ReactionEmojis) || ch.ReactionEmojis[0] != thumbs {
		t.Errorf("emojis: %v", ch.ReactionEmojis)
	}
	if got := f.read(t, c.channel, c.badrC)[m.ID]; got.Reactions == nil || len(got.Reactions) != 0 {
		t.Errorf("no reaction yet: %#v", got.Reactions)
	}

	rs := reactionsOf(t, f.react(m.ID, `{"emoji":"`+thumbs+`"}`, c.badrC))
	if len(rs) != 1 || rs[0] != (chat.Reaction{Emoji: thumbs, Count: 1, Mine: true}) {
		t.Errorf("first: %+v", rs)
	}
	// Explicit on: a repeat is a no-op (no second row, no second event).
	reactionsOf(t, f.react(m.ID, `{"emoji":"`+thumbs+`","on":true}`, c.badrC))
	reactionsOf(t, f.react(m.ID, `{"emoji":"`+thumbs+`","on":true}`, c.amalC))
	reactionsOf(t, f.react(m.ID, `{"emoji":"`+heart+`"}`, c.amalC))
	if n := f.count(t, `SELECT count(*) FROM chat_reactions WHERE message_id = $1`, m.ID); n != 3 {
		t.Errorf("rows %d", n)
	}
	if n := f.events(t, c.class, chat.EventReaction); n != 3 {
		t.Errorf("events %d, want 3 (the repeat tells nothing)", n)
	}
	ps := f.payloads(t, classes.ClassTopic(c.class), chat.EventReaction)
	if want := fmt.Sprintf(`{"id": "%s", "count": 2, "emoji": "%s", "channel": "%s"}`, m.ID, thumbs, c.channel); ps[1] != want {
		t.Errorf("payload %v, want %s", ps, want)
	}
	// Each reader's own marks, the owner's too.
	for who, x := range map[string]struct {
		c    *http.Cookie
		want []chat.Reaction
	}{
		"badr":  {c.badrC, []chat.Reaction{{thumbs, 2, true}, {heart, 1, false}}},
		"amal":  {c.amalC, []chat.Reaction{{thumbs, 2, true}, {heart, 1, true}}},
		"owner": {w.ProfA, []chat.Reaction{{thumbs, 2, false}, {heart, 1, false}}},
	} {
		got := f.read(t, c.channel, x.c)[m.ID].Reactions
		if fmt.Sprint(got) != fmt.Sprint(x.want) {
			t.Errorf("%s reads %+v, want %+v", who, got, x.want)
		}
	}
	// A toggle off, and the resend of the message returns it with its reactions.
	rs = reactionsOf(t, f.react(m.ID, `{"emoji":"`+thumbs+`"}`, c.badrC))
	if len(rs) != 2 || rs[0].Count != 1 || rs[0].Mine {
		t.Errorf("toggled off: %+v", rs)
	}
	if again := msgOf(t, f.post(c.channel, "m-1", "x", c.amalC)); len(again.Reactions) != 2 {
		t.Errorf("resend: %+v", again.Reactions)
	}
	// A reaction off tells too (count 1). The class topic never says who:
	// no account, no "active"; the reactor's own topic does (chat.reaction_mine).
	ps = f.payloads(t, classes.ClassTopic(c.class), chat.EventReaction)
	if len(ps) != 4 || !strings.Contains(ps[3], `"count": 1`) {
		t.Errorf("events %v", ps)
	}
	for _, p := range ps {
		if strings.Contains(p, "account") || strings.Contains(p, "active") || strings.Contains(p, c.badr.String()) || strings.Contains(p, c.amal.String()) {
			t.Errorf("a class event says who reacted: %s", p)
		}
	}
	if mine := f.payloads(t, realtime.UserTopic(c.badr), chat.EventReactionMine); len(mine) != 2 || !strings.Contains(mine[0], `"active": true`) || !strings.Contains(mine[1], `"active": false`) ||
		!strings.Contains(mine[1], thumbs) {
		t.Errorf("badr's own events: %v", mine)
	}
	if n := f.userEvents(t, c.amal, chat.EventReactionMine); n != 2 {
		t.Errorf("amal's own events: %d (she reacted twice)", n)
	}
	if n := f.userEvents(t, c.badr, chat.EventReaction); n != 0 {
		t.Errorf("a class event on a user topic: %d", n)
	}
	// Removing the last reaction of a message answers [] (never null).
	lone := msgOf(t, f.post(c.channel, "m-lone", "Seul", c.amalC))
	reactionsOf(t, f.react(lone.ID, `{"emoji":"`+thumbs+`"}`, c.badrC))
	rec := f.react(lone.ID, `{"emoji":"`+thumbs+`"}`, c.badrC)
	if !strings.Contains(rec.Body.String(), `"reactions":[]`) || len(reactionsOf(t, rec)) != 0 {
		t.Errorf("last reaction removed: %s", rec.Body)
	}

	// Validation.
	for _, body := range []string{`{"emoji":"x"}`, `{"emoji":""}`, `{}`, `{"emoji":"🦄"}`, `{"emoji":"👍👍"}`} {
		want(t, body, f.react(m.ID, body, c.badrC), http.StatusBadRequest, "invalid_emoji")
	}
	want(t, "unknown message", f.react(uuid.New(), `{"emoji":"`+thumbs+`"}`, c.badrC), http.StatusNotFound, "not_found")
	want(t, "bad id", f.do("PUT", "/app/chat/messages/zzz/reaction", `{"emoji":"`+thumbs+`"}`, c.badrC), http.StatusNotFound, "not_found")

	// Who may not: another class's student, a pending, rejected and removed
	// member, another org's professor (404, nothing learned); impersonation 403.
	body := `{"emoji":"` + thumbs + `"}`
	for who, cookie := range map[string]*http.Cookie{"stranger": c.strangerC, "pending": c.pendC, "removed": c.remC, "rejected": c.rejC, "org B": w.ProfB} {
		want(t, who, f.react(m.ID, body, cookie), http.StatusNotFound, "")
	}
	w.EnsureImpersonation(t)
	want(t, "impersonation", f.react(m.ID, body, w.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)
	if n := f.count(t, `SELECT count(*) FROM chat_reactions WHERE message_id = $1`, m.ID); n != 2 {
		t.Errorf("refusals wrote: %d rows", n)
	}

	// Muted: refused, her old reaction stays; unmuted again works. A DM is
	// never muted.
	amalM := memberOf(t, f, c.class, c.amal)
	want(t, "mute", f.do("PUT", mutePath(c.class, amalM), `{"muted":true}`, w.ProfA), http.StatusOK, "")
	want(t, "muted reacts", f.react(m.ID, `{"emoji":"`+heart+`"}`, c.amalC), http.StatusForbidden, "chat_muted")
	if n := f.count(t, `SELECT count(*) FROM chat_reactions WHERE account_id = $1`, c.amal); n != 2 {
		t.Errorf("her reactions: %d", n)
	}
	want(t, "mute off", f.do("PUT", mutePath(c.class, amalM), `{"muted":false}`, w.ProfA), http.StatusOK, "")
	reactionsOf(t, f.react(m.ID, `{"emoji":"`+heart+`","on":false}`, c.amalC))

	// A deleted message: 409, and its reactions went with the tombstone.
	reactionsOf(t, f.react(m.ID, `{"emoji":"`+thumbs+`","on":true}`, c.amalC))
	if n := f.count(t, `SELECT count(*) FROM chat_reactions WHERE message_id = $1`, m.ID); n == 0 {
		t.Fatal("setup")
	}
	want(t, "delete", f.do("DELETE", delPath(m.ID), "", c.amalC), http.StatusNoContent, "")
	if n := f.count(t, `SELECT count(*) FROM chat_reactions WHERE message_id = $1`, m.ID); n != 0 {
		t.Errorf("reactions after the tombstone: %d", n)
	}
	want(t, "deleted", f.react(m.ID, body, c.badrC), http.StatusConflict, "message_deleted")
	if got := f.read(t, c.channel, c.badrC)[m.ID]; got.Deleted == nil || len(got.Reactions) != 0 {
		t.Errorf("tombstone: %+v", got)
	}

	// Off and read-only refuse (the owner too); the rate limit answers 429.
	live := msgOf(t, f.post(c.channel, "m-2", "Encore", c.badrC))
	f.turn(t, c.class, false)
	want(t, "off (student)", f.react(live.ID, body, c.amalC), http.StatusForbidden, "chat_disabled")
	want(t, "off (owner)", f.react(live.ID, body, w.ProfA), http.StatusForbidden, "chat_disabled")
	f.turn(t, c.class, true)
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, c.class)
	want(t, "archived", f.react(live.ID, body, c.amalC), http.StatusConflict, "class_read_only")
	want(t, "archived (muted check does not hide it)", f.react(live.ID, body, w.ProfA), http.StatusConflict, "class_read_only")
	f.exec(t, `UPDATE classes SET archived_at = NULL WHERE id = $1`, c.class)
	var last *httptest.ResponseRecorder
	for i := 0; i < 80 && (last == nil || last.Code != http.StatusTooManyRequests); i++ {
		last = f.react(live.ID, fmt.Sprintf(`{"emoji":"%s","on":%v}`, thumbs, i%2 == 0), c.badrC)
	}
	want(t, "rate limit", last, http.StatusTooManyRequests, "")
	if last.Header().Get("Retry-After") == "" {
		t.Error("no Retry-After")
	}
}

// TestChatReactionsDM: a DM has reactions (its two participants only), told
// on their user: topics and never on the class's.
func TestChatReactionsDM(t *testing.T) {
	f := newFixture(t)
	w := f.w
	c := f.cohort(t)
	f.dmSwitch(t, c.class, true)
	dm := f.dmOf(t, c.class, nil, c.amalC, http.StatusCreated)
	m := msgOf(t, f.post(dm.ID, "d-1", "Privé", w.ProfA))
	body := `{"emoji":"` + thumbs + `"}`
	want(t, "classmate", f.react(m.ID, body, c.badrC), http.StatusNotFound, "")
	want(t, "student", f.react(m.ID, body, c.amalC), http.StatusOK, "")
	want(t, "owner", f.react(m.ID, body, w.ProfA), http.StatusOK, "")
	if n := f.events(t, c.class, chat.EventReaction); n != 0 {
		t.Errorf("class topic told a DM's reaction: %d", n)
	}
	if f.userEvents(t, c.amal, chat.EventReaction) != 2 || f.userEvents(t, f.w.A.Professor.ID, chat.EventReaction) != 2 || f.userEvents(t, c.badr, chat.EventReaction) != 0 {
		t.Error("a DM's reaction events are for its two participants")
	}
	// A DM is read-only for pins and answers.
	want(t, "pin in a DM", f.do("PUT", pinPath(m.ID), "", w.ProfA), http.StatusConflict, "not_class_channel")
	want(t, "answer in a DM", f.do("PUT", answerPath(m.ID), "", w.ProfA), http.StatusConflict, "not_class_channel")
	// A reply in a DM works and cannot quote another channel's message.
	classMsg := msgOf(t, f.post(c.channel, "c-1", "Classe", c.badrC))
	want(t, "reply across channels", f.reply(dm.ID, "d-2", "Non", classMsg.ID, c.amalC), http.StatusBadRequest, "invalid_reply")
	rep := msgOf(t, f.reply(dm.ID, "d-3", "Oui", m.ID, c.amalC))
	if rep.ReplyTo == nil || rep.ReplyTo.ID != m.ID {
		t.Errorf("DM reply: %+v", rep.ReplyTo)
	}
}

// TestChatReplies: a reply quotes its parent (id, author, excerpt) in every
// read and in the send's answer; the parent must be a live message of the
// same channel; a deleted parent shows without text; a deleted account's
// parent has no author; muted and read-only sends are refused as before.
func TestChatReplies(t *testing.T) {
	f := newFixture(t)
	w := f.w
	c := f.cohort(t)
	long := strings.Repeat("é", 200)
	parent := msgOf(t, f.post(c.channel, "p-1", "  Ligne 1\n\n   Ligne 2 "+long, c.amalC))

	rec := f.reply(c.channel, "r-1", "Merci", parent.ID, c.badrC)
	if rec.Code != http.StatusCreated {
		t.Fatalf("reply: %d %s", rec.Code, rec.Body)
	}
	r1 := msgOf(t, rec)
	if r1.ReplyTo == nil || r1.ReplyTo.ID != parent.ID || r1.ReplyTo.Author == nil || *r1.ReplyTo.Author != "Student" && *r1.ReplyTo.Author == "" || r1.ReplyTo.Deleted {
		t.Errorf("answer: %+v", r1.ReplyTo)
	}
	if got := []rune(r1.ReplyTo.Excerpt); len(got) != chat.ExcerptLen+1 || got[len(got)-1] != '…' || !strings.HasPrefix(r1.ReplyTo.Excerpt, "Ligne 1 Ligne 2 é") {
		t.Errorf("excerpt %q (%d)", r1.ReplyTo.Excerpt, len(got))
	}
	for _, cookie := range []*http.Cookie{c.amalC, w.ProfA} {
		got := f.read(t, c.channel, cookie)[r1.ID]
		if got.ReplyTo == nil || got.ReplyTo.ID != parent.ID || got.ReplyTo.Excerpt != r1.ReplyTo.Excerpt {
			t.Errorf("read: %+v", got.ReplyTo)
		}
	}
	// The parent itself replies to nothing; the resend returns the reply.
	if f.read(t, c.channel, c.amalC)[parent.ID].ReplyTo != nil {
		t.Error("a plain message has no reply_to")
	}
	if again := msgOf(t, f.reply(c.channel, "r-1", "autre", parent.ID, c.badrC)); again.ID != r1.ID || again.ReplyTo == nil {
		t.Errorf("resend: %+v", again)
	}
	// A file-only parent quotes its name; a reply to a reply works.
	r2 := msgOf(t, f.reply(c.channel, "r-2", "Et ?", r1.ID, c.amalC))
	if r2.ReplyTo == nil || r2.ReplyTo.ID != r1.ID || r2.ReplyTo.Excerpt != "Merci" {
		t.Errorf("reply to a reply: %+v", r2.ReplyTo)
	}

	// Refusals: unknown, another channel's, a deleted parent are 400
	// invalid_reply and store nothing.
	other := f.turn(t, f.class(t, "Autre"), true)
	foreign := msgOf(t, f.post(other, "o-1", "Autre classe", w.ProfA))
	before := f.count(t, `SELECT count(*) FROM chat_messages`)
	want(t, "unknown", f.reply(c.channel, "x-1", "Non", uuid.New(), c.badrC), http.StatusBadRequest, "invalid_reply")
	want(t, "foreign", f.reply(c.channel, "x-2", "Non", foreign.ID, c.badrC), http.StatusBadRequest, "invalid_reply")
	want(t, "bad uuid", f.do("POST", msgsPath(c.channel), `{"client_id":"x-3","body":"Non","reply_to":"zzz"}`, c.badrC), http.StatusBadRequest, "invalid_reply")
	if f.count(t, `SELECT count(*) FROM chat_messages`) != before {
		t.Error("a refused reply stored a message")
	}

	// A deleted parent: the reply stays, quoting nothing.
	want(t, "delete the parent", f.do("DELETE", delPath(parent.ID), "", c.amalC), http.StatusNoContent, "")
	want(t, "reply to a deleted message", f.reply(c.channel, "x-4", "Non", parent.ID, c.badrC), http.StatusBadRequest, "invalid_reply")
	got := f.read(t, c.channel, c.badrC)[r1.ID]
	if got.ReplyTo == nil || !got.ReplyTo.Deleted || got.ReplyTo.Excerpt != "" || got.Body != "Merci" {
		t.Errorf("deleted parent: %+v", got.ReplyTo)
	}
	// A deleted reply shows no quote.
	want(t, "delete the reply", f.do("DELETE", delPath(r2.ID), "", c.amalC), http.StatusNoContent, "")
	if got := f.read(t, c.channel, c.badrC)[r2.ID]; got.Deleted == nil || got.ReplyTo != nil {
		t.Errorf("tombstone reply: %+v", got)
	}
	// A parent whose sender's account is gone (a tombstone without sender)
	// has no author and no text.
	live := msgOf(t, f.post(c.channel, "p-2", "Vivant", c.amalC))
	rr := msgOf(t, f.reply(c.channel, "r-3", "Re", live.ID, c.badrC))
	f.exec(t, `UPDATE chat_messages SET sender_id = NULL, body = '', deleted_at = now() WHERE id = $1`, live.ID)
	if got := f.read(t, c.channel, c.badrC)[rr.ID]; got.ReplyTo == nil || got.ReplyTo.Author != nil || got.ReplyTo.Excerpt != "" || !got.ReplyTo.Deleted {
		t.Errorf("parent of a deleted account: %+v", got.ReplyTo)
	}
	live = msgOf(t, f.post(c.channel, "p-3", "Vivant", c.amalC))

	// Muted, read-only and off refuse a reply like a send.
	amalM := memberOf(t, f, c.class, c.amal)
	want(t, "mute", f.do("PUT", mutePath(c.class, amalM), `{"muted":true}`, w.ProfA), http.StatusOK, "")
	want(t, "muted reply", f.reply(c.channel, "m-9", "Chut", live.ID, c.amalC), http.StatusForbidden, "chat_muted")
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, c.class)
	want(t, "archived reply", f.reply(c.channel, "m-10", "Chut", live.ID, c.badrC), http.StatusConflict, "class_read_only")
}

// TestChatReplyKeepsReplies: deleting a channel's messages together (the
// class purge's cascade) does not trip the reply foreign key.
func TestChatReplyCascade(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	p := msgOf(t, f.post(c.channel, "p-1", "Parent", c.amalC))
	msgOf(t, f.reply(c.channel, "r-1", "Fils", p.ID, c.badrC))
	f.exec(t, `DELETE FROM chat_channels WHERE id = $1`, c.channel)
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE class_id = $1`, c.class); n != 0 {
		t.Errorf("messages left: %d", n)
	}
}

func pinnedOf(t *testing.T, rec *httptest.ResponseRecorder) []chat.Message {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("pins: %d %s", rec.Code, rec.Body)
	}
	var v struct{ Messages []chat.Message }
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v.Messages
}

// TestChatPins: the owner pins and unpins in the class channel (audited,
// told, idempotent); the class reads the bounded list newest pin first, with
// each message as the channel shows it; a student, a colleague, another org,
// impersonation, a DM, a deleted message, a read-only class and the 11th pin
// are refused; a tombstone drops the pin.
func TestChatPins(t *testing.T) {
	f := newFixture(t)
	w := f.w
	c := f.cohort(t)
	m1 := msgOf(t, f.post(c.channel, "m-1", "Règles", w.ProfA))
	m2 := msgOf(t, f.post(c.channel, "m-2", "Devoir 3", c.amalC))
	reactionsOf(t, f.react(m2.ID, `{"emoji":"`+thumbs+`"}`, c.badrC))

	if got := pinnedOf(t, f.do("GET", pinsPath(c.channel), "", c.amalC)); len(got) != 0 {
		t.Errorf("no pins yet: %+v", got)
	}
	rec := f.do("PUT", pinPath(m1.ID), "", w.ProfA)
	if rec.Code != http.StatusOK || !msgOf(t, rec).Pinned {
		t.Fatalf("pin: %d %s", rec.Code, rec.Body)
	}
	want(t, "repeat", f.do("PUT", pinPath(m1.ID), "", w.ProfA), http.StatusOK, "")
	want(t, "pin 2", f.do("PUT", pinPath(m2.ID), "", w.ProfA), http.StatusOK, "")
	if n := f.events(t, c.class, chat.EventPinned); n != 2 {
		t.Errorf("events %d (a repeat tells nothing)", n)
	}
	if ps := f.payloads(t, classes.ClassTopic(c.class), chat.EventPinned); ps[0] != fmt.Sprintf(`{"id": "%s", "pinned": true, "channel": "%s"}`, m1.ID, c.channel) {
		t.Errorf("payload %v", ps)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'chat.message_pinned' AND meta->>'channel' = $1`, c.channel.String()); n != 2 {
		t.Errorf("audits %d", n)
	}
	// The audit names the member, never the account.
	var meta string
	if err := f.owner.QueryRow(context.Background(), `SELECT meta::text FROM audit_log WHERE action = 'chat.message_pinned' AND target_id = $1`, m2.ID).Scan(&meta); err != nil ||
		!strings.Contains(meta, memberOf(t, f, c.class, c.amal).String()) || strings.Contains(meta, c.amal.String()) {
		t.Errorf("audit meta %s %v", meta, err)
	}
	for _, cookie := range []*http.Cookie{c.amalC, c.badrC, w.ProfA} {
		got := pinnedOf(t, f.do("GET", pinsPath(c.channel), "", cookie))
		if len(got) != 2 || got[0].ID != m2.ID || got[1].ID != m1.ID || !got[0].Pinned || len(got[0].Reactions) != 1 {
			t.Errorf("pins: %+v", got)
		}
	}
	if !f.read(t, c.channel, c.badrC)[m1.ID].Pinned {
		t.Error("the message list carries pinned")
	}

	// Who may not.
	want(t, "student pins", f.do("PUT", pinPath(m1.ID), "", c.amalC), http.StatusForbidden, "")
	want(t, "student unpins", f.do("DELETE", pinPath(m1.ID), "", c.amalC), http.StatusForbidden, "")
	for who, cookie := range map[string]*http.Cookie{"colleague": f.colleague(t), "org B": w.ProfB} {
		want(t, who+" pins", f.do("PUT", pinPath(m1.ID), "", cookie), http.StatusNotFound, "")
		want(t, who+" unpins", f.do("DELETE", pinPath(m1.ID), "", cookie), http.StatusNotFound, "")
	}
	for who, cookie := range map[string]*http.Cookie{"stranger": c.strangerC, "pending": c.pendC, "removed": c.remC, "org B": w.ProfB} {
		want(t, who+" lists", f.do("GET", pinsPath(c.channel), "", cookie), http.StatusNotFound, "")
	}
	w.EnsureImpersonation(t)
	want(t, "impersonation pins", f.do("PUT", pinPath(m2.ID), "", w.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)
	if got := pinnedOf(t, f.do("GET", pinsPath(c.channel), "", w.ImpersonatingA)); len(got) != 2 {
		t.Errorf("impersonation reads: %d", len(got))
	}
	want(t, "unknown", f.do("PUT", pinPath(uuid.New()), "", w.ProfA), http.StatusNotFound, "")

	// Unpin: idempotent, audited and told once.
	want(t, "unpin", f.do("DELETE", pinPath(m1.ID), "", w.ProfA), http.StatusNoContent, "")
	want(t, "unpin again", f.do("DELETE", pinPath(m1.ID), "", w.ProfA), http.StatusNoContent, "")
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'chat.message_unpinned'`); n != 1 {
		t.Errorf("unpin audits %d", n)
	}
	if ps := f.payloads(t, classes.ClassTopic(c.class), chat.EventPinned); len(ps) != 3 || !strings.Contains(ps[2], `"pinned": false`) {
		t.Errorf("events %v", ps)
	}

	// A tombstone drops the pin (the owner's moderation delete too).
	want(t, "delete", f.do("DELETE", delPath(m2.ID), "", w.ProfA), http.StatusNoContent, "")
	if n := f.count(t, `SELECT count(*) FROM chat_pins`); n != 0 {
		t.Errorf("pins after the tombstone: %d", n)
	}
	want(t, "pin a deleted message", f.do("PUT", pinPath(m2.ID), "", w.ProfA), http.StatusConflict, "message_deleted")

	// The bound: MaxPins, the next is 409 and stores nothing; unpinning
	// frees a place.
	var ids []uuid.UUID
	for i := 0; i < chat.MaxPins+1; i++ {
		ids = append(ids, msgOf(t, f.post(c.channel, fmt.Sprintf("b-%d", i), "Épingle", c.badrC)).ID)
	}
	for _, id := range ids[:chat.MaxPins] {
		want(t, "pin", f.do("PUT", pinPath(id), "", w.ProfA), http.StatusOK, "")
	}
	want(t, "pin limit", f.do("PUT", pinPath(ids[chat.MaxPins]), "", w.ProfA), http.StatusConflict, "pin_limit")
	if n := f.count(t, `SELECT count(*) FROM chat_pins WHERE channel_id = $1`, c.channel); n != chat.MaxPins {
		t.Errorf("pins %d", n)
	}
	if got := pinnedOf(t, f.do("GET", pinsPath(c.channel), "", c.amalC)); len(got) != chat.MaxPins {
		t.Errorf("list %d", len(got))
	}
	want(t, "a pinned one again at the limit", f.do("PUT", pinPath(ids[0]), "", w.ProfA), http.StatusOK, "")
	want(t, "free a place", f.do("DELETE", pinPath(ids[0]), "", w.ProfA), http.StatusNoContent, "")
	want(t, "pin the 11th", f.do("PUT", pinPath(ids[chat.MaxPins]), "", w.ProfA), http.StatusOK, "")

	// Off: the owner unpins but cannot pin; read-only refuses both.
	f.turn(t, c.class, false)
	want(t, "pin while off", f.do("PUT", pinPath(ids[0]), "", w.ProfA), http.StatusForbidden, "chat_disabled")
	want(t, "unpin while off", f.do("DELETE", pinPath(ids[1]), "", w.ProfA), http.StatusNoContent, "")
	want(t, "student reads while off", f.do("GET", pinsPath(c.channel), "", c.amalC), http.StatusForbidden, "chat_disabled")
	f.turn(t, c.class, true)
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, c.class)
	want(t, "pin archived", f.do("PUT", pinPath(ids[1]), "", w.ProfA), http.StatusConflict, "class_read_only")
	want(t, "unpin archived", f.do("DELETE", pinPath(ids[2]), "", w.ProfA), http.StatusConflict, "class_read_only")
	if got := pinnedOf(t, f.do("GET", pinsPath(c.channel), "", c.amalC)); len(got) == 0 {
		t.Error("an archived class still lists its pins")
	}
}

// TestChatAnswers: the owner marks a reply as the answer to its question
// (one per question, moved by marking another, idempotent, audited, told);
// the answer carries answer {question_id, at} and the question answer_id in
// every read; only a live reply of the class channel can be marked; a
// tombstone of either side clears the link.
func TestChatAnswers(t *testing.T) {
	f := newFixture(t)
	w := f.w
	c := f.cohort(t)
	q := msgOf(t, f.post(c.channel, "q-1", "Comment trier ?", c.amalC))
	a1 := msgOf(t, f.reply(c.channel, "a-1", "Avec un tas", q.ID, c.badrC))
	a2 := msgOf(t, f.reply(c.channel, "a-2", "Fusion", q.ID, w.ProfA))
	plain := msgOf(t, f.post(c.channel, "p-1", "Hors sujet", c.badrC))

	want(t, "not a reply", f.do("PUT", answerPath(plain.ID), "", w.ProfA), http.StatusConflict, "not_a_reply")
	want(t, "unknown", f.do("PUT", answerPath(uuid.New()), "", w.ProfA), http.StatusNotFound, "")
	rec := f.do("PUT", answerPath(a1.ID), "", w.ProfA)
	if got := msgOf(t, rec); rec.Code != http.StatusOK || got.Answer == nil || got.Answer.QuestionID != q.ID || got.Answer.At.IsZero() {
		t.Fatalf("mark: %d %s", rec.Code, rec.Body)
	}
	want(t, "again", f.do("PUT", answerPath(a1.ID), "", w.ProfA), http.StatusOK, "")
	if n := f.events(t, c.class, chat.EventAnswered); n != 1 {
		t.Errorf("events %d (a repeat tells nothing)", n)
	}
	if ps := f.payloads(t, classes.ClassTopic(c.class), chat.EventAnswered); ps[0] != fmt.Sprintf(`{"id": "%s", "channel": "%s", "answered": true, "question_id": "%s"}`, a1.ID, c.channel, q.ID) {
		t.Errorf("payload %v", ps)
	}
	for _, cookie := range []*http.Cookie{c.amalC, c.badrC, w.ProfA} {
		got := f.read(t, c.channel, cookie)
		if got[a1.ID].Answer == nil || got[a1.ID].Answer.QuestionID != q.ID || got[q.ID].AnswerID == nil || *got[q.ID].AnswerID != a1.ID ||
			got[a2.ID].Answer != nil || got[plain.ID].Answer != nil || got[plain.ID].AnswerID != nil {
			t.Errorf("read: %+v %+v", got[a1.ID].Answer, got[q.ID].AnswerID)
		}
	}
	// Moving the mark: the old one is told unanswered, then the new one answered.
	want(t, "move", f.do("PUT", answerPath(a2.ID), "", w.ProfA), http.StatusOK, "")
	got := f.read(t, c.channel, c.amalC)
	if got[a1.ID].Answer != nil || got[a2.ID].Answer == nil || *got[q.ID].AnswerID != a2.ID {
		t.Errorf("after the move: %+v", got[q.ID].AnswerID)
	}
	if ps := f.payloads(t, classes.ClassTopic(c.class), chat.EventAnswered); len(ps) != 3 || !strings.Contains(ps[1], a1.ID.String()) || !strings.Contains(ps[1], `"answered": false`) || !strings.Contains(ps[2], `"answered": true`) {
		t.Errorf("events %v", ps)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_answers WHERE question_id = $1`, q.ID); n != 1 {
		t.Errorf("rows %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'chat.answer_marked' AND meta->>'question' = $1`, q.ID.String()); n != 2 {
		t.Errorf("audits %d", n)
	}
	// The pinned list carries the flags too.
	want(t, "pin the answer", f.do("PUT", pinPath(a2.ID), "", w.ProfA), http.StatusOK, "")
	if pins := pinnedOf(t, f.do("GET", pinsPath(c.channel), "", c.amalC)); len(pins) != 1 || pins[0].Answer == nil {
		t.Errorf("pinned answer: %+v", pins)
	}

	// Who may not.
	want(t, "student", f.do("PUT", answerPath(a1.ID), "", c.amalC), http.StatusForbidden, "")
	want(t, "student unmarks", f.do("DELETE", answerPath(a2.ID), "", c.amalC), http.StatusForbidden, "")
	for who, cookie := range map[string]*http.Cookie{"colleague": f.colleague(t), "org B": w.ProfB} {
		want(t, who, f.do("PUT", answerPath(a1.ID), "", cookie), http.StatusNotFound, "")
		want(t, who+" unmarks", f.do("DELETE", answerPath(a2.ID), "", cookie), http.StatusNotFound, "")
	}
	w.EnsureImpersonation(t)
	want(t, "impersonation", f.do("PUT", answerPath(a1.ID), "", w.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)

	// Unmark: idempotent, audited, told.
	want(t, "unmark", f.do("DELETE", answerPath(a2.ID), "", w.ProfA), http.StatusNoContent, "")
	want(t, "unmark again", f.do("DELETE", answerPath(a2.ID), "", w.ProfA), http.StatusNoContent, "")
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'chat.answer_unmarked'`); n != 1 {
		t.Errorf("unmark audits %d", n)
	}
	if got := f.read(t, c.channel, c.amalC); got[q.ID].AnswerID != nil || got[a2.ID].Answer != nil {
		t.Error("unmarked")
	}

	// A tombstone of the answer or of the question clears the link; a reply
	// to a deleted question cannot be marked.
	want(t, "mark", f.do("PUT", answerPath(a1.ID), "", w.ProfA), http.StatusOK, "")
	want(t, "delete the answer", f.do("DELETE", delPath(a1.ID), "", c.badrC), http.StatusNoContent, "")
	if n := f.count(t, `SELECT count(*) FROM chat_answers`); n != 0 {
		t.Errorf("answers after the answer's tombstone: %d", n)
	}
	want(t, "mark a deleted message", f.do("PUT", answerPath(a1.ID), "", w.ProfA), http.StatusConflict, "message_deleted")
	want(t, "mark", f.do("PUT", answerPath(a2.ID), "", w.ProfA), http.StatusOK, "")
	want(t, "delete the question", f.do("DELETE", delPath(q.ID), "", c.amalC), http.StatusNoContent, "")
	if n := f.count(t, `SELECT count(*) FROM chat_answers`); n != 0 {
		t.Errorf("answers after the question's tombstone: %d", n)
	}
	want(t, "mark under a deleted question", f.do("PUT", answerPath(a2.ID), "", w.ProfA), http.StatusConflict, "message_deleted")

	// Off: unmark allowed, mark refused; read-only refuses both.
	q2 := msgOf(t, f.post(c.channel, "q-2", "Autre ?", c.amalC))
	b1 := msgOf(t, f.reply(c.channel, "b-1", "Oui", q2.ID, c.badrC))
	want(t, "mark", f.do("PUT", answerPath(b1.ID), "", w.ProfA), http.StatusOK, "")
	f.turn(t, c.class, false)
	want(t, "mark while off", f.do("PUT", answerPath(b1.ID), "", w.ProfA), http.StatusForbidden, "chat_disabled")
	want(t, "unmark while off", f.do("DELETE", answerPath(b1.ID), "", w.ProfA), http.StatusNoContent, "")
	f.turn(t, c.class, true)
	want(t, "mark again", f.do("PUT", answerPath(b1.ID), "", w.ProfA), http.StatusOK, "")
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, c.class)
	want(t, "unmark archived", f.do("DELETE", answerPath(b1.ID), "", w.ProfA), http.StatusConflict, "class_read_only")
	want(t, "mark archived", f.do("PUT", answerPath(b1.ID), "", w.ProfA), http.StatusConflict, "class_read_only")
	if got := f.read(t, c.channel, c.amalC); got[b1.ID].Answer == nil {
		t.Error("an archived class still shows its answers")
	}
}

// TestChatExtrasPlans: the page's reactions are one query on the primary
// key's index, and the message list's new joins (the parent, the pin, the
// answers) are index look-ups by key, never a scan of their tables. (The
// tables are tiny here, so the planner is told to prefer indexes; what is
// checked is that an index serves each access.)
func TestChatExtrasPlans(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	c := f.cohort(t)
	ids := make([]uuid.UUID, 0, 50)
	for i := 0; i < 50; i++ {
		id := db.NewID()
		f.exec(t, `INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body) VALUES ($1, $2, $3, $4, $5, $6, 'Texte')`,
			id, f.w.A.Org.ID, c.class, c.channel, c.amal, fmt.Sprintf("pl-%d", i))
		f.exec(t, `INSERT INTO chat_reactions (message_id, account_id, emoji, org_id, class_id, channel_id) VALUES ($1, $2, $3, $4, $5, $6)`,
			id, c.badr, thumbs, f.w.A.Org.ID, c.class, c.channel)
		ids = append(ids, id)
	}
	// One read of 50 messages makes the reactions in a single query.
	if p := pageOf(t, f.do("GET", msgsPath(c.channel), "", c.amalC)); len(p.Messages) != 50 || len(p.Messages[0].Reactions) != 1 {
		t.Fatalf("page: %d %+v", len(p.Messages), p.Messages[0].Reactions)
	}
	explain := func(sql string, args ...any) string {
		tx, err := f.owner.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `SET LOCAL enable_seqscan = off; SET LOCAL enable_bitmapscan = off`); err != nil {
			t.Fatal(err)
		}
		rows, err := tx.Query(ctx, "EXPLAIN "+sql, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out strings.Builder
		for rows.Next() {
			var l string
			if err := rows.Scan(&l); err != nil {
				t.Fatal(err)
			}
			out.WriteString(l + "\n")
		}
		return out.String()
	}
	org := f.w.A.Org.ID
	plan := explain(`SELECT message_id, emoji, count(*), bool_or(account_id = $3) FROM chat_reactions WHERE org_id = $1 AND message_id = ANY ($2::uuid[]) GROUP BY message_id, emoji`, org, ids, c.amal)
	if !strings.Contains(plan, "chat_reactions_pkey") || strings.Contains(plan, "Seq Scan") {
		t.Errorf("reactions plan:\n%s", plan)
	}
	plan = explain(`SELECT m.id, pin.message_id, ans.question_id, acc.message_id, pm.id
		FROM chat_messages m
		LEFT JOIN chat_messages pm ON pm.id = m.reply_to_id AND pm.org_id = m.org_id
		LEFT JOIN chat_pins pin ON pin.message_id = m.id
		LEFT JOIN chat_answers ans ON ans.message_id = m.id
		LEFT JOIN chat_answers acc ON acc.question_id = m.id
		WHERE m.channel_id = $1 AND m.org_id = $2 AND m.id < 'ffffffff-ffff-ffff-ffff-ffffffffffff' ORDER BY m.id DESC LIMIT 51`, c.channel, org)
	for _, idx := range []string{"chat_pins_pkey", "chat_answers_message_id_key", "chat_answers_pkey", "chat_messages_pkey"} {
		if !strings.Contains(plan, idx) {
			t.Errorf("no %s in the list plan:\n%s", idx, plan)
		}
	}
	if strings.Contains(plan, "Seq Scan") {
		t.Errorf("a scan in the list plan:\n%s", plan)
	}
}

// TestChatReplySocket: a reply over the socket quotes its parent; a
// malformed or foreign reply_to is invalid_reply, like REST.
func TestChatReplySocket(t *testing.T) {
	f := newFixture(t)
	dial, _ := f.sockets(t)
	c := f.cohort(t)
	amal := dial(c.amalC)
	parent := msgOf(t, f.post(c.channel, "p-1", "Parent", c.badrC))
	sendReply := func(cid string, reply any) wsMsg {
		id := uuid.NewString()
		b, _ := json.Marshal(map[string]any{"id": id, "type": chat.SendMessage, "data": map[string]any{"channel_id": c.channel, "client_id": cid, "body": "Re", "reply_to": reply}})
		if err := amal.ws.Write(context.Background(), websocket.MessageText, b); err != nil {
			t.Fatal(err)
		}
		for {
			m, ok := amal.read(5 * time.Second)
			if !ok {
				t.Fatal("no ack")
			}
			if m.Type == "ack" && m.ID == id {
				return m
			}
		}
	}
	if m := ackMessage(t, sendReply("s-1", parent.ID)); m.ReplyTo == nil || m.ReplyTo.ID != parent.ID || m.ReplyTo.Excerpt != "Parent" {
		t.Errorf("socket reply: %+v", m.ReplyTo)
	}
	for _, bad := range []any{"zzz", uuid.NewString()} {
		if code := ackCode(sendReply("s-2", bad)); code != "invalid_reply" {
			t.Errorf("reply_to %v: %q", bad, code)
		}
	}
}

// TestChatPurgeTombstonesAnsweredQuestion: the student purge's tombstoning of
// a question (and of an answer) clears the answer link, reactions and pin.
func TestChatPurgeTombstonesAnsweredQuestion(t *testing.T) {
	f := newFixture(t)
	w := f.w
	c := f.cohort(t)
	q := msgOf(t, f.post(c.channel, "q-1", "Question ?", c.amalC))
	a := msgOf(t, f.reply(c.channel, "a-1", "Réponse", q.ID, c.badrC))
	a2 := msgOf(t, f.reply(c.channel, "a-2", "Bis", q.ID, c.badrC))
	want(t, "mark", f.do("PUT", answerPath(a.ID), "", w.ProfA), http.StatusOK, "")
	want(t, "pin", f.do("PUT", pinPath(q.ID), "", w.ProfA), http.StatusOK, "")
	reactionsOf(t, f.react(q.ID, `{"emoji":"`+thumbs+`"}`, c.badrC))
	// app_purge_student's chat step: her messages become tombstones.
	f.exec(t, `UPDATE chat_messages SET body = '', file_id = NULL, deleted_at = coalesce(deleted_at, now()), deleted_by = NULL WHERE sender_id = $1`, c.amal)
	for _, tb := range []string{"chat_answers", "chat_pins", "chat_reactions"} {
		if n := f.count(t, `SELECT count(*) FROM `+tb+` WHERE class_id = $1`, c.class); n != 0 {
			t.Errorf("%s after the tombstone: %d", tb, n)
		}
	}
	got := f.read(t, c.channel, c.badrC)
	if got[q.ID].Deleted == nil || got[q.ID].AnswerID != nil || got[a.ID].Answer != nil || got[q.ID].Pinned {
		t.Errorf("after: %+v %+v", got[q.ID], got[a.ID].Answer)
	}
	// A marking that waited on the question's lock sees the tombstone.
	want(t, "mark under a tombstoned question", f.do("PUT", answerPath(a2.ID), "", w.ProfA), http.StatusConflict, "message_deleted")
}
