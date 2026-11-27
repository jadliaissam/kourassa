package files_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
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
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/orgs"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

type fixture struct {
	h     http.Handler
	owner *pgxpool.Pool
	world *authztest.World
	authn *auth.Service
}

var defaults = files.Limits{MaxBytes: 25 << 20, Types: config.DefaultUploadTypes}

// newFixture serves the file and org routes; store nil is the production
// setup before the bucket exists.
func newFixture(t *testing.T, store files.Store) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	fs := files.New(api, store, defaults)
	fs.Routes(reg)
	orgs.New(api, fs).Routes(reg)
	return fixture{h: mux, owner: owner, world: authztest.NewWorld(t, svc, owner), authn: svc}
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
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

type created struct {
	File   files.View      `json:"file"`
	Upload files.Presigned `json:"upload"`
}

type orgBody struct {
	Org orgs.View `json:"org"`
}

func logoBody(org uuid.UUID, name string, size int) string {
	return fmt.Sprintf(`{"purpose":"org_logo","org_id":%q,"name":%q,"size":%d}`, org, name, size)
}

// sign asks the API for an upload as the admin.
func (f fixture) sign(t *testing.T, org uuid.UUID, name string, size int) created {
	t.Helper()
	rec := authztest.Request(f.h, "POST", "/app/files", logoBody(org, name, size), f.world.AdminC)
	if rec.Code != http.StatusCreated {
		t.Fatalf("sign %s: %d %s", name, rec.Code, rec.Body)
	}
	return decode[created](t, rec)
}

// send performs the presigned request the way a browser does: the returned
// headers verbatim, Content-Length from the body.
func send(t *testing.T, p files.Presigned, body []byte) int {
	t.Helper()
	req, err := http.NewRequest(p.Method, p.URL, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range p.Headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	return resp.StatusCode
}

func (f fixture) setLogo(c *http.Cookie, org, file uuid.UUID) *httptest.ResponseRecorder {
	return authztest.Request(f.h, "PUT", "/app/admin/orgs/"+org.String()+"/logo", fmt.Sprintf(`{"file_id":%q}`, file), c)
}

func (f fixture) refCount(t *testing.T, file uuid.UUID) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), "SELECT ref_count FROM files WHERE id = $1", file).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (f fixture) audits(t *testing.T, org uuid.UUID) []string {
	t.Helper()
	rows, err := f.owner.Query(context.Background(),
		`SELECT action || ' ' || meta::text FROM audit_log WHERE org_id = $1 ORDER BY at, id`, org)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

// download asks for a file; the recorder keeps the redirect unfollowed.
func download(t *testing.T, h http.Handler, id uuid.UUID, c *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	return authztest.Request(h, "GET", "/app/files/"+id.String(), "", c)
}

// png is a real 64 × 64 PNG: a logo is decoded when it is set (MD-T01s).
var png = imagePNG(64, 64)

// The whole logo journey: sign, upload to the bucket, set, download, replace,
// remove; with references, usage and audit along the way.
func TestOrgLogoJourney(t *testing.T) {
	f := newFixture(t, files.TestStore(t))
	w := f.world
	orgA := w.A.Org.ID

	up := f.sign(t, orgA, `C:\Users\me\Logo Université.PNG`, len(png))
	if up.File.Name != "Logo Université.PNG" || up.File.Mime != "image/png" || up.File.Size != int64(len(png)) ||
		up.Upload.Method != "PUT" || up.Upload.Headers["Content-Type"] != "image/png" || time.Until(up.Upload.ExpiresAt) < 10*time.Minute {
		t.Fatalf("signed upload: %+v", up)
	}
	// Not uploaded yet: cannot be set, and not downloadable.
	if rec := f.setLogo(w.AdminC, orgA, up.File.ID); rec.Code != http.StatusConflict || errCode(rec) != "upload_missing" {
		t.Fatalf("set before upload: %d %s", rec.Code, rec.Body)
	}
	if rec := download(t, f.h, up.File.ID, w.AdminC); rec.Code != http.StatusNotFound {
		t.Fatalf("download before upload: %d", rec.Code)
	}
	// The bucket refuses another size, then takes the signed one.
	if code := send(t, up.Upload, append(append([]byte(nil), png...), 0)); code != http.StatusForbidden {
		t.Fatalf("oversize body: HTTP %d, want 403", code)
	}
	if code := send(t, up.Upload, png); code != http.StatusOK {
		t.Fatalf("upload: HTTP %d", code)
	}

	rec := f.setLogo(w.AdminC, orgA, up.File.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("set logo: %d %s", rec.Code, rec.Body)
	}
	if got := decode[orgBody](t, rec).Org.LogoFileID; got == nil || *got != up.File.ID {
		t.Fatalf("logo_file_id %v", got)
	}
	if n := f.refCount(t, up.File.ID); n != 1 {
		t.Errorf("ref_count %d, want 1", n)
	}
	// Setting it again changes nothing.
	if rec := f.setLogo(w.AdminC, orgA, up.File.ID); rec.Code != http.StatusOK || f.refCount(t, up.File.ID) != 1 {
		t.Errorf("set again: %d, ref_count %d", rec.Code, f.refCount(t, up.File.ID))
	}

	// Download: the admin, and the org's professor and student, get a
	// short-lived URL; the other org's professor gets 404.
	for name, c := range map[string]*http.Cookie{"admin": w.AdminC, "professor A": w.ProfA, "student A": w.StudentAC} {
		rec := download(t, f.h, up.File.ID, c)
		if rec.Code != http.StatusFound {
			t.Fatalf("%s download: %d %s", name, rec.Code, rec.Body)
		}
		loc := rec.Header().Get("Location")
		if !strings.Contains(loc, "X-Amz-Expires=300") || rec.Header().Get("Cache-Control") != "private, max-age=60" {
			t.Errorf("%s: location %s, cache %q", name, loc, rec.Header().Get("Cache-Control"))
		}
		resp, err := http.Get(loc)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !bytes.Equal(body, png) || resp.Header.Get("Content-Type") != "image/png" ||
			!strings.HasPrefix(resp.Header.Get("Content-Disposition"), "inline; ") {
			t.Errorf("%s: fetch HTTP %d %q %q", name, resp.StatusCode, resp.Header.Get("Content-Type"), resp.Header.Get("Content-Disposition"))
		}
	}
	authztest.RunIDOR(t, f.h, w.ProfB, []authztest.IDORCase{
		{Name: "download another org's logo", Method: "GET", Path: "/app/files/" + up.File.ID.String(), Leak: "X-Amz"},
		{Name: "set another org's file as own logo", Method: "PUT", Path: "/app/admin/orgs/" + w.B.Org.ID.String() + "/logo",
			Body: fmt.Sprintf(`{"file_id":%q}`, up.File.ID)},
	})
	// An admin cannot put A's file on B.
	if rec := f.setLogo(w.AdminC, w.B.Org.ID, up.File.ID); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_file_id" {
		t.Errorf("A's file on B: %d %s", rec.Code, rec.Body)
	}

	// Usage counts the uploaded logo.
	rec = authztest.Request(f.h, "GET", "/app/admin/files/usage", "", w.AdminC)
	usage := decode[struct{ Orgs, Professors []files.Usage }](t, rec)
	if rec.Code != http.StatusOK || len(usage.Orgs) != 1 || *usage.Orgs[0].OrgID != orgA || usage.Orgs[0].Bytes != int64(len(png)) ||
		usage.Orgs[0].Files != 1 || len(usage.Professors) != 0 {
		t.Errorf("usage: %d %s", rec.Code, rec.Body)
	}

	// Replace: the new logo gains the reference, the old one loses it.
	small := imagePNG(48, 48)
	second := f.sign(t, orgA, "logo.png", len(small))
	if code := send(t, second.Upload, small); code != http.StatusOK {
		t.Fatalf("second upload: HTTP %d", code)
	}
	if rec := f.setLogo(w.AdminC, orgA, second.File.ID); rec.Code != http.StatusOK {
		t.Fatalf("replace: %d %s", rec.Code, rec.Body)
	}
	if a, b := f.refCount(t, up.File.ID), f.refCount(t, second.File.ID); a != 0 || b != 1 {
		t.Errorf("ref counts after replace: old %d new %d", a, b)
	}

	rec = authztest.Request(f.h, "DELETE", "/app/admin/orgs/"+orgA.String()+"/logo", "", w.AdminC)
	if rec.Code != http.StatusOK || decode[orgBody](t, rec).Org.LogoFileID != nil || f.refCount(t, second.File.ID) != 0 {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	if rec := authztest.Request(f.h, "DELETE", "/app/admin/orgs/"+orgA.String()+"/logo", "", w.AdminC); rec.Code != http.StatusOK {
		t.Errorf("remove again: %d", rec.Code)
	}
	want := []string{
		fmt.Sprintf(`org.logo_set {"file_id": "%s"}`, up.File.ID),
		fmt.Sprintf(`org.logo_set {"file_id": "%s"}`, second.File.ID),
		fmt.Sprintf(`org.logo_removed {"file_id": "%s"}`, second.File.ID),
	}
	if got := f.audits(t, orgA); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("audit:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestUploadLimits(t *testing.T) {
	f := newFixture(t, files.TestStore(t))
	w := f.world
	orgA := w.A.Org.ID
	post := func(c *http.Cookie, body string) *httptest.ResponseRecorder {
		return authztest.Request(f.h, "POST", "/app/files", body, c)
	}
	for _, tc := range []struct{ name, body, code string }{
		{"logo over 512 KiB", logoBody(orgA, "big.png", files.LogoMaxBytes+1), "file_too_large"},
		{"gif logo", logoBody(orgA, "logo.gif", 10), "type_not_allowed"},
		{"svg logo", logoBody(orgA, "logo.svg", 10), "type_not_allowed"},
		{"pdf logo", logoBody(orgA, "logo.pdf", 10), "type_not_allowed"},
		{"no extension", logoBody(orgA, "logo", 10), "type_not_allowed"},
		{"empty size", logoBody(orgA, "logo.png", 0), "invalid_size"},
		{"blank name", logoBody(orgA, "  ", 10), "invalid_name"},
		{"control character", logoBody(orgA, "lo\ngo.png", 10), "invalid_name"},
		{"unknown purpose", `{"purpose":"exam","name":"a.png","size":1}`, "invalid_purpose"},
		{"no org", `{"purpose":"org_logo","name":"a.png","size":1}`, "invalid_org_id"},
	} {
		if rec := post(w.AdminC, tc.body); rec.Code != http.StatusBadRequest || errCode(rec) != tc.code {
			t.Errorf("%s: %d %s, want 400 %s", tc.name, rec.Code, rec.Body, tc.code)
		}
	}
	if rec := post(w.AdminC, logoBody(uuid.New(), "a.png", 1)); rec.Code != http.StatusNotFound {
		t.Errorf("unknown org: %d", rec.Code)
	}
	// Only the platform admin sets a logo.
	for _, c := range []*http.Cookie{w.ProfA, w.StudentAC} {
		if rec := post(c, logoBody(orgA, "a.png", 1)); rec.Code != http.StatusForbidden {
			t.Errorf("non-admin logo upload: %d %s", rec.Code, rec.Body)
		}
	}
	// The org's size override applies under the logo cap.
	if _, err := f.owner.Exec(context.Background(), "UPDATE orgs SET upload_max_bytes = 100 WHERE id = $1", orgA); err != nil {
		t.Fatal(err)
	}
	if rec := post(w.AdminC, logoBody(orgA, "a.png", 101)); rec.Code != http.StatusBadRequest || errCode(rec) != "file_too_large" {
		t.Errorf("over the org limit: %d %s", rec.Code, rec.Body)
	}
	if rec := post(w.AdminC, logoBody(orgA, "a.png", 100)); rec.Code != http.StatusCreated {
		t.Errorf("at the org limit: %d %s", rec.Code, rec.Body)
	}
	// The signed type holds at the bucket: an upload claiming another type is refused.
	head := png[:50] // under the org's 100 bytes
	up := f.sign(t, orgA, "a.jpg", len(head))
	if up.Upload.Headers["Content-Type"] != "image/jpeg" {
		t.Fatalf("jpg signed as %q", up.Upload.Headers["Content-Type"])
	}
	up.Upload.Headers["Content-Type"] = "text/html"
	if code := send(t, up.Upload, head); code != http.StatusForbidden {
		t.Errorf("other type: HTTP %d, want 403", code)
	}
}

// Before the R2 bucket exists (production with CHANGE_ME placeholders), the
// routes answer 503 and the rest of the app works.
func TestNotConfigured(t *testing.T) {
	f := newFixture(t, nil)
	w := f.world
	if rec := authztest.Request(f.h, "POST", "/app/files", logoBody(w.A.Org.ID, "a.png", 1), w.AdminC); rec.Code != http.StatusServiceUnavailable || errCode(rec) != "files_not_configured" {
		t.Errorf("upload: %d %s", rec.Code, rec.Body)
	}
	if rec := download(t, f.h, uuid.New(), w.ProfA); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("download: %d", rec.Code)
	}
	if rec := authztest.Request(f.h, "GET", "/app/admin/files/usage", "", w.AdminC); rec.Code != http.StatusOK {
		t.Errorf("usage: %d %s", rec.Code, rec.Body)
	}
	if rec := authztest.Request(f.h, "GET", "/app/admin/orgs/"+w.A.Org.ID.String(), "", w.AdminC); rec.Code != http.StatusOK {
		t.Errorf("org page: %d", rec.Code)
	}
}

// uploadLogo signs and uploads a logo for org (not set yet).
func (f fixture) uploadLogo(t *testing.T, org uuid.UUID) created {
	t.Helper()
	up := f.sign(t, org, "logo.png", len(png))
	if code := send(t, up.Upload, png); code != http.StatusOK {
		t.Fatalf("upload: HTTP %d", code)
	}
	return up
}

func (f fixture) setArchived(t *testing.T, org uuid.UUID, archived bool) {
	t.Helper()
	action := map[bool]string{true: "archive", false: "unarchive"}[archived]
	if rec := authztest.Request(f.h, "POST", "/app/admin/orgs/"+org.String()+"/"+action, "", f.world.AdminC); rec.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", action, rec.Code, rec.Body)
	}
}

// An archived org gets no new logo (like no new invite) until it is
// restored; its current logo can still be removed.
func TestArchivedOrgLogo(t *testing.T) {
	f := newFixture(t, files.TestStore(t))
	w := f.world
	orgA := w.A.Org.ID
	up := f.uploadLogo(t, orgA)
	f.setArchived(t, orgA, true)

	if rec := authztest.Request(f.h, "POST", "/app/files", logoBody(orgA, "b.png", 4), w.AdminC); rec.Code != http.StatusConflict || errCode(rec) != "org_archived" {
		t.Errorf("sign for an archived org: %d %s", rec.Code, rec.Body)
	}
	if rec := f.setLogo(w.AdminC, orgA, up.File.ID); rec.Code != http.StatusConflict || errCode(rec) != "org_archived" {
		t.Errorf("set on an archived org: %d %s", rec.Code, rec.Body)
	}

	f.setArchived(t, orgA, false)
	if rec := f.setLogo(w.AdminC, orgA, up.File.ID); rec.Code != http.StatusOK {
		t.Fatalf("set after restore: %d %s", rec.Code, rec.Body)
	}
	f.setArchived(t, orgA, true)
	rec := authztest.Request(f.h, "DELETE", "/app/admin/orgs/"+orgA.String()+"/logo", "", w.AdminC)
	if rec.Code != http.StatusOK || decode[orgBody](t, rec).Org.LogoFileID != nil {
		t.Errorf("remove on an archived org: %d %s", rec.Code, rec.Body)
	}
}

// Read-only impersonation (the admin acting as A's professor) sees the
// org's logo but cannot sign, set or remove one.
func TestLogoDuringImpersonation(t *testing.T) {
	f := newFixture(t, files.TestStore(t))
	w := f.world
	orgA := w.A.Org.ID
	up := f.uploadLogo(t, orgA)
	if rec := f.setLogo(w.AdminC, orgA, up.File.ID); rec.Code != http.StatusOK {
		t.Fatalf("set: %d %s", rec.Code, rec.Body)
	}

	w.EnsureImpersonation(t)
	if rec := download(t, f.h, up.File.ID, w.ImpersonatingA); rec.Code != http.StatusFound {
		t.Errorf("read during impersonation: %d %s", rec.Code, rec.Body)
	}
	if rec := authztest.Request(f.h, "POST", "/app/files", logoBody(orgA, "b.png", 4), w.ImpersonatingA); rec.Code != http.StatusForbidden ||
		errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("sign during impersonation: %d %s", rec.Code, rec.Body)
	}
	// The admin routes are not reachable as the impersonated professor at all.
	if rec := f.setLogo(w.ImpersonatingA, orgA, up.File.ID); rec.Code != http.StatusForbidden {
		t.Errorf("set during impersonation: %d %s", rec.Code, rec.Body)
	}
	if rec := authztest.Request(f.h, "DELETE", "/app/admin/orgs/"+orgA.String()+"/logo", "", w.ImpersonatingA); rec.Code != http.StatusForbidden {
		t.Errorf("remove during impersonation: %d %s", rec.Code, rec.Body)
	}
	if n := f.refCount(t, up.File.ID); n != 1 {
		t.Errorf("ref_count %d after refused writes", n)
	}
}

func TestRoutesFollowAccessRules(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	files.New(api, nil, defaults).Routes(reg)
	if n := authztest.CheckRegistry(t, mux, authztest.NewWorld(t, svc, owner), reg.Routes()); n != 3 {
		t.Fatalf("checked %d routes", n)
	}
}
