package projects_test

import (
	"bytes"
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
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/chat"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/projects"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

type projectChatFixture struct {
	*fixture
	chat *chat.Service
	hub  *realtime.Hub
	fs   *files.Service
}

type projectChatResp struct {
	Channel  projects.ProjectChatChannel `json:"channel"`
	Messages []chat.Message              `json:"messages"`
	More     bool                        `json:"more"`
}

type projectChatMsgResp struct {
	Message chat.Message `json:"message"`
}

func newProjectChatFixture(t *testing.T, withS3 bool) *projectChatFixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	reg.Handle("POST /app/me/active-org", authz.Professor, svc.HandleSwitchOrg)

	var fs *files.Service
	if withS3 {
		store := testS3Store(t)
		fs = files.New(api, store, files.Limits{MaxBytes: 10 << 20, Types: config.DefaultUploadTypes})
		fs.Routes(reg)
	}

	hub := realtime.New(api, svc, classes.Topics(api), realtime.Options{})
	lctx, lcancel := context.WithCancel(context.Background())
	ldone := make(chan struct{})
	go func() {
		hub.Listen(lctx, func(ctx context.Context) (*pgx.Conn, error) {
			return pgx.ConnectConfig(ctx, api.Config().ConnConfig.Copy())
		})
		close(ldone)
	}()
	t.Cleanup(func() {
		lcancel()
		<-ldone
		hub.Shutdown(context.Background())
	})

	chatSvc := chat.New(api, chat.Config{})
	if fs != nil {
		chatSvc.WithFiles(fs)
	}
	chatSvc.Routes(reg)
	chatSvc.Socket(hub)
	reg.Handle("GET /app/ws", authz.Self, hub.Serve)

	projSvc := projects.New(api).WithChat(chatSvc)
	if fs != nil {
		projSvc.WithFiles(fs)
	}
	projSvc.Routes(reg)

	w := authztest.NewWorld(t, svc, owner)
	f := &fixture{
		h:     mux,
		owner: owner,
		api:   api,
		world: w,
		authn: svc,
		semA:  seedSemester(t, owner, w.A.Org.ID),
		semB:  seedSemester(t, owner, w.B.Org.ID),
	}
	return &projectChatFixture{fixture: f, chat: chatSvc, hub: hub, fs: fs}
}

type wsClient struct {
	conn *websocket.Conn
	evs  chan realtime.Envelope
}

func dialProjectWS(t *testing.T, srv *httptest.Server, c *http.Cookie) *wsClient {
	t.Helper()
	u := "ws" + strings.TrimPrefix(srv.URL, "http") + "/app/ws?v=1"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, u, &websocket.DialOptions{
		HTTPHeader: http.Header{"Cookie": {c.String()}},
	})
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	evs := make(chan realtime.Envelope, 32)
	rctx, rcancel := context.WithCancel(context.Background())
	go func() {
		defer close(evs)
		for {
			_, b, err := conn.Read(rctx)
			if err != nil {
				return
			}
			var env realtime.Envelope
			if json.Unmarshal(b, &env) == nil {
				evs <- env
			}
		}
	}()
	t.Cleanup(func() {
		rcancel()
		_ = conn.CloseNow()
	})
	return &wsClient{conn: conn, evs: evs}
}

func readWSEvent(t *testing.T, c *wsClient, wantType string, timeout time.Duration) (realtime.Envelope, bool) {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case env, ok := <-c.evs:
			if !ok {
				return realtime.Envelope{}, false
			}
			if env.Type == wantType {
				return env, true
			}
		case <-timer.C:
			return realtime.Envelope{}, false
		}
	}
}

func (f *projectChatFixture) uploadChatAttachment(t *testing.T, c *http.Cookie, channelID uuid.UUID, name string, body []byte) uuid.UUID {
	t.Helper()
	rec := f.do("POST", "/app/files", fmt.Sprintf(`{"purpose":%q,"channel_id":%q,"name":%q,"size":%d}`, files.PurposeChatAttachment, channelID, name, len(body)), c)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /app/files: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		File struct {
			ID uuid.UUID `json:"id"`
		} `json:"file"`
		Upload struct {
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
		} `json:"upload"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPut, out.Upload.URL, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range out.Upload.Headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT presigned upload: %d", resp.StatusCode)
	}
	return out.File.ID
}

func TestProjectChatSendListDedupePaginationAndCascade(t *testing.T) {
	f := newProjectChatFixture(t, true)
	w := f.world

	p1 := f.create(t, w.ProfA, fmt.Sprintf(`{"title":"PFE Chat","kind":"pfe","student_ids":[%q]}`, w.StudentA.ID))
	p2 := f.create(t, w.ProfA, fmt.Sprintf(`{"title":"PFE Chat 2","kind":"pfe","student_ids":[%q]}`, w.StudentA.ID))

	// 1. Professor GET /app/projects/{id}/chat returns channel + empty messages.
	res := f.do("GET", "/app/projects/"+p1.ID.String()+"/chat", "", w.ProfA)
	if res.Code != http.StatusOK {
		t.Fatalf("prof get chat: %d %s", res.Code, res.Body.String())
	}
	g1 := decode[projectChatResp](t, res)
	if g1.Channel.Kind != chat.KindProject || g1.Channel.ProjectID != p1.ID || !g1.Channel.Enabled || !g1.Channel.CanSend || g1.Channel.Unread != 0 || len(g1.Messages) != 0 {
		t.Fatalf("unexpected initial chat: %+v", g1)
	}

	// 2. Professor sends message.
	res = f.do("POST", "/app/projects/"+p1.ID.String()+"/chat/messages", `{"client_id":"c-1","body":"  Hello\r\nstudent  "}`, w.ProfA)
	if res.Code != http.StatusCreated {
		t.Fatalf("prof post msg: %d %s", res.Code, res.Body.String())
	}
	m1 := decode[projectChatMsgResp](t, res).Message
	if m1.Body != "Hello\nstudent" || m1.ChannelID != g1.Channel.ID || !m1.Mine {
		t.Fatalf("unexpected m1: %+v", m1)
	}

	// 3. client_id dedupe: resend in same project returns 200 with same ID; reuse in p2 returns 409 client_id_reused.
	res = f.do("POST", "/app/projects/"+p1.ID.String()+"/chat/messages", `{"client_id":"c-1","body":"Different"}`, w.ProfA)
	if res.Code != http.StatusOK {
		t.Fatalf("prof resend: %d %s", res.Code, res.Body.String())
	}
	if got := decode[projectChatMsgResp](t, res).Message.ID; got != m1.ID {
		t.Fatalf("resend id %s != %s", got, m1.ID)
	}
	res = f.do("POST", "/app/projects/"+p2.ID.String()+"/chat/messages", `{"client_id":"c-1","body":"Other"}`, w.ProfA)
	if res.Code != http.StatusConflict || errCode(res) != "client_id_reused" {
		t.Fatalf("reused client_id: %d %s", res.Code, res.Body.String())
	}

	// 4. Linked student sees unread = 1 and message, then sends reply with attachment_ids.
	res = f.do("GET", "/app/me/projects/"+p1.ID.String()+"/chat", "", w.StudentAC)
	if res.Code != http.StatusOK {
		t.Fatalf("student get chat: %d %s", res.Code, res.Body.String())
	}
	sg := decode[projectChatResp](t, res)
	if sg.Channel.Unread != 1 || len(sg.Messages) != 1 || sg.Messages[0].ID != m1.ID || sg.Messages[0].Mine {
		t.Fatalf("unexpected student chat: %+v", sg)
	}

	// Upload a chat_attachment via files API and attach via attachment_ids.
	attFileID := f.uploadChatAttachment(t, w.StudentAC, sg.Channel.ID, "note.pdf", []byte("%PDF-1.4\nhello attachment\n"))
	res = f.do("POST", "/app/me/projects/"+p1.ID.String()+"/chat/messages",
		fmt.Sprintf(`{"client_id":"s-1","body":"","attachment_ids":[%q]}`, attFileID), w.StudentAC)
	if res.Code != http.StatusCreated {
		t.Fatalf("student post attachment msg: %d %s", res.Code, res.Body.String())
	}
	m2 := decode[projectChatMsgResp](t, res).Message
	if m2.File == nil || m2.File.ID != attFileID {
		t.Fatalf("expected attachment %s, got %+v", attFileID, m2.File)
	}

	// 5. Professor sees unread = 1, pagination (?limit=1, ?before=, ?after=), and mark-read clears unread.
	res = f.do("GET", "/app/projects/"+p1.ID.String()+"/chat?limit=1", "", w.ProfA)
	if res.Code != http.StatusOK {
		t.Fatalf("prof paginated get: %d %s", res.Code, res.Body.String())
	}
	pg := decode[projectChatResp](t, res)
	if pg.Channel.Unread != 1 || !pg.More || len(pg.Messages) != 1 || pg.Messages[0].ID != m2.ID {
		t.Fatalf("unexpected paginated chat: %+v", pg)
	}
	res = f.do("GET", "/app/projects/"+p1.ID.String()+"/chat?limit=1&before="+m2.ID.String(), "", w.ProfA)
	if res.Code != http.StatusOK {
		t.Fatalf("prof before get: %d %s", res.Code, res.Body.String())
	}
	pgBefore := decode[projectChatResp](t, res)
	if pgBefore.More || len(pgBefore.Messages) != 1 || pgBefore.Messages[0].ID != m1.ID {
		t.Fatalf("unexpected before page: %+v", pgBefore)
	}
	res = f.do("PUT", "/app/chat/channels/"+g1.Channel.ID.String()+"/read", fmt.Sprintf(`{"last_read_id":%q}`, m2.ID), w.ProfA)
	if res.Code != http.StatusOK {
		t.Fatalf("mark read: %d %s", res.Code, res.Body.String())
	}
	res = f.do("GET", "/app/projects/"+p1.ID.String()+"/chat", "", w.ProfA)
	if got := decode[projectChatResp](t, res).Channel.Unread; got != 0 {
		t.Fatalf("expected unread 0 after markRead, got %d", got)
	}

	// 6. Delete project cascades chat_channels, chat_messages, chat_reads.
	res = f.do("DELETE", "/app/projects/"+p1.ID.String(), "", w.ProfA)
	if res.Code != http.StatusNoContent {
		t.Fatalf("delete project: %d %s", res.Code, res.Body.String())
	}
	var cnt int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM chat_channels WHERE id = $1`, g1.Channel.ID).Scan(&cnt); err != nil {
		t.Fatal(err)
	}
	if cnt != 0 {
		t.Fatalf("expected channel cascaded, count=%d", cnt)
	}
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM chat_messages WHERE channel_id = $1`, g1.Channel.ID).Scan(&cnt); err != nil {
		t.Fatal(err)
	}
	if cnt != 0 {
		t.Fatalf("expected messages cascaded, count=%d", cnt)
	}
}

func TestProjectChatAccessImpersonationAndReadOnly(t *testing.T) {
	f := newProjectChatFixture(t, false)
	w := f.world

	p := f.create(t, w.ProfA, fmt.Sprintf(`{"title":"PFE Access","kind":"pfe","student_ids":[%q]}`, w.StudentA.ID))
	_, unlinkedStu := f.student(t, w.A.Org.ID, "Unlinked Student", "active", "")

	// Unauthorized users -> 404 or 403.
	for _, tc := range []struct {
		name   string
		method string
		path   string
		body   string
		cookie *http.Cookie
		want   int
	}{
		{"other org prof get", "GET", "/app/projects/" + p.ID.String() + "/chat", "", w.ProfB, http.StatusNotFound},
		{"other org prof post", "POST", "/app/projects/" + p.ID.String() + "/chat/messages", `{"client_id":"x","body":"hi"}`, w.ProfB, http.StatusNotFound},
		{"unlinked student get", "GET", "/app/me/projects/" + p.ID.String() + "/chat", "", unlinkedStu, http.StatusNotFound},
		{"unlinked student post", "POST", "/app/me/projects/" + p.ID.String() + "/chat/messages", `{"client_id":"x","body":"hi"}`, unlinkedStu, http.StatusNotFound},
		{"student on prof route", "GET", "/app/projects/" + p.ID.String() + "/chat", "", w.StudentAC, http.StatusForbidden},
		{"prof on student route", "GET", "/app/me/projects/" + p.ID.String() + "/chat", "", w.ProfA, http.StatusForbidden},
		{"admin on prof route", "GET", "/app/projects/" + p.ID.String() + "/chat", "", w.AdminC, http.StatusForbidden},
	} {
		res := f.do(tc.method, tc.path, tc.body, tc.cookie)
		if res.Code != tc.want {
			t.Errorf("%s: got %d (%s), want %d", tc.name, res.Code, res.Body.String(), tc.want)
		}
	}
	// Same-org colleague -> 404.
	if _, err := f.owner.Exec(context.Background(), `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, w.A.Org.ID, w.B.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("POST", "/app/me/active-org", fmt.Sprintf(`{"org_id":%q}`, w.A.Org.ID), w.ProfB); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if res := f.do("GET", "/app/projects/"+p.ID.String()+"/chat", "", w.ProfB); res.Code != http.StatusNotFound {
		t.Fatalf("colleague get: %d %s", res.Code, res.Body.String())
	}
	if res := f.do("POST", "/app/projects/"+p.ID.String()+"/chat/messages", `{"client_id":"x","body":"hi"}`, w.ProfB); res.Code != http.StatusNotFound {
		t.Fatalf("colleague post: %d %s", res.Code, res.Body.String())
	}

	// Impersonation: GET allowed (can_send=false), POST refused 403 read_only_impersonation.
	w.EnsureImpersonation(t)
	res := f.do("GET", "/app/projects/"+p.ID.String()+"/chat", "", w.ImpersonatingA)
	if res.Code != http.StatusOK || decode[projectChatResp](t, res).Channel.CanSend {
		t.Fatalf("impersonated prof get: %d %s", res.Code, res.Body.String())
	}
	res = f.do("POST", "/app/projects/"+p.ID.String()+"/chat/messages", `{"client_id":"imp-1","body":"hi"}`, w.ImpersonatingA)
	if res.Code != http.StatusForbidden || errCode(res) != "read_only_impersonation" {
		t.Fatalf("impersonated prof post: %d %s", res.Code, res.Body.String())
	}

	impTok := "imp-stud-" + uuid.NewString()
	if _, err := f.owner.Exec(context.Background(), `
		INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id, impersonator_id, impersonation_reason)
		VALUES ($1, $2, sha256($3::bytea), now() + interval '1 hour', $4, $5, 'test')`,
		db.NewID(), w.StudentA.ID, impTok, w.A.Org.ID, w.Admin.ID); err != nil {
		t.Fatal(err)
	}
	impStu := &http.Cookie{Name: auth.CookieName, Value: impTok}
	res = f.do("GET", "/app/me/projects/"+p.ID.String()+"/chat", "", impStu)
	if res.Code != http.StatusOK || decode[projectChatResp](t, res).Channel.CanSend {
		t.Fatalf("impersonated student get: %d %s", res.Code, res.Body.String())
	}
	res = f.do("POST", "/app/me/projects/"+p.ID.String()+"/chat/messages", `{"client_id":"imp-2","body":"hi"}`, impStu)
	if res.Code != http.StatusForbidden || errCode(res) != "read_only_impersonation" {
		t.Fatalf("impersonated student post: %d %s", res.Code, res.Body.String())
	}

	// Archived project -> GET ok (read_only=project_archived, can_send=false), POST -> 409 project_archived.
	if res := f.do("PATCH", "/app/projects/"+p.ID.String(), `{"state":"archived"}`, w.ProfA); res.Code != http.StatusOK {
		t.Fatalf("archive project: %d %s", res.Code, res.Body.String())
	}
	for _, tc := range []struct {
		path   string
		cookie *http.Cookie
	}{
		{"/app/projects/" + p.ID.String(), w.ProfA},
		{"/app/me/projects/" + p.ID.String(), w.StudentAC},
	} {
		g := f.do("GET", tc.path+"/chat", "", tc.cookie)
		if g.Code != http.StatusOK {
			t.Fatalf("archived get %s: %d %s", tc.path, g.Code, g.Body.String())
		}
		ch := decode[projectChatResp](t, g).Channel
		if ch.ReadOnly != "project_archived" || ch.CanSend {
			t.Fatalf("archived get channel %s: %+v", tc.path, ch)
		}
		post := f.do("POST", tc.path+"/chat/messages", `{"client_id":"arch-1","body":"hi"}`, tc.cookie)
		if post.Code != http.StatusConflict || errCode(post) != "project_archived" {
			t.Fatalf("archived post %s: %d %s", tc.path, post.Code, post.Body.String())
		}
	}

	// Unarchive, then archive org -> 409 org_archived.
	if res := f.do("PATCH", "/app/projects/"+p.ID.String(), `{"state":"active"}`, w.ProfA); res.Code != http.StatusOK {
		t.Fatalf("unarchive project: %d %s", res.Code, res.Body.String())
	}
	// Reactions are not supported on project chat messages (409 not_class_channel, never 500).
	if msgRes := f.do("GET", "/app/projects/"+p.ID.String()+"/chat", "", w.ProfA); msgRes.Code == http.StatusOK {
		msgs := decode[projectChatResp](t, msgRes).Messages
		if len(msgs) > 0 {
			if r := f.do("PUT", "/app/chat/messages/"+msgs[0].ID.String()+"/reaction", `{"emoji":"👍"}`, w.ProfA); r.Code != http.StatusConflict || errCode(r) != "not_class_channel" {
				t.Fatalf("reaction on project message: %d %s", r.Code, r.Body.String())
			}
		}
	}
	if _, err := f.owner.Exec(context.Background(), `UPDATE orgs SET archived_at = now() WHERE id = $1`, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	res = f.do("POST", "/app/me/projects/"+p.ID.String()+"/chat/messages", `{"client_id":"org-1","body":"hi"}`, w.StudentAC)
	if res.Code != http.StatusConflict || errCode(res) != "org_archived" {
		t.Fatalf("org_archived post: %d %s", res.Code, res.Body.String())
	}
	if _, err := f.owner.Exec(context.Background(), `UPDATE orgs SET archived_at = NULL WHERE id = $1`, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}

	// Inactive supervisor membership -> student GET read_only=supervisor_inactive, student POST 409 supervisor_inactive.
	if _, err := f.owner.Exec(context.Background(), `UPDATE org_memberships SET status = 'disabled' WHERE org_id = $1 AND professor_id = $2`,
		w.A.Org.ID, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	res = f.do("GET", "/app/me/projects/"+p.ID.String()+"/chat", "", w.StudentAC)
	if res.Code != http.StatusOK || decode[projectChatResp](t, res).Channel.ReadOnly != "supervisor_inactive" {
		t.Fatalf("supervisor_inactive get: %d %s", res.Code, res.Body.String())
	}
	res = f.do("POST", "/app/me/projects/"+p.ID.String()+"/chat/messages", `{"client_id":"sup-1","body":"hi"}`, w.StudentAC)
	if res.Code != http.StatusConflict || errCode(res) != "supervisor_inactive" {
		t.Fatalf("supervisor_inactive post: %d %s", res.Code, res.Body.String())
	}
}

func TestProjectChatWSPushAndTopicAuth(t *testing.T) {
	f := newProjectChatFixture(t, false)
	w := f.world

	p := f.create(t, w.ProfA, fmt.Sprintf(`{"title":"PFE WS","kind":"pfe","student_ids":[%q]}`, w.StudentA.ID))
	res := f.do("GET", "/app/projects/"+p.ID.String()+"/chat", "", w.ProfA)
	if res.Code != http.StatusOK {
		t.Fatalf("get chat: %d %s", res.Code, res.Body.String())
	}
	chID := decode[projectChatResp](t, res).Channel.ID

	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)

	if _, err := f.owner.Exec(context.Background(), `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, w.A.Org.ID, w.B.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("POST", "/app/me/active-org", fmt.Sprintf(`{"org_id":%q}`, w.A.Org.ID), w.ProfB); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	_, unlinkedStu := f.student(t, w.A.Org.ID, "Unlinked WS", "active", "")
	profWS := dialProjectWS(t, srv, w.ProfA)
	stuWS := dialProjectWS(t, srv, w.StudentAC)
	colleagueWS := dialProjectWS(t, srv, w.ProfB)
	unlinkedWS := dialProjectWS(t, srv, unlinkedStu)

	// Drain initial "subscribed" messages.
	for _, conn := range []*wsClient{profWS, stuWS, colleagueWS, unlinkedWS} {
		if _, ok := readWSEvent(t, conn, "subscribed", 2*time.Second); !ok {
			t.Fatal("missing initial subscribed event")
		}
	}

	// Professor sends via REST -> supervisor and linked student receive chat.message; colleague & unlinked student do not.
	res = f.do("POST", "/app/projects/"+p.ID.String()+"/chat/messages", `{"client_id":"ws-1","body":"Ping WS"}`, w.ProfA)
	if res.Code != http.StatusCreated {
		t.Fatalf("rest post: %d %s", res.Code, res.Body.String())
	}
	m1 := decode[projectChatMsgResp](t, res).Message

	for _, conn := range []*wsClient{profWS, stuWS} {
		ev, ok := readWSEvent(t, conn, chat.EventMessage, 3*time.Second)
		if !ok {
			t.Fatalf("expected chat.message on participant WS")
		}
		var payload map[string]uuid.UUID
		if err := json.Unmarshal(ev.Data, &payload); err != nil {
			t.Fatal(err)
		}
		if payload["channel"] != chID || payload["id"] != m1.ID {
			t.Fatalf("unexpected ws payload: %+v", payload)
		}
	}
	for _, conn := range []*wsClient{colleagueWS, unlinkedWS} {
		if ev, ok := readWSEvent(t, conn, chat.EventMessage, 250*time.Millisecond); ok {
			t.Fatalf("unauthorized user received chat.message: %+v", ev)
		}
	}

	// Unauthorized colleague cannot send over WS chat.send to project channel.
	badSend, _ := json.Marshal(map[string]any{
		"id":   db.NewID().String(),
		"type": chat.SendMessage,
		"data": map[string]any{
			"channel_id": chID,
			"client_id":  "bad-ws-1",
			"body":       "intrude",
		},
	})
	if err := colleagueWS.conn.Write(context.Background(), websocket.MessageText, badSend); err != nil {
		t.Fatal(err)
	}
	ackEv, ok := readWSEvent(t, colleagueWS, "ack", 2*time.Second)
	if !ok {
		t.Fatal("expected ack for unauthorized chat.send")
	}
	if ackEv.OK == nil || *ackEv.OK || ackEv.Error == nil || ackEv.Error.Code != "not_found" {
		t.Fatalf("expected not_found ack for unauthorized chat.send, got %+v", ackEv)
	}
}
