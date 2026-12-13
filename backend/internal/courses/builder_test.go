package courses_test

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/safefetch"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// The course-building routes of MCP-T09.

type builtOutline struct {
	Sections []courses.OutlineNode `json:"sections"`
	Counts   courses.OutlineCounts `json:"counts"`
}

func (f fixture) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestOutline: a whole outline in one transaction, in order, after the
// existing sections; every fault is found before a write (nothing is
// created); a failure while writing rolls everything back; the dry check
// writes nothing; chapters of a section with parent_id; an edit
// collaborator may, a read one may not.
func TestOutline(t *testing.T) {
	f := newFixture(t)
	w := f.world
	course := decode[one](t, f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course.ID.String()
	base := "/app/courses/" + course
	f.do("POST", base+"/sections", `{"title":"Déjà là"}`, w.ProfA)
	sections := func() int {
		return f.count(t, `SELECT count(*) FROM course_sections WHERE course_id = $1`, course)
	}
	itemsN := func() int { return f.count(t, `SELECT count(*) FROM course_items WHERE course_id = $1`, course) }
	body := `{"sections":[
		{"title":"Introduction","items":[{"kind":"page","title":"Bienvenue","body_md":"# Bonjour"},{"kind":"link","title":"Site","url":"https://example.com"}],
		 "chapters":[{"title":"Histoire","items":[{"kind":"page","title":"Origines","body_md":"Texte"}]},{"title":"Notation"}]},
		{"title":"Tris","items":[{"kind":"page","title":"Tri fusion","body_md":"Diviser"}]}]}`

	// The check: counts, nothing written.
	rec := f.do("POST", base+"/outline/check", body, w.ProfA)
	if rec.Code != http.StatusOK || decode[builtOutline](t, rec).Counts != (courses.OutlineCounts{Sections: 2, Chapters: 2, Items: 4}) || sections() != 1 {
		t.Fatalf("check: %d %s", rec.Code, rec.Body)
	}
	// Faults, found before anything is written.
	for name, tc := range map[string]struct{ body, code string }{
		"deep kind":       {`{"sections":[{"title":"A"},{"title":"B","chapters":[{"title":"C","items":[{"kind":"page","title":"ok"},{"kind":"file","title":"x"}]}]}]}`, "invalid_outline"},
		"chapter chapter": {`{"sections":[{"title":"A","chapters":[{"title":"B","chapters":[{"title":"C"}]}]}]}`, "invalid_outline"},
		"empty title":     {`{"sections":[{"title":"A","items":[{"kind":"page","title":" "}]}]}`, "invalid_outline"},
		"bad url":         {`{"sections":[{"title":"A","items":[{"kind":"link","title":"x","url":"javascript:alert(1)"}]}]}`, "invalid_outline"},
		"none":            {`{"sections":[]}`, "invalid_outline"},
	} {
		rec := f.do("POST", base+"/outline", tc.body, w.ProfA)
		if rec.Code != http.StatusBadRequest || errCode(rec) != tc.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := f.do("POST", base+"/outline", `{"sections":[{"title":"A","chapters":[{"title":"B","items":[{"kind":"page","title":"ok"},{"kind":"file","title":"x"}]}]}]}`, w.ProfA); !strings.Contains(rec.Body.String(), "sections[0].chapters[0].items[1]") {
		t.Errorf("the fault's path: %s", rec.Body)
	}
	// A failure at the fifth row: everything rolled back.
	clear := courses.SetOutlineHook(func(row int) error {
		if row == 4 {
			return errors.New("boom")
		}
		return nil
	})
	rec = f.do("POST", base+"/outline", body, w.ProfA)
	clear()
	if rec.Code != http.StatusInternalServerError || sections() != 1 || itemsN() != 0 {
		t.Fatalf("rollback: %d, %d sections, %d items", rec.Code, sections(), itemsN())
	}
	// Applied: after the existing section, in order, with every id.
	rec = f.do("POST", base+"/outline", body, w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body)
	}
	got := decode[builtOutline](t, rec)
	if got.Counts.Items != 4 || got.Sections[0].ID == nil || (*got.Sections[0].Chapters)[0].Items[0].ID == nil || sections() != 5 || itemsN() != 4 {
		t.Fatalf("applied: %+v", got)
	}
	out := decode[outlineResp](t, f.do("GET", base+"/sections", "", w.ProfA)).Sections
	if len(out) != 3 || out[0].Title != "Déjà là" || out[1].Title != "Introduction" || out[1].Items != 2 || out[2].Position != 2 ||
		len(*out[1].Chapters) != 2 || (*out[1].Chapters)[1].Title != "Notation" {
		t.Errorf("outline: %+v", out)
	}
	if got := f.audits(t, "course.outline_applied"); len(got) != 1 || strings.Contains(got[0], "Bienvenue") {
		t.Errorf("audit: %v", got)
	}
	// Nothing is released: no release row.
	if n := f.count(t, `SELECT count(*) FROM class_section_release r JOIN course_sections s ON s.id = r.section_id WHERE s.course_id = $1`, course); n != 0 {
		t.Errorf("%d releases", n)
	}
	// Chapters of an existing section; a chapter as parent is refused.
	intro := out[1]
	rec = f.do("POST", base+"/outline", fmt.Sprintf(`{"parent_id":%q,"sections":[{"title":"Annexe","items":[{"kind":"page","title":"A"}]}]}`, intro.ID), w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("chapters: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", base+"/outline", fmt.Sprintf(`{"parent_id":%q,"sections":[{"title":"X","chapters":[{"title":"Y"}]}]}`, intro.ID), w.ProfA); rec.Code != http.StatusBadRequest {
		t.Errorf("a chapter's chapters: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", base+"/outline", fmt.Sprintf(`{"parent_id":%q,"sections":[{"title":"X"}]}`, (*intro.Chapters)[0].ID), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_parent" {
		t.Errorf("under a chapter: %d %s", rec.Code, rec.Body)
	}
	// Too many sections.
	many := strings.Repeat(`{"title":"S"},`, 98)
	if rec := f.do("POST", base+"/outline", `{"sections":[`+strings.TrimSuffix(many, ",")+`]}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "too_many" {
		t.Errorf("too many: %d %s", rec.Code, rec.Body)
	}
	// Rights: a stranger, a read collaborator, an edit collaborator.
	if rec := f.do("POST", base+"/outline", `{"sections":[{"title":"X"}]}`, w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("a stranger: %d", rec.Code)
	}
	share := func(role string) {
		if rec := f.do("PUT", base+"/collaborators/"+w.B.Professor.ID.String(), fmt.Sprintf(`{"role":%q}`, role), w.ProfA); rec.Code/100 != 2 {
			t.Fatalf("share %s: %d %s", role, rec.Code, rec.Body)
		}
	}
	share("read")
	if rec := f.do("POST", base+"/outline", `{"sections":[{"title":"X"}]}`, w.ProfB); rec.Code != http.StatusForbidden {
		t.Errorf("read collaborator: %d %s", rec.Code, rec.Body)
	}
	share("edit")
	if rec := f.do("POST", base+"/outline", `{"sections":[{"title":"Par B"}]}`, w.ProfB); rec.Code != http.StatusCreated {
		t.Errorf("edit collaborator: %d %s", rec.Code, rec.Body)
	}
}

// TestPositionsAndMove: a section, chapter or item created at a position;
// an item moved to another section (the gap closed, its place taken) or
// within its own; another course's section is refused.
func TestPositionsAndMove(t *testing.T) {
	f := newFixture(t)
	w := f.world
	course := decode[one](t, f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course.ID.String()
	base := "/app/courses/" + course
	sec := func(body string) courses.Section {
		rec := f.do("POST", base+"/sections", body, w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("section %s: %d %s", body, rec.Code, rec.Body)
		}
		return decode[struct{ Section courses.Section }](t, rec).Section
	}
	a, b, c := sec(`{"title":"A"}`), sec(`{"title":"B"}`), sec(`{"title":"C"}`)
	d := sec(`{"title":"D","position":1}`)
	z := sec(`{"title":"Z","position":99}`)
	if d.Position != 1 || z.Position != 4 {
		t.Errorf("positions: %d %d", d.Position, z.Position)
	}
	if rec := f.do("POST", base+"/sections", `{"title":"X","position":-1}`, w.ProfA); rec.Code != http.StatusBadRequest {
		t.Errorf("negative: %d", rec.Code)
	}
	var order []string
	for _, s := range decode[outlineResp](t, f.do("GET", base+"/sections", "", w.ProfA)).Sections {
		order = append(order, s.Title)
	}
	if strings.Join(order, "") != "ADBCZ" {
		t.Errorf("order: %v", order)
	}
	_ = b
	ch := sec(fmt.Sprintf(`{"title":"C2","parent_id":%q}`, c.ID))
	ch0 := sec(fmt.Sprintf(`{"title":"C1","parent_id":%q,"position":0}`, c.ID))
	if ch0.Position != 0 {
		t.Errorf("chapter position: %+v %+v", ch0, ch)
	}
	item := func(s courses.Section, body string) courses.Item {
		rec := f.do("POST", base+"/sections/"+s.ID.String()+"/items", body, w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("item: %d %s", rec.Code, rec.Body)
		}
		return decode[itemResp](t, rec).Item
	}
	a1, a2 := item(a, `{"kind":"page","title":"a1"}`), item(a, `{"kind":"page","title":"a2"}`)
	a0 := item(a, `{"kind":"page","title":"a0","position":0}`)
	if a0.Position != 0 {
		t.Errorf("item position: %+v", a0)
	}
	d1 := item(d, `{"kind":"page","title":"d1"}`)
	titles := func(s courses.Section) string {
		var out []string
		for _, it := range decode[struct{ Items []courses.Item }](t, f.do("GET", base+"/sections/"+s.ID.String()+"/items", "", w.ProfA)).Items {
			out = append(out, fmt.Sprintf("%s@%d", it.Title, it.Position))
		}
		return strings.Join(out, " ")
	}
	if got := titles(a); got != "a0@0 a1@1 a2@2" {
		t.Errorf("a: %s", got)
	}
	move := func(it courses.Item, body string) *httptest.ResponseRecorder {
		return f.do("POST", base+"/items/"+it.ID.String()+"/move", body, w.ProfA)
	}
	if rec := move(a1, fmt.Sprintf(`{"section_id":%q,"position":0}`, d.ID)); rec.Code != http.StatusOK || decode[itemResp](t, rec).Item.SectionID != d.ID {
		t.Fatalf("move: %d %s", rec.Code, rec.Body)
	}
	if got, got2 := titles(a), titles(d); got != "a0@0 a2@1" || got2 != "a1@0 d1@1" {
		t.Errorf("after move: %s / %s", got, got2)
	}
	if rec := move(a2, fmt.Sprintf(`{"section_id":%q,"position":0}`, a.ID)); rec.Code != http.StatusOK || titles(a) != "a2@0 a0@1" {
		t.Errorf("within: %d %s", rec.Code, titles(a))
	}
	if rec := move(d1, fmt.Sprintf(`{"section_id":%q}`, ch.ID)); rec.Code != http.StatusOK || titles(ch) != "d1@0" {
		t.Errorf("to a chapter: %d %s", rec.Code, rec.Body)
	}
	other := decode[one](t, f.do("POST", "/app/courses", `{"title":"Autre","language":"fr"}`, w.ProfA)).Course.ID.String()
	os := decode[struct{ Section courses.Section }](t, f.do("POST", "/app/courses/"+other+"/sections", `{"title":"X"}`, w.ProfA)).Section
	if rec := move(a0, fmt.Sprintf(`{"section_id":%q}`, os.ID)); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_section" {
		t.Errorf("another course's section: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", base+"/items/"+a0.ID.String()+"/move", fmt.Sprintf(`{"section_id":%q}`, a.ID), w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("a stranger: %d", rec.Code)
	}
	if got := f.audits(t, "course.item_moved"); len(got) != 3 {
		t.Errorf("audit: %v", got)
	}
}

// memStore is a files.Store in memory.
type memStore struct {
	mu   sync.Mutex
	objs map[string][]byte
}

func (s *memStore) PresignPut(key string, _ int64, ct string, ttl time.Duration) files.Presigned {
	return files.Presigned{Method: "PUT", URL: "mem://" + key, Headers: map[string]string{"Content-Type": ct}, ExpiresAt: time.Now().Add(ttl)}
}
func (s *memStore) PresignGet(key string, _ time.Duration, _ string) string { return "mem://" + key }
func (s *memStore) PresignMedia(key string, _ time.Time, _ time.Duration, _ string) string {
	return "mem://" + key
}
func (s *memStore) Put(_ context.Context, key string, data []byte, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objs[key] = data
	return nil
}
func (s *memStore) Stat(_ context.Context, key string) (files.Object, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.objs[key]
	if !ok {
		return files.Object{}, files.ErrNotFound
	}
	return files.Object{Size: int64(len(o))}, nil
}
func (s *memStore) Open(_ context.Context, key string) (io.ReadCloser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.objs[key]
	if !ok {
		return nil, files.ErrNotFound
	}
	return io.NopCloser(strings.NewReader(string(o))), nil
}
func (s *memStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.objs, key)
	return nil
}

// TestInlineAndFetchedFiles: a course file sent in the request (base64 or
// text) or fetched from a public https address is stored, recorded
// uploaded and linked to the course, then used by a file item; the
// limits, the guard and the owner-only rule hold.
func TestInlineAndFetchedFiles(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	as := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, as)
	store := &memStore{objs: map[string][]byte{}}
	fs := files.New(api, store, files.Limits{MaxBytes: 1 << 20, Types: config.DefaultUploadTypes})
	fs.Routes(reg)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cours.pdf":
			_, _ = w.Write([]byte("%PDF-1.7 fetched"))
		case "/huge.pdf":
			_, _ = w.Write([]byte(strings.Repeat("a", 2<<20)))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	tr := &http.Transport{TLSClientConfig: srv.Client().Transport.(*http.Transport).TLSClientConfig.Clone()}
	if tr.TLSClientConfig == nil {
		tr.TLSClientConfig = &tls.Config{}
	}
	loop := func(a netip.Addr) bool { return a.IsLoopback() }
	courses.New(api).WithFiles(fs).WithFetcher(safefetch.NewForTest(loop, tr)).Routes(reg)
	f := fixture{h: mux, owner: owner, api: api, world: authztest.NewWorld(t, as, owner)}
	w := f.world
	course := decode[one](t, f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course.ID.String()
	base := "/app/courses/" + course
	sec := decode[struct{ Section courses.Section }](t, f.do("POST", base+"/sections", `{"title":"Docs"}`, w.ProfA)).Section
	type fileResp struct{ File files.View }
	add := func(path, body string) (int, files.View, string) {
		rec := f.do("POST", base+path, body, w.ProfA)
		if rec.Code != http.StatusCreated {
			return rec.Code, files.View{}, errCode(rec)
		}
		return rec.Code, decode[fileResp](t, rec).File, ""
	}
	_, pdf, _ := add("/files/inline", fmt.Sprintf(`{"name":"plan.pdf","content_base64":%q}`, base64.StdEncoding.EncodeToString([]byte("%PDF-1.7 inline"))))
	_, txt, _ := add("/files/inline", `{"name":"notes.txt","content_text":"Bonjour"}`)
	_, got, _ := add("/files/fetch", fmt.Sprintf(`{"url":%q}`, srv.URL+"/cours.pdf"))
	for _, v := range []files.View{pdf, txt, got} {
		if v.ID.String() == "00000000-0000-0000-0000-000000000000" {
			t.Fatalf("not stored: %+v %+v %+v", pdf, txt, got)
		}
	}
	if got.Name != "cours.pdf" || string(store.objs[files.ProfessorObjectKey(w.A.Professor.ID, got.ID)]) != "%PDF-1.7 fetched" {
		t.Errorf("fetched: %+v", got)
	}
	if n := f.count(t, `SELECT count(*) FROM course_files WHERE course_id = $1`, course); n != 3 {
		t.Errorf("%d linked", n)
	}
	if n := f.count(t, `SELECT count(*) FROM files WHERE owner_id = $1 AND uploaded_at IS NOT NULL`, w.A.Professor.ID); n != 3 {
		t.Errorf("%d uploaded", n)
	}
	rec := f.do("POST", base+"/sections/"+sec.ID.String()+"/items", fmt.Sprintf(`{"kind":"file","title":"Plan","file_id":%q}`, pdf.ID), w.ProfA)
	if rec.Code != http.StatusCreated || decode[itemResp](t, rec).Item.File == nil {
		t.Errorf("file item: %d %s", rec.Code, rec.Body)
	}
	if got := f.audits(t, "course.file_added"); len(got) != 3 || !strings.Contains(got[2], `"via": "url"`) {
		t.Errorf("audit: %v", got)
	}
	for name, tc := range map[string]struct {
		path, body string
		code       int
		api        string
	}{
		"both":         {"/files/inline", `{"name":"a.txt","content_text":"x","content_base64":"eA=="}`, 400, "invalid_content"},
		"none":         {"/files/inline", `{"name":"a.txt"}`, 400, "invalid_content"},
		"bad base64":   {"/files/inline", `{"name":"a.txt","content_base64":"***"}`, 400, "invalid_content"},
		"empty":        {"/files/inline", `{"name":"a.txt","content_text":""}`, 400, "invalid_size"},
		"type":         {"/files/inline", `{"name":"a.exe","content_text":"x"}`, 400, "type_not_allowed"},
		"env limit":    {"/files/inline", fmt.Sprintf(`{"name":"a.txt","content_text":%q}`, strings.Repeat("a", 1<<20+1)), 400, "file_too_large"},
		"http":         {"/files/fetch", `{"url":"http://example.com/a.pdf"}`, 400, "invalid_url"},
		"private":      {"/files/fetch", `{"url":"https://10.0.0.1/a.pdf"}`, 400, "blocked_url"},
		"metadata":     {"/files/fetch", `{"url":"https://169.254.169.254/latest"}`, 400, "blocked_url"},
		"missing":      {"/files/fetch", fmt.Sprintf(`{"url":%q}`, srv.URL+"/nope.pdf"), 400, "fetch_failed"},
		"huge":         {"/files/fetch", fmt.Sprintf(`{"url":%q}`, srv.URL+"/huge.pdf"), 400, "file_too_large"},
		"fetched type": {"/files/fetch", fmt.Sprintf(`{"url":%q,"name":"x.exe"}`, srv.URL+"/cours.pdf"), 400, "type_not_allowed"},
	} {
		if code, _, e := add(tc.path, tc.body); code != tc.code || e != tc.api {
			t.Errorf("%s: %d %s", name, code, e)
		}
	}
	if n := len(store.objs); n != 3 {
		t.Errorf("%d objects kept (a refused file left one)", n)
	}
	// The owner's only: a collaborator, even an edit one, and a stranger.
	if rec := f.do("PUT", base+"/collaborators/"+w.B.Professor.ID.String(), `{"role":"edit"}`, w.ProfA); rec.Code/100 != 2 {
		t.Fatalf("share: %d", rec.Code)
	}
	for _, p := range []string{"/files/inline", "/files/fetch"} {
		body := `{"name":"a.txt","content_text":"x"}`
		if p == "/files/fetch" {
			body = fmt.Sprintf(`{"url":%q}`, srv.URL+"/cours.pdf")
		}
		if rec := f.do("POST", base+p, body, w.ProfB); rec.Code != http.StatusForbidden {
			t.Errorf("%s by a collaborator: %d %s", p, rec.Code, rec.Body)
		}
	}
	if n := len(store.objs); n != 3 {
		t.Errorf("%d objects after the refusals", n)
	}
}
