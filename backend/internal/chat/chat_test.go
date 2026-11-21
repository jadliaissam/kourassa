package chat_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/chat"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	nt "github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

type fixture struct {
	h     http.Handler
	api   *pgxpool.Pool
	owner *pgxpool.Pool
	authn *auth.Service
	w     *authztest.World
	svc   *chat.Service
	reg   *authz.Registry
	cls   *classes.Service
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	cfg := config.Default()
	cfg.CookieSecure = false
	authn := auth.New(cfg, api)
	mux := http.NewServeMux()
	svc := chat.New(api, chat.Config{})
	reg := authz.NewRegistry(mux, authn)
	svc.Routes(reg)
	// The professor's class read (chat_class_enabled).
	cls := classes.New(api)
	cls.Routes(reg)
	return fixture{cls: cls, h: mux, api: api, owner: owner, authn: authn, w: authztest.NewWorld(t, authn, owner), svc: svc, reg: reg}
}

func (f fixture) do(method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, body, c)
}

func (f fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.owner.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func errCode(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

func want(t *testing.T, what string, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status || (code != "" && errCode(rec) != code) {
		t.Errorf("%s: %d %s, want %d %s", what, rec.Code, rec.Body, status, code)
	}
}

// class makes a class of org A's professor.
func (f fixture) class(t *testing.T, title string) uuid.UUID {
	t.Helper()
	return f.classIn(t, f.w.A.Org.ID, f.w.A.Professor.ID, title)
}

// classIn makes a class of professor prof in org.
func (f fixture) classIn(t *testing.T, org, prof uuid.UUID, title string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(f.owner)
	var semID uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT id FROM semesters WHERE org_id = $1 LIMIT 1`, org).Scan(&semID); err != nil {
		start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
		y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: org, Label: "Y", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
		if err != nil {
			t.Fatal(err)
		}
		sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: org, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
		if err != nil {
			t.Fatal(err)
		}
		semID = sem.ID
	}
	course, err := q.CreateCourse(ctx, dbq.CreateCourseParams{ID: db.NewID(), OwnerID: prof, Title: "BD", Language: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	code, err := classes.NewJoinCode()
	if err != nil {
		t.Fatal(err)
	}
	cl, err := q.CreateClass(ctx, dbq.CreateClassParams{ID: db.NewID(), OrgID: org, CourseID: course.ID, SemesterID: semID, OwnerID: prof,
		Title: title, JoinCode: code, DefaultSessionMinutes: 120, DefaultLateAfterMinutes: 10, QrStepSeconds: 20, GradeRelease: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	return cl.ID
}

// session signs account in (org A) and returns its cookie.
func (f fixture) session(t *testing.T, account uuid.UUID) *http.Cookie {
	t.Helper()
	token := "chat-session-" + uuid.NewString()
	f.exec(t, `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id) VALUES (gen_random_uuid(), $1, sha256($2::bytea), now() + interval '1 hour', $3)`,
		account, token, f.w.A.Org.ID)
	return &http.Cookie{Name: auth.CookieName, Value: token}
}

// colleague signs in another professor of org A.
func (f fixture) colleague(t *testing.T) *http.Cookie {
	t.Helper()
	id := uuid.New()
	f.exec(t, `INSERT INTO accounts (id, kind, email, display_name) VALUES ($1, 'professor', $2, 'Collègue')`, id, id.String()+"@prof.test")
	f.exec(t, `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, f.w.A.Org.ID, id)
	return f.session(t, id)
}

// student adds a student with that membership status to class and signs
// them in.
func (f fixture) student(t *testing.T, class uuid.UUID, status string) (account, member uuid.UUID, c *http.Cookie) {
	t.Helper()
	account, member = nt.Student(t, f.owner, f.w.A.Org.ID, class, status, "active")
	return account, member, f.session(t, account)
}

// cohort is a class with the chat on: two active students, a pending and a
// removed member, and a student of another class of the same professor.
type cohort struct {
	class, channel, other                uuid.UUID
	amal, badr                           uuid.UUID
	amalC, badrC, pendC, remC, strangerC *http.Cookie
	rejC                                 *http.Cookie
	remMember                            uuid.UUID
}

func (f fixture) cohort(t *testing.T) cohort {
	t.Helper()
	var c cohort
	c.class = f.class(t, "L3")
	c.other = f.class(t, "M1")
	c.amal, _, c.amalC = f.student(t, c.class, "active")
	c.badr, _, c.badrC = f.student(t, c.class, "active")
	_, _, c.pendC = f.student(t, c.class, "pending")
	_, _, c.rejC = f.student(t, c.class, "rejected")
	_, c.remMember, c.remC = f.student(t, c.class, "removed")
	_, _, c.strangerC = f.student(t, c.other, "active")
	c.channel = f.turn(t, c.class, true)
	return c
}

// turn sets the class's switch as its owner and returns the class channel.
func (f fixture) turn(t *testing.T, class uuid.UUID, on bool) uuid.UUID {
	t.Helper()
	rec := f.do("PUT", "/app/classes/"+class.String()+"/chat-settings", fmt.Sprintf(`{"class_enabled":%v}`, on), f.w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("turn %v: %d %s", on, rec.Code, rec.Body)
	}
	ch := chatOf(t, rec)
	if ch.ClassEnabled != on || len(ch.Channels) != 1 || ch.Channels[0].Kind != chat.KindClass || ch.Channels[0].Enabled != on {
		t.Fatalf("turn %v: %+v", on, ch)
	}
	return ch.Channels[0].ID
}

func chatOf(t *testing.T, rec *httptest.ResponseRecorder) chat.Chat {
	t.Helper()
	var v struct{ Chat chat.Chat }
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %d %s: %v", rec.Code, rec.Body, err)
	}
	return v.Chat
}

func msgOf(t *testing.T, rec *httptest.ResponseRecorder) chat.Message {
	t.Helper()
	var v struct{ Message chat.Message }
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %d %s: %v", rec.Code, rec.Body, err)
	}
	return v.Message
}

type page struct {
	Messages []chat.Message
	More     bool
}

func pageOf(t *testing.T, rec *httptest.ResponseRecorder) page {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("page: %d %s", rec.Code, rec.Body)
	}
	var p page
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func msgsPath(ch uuid.UUID) string { return "/app/chat/channels/" + ch.String() + "/messages" }

func (f fixture) post(ch uuid.UUID, clientID, body string, c *http.Cookie) *httptest.ResponseRecorder {
	b, _ := json.Marshal(map[string]string{"client_id": clientID, "body": body})
	return f.do("POST", msgsPath(ch), string(b), c)
}

func (f fixture) events(t *testing.T, class uuid.UUID, typ string) int {
	t.Helper()
	return f.count(t, `SELECT count(*) FROM events WHERE topic = $1 AND type = $2`, classes.ClassTopic(class), typ)
}

// TestChatSettings: off by default; the owner turns it on (the channel is
// made, audited once, told on the class topic) and off; a student's list
// shows the channel only when on; the class read carries the switch;
// another professor 404, a student 403, impersonation 403, a read-only
// class 409.
func TestChatSettings(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class := f.class(t, "L3")
	_, _, amalC := f.student(t, class, "active")
	base := "/app/classes/" + class.String()

	if ch := chatOf(t, f.do("GET", base+"/chat", "", w.ProfA)); ch.ClassEnabled || len(ch.Channels) != 0 || ch.ReadOnly != "" {
		t.Errorf("default (owner): %+v", ch)
	}
	if ch := chatOf(t, f.do("GET", base+"/chat", "", amalC)); ch.ClassEnabled || len(ch.Channels) != 0 {
		t.Errorf("default (student): %+v", ch)
	}
	var cv struct {
		Class struct {
			ChatClassEnabled *bool `json:"chat_class_enabled"`
		}
	}
	if err := json.Unmarshal(f.do("GET", base, "", w.ProfA).Body.Bytes(), &cv); err != nil || cv.Class.ChatClassEnabled == nil || *cv.Class.ChatClassEnabled {
		t.Errorf("class read: %+v %v", cv, err)
	}

	want(t, "no body", f.do("PUT", base+"/chat-settings", `{}`, w.ProfA), http.StatusBadRequest, "invalid_settings")
	want(t, "colleague", f.do("PUT", base+"/chat-settings", `{"class_enabled":true}`, f.colleague(t)), http.StatusNotFound, "")
	want(t, "other org", f.do("PUT", base+"/chat-settings", `{"class_enabled":true}`, w.ProfB), http.StatusNotFound, "")
	want(t, "student", f.do("PUT", base+"/chat-settings", `{"class_enabled":true}`, amalC), http.StatusForbidden, authz.CodeForbidden)
	w.EnsureImpersonation(t)
	want(t, "impersonation", f.do("PUT", base+"/chat-settings", `{"class_enabled":true}`, w.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)
	if n := f.count(t, `SELECT count(*) FROM chat_channels WHERE class_id = $1`, class); n != 0 {
		t.Fatalf("a refused PUT made %d channels", n)
	}

	ch := f.turn(t, class, true)
	f.turn(t, class, true) // no change
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'class.chat_settings_changed' AND target_id = $1 AND meta = '{"class_enabled": true, "dm_enabled": false}'`, class); n != 1 {
		t.Errorf("audits on: %d", n)
	}
	if n := f.events(t, class, chat.EventSettings); n != 1 {
		t.Errorf("settings events: %d", n)
	}
	if err := json.Unmarshal(f.do("GET", base, "", w.ProfA).Body.Bytes(), &cv); err != nil || !*cv.Class.ChatClassEnabled {
		t.Errorf("class read on: %+v %v", cv, err)
	}
	if c := chatOf(t, f.do("GET", base+"/chat", "", amalC)); !c.ClassEnabled || len(c.Channels) != 1 || c.Channels[0].ID != ch || !c.Channels[0].CanSend {
		t.Errorf("student on: %+v", c)
	}
	// Impersonation reads, and cannot send.
	w.EnsureImpersonation(t)
	if c := chatOf(t, f.do("GET", base+"/chat", "", w.ImpersonatingA)); len(c.Channels) != 1 || c.Channels[0].CanSend {
		t.Errorf("impersonation: %+v", c)
	}

	// Off: the student loses the channel, the owner keeps it (the same one
	// when turned on again).
	f.turn(t, class, false)
	if c := chatOf(t, f.do("GET", base+"/chat", "", amalC)); c.ClassEnabled || len(c.Channels) != 0 {
		t.Errorf("student off: %+v", c)
	}
	if c := chatOf(t, f.do("GET", base+"/chat", "", w.ProfA)); len(c.Channels) != 1 || c.Channels[0].ID != ch || c.Channels[0].CanSend {
		t.Errorf("owner off: %+v", c)
	}
	if again := f.turn(t, class, true); again != ch {
		t.Errorf("a second channel: %s, %s", again, ch)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'class.chat_settings_changed' AND target_id = $1`, class); n != 3 {
		t.Errorf("audits: %d", n)
	}

	// A read-only class: 409, and its chat says why.
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, class)
	want(t, "archived", f.do("PUT", base+"/chat-settings", `{"class_enabled":false}`, w.ProfA), http.StatusConflict, "class_read_only")
	if c := chatOf(t, f.do("GET", base+"/chat", "", amalC)); c.ReadOnly != "class_archived" || len(c.Channels) != 1 || c.Channels[0].CanSend {
		t.Errorf("archived: %+v", c)
	}
}

// TestChatMessages: sending, reading, paging, the idempotent resend, own
// delete; the switch, the read-only class and impersonation.
func TestChatMessages(t *testing.T) {
	f := newFixture(t)
	w := f.w
	c := f.cohort(t)

	rec := f.post(c.channel, "m-1", "  Bonjour à tous\r\n  ", c.amalC)
	if rec.Code != http.StatusCreated {
		t.Fatalf("send: %d %s", rec.Code, rec.Body)
	}
	first := msgOf(t, rec)
	if first.Body != "Bonjour à tous" || !first.Mine || first.Sender.ID != c.amal || first.Sender.Role != "student" || first.Deleted != nil || first.ChannelID != c.channel {
		t.Errorf("sent: %+v", first)
	}
	// The resend: the stored message, 200, nothing new (even with another body).
	rec = f.post(c.channel, "m-1", "Bonjour (bis)", c.amalC)
	if rec.Code != http.StatusOK || msgOf(t, rec).ID != first.ID || msgOf(t, rec).Body != "Bonjour à tous" {
		t.Errorf("resend: %d %s", rec.Code, rec.Body)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE channel_id = $1`, c.channel); n != 1 {
		t.Errorf("stored %d", n)
	}
	if n := f.events(t, c.class, chat.EventMessage); n != 1 {
		t.Errorf("message events: %d", n)
	}
	var payload string
	if err := f.owner.QueryRow(context.Background(), `SELECT payload::text FROM events WHERE topic = $1 AND type = $2`, classes.ClassTopic(c.class), chat.EventMessage).Scan(&payload); err != nil ||
		payload != fmt.Sprintf(`{"id": "%s", "channel": "%s"}`, first.ID, c.channel) {
		t.Errorf("payload: %s %v", payload, err)
	}
	// The same client_id into another channel: refused, nothing leaked.
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES (gen_random_uuid(), $1, $2, $3, 'active')`, w.A.Org.ID, c.other, c.amal)
	otherCh := f.turn(t, c.other, true)
	rec = f.post(otherCh, "m-1", "Ailleurs", c.amalC)
	want(t, "client_id reused", rec, http.StatusConflict, "client_id_reused")
	if strings.Contains(rec.Body.String(), "Bonjour") {
		t.Errorf("reuse leaks: %s", rec.Body)
	}

	// Body and client_id checks.
	for _, x := range []struct{ cid, body, code string }{
		{"m-x", "   ", "invalid_body"},
		{"m-x", "", "invalid_body"},
		{"m-x", strings.Repeat("é", chat.MaxBody+1), "invalid_body"},
		{"m-x", "a\x00b", "invalid_body"},
		{"m-x", "bell\x07", "invalid_body"},
		{"m-x", "es\u0085c", "invalid_body"},
		{"", "ok", "invalid_client_id"},
		{strings.Repeat("a", 65), "ok", "invalid_client_id"},
		{"a b", "ok", "invalid_client_id"},
	} {
		want(t, fmt.Sprintf("%q/%q", x.cid, x.body[:min(len(x.body), 10)]), f.post(c.channel, x.cid, x.body, c.amalC), http.StatusBadRequest, x.code)
	}
	if rec := f.post(c.channel, "m-max", strings.Repeat("é", chat.MaxBody), c.amalC); rec.Code != http.StatusCreated {
		t.Errorf("2,000 characters: %d", rec.Code)
	}
	if m := msgOf(t, f.post(c.channel, "m-tab", "ligne 1\n\tligne 2", c.badrC)); m.Body != "ligne 1\n\tligne 2" {
		t.Errorf("newline and tab: %q", m.Body)
	}

	// The professor writes; everyone active reads in order.
	prof := msgOf(t, f.post(c.channel, "p-1", "Bienvenue", w.ProfA))
	if prof.Sender.Role != "professor" || !prof.Mine {
		t.Errorf("professor: %+v", prof)
	}
	p := pageOf(t, f.do("GET", msgsPath(c.channel), "", c.badrC))
	if len(p.Messages) != 4 || p.More || p.Messages[0].ID != prof.ID || p.Messages[3].ID != first.ID || p.Messages[3].Mine {
		t.Errorf("badr reads %+v", p)
	}

	// Keyset: 6 more, pages of 3, before newest first, after oldest first.
	var sent []uuid.UUID
	for i := range 6 {
		sent = append(sent, msgOf(t, f.post(c.channel, fmt.Sprintf("k-%d", i), fmt.Sprintf("n°%d", i), c.badrC)).ID)
	}
	p = pageOf(t, f.do("GET", msgsPath(c.channel)+"?limit=3", "", c.amalC))
	if len(p.Messages) != 3 || !p.More || p.Messages[0].ID != sent[5] || p.Messages[2].ID != sent[3] {
		t.Errorf("newest: %+v", p)
	}
	p = pageOf(t, f.do("GET", msgsPath(c.channel)+"?limit=3&before="+sent[3].String(), "", c.amalC))
	if len(p.Messages) != 3 || !p.More || p.Messages[0].ID != sent[2] || p.Messages[2].ID != sent[0] {
		t.Errorf("before: %+v", p)
	}
	p = pageOf(t, f.do("GET", msgsPath(c.channel)+"?limit=4&after="+prof.ID.String(), "", c.amalC))
	if len(p.Messages) != 4 || !p.More || p.Messages[0].ID != sent[0] || p.Messages[3].ID != sent[3] {
		t.Errorf("after: %+v", p)
	}
	p = pageOf(t, f.do("GET", msgsPath(c.channel)+"?after="+sent[3].String(), "", c.amalC))
	if len(p.Messages) != 2 || p.More || p.Messages[1].ID != sent[5] {
		t.Errorf("after, last: %+v", p)
	}
	want(t, "both cursors", f.do("GET", msgsPath(c.channel)+"?after="+sent[0].String()+"&before="+sent[1].String(), "", c.amalC), http.StatusBadRequest, "bad_cursor")
	want(t, "bad cursor", f.do("GET", msgsPath(c.channel)+"?before=x", "", c.amalC), http.StatusBadRequest, "bad_cursor")
	want(t, "limit 51", f.do("GET", msgsPath(c.channel)+"?limit=51", "", c.amalC), http.StatusBadRequest, "bad_limit")
	// Ids grow with the order of the commits.
	if n := f.count(t, `SELECT count(*) FROM (SELECT id, lag(created_at) OVER (ORDER BY id) AS prev, created_at FROM chat_messages WHERE channel_id = $1) x WHERE x.prev > x.created_at`, c.channel); n != 0 {
		t.Errorf("%d ids out of order", n)
	}

	// Own delete: a tombstone, told once; another's: 403.
	del := "/app/chat/messages/" + first.ID.String()
	want(t, "badr deletes amal's", f.do("DELETE", del, "", c.badrC), http.StatusForbidden, "not_author")
	// The owner's deletion of another's message: TestChatModerationDelete (M8-T04a).
	w.EnsureImpersonation(t)
	want(t, "impersonation deletes", f.do("DELETE", "/app/chat/messages/"+prof.ID.String(), "", w.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)
	want(t, "delete", f.do("DELETE", del, "", c.amalC), http.StatusNoContent, "")
	want(t, "delete again", f.do("DELETE", del, "", c.amalC), http.StatusNoContent, "")
	if n := f.events(t, c.class, chat.EventDeleted); n != 1 {
		t.Errorf("deleted events: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE id = $1 AND body = '' AND deleted_by = $2 AND deleted_at IS NOT NULL`, first.ID, c.amal); n != 1 {
		t.Error("no tombstone")
	}
	p = pageOf(t, f.do("GET", msgsPath(c.channel)+"?after="+uuid.Nil.String()+"&limit=1", "", c.badrC))
	if m := p.Messages[0]; m.ID != first.ID || m.Body != "" || m.Deleted == nil || m.Deleted.By != "author" || strings.Contains(fmt.Sprint(p), "Bonjour") {
		t.Errorf("tombstone: %+v", p.Messages[0])
	}
	// The resend of a deleted message returns its tombstone.
	if m := msgOf(t, f.post(c.channel, "m-1", "Bonjour à tous", c.amalC)); m.ID != first.ID || m.Deleted == nil || m.Body != "" {
		t.Errorf("resend of a deleted one: %+v", m)
	}

	// Impersonation reads the history and cannot write.
	if p := pageOf(t, f.do("GET", msgsPath(c.channel), "", w.ImpersonatingA)); len(p.Messages) != 10 {
		t.Errorf("impersonation reads %d", len(p.Messages))
	}
	want(t, "impersonation sends", f.post(c.channel, "imp-1", "x", w.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)

	// Off: students 403 chat_disabled (read, send, delete), the owner reads
	// the history and cannot send; on again, all of it is back.
	f.turn(t, c.class, false)
	want(t, "student reads off", f.do("GET", msgsPath(c.channel), "", c.badrC), http.StatusForbidden, "chat_disabled")
	want(t, "student sends off", f.post(c.channel, "off-1", "x", c.badrC), http.StatusForbidden, "chat_disabled")
	want(t, "student deletes off", f.do("DELETE", "/app/chat/messages/"+sent[0].String(), "", c.badrC), http.StatusForbidden, "chat_disabled")
	want(t, "owner sends off", f.post(c.channel, "off-2", "x", w.ProfA), http.StatusForbidden, "chat_disabled")
	if p := pageOf(t, f.do("GET", msgsPath(c.channel), "", w.ProfA)); len(p.Messages) != 10 {
		t.Errorf("owner reads off: %d", len(p.Messages))
	}
	f.turn(t, c.class, true)
	if p := pageOf(t, f.do("GET", msgsPath(c.channel), "", c.badrC)); len(p.Messages) != 10 {
		t.Errorf("back on: %d", len(p.Messages))
	}

	// Read-only (archived class, archived org, inactive owner): reads, no
	// writes.
	for _, x := range []struct{ on, off string }{
		{`UPDATE classes SET archived_at = now() WHERE id = $1`, `UPDATE classes SET archived_at = NULL WHERE id = $1`},
		{`UPDATE orgs SET archived_at = now() WHERE id = (SELECT org_id FROM classes WHERE id = $1)`, `UPDATE orgs SET archived_at = NULL WHERE id = (SELECT org_id FROM classes WHERE id = $1)`},
	} {
		f.exec(t, x.on, c.class)
		want(t, "read-only send", f.post(c.channel, "ro-"+uuid.NewString(), "x", c.badrC), http.StatusConflict, "class_read_only")
		want(t, "read-only delete", f.do("DELETE", "/app/chat/messages/"+sent[0].String(), "", c.badrC), http.StatusConflict, "class_read_only")
		if p := pageOf(t, f.do("GET", msgsPath(c.channel), "", c.badrC)); len(p.Messages) != 10 {
			t.Errorf("read-only reads %d", len(p.Messages))
		}
		f.exec(t, x.off, c.class)
	}
	f.exec(t, `UPDATE org_memberships SET status = 'disabled' WHERE professor_id = $1`, w.A.Professor.ID)
	want(t, "owner inactive", f.post(c.channel, "ro-owner", "x", c.badrC), http.StatusConflict, "class_read_only")
	f.exec(t, `UPDATE org_memberships SET status = 'active' WHERE professor_id = $1`, w.A.Professor.ID)
	if n := f.events(t, c.class, chat.EventMessage); n != 10 {
		t.Errorf("message events in all: %d, want one per message", n)
	}
}

// TestChatAccess (IDOR and tenancy): another org's professor, a colleague,
// a student of another class, a pending, a removed member and the platform
// admin reach neither the class's chat nor its channel nor its messages;
// nothing of the channel leaks.
func TestChatAccess(t *testing.T) {
	f := newFixture(t)
	w := f.w
	c := f.cohort(t)
	m := msgOf(t, f.post(c.channel, "secret-1", "SECRET-TEXT", c.amalC))
	class, ch, del := "/app/classes/"+c.class.String()+"/chat", msgsPath(c.channel), "/app/chat/messages/"+m.ID.String()
	for who, cookie := range map[string]*http.Cookie{
		"other org": w.ProfB, "colleague": f.colleague(t), "another class's student": c.strangerC,
		"pending": c.pendC, "removed": c.remC, "rejected": c.rejC, "student of org A without class": w.StudentAC,
	} {
		t.Run(who, func(t *testing.T) {
			authztest.RunIDOR(t, f.h, cookie, []authztest.IDORCase{
				{Name: "chat", Method: "GET", Path: class, Leak: c.channel.String()},
				{Name: "settings", Method: "PUT", Path: "/app/classes/" + c.class.String() + "/chat-settings", Body: `{"class_enabled":false}`},
				{Name: "messages", Method: "GET", Path: ch, Leak: "SECRET"},
				{Name: "send", Method: "POST", Path: ch, Body: `{"client_id":"x-1","body":"intrus"}`},
				{Name: "delete", Method: "DELETE", Path: del},
			})
		})
	}
	// The not-found ones answer 404 (an id is not confirmed to exist).
	want(t, "removed reads", f.do("GET", ch, "", c.remC), http.StatusNotFound, "not_found")
	want(t, "removed sends", f.post(c.channel, "r-1", "x", c.remC), http.StatusNotFound, "not_found")
	want(t, "other org reads", f.do("GET", ch, "", w.ProfB), http.StatusNotFound, "not_found")
	want(t, "admin reads", f.do("GET", ch, "", w.AdminC), http.StatusForbidden, authz.CodeForbidden)
	want(t, "admin chat", f.do("GET", class, "", w.AdminC), http.StatusForbidden, authz.CodeForbidden)
	if n := f.count(t, `SELECT count(*) FROM chat_messages`); n != 1 {
		t.Errorf("messages: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE id = $1 AND deleted_at IS NULL`, m.ID); n != 1 {
		t.Error("an intruder deleted it")
	}

	// A member removed after writing: 404 at once; their message stays
	// with their name.
	f.exec(t, `UPDATE class_members SET status = 'removed' WHERE class_id = $1 AND account_id = $2`, c.class, c.amal)
	want(t, "just removed reads", f.do("GET", ch, "", c.amalC), http.StatusNotFound, "not_found")
	want(t, "just removed deletes", f.do("DELETE", del, "", c.amalC), http.StatusNotFound, "not_found")
	if p := pageOf(t, f.do("GET", ch, "", c.badrC)); len(p.Messages) != 1 || p.Messages[0].Sender.ID != c.amal || p.Messages[0].Body != "SECRET-TEXT" {
		t.Errorf("a removed member's message: %+v", p)
	}

	// Every route checks its access class (401, 403 for the admin, the
	// impersonation, the foreign Origin).
	if n := authztest.CheckRegistry(t, f.h, w, f.reg.Routes()); n < 5 {
		t.Errorf("checked %d routes", n)
	}
}

// TestChatRateLimit: the 21st send in 10 seconds is refused (429 with
// Retry-After); a resend of a stored message does not count.
func TestChatRateLimit(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	for i := range chat.DefaultSendRate {
		if rec := f.post(c.channel, fmt.Sprintf("r-%d", i), "x", c.amalC); rec.Code != http.StatusCreated {
			t.Fatalf("send %d: %d %s", i, rec.Code, rec.Body)
		}
		if i == 0 {
			// Resends give their slot back.
			for range 5 {
				if rec := f.post(c.channel, "r-0", "x", c.amalC); rec.Code != http.StatusOK {
					t.Fatalf("resend: %d", rec.Code)
				}
			}
		}
	}
	rec := f.post(c.channel, "r-21", "x", c.amalC)
	want(t, "21st", rec, http.StatusTooManyRequests, "rate_limited")
	// At the limit, a resend of a stored message is still answered.
	want(t, "resend at the limit", f.post(c.channel, "r-3", "x", c.amalC), http.StatusOK, "")
	if ra := rec.Header().Get("Retry-After"); ra == "" || ra == "0" {
		t.Errorf("Retry-After %q", ra)
	}
	// Per account: a classmate still sends.
	if rec := f.post(c.channel, "b-1", "x", c.badrC); rec.Code != http.StatusCreated {
		t.Errorf("classmate: %d", rec.Code)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE sender_id = $1`, c.amal); n != chat.DefaultSendRate {
		t.Errorf("stored %d", n)
	}
}

// TestChatSendRollsBack: the message and its event are written in one
// transaction; a rollback leaves neither.
func TestChatSendRollsBack(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	a := auth.Actor{AccountID: c.amal, Kind: db.RoleStudent, ActiveOrgID: f.w.A.Org.ID}
	if err := f.svc.StoreThenRollBack(context.Background(), f.api, a, c.channel, "rb-1", "Bonjour"); !errors.Is(err, chat.ErrRolledBack) {
		t.Fatalf("store: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_messages`); n != 0 {
		t.Errorf("messages: %d", n)
	}
	if n := f.events(t, c.class, chat.EventMessage); n != 0 {
		t.Errorf("events: %d", n)
	}
	// The same send committed: one of each.
	if rec := f.post(c.channel, "rb-1", "Bonjour", c.amalC); rec.Code != http.StatusCreated {
		t.Fatalf("send: %d", rec.Code)
	}
	if n := f.events(t, c.class, chat.EventMessage); n != 1 {
		t.Errorf("events after a commit: %d", n)
	}
}

func TestBody(t *testing.T) {
	for in, out := range map[string]string{
		" a ":             "a",
		"a\r\nb":          "a\nb",
		"a\rb":            "a\nb",
		"\n\tx\t\n":       "x",
		"مرحبا‏بكم":       "مرحبا‏بكم",
		"emoji 👩‍💻":       "emoji 👩‍💻",
		"a\u200eb\u200cc": "a\u200eb\u200cc",
	} {
		if got, err := chat.Body(in); err != nil || got != out {
			t.Errorf("Body(%q) = %q, %v; want %q", in, got, err, out)
		}
	}
	for _, in := range []string{"", " \n ", "a\x1bb", "\xff", "a\u009fb", "a\u202eb", "a\u202ab", "a\u2066b", "a\u2069b"} {
		if _, err := chat.Body(in); err == nil {
			t.Errorf("Body(%q) accepted", in)
		}
	}
}
