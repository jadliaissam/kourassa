package phd_test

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
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
	"github.com/jadliaissam/kourassa/backend/internal/phd"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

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

// newReportsFixture is the PhD fixture with the files service and its routes.
func newReportsFixture(t *testing.T) *fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	reg.Handle("POST /app/me/active-org", authz.Professor, svc.HandleSwitchOrg)
	fs := files.New(api, testS3Store(t), files.Limits{MaxBytes: 10 << 20})
	fs.Routes(reg)
	phd.New(api).WithFiles(fs).Routes(reg)
	w := authztest.NewWorld(t, svc, owner)
	return &fixture{h: mux, owner: owner, api: api, world: w, authn: svc}
}

func (f *fixture) impersonateStudent(t *testing.T, studentID, orgID uuid.UUID) *http.Cookie {
	t.Helper()
	tok := "imp-phd-" + uuid.NewString()
	if _, err := f.owner.Exec(context.Background(), `
		INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id, impersonator_id, impersonation_reason)
		VALUES ($1, $2, sha256($3::bytea), now() + interval '1 hour', $4, $5, 'test')`,
		db.NewID(), studentID, tok, orgID, f.world.Admin.ID); err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: auth.CookieName, Value: tok}
}

// createUpload records a phd_report file for c (no bytes sent yet).
func (f *fixture) createUpload(t *testing.T, c *http.Cookie, name string, size int) (uuid.UUID, string, map[string]string) {
	t.Helper()
	rec := f.do("POST", "/app/files", fmt.Sprintf(`{"purpose":%q,"name":%q,"size":%d}`, files.PurposePhdReport, name, size), c)
	assertCode(t, rec, http.StatusCreated, "")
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
	return out.File.ID, out.Upload.URL, out.Upload.Headers
}

func (f *fixture) uploadReportFile(t *testing.T, c *http.Cookie, name string, body []byte) uuid.UUID {
	t.Helper()
	id, url, headers := f.createUpload(t, c, name, len(body))
	req, err := http.NewRequest(http.MethodPut, url, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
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
	return id
}

func fetchPresigned(t *testing.T, rec *httptest.ResponseRecorder) []byte {
	t.Helper()
	if rec.Code != http.StatusFound {
		t.Fatalf("download status %d: %s", rec.Code, rec.Body.String())
	}
	resp, err := http.Get(rec.Header().Get("Location"))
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

func decodeReport(t *testing.T, rec *httptest.ResponseRecorder) phd.YearlyReport {
	t.Helper()
	var env struct {
		Report phd.YearlyReport `json:"report"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode report: %v (%s)", err, rec.Body.String())
	}
	return env.Report
}

func decodeReports(t *testing.T, rec *httptest.ResponseRecorder) []phd.YearlyReport {
	t.Helper()
	var env struct {
		Reports []phd.YearlyReport `json:"reports"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode reports: %v (%s)", err, rec.Body.String())
	}
	return env.Reports
}

func fileIDsJSON(ids ...uuid.UUID) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = fmt.Sprintf("%q", id)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func TestPhdReportsSubmitReviewDownloadAndAccess(t *testing.T) {
	f := newReportsFixture(t)
	ctx := context.Background()
	orgA := f.world.A.Org.ID

	stID, stC := f.student(t, orgA, "Report Student", "active", "R1")
	_, otherStC := f.student(t, orgA, "Other Student", "active", "R2")
	_, otherOrgStC := f.student(t, f.world.B.Org.ID, "Other Org Student", "active", "RB")
	co, coC := f.professor(t, orgA, "Co Report", "active", "active")
	_, colleagueC := f.professor(t, orgA, "Colleague", "active", "active")

	rec := f.createPhd(t, f.world.ProfA, stID, "Report Thesis")
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/cosupervisors", fmt.Sprintf(`{"professor_id":%q}`, co), f.world.ProfA), http.StatusCreated, "")
	other := f.createPhd(t, f.world.ProfA, stID, "Other Thesis")

	base := "/app/phd/" + rec.ID.String() + "/reports"
	meBase := "/app/me/phd/" + rec.ID.String() + "/reports"

	// Uploads: PDF/DOCX only, students only.
	assertCode(t, f.do("POST", "/app/files", fmt.Sprintf(`{"purpose":%q,"name":"x.png","size":10}`, files.PurposePhdReport), stC), http.StatusBadRequest, "type_not_allowed")
	assertCode(t, f.do("POST", "/app/files", fmt.Sprintf(`{"purpose":%q,"name":"x.zip","size":10}`, files.PurposePhdReport), stC), http.StatusBadRequest, "type_not_allowed")
	assertCode(t, f.do("POST", "/app/files", fmt.Sprintf(`{"purpose":%q,"name":"x.pdf","size":%d}`, files.PurposePhdReport, 11<<20), stC), http.StatusBadRequest, "file_too_large")
	assertCode(t, f.do("POST", "/app/files", fmt.Sprintf(`{"purpose":%q,"name":"x.pdf","size":10}`, files.PurposePhdReport), f.world.ProfA), http.StatusForbidden, "forbidden")
	pdfBody := []byte("%PDF-1.4 yearly report")
	docxBody := []byte("PK docx annex")
	pdf := f.uploadReportFile(t, stC, "rapport-2025.pdf", pdfBody)
	docx := f.uploadReportFile(t, stC, "annexe.docx", docxBody)
	otherFile := f.uploadReportFile(t, otherStC, "other.pdf", []byte("%PDF other"))
	missing, _, _ := f.createUpload(t, stC, "missing.pdf", 10)

	// Submit validation.
	cases := []struct{ body, code string }{
		{`{"year_label":"2025-2027","summary_md":"x"}`, "invalid_year_label"},
		{`{"year_label":"25-26","summary_md":"x"}`, "invalid_year_label"},
		{`{"year_label":"1980-1981","summary_md":"x"}`, "invalid_year_label"},
		{`{"year_label":"2025-2026","summary_md":"   "}`, "invalid_summary"},
		{`{"year_label":"2025-2026","summary_md":"` + strings.Repeat("a", 10001) + `"}`, "invalid_summary"},
		{`{"year_label":"2025-2026","summary_md":"x","file_ids":` + fileIDsJSON(pdf, pdf) + `}`, "invalid_files"},
		{`{"year_label":"2025-2026","summary_md":"x","file_ids":` + fileIDsJSON(db.NewID(), db.NewID(), db.NewID(), db.NewID(), db.NewID(), db.NewID()) + `}`, "invalid_files"},
		{`{"year_label":"2025-2026","summary_md":"x","file_ids":` + fileIDsJSON(otherFile) + `}`, "invalid_file_id"},
		{`{"year_label":"2025-2026","summary_md":"x","file_ids":` + fileIDsJSON(db.NewID()) + `}`, "invalid_file_id"},
	}
	for _, c := range cases {
		assertCode(t, f.do("POST", meBase, c.body, stC), http.StatusBadRequest, c.code)
	}
	assertCode(t, f.do("POST", meBase, `{"year_label":"2025-2026","summary_md":"x","file_ids":`+fileIDsJSON(missing)+`}`, stC), http.StatusConflict, "upload_missing")
	assertCode(t, f.do("POST", meBase, `{"year_label":"2025-2026","summary_md":"x"}`, otherStC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("POST", meBase, `{"year_label":"2025-2026","summary_md":"x"}`, otherOrgStC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("POST", meBase, `{"year_label":"2025-2026","summary_md":"x"}`, f.world.ProfA), http.StatusForbidden, "forbidden")
	if n := len(f.stageAudits(t, orgA, rec.ID, "phd.report_submitted")); n != 0 {
		t.Fatalf("refused submits audited %d", n)
	}

	// Submit.
	r := f.do("POST", meBase, `{"year_label":" 2025-2026 ","summary_md":"Year one\r\nprogress","file_ids":`+fileIDsJSON(pdf, docx)+`}`, stC)
	assertCode(t, r, http.StatusCreated, "")
	rep := decodeReport(t, r)
	if rep.YearLabel != "2025-2026" || rep.SummaryMD != "Year one\nprogress" || rep.State != "submitted" || rep.ReviewedAt != nil || rep.ReviewedBy != nil ||
		len(rep.Files) != 2 || rep.Files[0].ID != pdf || rep.Files[1].ID != docx || rep.Files[1].Mime != files.ContentType("docx") {
		t.Fatalf("submitted report: %+v", rep)
	}
	assertCode(t, f.do("POST", meBase, `{"year_label":"2025-2026","summary_md":"again"}`, stC), http.StatusConflict, "report_exists")
	if a := f.stageAudits(t, orgA, rec.ID, "phd.report_submitted"); len(a) != 1 || !strings.Contains(a[0], `"files": 2`) || !strings.Contains(a[0], rep.ID.String()) || strings.Contains(a[0], "progress") {
		t.Fatalf("submit audit: %v", a)
	}

	// Bell: supervisor and co-supervisor, not the student.
	for _, acc := range []uuid.UUID{f.world.A.Professor.ID, co} {
		ps := notifytest.Payloads(t, f.owner, acc, notify.PhdReport)
		if len(ps) != 1 || notifytest.Told(t, f.owner, acc, notify.PhdReport) != 1 {
			t.Fatalf("account %s submitted notifications: %v", acc, ps)
		}
		notifytest.Keys(t, ps[0], "phd", "phd_title", "report", "year_label", "event")
		if ps[0]["report"] != rep.ID.String() || ps[0]["event"] != "submitted" || ps[0]["year_label"] != "2025-2026" {
			t.Fatalf("submitted payload: %+v", ps[0])
		}
	}
	if n := len(notifytest.Payloads(t, f.owner, stID, notify.PhdReport)); n != 0 {
		t.Fatalf("student notified of own submission: %d", n)
	}

	// Reads.
	for _, c := range []*http.Cookie{f.world.ProfA, coC} {
		got := f.do("GET", base, "", c)
		assertCode(t, got, http.StatusOK, "")
		if rs := decodeReports(t, got); len(rs) != 1 || rs[0].ID != rep.ID || len(rs[0].Files) != 2 {
			t.Fatalf("professor list: %+v", rs)
		}
	}
	got := f.do("GET", meBase, "", stC)
	assertCode(t, got, http.StatusOK, "")
	if rs := decodeReports(t, got); len(rs) != 1 || rs[0].ID != rep.ID {
		t.Fatalf("student list: %+v", rs)
	}
	assertCode(t, f.do("GET", base, "", colleagueC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", base, "", f.world.ProfB), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", meBase, "", otherStC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", meBase, "", otherOrgStC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", base, "", stC), http.StatusForbidden, "forbidden")
	assertCode(t, f.do("GET", base, "", f.world.AdminC), http.StatusForbidden, "forbidden")
	assertCode(t, f.do("GET", meBase, "", f.world.ProfA), http.StatusForbidden, "forbidden")

	// Downloads: through the PhD routes only.
	dl := "/reports/files/" + pdf.String() + "/download"
	for _, c := range []*http.Cookie{f.world.ProfA, coC} {
		if b := fetchPresigned(t, f.do("GET", "/app/phd/"+rec.ID.String()+dl, "", c)); !bytes.Equal(b, pdfBody) {
			t.Fatalf("professor download: %q", b)
		}
	}
	if b := fetchPresigned(t, f.do("GET", "/app/me/phd/"+rec.ID.String()+dl, "", stC)); !bytes.Equal(b, pdfBody) {
		t.Fatalf("student download: %q", b)
	}
	assertCode(t, f.do("GET", "/app/phd/"+rec.ID.String()+dl, "", colleagueC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", "/app/phd/"+rec.ID.String()+dl, "", f.world.ProfB), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", "/app/me/phd/"+rec.ID.String()+dl, "", otherStC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", "/app/phd/"+other.ID.String()+dl, "", f.world.ProfA), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", "/app/me/phd/"+other.ID.String()+dl, "", stC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", "/app/phd/"+rec.ID.String()+"/reports/files/"+otherFile.String()+"/download", "", f.world.ProfA), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", "/app/files/"+pdf.String(), "", f.world.ProfA), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", "/app/files/"+pdf.String(), "", coC), http.StatusNotFound, "not_found")
	if b := fetchPresigned(t, f.do("GET", "/app/files/"+pdf.String(), "", stC)); !bytes.Equal(b, pdfBody) {
		t.Fatalf("uploader generic download: %q", b)
	}

	// Comments on a report must name a report of this record.
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/comments", fmt.Sprintf(`{"body_md":"Nice","target_kind":"report","target_id":%q}`, rep.ID), coC), http.StatusCreated, "")
	assertCode(t, f.do("POST", "/app/me/phd/"+rec.ID.String()+"/comments", fmt.Sprintf(`{"body_md":"Thanks","target_kind":"report","target_id":%q}`, rep.ID), stC), http.StatusCreated, "")
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/comments", `{"body_md":"Nice","target_kind":"report"}`, coC), http.StatusBadRequest, "invalid_target_id")
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/comments", fmt.Sprintf(`{"body_md":"Nice","target_kind":"report","target_id":%q}`, db.NewID()), coC), http.StatusBadRequest, "invalid_target_id")
	assertCode(t, f.do("POST", "/app/me/phd/"+other.ID.String()+"/comments", fmt.Sprintf(`{"body_md":"x","target_kind":"report","target_id":%q}`, rep.ID), stC), http.StatusBadRequest, "invalid_target_id")

	// Student revision while submitted.
	patch := meBase + "/" + rep.ID.String()
	assertCode(t, f.do("PATCH", patch, `{"summary_md":null}`, stC), http.StatusBadRequest, "invalid_summary")
	assertCode(t, f.do("PATCH", patch, `{"file_ids":null}`, stC), http.StatusBadRequest, "invalid_files")
	assertCode(t, f.do("PATCH", patch, `{"file_ids":`+fileIDsJSON(otherFile)+`}`, stC), http.StatusBadRequest, "invalid_file_id")
	assertCode(t, f.do("PATCH", "/app/me/phd/"+other.ID.String()+"/reports/"+rep.ID.String(), `{"summary_md":"x"}`, stC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("PATCH", patch, `{"summary_md":"x"}`, otherStC), http.StatusNotFound, "not_found")
	noop := f.do("PATCH", patch, `{"summary_md":"Year one\nprogress","file_ids":`+fileIDsJSON(pdf, docx)+`}`, stC)
	assertCode(t, noop, http.StatusOK, "")
	if n := len(f.stageAudits(t, orgA, rec.ID, "phd.report_updated")); n != 0 {
		t.Fatalf("no-op revision audited %d", n)
	}
	up := f.do("PATCH", patch, `{"summary_md":"Year one, revised","file_ids":`+fileIDsJSON(docx)+`}`, stC)
	assertCode(t, up, http.StatusOK, "")
	if u := decodeReport(t, up); u.SummaryMD != "Year one, revised" || len(u.Files) != 1 || u.Files[0].ID != docx || u.State != "submitted" {
		t.Fatalf("revised report: %+v", u)
	}
	if a := f.stageAudits(t, orgA, rec.ID, "phd.report_updated"); len(a) != 1 || !strings.Contains(a[0], `"summary_md"`) || !strings.Contains(a[0], `"files"`) {
		t.Fatalf("revision audit: %v", a)
	}
	assertCode(t, f.do("GET", "/app/phd/"+rec.ID.String()+dl, "", f.world.ProfA), http.StatusNotFound, "not_found")
	if ps := notifytest.Payloads(t, f.owner, f.world.A.Professor.ID, notify.PhdReport); len(ps) != 2 || ps[1]["event"] != "updated" {
		t.Fatalf("revision notifications: %v", ps)
	}

	// Review: supervisor only.
	review := base + "/" + rep.ID.String() + "/review"
	assertCode(t, f.do("PUT", review, `{"reviewer_note_md":"Good"}`, coC), http.StatusForbidden, "forbidden")
	assertCode(t, f.do("PUT", review, `{"reviewer_note_md":"Good"}`, colleagueC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("PUT", "/app/phd/"+other.ID.String()+"/reports/"+rep.ID.String()+"/review", `{}`, f.world.ProfA), http.StatusNotFound, "not_found")
	assertCode(t, f.do("PUT", review, `{"reviewer_note_md":"`+strings.Repeat("a", 10001)+`"}`, f.world.ProfA), http.StatusBadRequest, "invalid_note")
	rv := f.do("PUT", review, `{"reviewer_note_md":"Good work"}`, f.world.ProfA)
	assertCode(t, rv, http.StatusOK, "")
	reviewed := decodeReport(t, rv)
	if reviewed.State != "reviewed" || reviewed.ReviewerNoteMD != "Good work" || reviewed.ReviewedAt == nil ||
		reviewed.ReviewedBy == nil || *reviewed.ReviewedBy != f.world.A.Professor.ID || reviewed.ReviewerName == "" {
		t.Fatalf("reviewed report: %+v", reviewed)
	}
	for _, acc := range []uuid.UUID{stID, co} {
		ps := notifytest.Payloads(t, f.owner, acc, notify.PhdReport)
		if len(ps) == 0 || ps[len(ps)-1]["event"] != "reviewed" {
			t.Fatalf("account %s review notifications: %v", acc, ps)
		}
	}
	if ps := notifytest.Payloads(t, f.owner, f.world.A.Professor.ID, notify.PhdReport); len(ps) != 2 {
		t.Fatalf("supervisor notified of own review: %v", ps)
	}
	assertCode(t, f.do("PUT", review, `{"reviewer_note_md":"Good work"}`, f.world.ProfA), http.StatusOK, "")
	if a := f.stageAudits(t, orgA, rec.ID, "phd.report_reviewed"); len(a) != 1 || !strings.Contains(a[0], `"first": true`) || strings.Contains(a[0], "Good work") {
		t.Fatalf("review audit after no-op: %v", a)
	}
	assertCode(t, f.do("PUT", review, `{"reviewer_note_md":"Great work"}`, f.world.ProfA), http.StatusOK, "")
	if a := f.stageAudits(t, orgA, rec.ID, "phd.report_reviewed"); len(a) != 2 || !strings.Contains(a[1], `"first": false`) {
		t.Fatalf("re-review audit: %v", a)
	}
	got = f.do("GET", meBase, "", stC)
	if rs := decodeReports(t, got); len(rs) != 1 || rs[0].ReviewerNoteMD != "Great work" || rs[0].State != "reviewed" {
		t.Fatalf("student sees review: %+v", rs)
	}
	assertCode(t, f.do("PATCH", patch, `{"summary_md":"late"}`, stC), http.StatusConflict, "report_reviewed")

	// Impersonation: reads only.
	impSt := f.impersonateStudent(t, stID, orgA)
	assertCode(t, f.do("GET", meBase, "", impSt), http.StatusOK, "")
	assertCode(t, f.do("POST", meBase, `{"year_label":"2026-2027","summary_md":"x"}`, impSt), http.StatusForbidden, authz.CodeReadOnlyImpersonation)
	assertCode(t, f.do("PATCH", patch, `{"summary_md":"x"}`, impSt), http.StatusForbidden, authz.CodeReadOnlyImpersonation)
	f.world.EnsureImpersonation(t)
	assertCode(t, f.do("GET", base, "", f.world.ImpersonatingA), http.StatusOK, "")
	assertCode(t, f.do("PUT", review, `{"reviewer_note_md":"x"}`, f.world.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)

	// Archived PhD record: reads work, writes refused.
	assertCode(t, f.do("PATCH", "/app/phd/"+rec.ID.String(), `{"state":"archived"}`, f.world.ProfA), http.StatusOK, "")
	assertCode(t, f.do("GET", meBase, "", stC), http.StatusOK, "")
	assertCode(t, f.do("POST", meBase, `{"year_label":"2026-2027","summary_md":"x"}`, stC), http.StatusConflict, "phd_archived")
	assertCode(t, f.do("PUT", review, `{"reviewer_note_md":"x"}`, f.world.ProfA), http.StatusConflict, "phd_archived")
	assertCode(t, f.do("PUT", review, `{"reviewer_note_md":"x"}`, coC), http.StatusForbidden, "forbidden")
	assertCode(t, f.do("PATCH", "/app/phd/"+rec.ID.String(), `{"state":"active"}`, f.world.ProfA), http.StatusOK, "")

	// Archived org.
	if _, err := f.owner.Exec(ctx, `UPDATE orgs SET archived_at = now() WHERE id = $1`, orgA); err != nil {
		t.Fatal(err)
	}
	assertCode(t, f.do("POST", meBase, `{"year_label":"2026-2027","summary_md":"x"}`, stC), http.StatusConflict, "org_archived")
	assertCode(t, f.do("PUT", review, `{"reviewer_note_md":"x"}`, f.world.ProfA), http.StatusConflict, "org_archived")
	if _, err := f.owner.Exec(ctx, `UPDATE orgs SET archived_at = NULL WHERE id = $1`, orgA); err != nil {
		t.Fatal(err)
	}

	// Limit: 20 reports per record.
	if _, err := f.owner.Exec(ctx, `
		INSERT INTO phd_yearly_reports (id, org_id, phd_id, year_label, summary_md)
		SELECT gen_random_uuid(), $1, $2, (2000 + g)::text || '-' || (2001 + g)::text, 'old'
		FROM generate_series(0, 18) g`, orgA, rec.ID); err != nil {
		t.Fatal(err)
	}
	assertCode(t, f.do("POST", meBase, `{"year_label":"2026-2027","summary_md":"x"}`, stC), http.StatusConflict, "report_limit")
	if rs := decodeReports(t, f.do("GET", base, "", f.world.ProfA)); len(rs) != 20 || rs[0].YearLabel != "2025-2026" {
		t.Fatalf("bounded list: %d first %+v", len(rs), rs[0])
	}

	// Bell only.
	var emailJobs int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind = 'send_email'`).Scan(&emailJobs); err != nil || emailJobs != 0 {
		t.Fatalf("expected 0 email jobs, got %d (err=%v)", emailJobs, err)
	}

	// The attached file is protected from the unreferenced-file cleanup.
	var listed int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM app_unreferenced_org_files(now() + interval '1 day', 1000) WHERE id = $1`, docx).Scan(&listed); err != nil || listed != 0 {
		t.Fatalf("attached file listed as unreferenced: %d %v", listed, err)
	}
	var key *string
	if err := f.owner.QueryRow(ctx, `SELECT app_delete_unreferenced_file($1, $2, now() + interval '1 day')`, docx, orgA).Scan(&key); err != nil || key != nil {
		t.Fatalf("attached file deleted by cleanup: %v %v", key, err)
	}

	// Deleting the PhD record cascades its reports and links.
	assertCode(t, f.do("DELETE", "/app/phd/"+rec.ID.String(), "", f.world.ProfA), http.StatusNoContent, "")
	var reps, links int
	if err := f.owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM phd_yearly_reports WHERE phd_id = $1), (SELECT count(*) FROM phd_yearly_report_files WHERE phd_id = $1)`, rec.ID).Scan(&reps, &links); err != nil || reps != 0 || links != 0 {
		t.Fatalf("cascade: reports=%d links=%d err=%v", reps, links, err)
	}
}

func TestPhdReportsMergeAndPurge(t *testing.T) {
	f := newReportsFixture(t)
	ctx := context.Background()
	orgA := f.world.A.Org.ID

	sKeep, sKeepC := f.student(t, orgA, "Keep", "active", "K1")
	sAbsorb, sAbsorbC := f.student(t, orgA, "Absorb", "active", "A1")
	sPurge, sPurgeC := f.student(t, orgA, "Purge", "active", "P1")

	recMerge := f.createPhd(t, f.world.ProfA, sAbsorb, "Merge Thesis")
	mFile := f.uploadReportFile(t, sAbsorbC, "merge.pdf", []byte("%PDF merge"))
	r := f.do("POST", "/app/me/phd/"+recMerge.ID.String()+"/reports", `{"year_label":"2025-2026","summary_md":"merge","file_ids":`+fileIDsJSON(mFile)+`}`, sAbsorbC)
	assertCode(t, r, http.StatusCreated, "")
	mRep := decodeReport(t, r)
	assertCode(t, f.do("PUT", "/app/phd/"+recMerge.ID.String()+"/reports/"+mRep.ID.String()+"/review", `{"reviewer_note_md":"ok"}`, f.world.ProfA), http.StatusOK, "")

	recPurge := f.createPhd(t, f.world.ProfA, sPurge, "Purge Thesis")
	pFile := f.uploadReportFile(t, sPurgeC, "purge.pdf", []byte("%PDF purge"))
	r = f.do("POST", "/app/me/phd/"+recPurge.ID.String()+"/reports", `{"year_label":"2025-2026","summary_md":"purge","file_ids":`+fileIDsJSON(pFile)+`}`, sPurgeC)
	assertCode(t, r, http.StatusCreated, "")
	pRep := decodeReport(t, r)

	// Merge: the kept student sees the absorbed student's report and its file.
	var mergeRes json.RawMessage
	if err := f.owner.QueryRow(ctx, `SELECT app_merge_students($1, $2, $3, $4)`, orgA, sKeep, sAbsorb, f.world.Admin.ID).Scan(&mergeRes); err != nil {
		t.Fatal(err)
	}
	got := f.do("GET", "/app/me/phd/"+recMerge.ID.String()+"/reports", "", sKeepC)
	assertCode(t, got, http.StatusOK, "")
	if rs := decodeReports(t, got); len(rs) != 1 || rs[0].ID != mRep.ID || len(rs[0].Files) != 1 {
		t.Fatalf("merged reports: %+v", rs)
	}
	if b := fetchPresigned(t, f.do("GET", "/app/me/phd/"+recMerge.ID.String()+"/reports/files/"+mFile.String()+"/download", "", sKeepC)); string(b) != "%PDF merge" {
		t.Fatalf("merged download: %q", b)
	}

	// Purge: the report stays under the tombstone record; the student's files and their links go.
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now() - interval '8 days' WHERE id = $1`, sPurge); err != nil {
		t.Fatal(err)
	}
	var tomb uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT app_purge_student($1)`, sPurge).Scan(&tomb); err != nil {
		t.Fatal(err)
	}
	var reps, links, filesLeft int
	if err := f.owner.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM phd_yearly_reports WHERE id = $1),
		       (SELECT count(*) FROM phd_yearly_report_files WHERE report_id = $1),
		       (SELECT count(*) FROM files WHERE id = $2)`, pRep.ID, pFile).Scan(&reps, &links, &filesLeft); err != nil {
		t.Fatal(err)
	}
	if reps != 1 || links != 0 || filesLeft != 0 {
		t.Fatalf("purge: reports=%d links=%d files=%d", reps, links, filesLeft)
	}
	rs := decodeReports(t, f.do("GET", "/app/phd/"+recPurge.ID.String()+"/reports", "", f.world.ProfA))
	if len(rs) != 1 || len(rs[0].Files) != 0 {
		t.Fatalf("purged record reports: %+v", rs)
	}
}

func TestPhdReportsReadOnlyPrecheckAndSharedFiles(t *testing.T) {
	f := newReportsFixture(t)
	ctx := context.Background()
	orgA := f.world.A.Org.ID

	stID, stC := f.student(t, orgA, "Shared Student", "active", "SH1")
	rec1 := f.createPhd(t, f.world.ProfA, stID, "First Thesis")
	rec2 := f.createPhd(t, f.world.ProfA, stID, "Second Thesis")
	me1 := "/app/me/phd/" + rec1.ID.String() + "/reports"
	me2 := "/app/me/phd/" + rec2.ID.String() + "/reports"

	// The same own file may be attached to several reports, of one record or of
	// several: each attachment is its own link; the file stays while any link does.
	body := []byte("%PDF shared")
	shared := f.uploadReportFile(t, stC, "shared.pdf", body)
	r := f.do("POST", me1, `{"year_label":"2025-2026","summary_md":"a","file_ids":`+fileIDsJSON(shared)+`}`, stC)
	assertCode(t, r, http.StatusCreated, "")
	a1 := decodeReport(t, r)
	r = f.do("POST", me1, `{"year_label":"2026-2027","summary_md":"b","file_ids":`+fileIDsJSON(shared)+`}`, stC)
	assertCode(t, r, http.StatusCreated, "")
	b1 := decodeReport(t, r)
	r = f.do("POST", me2, `{"year_label":"2025-2026","summary_md":"c","file_ids":`+fileIDsJSON(shared)+`}`, stC)
	assertCode(t, r, http.StatusCreated, "")
	a2 := decodeReport(t, r)
	for _, rep := range []phd.YearlyReport{a1, b1, a2} {
		if len(rep.Files) != 1 || rep.Files[0].ID != shared {
			t.Fatalf("shared attachment: %+v", rep)
		}
	}
	dl := "/reports/files/" + shared.String() + "/download"
	assertCode(t, f.do("PATCH", me1+"/"+a1.ID.String(), `{"file_ids":[]}`, stC), http.StatusOK, "")
	assertCode(t, f.do("PATCH", me1+"/"+b1.ID.String(), `{"file_ids":[]}`, stC), http.StatusOK, "")
	// No longer attached on record 1, still attached (and downloadable) on record 2.
	assertCode(t, f.do("GET", "/app/phd/"+rec1.ID.String()+dl, "", f.world.ProfA), http.StatusNotFound, "not_found")
	if b := fetchPresigned(t, f.do("GET", "/app/phd/"+rec2.ID.String()+dl, "", f.world.ProfA)); !bytes.Equal(b, body) {
		t.Fatalf("download through the other record: %q", b)
	}
	var listed int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM app_unreferenced_org_files(now() + interval '1 day', 1000) WHERE id = $1`, shared).Scan(&listed); err != nil || listed != 0 {
		t.Fatalf("still-attached shared file listed as unreferenced: %d %v", listed, err)
	}
	// Reattach to a report it was detached from.
	assertCode(t, f.do("PATCH", me1+"/"+a1.ID.String(), `{"file_ids":`+fileIDsJSON(shared)+`}`, stC), http.StatusOK, "")

	// Pre-checks answer before any bucket call: a never-uploaded file would be
	// 409 upload_missing, but a refused write answers its own code first.
	missing, _, _ := f.createUpload(t, stC, "missing.pdf", 10)
	withMissing := fileIDsJSON(missing)
	assertCode(t, f.do("PUT", "/app/phd/"+rec1.ID.String()+"/reports/"+b1.ID.String()+"/review", `{}`, f.world.ProfA), http.StatusOK, "")
	assertCode(t, f.do("PATCH", me1+"/"+b1.ID.String(), `{"file_ids":`+withMissing+`}`, stC), http.StatusConflict, "report_reviewed")
	assertCode(t, f.do("PATCH", me1+"/"+db.NewID().String(), `{"file_ids":`+withMissing+`}`, stC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("POST", me1, `{"year_label":"2027-2028","summary_md":"x","file_ids":`+withMissing+`}`, stC), http.StatusConflict, "upload_missing")

	assertCode(t, f.do("PATCH", "/app/phd/"+rec1.ID.String(), `{"state":"archived"}`, f.world.ProfA), http.StatusOK, "")
	assertCode(t, f.do("POST", me1, `{"year_label":"2027-2028","summary_md":"x","file_ids":`+withMissing+`}`, stC), http.StatusConflict, "phd_archived")
	assertCode(t, f.do("PATCH", me1+"/"+a1.ID.String(), `{"file_ids":`+withMissing+`}`, stC), http.StatusConflict, "phd_archived")
	assertCode(t, f.do("PATCH", "/app/phd/"+rec1.ID.String(), `{"state":"active"}`, f.world.ProfA), http.StatusOK, "")

	if _, err := f.owner.Exec(ctx, `UPDATE orgs SET archived_at = now() WHERE id = $1`, orgA); err != nil {
		t.Fatal(err)
	}
	assertCode(t, f.do("POST", me1, `{"year_label":"2027-2028","summary_md":"x","file_ids":`+withMissing+`}`, stC), http.StatusConflict, "org_archived")
	assertCode(t, f.do("PATCH", me1+"/"+a1.ID.String(), `{"file_ids":`+withMissing+`}`, stC), http.StatusConflict, "org_archived")
	if _, err := f.owner.Exec(ctx, `UPDATE orgs SET archived_at = NULL WHERE id = $1`, orgA); err != nil {
		t.Fatal(err)
	}

	// Supervisor inactive (membership disabled, then account disabled): student writes refused, reads work.
	before := len(f.stageAudits(t, orgA, rec1.ID, "phd.report_submitted")) + len(f.stageAudits(t, orgA, rec1.ID, "phd.report_updated"))
	for _, stmt := range []string{
		`UPDATE org_memberships SET status = 'disabled' WHERE org_id = $1 AND professor_id = $2`,
		`UPDATE accounts SET status = 'disabled' WHERE id = $2 AND $1::uuid IS NOT NULL`,
	} {
		if _, err := f.owner.Exec(ctx, `UPDATE org_memberships SET status = 'active' WHERE org_id = $1 AND professor_id = $2`, orgA, f.world.A.Professor.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.owner.Exec(ctx, stmt, orgA, f.world.A.Professor.ID); err != nil {
			t.Fatal(err)
		}
		for _, files := range []string{"[]", withMissing} {
			assertCode(t, f.do("POST", me1, `{"year_label":"2027-2028","summary_md":"x","file_ids":`+files+`}`, stC), http.StatusConflict, "supervisor_inactive")
			assertCode(t, f.do("PATCH", me1+"/"+a1.ID.String(), `{"summary_md":"changed","file_ids":`+files+`}`, stC), http.StatusConflict, "supervisor_inactive")
		}
		assertCode(t, f.do("GET", me1, "", stC), http.StatusOK, "")
	}
	after := len(f.stageAudits(t, orgA, rec1.ID, "phd.report_submitted")) + len(f.stageAudits(t, orgA, rec1.ID, "phd.report_updated"))
	if after != before {
		t.Fatalf("refused writes audited: %d -> %d", before, after)
	}
}
