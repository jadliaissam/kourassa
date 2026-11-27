package roster_test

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
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/academic"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/roster"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

// memStore is a files.Store in memory: put stands for the browser's upload.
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
	world *authztest.World
	store *memStore
	class uuid.UUID
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	store := &memStore{objs: map[string]memObj{}}
	fs := files.New(api, store, files.Limits{MaxBytes: 25 << 20, Types: config.DefaultUploadTypes})
	fs.Routes(reg)
	classes.New(api).Routes(reg)
	courses.New(api).Routes(reg)
	academic.New(api).Routes(reg)
	roster.New(api, fs).Routes(reg)
	w := authztest.NewWorld(t, svc, owner)
	f := fixture{h: mux, owner: owner, world: w, store: store}
	f.class = f.newClass(t, w.A.Org.ID, w.ProfA)
	return f
}

func (f fixture) do(method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, body, c)
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %d %q: %v", rec.Code, rec.Body.String(), err)
	}
	return v
}

func errCode(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

func (f fixture) newClass(t *testing.T, org uuid.UUID, c *http.Cookie) uuid.UUID {
	t.Helper()
	q := dbq.New(f.owner)
	ctx := context.Background()
	start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
	y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: org, Label: "2025-" + uuid.NewString()[:4], StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
	if err != nil {
		t.Fatal(err)
	}
	sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: org, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
	if err != nil {
		t.Fatal(err)
	}
	rec := f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, c)
	course := decode[struct{ Course struct{ ID uuid.UUID } }](t, rec).Course.ID
	rec = f.do("POST", "/app/classes", fmt.Sprintf(`{"title":"L3","course_id":%q,"semester_id":%q}`, course, sem.ID), c)
	if rec.Code != http.StatusCreated {
		t.Fatalf("class: %d %s", rec.Code, rec.Body)
	}
	return decode[struct{ Class struct{ ID uuid.UUID } }](t, rec).Class.ID
}

// upload signs a roster upload as c and stores the bytes as the browser would.
func (f fixture) upload(t *testing.T, c *http.Cookie, name string, b []byte) uuid.UUID {
	t.Helper()
	rec := f.do("POST", "/app/files", fmt.Sprintf(`{"purpose":"roster","name":%q,"size":%d}`, name, len(b)), c)
	if rec.Code != http.StatusCreated {
		t.Fatalf("sign: %d %s", rec.Code, rec.Body)
	}
	out := decode[struct {
		File   files.View
		Upload files.Presigned
	}](t, rec)
	f.store.mu.Lock()
	f.store.objs[strings.TrimPrefix(out.Upload.URL, "mem://")] = memObj{b, out.Upload.Headers["Content-Type"]}
	f.store.mu.Unlock()
	return out.File.ID
}

type importView struct {
	Import roster.ImportView `json:"import"`
}

type previewView struct {
	Preview roster.Preview `json:"preview"`
}

func (f fixture) base(class uuid.UUID) string { return "/app/classes/" + class.String() }

func (f fixture) start(t *testing.T, c *http.Cookie, name string, b []byte) roster.ImportView {
	t.Helper()
	id := f.upload(t, c, name, b)
	rec := f.do("POST", f.base(f.class)+"/roster-imports", fmt.Sprintf(`{"file_id":%q}`, id), c)
	if rec.Code != http.StatusCreated {
		t.Fatalf("import: %d %s", rec.Code, rec.Body)
	}
	return decode[importView](t, rec).Import
}

func mappingJSON(m roster.Mapping) string {
	b, _ := json.Marshal(m)
	return string(b)
}

func roster400() []byte {
	rows := [][]string{{"N° Apogée", "Nom", "Prénom", "Email", "Groupe TD", "TP"}}
	for i := range 400 {
		rows = append(rows, []string{fmt.Sprintf("#%d", 20000000+i), fmt.Sprintf("Nom%03d", i), "Prénom", fmt.Sprintf("e%03d@uh2.ma", i), fmt.Sprintf("TD%d", i%4+1), fmt.Sprintf("TP%d", i%8+1)})
	}
	// Two malformed rows: no name; a bad email and a repeated ID.
	rows = append(rows, []string{"#30000000", "", "", "x@uh2.ma"}, []string{"#20000001", "Dup", "", "bad@"})
	return roster.XLSXForTest(rows)
}

func TestImportJourney(t *testing.T) {
	f := newFixture(t)
	w := f.world
	base := f.base(f.class)
	// An existing TD1 (another case) is reused, not duplicated.
	if rec := f.do("POST", base+"/groups", `{"kind":"td","name":"td1"}`, w.ProfA); rec.Code != http.StatusCreated {
		t.Fatalf("group: %d %s", rec.Code, rec.Body)
	}

	imp := f.start(t, w.ProfA, "liste L3.xlsx", roster400())
	if imp.RowCount != 402 || len(imp.Sample) != 5 || imp.Headers[0] != "N° Apogée" {
		t.Fatalf("%+v", imp)
	}
	m := imp.Mapping
	if m.InstitutionalID == nil || *m.InstitutionalID != 0 || fmt.Sprint(m.Name) != "[1 2]" || m.TD == nil || m.TP == nil {
		t.Fatalf("suggested %+v", m)
	}
	path := base + "/roster-imports/" + imp.ID.String()
	p := decode[previewView](t, f.do("POST", path+"/preview", `{"mapping":`+mappingJSON(m)+`}`, w.ProfA)).Preview
	if p.Counts["new"] != 400 || p.Counts["error"] != 2 || p.Counts["update"] != 0 {
		t.Errorf("counts %v", p.Counts)
	}
	if r := p.Rows[401]; r.Line != 403 || fmt.Sprint(r.Errors) != "[invalid_email duplicate_id]" {
		t.Errorf("last row %+v", r)
	}
	// TD2–TD4 and TP1–TP8 are new; TD1 exists as td1.
	if len(p.UnknownGroups) != 11 {
		t.Errorf("unknown groups %+v", p.UnknownGroups)
	}
	if rec := f.do("POST", path+"/preview", `{"mapping":{"name":[1]}}`, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_mapping" {
		t.Errorf("no key column: %d %s", rec.Code, rec.Body)
	}

	if rec := f.do("POST", path+"/commit", `{"mapping":`+mappingJSON(m)+`}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "unknown_groups" {
		t.Fatalf("without confirmation: %d %s", rec.Code, rec.Body)
	}
	rec := f.do("POST", path+"/commit", `{"mapping":`+mappingJSON(m)+`,"create_groups":true}`, w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("commit: %d %s", rec.Code, rec.Body)
	}
	if s := decode[struct{ Summary roster.Summary }](t, rec).Summary; s != (roster.Summary{Created: 400, Skipped: 2, GroupsCreated: 11}) {
		t.Errorf("summary %+v", s)
	}
	if rec := f.do("POST", path+"/commit", `{"mapping":`+mappingJSON(m)+`,"create_groups":true}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "import_closed" {
		t.Errorf("second commit: %d %s", rec.Code, rec.Body)
	}
	groups := decode[struct{ Groups []classes.Group }](t, f.do("GET", base+"/groups", "", w.ProfA)).Groups
	if len(groups) != 12 {
		t.Errorf("%d groups", len(groups))
	}

	type page struct {
		Entries []roster.Entry
		Next    string
		Total   int64
	}
	first := decode[page](t, f.do("GET", base+"/roster", "", w.ProfA))
	if first.Total != 400 || len(first.Entries) != 50 || first.Next == "" {
		t.Fatalf("roster page: total %d, %d entries", first.Total, len(first.Entries))
	}
	e := first.Entries[0]
	if e.Name != "Nom000 Prénom" || *e.InstitutionalID != "20000000" || len(e.Groups) != 2 || e.Groups[0].Name != "td1" || e.Groups[1].Name != "TP1" {
		t.Errorf("first entry %+v", e)
	}
	// Malformed rows were not committed.
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM roster_entries WHERE name = 'Dup' OR institutional_id = '30000000'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("malformed rows committed: %d %v", n, err)
	}

	// A second import updates by ID and adds the new rows.
	again := f.start(t, w.ProfA, "maj.csv", []byte("Code;Nom;Email;TD\n20000000;Nom000 Corrigé;e000@uh2.ma;TD2\n29999999;Nouvelle;n@uh2.ma;TD2\n"))
	mm := again.Mapping
	p = decode[previewView](t, f.do("POST", base+"/roster-imports/"+again.ID.String()+"/preview", `{"mapping":`+mappingJSON(mm)+`}`, w.ProfA)).Preview
	if p.Counts["update"] != 1 || p.Counts["new"] != 1 || len(p.UnknownGroups) != 0 {
		t.Errorf("second preview %+v %+v", p.Counts, p.UnknownGroups)
	}
	rec = f.do("POST", base+"/roster-imports/"+again.ID.String()+"/commit", `{"mapping":`+mappingJSON(mm)+`}`, w.ProfA)
	if s := decode[struct{ Summary roster.Summary }](t, rec).Summary; s != (roster.Summary{Created: 1, Updated: 1}) {
		t.Errorf("second summary %+v", s)
	}
	// A file with only IDs and names keeps the entries' emails and groups.
	partial := f.start(t, w.ProfA, "noms.csv", []byte("Code;Nom\n20000000;Renommé\n"))
	rec = f.do("POST", base+"/roster-imports/"+partial.ID.String()+"/commit", `{"mapping":`+mappingJSON(partial.Mapping)+`}`, w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("partial: %d %s", rec.Code, rec.Body)
	}
	var email string
	var groupCount int
	if err := f.owner.QueryRow(context.Background(), `SELECT email, cardinality(group_ids) FROM roster_entries WHERE institutional_id = '20000000'`).Scan(&email, &groupCount); err != nil || email != "e000@uh2.ma" || groupCount != 2 {
		t.Errorf("after a partial import: %q, %d groups, %v", email, groupCount, err)
	}
	// Two rows reaching one entry (by ID, then by its email): the second is a conflict.
	both := f.start(t, w.ProfA, "both.csv", []byte("Code;Nom;Email\n20000001;X;nouveau@uh2.ma\n29999998;Y;e001@uh2.ma\n"))
	p = decode[previewView](t, f.do("POST", base+"/roster-imports/"+both.ID.String()+"/preview", `{"mapping":`+mappingJSON(both.Mapping)+`}`, w.ProfA)).Preview
	if p.Rows[0].Status != "update" || fmt.Sprint(p.Rows[1].Errors) != "[conflicting_entry]" {
		t.Errorf("same entry twice: %+v", p.Rows)
	}
	f.do("POST", base+"/roster-imports/"+both.ID.String()+"/discard", "", w.ProfA)

	if rows, _ := f.owner.Query(context.Background(), `SELECT action FROM audit_log WHERE action = 'class.roster_imported'`); rows != nil {
		k := 0
		for rows.Next() {
			k++
		}
		rows.Close()
		if k != 3 {
			t.Errorf("%d roster_imported audits", k)
		}
	}

	// Discard releases the file; a discarded import cannot be committed.
	third := f.start(t, w.ProfA, "x.csv", []byte("Nom,Email\nA,a@uh2.ma\n"))
	if rec := f.do("POST", base+"/roster-imports/"+third.ID.String()+"/discard", "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Errorf("discard: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", base+"/roster-imports/"+third.ID.String()+"/commit", `{"mapping":{"name":[0],"email":1}}`, w.ProfA); errCode(rec) != "import_closed" {
		t.Errorf("commit discarded: %d %s", rec.Code, rec.Body)
	}
}

func TestImportRefusals(t *testing.T) {
	f := newFixture(t)
	w := f.world
	base := f.base(f.class)
	// Not a roster type, too large.
	for _, b := range []string{`{"purpose":"roster","name":"liste.pdf","size":10}`, `{"purpose":"roster","name":"l.csv","size":3000000}`} {
		if rec := f.do("POST", "/app/files", b, w.ProfA); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", b, rec.Code, rec.Body)
		}
	}
	// Students and the admin cannot upload a roster.
	for name, c := range map[string]*http.Cookie{"student": w.StudentAC, "admin": w.AdminC} {
		if rec := f.do("POST", "/app/files", `{"purpose":"roster","name":"l.csv","size":10}`, c); rec.Code != http.StatusForbidden {
			t.Errorf("%s sign: %d %s", name, rec.Code, rec.Body)
		}
	}
	// Uploaded but not in the bucket yet.
	rec := f.do("POST", "/app/files", `{"purpose":"roster","name":"l.csv","size":10}`, w.ProfA)
	missing := decode[struct{ File files.View }](t, rec).File.ID
	if rec := f.do("POST", base+"/roster-imports", fmt.Sprintf(`{"file_id":%q}`, missing), w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "upload_missing" {
		t.Errorf("missing upload: %d %s", rec.Code, rec.Body)
	}
	// An unreadable file.
	bad := f.upload(t, w.ProfA, "l.xlsx", []byte("not a workbook"))
	if rec := f.do("POST", base+"/roster-imports", fmt.Sprintf(`{"file_id":%q}`, bad), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "roster_unreadable" {
		t.Errorf("unreadable: %d %s", rec.Code, rec.Body)
	}

	// Another professor: not their class, not their file, not their roster.
	good := f.upload(t, w.ProfA, "l.csv", []byte("Nom,Email\nSecret Name,s@uh2.ma\n"))
	imp := f.do("POST", base+"/roster-imports", fmt.Sprintf(`{"file_id":%q}`, good), w.ProfA)
	impID := decode[importView](t, imp).Import.ID
	f.do("POST", base+"/roster-imports/"+impID.String()+"/commit", `{"mapping":{"name":[0],"email":1}}`, w.ProfA)
	cases := []authztest.IDORCase{
		{Name: "import", Method: "POST", Path: base + "/roster-imports", Body: fmt.Sprintf(`{"file_id":%q}`, good), Leak: "Secret"},
		{Name: "preview", Method: "POST", Path: base + "/roster-imports/" + impID.String() + "/preview", Body: `{"mapping":{"name":[0],"email":1}}`, Leak: "Secret"},
		{Name: "list", Method: "GET", Path: base + "/roster", Leak: "Secret"},
		{Name: "download", Method: "GET", Path: "/app/files/" + good.String()},
	}
	authztest.RunIDOR(t, f.h, w.ProfB, cases)
	authztest.RunIDOR(t, f.h, w.StudentAC, cases)
	authztest.RunIDOR(t, f.h, w.AdminC, cases)

	// B's own class cannot take A's file.
	bClass := f.newClass(t, w.B.Org.ID, w.ProfB)
	if rec := f.do("POST", f.base(bClass)+"/roster-imports", fmt.Sprintf(`{"file_id":%q}`, good), w.ProfB); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_file_id" {
		t.Errorf("another professor's file: %d %s", rec.Code, rec.Body)
	}

	w.EnsureImpersonation(t)
	if rec := f.do("GET", base+"/roster", "", w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("impersonation list: %d", rec.Code)
	}
	if rec := f.do("POST", base+"/roster-imports", fmt.Sprintf(`{"file_id":%q}`, good), w.ImpersonatingA); rec.Code != http.StatusForbidden {
		t.Errorf("impersonation import: %d", rec.Code)
	}
}
