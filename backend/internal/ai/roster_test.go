package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/ai/aifake"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/files"
)

// photoStore is a files.Store in memory: put stands for the browser's upload.
type photoStore struct {
	mu   sync.Mutex
	objs map[string]photoObj
}

type photoObj struct {
	b  []byte
	ct string
}

func (s *photoStore) PresignPut(key string, _ int64, ct string, ttl time.Duration) files.Presigned {
	return files.Presigned{Method: "PUT", URL: "mem://" + key, Headers: map[string]string{"Content-Type": ct}, ExpiresAt: time.Now().Add(ttl)}
}
func (s *photoStore) PresignGet(key string, _ time.Duration, _ string) string { return "mem://" + key }
func (s *photoStore) PresignMedia(key string, _ time.Time, _ time.Duration, _ string) string {
	return "mem://" + key
}
func (s *photoStore) Put(_ context.Context, key string, data []byte, ct string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objs[key] = photoObj{b: data, ct: ct}
	return nil
}
func (s *photoStore) Stat(_ context.Context, key string) (files.Object, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.objs[key]
	if !ok {
		return files.Object{}, files.ErrNotFound
	}
	return files.Object{Size: int64(len(o.b)), ContentType: o.ct}, nil
}
func (s *photoStore) Open(_ context.Context, key string) (io.ReadCloser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.objs[key]
	if !ok {
		return nil, files.ErrNotFound
	}
	return io.NopCloser(bytes.NewReader(o.b)), nil
}
func (s *photoStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.objs, key)
	return nil
}

// withPhotos gives f's service a files service on a memory store, with the
// file routes registered.
func withPhotos(f fixture) *photoStore {
	store := &photoStore{objs: map[string]photoObj{}}
	fs := files.New(f.svc.pool, store, files.Limits{MaxBytes: 25 << 20, Types: config.DefaultUploadTypes})
	fs.Routes(f.reg)
	f.svc.WithFiles(fs)
	return store
}

// uploadPhoto records a file of purpose as c and, unless data is nil, puts
// data in the store (the browser's upload). It returns the file's id.
func uploadPhoto(t *testing.T, f fixture, store *photoStore, c *http.Cookie, purpose, name string, data []byte) uuid.UUID {
	t.Helper()
	size := len(data)
	if size == 0 {
		size = 10
	}
	rec := f.do("POST", "/app/files", `{"purpose":"`+purpose+`","name":"`+name+`","size":`+strconv.Itoa(size)+`}`, c)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create file: %d %s", rec.Code, rec.Body)
	}
	var b struct {
		File struct {
			ID   uuid.UUID
			Mime string
		}
		Upload struct{ URL string }
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}
	if data != nil {
		if err := store.Put(ctx, strings.TrimPrefix(b.Upload.URL, "mem://"), data, b.File.Mime); err != nil {
			t.Fatal(err)
		}
	}
	return b.File.ID
}

// jpeg is the start of a JPEG file (enough for content sniffing).
var jpeg = append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}, bytes.Repeat([]byte{0x42}, 64)...)

func startPhoto(t *testing.T, f fixture, c *http.Cookie, class uuid.UUID, body string) uuid.UUID {
	t.Helper()
	rec := f.do("POST", "/app/classes/"+class.String()+"/ai/roster-photo", body, c)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("roster photo: %d %s", rec.Code, rec.Body)
	}
	var started struct {
		ID     uuid.UUID
		Status string
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil || started.Status != "queued" {
		t.Fatalf("started: %s", rec.Body)
	}
	return started.ID
}

func TestRosterPhoto(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	store := withPhotos(f)
	fake := aifake.New()
	fake.SetDefault(aifake.Reply{Content: `{"students":[` +
		`{"institutional_id":" D1300\u0007 ","last_name":"EL AMRANI","first_name":"Salma\nBis","name_ar":"سلمى","email":"Salma@Example.ORG","group":"G1"},` +
		`{"institutional_id":"","last_name":"","first_name":"","name_ar":"","email":"x@example.org","group":""},` +
		`{"institutional_id":"","last_name":"TAZI","first_name":"Imane","name_ar":"","email":"","group":""}]}`, TokensIn: 1500, TokensOut: 90})
	saveKey(t, f, w.ProfA, "openai", fakeProvider(t, f, fake))
	class := seedClass(t, f.owner, w.A, "Algo 1")
	photo := uploadPhoto(t, f, store, w.ProfA, files.PurposeRosterPhoto, "liste.jpg", jpeg)

	id := startPhoto(t, f, w.ProfA, class.ID, `{"provider":"openai","file_id":"`+photo.String()+`"}`)
	runJobs(t, f)

	// The photo went as an image part, before the instructions' text.
	last, ok := fake.Last()
	if !ok {
		t.Fatal("no provider call")
	}
	var sent struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
		ResponseFormat struct {
			JSONSchema struct{ Name string } `json:"json_schema"`
		} `json:"response_format"`
	}
	if err := json.Unmarshal(last.Body, &sent); err != nil || len(sent.Messages) != 2 {
		t.Fatalf("body: %v %s", err, last.Body)
	}
	if !strings.Contains(string(sent.Messages[0].Content), "copy its rows") || sent.ResponseFormat.JSONSchema.Name != "roster_photo" {
		t.Fatalf("system: %s", sent.Messages[0].Content)
	}
	var parts []struct {
		Type     string
		Text     string
		ImageURL struct{ URL string } `json:"image_url"`
	}
	if err := json.Unmarshal(sent.Messages[1].Content, &parts); err != nil || len(parts) != 2 ||
		!strings.HasPrefix(parts[0].ImageURL.URL, "data:image/jpeg;base64,") || parts[1].Text != rosterPhotoUser {
		t.Fatalf("user parts: %v %s", err, sent.Messages[1].Content)
	}

	// The rows, cleaned (a row with no name and no ID dropped), on the GET.
	v := getReq(t, f, w.ProfA, id)
	want := []RosterPhotoRow{
		{InstitutionalID: "D1300", LastName: "EL AMRANI", FirstName: "Salma Bis", NameAr: "سلمى", Email: "salma@example.org", Group: "G1"},
		{LastName: "TAZI", FirstName: "Imane"},
	}
	if v.Status != "done" || v.Kind != KindRoster || v.TokensIn != 1500 || len(v.Students) != len(want) {
		t.Fatalf("request: %+v", v)
	}
	for i := range want {
		if v.Students[i] != want[i] {
			t.Fatalf("row %d: %+v, want %+v", i, v.Students[i], want[i])
		}
	}
	// Nothing reaches the roster; the request row holds no name.
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM roster_entries WHERE class_id = $1`, class.ID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("roster entries: %d %v", n, err)
	}
	var row string
	if err := f.owner.QueryRow(ctx, `SELECT row_to_json(r)::text FROM ai_requests r WHERE id = $1`, id).Scan(&row); err != nil || strings.Contains(row, "TAZI") {
		t.Fatalf("ai_requests: %s %v", row, err)
	}
	// Another professor never reads it.
	if rec := f.do("GET", "/app/ai/requests/"+id.String(), "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Fatalf("B reads A's request: %d", rec.Code)
	}
	// Kept an hour: then the GET leaves the rows out, and the purge drops them.
	if _, err := f.owner.Exec(ctx, `UPDATE ai_roster_photos SET expires_at = now() - interval '1 minute' WHERE request_id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if v := getReq(t, f, w.ProfA, id); v.Status != "done" || v.Students != nil {
		t.Fatalf("expired: %+v", v)
	}
	if err := f.svc.PurgeDrafts(ctx); err != nil {
		t.Fatal(err)
	}
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM ai_roster_photos`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("purged: %d %v", n, err)
	}
}

func TestRosterPhotoRefusals(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	store := withPhotos(f)
	fake := aifake.New()
	saveKey(t, f, w.ProfA, "openai", fakeProvider(t, f, fake))
	class := seedClass(t, f.owner, w.A, "Algo 1")
	classB := seedClass(t, f.owner, w.B, "Algo B")
	photo := uploadPhoto(t, f, store, w.ProfA, files.PurposeRosterPhoto, "liste.jpg", jpeg)
	csv := uploadPhoto(t, f, store, w.ProfA, files.PurposeRoster, "liste.csv", []byte("Nom\nA\n"))
	path := "/app/classes/" + class.ID.String() + "/ai/roster-photo"
	body := func(prov string, file uuid.UUID) string {
		return `{"provider":"` + prov + `","file_id":"` + file.String() + `"}`
	}

	// A file that is not a photo for this, another professor's class, no key.
	for _, c := range []struct {
		name, path, body string
		cookie           *http.Cookie
		status           int
		code             string
	}{
		{"bad provider", path, body("mistral", photo), w.ProfA, 400, "invalid_provider"},
		{"roster file", path, body("openai", csv), w.ProfA, 400, "invalid_file_id"},
		{"unknown file", path, body("openai", uuid.New()), w.ProfA, 400, "invalid_file_id"},
		{"another's class", "/app/classes/" + classB.ID.String() + "/ai/roster-photo", body("openai", photo), w.ProfA, 404, "not_found"},
		{"another's photo", "/app/classes/" + classB.ID.String() + "/ai/roster-photo", body("openai", photo), w.ProfB, 400, "invalid_file_id"},
		{"no key", path, body("gemini", photo), w.ProfA, 409, CodeNoKey},
		{"a student", path, body("openai", photo), w.StudentAC, 403, "forbidden"},
	} {
		rec := f.do("POST", c.path, c.body, c.cookie)
		if rec.Code != c.status || errCode(rec) != c.code {
			t.Errorf("%s: %d %s, want %d %s", c.name, rec.Code, rec.Body, c.status, c.code)
		}
	}
	// A photo of another purpose's types is refused at the upload.
	if rec := f.do("POST", "/app/files", `{"purpose":"roster_photo","name":"liste.pdf","size":10}`, w.ProfA); rec.Code != 400 {
		t.Fatalf("pdf photo: %d %s", rec.Code, rec.Body)
	}

	// Bytes that are not an image, or no upload at all: failed, with no call.
	notImage := uploadPhoto(t, f, store, w.ProfA, files.PurposeRosterPhoto, "liste.png", []byte("hello, not an image"))
	missing := uploadPhoto(t, f, store, w.ProfA, files.PurposeRosterPhoto, "absente.jpg", nil)
	ids := []uuid.UUID{startPhoto(t, f, w.ProfA, class.ID, body("openai", notImage)), startPhoto(t, f, w.ProfA, class.ID, body("openai", missing))}
	runJobs(t, f)
	for _, id := range ids {
		v := getReq(t, f, w.ProfA, id)
		if v.Status != "failed" || v.ErrorCode == nil || *v.ErrorCode != CodePhotoUnreadable || v.Students != nil {
			t.Errorf("request %s: %+v", id, v)
		}
	}
	if _, ok := fake.Last(); ok {
		t.Fatal("the provider was called")
	}
}

func TestRosterPhotoNoFiles(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	class := seedClass(t, f.owner, f.w.A, "Algo 1")
	rec := f.do("POST", "/app/classes/"+class.ID.String()+"/ai/roster-photo", `{"provider":"openai","file_id":"`+uuid.NewString()+`"}`, f.w.ProfA)
	if rec.Code != http.StatusServiceUnavailable || errCode(rec) != "files_not_configured" {
		t.Fatalf("no files: %d %s", rec.Code, rec.Body)
	}
}

func TestReadRosterPhotoBounds(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"students":[`)
	for i := range MaxRosterPhotoRows + 5 {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"institutional_id":"` + strconv.Itoa(i) + `","last_name":"` + strings.Repeat("é", maxPhotoName+3) + `","first_name":"","name_ar":"","email":"","group":"​G"}`)
	}
	b.WriteString("]}")
	rows, err := readRosterPhoto(json.RawMessage(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != MaxRosterPhotoRows || len([]rune(rows[0].LastName)) != maxPhotoName || rows[0].Group != "G" {
		t.Fatalf("rows: %d %q %q", len(rows), rows[0].LastName[:8], rows[0].Group)
	}
	if rows, err := readRosterPhoto(json.RawMessage(`{"students":[]}`)); err != nil || rows == nil || len(rows) != 0 {
		t.Fatalf("empty: %v %v", rows, err)
	}
}
