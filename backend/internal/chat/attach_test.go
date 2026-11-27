package chat_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/chat"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// memStore is a bucket in memory (as in the profiles and feedback tests).
type memStore struct {
	mu   sync.Mutex
	objs map[string]files.Object
}

func (s *memStore) PresignPut(key string, _ int64, ct string, ttl time.Duration) files.Presigned {
	return files.Presigned{Method: "PUT", URL: "mem://" + key, Headers: map[string]string{"Content-Type": ct}, ExpiresAt: time.Now().Add(ttl)}
}
func (s *memStore) PresignGet(key string, _ time.Duration, _ string) string { return "mem://" + key }
func (s *memStore) PresignMedia(key string, _ time.Time, _ time.Duration, _ string) string {
	return "mem://" + key
}
func (s *memStore) Put(_ context.Context, key string, data []byte, ct string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objs[key] = files.Object{Size: int64(len(data)), ContentType: ct}
	return nil
}
func (s *memStore) Stat(_ context.Context, key string) (files.Object, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.objs[key]
	if !ok {
		return files.Object{}, files.ErrNotFound
	}
	return o, nil
}
func (s *memStore) Open(context.Context, string) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(nil)), nil
}
func (s *memStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.objs, key)
	return nil
}

// withFiles serves the file routes next to the chat's and lets messages
// carry files, over an in-memory bucket.
func (f fixture) withFiles(t *testing.T) *memStore {
	t.Helper()
	store := &memStore{objs: map[string]files.Object{}}
	fs := files.New(f.api, store, files.Limits{MaxBytes: 25 << 20, Types: config.DefaultUploadTypes})
	fs.Routes(f.reg)
	f.svc.WithFiles(fs)
	return store
}

type signed struct {
	File   files.View      `json:"file"`
	Upload files.Presigned `json:"upload"`
}

func (f fixture) sign(channel uuid.UUID, name string, size int, c *http.Cookie) *httptest.ResponseRecorder {
	b, _ := json.Marshal(map[string]any{"purpose": files.PurposeChatAttachment, "channel_id": channel, "name": name, "size": size})
	return f.do("POST", "/app/files", string(b), c)
}

// attach signs a chat attachment as c for channel and puts its object in
// the bucket (what the browser does): its file id.
func (f fixture) attach(t *testing.T, store *memStore, channel uuid.UUID, name string, c *http.Cookie) uuid.UUID {
	t.Helper()
	rec := f.sign(channel, name, 1234, c)
	if rec.Code != http.StatusCreated {
		t.Fatalf("sign %s: %d %s", name, rec.Code, rec.Body)
	}
	var s signed
	if err := json.Unmarshal(rec.Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	var key string
	if err := f.owner.QueryRow(context.Background(), `SELECT object_key FROM files WHERE id = $1`, s.File.ID).Scan(&key); err != nil {
		t.Fatal(err)
	}
	store.mu.Lock()
	store.objs[key] = files.Object{Size: s.File.Size, ContentType: s.File.Mime}
	store.mu.Unlock()
	return s.File.ID
}

func (f fixture) postFile(ch uuid.UUID, clientID, body string, file uuid.UUID, c *http.Cookie) *httptest.ResponseRecorder {
	b, _ := json.Marshal(map[string]any{"client_id": clientID, "body": body, "file_id": file})
	return f.do("POST", msgsPath(ch), string(b), c)
}

func (f fixture) download(file uuid.UUID, c *http.Cookie) int {
	return f.do("GET", "/app/files/"+file.String(), "", c).Code
}

func (f fixture) refCount(t *testing.T, file uuid.UUID) int {
	t.Helper()
	return f.count(t, `SELECT ref_count FROM files WHERE id = $1`, file)
}

// unreferenced says whether the unreferenced-file sweep would take file
// (its grace passed).
func (f fixture) unreferenced(t *testing.T, file uuid.UUID) bool {
	t.Helper()
	return f.count(t, `SELECT count(*) FROM app_unreferenced_org_files(now() + interval '1 day', 1000) WHERE id = $1`, file) == 1
}

// TestChatUploadLimits: the class's chat list (and the settings' answer)
// tells the composer an attachment's limits (M8-T03b): the org's types and
// min(org limit, 10 MiB), the values the upload enforces; null without the
// files service.
func TestChatUploadLimits(t *testing.T) {
	f := newFixture(t)
	w := f.w
	c := f.cohort(t)
	base := "/app/classes/" + c.class.String()
	if ch := chatOf(t, f.do("GET", base+"/chat", "", c.amalC)); ch.Upload != nil {
		t.Errorf("without files: %+v", ch.Upload)
	}
	f.withFiles(t)
	for _, who := range []*http.Cookie{c.amalC, w.ProfA} {
		ch := chatOf(t, f.do("GET", base+"/chat", "", who))
		if ch.Upload == nil || ch.Upload.MaxBytes != files.ChatAttachmentMaxBytes || !slices.Equal(ch.Upload.Types, config.DefaultUploadTypes) {
			t.Errorf("org default: %+v", ch.Upload)
		}
	}
	// Narrower types and a lower limit: told as they are, and enforced alike.
	f.exec(t, `UPDATE orgs SET upload_max_bytes = 1000, upload_types = '{pdf,png}' WHERE id = $1`, w.A.Org.ID)
	defer f.exec(t, `UPDATE orgs SET upload_max_bytes = NULL, upload_types = NULL WHERE id = $1`, w.A.Org.ID)
	ch := chatOf(t, f.do("GET", base+"/chat", "", c.amalC))
	if ch.Upload == nil || ch.Upload.MaxBytes != 1000 || !slices.Equal(ch.Upload.Types, []string{"pdf", "png"}) {
		t.Errorf("org override: %+v", ch.Upload)
	}
	want(t, "at the told limit", f.sign(c.channel, "a.png", 1000, c.amalC), http.StatusCreated, "")
	want(t, "over the told limit", f.sign(c.channel, "a.png", 1001, c.amalC), http.StatusBadRequest, "file_too_large")
	want(t, "a type not told", f.sign(c.channel, "a.jpg", 10, c.amalC), http.StatusBadRequest, "type_not_allowed")
	// The settings' answer carries it too (the web keeps that answer as the list).
	rec := f.do("PUT", base+"/chat-settings", `{"dm_enabled":true}`, w.ProfA)
	if s := chatOf(t, rec); s.Upload == nil || s.Upload.MaxBytes != 1000 {
		t.Errorf("settings: %d %+v", rec.Code, s.Upload)
	}
	// An org limit above 10 MiB is capped.
	f.exec(t, `UPDATE orgs SET upload_max_bytes = 50 << 20 WHERE id = $1`, w.A.Org.ID)
	if ch := chatOf(t, f.do("GET", base+"/chat", "", c.amalC)); ch.Upload == nil || ch.Upload.MaxBytes != files.ChatAttachmentMaxBytes {
		t.Errorf("capped: %+v", ch.Upload)
	}
}

// TestChatAttachmentUpload: POST /app/files with purpose chat_attachment
// for a channel the caller may send in; the size (min(org, 10 MiB)) and
// the org's types; everyone else refused.
func TestChatAttachmentUpload(t *testing.T) {
	f := newFixture(t)
	w := f.w
	f.withFiles(t)
	c := f.cohort(t)
	f.dmSwitch(t, c.class, true)
	dm := f.dmOf(t, c.class, nil, c.amalC, http.StatusCreated)

	rec := f.sign(c.channel, `C:\photos\Tableau.PNG`, 2048, c.amalC)
	if rec.Code != http.StatusCreated {
		t.Fatalf("sign: %d %s", rec.Code, rec.Body)
	}
	var s signed
	_ = json.Unmarshal(rec.Body.Bytes(), &s)
	if s.File.Purpose != files.PurposeChatAttachment || s.File.Name != "Tableau.PNG" || s.File.Mime != "image/png" || s.File.Size != 2048 || s.Upload.Method != "PUT" {
		t.Errorf("signed: %+v", s)
	}
	if n := f.count(t, `SELECT count(*) FROM files WHERE id = $1 AND owner_kind = 'org' AND org_id = $2 AND owner_id = $3 AND uploaded_at IS NULL AND ref_count = 0`,
		s.File.ID, w.A.Org.ID, c.amal); n != 1 {
		t.Errorf("the file row: %d", n)
	}
	want(t, "the owner, class channel", f.sign(c.channel, "cours.pdf", 10, w.ProfA), http.StatusCreated, "")
	want(t, "the student, her DM", f.sign(dm.ID, "a.pdf", 10, c.amalC), http.StatusCreated, "")
	want(t, "the owner, her DM", f.sign(dm.ID, "a.pdf", 10, w.ProfA), http.StatusCreated, "")

	// Size and type.
	want(t, "10 MiB", f.sign(c.channel, "big.pdf", 10<<20, c.amalC), http.StatusCreated, "")
	want(t, "over 10 MiB", f.sign(c.channel, "big.pdf", 10<<20+1, c.amalC), http.StatusBadRequest, "file_too_large")
	want(t, "a refused type", f.sign(c.channel, "virus.exe", 10, c.amalC), http.StatusBadRequest, "type_not_allowed")
	want(t, "no extension", f.sign(c.channel, "README", 10, c.amalC), http.StatusBadRequest, "type_not_allowed")
	f.exec(t, `UPDATE orgs SET upload_max_bytes = 1000, upload_types = '{pdf}' WHERE id = $1`, w.A.Org.ID)
	want(t, "over the org's limit", f.sign(c.channel, "a.pdf", 1001, c.amalC), http.StatusBadRequest, "file_too_large")
	want(t, "the org's types", f.sign(c.channel, "a.png", 10, c.amalC), http.StatusBadRequest, "type_not_allowed")
	want(t, "within the org's", f.sign(c.channel, "a.pdf", 1000, c.amalC), http.StatusCreated, "")
	f.exec(t, `UPDATE orgs SET upload_max_bytes = NULL, upload_types = NULL WHERE id = $1`, w.A.Org.ID)

	// The request.
	want(t, "no channel", f.do("POST", "/app/files", `{"purpose":"chat_attachment","name":"a.pdf","size":10}`, c.amalC), http.StatusBadRequest, "invalid_channel_id")
	want(t, "another org_id", f.do("POST", "/app/files", fmt.Sprintf(`{"purpose":"chat_attachment","org_id":%q,"channel_id":%q,"name":"a.pdf","size":10}`, w.B.Org.ID, c.channel), c.amalC),
		http.StatusBadRequest, "invalid_org_id")
	want(t, "an unknown channel", f.sign(uuid.New(), "a.pdf", 10, c.amalC), http.StatusNotFound, "not_found")

	// Who may not.
	for name, ck := range map[string]*http.Cookie{
		"a classmate, her DM": c.badrC, "a pending member": c.pendC, "a rejected member": c.rejC, "a removed member": c.remC,
		"another class's student": c.strangerC, "a colleague": f.colleague(t), "another org's professor": w.ProfB, "an org student outside the class": w.StudentAC,
	} {
		ch := c.channel
		if name == "a classmate, her DM" {
			ch = dm.ID
		}
		want(t, name, f.sign(ch, "a.pdf", 10, ck), http.StatusNotFound, "not_found")
	}
	want(t, "the admin", f.sign(c.channel, "a.pdf", 10, w.AdminC), http.StatusForbidden, authz.CodeForbidden)
	w.EnsureImpersonation(t)
	want(t, "impersonation", f.sign(c.channel, "a.pdf", 10, w.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)

	// The send's rules: off (both sides), read-only.
	f.turn(t, c.class, false)
	want(t, "off, student", f.sign(c.channel, "a.pdf", 10, c.amalC), http.StatusForbidden, "chat_disabled")
	want(t, "off, owner", f.sign(c.channel, "a.pdf", 10, w.ProfA), http.StatusForbidden, "chat_disabled")
	want(t, "off, the DM still on", f.sign(dm.ID, "a.pdf", 10, c.amalC), http.StatusCreated, "")
	f.turn(t, c.class, true)
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, c.class)
	want(t, "archived", f.sign(c.channel, "a.pdf", 10, c.amalC), http.StatusConflict, "class_read_only")
}

// TestChatAttachmentSend: file_id on a send (REST and socket): the
// sender's own uploaded chat_attachment, once; an empty body with a file;
// the resend; the message reads carry the file.
func TestChatAttachmentSend(t *testing.T) {
	f := newFixture(t)
	w := f.w
	store := f.withFiles(t)
	c := f.cohort(t)

	photo := f.attach(t, store, c.channel, "photo.jpg", c.amalC)
	rec := f.postFile(c.channel, "f-1", "  \r\n ", photo, c.amalC)
	if rec.Code != http.StatusCreated {
		t.Fatalf("send: %d %s", rec.Code, rec.Body)
	}
	m := msgOf(t, rec)
	if m.Body != "" || m.File == nil || *m.File != (chat.File{ID: photo, Name: "photo.jpg", Mime: "image/jpeg", Size: 1234}) {
		t.Errorf("sent: %+v %+v", m, m.File)
	}
	if n := f.refCount(t, photo); n != 1 {
		t.Errorf("ref_count: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM files WHERE id = $1 AND uploaded_at IS NOT NULL`, photo); n != 1 {
		t.Errorf("not marked uploaded")
	}
	// A resend: the stored message, the reference counted once.
	rec = f.postFile(c.channel, "f-1", "", photo, c.amalC)
	want(t, "resend", rec, http.StatusOK, "")
	if again := msgOf(t, rec); again.ID != m.ID || again.File == nil || again.File.ID != photo {
		t.Errorf("resend: %+v", again)
	}
	want(t, "resend without the file", f.post(c.channel, "f-1", "x", c.amalC), http.StatusOK, "")
	if n := f.refCount(t, photo); n != 1 {
		t.Errorf("ref_count after the resends: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE file_id = $1`, photo); n != 1 {
		t.Errorf("messages with the file: %d", n)
	}

	// Text and a file.
	pdf := f.attach(t, store, c.channel, "TD 1.pdf", w.ProfA)
	if m := msgOf(t, f.postFile(c.channel, "p-1", "Le TD", pdf, w.ProfA)); m.Body != "Le TD" || m.File == nil || m.File.Mime != "application/pdf" {
		t.Errorf("owner's: %+v", m)
	}

	// Refused (400 invalid_file): another message's, another's, another
	// purpose, unknown; nothing stored, nothing counted.
	badrs := f.attach(t, store, c.channel, "b.pdf", c.badrC)
	var justif uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size, uploaded_at)
		VALUES (gen_random_uuid(), 'org', $1, $2, 'justification', 'orgs/x/' || gen_random_uuid(), 'c.pdf', 'application/pdf', 10, now()) RETURNING id`, w.A.Org.ID, c.amal).Scan(&justif); err != nil {
		t.Fatal(err)
	}
	i := 0
	for name, file := range map[string]uuid.UUID{"already attached": photo, "a classmate's": badrs, "a justification": justif, "unknown": uuid.New(), "the owner's": pdf} {
		i++
		want(t, name, f.postFile(c.channel, fmt.Sprintf("x-%d", i), "x", file, c.amalC), http.StatusBadRequest, "invalid_file")
	}
	if n := f.refCount(t, photo); n != 1 {
		t.Errorf("ref_count after the refusals: %d", n)
	}
	if n := f.refCount(t, badrs); n != 0 {
		t.Errorf("a refused file counted: %d", n)
	}
	// Signed but never uploaded: 409 upload_missing.
	var s signed
	_ = json.Unmarshal(f.sign(c.channel, "lost.pdf", 10, c.amalC).Body.Bytes(), &s)
	want(t, "not uploaded", f.postFile(c.channel, "lost", "", s.File.ID, c.amalC), http.StatusConflict, "upload_missing")
	// No text and no file.
	want(t, "empty", f.post(c.channel, "empty", " ", c.amalC), http.StatusBadRequest, "invalid_body")
	// Another org's file: invisible (invalid_file).
	var other uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size, uploaded_at)
		VALUES (gen_random_uuid(), 'org', $1, $2, 'chat_attachment', 'orgs/y/' || gen_random_uuid(), 'o.pdf', 'application/pdf', 10, now()) RETURNING id`, w.B.Org.ID, c.amal).Scan(&other); err != nil {
		t.Fatal(err)
	}
	want(t, "another org's", f.postFile(c.channel, "other-org", "x", other, c.amalC), http.StatusBadRequest, "invalid_file")

	// The reads carry the file; a message without one has null.
	p := pageOf(t, f.do("GET", msgsPath(c.channel), "", c.badrC))
	byID := map[uuid.UUID]chat.Message{}
	for _, x := range p.Messages {
		byID[x.ID] = x
	}
	if x := byID[m.ID]; x.File == nil || x.File.ID != photo || x.File.Name != "photo.jpg" {
		t.Errorf("list: %+v", x)
	}
	plain := msgOf(t, f.post(c.channel, "plain", "Sans fichier", c.badrC))
	if plain.File != nil {
		t.Errorf("a message without a file: %+v", plain.File)
	}
	var raw struct {
		Messages []map[string]json.RawMessage
	}
	_ = json.Unmarshal(f.do("GET", msgsPath(c.channel)+"?limit=1", "", c.badrC).Body.Bytes(), &raw)
	if len(raw.Messages) != 1 || string(raw.Messages[0]["file"]) != "null" {
		t.Errorf("file not null: %+v", raw)
	}

	// The socket: the same path.
	dial, _ := f.sockets(t)
	amal := dial(c.amalC)
	sock := f.attach(t, store, c.channel, "socket.png", c.amalC)
	id := uuid.NewString()
	b, _ := json.Marshal(map[string]any{"id": id, "type": chat.SendMessage, "data": map[string]any{"channel_id": c.channel, "client_id": "s-1", "body": "", "file_id": sock}})
	if err := amal.ws.Write(context.Background(), websocket.MessageText, b); err != nil {
		t.Fatal(err)
	}
	for {
		x, ok := amal.read(5 * time.Second)
		if !ok {
			t.Fatal("no ack")
		}
		if x.Type == "ack" && x.ID == id {
			if sm := ackMessage(t, x); sm.File == nil || sm.File.ID != sock {
				t.Errorf("socket: %+v", sm)
			}
			break
		}
	}
	if n := f.refCount(t, sock); n != 1 {
		t.Errorf("socket ref_count: %d", n)
	}
	b, _ = json.Marshal(map[string]any{"id": uuid.NewString(), "type": chat.SendMessage, "data": map[string]any{"channel_id": c.channel, "client_id": "s-2", "body": "x", "file_id": photo}})
	_ = amal.ws.Write(context.Background(), websocket.MessageText, b)
	for {
		x, ok := amal.read(5 * time.Second)
		if !ok {
			t.Fatal("no ack")
		}
		if x.Type == "ack" {
			if ackCode(x) != "invalid_file" {
				t.Errorf("socket, an attached file: %s", x.raw)
			}
			break
		}
	}

	// Impersonation: refused like any send.
	w.EnsureImpersonation(t)
	want(t, "impersonation", f.postFile(c.channel, "imp", "", photo, w.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)
}

// TestChatAttachmentRead: GET /app/files/{id} of a chat attachment, only
// through a live message in a channel the caller may read.
func TestChatAttachmentRead(t *testing.T) {
	f := newFixture(t)
	w := f.w
	store := f.withFiles(t)
	c := f.cohort(t)
	f.dmSwitch(t, c.class, true)
	dm := f.dmOf(t, c.class, nil, c.amalC, http.StatusCreated)

	// Not sent yet: nobody reads it, the uploader neither.
	photo := f.attach(t, store, c.channel, "photo.jpg", c.amalC)
	for name, ck := range map[string]*http.Cookie{"the uploader": c.amalC, "the owner": w.ProfA, "a classmate": c.badrC} {
		if code := f.download(photo, ck); code != http.StatusNotFound {
			t.Errorf("unsent, %s: %d", name, code)
		}
	}
	msg := msgOf(t, f.postFile(c.channel, "f-1", "", photo, c.amalC))
	w.EnsureImpersonation(t)
	for name, tc := range map[string]struct {
		c    *http.Cookie
		code int
	}{
		"the sender":                       {c.amalC, http.StatusFound},
		"a classmate":                      {c.badrC, http.StatusFound},
		"the owner":                        {w.ProfA, http.StatusFound},
		"an impersonation of the owner":    {w.ImpersonatingA, http.StatusFound},
		"a pending member":                 {c.pendC, http.StatusNotFound},
		"a rejected member":                {c.rejC, http.StatusNotFound},
		"a removed member":                 {c.remC, http.StatusNotFound},
		"another class's student":          {c.strangerC, http.StatusNotFound},
		"an org student outside the class": {w.StudentAC, http.StatusNotFound},
		"a colleague":                      {f.colleague(t), http.StatusNotFound},
		"another org's professor":          {w.ProfB, http.StatusNotFound},
		"the platform admin":               {w.AdminC, http.StatusNotFound},
	} {
		if code := f.download(photo, tc.c); code != tc.code {
			t.Errorf("class channel, %s: %d, want %d", name, code, tc.code)
		}
	}

	// A DM's file: its student and the owner; never a classmate.
	secret := f.attach(t, store, dm.ID, "certificat.pdf", c.amalC)
	msgOf(t, f.postFile(dm.ID, "dm-1", "", secret, c.amalC))
	reply := f.attach(t, store, dm.ID, "corrige.pdf", w.ProfA)
	msgOf(t, f.postFile(dm.ID, "dm-2", "Voici", reply, w.ProfA))
	for _, file := range []uuid.UUID{secret, reply} {
		for name, tc := range map[string]struct {
			c    *http.Cookie
			code int
		}{
			"the student":             {c.amalC, http.StatusFound},
			"the owner":               {w.ProfA, http.StatusFound},
			"a classmate":             {c.badrC, http.StatusNotFound},
			"another class's student": {c.strangerC, http.StatusNotFound},
			"a colleague":             {f.colleague(t), http.StatusNotFound},
			"another org's professor": {w.ProfB, http.StatusNotFound},
		} {
			if code := f.download(file, tc.c); code != tc.code {
				t.Errorf("DM %s, %s: %d, want %d", file, name, code, tc.code)
			}
		}
	}

	// The switch off: students lose the files, the owner keeps them.
	f.turn(t, c.class, false)
	if code := f.download(photo, c.badrC); code != http.StatusNotFound {
		t.Errorf("off, a student: %d", code)
	}
	if code := f.download(photo, w.ProfA); code != http.StatusFound {
		t.Errorf("off, the owner: %d", code)
	}
	f.turn(t, c.class, true)
	f.dmSwitch(t, c.class, false)
	if code := f.download(secret, c.amalC); code != http.StatusNotFound {
		t.Errorf("DM off, the student: %d", code)
	}
	if code := f.download(secret, w.ProfA); code != http.StatusFound {
		t.Errorf("DM off, the owner: %d", code)
	}
	f.dmSwitch(t, c.class, true)

	// A member removed after: 404 on both channels' files, her own too.
	amalM := memberOf(t, f, c.class, c.amal)
	f.exec(t, `UPDATE class_members SET status = 'removed' WHERE id = $1`, amalM)
	for _, file := range []uuid.UUID{photo, secret, reply} {
		if code := f.download(file, c.amalC); code != http.StatusNotFound {
			t.Errorf("removed, %s: %d", file, code)
		}
	}
	// The DM hides from the owner too while she is not active.
	if code := f.download(secret, w.ProfA); code != http.StatusNotFound {
		t.Errorf("removed member's DM, the owner: %d", code)
	}
	f.exec(t, `UPDATE class_members SET status = 'active' WHERE id = $1`, amalM)

	// Deleted: nobody reads it, its reference goes, the sweep may take it.
	if f.unreferenced(t, photo) {
		t.Errorf("an attached file listed as unreferenced")
	}
	want(t, "delete", f.do("DELETE", "/app/chat/messages/"+msg.ID.String(), "", c.amalC), http.StatusNoContent, "")
	for name, ck := range map[string]*http.Cookie{"the sender": c.amalC, "a classmate": c.badrC, "the owner": w.ProfA} {
		if code := f.download(photo, ck); code != http.StatusNotFound {
			t.Errorf("deleted, %s: %d", name, code)
		}
	}
	if n := f.refCount(t, photo); n != 0 {
		t.Errorf("ref_count after the delete: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE id = $1 AND file_id IS NULL AND deleted_at IS NOT NULL`, msg.ID); n != 1 {
		t.Errorf("the tombstone keeps its file")
	}
	if !f.unreferenced(t, photo) {
		t.Errorf("a released file not listed as unreferenced")
	}
	p := pageOf(t, f.do("GET", msgsPath(c.channel), "", c.badrC))
	for _, x := range p.Messages {
		if x.ID == msg.ID && (x.File != nil || x.Deleted == nil) {
			t.Errorf("the tombstone reads: %+v", x)
		}
	}
	// Its resend returns the tombstone, and counts nothing.
	if again := msgOf(t, f.postFile(c.channel, "f-1", "", photo, c.amalC)); again.ID != msg.ID || again.File != nil || again.Deleted == nil {
		t.Errorf("resend of a deleted message: %+v", again)
	}
	// Released, it is never sent again (a file is sent once).
	want(t, "a released file sent again", f.postFile(c.channel, "f-2", "", photo, c.amalC), http.StatusBadRequest, "invalid_file")
	if n := f.refCount(t, photo); n != 0 {
		t.Errorf("ref_count after the resend: %d", n)
	}
	// The sweep's re-check under the lock takes a released file, keeps an
	// attached one.
	var key *string
	if err := f.owner.QueryRow(context.Background(), `SELECT app_delete_unreferenced_file($1, $2, now() + interval '1 day')`, reply, w.A.Org.ID).Scan(&key); err != nil || key != nil {
		t.Errorf("an attached file taken by the sweep: %v %v", key, err)
	}
	if err := f.owner.QueryRow(context.Background(), `SELECT app_delete_unreferenced_file($1, $2, now() + interval '1 day')`, photo, w.A.Org.ID).Scan(&key); err != nil || key == nil {
		t.Errorf("a released file kept by the sweep: %v %v", key, err)
	}
}

// TestChatAttachmentPurges: a deleted student's messages release their
// files (hers go with her account), her DM's messages release the
// owner's; a class purge releases its messages' files.
func TestChatAttachmentPurges(t *testing.T) {
	f := newFixture(t)
	w := f.w
	store := f.withFiles(t)
	c := f.cohort(t)
	f.dmSwitch(t, c.class, true)
	dm := f.dmOf(t, c.class, nil, c.amalC, http.StatusCreated)
	hers := f.attach(t, store, c.channel, "a.png", c.amalC)
	msgOf(t, f.postFile(c.channel, "h-1", "", hers, c.amalC))
	inDM := f.attach(t, store, dm.ID, "b.pdf", c.amalC)
	msgOf(t, f.postFile(dm.ID, "h-2", "", inDM, c.amalC))
	owners := f.attach(t, store, dm.ID, "c.pdf", w.ProfA)
	msgOf(t, f.postFile(dm.ID, "o-1", "", owners, w.ProfA))
	kept := f.attach(t, store, c.channel, "d.pdf", c.badrC)
	msgOf(t, f.postFile(c.channel, "k-1", "", kept, c.badrC))

	f.exec(t, `UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now() - interval '8 days' WHERE id = $1`, c.amal)
	var tomb *uuid.UUID
	if err := f.owner.QueryRow(t.Context(), `SELECT app_purge_student($1)`, c.amal).Scan(&tomb); err != nil || tomb == nil {
		t.Fatalf("purge: %v %v", tomb, err)
	}
	if n := f.count(t, `SELECT count(*) FROM files WHERE id = ANY ($1)`, []uuid.UUID{hers, inDM}); n != 0 {
		t.Errorf("her files kept: %d", n)
	}
	if n := f.refCount(t, owners); n != 0 || !f.unreferenced(t, owners) {
		t.Errorf("the owner's file in her DM: ref_count %d", n)
	}
	if n := f.refCount(t, kept); n != 1 || f.unreferenced(t, kept) {
		t.Errorf("a classmate's file: ref_count %d", n)
	}
	if code := f.download(kept, c.badrC); code != http.StatusFound {
		t.Errorf("a classmate's file after her deletion: %d", code)
	}

	// The class purge: its messages go, their files are released.
	f.exec(t, `UPDATE classes SET archived_at = now() - interval '31 days', purge_at = now() - interval '1 minute', purge_notice_at = now() - interval '30 days 1 minute' WHERE id = $1`, c.class)
	if n := f.count(t, `SELECT count(*) FROM app_purge_class($1, $2) WHERE purged`, c.class, w.A.Org.ID); n != 1 {
		t.Fatalf("class purge: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE class_id = $1`, c.class); n != 0 {
		t.Errorf("messages kept: %d", n)
	}
	if n := f.refCount(t, kept); n != 0 || !f.unreferenced(t, kept) {
		t.Errorf("after the class purge: ref_count %d", n)
	}
}

// TestChatAttachmentConcurrent: one file sent at once into two channels
// (the class channel and the DM: two channel locks) and twice into one:
// one message holds it, the reference counted once.
func TestChatAttachmentConcurrent(t *testing.T) {
	f := newFixture(t)
	store := f.withFiles(t)
	c := f.cohort(t)
	f.dmSwitch(t, c.class, true)
	dm := f.dmOf(t, c.class, nil, c.amalC, http.StatusCreated)
	for round := range 5 {
		file := f.attach(t, store, c.channel, "a.png", c.amalC)
		chans := []uuid.UUID{c.channel, dm.ID, c.channel, dm.ID}
		codes := make([]int, len(chans))
		var wg sync.WaitGroup
		for i, ch := range chans {
			wg.Add(1)
			go func() {
				defer wg.Done()
				codes[i] = f.postFile(ch, fmt.Sprintf("r%d-%d", round, i), "", file, c.amalC).Code
			}()
		}
		wg.Wait()
		created, refused := 0, 0
		for _, code := range codes {
			switch code {
			case http.StatusCreated:
				created++
			case http.StatusBadRequest:
				refused++
			}
		}
		if created != 1 || refused != 3 {
			t.Errorf("round %d: %v", round, codes)
		}
		if n := f.refCount(t, file); n != 1 {
			t.Errorf("round %d: ref_count %d", round, n)
		}
	}
}

// TestChatAttachmentRefusedInTx: a file that changed between the checks
// before the transaction and the insert. Swept (its row gone, its object
// still in the bucket): the foreign key refuses it; not the sender's (or
// sent already): TakeChatFile finds no row. Both invalid_file, nothing
// stored or counted, and the limit's slot given back (more refusals than
// the limit allows, then a send still passes).
func TestChatAttachmentRefusedInTx(t *testing.T) {
	f := newFixture(t)
	store := f.withFiles(t)
	c := f.cohort(t)
	ctx := context.Background()
	a := auth.Actor{AccountID: c.amal, Kind: db.RoleStudent, ActiveOrgID: f.w.A.Org.ID}
	code := func(err error) string {
		var he *httpx.Error
		if errors.As(err, &he) {
			return he.Code
		}
		return fmt.Sprint(err)
	}

	// Swept between the sign and the send: over REST the check before the
	// transaction refuses it; in the transaction, the foreign key.
	swept := f.attach(t, store, c.channel, "a.png", c.amalC)
	f.exec(t, `DELETE FROM files WHERE id = $1`, swept)
	want(t, "swept, REST", f.postFile(c.channel, "sw-0", "", swept, c.amalC), http.StatusBadRequest, "invalid_file")
	// A classmate's file reaching the transaction: TakeChatFile, no row.
	badrs := f.attach(t, store, c.channel, "b.png", c.badrC)
	for i := range chat.DefaultSendRate + 5 {
		if _, wait, err := f.svc.StoreFile(ctx, f.api, a, c.channel, fmt.Sprintf("sw-%d", i+1), swept); code(err) != "invalid_file" || wait != 0 {
			t.Fatalf("swept, in the transaction %d: %v %v", i, wait, err)
		}
		if _, wait, err := f.svc.StoreFile(ctx, f.api, a, c.channel, fmt.Sprintf("tk-%d", i), badrs); code(err) != "invalid_file" || wait != 0 {
			t.Fatalf("not hers, in the transaction %d: %v %v", i, wait, err)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM chat_messages WHERE sender_id = $1`, c.amal); n != 0 {
		t.Errorf("stored: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM files WHERE id = $1 AND ref_count = 0 AND uploaded_at IS NULL`, badrs); n != 1 {
		t.Errorf("the classmate's file was taken")
	}
	// Badr still sends it himself.
	want(t, "the classmate sends his", f.postFile(c.channel, "b-1", "", badrs, c.badrC), http.StatusCreated, "")
	// The slots were given back.
	ok := f.attach(t, store, c.channel, "c.png", c.amalC)
	want(t, "a send after the refusals", f.postFile(c.channel, "ok-1", "", ok, c.amalC), http.StatusCreated, "")
}

// TestChatAttachmentDMOffAndArchived: signing for a DM while the DM switch
// is off is 403 chat_disabled for both sides; an archived class's files
// still read for its members.
func TestChatAttachmentDMOffAndArchived(t *testing.T) {
	f := newFixture(t)
	w := f.w
	store := f.withFiles(t)
	c := f.cohort(t)
	f.dmSwitch(t, c.class, true)
	dm := f.dmOf(t, c.class, nil, c.amalC, http.StatusCreated)
	inDM := f.attach(t, store, dm.ID, "dm.pdf", c.amalC)
	msgOf(t, f.postFile(dm.ID, "dm-1", "", inDM, c.amalC))
	photo := f.attach(t, store, c.channel, "photo.jpg", c.amalC)
	msgOf(t, f.postFile(c.channel, "c-1", "", photo, c.amalC))

	f.dmSwitch(t, c.class, false)
	want(t, "DM off, the student", f.sign(dm.ID, "a.pdf", 10, c.amalC), http.StatusForbidden, "chat_disabled")
	want(t, "DM off, the owner", f.sign(dm.ID, "a.pdf", 10, w.ProfA), http.StatusForbidden, "chat_disabled")
	want(t, "DM off, the class channel", f.sign(c.channel, "a.pdf", 10, c.amalC), http.StatusCreated, "")
	f.dmSwitch(t, c.class, true)

	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, c.class)
	for name, tc := range map[string]struct {
		file uuid.UUID
		c    *http.Cookie
	}{
		"class channel, the sender": {photo, c.amalC}, "class channel, a classmate": {photo, c.badrC}, "class channel, the owner": {photo, w.ProfA},
		"DM, the student": {inDM, c.amalC}, "DM, the owner": {inDM, w.ProfA},
	} {
		if code := f.download(tc.file, tc.c); code != http.StatusFound {
			t.Errorf("archived, %s: %d", name, code)
		}
	}
	if code := f.download(inDM, c.badrC); code != http.StatusNotFound {
		t.Errorf("archived, a classmate on the DM: %d", code)
	}
	want(t, "archived, sign", f.sign(c.channel, "a.pdf", 10, c.amalC), http.StatusConflict, "class_read_only")
}
