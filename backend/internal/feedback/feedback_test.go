package feedback_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/feedback"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

// memStore is a bucket in memory (as in the roster tests).
type memStore struct {
	mu   sync.Mutex
	objs map[string]memObj
}

type memObj struct {
	b  []byte
	ct string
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
	s.objs[key] = memObj{b: data, ct: ct}
	return nil
}
func (s *memStore) Stat(_ context.Context, key string) (files.Object, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.objs[key]
	if !ok {
		return files.Object{}, files.ErrNotFound
	}
	return files.Object{Size: int64(len(o.b)), ContentType: o.ct}, nil
}
func (s *memStore) Open(_ context.Context, key string) (io.ReadCloser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.objs[key]
	if !ok {
		return nil, files.ErrNotFound
	}
	return io.NopCloser(bytes.NewReader(o.b)), nil
}
func (s *memStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.objs, key)
	return nil
}

type fixture struct {
	h     http.Handler
	owner *pgxpool.Pool
	api   *pgxpool.Pool
	world *authztest.World
	store *memStore
}

func newFixture(t *testing.T, perHour int) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	store := &memStore{objs: map[string]memObj{}}
	fs := files.New(api, store, files.Limits{MaxBytes: 25 << 20, Types: config.DefaultUploadTypes})
	fs.Routes(reg)
	feedback.New(api, fs, feedback.Config{BaseURL: "https://kourassa.test", PerHour: perHour}).Routes(reg)
	return fixture{h: mux, owner: owner, api: api, world: authztest.NewWorld(t, svc, owner), store: store}
}

func (f fixture) do(method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, body, c)
}

func errCode(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

type list struct {
	Feedback   []feedback.Item `json:"feedback"`
	NextCursor string          `json:"next_cursor"`
}

func (f fixture) list(t *testing.T, query string) list {
	t.Helper()
	rec := f.do("GET", "/app/admin/feedback"+query, "", f.world.AdminC)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	var l list
	if err := json.Unmarshal(rec.Body.Bytes(), &l); err != nil {
		t.Fatal(err)
	}
	return l
}

// mails returns the queued feedback emails: recipient → data.
func (f fixture) mails(t *testing.T) map[string]map[string]string {
	t.Helper()
	rows, err := f.owner.Query(context.Background(), `SELECT payload FROM jobs WHERE kind = 'send_email' AND payload->>'template' = 'feedback'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]map[string]string{}
	for rows.Next() {
		var p struct {
			To   string            `json:"to"`
			Data map[string]string `json:"data"`
		}
		if err := rows.Scan(&p); err != nil {
			t.Fatal(err)
		}
		out[p.To] = p.Data
	}
	return out
}

// screenshot signs and "uploads" a screenshot as c, returning its id.
func (f fixture) screenshot(t *testing.T, c *http.Cookie, name string, size int) uuid.UUID {
	t.Helper()
	rec := f.do("POST", "/app/files", fmt.Sprintf(`{"purpose":"feedback_screenshot","name":%q,"size":%d}`, name, size), c)
	if rec.Code != http.StatusCreated {
		t.Fatalf("sign: %d %s", rec.Code, rec.Body)
	}
	var r struct {
		File   struct{ ID uuid.UUID }
		Upload files.Presigned
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &r)
	f.store.mu.Lock()
	f.store.objs[strings.TrimPrefix(r.Upload.URL, "mem://")] = memObj{b: make([]byte, size), ct: r.Upload.Headers["Content-Type"]}
	f.store.mu.Unlock()
	return r.File.ID
}

func TestSendAndEmail(t *testing.T) {
	f := newFixture(t, 0)
	w := f.world
	// The list carries the org's zone (M7-T09).
	if _, err := f.owner.Exec(context.Background(), `UPDATE orgs SET timezone = 'Pacific/Honolulu' WHERE id = $1`, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	shot := f.screenshot(t, w.ProfA, "ecran.png", 1234)
	rec := f.do("POST", "/app/feedback", fmt.Sprintf(`{"page":"/workspace/x/classes","app_sha":"abc1234","body":"  Le bouton <b>Démarrer</b> ne répond pas.  ","file_id":%q}`, shot), w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("send: %d %s", rec.Code, rec.Body)
	}
	m := f.mails(t)
	d, ok := m["admin@world.test"]
	if !ok || len(m) != 1 {
		t.Fatalf("emails: %v", m)
	}
	if d["page"] != "/workspace/x/classes" || d["app_sha"] != "abc1234" || d["body"] != "Le bouton <b>Démarrer</b> ne répond pas." ||
		d["screenshot"] != "yes" || d["org"] != w.A.Org.Name || d["url"] != "https://kourassa.test/admin/feedback" || d["author_email"] != w.A.Professor.Email {
		t.Errorf("email data: %v", d)
	}
	var refs int
	if err := f.owner.QueryRow(context.Background(), `SELECT ref_count FROM files WHERE id = $1`, shot).Scan(&refs); err != nil || refs != 1 {
		t.Errorf("screenshot ref_count %d %v", refs, err)
	}
	l := f.list(t, "")
	if len(l.Feedback) != 1 || l.Feedback[0].ScreenshotURL != "/app/files/"+shot.String() || l.Feedback[0].OrgName != w.A.Org.Name ||
		l.Feedback[0].AuthorName != w.A.Professor.DisplayName || l.Feedback[0].HandledAt != nil || l.Feedback[0].OrgTimezone != "Pacific/Honolulu" {
		t.Fatalf("list: %+v", l)
	}
	// The admin reads the screenshot; another professor does not.
	if rec := f.do("GET", "/app/files/"+shot.String(), "", w.AdminC); rec.Code != http.StatusFound {
		t.Errorf("admin screenshot: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", "/app/files/"+shot.String(), "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("other professor screenshot: %d", rec.Code)
	}
	// Same org: a student does not reach it either (the file's owner check).
	if rec := f.do("GET", "/app/files/"+shot.String(), "", w.StudentAC); rec.Code != http.StatusNotFound {
		t.Errorf("same-org student screenshot: %d", rec.Code)
	}

	// RLS: in org A's scope, a student or another account reads and changes
	// no feedback; the author reads their own.
	ctx := context.Background()
	for name, tc := range map[string]struct {
		account uuid.UUID
		role    string
		want    int
	}{
		"author":  {w.A.Professor.ID, db.RoleProfessor, 1},
		"student": {w.StudentA.ID, db.RoleStudent, 0},
		"other":   {uuid.New(), db.RoleProfessor, 0},
	} {
		err := db.InTx(ctx, f.api, db.Scope{OrgID: w.A.Org.ID, AccountID: tc.account, Role: tc.role}, func(tx pgx.Tx) error {
			var n int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM feedback").Scan(&n); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, "UPDATE feedback SET handled_at = now(), handled_by = $1", tc.account)
			if err != nil {
				return err
			}
			if n != tc.want || tag.RowsAffected() != 0 {
				t.Errorf("%s: reads %d (want %d), updated %d", name, n, tc.want, tag.RowsAffected())
			}
			return nil
		})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestSendRefusals(t *testing.T) {
	f := newFixture(t, 3)
	w := f.world
	ok := `{"page":"/p","app_sha":"dev","body":"x"}`
	for name, c := range map[string]*http.Cookie{"student": w.StudentAC, "admin": w.AdminC, "impersonation": w.ImpersonatingA} {
		if rec := f.do("POST", "/app/feedback", ok, c); rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	for body, code := range map[string]string{
		`{"page":"/p","app_sha":"dev","body":"   "}`:                                    "invalid_body",
		`{"page":"/p","app_sha":"dev","body":"` + strings.Repeat("é", 4001) + `"}`:      "invalid_body",
		`{"page":"","app_sha":"dev","body":"x"}`:                                        "invalid_page",
		`{"page":"/p","app_sha":"<script>","body":"x"}`:                                 "invalid_app_sha",
		`{"page":"/p","app_sha":"dev","body":"x","file_id":"` + uuid.NewString() + `"}`: "invalid_file_id",
	} {
		if rec := f.do("POST", "/app/feedback", body, w.ProfB); rec.Code != http.StatusBadRequest || errCode(rec) != code {
			t.Errorf("%.40s: %d %s", body, rec.Code, rec.Body)
		}
	}
	// Another professor's screenshot, and a screenshot never uploaded.
	other := f.screenshot(t, w.ProfA, "a.png", 10)
	if rec := f.do("POST", "/app/feedback", fmt.Sprintf(`{"page":"/p","app_sha":"dev","body":"x","file_id":%q}`, other), w.ProfB); errCode(rec) != "invalid_file_id" {
		t.Errorf("another's screenshot: %d %s", rec.Code, rec.Body)
	}
	rec := f.do("POST", "/app/files", `{"purpose":"feedback_screenshot","name":"b.png","size":10}`, w.ProfA)
	var r struct{ File struct{ ID uuid.UUID } }
	_ = json.Unmarshal(rec.Body.Bytes(), &r)
	if rec := f.do("POST", "/app/feedback", fmt.Sprintf(`{"page":"/p","app_sha":"dev","body":"x","file_id":%q}`, r.File.ID), w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "upload_missing" {
		t.Errorf("missing upload: %d %s", rec.Code, rec.Body)
	}
	// Screenshot limits: an image, at most 5 MiB.
	for _, b := range []string{`{"purpose":"feedback_screenshot","name":"a.pdf","size":10}`, `{"purpose":"feedback_screenshot","name":"a.png","size":5242881}`} {
		if rec := f.do("POST", "/app/files", b, w.ProfA); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", b, rec.Code, rec.Body)
		}
	}
	if rec := f.do("POST", "/app/files", `{"purpose":"feedback_screenshot","name":"a.png","size":10}`, w.StudentAC); rec.Code != http.StatusForbidden {
		t.Errorf("student signs a screenshot: %d", rec.Code)
	}

	// The rate limit: 3 per hour here, per professor (a fresh fixture).
	f2 := newFixture(t, 3)
	// Refused sends (a bad screenshot) do not count.
	for range 4 {
		if rec := f2.do("POST", "/app/feedback", `{"page":"/p","app_sha":"dev","body":"x","file_id":"`+uuid.NewString()+`"}`, f2.world.ProfA); errCode(rec) != "invalid_file_id" {
			t.Fatalf("bad screenshot: %d %s", rec.Code, rec.Body)
		}
	}
	for i := range 3 {
		if rec := f2.do("POST", "/app/feedback", ok, f2.world.ProfA); rec.Code != http.StatusCreated {
			t.Fatalf("send %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	if rec := f2.do("POST", "/app/feedback", ok, f2.world.ProfA); rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Errorf("fourth: %d", rec.Code)
	}
	if rec := f2.do("POST", "/app/feedback", ok, f2.world.ProfB); rec.Code != http.StatusCreated {
		t.Errorf("another professor: %d", rec.Code)
	}
}

func TestAdminListAndHandled(t *testing.T) {
	f := newFixture(t, 100)
	w := f.world
	ctx := context.Background()
	// 52 feedback across both orgs, a second apart.
	base := time.Now().Add(-time.Hour)
	for i := range 52 {
		org, acct := w.A.Org.ID, w.A.Professor.ID
		if i%2 == 1 {
			org, acct = w.B.Org.ID, w.B.Professor.ID
		}
		if _, err := f.owner.Exec(ctx, `INSERT INTO feedback (id, org_id, account_id, page, app_sha, body, created_at) VALUES ($1, $2, $3, '/p', 'dev', $4, $5)`,
			uuid.New(), org, acct, fmt.Sprint("n", i), base.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	first := f.list(t, "")
	if len(first.Feedback) != 50 || first.Feedback[0].Body != "n51" || first.NextCursor == "" {
		t.Fatalf("first page: %d %q", len(first.Feedback), first.NextCursor)
	}
	second := f.list(t, "?cursor="+first.NextCursor)
	if len(second.Feedback) != 2 || second.Feedback[1].Body != "n0" || second.NextCursor != "" {
		t.Fatalf("second page: %+v", second)
	}

	id := first.Feedback[0].ID
	path := "/app/admin/feedback/" + id.String() + "/handled"
	for range 2 {
		if rec := f.do("PUT", path, `{"handled":true}`, w.AdminC); rec.Code != http.StatusNoContent {
			t.Fatalf("handled: %d %s", rec.Code, rec.Body)
		}
	}
	var audits int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'feedback.handled' AND target_id = $1 AND org_id IS NOT NULL`, id).Scan(&audits); err != nil || audits != 1 {
		t.Errorf("%d handled audits %v", audits, err)
	}
	if l := f.list(t, ""); len(l.Feedback) != 50 || l.Feedback[0].ID == id {
		t.Errorf("open list still has the handled one")
	}
	if l := f.list(t, "?status=all"); l.Feedback[0].ID != id || l.Feedback[0].HandledAt == nil {
		t.Errorf("all: %+v", l.Feedback[0])
	}
	if rec := f.do("PUT", path, `{"handled":false}`, w.AdminC); rec.Code != http.StatusNoContent {
		t.Fatal(rec.Body)
	}
	if l := f.list(t, ""); l.Feedback[0].ID != id {
		t.Errorf("reopened not listed")
	}
	for name, tc := range map[string]struct {
		method, path, body string
		c                  *http.Cookie
		code               int
	}{
		"professor list":   {"GET", "/app/admin/feedback", "", w.ProfA, 403},
		"professor toggle": {"PUT", path, `{"handled":true}`, w.ProfA, 403},
		"student list":     {"GET", "/app/admin/feedback", "", w.StudentAC, 403},
		"unknown":          {"PUT", "/app/admin/feedback/" + uuid.NewString() + "/handled", `{"handled":true}`, w.AdminC, 404},
		"no state":         {"PUT", path, `{}`, w.AdminC, 400},
		"bad status":       {"GET", "/app/admin/feedback?status=x", "", w.AdminC, 400},
		"bad cursor":       {"GET", "/app/admin/feedback?cursor=@@", "", w.AdminC, 400},
	} {
		if rec := f.do(tc.method, tc.path, tc.body, tc.c); rec.Code != tc.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
}
