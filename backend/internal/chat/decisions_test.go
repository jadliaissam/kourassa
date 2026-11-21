package chat_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/chat"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
)

// Moderation v2 (UX3-T04s): decisions, mute expiry, the review reads, the
// recent decisions, anonymity and data rights.

func decisionPath(class, report uuid.UUID) string {
	return reportsPath(class) + "/" + report.String() + "/decision"
}
func reviewPath(class, report uuid.UUID) string { return reportsPath(class) + "/" + report.String() }
func decisionsPath(class uuid.UUID) string {
	return "/app/classes/" + class.String() + "/chat/decisions"
}

// clock is the tests' time: Now follows the real time from its start,
// shifted by Advance.
type clock struct {
	mu    sync.Mutex
	shift time.Duration
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Now().Add(c.shift)
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.shift += d
	c.mu.Unlock()
}

// clock puts a controllable clock under the chat service.
func (f fixture) clock() *clock {
	c := &clock{}
	f.svc.SetClock(c.Now)
	f.cls.SetClock(c.Now)
	return c
}

// reported: sender posts a message in the class channel and reporter
// reports it with body ("" none). Returns the message and the report.
func (f fixture) reported(t *testing.T, c cohort, sender, reporter *http.Cookie, cid, text, body string) (chat.Message, uuid.UUID) {
	t.Helper()
	m := msgOf(t, f.post(c.channel, cid, text, sender))
	return m, reportIDOf(t, f.do("POST", reportPath(m.ID), body, reporter))
}

func (f fixture) decide(class, report uuid.UUID, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return f.do("POST", decisionPath(class, report), body, c)
}

type decidedOut struct {
	Report struct {
		ID        uuid.UUID
		HandledAt time.Time `json:"handled_at"`
		Decision  chat.Decision
	}
}

func decidedOf(t *testing.T, rec *httptest.ResponseRecorder) decidedOut {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("decision: %d %s", rec.Code, rec.Body)
	}
	var v decidedOut
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

type reviewOut struct {
	Report  chat.Report
	Author  *chat.Author
	Stats   *chat.Stats
	History []chat.HistoryItem
	Context struct {
		Messages  []chat.Message
		More      bool
		MoreAfter bool `json:"more_after"`
		Target    uuid.UUID
	}
}

func reviewOf(t *testing.T, rec *httptest.ResponseRecorder) reviewOut {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("review: %d %s", rec.Code, rec.Body)
	}
	var v reviewOut
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

type recentOut struct {
	Decisions []chat.RecentDecision
	More      bool
}

func recentOf(t *testing.T, rec *httptest.ResponseRecorder) recentOut {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("recent: %d %s", rec.Code, rec.Body)
	}
	var v recentOut
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// TestReportKinds: the reason enum on a new report, the details (and their
// old name), a report without a kind reads as "other", the counts.
func TestReportKinds(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	b1 := msgOf(t, f.post(c.channel, "b-1", "un", c.badrC))
	b2 := msgOf(t, f.post(c.channel, "b-2", "deux", c.badrC))
	b3 := msgOf(t, f.post(c.channel, "b-3", "trois", c.badrC))
	b4 := msgOf(t, f.post(c.channel, "b-4", "quatre", c.badrC))

	want(t, "bad kind", f.do("POST", reportPath(b1.ID), `{"kind":"rude"}`, c.amalC), http.StatusBadRequest, "invalid_kind")
	want(t, "empty kind", f.do("POST", reportPath(b1.ID), `{"kind":""}`, c.amalC), http.StatusBadRequest, "invalid_kind")
	want(t, "bad details", f.do("POST", reportPath(b1.ID), fmt.Sprintf(`{"kind":"spam","details":%q}`, strings.Repeat("é", chat.MaxReason+1)), c.amalC), http.StatusBadRequest, "invalid_reason")
	if n := f.count(t, `SELECT count(*) FROM chat_reports`); n != 0 {
		t.Fatalf("%d stored by refused reports", n)
	}
	r1 := reportIDOf(t, f.do("POST", reportPath(b1.ID), `{"kind":"spam","details":"  du spam  "}`, c.amalC))
	r2 := reportIDOf(t, f.do("POST", reportPath(b2.ID), `{"reason":"ancien nom"}`, c.amalC))
	r3 := reportIDOf(t, f.do("POST", reportPath(b3.ID), `{"kind":"personal_data"}`, c.amalC))
	r4 := reportIDOf(t, f.do("POST", reportPath(b4.ID), "", c.amalC))
	var kind, reason *string
	var author *uuid.UUID
	if err := f.owner.QueryRow(t.Context(), `SELECT kind, reason, author_id FROM chat_reports WHERE id = $1`, r1).Scan(&kind, &reason, &author); err != nil ||
		kind == nil || *kind != "spam" || reason == nil || *reason != "du spam" || author == nil || *author != c.badr {
		t.Errorf("stored: %v %v %v %v", kind, reason, author, err)
	}
	for _, k := range chat.ReportKinds {
		id := msgOf(t, f.post(c.channel, "k-"+k, "m "+k, c.badrC)).ID
		reportIDOf(t, f.do("POST", reportPath(id), fmt.Sprintf(`{"kind":%q}`, k), c.amalC))
	}

	// Legacy rows (no kind, no author) read as "other".
	f.exec(t, `UPDATE chat_reports SET kind = NULL, author_id = NULL WHERE id = $1`, r2)
	rec := f.do("GET", reportsPath(c.class)+"?limit=50", "", f.w.ProfA)
	p := reportsOf(t, rec)
	byID := map[uuid.UUID]chat.Report{}
	for _, x := range p.Reports {
		byID[x.ID] = x
	}
	if x := byID[r1]; x.Kind != "spam" || x.Details == nil || *x.Details != "du spam" || x.Reason == nil || *x.Reason != "du spam" || x.Decision != nil {
		t.Errorf("r1: %+v", x)
	}
	if x := byID[r2]; x.Kind != "other" || x.Details == nil || *x.Details != "ancien nom" {
		t.Errorf("r2 (legacy): %+v", x)
	}
	if x := byID[r3]; x.Kind != "personal_data" || x.Details != nil {
		t.Errorf("r3: %+v", x)
	}
	if x := byID[r4]; x.Kind != "other" || x.Details != nil {
		t.Errorf("r4: %+v", x)
	}
	var counts struct{ Counts struct{ Open, Handled int } }
	if err := json.Unmarshal(rec.Body.Bytes(), &counts); err != nil || counts.Counts.Open != 4+len(chat.ReportKinds) || counts.Counts.Handled != 0 {
		t.Errorf("counts: %s", rec.Body)
	}
	// The legacy "handled" button is a dismissal.
	want(t, "handled", f.do("PUT", handledPath(c.class, r2), "", f.w.ProfA), http.StatusOK, "")
	rec = f.do("GET", reportsPath(c.class)+"?status=handled", "", f.w.ProfA)
	p = reportsOf(t, rec)
	if len(p.Reports) != 1 || p.Reports[0].Decision == nil || p.Reports[0].Decision.Kind != "dismiss" || p.Reports[0].Decision.Warned {
		t.Errorf("handled: %+v", p.Reports)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &counts); err != nil || counts.Counts.Open != 3+len(chat.ReportKinds) || counts.Counts.Handled != 1 {
		t.Errorf("counts after: %s", rec.Body)
	}
}

// TestDecideAccess: who may decide, review and list the decisions, and the
// request's own validation; nothing changes on a refusal.
func TestDecideAccess(t *testing.T) {
	f := newFixture(t)
	w := f.w
	c := f.cohort(t)
	f.dmSwitch(t, c.class, true)
	m, r := f.reported(t, c, c.badrC, c.amalC, "b-1", "SECRET-X", `{"kind":"cheating","details":"NOTE"}`)
	body := `{"decision":"delete"}`
	colleague := f.colleague(t)
	for who, ck := range map[string]*http.Cookie{"the reporter": c.amalC, "the author": c.badrC, "admin": w.AdminC} {
		want(t, who+" decides", f.decide(c.class, r, body, ck), http.StatusForbidden, authz.CodeForbidden)
		want(t, who+" reviews", f.do("GET", reviewPath(c.class, r), "", ck), http.StatusForbidden, authz.CodeForbidden)
		want(t, who+" lists", f.do("GET", decisionsPath(c.class), "", ck), http.StatusForbidden, authz.CodeForbidden)
	}
	for who, ck := range map[string]*http.Cookie{"a colleague": colleague, "another org": w.ProfB} {
		want(t, who+" decides", f.decide(c.class, r, body, ck), http.StatusNotFound, "not_found")
		want(t, who+" reviews", f.do("GET", reviewPath(c.class, r), "", ck), http.StatusNotFound, "not_found")
		want(t, who+" lists", f.do("GET", decisionsPath(c.class), "", ck), http.StatusNotFound, "not_found")
	}
	w.EnsureImpersonation(t)
	want(t, "impersonation decides", f.decide(c.class, r, body, w.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)
	want(t, "impersonation reviews", f.do("GET", reviewPath(c.class, r), "", w.ImpersonatingA), http.StatusOK, "")
	want(t, "impersonation lists", f.do("GET", decisionsPath(c.class), "", w.ImpersonatingA), http.StatusOK, "")
	want(t, "unknown report", f.decide(c.class, uuid.New(), body, w.ProfA), http.StatusNotFound, "not_found")
	want(t, "unknown report review", f.do("GET", reviewPath(c.class, uuid.New()), "", w.ProfA), http.StatusNotFound, "not_found")
	want(t, "another class", f.decide(c.other, r, body, w.ProfA), http.StatusNotFound, "not_found")
	want(t, "another class review", f.do("GET", reviewPath(c.other, r), "", w.ProfA), http.StatusNotFound, "not_found")

	// Validation.
	for what, b := range map[string]string{
		"none":                `{}`,
		"unknown":             `{"decision":"ban"}`,
		"mute_until, delete":  `{"decision":"delete","mute_until":"2999-01-01T00:00:00Z"}`,
		"warn without text":   `{"decision":"warn"}`,
		"warn blank":          `{"decision":"warn","warn":{"text":"  "}}`,
		"warn with a control": `{"decision":"delete","warn":{"text":"a\u0007b"}}`,
		"unknown field":       `{"decision":"delete","x":1}`,
	} {
		rec := f.decide(c.class, r, b, w.ProfA)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", what, rec.Code, rec.Body)
		}
	}
	for what, until := range map[string]string{"past": time.Now().Add(-time.Minute).UTC().Format(time.RFC3339),
		"now": time.Now().UTC().Format(time.RFC3339), "too far": time.Now().Add(chat.MaxMute + time.Hour).UTC().Format(time.RFC3339)} {
		want(t, "mute_until "+what, f.decide(c.class, r, fmt.Sprintf(`{"decision":"mute","mute_until":%q}`, until), w.ProfA), http.StatusBadRequest, "invalid_until")
	}
	want(t, "mute_until text", f.decide(c.class, r, `{"decision":"mute","mute_until":"demain"}`, w.ProfA), http.StatusBadRequest, "bad_request")
	// Nothing changed.
	if n := f.count(t, `SELECT count(*) FROM chat_reports WHERE handled_at IS NOT NULL OR decision IS NOT NULL`); n != 0 {
		t.Errorf("%d reports changed by refusals", n)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE id = $1 AND deleted_at IS NULL`, m.ID); n != 1 {
		t.Errorf("message deleted by a refusal")
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action IN ('chat.report_decided', 'chat.member_muted', 'chat.message_deleted')`); n != 0 {
		t.Errorf("%d audits by refusals", n)
	}

	// A read-only class refuses the decision, still reads.
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, c.class)
	want(t, "archived decides", f.decide(c.class, r, body, w.ProfA), http.StatusConflict, "class_read_only")
	want(t, "archived reviews", f.do("GET", reviewPath(c.class, r), "", w.ProfA), http.StatusOK, "")
	want(t, "archived lists", f.do("GET", decisionsPath(c.class), "", w.ProfA), http.StatusOK, "")
}

// TestDecideEach: every decision, alone and with the warning; the stored
// record, the audit, the events, the DM; refusals roll everything back.
func TestDecideEach(t *testing.T) {
	f := newFixture(t)
	w := f.w
	clk := f.clock()
	c := f.cohort(t)
	f.dmSwitch(t, c.class, true)
	badrM := memberOf(t, f, c.class, c.badr)
	until := clk.Now().Add(24 * time.Hour).UTC().Truncate(time.Second)
	untilJSON := until.Format(time.RFC3339)

	audits := func(action string) int {
		return f.count(t, `SELECT count(*) FROM audit_log WHERE action = $1`, action)
	}

	// Dismiss: handled, no action.
	m1, r1 := f.reported(t, c, c.badrC, c.amalC, "b-1", "un", `{"kind":"spam"}`)
	d := decidedOf(t, f.decide(c.class, r1, `{"decision":"dismiss"}`, w.ProfA))
	if d.Report.ID != r1 || d.Report.Decision.Kind != "dismiss" || d.Report.Decision.Warned || d.Report.Decision.MuteUntil != nil || d.Report.HandledAt.IsZero() {
		t.Errorf("dismiss: %+v", d)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE id = $1 AND deleted_at IS NULL`, m1.ID); n != 1 {
		t.Errorf("dismiss deleted the message")
	}
	if n := f.count(t, `SELECT count(*) FROM chat_reports WHERE id = $1 AND decision = 'dismiss' AND handled_by = $2 AND handled_at IS NOT NULL AND NOT warned`, r1, w.A.Professor.ID); n != 1 {
		t.Errorf("stored dismiss")
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'chat.report_decided' AND actor_id = $1 AND meta->>'report' = $2 AND meta->>'decision' = 'dismiss'
		AND meta->>'warned' = 'false' AND meta->>'member' = $3`, w.A.Professor.ID, r1.String(), badrM.String()); n != 1 {
		t.Errorf("dismiss audit")
	}
	want(t, "again", f.decide(c.class, r1, `{"decision":"delete"}`, w.ProfA), http.StatusConflict, "already_handled")
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE id = $1 AND deleted_at IS NULL`, m1.ID); n != 1 {
		t.Errorf("a second decision acted")
	}
	if audits("chat.report_decided") != 1 {
		t.Errorf("a refused decision was audited")
	}

	// Delete: the tombstone as the owner's delete, audited and told.
	m2, r2 := f.reported(t, c, c.badrC, c.amalC, "b-2", "SECRET-DELETE", "")
	decidedOf(t, f.decide(c.class, r2, `{"decision":"delete"}`, w.ProfA))
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE id = $1 AND deleted_at IS NOT NULL AND deleted_by = $2 AND body = ''`, m2.ID, w.A.Professor.ID); n != 1 {
		t.Errorf("delete: no tombstone")
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'chat.message_deleted' AND target_id = $1 AND meta->>'member' = $2`, m2.ID, badrM.String()); n != 1 {
		t.Errorf("delete audit")
	}
	if n := f.events(t, c.class, chat.EventDeleted); n != 1 {
		t.Errorf("deleted events: %d", n)
	}
	// An already deleted message: the decision still records.
	m3, r3 := f.reported(t, c, c.badrC, c.amalC, "b-3", "trois", "")
	want(t, "owner deletes", f.do("DELETE", delPath(m3.ID), "", w.ProfA), http.StatusNoContent, "")
	decidedOf(t, f.decide(c.class, r3, `{"decision":"delete"}`, w.ProfA))
	if n := f.events(t, c.class, chat.EventDeleted); n != 2 {
		t.Errorf("deleted events after an already deleted message: %d", n)
	}

	// Mute until a time: stored, audited with the end and the report, enforced.
	_, r4 := f.reported(t, c, c.badrC, c.amalC, "b-4", "quatre", "")
	d = decidedOf(t, f.decide(c.class, r4, fmt.Sprintf(`{"decision":"mute","mute_until":%q}`, untilJSON), w.ProfA))
	if d.Report.Decision.Kind != "mute" || d.Report.Decision.MuteUntil == nil || !d.Report.Decision.MuteUntil.Equal(until) {
		t.Errorf("mute: %+v", d)
	}
	if n := f.count(t, `SELECT count(*) FROM class_members WHERE id = $1 AND chat_muted_at IS NOT NULL AND chat_muted_until = $2`, badrM, until); n != 1 {
		t.Errorf("member not muted until")
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'chat.member_muted' AND meta->>'member' = $1 AND meta->>'report' = $2 AND meta ? 'until'`, badrM.String(), r4.String()); n != 1 {
		t.Errorf("mute audit")
	}
	if n := f.userEvents(t, c.badr, chat.EventMute); n != 1 {
		t.Errorf("mute events: %d", n)
	}
	want(t, "muted send", f.post(c.channel, "b-5", "x", c.badrC), http.StatusForbidden, "chat_muted")
	ch := chatOf(t, f.do("GET", "/app/classes/"+c.class.String()+"/chat", "", c.badrC))
	if !ch.Muted || ch.MutedUntil == nil || !ch.MutedUntil.Equal(until) || ch.Channels[0].CanSend {
		t.Errorf("his list: %+v", ch)
	}
	// A mute with no end, over the first: the decision's end wins.
	_, r5 := f.reported(t, c, c.amalC, c.badrC, "a-1", "amal parle", "")
	decidedOf(t, f.decide(c.class, r5, `{"decision":"mute"}`, w.ProfA))
	if n := f.count(t, `SELECT count(*) FROM class_members WHERE account_id = $1 AND class_id = $2 AND chat_muted_at IS NOT NULL AND chat_muted_until IS NULL`, c.amal, c.class); n != 1 {
		t.Errorf("a mute with no end")
	}
	ch = chatOf(t, f.do("GET", "/app/classes/"+c.class.String()+"/chat", "", c.amalC))
	if !ch.Muted || ch.MutedUntil != nil {
		t.Errorf("her list: %+v", ch)
	}
	f.exec(t, `UPDATE class_members SET chat_muted_at = NULL, chat_muted_until = NULL WHERE class_id = $1`, c.class)

	// Warn: the owner's private message in her DM (made), no mute, no delete.
	m6, r6 := f.reported(t, c, c.badrC, c.amalC, "b-6", "six", "")
	text := "Merci de rester respectueux dans la discussion."
	d = decidedOf(t, f.decide(c.class, r6, fmt.Sprintf(`{"decision":"warn","warn":{"text":%q}}`, text), w.ProfA))
	if d.Report.Decision.Kind != "warn" || !d.Report.Decision.Warned {
		t.Errorf("warn: %+v", d)
	}
	dm := f.dmOf(t, c.class, nil, c.badrC, http.StatusOK)
	pg := pageOf(t, f.do("GET", msgsPath(dm.ID), "", c.badrC))
	if len(pg.Messages) != 1 || pg.Messages[0].Body != text || pg.Messages[0].Sender == nil || pg.Messages[0].Sender.ID != w.A.Professor.ID {
		t.Fatalf("her DM: %+v", pg.Messages)
	}
	if n := f.userEvents(t, c.badr, chat.EventMessage); n != 1 {
		t.Errorf("DM events to her: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE id = $1 AND deleted_at IS NULL`, m6.ID); n != 1 {
		t.Errorf("warn deleted the message")
	}
	if n := f.count(t, `SELECT count(*) FROM class_members WHERE id = $1 AND chat_muted_at IS NOT NULL`, badrM); n != 0 {
		t.Errorf("warn muted")
	}
	if n := f.count(t, `SELECT count(*) FROM jobs WHERE kind = 'send_email'`); n != 0 {
		t.Errorf("emails: %d", n)
	}
	// The class never sees the warning (the DM stays between the two).
	if n := f.events(t, c.class, chat.EventMessage); n < 1 {
		t.Errorf("setup")
	}
	if n := f.count(t, `SELECT count(*) FROM events WHERE type = $1 AND payload::text LIKE '%'||$2||'%' AND topic = $3`, chat.EventMessage, dm.ID.String(), classes.ClassTopic(c.class)); n != 0 {
		t.Errorf("the warning reached the class topic")
	}

	// Delete and also warn; mute and also warn; dismiss and also warn.
	m7, r7 := f.reported(t, c, c.badrC, c.amalC, "b-7", "sept", "")
	decidedOf(t, f.decide(c.class, r7, `{"decision":"delete","warn":{"text":"Message supprimé, attention."}}`, w.ProfA))
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE id = $1 AND deleted_at IS NOT NULL`, m7.ID); n != 1 {
		t.Errorf("delete+warn: not deleted")
	}
	_, r8 := f.reported(t, c, c.badrC, c.amalC, "b-8", "huit", "")
	d = decidedOf(t, f.decide(c.class, r8, fmt.Sprintf(`{"decision":"mute","mute_until":%q,"warn":{"text":"Vous êtes en lecture seule."}}`, untilJSON), w.ProfA))
	if d.Report.Decision.Kind != "mute" || !d.Report.Decision.Warned {
		t.Errorf("mute+warn: %+v", d)
	}
	// Muted in the class channel, her DM still works both ways.
	want(t, "muted author in her DM", f.post(dm.ID, "dm-reply", "Compris.", c.badrC), http.StatusCreated, "")
	_, r9 := f.reported(t, c, c.amalC, c.badrC, "a-9", "neuf", "")
	d = decidedOf(t, f.decide(c.class, r9, `{"decision":"dismiss","warn":{"text":"Pas de sanction, mais soyez prudent."}}`, w.ProfA))
	if d.Report.Decision.Kind != "dismiss" || !d.Report.Decision.Warned {
		t.Errorf("dismiss+warn: %+v", d)
	}
	pg = pageOf(t, f.do("GET", msgsPath(dm.ID), "", c.badrC))
	if len(pg.Messages) != 4 {
		t.Errorf("his DM holds %d messages, want 4 (three warnings, one reply)", len(pg.Messages))
	}
	// The mute does not lift the DM, and the warning does not lift the mute.
	if n := f.count(t, `SELECT count(*) FROM class_members WHERE id = $1 AND chat_muted_until = $2`, badrM, until); n != 1 {
		t.Errorf("the mute changed")
	}
	if got := audits("chat.report_decided"); got != 9 {
		t.Errorf("decision audits: %d", got)
	}

	// The DM switch off: a decision with a warning is refused whole.
	f.dmSwitch(t, c.class, false)
	m10, r10 := f.reported(t, c, c.amalC, c.badrC, "a-10", "dix", "")
	f.exec(t, `UPDATE class_members SET chat_muted_at = NULL, chat_muted_until = NULL WHERE class_id = $1`, c.class)
	for what, b := range map[string]string{
		"warn":        `{"decision":"warn","warn":{"text":"Attention."}}`,
		"delete+warn": `{"decision":"delete","warn":{"text":"Attention."}}`,
		"mute+warn":   `{"decision":"mute","warn":{"text":"Attention."}}`,
	} {
		want(t, "DM off, "+what, f.decide(c.class, r10, b, w.ProfA), http.StatusForbidden, "chat_disabled")
	}
	if n := f.count(t, `SELECT count(*) FROM chat_reports WHERE id = $1 AND handled_at IS NULL AND decision IS NULL`, r10); n != 1 {
		t.Errorf("the report changed")
	}
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE id = $1 AND deleted_at IS NULL`, m10.ID); n != 1 {
		t.Errorf("the message was deleted by a refused decision")
	}
	if n := f.count(t, `SELECT count(*) FROM class_members WHERE account_id = $1 AND class_id = $2 AND chat_muted_at IS NOT NULL`, c.amal, c.class); n != 0 {
		t.Errorf("muted by a refused decision")
	}
	// Without the warning it goes through.
	decidedOf(t, f.decide(c.class, r10, `{"decision":"delete"}`, w.ProfA))
	f.dmSwitch(t, c.class, true)

	// The owner's own message has no author to mute or warn; delete and
	// dismiss work.
	prof := msgOf(t, f.post(c.channel, "p-1", "règles", w.ProfA))
	rp := reportIDOf(t, f.do("POST", reportPath(prof.ID), "", c.amalC))
	for _, b := range []string{`{"decision":"mute"}`, `{"decision":"warn","warn":{"text":"x"}}`, `{"decision":"dismiss","warn":{"text":"x"}}`} {
		want(t, "own message "+b, f.decide(c.class, rp, b, w.ProfA), http.StatusBadRequest, "invalid_decision")
	}
	decidedOf(t, f.decide(c.class, rp, `{"decision":"dismiss"}`, w.ProfA))

	// An author who left (removed), or whose account is gone: no mute or
	// warning (409 author_unavailable), the delete and dismissal still work.
	_, _, goneC := f.student(t, c.class, "active")
	gm, rg := f.reported(t, c, goneC, c.amalC, "g-1", "parti", "")
	f.exec(t, `UPDATE class_members SET status = 'removed' WHERE id = (SELECT m.id FROM class_members m JOIN chat_messages x ON x.sender_id = m.account_id AND x.class_id = m.class_id WHERE x.id = $1)`, gm.ID)
	want(t, "removed author, mute", f.decide(c.class, rg, `{"decision":"mute"}`, w.ProfA), http.StatusConflict, "author_unavailable")
	want(t, "removed author, warn", f.decide(c.class, rg, `{"decision":"warn","warn":{"text":"x"}}`, w.ProfA), http.StatusConflict, "author_unavailable")
	decidedOf(t, f.decide(c.class, rg, `{"decision":"delete"}`, w.ProfA))
	gm2, rg2 := f.reported(t, c, c.amalC, c.badrC, "a-11", "onze", "")
	f.exec(t, `UPDATE chat_messages SET sender_id = NULL, body = '', deleted_at = now() WHERE id = $1`, gm2.ID)
	f.exec(t, `UPDATE chat_reports SET author_id = NULL WHERE id = $1`, rg2)
	want(t, "no sender, warn", f.decide(c.class, rg2, `{"decision":"warn","warn":{"text":"x"}}`, w.ProfA), http.StatusConflict, "author_unavailable")
	decidedOf(t, f.decide(c.class, rg2, `{"decision":"delete"}`, w.ProfA))
}

// TestMuteExpiry: a mute with an end holds until it, on every check (send,
// reaction, reply, upload, typing) and every read, and is over after it
// with no sweep; the PUT's end; an ended mute can be set again.
func TestMuteExpiry(t *testing.T) {
	f := newFixture(t)
	w := f.w
	clk := f.clock()
	store := f.withFiles(t)
	dial, _ := f.sockets(t)
	c := f.cohort(t)
	badrM := memberOf(t, f, c.class, c.badr)
	base := "/app/classes/" + c.class.String()
	live := msgOf(t, f.post(c.channel, "a-1", "un message", c.amalC))
	badr := dial(c.badrC)

	// Validation of the PUT's end.
	soon := clk.Now().Add(2 * time.Hour).UTC().Truncate(time.Second)
	for what, b := range map[string]string{
		"past":           fmt.Sprintf(`{"muted":true,"until":%q}`, clk.Now().Add(-time.Hour).UTC().Format(time.RFC3339)),
		"too far":        fmt.Sprintf(`{"muted":true,"until":%q}`, clk.Now().Add(chat.MaxMute+time.Hour).UTC().Format(time.RFC3339)),
		"unmute and end": fmt.Sprintf(`{"muted":false,"until":%q}`, soon.Format(time.RFC3339)),
	} {
		want(t, what, f.do("PUT", mutePath(c.class, badrM), b, w.ProfA), http.StatusBadRequest, "invalid_until")
	}
	m := muteOf(t, f.do("PUT", mutePath(c.class, badrM), fmt.Sprintf(`{"muted":true,"until":%q}`, soon.Format(time.RFC3339)), w.ProfA))
	if !m.Muted || m.Until == nil || !m.Until.Equal(soon) || m.MutedAt == nil {
		t.Fatalf("mute: %+v", m)
	}
	// The same again changes nothing; another end changes the end only.
	again := muteOf(t, f.do("PUT", mutePath(c.class, badrM), fmt.Sprintf(`{"muted":true,"until":%q}`, soon.Format(time.RFC3339)), w.ProfA))
	if !again.MutedAt.Equal(*m.MutedAt) {
		t.Errorf("same mute again: %+v", again)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'chat.member_muted'`); n != 1 {
		t.Errorf("audits: %d", n)
	}
	if n := f.userEvents(t, c.badr, chat.EventMute); n != 1 {
		t.Errorf("events: %d", n)
	}

	check := func(label string, muted, members bool) {
		t.Helper()
		code := func(rec *httptest.ResponseRecorder) string {
			if rec.Code < 300 {
				return ""
			}
			return errCode(rec)
		}
		wantCode := ""
		if muted {
			wantCode = "chat_muted"
		}
		if got := code(f.post(c.channel, "x-"+uuid.NewString()[:8], "message", c.badrC)); got != wantCode {
			t.Errorf("%s: send %q, want %q", label, got, wantCode)
		}
		if got := code(f.react(live.ID, `{"emoji":"👍"}`, c.badrC)); got != wantCode {
			t.Errorf("%s: react %q, want %q", label, got, wantCode)
		}
		if got := code(f.reply(c.channel, "y-"+uuid.NewString()[:8], "réponse", live.ID, c.badrC)); got != wantCode {
			t.Errorf("%s: reply %q, want %q", label, got, wantCode)
		}
		if a := typing(t, badr, c.channel); (ackCode(a) == "chat_muted") != muted {
			t.Errorf("%s: typing %s", label, a.raw)
		}
		ch := chatOf(t, f.do("GET", base+"/chat", "", c.badrC))
		if ch.Muted != muted || ch.Channels[0].CanSend == muted || (ch.MutedUntil != nil) != muted {
			t.Errorf("%s: his chat read %+v", label, ch)
		}
		if !members {
			return
		}
		var list struct{ Members []classes.Member }
		if err := json.Unmarshal(f.do("GET", base+"/members", "", w.ProfA).Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		for _, x := range list.Members {
			if x.AccountID == c.badr && ((x.ChatMutedAt != nil) != muted || (x.ChatMutedUntil != nil) != muted) {
				t.Errorf("%s: members list %+v", label, x)
			}
		}
	}
	check("muted", true, true)
	// An upload is refused while the mute holds (the files service reads the
	// real clock: the end is real time + 2 h here).
	want(t, "muted upload", f.sign(c.channel, "a.png", 10, c.badrC), http.StatusForbidden, "chat_muted")

	// After the end: no sweep ran, the row still says muted, every check passes.
	clk.Advance(2*time.Hour + time.Minute)
	if n := f.count(t, `SELECT count(*) FROM class_members WHERE id = $1 AND chat_muted_at IS NOT NULL`, badrM); n != 1 {
		t.Fatalf("the row changed by itself")
	}
	time.Sleep(chat.TypingEvery + 50*time.Millisecond)
	check("expired", false, true)
	// The upload's check reads the files service's own (real) clock: back-date the end.
	f.exec(t, `UPDATE class_members SET chat_muted_until = now() - interval '1 minute' WHERE id = $1`, badrM)
	f.attach(t, store, c.channel, "after.png", c.badrC)

	// An ended mute can be set again, with a new time; an unmute of an ended
	// mute clears it silently.
	soon2 := clk.Now().Add(time.Hour).UTC().Truncate(time.Second)
	m = muteOf(t, f.do("PUT", mutePath(c.class, badrM), fmt.Sprintf(`{"muted":true,"until":%q}`, soon2.Format(time.RFC3339)), w.ProfA))
	if !m.Muted || !m.Until.Equal(soon2) {
		t.Errorf("mute again: %+v", m)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'chat.member_muted'`); n != 2 {
		t.Errorf("audits: %d", n)
	}
	later := clk.Now().Add(5 * time.Hour).UTC().Truncate(time.Second)
	m = muteOf(t, f.do("PUT", mutePath(c.class, badrM), fmt.Sprintf(`{"muted":true,"until":%q}`, later.Format(time.RFC3339)), w.ProfA))
	if !m.Muted || !m.Until.Equal(later) {
		t.Errorf("extend: %+v", m)
	}
	clk.Advance(6 * time.Hour)
	ev := f.userEvents(t, c.badr, chat.EventMute)
	if m = muteOf(t, f.do("PUT", mutePath(c.class, badrM), `{"muted":false}`, w.ProfA)); m.Muted || m.Until != nil || m.MutedAt != nil {
		t.Errorf("unmute of an ended mute: %+v", m)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'chat.member_unmuted'`); n != 0 {
		t.Errorf("an ended mute's tidy was audited")
	}
	if n := f.userEvents(t, c.badr, chat.EventMute); n != ev {
		t.Errorf("an ended mute's tidy was told")
	}
	if n := f.count(t, `SELECT count(*) FROM class_members WHERE id = $1 AND chat_muted_at IS NULL AND chat_muted_until IS NULL`, badrM); n != 1 {
		t.Errorf("columns not cleared")
	}
	// Unmute while muted is audited and told.
	muteOf(t, f.do("PUT", mutePath(c.class, badrM), `{"muted":true}`, w.ProfA))
	muteOf(t, f.do("PUT", mutePath(c.class, badrM), `{"muted":false}`, w.ProfA))
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'chat.member_unmuted'`); n != 1 {
		t.Errorf("unmute audits: %d", n)
	}
}

// TestReviewReads: the review of a report (message in context, the reporter's
// note for the owner only, the author's history and semester stats), the
// bounds, the author gone.
func TestReviewReads(t *testing.T) {
	f := newFixture(t)
	w := f.w
	c := f.cohort(t)
	f.dmSwitch(t, c.class, true)
	// The class's semester surrounds today.
	f.exec(t, `UPDATE semesters SET starts_on = current_date - 30, ends_on = current_date + 30 WHERE org_id = $1`, w.A.Org.ID)
	_, _, thirdC := f.student(t, c.class, "active")

	// Older traffic by the author around the reported message.
	for i := range 4 {
		f.post(c.channel, fmt.Sprintf("a-%d", i), fmt.Sprintf("avant %d", i), c.amalC)
	}
	f.post(c.channel, "t-1", "autre", thirdC)
	target, rt := f.reported(t, c, c.badrC, c.amalC, "b-1", "LE MESSAGE", `{"kind":"disrespectful","details":"NOTE-DU-SIGNALEUR"}`)
	for i := range 4 {
		f.post(c.channel, fmt.Sprintf("a-after-%d", i), fmt.Sprintf("après %d", i), c.amalC)
	}
	// Her history: 25 old reports on old messages (a year ago) and a recent one.
	f.exec(t, `INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body, created_at)
		SELECT app_uuid_v7(), $1, $2, $3, $4, 'old-' || i, 'ancien', now() - interval '1 year' - i * interval '1 minute' FROM generate_series(1, 25) i`, w.A.Org.ID, c.class, c.channel, c.badr)
	f.exec(t, `INSERT INTO chat_reports (id, org_id, class_id, message_id, reporter_id, author_id, kind, reason, created_at, handled_at, handled_by, decision)
		SELECT app_uuid_v7(), $1, $2, m.id, $3, $4, 'spam', 'OLD-NOTE', m.created_at, m.created_at + interval '1 hour', $5, CASE WHEN row_number() OVER () % 2 = 0 THEN 'delete' ELSE NULL END
		FROM chat_messages m WHERE m.client_id LIKE 'old-%' AND m.class_id = $2`, w.A.Org.ID, c.class, c.amal, c.badr, w.A.Professor.ID)
	_, rRecentDismiss := f.reported(t, c, c.badrC, thirdC, "b-2", "deuxième", `{"kind":"spam"}`)
	decidedOf(t, f.decide(c.class, rRecentDismiss, `{"decision":"dismiss"}`, w.ProfA))
	_, rRecentDel := f.reported(t, c, c.badrC, thirdC, "b-3", "troisième", `{"kind":"cheating"}`)
	decidedOf(t, f.decide(c.class, rRecentDel, `{"decision":"delete","warn":{"text":"Attention."}}`, w.ProfA))
	_, rRecentMute := f.reported(t, c, c.badrC, thirdC, "b-4", "quatrième", "")
	decidedOf(t, f.decide(c.class, rRecentMute, `{"decision":"mute"}`, w.ProfA))
	f.exec(t, `UPDATE class_members SET chat_muted_at = NULL, chat_muted_until = NULL WHERE class_id = $1`, c.class)

	v := reviewOf(t, f.do("GET", reviewPath(c.class, rt), "", w.ProfA))
	if v.Report.ID != rt || v.Report.Kind != "disrespectful" || v.Report.Details == nil || *v.Report.Details != "NOTE-DU-SIGNALEUR" ||
		v.Report.Reporter.ID != c.amal || v.Report.Reporter.Name == "" || v.Report.Message.Body != "LE MESSAGE" || v.Report.Decision != nil {
		t.Errorf("report: %+v", v.Report)
	}
	if v.Author == nil || v.Author.MemberID != memberOf(t, f, c.class, c.badr) || v.Author.Name == "" {
		t.Errorf("author: %+v", v.Author)
	}
	// History: the author's other reports, newest first, at most 20, no reporter.
	if len(v.History) != chat.HistoryLimit {
		t.Fatalf("history: %d", len(v.History))
	}
	for i, h := range v.History {
		if h.ID == rt {
			t.Errorf("the report itself in its history")
		}
		if i > 0 && h.ID.String() > v.History[i-1].ID.String() {
			t.Errorf("history not newest first at %d", i)
		}
	}
	if h := v.History[0]; h.ID != rRecentMute || h.Decision == nil || h.Decision.Kind != "mute" || h.Kind != "other" {
		t.Errorf("history[0]: %+v", h)
	}
	if h := v.History[1]; h.ID != rRecentDel || h.Decision == nil || h.Decision.Kind != "delete" || !h.Decision.Warned {
		t.Errorf("history[1]: %+v", h)
	}
	// Stats: this semester only (the year-old messages and reports are out).
	if s := v.Stats; s == nil || s.Semester != "S1" || s.Messages != 4 || s.Reports != 4 || s.Deleted != 1 || s.Muted != 1 || s.Warned != 1 || s.Dismissed != 1 ||
		!s.Since.Before(time.Now()) || !s.Until.After(time.Now()) {
		t.Errorf("stats: %+v", v.Stats)
	}
	// Context: five messages each side by default, the target in the middle.
	if v.Context.Target != target.ID || len(v.Context.Messages) != 11 || v.Context.Messages[5].ID != target.ID || v.Context.More || !v.Context.MoreAfter {
		t.Errorf("context: target %v, %d messages, more %v %v", v.Context.Target, len(v.Context.Messages), v.Context.More, v.Context.MoreAfter)
	}
	v1 := reviewOf(t, f.do("GET", reviewPath(c.class, rt)+"?limit=1", "", w.ProfA))
	if len(v1.Context.Messages) != 3 || v1.Context.Messages[1].ID != target.ID || !v1.Context.More || !v1.Context.MoreAfter {
		t.Errorf("context limit 1: %d messages, more %v %v", len(v1.Context.Messages), v1.Context.More, v1.Context.MoreAfter)
	}
	want(t, "limit 0", f.do("GET", reviewPath(c.class, rt)+"?limit=0", "", w.ProfA), http.StatusBadRequest, "bad_limit")
	want(t, "limit 26", f.do("GET", reviewPath(c.class, rt)+"?limit=26", "", w.ProfA), http.StatusBadRequest, "bad_limit")

	// A deleted message reads as a tombstone in the review.
	vd := reviewOf(t, f.do("GET", reviewPath(c.class, rRecentDel), "", w.ProfA))
	if vd.Report.Message.Deleted == nil || vd.Report.Message.Body != "" || vd.Report.Decision == nil || vd.Report.Decision.Kind != "delete" {
		t.Errorf("deleted: %+v", vd.Report)
	}

	// The lists' counts.
	var counts struct{ Counts struct{ Open, Handled int } }
	if err := json.Unmarshal(f.do("GET", reportsPath(c.class), "", w.ProfA).Body.Bytes(), &counts); err != nil || counts.Counts.Open != 1 || counts.Counts.Handled != 28 {
		t.Errorf("counts: %+v %v", counts, err)
	}

	// The author's account gone (no author): no stats, no history.
	f.exec(t, `UPDATE chat_reports SET author_id = NULL WHERE id = $1`, rt)
	v = reviewOf(t, f.do("GET", reviewPath(c.class, rt), "", w.ProfA))
	if v.Author != nil || v.Stats != nil || len(v.History) != 0 {
		t.Errorf("no author: %+v %+v %d", v.Author, v.Stats, len(v.History))
	}
}

// TestRecentDecisions: the class's decided reports, newest decision first,
// keyset pages (ties on the time broken by the id), bounded, open reports
// and another class's out, legacy handled as dismiss.
func TestRecentDecisions(t *testing.T) {
	f := newFixture(t)
	w := f.w
	c := f.cohort(t)
	f.dmSwitch(t, c.class, true)
	var ids []uuid.UUID
	for i := range 7 {
		_, r := f.reported(t, c, c.badrC, c.amalC, fmt.Sprintf("b-%d", i), "m", "")
		ids = append(ids, r)
	}
	open := ids[6]
	decidedOf(t, f.decide(c.class, ids[0], `{"decision":"dismiss"}`, w.ProfA))
	decidedOf(t, f.decide(c.class, ids[1], `{"decision":"delete"}`, w.ProfA))
	decidedOf(t, f.decide(c.class, ids[2], `{"decision":"warn","warn":{"text":"Attention."}}`, w.ProfA))
	decidedOf(t, f.decide(c.class, ids[3], `{"decision":"dismiss"}`, w.ProfA))
	want(t, "legacy handled", f.do("PUT", handledPath(c.class, ids[4]), "", w.ProfA), http.StatusOK, "")
	f.exec(t, `UPDATE chat_reports SET decision = NULL WHERE id = $1`, ids[4])
	decidedOf(t, f.decide(c.class, ids[5], `{"decision":"mute"}`, w.ProfA))
	// Distinct times, but 0, 1 and 2 share one (the id breaks the tie).
	f.exec(t, `UPDATE chat_reports SET handled_at = now() - interval '1 hour' WHERE id = ANY ($1)`, ids[0:3])
	f.exec(t, `UPDATE chat_reports SET handled_at = now() - interval '2 hours' WHERE id = $1`, ids[3])
	f.exec(t, `UPDATE chat_reports SET handled_at = now() - interval '3 hours' WHERE id = $1`, ids[4])
	f.exec(t, `UPDATE chat_reports SET handled_at = now() - interval '4 hours' WHERE id = $1`, ids[5])

	all := recentOf(t, f.do("GET", decisionsPath(c.class), "", w.ProfA))
	if len(all.Decisions) != 6 || all.More {
		t.Fatalf("all: %+v", all)
	}
	for _, d := range all.Decisions {
		if d.ReportID == open {
			t.Errorf("an open report in the decisions")
		}
		if d.Author == nil || d.Author.Name == "" || d.DecidedBy == nil || *d.DecidedBy == "" || d.Decision.At.IsZero() {
			t.Errorf("row: %+v", d)
		}
	}
	// 1 hour ago: ids 2, 1, 0 (id order, newest first), then 3, 4 (legacy: dismiss), 5.
	order := []uuid.UUID{ids[2], ids[1], ids[0], ids[3], ids[4], ids[5]}
	for i, d := range all.Decisions {
		if d.ReportID != order[i] {
			t.Errorf("order[%d]: %v, want %v", i, d.ReportID, order[i])
		}
	}
	if d := all.Decisions[3]; d.Decision.Kind != "dismiss" || d.Kind != "other" {
		t.Errorf("row 3: %+v", d)
	}
	if d := all.Decisions[4]; d.Decision.Kind != "dismiss" {
		t.Errorf("legacy handled: %+v", d)
	}
	if d := all.Decisions[0]; d.Decision.Kind != "warn" || !d.Decision.Warned {
		t.Errorf("warn row: %+v", d)
	}
	// Pages of 2 with the cursor.
	var got []uuid.UUID
	path := decisionsPath(c.class) + "?limit=2"
	for range 5 {
		p := recentOf(t, f.do("GET", path, "", w.ProfA))
		for _, d := range p.Decisions {
			got = append(got, d.ReportID)
		}
		if !p.More {
			break
		}
		last := p.Decisions[len(p.Decisions)-1]
		path = decisionsPath(c.class) + "?limit=2&before_at=" + last.Decision.At.UTC().Format(time.RFC3339Nano) + "&before=" + last.ReportID.String()
	}
	if fmt.Sprint(got) != fmt.Sprint(order) {
		t.Errorf("paged: %v, want %v", got, order)
	}
	want(t, "limit 0", f.do("GET", decisionsPath(c.class)+"?limit=0", "", w.ProfA), http.StatusBadRequest, "bad_limit")
	want(t, "limit 51", f.do("GET", decisionsPath(c.class)+"?limit=51", "", w.ProfA), http.StatusBadRequest, "bad_limit")
	want(t, "cursor half", f.do("GET", decisionsPath(c.class)+"?before="+ids[0].String(), "", w.ProfA), http.StatusBadRequest, "bad_cursor")
	want(t, "cursor bad", f.do("GET", decisionsPath(c.class)+"?before_at=x&before=y", "", w.ProfA), http.StatusBadRequest, "bad_cursor")
	// Another class has none of them.
	if p := recentOf(t, f.do("GET", decisionsPath(c.other), "", w.ProfA)); len(p.Decisions) != 0 {
		t.Errorf("another class: %+v", p)
	}
	// A bounded page: 61 decisions give 50 and more, then the 11 left.
	f.exec(t, `INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body) SELECT app_uuid_v7(), $1, $2, $3, $4, 'bulk-' || i, 'x' FROM generate_series(1, 55) i`,
		w.A.Org.ID, c.class, c.channel, c.badr)
	f.exec(t, `INSERT INTO chat_reports (id, org_id, class_id, message_id, reporter_id, author_id, handled_at, handled_by, decision)
		SELECT app_uuid_v7(), $1, $2, m.id, $3, $4, now() - interval '1 day', $5, 'dismiss' FROM chat_messages m WHERE m.client_id LIKE 'bulk-%' AND m.class_id = $2`,
		w.A.Org.ID, c.class, c.amal, c.badr, w.A.Professor.ID)
	p := recentOf(t, f.do("GET", decisionsPath(c.class), "", w.ProfA))
	if len(p.Decisions) != 50 || !p.More {
		t.Fatalf("page: %d more %v", len(p.Decisions), p.More)
	}
	last := p.Decisions[49]
	p = recentOf(t, f.do("GET", decisionsPath(c.class)+"?before_at="+last.Decision.At.UTC().Format(time.RFC3339Nano)+"&before="+last.ReportID.String(), "", w.ProfA))
	if len(p.Decisions) != 11 || p.More {
		t.Errorf("second page: %d more %v", len(p.Decisions), p.More)
	}
}

// TestDecisionAnonymity: the reporter's identity and note appear in the
// owner's reads only: not in an event, a notification (other than the
// owner's own, ids), the audit log, the warning or anything the author or
// the class can read.
func TestDecisionAnonymity(t *testing.T) {
	f := newFixture(t)
	w := f.w
	c := f.cohort(t)
	f.dmSwitch(t, c.class, true)
	f.exec(t, `UPDATE accounts SET display_name = 'Reporter-Unique-Name' WHERE id = $1`, c.amal)
	_, r := f.reported(t, c, c.badrC, c.amalC, "b-1", "contenu", `{"kind":"cheating","details":"NOTE-SECRETE-DU-SIGNALEUR"}`)
	decidedOf(t, f.decide(c.class, r, `{"decision":"mute","mute_until":"`+time.Now().Add(time.Hour).UTC().Format(time.RFC3339)+`","warn":{"text":"Merci de respecter la classe."}}`, w.ProfA))

	secrets := []string{"Reporter-Unique-Name", "NOTE-SECRETE-DU-SIGNALEUR", c.amal.String()}
	for _, s := range secrets {
		if n := f.count(t, `SELECT count(*) FROM audit_log WHERE meta::text LIKE '%' || $1 || '%' OR target_id::text = $1`, s); n != 0 {
			t.Errorf("%q in the audit log: %d", s, n)
		}
		if n := f.count(t, `SELECT count(*) FROM events WHERE payload::text LIKE '%' || $1 || '%'`, s); n != 0 {
			t.Errorf("%q in an event: %d", s, n)
		}
		if n := f.count(t, `SELECT count(*) FROM notifications WHERE payload::text LIKE '%' || $1 || '%' AND account_id <> $2`, s, w.A.Professor.ID); n != 0 {
			t.Errorf("%q in a notification: %d", s, n)
		}
		if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE body LIKE '%' || $1 || '%'`, s); n != 0 {
			t.Errorf("%q in a message: %d", s, n)
		}
	}
	// What the author and the class read.
	dm := f.dmOf(t, c.class, nil, c.badrC, http.StatusOK)
	reads := []string{
		f.do("GET", "/app/classes/"+c.class.String()+"/chat", "", c.badrC).Body.String(),
		f.do("GET", msgsPath(c.channel), "", c.badrC).Body.String(),
		f.do("GET", msgsPath(dm.ID), "", c.badrC).Body.String(),
		f.do("GET", msgsPath(c.channel), "", c.amalC).Body.String(),
		f.do("GET", "/app/chat/unread", "", c.badrC).Body.String(),
		f.do("GET", "/app/classes/"+c.class.String()+"/chat/search?q=Merci", "", c.badrC).Body.String(),
	}
	for i, body := range reads {
		for _, s := range secrets[:2] {
			if strings.Contains(body, s) {
				t.Errorf("read %d holds %q", i, s)
			}
		}
	}
	// The author cannot reach the owner's reads at all.
	for _, p := range []string{reportsPath(c.class), reviewPath(c.class, r), decisionsPath(c.class)} {
		want(t, "author reads "+p, f.do("GET", p, "", c.badrC), http.StatusForbidden, authz.CodeForbidden)
	}
	// The owner reads them.
	if v := reviewOf(t, f.do("GET", reviewPath(c.class, r), "", w.ProfA)); v.Report.Reporter.Name != "Reporter-Unique-Name" || *v.Report.Details != "NOTE-SECRETE-DU-SIGNALEUR" {
		t.Errorf("the owner's review: %+v", v.Report)
	}
}

// TestDecisionDataRights: member delete removes the reports about her, a
// purge clears what was written about her and unlinks the row, the DM warning
// goes with the DM (the purge's own chat tests cover the channel).
func TestDecisionDataRights(t *testing.T) {
	f := newFixture(t)
	w := f.w
	c := f.cohort(t)
	f.dmSwitch(t, c.class, true)
	_, rAmal := f.reported(t, c, c.amalC, c.badrC, "a-1", "du texte", `{"kind":"spam","details":"DETAIL-SUR-AMAL"}`)
	_, rBadr := f.reported(t, c, c.badrC, c.amalC, "b-1", "autre texte", `{"details":"DETAIL-SUR-BADR"}`)
	decidedOf(t, f.decide(c.class, rAmal, `{"decision":"warn","warn":{"text":"Attention Amal."}}`, w.ProfA))

	// Purge of the student (the account deleted).
	f.exec(t, `UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now() - interval '8 days' WHERE id = $1`, c.amal)
	var tomb *uuid.UUID
	if err := f.owner.QueryRow(t.Context(), `SELECT app_purge_student($1)`, c.amal).Scan(&tomb); err != nil || tomb == nil {
		t.Fatalf("purge: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_reports WHERE id = $1 AND author_id IS NULL AND reason IS NULL AND decision = 'warn'`, rAmal); n != 1 {
		t.Errorf("the report about the deleted student: kept unlinked, details cleared")
	}
	if n := f.count(t, `SELECT count(*) FROM chat_reports WHERE id = $1`, rBadr); n != 0 {
		// Her report on Badr's message goes with her account (reporter_id's cascade).
		t.Errorf("her own report stayed")
	}
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE body LIKE '%Attention Amal%'`); n != 0 {
		t.Errorf("the warning DM survived the deletion")
	}
	if n := f.count(t, `SELECT count(*) FROM chat_reports WHERE reason LIKE '%DETAIL-SUR-AMAL%'`); n != 0 {
		t.Errorf("details about her remain")
	}

	// Member delete: Badr's membership deleted, the reports about him go.
	_, rBadr2 := f.reported(t, c, c.badrC, thirdOf(t, f, c), "b-2", "encore", `{"details":"DETAIL-2-SUR-BADR"}`)
	badrM := memberOf(t, f, c.class, c.badr)
	var res map[string]any
	if err := f.owner.QueryRow(t.Context(), `SELECT app_delete_class_member($1, $2, $3, $4)`, w.A.Org.ID, c.class, badrM, w.A.Professor.ID).Scan(&res); err != nil || res["error"] != nil {
		t.Fatalf("member delete: %v %v", res, err)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_reports WHERE id = $1`, rBadr2); n != 0 {
		t.Errorf("the report about the deleted member stayed")
	}
	if n := f.count(t, `SELECT count(*) FROM chat_reports WHERE author_id = $1`, c.badr); n != 0 {
		t.Errorf("%d reports about the deleted member remain", n)
	}
}

// thirdOf adds another active student of the class and returns their cookie.
func thirdOf(t *testing.T, f fixture, c cohort) *http.Cookie {
	t.Helper()
	_, _, ck := f.student(t, c.class, "active")
	return ck
}

// TestDecideMuteNeverShortens: a mute decision keeps the later end of a mute
// that still holds (an open-ended mute stays open-ended), makes an
// open-ended decision over a mute with an end open-ended, and the record
// (the report, the audit) says what was applied.
func TestDecideMuteNeverShortens(t *testing.T) {
	f := newFixture(t)
	w := f.w
	clk := f.clock()
	c := f.cohort(t)
	badrM := memberOf(t, f, c.class, c.badr)
	var reports [6]uuid.UUID
	for i := range reports {
		_, reports[i] = f.reported(t, c, c.badrC, c.amalC, fmt.Sprintf("b-%d", i), "m", "")
	}
	at := func(d time.Duration) time.Time { return clk.Now().Add(d).UTC().Truncate(time.Second) }
	iso := func(x time.Time) string { return x.Format(time.RFC3339) }
	memberUntil := func() *time.Time {
		t.Helper()
		var u *time.Time
		if err := f.owner.QueryRow(t.Context(), `SELECT chat_muted_until FROM class_members WHERE id = $1`, badrM).Scan(&u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	reset := func() {
		f.exec(t, `UPDATE class_members SET chat_muted_at = NULL, chat_muted_until = NULL WHERE id = $1`, badrM)
	}
	setMute := func(body string) {
		t.Helper()
		muteOf(t, f.do("PUT", mutePath(c.class, badrM), body, w.ProfA))
	}
	decideMute := func(i int, until *time.Time) *time.Time {
		t.Helper()
		body := `{"decision":"mute"}`
		if until != nil {
			body = fmt.Sprintf(`{"decision":"mute","mute_until":%q}`, iso(*until))
		}
		return decidedOf(t, f.decide(c.class, reports[i], body, w.ProfA)).Report.Decision.MuteUntil
	}

	// Longer existing end stays.
	long, short := at(48*time.Hour), at(24*time.Hour)
	setMute(fmt.Sprintf(`{"muted":true,"until":%q}`, iso(long)))
	if got := decideMute(0, &short); got == nil || !got.Equal(long) {
		t.Errorf("shorter decision over a longer mute: recorded %v, want %v", got, long)
	}
	if u := memberUntil(); u == nil || !u.Equal(long) {
		t.Errorf("member until %v, want %v", u, long)
	}
	// Open-ended existing stays open-ended.
	reset()
	setMute(`{"muted":true}`)
	if got := decideMute(1, &short); got != nil {
		t.Errorf("decision over an open-ended mute: recorded %v, want none", got)
	}
	if u := memberUntil(); u != nil {
		t.Errorf("member until %v, want none", u)
	}
	// An open-ended decision over a mute with an end: open-ended.
	reset()
	setMute(fmt.Sprintf(`{"muted":true,"until":%q}`, iso(at(time.Hour))))
	if got := decideMute(2, nil); got != nil {
		t.Errorf("open-ended decision: recorded %v, want none", got)
	}
	if u := memberUntil(); u != nil {
		t.Errorf("member until %v, want none", u)
	}
	// A longer decision extends.
	reset()
	setMute(fmt.Sprintf(`{"muted":true,"until":%q}`, iso(at(time.Hour))))
	if got := decideMute(3, &short); got == nil || !got.Equal(short) {
		t.Errorf("longer decision: recorded %v, want %v", got, short)
	}
	if u := memberUntil(); u == nil || !u.Equal(short) {
		t.Errorf("member until %v, want %v", u, short)
	}
	// An ended mute does not count: the decision's end applies.
	reset()
	setMute(fmt.Sprintf(`{"muted":true,"until":%q}`, iso(at(time.Hour))))
	clk.Advance(2 * time.Hour)
	again := at(3 * time.Hour)
	if got := decideMute(4, &again); got == nil || !got.Equal(again) {
		t.Errorf("decision over an ended mute: recorded %v, want %v", got, again)
	}
	// The audit says what was applied: the first decision's mute left the
	// stored end alone and recorded the long end.
	var u string
	if err := f.owner.QueryRow(t.Context(), `SELECT meta->>'until' FROM audit_log WHERE action = 'chat.report_decided' AND meta->>'report' = $1`, reports[0].String()).Scan(&u); err != nil {
		t.Fatal(err)
	}
	if got, err := time.Parse(time.RFC3339Nano, u); err != nil || !got.Equal(long) {
		t.Errorf("audited until %q, want %v", u, long)
	}
	var stored *time.Time
	if err := f.owner.QueryRow(t.Context(), `SELECT mute_until FROM chat_reports WHERE id = $1`, reports[1]).Scan(&stored); err != nil || stored != nil {
		t.Errorf("stored mute_until of the open-ended case: %v %v", stored, err)
	}
}

// TestReviewStatsZone: the semester's window is in the org's zone: a message
// just before local midnight of starts_on (Africa/Casablanca, UTC+1 in
// July) is out, just after is in; the same at the end.
func TestReviewStatsZone(t *testing.T) {
	f := newFixture(t)
	w := f.w
	c := f.cohort(t)
	f.exec(t, `UPDATE orgs SET timezone = 'Africa/Casablanca' WHERE id = $1`, w.A.Org.ID)
	f.exec(t, `UPDATE semesters SET starts_on = '2026-07-01', ends_on = '2026-07-31' WHERE org_id = $1`, w.A.Org.ID)
	_, rt := f.reported(t, c, c.badrC, c.amalC, "b-now", "maintenant", "")
	stamps := map[string]string{
		"before-start": "2026-06-30 22:59:59+00", "after-start": "2026-06-30 23:00:01+00",
		"before-end": "2026-07-31 22:59:59+00", "after-end": "2026-07-31 23:00:01+00",
	}
	for name, ts := range stamps {
		f.exec(t, `INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body, created_at) VALUES (app_uuid_v7(), $1, $2, $3, $4, $5, 'x', $6::timestamptz)`,
			w.A.Org.ID, c.class, c.channel, c.badr, name, ts)
		f.exec(t, `INSERT INTO chat_reports (id, org_id, class_id, message_id, reporter_id, author_id, created_at)
			SELECT app_uuid_v7(), $1, $2, m.id, $3, $4, $5::timestamptz FROM chat_messages m WHERE m.client_id = $6`, w.A.Org.ID, c.class, c.amal, c.badr, ts, name)
	}
	v := reviewOf(t, f.do("GET", reviewPath(c.class, rt), "", w.ProfA))
	if v.Stats == nil || v.Stats.Messages != 2 || v.Stats.Reports != 2 {
		t.Errorf("stats: %+v, want 2 messages and 2 reports (after-start, before-end)", v.Stats)
	}
	if v.Stats != nil && (v.Stats.Since.UTC().Format(time.RFC3339) != "2026-06-30T23:00:00Z" || v.Stats.Until.UTC().Format(time.RFC3339) != "2026-07-31T23:00:00Z") {
		t.Errorf("window: %v to %v", v.Stats.Since, v.Stats.Until)
	}
}

// TestDecideConcurrent: two parallel decisions on one report give one 200
// and one 409 with a single effect; a decision against the old "handled"
// button leaves exactly one record, whoever wins.
func TestDecideConcurrent(t *testing.T) {
	f := newFixture(t)
	w := f.w
	c := f.cohort(t)
	f.dmSwitch(t, c.class, true)
	run := func(fns ...func() *httptest.ResponseRecorder) []*httptest.ResponseRecorder {
		out := make([]*httptest.ResponseRecorder, len(fns))
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i, fn := range fns {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				out[i] = fn()
			}()
		}
		close(start)
		wg.Wait()
		return out
	}
	for i := range 6 {
		m, r := f.reported(t, c, c.badrC, c.amalC, fmt.Sprintf("b-%d", i), "contenu", "")
		warn := `{"decision":"delete","warn":{"text":"Attention."}}`
		recs := run(func() *httptest.ResponseRecorder { return f.decide(c.class, r, warn, w.ProfA) },
			func() *httptest.ResponseRecorder { return f.decide(c.class, r, warn, w.ProfA) })
		ok, conflict := 0, 0
		for _, rec := range recs {
			switch {
			case rec.Code == http.StatusOK:
				ok++
			case rec.Code == http.StatusConflict && errCode(rec) == "already_handled":
				conflict++
			default:
				t.Errorf("round %d: %d %s", i, rec.Code, rec.Body)
			}
		}
		if ok != 1 || conflict != 1 {
			t.Errorf("round %d: %d ok, %d conflict", i, ok, conflict)
		}
		if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action IN ('chat.report_decided', 'chat.message_deleted') AND (meta->>'report' = $1 OR target_id = $2)`, r.String(), m.ID); n != 2 {
			t.Errorf("round %d: %d audit rows, want 2 (one decision, one deletion)", i, n)
		}
	}
	// One warning per decided report: 6 DMs, none doubled.
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE body = 'Attention.'`); n != 6 {
		t.Errorf("warnings: %d, want 6", n)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE sender_id = $1 AND deleted_at IS NOT NULL`, c.badr); n != 6 {
		t.Errorf("deleted messages: %d, want 6", n)
	}

	// Decision against the old "handled" button.
	for i := range 8 {
		m, r := f.reported(t, c, c.amalC, c.badrC, fmt.Sprintf("a-%d", i), "contenu", "")
		recs := run(func() *httptest.ResponseRecorder { return f.decide(c.class, r, `{"decision":"delete"}`, w.ProfA) },
			func() *httptest.ResponseRecorder { return f.do("PUT", handledPath(c.class, r), "", w.ProfA) })
		if recs[1].Code != http.StatusOK {
			t.Errorf("round %d: handled %d %s", i, recs[1].Code, recs[1].Body)
		}
		var decision string
		var deleted bool
		if err := f.owner.QueryRow(t.Context(), `SELECT r.decision, m.deleted_at IS NOT NULL FROM chat_reports r JOIN chat_messages m ON m.id = r.message_id WHERE r.id = $1`, r).Scan(&decision, &deleted); err != nil {
			t.Fatal(err)
		}
		switch recs[0].Code {
		case http.StatusOK:
			if decision != "delete" || !deleted {
				t.Errorf("round %d: decision won but %q, deleted %v", i, decision, deleted)
			}
		case http.StatusConflict:
			if decision != "dismiss" || deleted {
				t.Errorf("round %d: handled won but %q, deleted %v", i, decision, deleted)
			}
		default:
			t.Errorf("round %d: decide %d %s", i, recs[0].Code, recs[0].Body)
		}
		if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action IN ('chat.report_decided', 'chat.report_handled') AND (meta->>'report' = $1)`, r.String()); n != 1 {
			t.Errorf("round %d: %d record audits, want 1", i, n)
		}
		_ = m
	}
}
