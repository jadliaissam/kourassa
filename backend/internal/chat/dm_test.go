package chat_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/chat"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

func dmsPath(class uuid.UUID) string { return "/app/classes/" + class.String() + "/chat/dms" }

// dmSwitch sets the class's DM switch as its owner (the class switch kept).
func (f fixture) dmSwitch(t *testing.T, class uuid.UUID, on bool) chat.Chat {
	t.Helper()
	rec := f.do("PUT", "/app/classes/"+class.String()+"/chat-settings", fmt.Sprintf(`{"dm_enabled":%v}`, on), f.w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("dm switch %v: %d %s", on, rec.Code, rec.Body)
	}
	ch := chatOf(t, rec)
	if ch.DMEnabled != on {
		t.Fatalf("dm switch %v: %+v", on, ch)
	}
	return ch
}

func channelOf(t *testing.T, rec *httptest.ResponseRecorder) chat.Channel {
	t.Helper()
	var v struct{ Channel chat.Channel }
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %d %s: %v", rec.Code, rec.Body, err)
	}
	return v.Channel
}

// open opens a DM: the caller's own (member nil) or member's (the owner).
func (f fixture) open(class uuid.UUID, member *uuid.UUID, c *http.Cookie) *httptest.ResponseRecorder {
	body := ""
	if member != nil {
		body = `{"member_id":"` + member.String() + `"}`
	}
	return f.do("POST", dmsPath(class), body, c)
}

// dmOf opens a DM that must answer status and returns it.
func (f fixture) dmOf(t *testing.T, class uuid.UUID, member *uuid.UUID, c *http.Cookie, status int) chat.Channel {
	t.Helper()
	rec := f.open(class, member, c)
	if rec.Code != status {
		t.Fatalf("open: %d %s, want %d", rec.Code, rec.Body, status)
	}
	return channelOf(t, rec)
}

func (f fixture) userEvents(t *testing.T, account uuid.UUID, typ string) int {
	t.Helper()
	return f.count(t, `SELECT count(*) FROM events WHERE topic = $1 AND type = $2`, realtime.UserTopic(account), typ)
}

type dmPage struct {
	DMs  []chat.DM
	More bool
}

func dmPageOf(t *testing.T, rec *httptest.ResponseRecorder) dmPage {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("dms: %d %s", rec.Code, rec.Body)
	}
	var p dmPage
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func ptr(u uuid.UUID) *uuid.UUID { return &u }

// TestChatDMSettings: the DM switch is off by default, set alone or with
// the class switch (each optional, one required), audited with both
// values, told chat.settings; the class read carries it; turning it on
// makes no channel.
func TestChatDMSettings(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class := f.class(t, "L3")
	_, _, amalC := f.student(t, class, "active")
	base := "/app/classes/" + class.String()

	if ch := chatOf(t, f.do("GET", base+"/chat", "", amalC)); ch.DMEnabled {
		t.Errorf("default: %+v", ch)
	}
	want(t, "neither", f.do("PUT", base+"/chat-settings", `{}`, w.ProfA), http.StatusBadRequest, "invalid_settings")
	ch := f.dmSwitch(t, class, true)
	if ch.ClassEnabled || len(ch.Channels) != 0 {
		t.Errorf("dm on alone: %+v", ch)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_channels WHERE class_id = $1`, class); n != 0 {
		t.Errorf("channels made: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'class.chat_settings_changed' AND target_id = $1 AND meta = '{"class_enabled": false, "dm_enabled": true}'`, class); n != 1 {
		t.Errorf("audit: %d", n)
	}
	if n := f.events(t, class, chat.EventSettings); n != 1 {
		t.Errorf("settings events: %d", n)
	}
	f.dmSwitch(t, class, true) // no change: nothing written
	if n := f.events(t, class, chat.EventSettings); n != 1 {
		t.Errorf("settings events after a no-op: %d", n)
	}
	// The T01b body (class_enabled alone) keeps the DM switch.
	f.turn(t, class, true)
	var cv struct {
		Class struct {
			ChatClassEnabled bool `json:"chat_class_enabled"`
			ChatDMEnabled    bool `json:"chat_dm_enabled"`
		}
	}
	if err := json.Unmarshal(f.do("GET", base, "", w.ProfA).Body.Bytes(), &cv); err != nil || !cv.Class.ChatDMEnabled || !cv.Class.ChatClassEnabled {
		t.Errorf("class read: %+v %v", cv, err)
	}
	if c := chatOf(t, f.do("GET", base+"/chat", "", amalC)); !c.DMEnabled || len(c.Channels) != 1 {
		t.Errorf("student, no DM yet: %+v", c)
	}
	// Both at once.
	rec := f.do("PUT", base+"/chat-settings", `{"class_enabled":false,"dm_enabled":false}`, w.ProfA)
	if c := chatOf(t, rec); rec.Code != http.StatusOK || c.ClassEnabled || c.DMEnabled {
		t.Errorf("both off: %d %s", rec.Code, rec.Body)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'class.chat_settings_changed' AND target_id = $1 AND meta = '{"class_enabled": false, "dm_enabled": false}'`, class); n != 1 {
		t.Errorf("audit both: %d", n)
	}
}

// TestChatDMs: get-or-create by either side, the student's list, messages
// both ways, events on the two user: topics only, the owner's list (only
// DMs with a message, newest first, keyset), the switch off, a read-only
// class, a member removed then back.
func TestChatDMs(t *testing.T) {
	f := newFixture(t)
	w := f.w
	prof := w.A.Professor.ID
	c := f.cohort(t)
	amalM, badrM := memberOf(t, f, c.class, c.amal), memberOf(t, f, c.class, c.badr)

	// Off by default: neither side opens.
	want(t, "student opens off", f.open(c.class, nil, c.amalC), http.StatusForbidden, "chat_disabled")
	want(t, "owner opens off", f.open(c.class, &amalM, w.ProfA), http.StatusForbidden, "chat_disabled")
	f.dmSwitch(t, c.class, true)

	dm := f.dmOf(t, c.class, nil, c.amalC, http.StatusCreated)
	if dm.Kind != chat.KindDM || dm.MemberID == nil || *dm.MemberID != amalM || !dm.Enabled || !dm.CanSend {
		t.Errorf("opened: %+v", dm)
	}
	if again := f.dmOf(t, c.class, nil, c.amalC, http.StatusOK); again.ID != dm.ID {
		t.Errorf("again: %+v", again)
	}
	if again := f.dmOf(t, c.class, nil, c.amalC, http.StatusOK); again.ID != dm.ID {
		t.Errorf("again: %+v", again)
	}
	if rec := f.do("POST", dmsPath(c.class), `{}`, c.amalC); rec.Code != http.StatusOK || channelOf(t, rec).ID != dm.ID {
		t.Errorf("{}: %d %s", rec.Code, rec.Body)
	}
	// A chunked empty body (no length): her own too.
	r := httptest.NewRequest("POST", dmsPath(c.class), strings.NewReader(""))
	r.RemoteAddr = "192.0.2.1:1234"
	r.ContentLength = -1
	r.AddCookie(c.amalC)
	chunked := httptest.NewRecorder()
	f.h.ServeHTTP(chunked, r)
	if chunked.Code != http.StatusOK || channelOf(t, chunked).ID != dm.ID {
		t.Errorf("chunked empty body: %d %s", chunked.Code, chunked.Body)
	}
	if again := f.dmOf(t, c.class, &amalM, c.amalC, http.StatusOK); again.ID != dm.ID {
		t.Errorf("her own member id: %+v", again)
	}
	if byProf := f.dmOf(t, c.class, &amalM, w.ProfA, http.StatusOK); byProf.ID != dm.ID {
		t.Errorf("by the owner: %+v", byProf)
	}
	badrDM := f.dmOf(t, c.class, &badrM, w.ProfA, http.StatusCreated)
	want(t, "owner without member", f.open(c.class, nil, w.ProfA), http.StatusBadRequest, "invalid_member")
	want(t, "student names a classmate", f.open(c.class, &badrM, c.amalC), http.StatusNotFound, "not_found")
	if n := f.count(t, `SELECT count(*) FROM chat_channels WHERE class_id = $1 AND kind = 'dm'`, c.class); n != 2 {
		t.Errorf("dm channels: %d", n)
	}

	// The student's list: the class channel and her DM; the owner's: no DM.
	if ch := chatOf(t, f.do("GET", "/app/classes/"+c.class.String()+"/chat", "", c.amalC)); len(ch.Channels) != 2 || ch.Channels[1].ID != dm.ID || ch.Channels[1].Kind != chat.KindDM || !ch.Channels[1].CanSend || !ch.DMEnabled ||
		ch.Channels[1].MemberID == nil || *ch.Channels[1].MemberID != amalM {
		t.Errorf("amal's list: %+v", ch)
	}
	if ch := chatOf(t, f.do("GET", "/app/classes/"+c.class.String()+"/chat", "", c.badrC)); len(ch.Channels) != 2 || ch.Channels[1].ID != badrDM.ID {
		t.Errorf("badr's list: %+v", ch)
	}
	if ch := chatOf(t, f.do("GET", "/app/classes/"+c.class.String()+"/chat", "", w.ProfA)); len(ch.Channels) != 1 || ch.Channels[0].Kind != chat.KindClass || !ch.DMEnabled {
		t.Errorf("owner's list: %+v", ch)
	}
	// No DM listed for the owner until a message is written.
	if p := dmPageOf(t, f.do("GET", dmsPath(c.class), "", w.ProfA)); len(p.DMs) != 0 || p.More {
		t.Errorf("empty list: %+v", p)
	}

	// Messages both ways; the events go to the two user: topics only.
	m1 := msgOf(t, f.post(dm.ID, "dm-1", "Question privée", c.amalC))
	m2 := msgOf(t, f.post(dm.ID, "dm-2", "Réponse", w.ProfA))
	if m1.ChannelID != dm.ID || m2.Sender.Role != "professor" {
		t.Errorf("sent: %+v %+v", m1, m2)
	}
	for who, ck := range map[string]*http.Cookie{"amal": c.amalC, "prof": w.ProfA} {
		if p := pageOf(t, f.do("GET", msgsPath(dm.ID), "", ck)); len(p.Messages) != 2 || p.Messages[0].ID != m2.ID {
			t.Errorf("%s reads %+v", who, p)
		}
	}
	if n := f.userEvents(t, c.amal, chat.EventMessage); n != 2 {
		t.Errorf("amal's events: %d", n)
	}
	if n := f.userEvents(t, prof, chat.EventMessage); n != 2 {
		t.Errorf("prof's events: %d", n)
	}
	if n := f.userEvents(t, c.badr, chat.EventMessage); n != 0 {
		t.Errorf("badr's events: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM events WHERE topic LIKE 'class:%' AND type IN ('chat.message', 'chat.deleted')`); n != 0 {
		t.Errorf("class events: %d", n)
	}
	var payload string
	if err := f.owner.QueryRow(t.Context(), `SELECT payload::text FROM events WHERE topic = $1 AND type = $2 ORDER BY seq LIMIT 1`, realtime.UserTopic(c.amal), chat.EventMessage).Scan(&payload); err != nil ||
		payload != fmt.Sprintf(`{"id": "%s", "channel": "%s"}`, m1.ID, dm.ID) {
		t.Errorf("payload: %s %v", payload, err)
	}
	// A classmate: 404 on the DM's id, nothing leaked.
	want(t, "classmate reads", f.do("GET", msgsPath(dm.ID), "", c.badrC), http.StatusNotFound, "not_found")
	want(t, "classmate sends", f.post(dm.ID, "x-1", "x", c.badrC), http.StatusNotFound, "not_found")
	want(t, "classmate deletes", f.do("DELETE", "/app/chat/messages/"+m1.ID.String(), "", c.badrC), http.StatusNotFound, "not_found")

	// Own delete: told on both user: topics.
	want(t, "owner deletes hers", f.do("DELETE", "/app/chat/messages/"+m1.ID.String(), "", w.ProfA), http.StatusForbidden, "not_author")
	want(t, "delete", f.do("DELETE", "/app/chat/messages/"+m1.ID.String(), "", c.amalC), http.StatusNoContent, "")
	if f.userEvents(t, c.amal, chat.EventDeleted) != 1 || f.userEvents(t, prof, chat.EventDeleted) != 1 || f.events(t, c.class, chat.EventDeleted) != 0 {
		t.Error("chat.deleted topics")
	}

	// The owner's list: three more students write, in order; the newest
	// last message first, keyset on last_message_id.
	f.exec(t, `UPDATE accounts SET display_name = 'Amal Idrissi' WHERE id = $1`, c.amal)
	var order []uuid.UUID // oldest last message first
	order = append(order, dm.ID)
	for i := range 3 {
		_, _, sc := f.student(t, c.class, "active")
		d := f.dmOf(t, c.class, nil, sc, http.StatusCreated)
		msgOf(t, f.post(d.ID, fmt.Sprintf("s-%d", i), "Bonjour", sc))
		order = append(order, d.ID)
	}
	p := dmPageOf(t, f.do("GET", dmsPath(c.class)+"?limit=2", "", w.ProfA))
	if len(p.DMs) != 2 || !p.More || p.DMs[0].ChannelID != order[3] || p.DMs[1].ChannelID != order[2] {
		t.Fatalf("first page: %+v", p)
	}
	p2 := dmPageOf(t, f.do("GET", dmsPath(c.class)+"?limit=2&before="+p.DMs[1].LastMessageID.String(), "", w.ProfA))
	if len(p2.DMs) != 2 || p2.More || p2.DMs[0].ChannelID != order[1] || p2.DMs[1].ChannelID != order[0] {
		t.Errorf("second page: %+v", p2)
	}
	if last := p2.DMs[1]; last.MemberID != amalM || last.Name != "Amal Idrissi" || last.LastMessageID != m2.ID || last.LastMessageAt.IsZero() {
		t.Errorf("amal's row: %+v", last)
	}
	var email string
	if err := f.owner.QueryRow(t.Context(), `SELECT email FROM accounts WHERE id = $1`, c.amal).Scan(&email); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("GET", dmsPath(c.class), "", w.ProfA); strings.Contains(rec.Body.String(), email) || strings.Contains(rec.Body.String(), "photo") {
		t.Errorf("the list leaks: %s", rec.Body)
	}
	// A new message moves amal's DM to the top; badr's (no message) is not listed.
	msgOf(t, f.post(dm.ID, "dm-3", "Merci", c.amalC))
	if p := dmPageOf(t, f.do("GET", dmsPath(c.class), "", w.ProfA)); len(p.DMs) != 4 || p.DMs[0].ChannelID != dm.ID {
		t.Errorf("after a new message: %+v", p)
	}
	want(t, "bad limit", f.do("GET", dmsPath(c.class)+"?limit=51", "", w.ProfA), http.StatusBadRequest, "bad_limit")
	want(t, "bad cursor", f.do("GET", dmsPath(c.class)+"?before=x", "", w.ProfA), http.StatusBadRequest, "bad_cursor")
	want(t, "a student lists", f.do("GET", dmsPath(c.class), "", c.amalC), http.StatusForbidden, authz.CodeForbidden)

	// Off: the student is refused everything on the DM, the owner reads
	// (and lists) but sends nothing; the student's list drops the DM.
	f.dmSwitch(t, c.class, false)
	want(t, "student reads off", f.do("GET", msgsPath(dm.ID), "", c.amalC), http.StatusForbidden, "chat_disabled")
	want(t, "student sends off", f.post(dm.ID, "off-1", "x", c.amalC), http.StatusForbidden, "chat_disabled")
	want(t, "student deletes off", f.do("DELETE", "/app/chat/messages/"+m1.ID.String(), "", c.amalC), http.StatusForbidden, "chat_disabled")
	want(t, "student opens off", f.open(c.class, nil, c.amalC), http.StatusForbidden, "chat_disabled")
	want(t, "owner sends off", f.post(dm.ID, "off-2", "x", w.ProfA), http.StatusForbidden, "chat_disabled")
	want(t, "owner opens off", f.open(c.class, &amalM, w.ProfA), http.StatusForbidden, "chat_disabled")
	if p := pageOf(t, f.do("GET", msgsPath(dm.ID), "", w.ProfA)); len(p.Messages) != 3 {
		t.Errorf("owner reads off: %d", len(p.Messages))
	}
	if p := dmPageOf(t, f.do("GET", dmsPath(c.class), "", w.ProfA)); len(p.DMs) != 4 {
		t.Errorf("owner lists off: %d", len(p.DMs))
	}
	if ch := chatOf(t, f.do("GET", "/app/classes/"+c.class.String()+"/chat", "", c.amalC)); ch.DMEnabled || len(ch.Channels) != 1 {
		t.Errorf("amal's list off: %+v", ch)
	}
	// The class channel is not affected by the DM switch.
	if rec := f.post(c.channel, "cls-1", "Toujours là", c.amalC); rec.Code != http.StatusCreated {
		t.Errorf("class channel with DMs off: %d", rec.Code)
	}
	f.dmSwitch(t, c.class, true)

	// Read-only: no open, no send; reads stay.
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, c.class)
	want(t, "open archived", f.open(c.class, nil, c.amalC), http.StatusConflict, "class_read_only")
	want(t, "send archived", f.post(dm.ID, "ro-1", "x", c.amalC), http.StatusConflict, "class_read_only")
	if p := pageOf(t, f.do("GET", msgsPath(dm.ID), "", c.amalC)); len(p.Messages) != 3 {
		t.Errorf("archived reads: %d", len(p.Messages))
	}
	if ch := chatOf(t, f.do("GET", "/app/classes/"+c.class.String()+"/chat", "", c.amalC)); len(ch.Channels) != 2 || ch.Channels[1].CanSend {
		t.Errorf("archived list: %+v", ch)
	}
	f.exec(t, `UPDATE classes SET archived_at = NULL WHERE id = $1`, c.class)

	// Removed: 404 for both sides, out of the owner's list; back when the
	// member is active again, history kept.
	before := f.count(t, `SELECT count(*) FROM chat_messages WHERE channel_id = $1`, dm.ID)
	f.exec(t, `UPDATE class_members SET status = 'removed' WHERE id = $1`, amalM)
	want(t, "removed reads", f.do("GET", msgsPath(dm.ID), "", c.amalC), http.StatusNotFound, "not_found")
	want(t, "owner reads a removed member's", f.do("GET", msgsPath(dm.ID), "", w.ProfA), http.StatusNotFound, "not_found")
	want(t, "owner sends to a removed member", f.post(dm.ID, "rm-1", "x", w.ProfA), http.StatusNotFound, "not_found")
	want(t, "owner deletes in a removed member's", f.do("DELETE", "/app/chat/messages/"+m2.ID.String(), "", w.ProfA), http.StatusNotFound, "not_found")
	want(t, "owner opens a removed member's", f.open(c.class, &amalM, w.ProfA), http.StatusNotFound, "not_found")
	want(t, "removed opens", f.open(c.class, nil, c.amalC), http.StatusNotFound, "not_found")
	if p := dmPageOf(t, f.do("GET", dmsPath(c.class), "", w.ProfA)); len(p.DMs) != 3 {
		t.Errorf("list without the removed: %+v", p)
	}
	f.exec(t, `UPDATE class_members SET status = 'active' WHERE id = $1`, amalM)
	if p := pageOf(t, f.do("GET", msgsPath(dm.ID), "", w.ProfA)); len(p.Messages) != before {
		t.Errorf("back: %d of %d", len(p.Messages), before)
	}
	if again := f.dmOf(t, c.class, nil, c.amalC, http.StatusOK); again.ID != dm.ID {
		t.Errorf("back, the same DM: %+v", again)
	}
}

// TestChatDMAccess (IDOR and tenancy): a classmate, another class's
// student, a pending, rejected or removed member, a student of the org
// outside the class, a colleague and another org's professor reach
// neither the DM's messages nor its make nor the owner's list; the admin
// 403; impersonation cannot open; every route checks its access class.
func TestChatDMAccess(t *testing.T) {
	f := newFixture(t)
	w := f.w
	c := f.cohort(t)
	f.dmSwitch(t, c.class, true)
	amalM := memberOf(t, f, c.class, c.amal)
	dm := f.dmOf(t, c.class, nil, c.amalC, http.StatusCreated)
	m := msgOf(t, f.post(dm.ID, "dm-secret", "DM-SECRET", c.amalC))
	msgOf(t, f.post(dm.ID, "dm-reply", "DM-REPLY", w.ProfA))
	openBody := `{"member_id":"` + amalM.String() + `"}`

	for who, cookie := range map[string]*http.Cookie{
		"classmate": c.badrC, "other org": w.ProfB, "colleague": f.colleague(t), "another class's student": c.strangerC,
		"pending": c.pendC, "removed": c.remC, "rejected": c.rejC, "student of org A without class": w.StudentAC,
	} {
		t.Run(who, func(t *testing.T) {
			authztest.RunIDOR(t, f.h, cookie, []authztest.IDORCase{
				{Name: "messages", Method: "GET", Path: msgsPath(dm.ID), Leak: "DM-"},
				{Name: "send", Method: "POST", Path: msgsPath(dm.ID), Body: `{"client_id":"x-1","body":"intrus"}`},
				{Name: "delete", Method: "DELETE", Path: "/app/chat/messages/" + m.ID.String()},
				{Name: "open hers", Method: "POST", Path: dmsPath(c.class), Body: openBody, Leak: dm.ID.String()},
				{Name: "list", Method: "GET", Path: dmsPath(c.class), Leak: dm.ID.String()},
			})
		})
	}
	// The classmate reads the class's chat, without the DM.
	if rec := f.do("GET", "/app/classes/"+c.class.String()+"/chat", "", c.badrC); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), dm.ID.String()) {
		t.Errorf("classmate's chat: %d %s", rec.Code, rec.Body)
	}
	// Opening one's own: only an active member of this class.
	for who, ck := range map[string]*http.Cookie{"pending": c.pendC, "removed": c.remC, "rejected": c.rejC, "another class's student": c.strangerC, "outside": w.StudentAC} {
		want(t, who+" opens", f.open(c.class, nil, ck), http.StatusNotFound, "not_found")
	}
	// The owner cannot name a member of another class, nor a pending one.
	var otherM, pendM uuid.UUID
	if err := f.owner.QueryRow(t.Context(), `SELECT id FROM class_members WHERE class_id = $1 LIMIT 1`, c.other).Scan(&otherM); err != nil {
		t.Fatal(err)
	}
	if err := f.owner.QueryRow(t.Context(), `SELECT id FROM class_members WHERE class_id = $1 AND status = 'pending'`, c.class).Scan(&pendM); err != nil {
		t.Fatal(err)
	}
	want(t, "owner names another class's member", f.open(c.class, &otherM, w.ProfA), http.StatusNotFound, "not_found")
	want(t, "owner names a pending member", f.open(c.class, &pendM, w.ProfA), http.StatusNotFound, "not_found")
	want(t, "colleague names hers", f.open(c.class, &amalM, f.colleague(t)), http.StatusNotFound, "not_found")
	want(t, "admin opens", f.do("POST", dmsPath(c.class), openBody, w.AdminC), http.StatusForbidden, authz.CodeForbidden)
	want(t, "admin lists", f.do("GET", dmsPath(c.class), "", w.AdminC), http.StatusForbidden, authz.CodeForbidden)
	w.EnsureImpersonation(t)
	want(t, "impersonation opens", f.do("POST", dmsPath(c.class), "", w.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)

	if n := f.count(t, `SELECT count(*) FROM chat_channels WHERE kind = 'dm'`); n != 1 {
		t.Errorf("dm channels: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE channel_id = $1 AND deleted_at IS NULL`, dm.ID); n != 2 {
		t.Errorf("dm messages: %d", n)
	}
	if n := authztest.CheckRegistry(t, f.h, w, f.reg.Routes()); n < 7 {
		t.Errorf("checked %d routes", n)
	}
}

// TestChatDMOpenConcurrent: parallel opens of one member's DM by the
// student and the owner make one channel (one 201, the same id in every
// reply).
func TestChatDMOpenConcurrent(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	f.dmSwitch(t, c.class, true)
	amalM := memberOf(t, f, c.class, c.amal)
	var (
		wg      sync.WaitGroup
		created atomic.Int32
		mu      sync.Mutex
		ids     = map[uuid.UUID]int{}
	)
	for i := range 10 {
		wg.Go(func() {
			var rec *httptest.ResponseRecorder
			if i%2 == 0 {
				rec = f.open(c.class, nil, c.amalC)
			} else {
				rec = f.open(c.class, &amalM, f.w.ProfA)
			}
			switch rec.Code {
			case http.StatusCreated:
				created.Add(1)
			case http.StatusOK:
			default:
				t.Errorf("open: %d %s", rec.Code, rec.Body)
				return
			}
			var v struct{ Channel chat.Channel }
			_ = json.Unmarshal(rec.Body.Bytes(), &v)
			mu.Lock()
			ids[v.Channel.ID]++
			mu.Unlock()
		})
	}
	wg.Wait()
	if created.Load() != 1 || len(ids) != 1 {
		t.Errorf("%d created, ids %v", created.Load(), ids)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_channels WHERE member_id = $1`, amalM); n != 1 {
		t.Errorf("channels: %d", n)
	}
}

// TestChatDMStudentDeleted: a deleted student's DM channel goes with every
// message in it, the professor's included (decision 11); the class
// channel keeps her messages as tombstones.
func TestChatDMStudentDeleted(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	f.dmSwitch(t, c.class, true)
	amalM := memberOf(t, f, c.class, c.amal)
	dm := f.dmOf(t, c.class, nil, c.amalC, http.StatusCreated)
	msgOf(t, f.post(dm.ID, "dm-1", "Privé", c.amalC))
	msgOf(t, f.post(dm.ID, "dm-2", "Réponse", f.w.ProfA))
	msgOf(t, f.post(c.channel, "cls-1", "Public", c.amalC))
	f.exec(t, `UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now() - interval '8 days' WHERE id = $1`, c.amal)
	var tomb *uuid.UUID
	if err := f.owner.QueryRow(t.Context(), `SELECT app_purge_student($1)`, c.amal).Scan(&tomb); err != nil || tomb == nil {
		t.Fatalf("purge: %v %v", tomb, err)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_channels WHERE id = $1`, dm.ID); n != 0 {
		t.Errorf("dm channel kept")
	}
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE channel_id = $1`, dm.ID); n != 0 {
		t.Errorf("dm messages kept: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE channel_id = $1 AND sender_id IS NULL AND body = '' AND deleted_at IS NOT NULL`, c.channel); n != 1 {
		t.Errorf("class tombstones: %d", n)
	}
	if p := dmPageOf(t, f.do("GET", dmsPath(c.class), "", f.w.ProfA)); len(p.DMs) != 0 {
		t.Errorf("list after the deletion: %+v", p)
	}
	// Her membership stays with the "former" account: the owner cannot
	// make a new DM with it, and a DM left there (made before the fix) is
	// hidden from the owner's routes and list.
	want(t, "owner opens the former member's", f.open(c.class, &amalM, f.w.ProfA), http.StatusNotFound, "not_found")
	if n := f.count(t, `SELECT count(*) FROM chat_channels WHERE member_id = $1`, amalM); n != 0 {
		t.Errorf("a DM made with a deleted account: %d", n)
	}
	stale := uuid.New()
	f.exec(t, `INSERT INTO chat_channels (id, org_id, class_id, kind, member_id) VALUES ($1, $2, $3, 'dm', $4)`, stale, f.w.A.Org.ID, c.class, amalM)
	f.exec(t, `INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body) VALUES (app_uuid_v7(), $1, $2, $3, $4, 'stale-1', 'x')`,
		f.w.A.Org.ID, c.class, stale, f.w.A.Professor.ID)
	f.exec(t, `UPDATE chat_channels SET last_message_id = (SELECT id FROM chat_messages WHERE channel_id = $1) WHERE id = $1`, stale)
	want(t, "owner reads it", f.do("GET", msgsPath(stale), "", f.w.ProfA), http.StatusNotFound, "not_found")
	want(t, "owner sends to it", f.post(stale, "stale-2", "x", f.w.ProfA), http.StatusNotFound, "not_found")
	if p := dmPageOf(t, f.do("GET", dmsPath(c.class), "", f.w.ProfA)); len(p.DMs) != 0 {
		t.Errorf("list with a deleted account's DM: %+v", p)
	}
}

// TestChatDMSocket: a DM sent over the socket reaches the student's and
// the owner's sockets on their user: topics, never a classmate's.
func TestChatDMSocket(t *testing.T) {
	f := newFixture(t)
	w := f.w
	dial, _ := f.sockets(t)
	c := f.cohort(t)
	f.dmSwitch(t, c.class, true)
	dm := f.dmOf(t, c.class, nil, c.amalC, http.StatusCreated)
	amal, badr, prof := dial(c.amalC), dial(c.badrC), dial(w.ProfA)

	m := ackMessage(t, send(t, amal, dm.ID, "s-1", "Privé"))
	for who, x := range map[string]struct {
		cl      *client
		account uuid.UUID
	}{"amal": {amal, c.amal}, "prof": {prof, w.A.Professor.ID}} {
		e := next(t, x.cl, chat.EventMessage)
		var p map[string]uuid.UUID
		if err := json.Unmarshal(e.Data, &p); err != nil || e.Topic != realtime.UserTopic(x.account) || p["channel"] != dm.ID || p["id"] != m.ID {
			t.Errorf("%s got %s", who, e.raw)
		}
	}
	quiet(t, badr, chat.EventMessage)
	if a := send(t, badr, dm.ID, "b-1", "intrus"); ackCode(a) != "not_found" {
		t.Errorf("classmate sends: %s", a.raw)
	}
	ackMessage(t, send(t, prof, dm.ID, "p-1", "Réponse"))
	next(t, amal, chat.EventMessage)
	quiet(t, badr, chat.EventMessage)
	if n := f.events(t, c.class, chat.EventMessage); n != 0 {
		t.Errorf("class topic events: %d", n)
	}
}
