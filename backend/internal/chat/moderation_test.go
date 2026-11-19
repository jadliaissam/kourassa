package chat_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/chat"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
)

func delPath(m uuid.UUID) string    { return "/app/chat/messages/" + m.String() }
func reportPath(m uuid.UUID) string { return "/app/chat/messages/" + m.String() + "/report" }
func mutePath(class, member uuid.UUID) string {
	return "/app/classes/" + class.String() + "/members/" + member.String() + "/chat-mute"
}
func reportsPath(class uuid.UUID) string { return "/app/classes/" + class.String() + "/chat/reports" }
func handledPath(class, report uuid.UUID) string {
	return reportsPath(class) + "/" + report.String() + "/handled"
}

type reportPage struct {
	Reports []chat.Report
	More    bool
}

func reportsOf(t *testing.T, rec *httptest.ResponseRecorder) reportPage {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("reports: %d %s", rec.Code, rec.Body)
	}
	var p reportPage
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func reportIDOf(t *testing.T, rec *httptest.ResponseRecorder) uuid.UUID {
	t.Helper()
	if rec.Code != http.StatusCreated {
		t.Fatalf("report: %d %s", rec.Code, rec.Body)
	}
	var v struct {
		Report struct {
			ID        uuid.UUID
			CreatedAt time.Time `json:"created_at"`
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil || v.Report.ID == uuid.Nil || v.Report.CreatedAt.IsZero() {
		t.Fatalf("report: %s %v", rec.Body, err)
	}
	return v.Report.ID
}

func muteOf(t *testing.T, rec *httptest.ResponseRecorder) chat.Mute {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("mute: %d %s", rec.Code, rec.Body)
	}
	var v struct{ Mute chat.Mute }
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v.Mute
}

// TestChatModerationDelete: the owner deletes another's message in the
// class channel and in a DM (tombstone "professor", body and file gone from
// every read, the file released, chat.deleted told, audited without the
// body); their own is not audited; a classmate, a colleague and an
// impersonation cannot; the owner still moderates while the switch is off;
// a read-only class refuses.
func TestChatModerationDelete(t *testing.T) {
	f := newFixture(t)
	w := f.w
	store := f.withFiles(t)
	c := f.cohort(t)
	f.dmSwitch(t, c.class, true)

	secret := msgOf(t, f.post(c.channel, "a-1", "SECRET-BODY", c.amalC))
	file := f.attach(t, store, c.channel, "photo.png", c.amalC)
	withFile := msgOf(t, f.postFile(c.channel, "a-2", "SECRET-CAPTION", file, c.amalC))
	badrs := msgOf(t, f.post(c.channel, "b-1", "Badr", c.badrC))
	own := msgOf(t, f.post(c.channel, "p-1", "Mien", w.ProfA))
	dm := f.dmOf(t, c.class, nil, c.amalC, http.StatusCreated)
	dmMsg := msgOf(t, f.post(dm.ID, "a-dm-1", "SECRET-DM", c.amalC))

	// Nobody else moderates.
	want(t, "a classmate", f.do("DELETE", delPath(secret.ID), "", c.badrC), http.StatusForbidden, "not_author")
	want(t, "a colleague", f.do("DELETE", delPath(secret.ID), "", f.colleague(t)), http.StatusNotFound, "not_found")
	want(t, "another org", f.do("DELETE", delPath(secret.ID), "", w.ProfB), http.StatusNotFound, "not_found")
	want(t, "admin", f.do("DELETE", delPath(secret.ID), "", w.AdminC), http.StatusForbidden, authz.CodeForbidden)
	w.EnsureImpersonation(t)
	want(t, "impersonation", f.do("DELETE", delPath(secret.ID), "", w.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE deleted_at IS NOT NULL`); n != 0 {
		t.Fatalf("%d deleted by refused calls", n)
	}

	// The owner deletes amal's two class messages and her DM message.
	for _, m := range []chat.Message{secret, withFile} {
		want(t, "owner deletes", f.do("DELETE", delPath(m.ID), "", w.ProfA), http.StatusNoContent, "")
	}
	want(t, "owner deletes in the DM", f.do("DELETE", delPath(dmMsg.ID), "", w.ProfA), http.StatusNoContent, "")
	want(t, "again", f.do("DELETE", delPath(secret.ID), "", w.ProfA), http.StatusNoContent, "")
	want(t, "own", f.do("DELETE", delPath(own.ID), "", w.ProfA), http.StatusNoContent, "")

	if n := f.events(t, c.class, chat.EventDeleted); n != 3 {
		t.Errorf("class deleted events: %d", n)
	}
	if n := f.userEvents(t, c.amal, chat.EventDeleted); n != 1 {
		t.Errorf("DM deleted events (amal): %d", n)
	}
	if n := f.userEvents(t, w.A.Professor.ID, chat.EventDeleted); n != 1 {
		t.Errorf("DM deleted events (owner): %d", n)
	}
	// Audited once each, for another's message only, without the body.
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'chat.message_deleted'`); n != 3 {
		t.Errorf("audits: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'chat.message_deleted' AND target_type = 'chat_message' AND target_id = $1
		AND actor_id = $2 AND meta->>'channel' = $3 AND meta->>'member' = $4 AND meta->>'class' = $5 AND NOT meta ? 'sender'`,
		secret.ID, w.A.Professor.ID, c.channel.String(), memberOf(t, f, c.class, c.amal).String(), c.class.String()); n != 1 {
		t.Errorf("audit of the class message: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'chat.message_deleted' AND target_id = $1 AND meta->>'channel' = $2`, dmMsg.ID, dm.ID.String()); n != 1 {
		t.Errorf("audit of the DM message: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE meta::text LIKE '%SECRET%'`); n != 0 {
		t.Errorf("a body in the audit log")
	}
	// Never the sender's account id (M8-T06a: the audit log outlives her
	// deletion; the member row moves to the "former" account).
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'chat.message_deleted' AND meta::text LIKE '%' || $1::text || '%'`, c.amal); n != 0 {
		t.Errorf("the sender's account id in %d chat.message_deleted rows", n)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'chat.message_deleted' AND target_id = $1`, own.ID); n != 0 {
		t.Errorf("own deletion audited")
	}

	// Every read: the tombstone, by "professor", no body, no file.
	for who, cookie := range map[string]*http.Cookie{"badr": c.badrC, "amal": c.amalC, "owner": w.ProfA} {
		rec := f.do("GET", msgsPath(c.channel), "", cookie)
		if strings.Contains(rec.Body.String(), "SECRET") || strings.Contains(rec.Body.String(), "photo.png") {
			t.Errorf("%s reads a deleted body: %s", who, rec.Body)
		}
		for _, m := range pageOf(t, rec).Messages {
			switch m.ID {
			case secret.ID, withFile.ID:
				if m.Deleted == nil || m.Deleted.By != "professor" || m.Body != "" || m.File != nil || m.Sender == nil || m.Sender.ID != c.amal {
					t.Errorf("%s: tombstone %+v", who, m)
				}
			case own.ID:
				if m.Deleted == nil || m.Deleted.By != "author" {
					t.Errorf("%s: own tombstone %+v", who, m)
				}
			case badrs.ID:
				if m.Deleted != nil {
					t.Errorf("%s: badr's deleted", who)
				}
			}
		}
	}
	rec := f.do("GET", msgsPath(dm.ID), "", c.amalC)
	if p := pageOf(t, rec); len(p.Messages) != 1 || p.Messages[0].Deleted == nil || p.Messages[0].Deleted.By != "professor" || strings.Contains(rec.Body.String(), "SECRET") {
		t.Errorf("DM tombstone: %s", rec.Body)
	}
	// The resend of a deleted message returns the tombstone (no body).
	if m := msgOf(t, f.post(c.channel, "a-1", "SECRET-BODY", c.amalC)); m.Body != "" || m.Deleted == nil || m.Deleted.By != "professor" {
		t.Errorf("resend: %+v", m)
	}
	// The file is released and no longer downloads.
	if n := f.refCount(t, file); n != 0 {
		t.Errorf("ref_count %d", n)
	}
	for _, cookie := range []*http.Cookie{c.amalC, c.badrC, w.ProfA} {
		if code := f.download(file, cookie); code != http.StatusNotFound {
			t.Errorf("download after the deletion: %d", code)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE body LIKE 'SECRET%'`); n != 0 {
		t.Errorf("bodies kept: %d", n)
	}

	// Off: the owner still moderates; read-only: 409.
	f.turn(t, c.class, false)
	want(t, "owner deletes while off", f.do("DELETE", delPath(badrs.ID), "", w.ProfA), http.StatusNoContent, "")
	f.turn(t, c.class, true)
	late := msgOf(t, f.post(c.channel, "b-2", "Tard", c.badrC))
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, c.class)
	want(t, "archived", f.do("DELETE", delPath(late.ID), "", w.ProfA), http.StatusConflict, "class_read_only")
}

// TestChatMute: the owner mutes a student (audited, told on her user:
// topic only); she reads the class channel and cannot post there (REST and
// upload; the socket in TestChatMuteSocket), her DM still works, her list
// says muted; the owner's member reads carry it; unmute restores; nobody
// else mutes.
func TestChatMute(t *testing.T) {
	f := newFixture(t)
	w := f.w
	store := f.withFiles(t)
	c := f.cohort(t)
	f.dmSwitch(t, c.class, true)
	amalM := memberOf(t, f, c.class, c.amal)
	badrM := memberOf(t, f, c.class, c.badr)
	dm := f.dmOf(t, c.class, nil, c.amalC, http.StatusCreated)
	base := "/app/classes/" + c.class.String()
	before := msgOf(t, f.post(c.channel, "a-0", "Avant", c.amalC))

	// Refusals first: nothing is written.
	want(t, "no body", f.do("PUT", mutePath(c.class, amalM), `{}`, w.ProfA), http.StatusBadRequest, "invalid_mute")
	want(t, "a student", f.do("PUT", mutePath(c.class, amalM), `{"muted":true}`, c.badrC), http.StatusForbidden, authz.CodeForbidden)
	want(t, "a colleague", f.do("PUT", mutePath(c.class, amalM), `{"muted":true}`, f.colleague(t)), http.StatusNotFound, "")
	want(t, "another org", f.do("PUT", mutePath(c.class, amalM), `{"muted":true}`, w.ProfB), http.StatusNotFound, "")
	want(t, "admin", f.do("PUT", mutePath(c.class, amalM), `{"muted":true}`, w.AdminC), http.StatusForbidden, authz.CodeForbidden)
	w.EnsureImpersonation(t)
	want(t, "impersonation", f.do("PUT", mutePath(c.class, amalM), `{"muted":true}`, w.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)
	want(t, "a removed member", f.do("PUT", mutePath(c.class, c.remMember), `{"muted":true}`, w.ProfA), http.StatusNotFound, "not_found")
	want(t, "an unknown member", f.do("PUT", mutePath(c.class, uuid.New()), `{"muted":true}`, w.ProfA), http.StatusNotFound, "not_found")
	_, otherM, _ := f.student(t, c.other, "active")
	want(t, "another class's member", f.do("PUT", mutePath(c.class, otherM), `{"muted":true}`, w.ProfA), http.StatusNotFound, "not_found")
	want(t, "a bad member id", f.do("PUT", "/app/classes/"+c.class.String()+"/members/x/chat-mute", `{"muted":true}`, w.ProfA), http.StatusNotFound, "not_found")
	if n := f.count(t, `SELECT count(*) FROM class_members WHERE chat_muted_at IS NOT NULL`); n != 0 {
		t.Fatalf("muted by a refused call: %d", n)
	}

	// Mute: audited and told once; a second mute changes nothing.
	m := muteOf(t, f.do("PUT", mutePath(c.class, amalM), `{"muted":true}`, w.ProfA))
	if !m.Muted || m.MutedAt == nil || m.MemberID != amalM {
		t.Errorf("mute: %+v", m)
	}
	if again := muteOf(t, f.do("PUT", mutePath(c.class, amalM), `{"muted":true}`, w.ProfA)); !again.Muted || !again.MutedAt.Equal(*m.MutedAt) {
		t.Errorf("mute again: %+v", again)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'chat.member_muted' AND target_id = $1 AND meta->>'member' = $2`, c.class, amalM.String()); n != 1 {
		t.Errorf("mute audits: %d", n)
	}
	if n := f.userEvents(t, c.amal, chat.EventMute); n != 1 {
		t.Errorf("mute events: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM events WHERE type = $1 AND topic <> $2`, chat.EventMute, "user:"+c.amal.String()); n != 0 {
		t.Errorf("mute told elsewhere: %d", n)
	}

	// Her list: muted, the class channel read-only for her, the DM open.
	ch := chatOf(t, f.do("GET", base+"/chat", "", c.amalC))
	if !ch.Muted || len(ch.Channels) != 2 || ch.Channels[0].CanSend || !ch.Channels[1].CanSend {
		t.Errorf("her list: %+v", ch)
	}
	if b := chatOf(t, f.do("GET", base+"/chat", "", c.badrC)); b.Muted || !b.Channels[0].CanSend {
		t.Errorf("badr's list: %+v", b)
	}
	if o := chatOf(t, f.do("GET", base+"/chat", "", w.ProfA)); o.Muted || !o.Channels[0].CanSend {
		t.Errorf("owner's list: %+v", o)
	}
	// Sends: refused in the class channel, the DM works; she still reads.
	want(t, "muted sends", f.post(c.channel, "m-1", "x", c.amalC), http.StatusForbidden, "chat_muted")
	want(t, "muted signs an upload", f.sign(c.channel, "a.png", 10, c.amalC), http.StatusForbidden, "chat_muted")
	if rec := f.post(dm.ID, "m-dm", "Monsieur ?", c.amalC); rec.Code != http.StatusCreated {
		t.Errorf("muted DM: %d %s", rec.Code, rec.Body)
	}
	f.attach(t, store, dm.ID, "dm.png", c.amalC)
	if rec := f.post(c.channel, "b-1", "Badr parle", c.badrC); rec.Code != http.StatusCreated {
		t.Errorf("badr: %d", rec.Code)
	}
	if p := pageOf(t, f.do("GET", msgsPath(c.channel), "", c.amalC)); len(p.Messages) != 2 {
		t.Errorf("muted reads: %+v", p)
	}
	// A refused send stores nothing; her own delete still works.
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE sender_id = $1 AND channel_id = $2 AND id <> $3`, c.amal, c.channel, before.ID); n != 0 {
		t.Errorf("stored while muted: %d", n)
	}
	want(t, "muted deletes her own", f.do("DELETE", delPath(before.ID), "", c.amalC), http.StatusNoContent, "")
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE id = $1 AND deleted_by = $2`, before.ID, c.amal); n != 1 {
		t.Errorf("her own delete while muted")
	}
	// Refused class sends do not use the send limit: past it, her DM
	// still goes through.
	for i := range chat.DefaultSendRate + 1 {
		want(t, "muted send", f.post(c.channel, fmt.Sprintf("mx-%d", i), "x", c.amalC), http.StatusForbidden, "chat_muted")
	}
	if rec := f.post(dm.ID, "m-dm-2", "Toujours là", c.amalC); rec.Code != http.StatusCreated {
		t.Errorf("DM after %d muted attempts: %d %s", chat.DefaultSendRate+1, rec.Code, rec.Body)
	}

	// The owner's member reads.
	var list struct {
		Members []classes.Member
	}
	if err := json.Unmarshal(f.do("GET", base+"/members", "", w.ProfA).Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	for _, x := range list.Members {
		if (x.ID == amalM) != (x.ChatMutedAt != nil) {
			t.Errorf("member list: %+v", x)
		}
	}
	var details struct {
		Member map[string]any
	}
	if err := json.Unmarshal(f.do("GET", base+"/members/"+amalM.String(), "", w.ProfA).Body.Bytes(), &details); err != nil || details.Member["chat_muted_at"] == nil {
		t.Errorf("details: %+v %v", details, err)
	}
	if err := json.Unmarshal(f.do("GET", base+"/members/"+badrM.String(), "", w.ProfA).Body.Bytes(), &details); err != nil || details.Member["chat_muted_at"] != nil {
		t.Errorf("badr's details: %+v %v", details, err)
	}

	// Unmute: audited, told, sends again.
	if u := muteOf(t, f.do("PUT", mutePath(c.class, amalM), `{"muted":false}`, w.ProfA)); u.Muted || u.MutedAt != nil {
		t.Errorf("unmute: %+v", u)
	}
	muteOf(t, f.do("PUT", mutePath(c.class, amalM), `{"muted":false}`, w.ProfA))
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'chat.member_unmuted' AND target_id = $1`, c.class); n != 1 {
		t.Errorf("unmute audits: %d", n)
	}
	if n := f.userEvents(t, c.amal, chat.EventMute); n != 2 {
		t.Errorf("mute events: %d", n)
	}
	if ch := chatOf(t, f.do("GET", base+"/chat", "", c.amalC)); ch.Muted || !ch.Channels[0].CanSend {
		t.Errorf("unmuted list: %+v", ch)
	}
	if rec := f.post(c.channel, "m-2", "Pardon", c.amalC); rec.Code != http.StatusCreated {
		t.Errorf("unmuted send: %d %s", rec.Code, rec.Body)
	}

	// A read-only class refuses the mute.
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, c.class)
	want(t, "archived", f.do("PUT", mutePath(c.class, amalM), `{"muted":true}`, w.ProfA), http.StatusConflict, "class_read_only")
}

// TestChatMuteSocket: a muted student's chat.send is acked chat_muted in
// the class channel and passes in her DM; the mute reaches her socket live
// (chat.mute on her user: topic), never a classmate's.
func TestChatMuteSocket(t *testing.T) {
	f := newFixture(t)
	w := f.w
	dial, do := f.sockets(t)
	c := f.cohort(t)
	f.dmSwitch(t, c.class, true)
	dm := f.dmOf(t, c.class, nil, c.amalC, http.StatusCreated)
	amal, badr := dial(c.amalC), dial(c.badrC)

	if code := do("PUT", mutePath(c.class, memberOf(t, f, c.class, c.amal)), `{"muted":true}`, w.ProfA); code != http.StatusOK {
		t.Fatalf("mute: %d", code)
	}
	e := next(t, amal, chat.EventMute)
	var p map[string]uuid.UUID
	if err := json.Unmarshal(e.Data, &p); err != nil || p["class"] != c.class || len(p) != 1 {
		t.Errorf("event: %s", e.raw)
	}
	quiet(t, badr, chat.EventMute)
	if a := send(t, amal, c.channel, "s-1", "x"); ackCode(a) != "chat_muted" {
		t.Errorf("muted socket send: %s", a.raw)
	}
	ackMessage(t, send(t, amal, dm.ID, "s-dm", "Privé"))
	ackMessage(t, send(t, badr, c.channel, "b-1", "Badr"))
}

// TestChatReports: a student reports another's live class-channel message
// once (the owner's bell, once, with ids only); her own, a DM's, a deleted
// one and a second report are refused; the owner lists them (open and
// handled, keyset) and marks them handled (idempotent); nobody else reads
// or handles them.
func TestChatReports(t *testing.T) {
	f := newFixture(t)
	w := f.w
	c := f.cohort(t)
	f.dmSwitch(t, c.class, true)
	prof := msgOf(t, f.post(c.channel, "p-1", "Consigne", w.ProfA))
	b1 := msgOf(t, f.post(c.channel, "b-1", "SECRET-INSULT", c.badrC))
	b2 := msgOf(t, f.post(c.channel, "b-2", "Effacé", c.badrC))
	a1 := msgOf(t, f.post(c.channel, "a-1", "Le mien", c.amalC))
	dm := f.dmOf(t, c.class, nil, c.amalC, http.StatusCreated)
	dmMsg := msgOf(t, f.post(dm.ID, "p-dm", "Privé", w.ProfA))
	want(t, "badr deletes b2", f.do("DELETE", delPath(b2.ID), "", c.badrC), http.StatusNoContent, "")

	// Amal reports badr's message, with a reason.
	r1 := reportIDOf(t, f.do("POST", reportPath(b1.ID), `{"reason":"  Insultant\r\n "}`, c.amalC))
	want(t, "again", f.do("POST", reportPath(b1.ID), `{}`, c.amalC), http.StatusConflict, "already_reported")
	if n := f.count(t, `SELECT count(*) FROM chat_reports WHERE id = $1 AND reason = 'Insultant' AND reporter_id = $2 AND class_id = $3 AND handled_at IS NULL`, r1, c.amal, c.class); n != 1 {
		t.Errorf("stored report")
	}
	// The owner's bell: once, ids and the class's title only.
	if n := f.count(t, `SELECT count(*) FROM notifications WHERE kind = $1`, chat.NotifyReported); n != 1 {
		t.Errorf("notifications: %d", n)
	}
	var payload string
	if err := f.owner.QueryRow(t.Context(), `SELECT payload::text FROM notifications WHERE kind = $1 AND account_id = $2 AND class_id = $3`,
		chat.NotifyReported, w.A.Professor.ID, c.class).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	var pl map[string]string
	if err := json.Unmarshal([]byte(payload), &pl); err != nil || pl["class"] != c.class.String() || pl["channel"] != c.channel.String() ||
		pl["message"] != b1.ID.String() || pl["report"] != r1.String() || pl["class_title"] != "L3" || len(pl) != 5 || strings.Contains(payload, "SECRET") || strings.Contains(payload, "Insultant") {
		t.Errorf("payload: %s", payload)
	}
	if n := f.userEvents(t, w.A.Professor.ID, notify.Created); n != 1 {
		t.Errorf("bell events: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM jobs WHERE kind = 'send_email'`); n != 0 {
		t.Errorf("emails: %d", n)
	}

	// Refusals.
	want(t, "own", f.do("POST", reportPath(a1.ID), "", c.amalC), http.StatusBadRequest, "not_reportable")
	want(t, "a DM's", f.do("POST", reportPath(dmMsg.ID), "", c.amalC), http.StatusBadRequest, "not_reportable")
	want(t, "deleted", f.do("POST", reportPath(b2.ID), "", c.amalC), http.StatusConflict, "message_deleted")
	want(t, "long reason", f.do("POST", reportPath(prof.ID), fmt.Sprintf(`{"reason":%q}`, strings.Repeat("é", chat.MaxReason+1)), c.amalC), http.StatusBadRequest, "invalid_reason")
	want(t, "control in the reason", f.do("POST", reportPath(prof.ID), `{"reason":"a\u0007b"}`, c.amalC), http.StatusBadRequest, "invalid_reason")
	want(t, "bidi in the reason", f.do("POST", reportPath(prof.ID), `{"reason":"a‮b"}`, c.amalC), http.StatusBadRequest, "invalid_reason")
	want(t, "the owner", f.do("POST", reportPath(b1.ID), "", w.ProfA), http.StatusForbidden, authz.CodeForbidden)
	want(t, "a colleague", f.do("POST", reportPath(b1.ID), "", f.colleague(t)), http.StatusForbidden, authz.CodeForbidden)
	want(t, "admin", f.do("POST", reportPath(b1.ID), "", w.AdminC), http.StatusForbidden, authz.CodeForbidden)
	for who, cookie := range map[string]*http.Cookie{"pending": c.pendC, "removed": c.remC, "rejected": c.rejC, "another class": c.strangerC, "org student": w.StudentAC} {
		want(t, who, f.do("POST", reportPath(b1.ID), "", cookie), http.StatusNotFound, "not_found")
	}
	want(t, "unknown message", f.do("POST", reportPath(uuid.New()), "", c.amalC), http.StatusNotFound, "not_found")
	// A 300-character reason passes; the professor's message is reportable.
	r2 := reportIDOf(t, f.do("POST", reportPath(prof.ID), fmt.Sprintf(`{"reason":%q}`, strings.Repeat("é", chat.MaxReason)), c.badrC))
	if n := f.count(t, `SELECT count(*) FROM notifications WHERE kind = $1`, chat.NotifyReported); n != 2 {
		t.Errorf("notifications: %d", n)
	}

	// Off: 403 chat_disabled; a muted student still reports.
	f.turn(t, c.class, false)
	want(t, "off", f.do("POST", reportPath(prof.ID), "", c.amalC), http.StatusForbidden, "chat_disabled")
	f.turn(t, c.class, true)
	muteOf(t, f.do("PUT", mutePath(c.class, memberOf(t, f, c.class, c.amal)), `{"muted":true}`, w.ProfA))
	r3 := reportIDOf(t, f.do("POST", reportPath(prof.ID), "", c.amalC))

	// The owner's list: open, newest first, the message and the reporter.
	p := reportsOf(t, f.do("GET", reportsPath(c.class), "", w.ProfA))
	if len(p.Reports) != 3 || p.More || p.Reports[0].ID != r3 || p.Reports[1].ID != r2 || p.Reports[2].ID != r1 {
		t.Fatalf("open: %+v", p)
	}
	x := p.Reports[2]
	if x.Message.ID != b1.ID || x.Message.Body != "SECRET-INSULT" || x.Message.Sender == nil || x.Message.Sender.ID != c.badr || x.Message.Sender.Name == "" ||
		x.Reporter.ID != c.amal || x.Reporter.Name == "" || x.Reason == nil || *x.Reason != "Insultant" || x.HandledAt != nil || x.Created.IsZero() {
		t.Errorf("report: %+v", x)
	}
	if p.Reports[0].Reason != nil || p.Reports[0].Message.Sender.Role != "professor" || !p.Reports[0].Message.Mine {
		t.Errorf("report on the professor's: %+v", p.Reports[0])
	}
	// Keyset pages.
	p = reportsOf(t, f.do("GET", reportsPath(c.class)+"?status=open&limit=2", "", w.ProfA))
	if len(p.Reports) != 2 || !p.More || p.Reports[1].ID != r2 {
		t.Errorf("page 1: %+v", p)
	}
	p = reportsOf(t, f.do("GET", reportsPath(c.class)+"?limit=2&before="+r2.String(), "", w.ProfA))
	if len(p.Reports) != 1 || p.More || p.Reports[0].ID != r1 {
		t.Errorf("page 2: %+v", p)
	}
	want(t, "bad status", f.do("GET", reportsPath(c.class)+"?status=all", "", w.ProfA), http.StatusBadRequest, "bad_status")
	want(t, "bad limit", f.do("GET", reportsPath(c.class)+"?limit=0", "", w.ProfA), http.StatusBadRequest, "bad_limit")
	want(t, "bad cursor", f.do("GET", reportsPath(c.class)+"?before=x", "", w.ProfA), http.StatusBadRequest, "bad_cursor")

	// The owner deletes the reported message: the list shows the tombstone.
	want(t, "owner deletes b1", f.do("DELETE", delPath(b1.ID), "", w.ProfA), http.StatusNoContent, "")
	rec := f.do("GET", reportsPath(c.class), "", w.ProfA)
	if strings.Contains(rec.Body.String(), "SECRET") {
		t.Errorf("a deleted body in the reports: %s", rec.Body)
	}
	if x := reportsOf(t, rec).Reports[2]; x.Message.Deleted == nil || x.Message.Deleted.By != "professor" || x.Message.Body != "" {
		t.Errorf("deleted in the list: %+v", x.Message)
	}

	// Handled: idempotent, audited once; moves to the handled list.
	var h struct {
		Report struct {
			ID        uuid.UUID
			HandledAt *time.Time `json:"handled_at"`
		}
	}
	rec = f.do("PUT", handledPath(c.class, r1), "", w.ProfA)
	if err := json.Unmarshal(rec.Body.Bytes(), &h); rec.Code != http.StatusOK || err != nil || h.Report.ID != r1 || h.Report.HandledAt == nil {
		t.Fatalf("handled: %d %s", rec.Code, rec.Body)
	}
	first := *h.Report.HandledAt
	rec = f.do("PUT", handledPath(c.class, r1), "", w.ProfA)
	if err := json.Unmarshal(rec.Body.Bytes(), &h); rec.Code != http.StatusOK || err != nil || !h.Report.HandledAt.Equal(first) {
		t.Errorf("handled again: %d %s", rec.Code, rec.Body)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'chat.report_handled' AND target_id = $1 AND meta->>'report' = $2`, c.class, r1.String()); n != 1 {
		t.Errorf("handled audits: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_reports WHERE id = $1 AND handled_by = $2`, r1, w.A.Professor.ID); n != 1 {
		t.Errorf("handled_by")
	}
	if p := reportsOf(t, f.do("GET", reportsPath(c.class), "", w.ProfA)); len(p.Reports) != 2 {
		t.Errorf("open after: %+v", p)
	}
	if p := reportsOf(t, f.do("GET", reportsPath(c.class)+"?status=handled", "", w.ProfA)); len(p.Reports) != 1 || p.Reports[0].ID != r1 || p.Reports[0].HandledAt == nil {
		t.Errorf("handled list: %+v", p)
	}
	want(t, "unknown report", f.do("PUT", handledPath(c.class, uuid.New()), "", w.ProfA), http.StatusNotFound, "not_found")
	// Another class's id with this report: 404.
	f.turn(t, c.other, true)
	want(t, "another class", f.do("PUT", handledPath(c.other, r2), "", w.ProfA), http.StatusNotFound, "not_found")
	if p := reportsOf(t, f.do("GET", reportsPath(c.other), "", w.ProfA)); len(p.Reports) != 0 {
		t.Errorf("another class's list: %+v", p)
	}

	// Nobody else reads or handles them.
	want(t, "student lists", f.do("GET", reportsPath(c.class), "", c.amalC), http.StatusForbidden, authz.CodeForbidden)
	want(t, "student handles", f.do("PUT", handledPath(c.class, r2), "", c.amalC), http.StatusForbidden, authz.CodeForbidden)
	want(t, "admin lists", f.do("GET", reportsPath(c.class), "", w.AdminC), http.StatusForbidden, authz.CodeForbidden)
	w.EnsureImpersonation(t)
	if p := reportsOf(t, f.do("GET", reportsPath(c.class), "", w.ImpersonatingA)); len(p.Reports) != 2 {
		t.Errorf("impersonation reads: %+v", p)
	}
	want(t, "impersonation handles", f.do("PUT", handledPath(c.class, r2), "", w.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)
	for who, cookie := range map[string]*http.Cookie{"colleague": f.colleague(t), "other org": w.ProfB} {
		t.Run(who, func(t *testing.T) {
			authztest.RunIDOR(t, f.h, cookie, []authztest.IDORCase{
				{Name: "list", Method: "GET", Path: reportsPath(c.class), Leak: "Insultant"},
				{Name: "handled", Method: "PUT", Path: handledPath(c.class, r2)},
				{Name: "mute", Method: "PUT", Path: mutePath(c.class, memberOf(t, f, c.class, c.badr)), Body: `{"muted":true}`},
			})
		})
	}
	if n := f.count(t, `SELECT count(*) FROM chat_reports WHERE handled_at IS NOT NULL`); n != 1 {
		t.Errorf("handled by intruders: %d", n)
	}

	// Read-only: the list reads, the writes 409.
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, c.class)
	reportsOf(t, f.do("GET", reportsPath(c.class), "", w.ProfA))
	want(t, "archived handles", f.do("PUT", handledPath(c.class, r2), "", w.ProfA), http.StatusConflict, "class_read_only")
	want(t, "archived reports", f.do("POST", reportPath(b1.ID), "", c.badrC), http.StatusConflict, "class_read_only")
}

// TestChatReportsDeletion: a deleted student's reports go with her
// account; reports on her messages stay, on the tombstones (no body); a
// class purge takes the class's reports.
func TestChatReportsDeletion(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	hers := msgOf(t, f.post(c.channel, "a-1", "SECRET-HERS", c.amalC))
	badrs := msgOf(t, f.post(c.channel, "b-1", "Badr", c.badrC))
	reportIDOf(t, f.do("POST", reportPath(badrs.ID), `{"reason":"Spam"}`, c.amalC))
	onHers := reportIDOf(t, f.do("POST", reportPath(hers.ID), "", c.badrC))

	f.exec(t, `UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now() - interval '8 days' WHERE id = $1`, c.amal)
	var tomb *uuid.UUID
	if err := f.owner.QueryRow(t.Context(), `SELECT app_purge_student($1)`, c.amal).Scan(&tomb); err != nil || tomb == nil {
		t.Fatalf("purge: %v %v", tomb, err)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_reports`); n != 1 {
		t.Errorf("reports after her deletion: %d", n)
	}
	rec := f.do("GET", reportsPath(c.class), "", f.w.ProfA)
	p := reportsOf(t, rec)
	if len(p.Reports) != 1 || p.Reports[0].ID != onHers || p.Reports[0].Message.Sender != nil || p.Reports[0].Message.Deleted == nil ||
		p.Reports[0].Message.Deleted.By != "account" || strings.Contains(rec.Body.String(), "SECRET") {
		t.Errorf("reports on her messages: %s", rec.Body)
	}

	// The class purge (archived, past its date) takes them.
	f.exec(t, `UPDATE classes SET archived_at = now() - interval '400 days', purge_at = now() - interval '1 minute', purge_notice_at = now() - interval '60 days' WHERE id = $1`, c.class)
	var n int
	if err := f.owner.QueryRow(t.Context(), `SELECT count(*) FROM app_purge_class($1, $2)`, c.class, f.w.A.Org.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_reports`); n != 0 {
		t.Errorf("reports after the purge: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM classes WHERE id = $1`, c.class); n != 0 {
		t.Errorf("the class was not purged")
	}
}
