package labs_test

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/attendance"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/labs"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// filesFixture is the lab fixture with the files routes and the dev MinIO
// (S3_TEST_ENDPOINT; skipped without it).
func filesFixture(t *testing.T) fixture {
	t.Helper()
	ep := os.Getenv("S3_TEST_ENDPOINT")
	if ep == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("S3_TEST_ENDPOINT must be set in CI")
		}
		t.Skip("S3_TEST_ENDPOINT not set (run `make db-up`; `make backend-test` sets it)")
	}
	store, err := files.NewS3(files.S3Config{Endpoint: ep, Bucket: cmp.Or(os.Getenv("S3_TEST_BUCKET"), "kourassa-test"), Region: "auto",
		AccessKeyID: cmp.Or(os.Getenv("S3_TEST_ACCESS_KEY_ID"), "kourassa-dev"), SecretAccessKey: cmp.Or(os.Getenv("S3_TEST_SECRET_ACCESS_KEY"), "kourassa-dev-secret")})
	if err != nil {
		t.Fatal(err)
	}
	// The bucket may not exist on a fresh MinIO (CI).
	if os.Getenv("S3_TEST_BUCKET") == "" {
		p := store.PresignPut("", 0, "text/plain", time.Minute)
		req, _ := http.NewRequest(http.MethodPut, p.URL, http.NoBody)
		req.Header.Set("Content-Type", "text/plain")
		if resp, err := http.DefaultClient.Do(req); err == nil {
			_ = resp.Body.Close()
		}
	}
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, authn)
	fs := files.New(api, store, files.Limits{MaxBytes: 25 << 20, Types: config.DefaultUploadTypes})
	fs.Routes(reg)
	svc := labs.New(api).WithFiles(fs)
	svc.Routes(reg)
	svc.StudentRoutes(reg)
	svc.SubmissionRoutes(reg)
	svc.FeedbackRoutes(reg)
	att := attendance.New(api, attendance.Config{BaseURL: "https://kourassa.test"})
	att.Routes(reg)
	if _, err := owner.Exec(context.Background(), `UPDATE orgs SET timezone = 'Africa/Casablanca'`); err != nil {
		t.Fatal(err)
	}
	return fixture{h: mux, owner: owner, w: authztest.NewWorld(t, authn, owner), svc: svc, att: att}
}

// upload signs a lab file as c and sends its bytes; it returns the file id.
func (f fixture) upload(t *testing.T, c *http.Cookie, name string, send bool) uuid.UUID {
	t.Helper()
	return f.uploadAs(t, c, "lab_file", name, send)
}

// uploadAs signs a file of purpose as c and sends its bytes (or not).
func (f fixture) uploadAs(t *testing.T, c *http.Cookie, purpose, name string, send bool) uuid.UUID {
	t.Helper()
	body := []byte("%PDF-1.4 lab " + name)
	rec := f.do("POST", "/app/files", fmt.Sprintf(`{"purpose":%q,"name":%q,"size":%d}`, purpose, name, len(body)), c)
	if rec.Code != http.StatusCreated {
		t.Fatalf("sign %s: %d %s", name, rec.Code, rec.Body)
	}
	var v struct {
		File   struct{ ID uuid.UUID }
		Upload files.Presigned
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &v)
	if send {
		req, _ := http.NewRequest(v.Upload.Method, v.Upload.URL, bytes.NewReader(body))
		for k, val := range v.Upload.Headers {
			req.Header.Set(k, val)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("send %s: HTTP %d", name, resp.StatusCode)
		}
	}
	return v.File.ID
}

func (f fixture) refs(t *testing.T, id uuid.UUID) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT ref_count FROM files WHERE id = $1`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestLabFiles (M4-T01b): a professor's uploaded lab file becomes one of
// the lab's materials or an exercise's file (counted once, checked in the
// bucket); another file, someone else's or one never sent is refused; a
// replaced or removed file is released; a closed lab is locked; only the
// uploader downloads a lab file (students come with M4-T02).
func TestLabFiles(t *testing.T) {
	f := filesFixture(t)
	w := f.w
	class, _, _, _ := f.class(t, "LBFXQESA")
	base := "/app/classes/" + class.String() + "/labs"
	rec := f.do("POST", base, `{"title":"TP Index","kind":"normal"}`, w.ProfA)
	l := lab(t, rec)
	one := base + "/" + l.ID.String()
	ex := lab(t, f.do("POST", one+"/exercises", `{"title":"Ex 1","body_md":""}`, w.ProfA)).Items[0].ID

	sujet := f.upload(t, w.ProfA, "sujet.pdf", true)
	donnees := f.upload(t, w.ProfA, "donnees.csv", true)
	enonce := f.upload(t, w.ProfA, "enonce.pdf", true)
	unsent := f.upload(t, w.ProfA, "jamais.pdf", false)
	theirs := f.upload(t, w.ProfB, "autre.pdf", true)

	// Materials: two added (the same again changes nothing), counted once.
	for _, id := range []uuid.UUID{sujet, donnees, sujet} {
		if rec := f.do("POST", one+"/files", fmt.Sprintf(`{"file_id":%q}`, id), w.ProfA); rec.Code != http.StatusCreated {
			t.Fatalf("attach: %d %s", rec.Code, rec.Body)
		}
	}
	got := lab(t, f.do("GET", one, "", w.ProfA))
	if len(got.Files) != 2 || got.Files[0].Name != "sujet.pdf" || got.Files[0].URL != "/app/files/"+sujet.String() || f.refs(t, sujet) != 1 {
		t.Errorf("materials: %+v, refs %d", got.Files, f.refs(t, sujet))
	}
	// Refused: never sent, another professor's (another org), not a file.
	for name, tc := range map[string]struct {
		id     uuid.UUID
		status int
		code   string
	}{
		"never sent":          {unsent, http.StatusConflict, "upload_missing"},
		"another professor's": {theirs, http.StatusBadRequest, "invalid_file_id"},
		"an unknown file":     {uuid.New(), http.StatusBadRequest, "invalid_file_id"},
	} {
		if rec := f.do("POST", one+"/files", fmt.Sprintf(`{"file_id":%q}`, tc.id), w.ProfA); rec.Code != tc.status || errCode(rec) != tc.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// A roster is not a lab file.
	roster := f.upload(t, w.ProfA, "liste.csv", true)
	f.exec(t, `UPDATE files SET purpose = 'roster' WHERE id = $1`, roster)
	if rec := f.do("POST", one+"/files", fmt.Sprintf(`{"file_id":%q}`, roster), w.ProfA); rec.Code != http.StatusBadRequest {
		t.Errorf("a roster as a lab file: %d", rec.Code)
	}

	// An exercise given as a file, then another: the first released; then none.
	if rec := f.do("PUT", one+"/exercises/"+ex.String()+"/file", fmt.Sprintf(`{"file_id":%q}`, enonce), w.ProfA); rec.Code != http.StatusOK || lab(t, rec).Items[0].File == nil || lab(t, rec).Items[0].File.Name != "enonce.pdf" {
		t.Fatalf("exercise file: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", one+"/exercises/"+ex.String()+"/file", fmt.Sprintf(`{"file_id":%q}`, donnees), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("replace: %d %s", rec.Code, rec.Body)
	}
	if f.refs(t, enonce) != 0 || f.refs(t, donnees) != 2 {
		t.Errorf("refs after replacing: enonce %d, donnees %d", f.refs(t, enonce), f.refs(t, donnees))
	}
	if rec := f.do("PUT", one+"/exercises/"+ex.String()+"/file", `{"file_id":null}`, w.ProfA); rec.Code != http.StatusOK || lab(t, rec).Items[0].File != nil || f.refs(t, donnees) != 1 {
		t.Errorf("no file: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", one+"/exercises/"+uuid.NewString()+"/file", `{"file_id":null}`, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown exercise: %d", rec.Code)
	}

	// Detach: released; again 404.
	if rec := f.do("DELETE", one+"/files/"+donnees.String(), "", w.ProfA); rec.Code != http.StatusOK || len(lab(t, rec).Files) != 1 || f.refs(t, donnees) != 0 {
		t.Errorf("detach: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", one+"/files/"+donnees.String(), "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("detach twice: %d", rec.Code)
	}

	// Downloads: the uploader; nobody else yet.
	if rec := f.do("GET", "/app/files/"+sujet.String(), "", w.ProfA); rec.Code != http.StatusFound {
		t.Errorf("the uploader's download: %d", rec.Code)
	}
	for name, c := range map[string]*http.Cookie{"another org's professor": w.ProfB, "a student": w.StudentAC} {
		if rec := f.do("GET", "/app/files/"+sujet.String(), "", c); rec.Code != http.StatusNotFound {
			t.Errorf("%s downloads a lab file: %d", name, rec.Code)
		}
	}

	// A closed lab: no file in or out.
	f.do("POST", one+"/open", "", w.ProfA)
	f.do("POST", one+"/close", "", w.ProfA)
	if rec := f.do("POST", one+"/files", fmt.Sprintf(`{"file_id":%q}`, enonce), w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "lab_closed" {
		t.Errorf("attach to a closed lab: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", one+"/files/"+sujet.String(), "", w.ProfA); rec.Code != http.StatusConflict {
		t.Errorf("detach from a closed lab: %d", rec.Code)
	}
	if rec := f.do("POST", one+"/files", fmt.Sprintf(`{"file_id":%q}`, enonce), w.ImpersonatingA); rec.Code != http.StatusForbidden {
		t.Errorf("an impersonation attaches: %d", rec.Code)
	}
	for action, want := range map[string]int{"lab.file_added": 2, "lab.file_removed": 1, "lab.exercise_file_set": 3} {
		if got := f.audits(t, action); got != want {
			t.Errorf("%s: %d audits, want %d", action, got, want)
		}
	}
}

// TestLabFileLimits (M4-T01b review): a student cannot upload a lab file; a
// colleague of the same org neither downloads nor attaches the professor's;
// 20 materials at most (the same file again in a full lab changes
// nothing); deleting an exercise or a draft lab releases its files; a
// request that changes nothing writes no audit row.
func TestLabFileLimits(t *testing.T) {
	f := filesFixture(t)
	w := f.w
	class, _, _, _ := f.class(t, "LBLMTSAB")
	base := "/app/classes/" + class.String() + "/labs"
	one := base + "/" + lab(t, f.do("POST", base, `{"title":"TP","kind":"normal"}`, w.ProfA)).ID.String()

	if rec := f.do("POST", "/app/files", `{"purpose":"lab_file","name":"x.pdf","size":10}`, w.StudentAC); rec.Code != http.StatusForbidden {
		t.Errorf("a student uploads a lab file: %d", rec.Code)
	}
	ids := make([]uuid.UUID, 21)
	for i := range ids {
		ids[i] = f.upload(t, w.ProfA, fmt.Sprintf("doc%02d.pdf", i), true)
	}
	colleague := f.colleague(t)
	if rec := f.do("GET", "/app/files/"+ids[0].String(), "", colleague); rec.Code != http.StatusNotFound {
		t.Errorf("a colleague downloads: %d", rec.Code)
	}
	theirs := f.upload(t, colleague, "collegue.pdf", true)
	if rec := f.do("POST", one+"/files", fmt.Sprintf(`{"file_id":%q}`, theirs), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_file_id" {
		t.Errorf("a colleague's file: %d %s", rec.Code, rec.Body)
	}
	for i := range 20 {
		if rec := f.do("POST", one+"/files", fmt.Sprintf(`{"file_id":%q}`, ids[i]), w.ProfA); rec.Code != http.StatusCreated {
			t.Fatalf("attach %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	if rec := f.do("POST", one+"/files", fmt.Sprintf(`{"file_id":%q}`, ids[20]), w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "too_many_files" {
		t.Errorf("a 21st file: %d %s", rec.Code, rec.Body)
	}
	if f.refs(t, ids[20]) != 0 {
		t.Error("the refused file was counted")
	}
	if rec := f.do("POST", one+"/files", fmt.Sprintf(`{"file_id":%q}`, ids[0]), w.ProfA); rec.Code != http.StatusCreated || f.refs(t, ids[0]) != 1 {
		t.Errorf("the same file in a full lab: %d %s", rec.Code, rec.Body)
	}

	// An exercise with a file, deleted: released. A no-op file request: no audit.
	ex := lab(t, f.do("POST", one+"/exercises", `{"title":"Ex","body_md":""}`, w.ProfA)).Items[0].ID
	before := f.audits(t, "lab.exercise_file_set")
	if rec := f.do("PUT", one+"/exercises/"+ex.String()+"/file", `{"file_id":null}`, w.ProfA); rec.Code != http.StatusOK || f.audits(t, "lab.exercise_file_set") != before {
		t.Errorf("no file for no file: %d, audits %d → %d", rec.Code, before, f.audits(t, "lab.exercise_file_set"))
	}
	if rec := f.do("PUT", one+"/exercises/"+ex.String()+"/file", fmt.Sprintf(`{"file_id":%q}`, ids[20]), w.ProfA); rec.Code != http.StatusOK || f.refs(t, ids[20]) != 1 {
		t.Fatalf("exercise file: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", one+"/exercises/"+ex.String(), "", w.ProfA); rec.Code != http.StatusOK || f.refs(t, ids[20]) != 0 {
		t.Errorf("an exercise deleted: %d, refs %d", rec.Code, f.refs(t, ids[20]))
	}
	// The draft lab deleted: its materials released.
	if rec := f.do("DELETE", one, "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete the lab: %d %s", rec.Code, rec.Body)
	}
	for i := range 20 {
		if n := f.refs(t, ids[i]); n != 0 {
			t.Errorf("file %d still counted %d after the lab went", i, n)
		}
	}
}
