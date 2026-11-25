package projects_test

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
	"github.com/jadliaissam/kourassa/backend/internal/projects"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

type reportResp struct {
	Report projects.Report `json:"report"`
}

type reportsResp struct {
	Reports []projects.Report `json:"reports"`
}

type reportsFixture struct {
	*fixture
	fs    *files.Service
	store files.Store
}

func testS3Store(t *testing.T) files.Store {
	t.Helper()
	ep := os.Getenv("S3_TEST_ENDPOINT")
	if ep == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("S3_TEST_ENDPOINT must be set in CI")
		}
		t.Skip("S3_TEST_ENDPOINT not set (run `make db-up`; `make backend-test` sets it)")
	}
	store, err := files.NewS3(files.S3Config{
		Endpoint:        ep,
		Bucket:          cmp.Or(os.Getenv("S3_TEST_BUCKET"), "kourassa-test"),
		Region:          "auto",
		AccessKeyID:     cmp.Or(os.Getenv("S3_TEST_ACCESS_KEY_ID"), "kourassa-dev"),
		SecretAccessKey: cmp.Or(os.Getenv("S3_TEST_SECRET_ACCESS_KEY"), "kourassa-dev-secret"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("S3_TEST_BUCKET") == "" {
		p := store.PresignPut("", 0, "text/plain", time.Minute)
		req, _ := http.NewRequest(http.MethodPut, p.URL, http.NoBody)
		req.Header.Set("Content-Type", "text/plain")
		if resp, err := http.DefaultClient.Do(req); err == nil {
			_ = resp.Body.Close()
		}
	}
	return store
}

func newReportsFixture(t *testing.T) *reportsFixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	reg.Handle("POST /app/me/active-org", authz.Professor, svc.HandleSwitchOrg)
	store := testS3Store(t)
	fs := files.New(api, store, files.Limits{MaxBytes: 10 << 20})
	fs.Routes(reg)
	projects.New(api).WithFiles(fs).Routes(reg)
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
	return &reportsFixture{fixture: f, fs: fs, store: store}
}

func (rf *reportsFixture) professor(t *testing.T, org uuid.UUID, name string) (uuid.UUID, *http.Cookie) {
	t.Helper()
	rf.seq++
	id := db.NewID()
	email := fmt.Sprintf("prof%d@proj.test", rf.seq)
	if _, err := rf.owner.Exec(context.Background(), `
		INSERT INTO accounts (id, kind, email, display_name, status, email_verified_at)
		VALUES ($1, 'professor', $2, $3, 'active', now())`,
		id, email, name); err != nil {
		t.Fatal(err)
	}
	if _, err := rf.owner.Exec(context.Background(), `
		INSERT INTO org_memberships (org_id, professor_id, status) VALUES ($1, $2, 'active')`,
		org, id); err != nil {
		t.Fatal(err)
	}
	acct, err := dbq.New(rf.owner).GetAccount(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	sess, _, err := rf.authn.StartSession(context.Background(), acct, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	return id, &http.Cookie{Name: auth.CookieName, Value: sess.Token}
}

func (rf *reportsFixture) impersonateStudent(t *testing.T, studentID, orgID uuid.UUID) *http.Cookie {
	t.Helper()
	tok := "imp-stud-" + uuid.NewString()
	if _, err := rf.owner.Exec(context.Background(), `
		INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id, impersonator_id, impersonation_reason)
		VALUES ($1, $2, sha256($3::bytea), now() + interval '1 hour', $4, $5, 'test')`,
		db.NewID(), studentID, tok, orgID, rf.world.Admin.ID); err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: auth.CookieName, Value: tok}
}

func (rf *reportsFixture) uploadReportFile(t *testing.T, c *http.Cookie, name string, body []byte) uuid.UUID {
	t.Helper()
	rec := rf.do("POST", "/app/files", fmt.Sprintf(`{"purpose":%q,"name":%q,"size":%d}`, files.PurposeProjectReport, name, len(body)), c)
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

func fetchPresigned(t *testing.T, rec *httptest.ResponseRecorder) []byte {
	t.Helper()
	if rec.Code != http.StatusFound {
		t.Fatalf("download status %d: %s", rec.Code, rec.Body.String())
	}
	loc := rec.Header().Get("Location")
	if loc == "" {
		t.Fatal("missing Location header on download redirect")
	}
	resp, err := http.Get(loc)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET presigned download: %d", resp.StatusCode)
	}
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestReportSubmitListDownloadAndNotifications(t *testing.T) {
	rf := newReportsFixture(t)
	w := rf.world

	teammateID, teammateC := rf.student(t, w.A.Org.ID, "Teammate", "active", "")
	p := rf.create(t, w.ProfA, fmt.Sprintf(`{"title":"PFE Storage","kind":"pfe","student_ids":[%q,%q]}`, w.StudentA.ID, teammateID))

	profListURL := "/app/projects/" + p.ID.String() + "/reports"
	studListURL := "/app/me/projects/" + p.ID.String() + "/reports"

	// Empty initially for both professor and student.
	if got := decode[reportsResp](t, rf.do("GET", profListURL, "", w.ProfA)); len(got.Reports) != 0 {
		t.Fatalf("initial prof reports: %+v", got.Reports)
	}
	if got := decode[reportsResp](t, rf.do("GET", studListURL, "", w.StudentAC)); len(got.Reports) != 0 {
		t.Fatalf("initial stud reports: %+v", got.Reports)
	}

	// Upload two files for v1.
	pdfBytes := []byte("%PDF-1.4\nhello report v1\n")
	zipBytes := []byte("PK\x03\x04artifact")
	f1 := rf.uploadReportFile(t, w.StudentAC, "rapport-v1.pdf", pdfBytes)
	f2 := rf.uploadReportFile(t, w.StudentAC, "annexe.zip", zipBytes)

	// Submit v1.
	rec := rf.do("POST", studListURL, fmt.Sprintf(`{"note_md":"  First draft\r\nready for review  ","file_ids":[%q,%q]}`, f1, f2), w.StudentAC)
	if rec.Code != http.StatusCreated {
		t.Fatalf("submit v1: %d %s", rec.Code, rec.Body.String())
	}
	v1 := decode[reportResp](t, rec).Report
	if v1.Rev != 1 || v1.NoteMD != "First draft\nready for review" || v1.SubmittedBy != w.StudentA.ID || len(v1.Files) != 2 {
		t.Fatalf("v1 mismatch: %+v", v1)
	}
	if v1.Files[0].ID != f1 || v1.Files[0].Name != "rapport-v1.pdf" || v1.Files[1].ID != f2 {
		t.Fatalf("v1 files order mismatch: %+v", v1.Files)
	}

	// Bell notification + realtime push to supervisor.
	ps := notifytest.Payloads(t, rf.owner, w.A.Professor.ID, notify.ProjectReportSubmitted)
	if len(ps) != 1 || notifytest.Told(t, rf.owner, w.A.Professor.ID, notify.ProjectReportSubmitted) != 1 {
		t.Fatalf("supervisor notifications: payloads=%v told=%d", ps, notifytest.Told(t, rf.owner, w.A.Professor.ID, notify.ProjectReportSubmitted))
	}
	if got := fmt.Sprint(ps[0]["rev"]); got != "1" {
		t.Fatalf("notification rev: %v", ps[0])
	}

	// Audit log recorded.
	var audits int
	if err := rf.owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE org_id = $1 AND action = 'project.report_submitted' AND target_id = $2`, w.A.Org.ID, p.ID).Scan(&audits); err != nil || audits != 1 {
		t.Fatalf("audit count = %d, err = %v", audits, err)
	}

	// Teammate submits v2.
	v2Bytes := []byte("updated report v2")
	f3 := rf.uploadReportFile(t, teammateC, "rapport-v2.pdf", v2Bytes)
	rec = rf.do("POST", studListURL, fmt.Sprintf(`{"note_md":"","file_ids":[%q]}`, f3), teammateC)
	if rec.Code != http.StatusCreated {
		t.Fatalf("submit v2: %d %s", rec.Code, rec.Body.String())
	}
	v2 := decode[reportResp](t, rec).Report
	if v2.Rev != 2 || v2.SubmittedBy != teammateID {
		t.Fatalf("v2 mismatch: %+v", v2)
	}

	// Both professor and student see newest first (v2 then v1).
	profReports := decode[reportsResp](t, rf.do("GET", profListURL, "", w.ProfA)).Reports
	studReports := decode[reportsResp](t, rf.do("GET", studListURL, "", w.StudentAC)).Reports
	if len(profReports) != 2 || profReports[0].Rev != 2 || profReports[1].Rev != 1 {
		t.Fatalf("prof reports order: %+v", profReports)
	}
	if len(studReports) != 2 || studReports[0].Rev != 2 || studReports[1].Rev != 1 {
		t.Fatalf("stud reports order: %+v", studReports)
	}

	// Professor and both linked students download v1's PDF via project download routes.
	gotProf := fetchPresigned(t, rf.do("GET", "/app/projects/"+p.ID.String()+"/reports/files/"+f1.String()+"/download", "", w.ProfA))
	if !bytes.Equal(gotProf, pdfBytes) {
		t.Fatalf("prof downloaded %q, want %q", gotProf, pdfBytes)
	}
	gotOwner := fetchPresigned(t, rf.do("GET", "/app/me/projects/"+p.ID.String()+"/reports/files/"+f1.String()+"/download", "", w.StudentAC))
	if !bytes.Equal(gotOwner, pdfBytes) {
		t.Fatalf("owner student downloaded %q, want %q", gotOwner, pdfBytes)
	}
	gotMate := fetchPresigned(t, rf.do("GET", "/app/me/projects/"+p.ID.String()+"/reports/files/"+f1.String()+"/download", "", teammateC))
	if !bytes.Equal(gotMate, pdfBytes) {
		t.Fatalf("teammate downloaded %q, want %q", gotMate, pdfBytes)
	}

	// Teammate cannot download f1 directly via /app/files/{id} (404), only via project route.
	if rec := rf.do("GET", "/app/files/"+f1.String(), "", teammateC); rec.Code != http.StatusNotFound {
		t.Fatalf("teammate /app/files/{id}: %d", rec.Code)
	}
}

func TestReportValidationAndLimit50(t *testing.T) {
	rf := newReportsFixture(t)
	w := rf.world

	teammateID, teammateC := rf.student(t, w.A.Org.ID, "Mate", "active", "")
	p := rf.create(t, w.ProfA, fmt.Sprintf(`{"title":"Validation","kind":"project","student_ids":[%q,%q]}`, w.StudentA.ID, teammateID))
	url := "/app/me/projects/" + p.ID.String() + "/reports"

	f1 := rf.uploadReportFile(t, w.StudentAC, "a.pdf", []byte("a"))
	mateFile := rf.uploadReportFile(t, teammateC, "b.pdf", []byte("b"))

	// Create a file row without uploading to MinIO.
	rec := rf.do("POST", "/app/files", fmt.Sprintf(`{"purpose":%q,"name":"missing.pdf","size":10}`, files.PurposeProjectReport), w.StudentAC)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create missing file: %d", rec.Code)
	}
	var missingOut struct {
		File struct {
			ID uuid.UUID `json:"id"`
		} `json:"file"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &missingOut)

	// Wrong-purpose file (profile_photo).
	rec = rf.do("POST", "/app/files", fmt.Sprintf(`{"purpose":%q,"name":"p.png","size":10}`, files.PurposeProfilePhoto), w.StudentAC)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create photo file: %d", rec.Code)
	}
	var photoOut struct {
		File struct {
			ID uuid.UUID `json:"id"`
		} `json:"file"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &photoOut)

	for _, tc := range []struct {
		name string
		body string
		want int
		code string
	}{
		{"long note", fmt.Sprintf(`{"note_md":%q,"file_ids":[%q]}`, strings.Repeat("a", 10001), f1), http.StatusBadRequest, "invalid_note"},
		{"control char note", fmt.Sprintf(`{"note_md":"bad\u0000note","file_ids":[%q]}`, f1), http.StatusBadRequest, "invalid_note"},
		{"no files", `{"note_md":"x","file_ids":[]}`, http.StatusBadRequest, "invalid_files"},
		{"six files", fmt.Sprintf(`{"file_ids":[%q,%q,%q,%q,%q,%q]}`, uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()), http.StatusBadRequest, "invalid_files"},
		{"duplicate file", fmt.Sprintf(`{"file_ids":[%q,%q]}`, f1, f1), http.StatusBadRequest, "invalid_files"},
		{"nil file id", fmt.Sprintf(`{"file_ids":[%q]}`, uuid.Nil), http.StatusBadRequest, "invalid_files"},
		{"unknown file id", fmt.Sprintf(`{"file_ids":[%q]}`, uuid.New()), http.StatusBadRequest, "invalid_file_id"},
		{"other student file", fmt.Sprintf(`{"file_ids":[%q]}`, mateFile), http.StatusBadRequest, "invalid_file_id"},
		{"wrong purpose file", fmt.Sprintf(`{"file_ids":[%q]}`, photoOut.File.ID), http.StatusBadRequest, "invalid_file_id"},
		{"un-uploaded file", fmt.Sprintf(`{"file_ids":[%q]}`, missingOut.File.ID), http.StatusConflict, "upload_missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := rf.do("POST", url, tc.body, w.StudentAC)
			if r.Code != tc.want {
				t.Fatalf("status = %d, want %d: %s", r.Code, tc.want, r.Body.String())
			}
			if got := errCode(r); got != tc.code {
				t.Fatalf("error code = %q, want %q", got, tc.code)
			}
		})
	}

	// Cap 50 versions: seed 50 directly, then 51st fails with 409 report_limit.
	for i := 1; i <= projects.MaxReports; i++ {
		if _, err := rf.owner.Exec(context.Background(), `INSERT INTO project_reports (id, org_id, project_id, rev, note_md, submitted_by) VALUES ($1, $2, $3, $4, '', $5)`,
			db.NewID(), w.A.Org.ID, p.ID, i, w.StudentA.ID); err != nil {
			t.Fatal(err)
		}
	}
	r51 := rf.do("POST", url, fmt.Sprintf(`{"file_ids":[%q]}`, f1), w.StudentAC)
	if r51.Code != http.StatusConflict || errCode(r51) != "report_limit" {
		t.Fatalf("51st report: %d %s", r51.Code, r51.Body.String())
	}
}

func TestReportConcurrency(t *testing.T) {
	rf := newReportsFixture(t)
	w := rf.world

	teammateID, teammateC := rf.student(t, w.A.Org.ID, "Mate", "active", "")
	p := rf.create(t, w.ProfA, fmt.Sprintf(`{"title":"Concurrent","kind":"pfe","student_ids":[%q,%q]}`, w.StudentA.ID, teammateID))
	url := "/app/me/projects/" + p.ID.String() + "/reports"

	f1 := rf.uploadReportFile(t, w.StudentAC, "c1.pdf", []byte("c1"))
	f2 := rf.uploadReportFile(t, teammateC, "c2.pdf", []byte("c2"))

	var wg sync.WaitGroup
	codes := make([]int, 2)
	revs := make([]int32, 2)
	clients := []*http.Cookie{w.StudentAC, teammateC}
	fids := []uuid.UUID{f1, f2}
	for i := range 2 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			r := rf.do("POST", url, fmt.Sprintf(`{"file_ids":[%q]}`, fids[idx]), clients[idx])
			codes[idx] = r.Code
			if r.Code == http.StatusCreated {
				revs[idx] = decode[reportResp](t, r).Report.Rev
			}
		}(i)
	}
	wg.Wait()
	if codes[0] != http.StatusCreated || codes[1] != http.StatusCreated {
		t.Fatalf("concurrent submits failed: codes=%v", codes)
	}
	if revs[0]+revs[1] != 3 || revs[0] == revs[1] {
		t.Fatalf("expected revs {1,2}, got %v", revs)
	}
}

func TestReportAccessImpersonationAndReadOnly(t *testing.T) {
	rf := newReportsFixture(t)
	w := rf.world

	_, colleagueC := rf.professor(t, w.A.Org.ID, "Colleague")
	_, unlinkedC := rf.student(t, w.A.Org.ID, "Unlinked", "active", "")
	_, otherOrgStudC := rf.student(t, w.B.Org.ID, "OtherOrgStud", "active", "")
	unlinkedFile := rf.uploadReportFile(t, unlinkedC, "unlinked.pdf", []byte("u"))
	p := rf.create(t, w.ProfA, fmt.Sprintf(`{"title":"Access","kind":"internship","student_ids":[%q]}`, w.StudentA.ID))

	f1 := rf.uploadReportFile(t, w.StudentAC, "r.pdf", []byte("data"))
	studURL := "/app/me/projects/" + p.ID.String() + "/reports"
	if rec := rf.do("POST", studURL, fmt.Sprintf(`{"file_ids":[%q]}`, f1), w.StudentAC); rec.Code != http.StatusCreated {
		t.Fatalf("seed report: %d %s", rec.Code, rec.Body.String())
	}

	profURL := "/app/projects/" + p.ID.String() + "/reports"
	profDL := "/app/projects/" + p.ID.String() + "/reports/files/" + f1.String() + "/download"
	studDL := "/app/me/projects/" + p.ID.String() + "/reports/files/" + f1.String() + "/download"

	// Role matrix & IDOR.
	for _, tc := range []struct {
		name, method, path, body string
		c                        *http.Cookie
		want                     int
	}{
		{"colleague list", "GET", profURL, "", colleagueC, http.StatusNotFound},
		{"colleague download", "GET", profDL, "", colleagueC, http.StatusNotFound},
		{"other org prof list", "GET", profURL, "", w.ProfB, http.StatusNotFound},
		{"student on prof list", "GET", profURL, "", w.StudentAC, http.StatusForbidden},
		{"prof on stud list", "GET", studURL, "", w.ProfA, http.StatusForbidden},
		{"unlinked student list", "GET", studURL, "", unlinkedC, http.StatusNotFound},
		{"unlinked student submit", "POST", studURL, fmt.Sprintf(`{"file_ids":[%q]}`, unlinkedFile), unlinkedC, http.StatusNotFound},
		{"unlinked student download", "GET", studDL, "", unlinkedC, http.StatusNotFound},
		{"other org student list", "GET", studURL, "", otherOrgStudC, http.StatusNotFound},
		{"prof missing file download", "GET", "/app/projects/" + p.ID.String() + "/reports/files/" + uuid.NewString() + "/download", "", w.ProfA, http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if r := rf.do(tc.method, tc.path, tc.body, tc.c); r.Code != tc.want {
				t.Fatalf("%s: got %d, want %d (%s)", tc.name, r.Code, tc.want, r.Body.String())
			}
		})
	}

	// Impersonation: GET allowed, POST refused.
	w.EnsureImpersonation(t)
	if r := rf.do("GET", profURL, "", w.ImpersonatingA); r.Code != http.StatusOK {
		t.Fatalf("impersonation prof GET: %d", r.Code)
	}
	impStudC := rf.impersonateStudent(t, w.StudentA.ID, w.A.Org.ID)
	if r := rf.do("GET", studURL, "", impStudC); r.Code != http.StatusOK {
		t.Fatalf("impersonation stud GET: %d", r.Code)
	}
	if r := rf.do("POST", studURL, fmt.Sprintf(`{"file_ids":[%q]}`, f1), impStudC); r.Code != http.StatusForbidden || errCode(r) != authz.CodeReadOnlyImpersonation {
		t.Fatalf("impersonation POST: %d %s", r.Code, r.Body.String())
	}

	// Archived project refuses submit.
	if rec := rf.do("PATCH", "/app/projects/"+p.ID.String(), `{"state":"archived"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("archive project: %d", rec.Code)
	}
	r := rf.do("POST", studURL, fmt.Sprintf(`{"file_ids":[%q]}`, f1), w.StudentAC)
	if r.Code != http.StatusConflict || errCode(r) != "project_archived" {
		t.Fatalf("archived project submit: %d %s", r.Code, r.Body.String())
	}

	// Unarchive, then archive org -> 409 org_archived.
	if rec := rf.do("PATCH", "/app/projects/"+p.ID.String(), `{"state":"active"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("unarchive project: %d", rec.Code)
	}
	if _, err := rf.owner.Exec(context.Background(), `UPDATE orgs SET archived_at = now() WHERE id = $1`, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	r = rf.do("POST", studURL, fmt.Sprintf(`{"file_ids":[%q]}`, f1), w.StudentAC)
	if r.Code != http.StatusConflict || errCode(r) != "org_archived" {
		t.Fatalf("archived org submit: %d %s", r.Code, r.Body.String())
	}

	// Restore org, test inactive supervisor -> 409 supervisor_inactive, then delete project -> cascades reports & report files.
	if _, err := rf.owner.Exec(context.Background(), `UPDATE orgs SET archived_at = NULL WHERE id = $1`, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := rf.owner.Exec(context.Background(), `UPDATE org_memberships SET status = 'disabled' WHERE org_id = $1 AND professor_id = $2`, w.A.Org.ID, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	r = rf.do("POST", studURL, fmt.Sprintf(`{"file_ids":[%q]}`, f1), w.StudentAC)
	if r.Code != http.StatusConflict || errCode(r) != "supervisor_inactive" {
		t.Fatalf("inactive supervisor submit: %d %s", r.Code, r.Body.String())
	}
	if _, err := rf.owner.Exec(context.Background(), `UPDATE org_memberships SET status = 'active' WHERE org_id = $1 AND professor_id = $2`, w.A.Org.ID, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if rec := rf.do("DELETE", "/app/projects/"+p.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete project: %d", rec.Code)
	}
	var n int
	if err := rf.owner.QueryRow(context.Background(), `SELECT count(*) FROM project_reports WHERE project_id = $1`, p.ID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("reports after project delete: n=%d err=%v", n, err)
	}
}

func TestReportMergeAndPurge(t *testing.T) {
	rf := newReportsFixture(t)
	w := rf.world
	ctx := context.Background()

	s2ID, s2C := rf.student(t, w.A.Org.ID, "Absorb", "active", "")
	s3ID, s3C := rf.student(t, w.A.Org.ID, "Purge", "active", "")
	p := rf.create(t, w.ProfA, fmt.Sprintf(`{"title":"DataRights","kind":"pfe","student_ids":[%q,%q,%q]}`, w.StudentA.ID, s2ID, s3ID))
	url := "/app/me/projects/" + p.ID.String() + "/reports"

	fAbsorb := rf.uploadReportFile(t, s2C, "absorb.pdf", []byte("absorb"))
	if rec := rf.do("POST", url, fmt.Sprintf(`{"file_ids":[%q]}`, fAbsorb), s2C); rec.Code != http.StatusCreated {
		t.Fatalf("absorb submit: %d", rec.Code)
	}
	fPurge := rf.uploadReportFile(t, s3C, "purge.pdf", []byte("purge"))
	if rec := rf.do("POST", url, fmt.Sprintf(`{"file_ids":[%q]}`, fPurge), s3C); rec.Code != http.StatusCreated {
		t.Fatalf("purge submit: %d", rec.Code)
	}

	// Merge s2 -> w.StudentA: submitted_by moves to w.StudentA.
	var res json.RawMessage
	if err := rf.owner.QueryRow(ctx, `SELECT app_merge_students($1, $2, $3, $4)`, w.A.Org.ID, w.StudentA.ID, s2ID, w.Admin.ID).Scan(&res); err != nil {
		t.Fatal(err)
	}
	var subBy uuid.UUID
	if err := rf.owner.QueryRow(ctx, `SELECT submitted_by FROM project_reports WHERE project_id = $1 AND rev = 1`, p.ID).Scan(&subBy); err != nil {
		t.Fatal(err)
	}
	if subBy != w.StudentA.ID {
		t.Fatalf("merged submitted_by = %s, want %s", subBy, w.StudentA.ID)
	}

	// Purge s3: submitted_by moves to tombstone and project_report_files for s3's file is removed cleanly.
	if _, err := rf.owner.Exec(ctx, `UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = $2 WHERE id = $1`, s3ID, time.Now().Add(-8*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	var tomb uuid.UUID
	if err := rf.owner.QueryRow(ctx, `SELECT app_purge_student($1)`, s3ID).Scan(&tomb); err != nil {
		t.Fatal(err)
	}
	if err := rf.owner.QueryRow(ctx, `SELECT submitted_by FROM project_reports WHERE project_id = $1 AND rev = 2`, p.ID).Scan(&subBy); err != nil {
		t.Fatal(err)
	}
	if subBy != tomb {
		t.Fatalf("purged submitted_by = %s, want tombstone %s", subBy, tomb)
	}
	var fc int
	if err := rf.owner.QueryRow(ctx, `SELECT count(*) FROM project_report_files WHERE file_id = $1`, fPurge).Scan(&fc); err != nil || fc != 0 {
		t.Fatalf("purged file ref count = %d, err = %v", fc, err)
	}
}
