package files_test

// Logos and banners (MD-T01s, docs/specs/files.md "Logos and banners"): the
// org, course and class slots end to end on MinIO, the reads that carry
// their URLs, and the cleanup.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	imgpng "image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/invites"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
	"github.com/jadliaissam/kourassa/backend/internal/orgs"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func picture(w, h int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.NRGBA{uint8(x), uint8(y), 140, 255})
		}
	}
	return img
}

// imagePNG and imageJPEG are real images of w × h.
func imagePNG(w, h int) []byte {
	var b bytes.Buffer
	if err := imgpng.Encode(&b, picture(w, h)); err != nil {
		panic(err)
	}
	return b.Bytes()
}

func imageJPEG(w, h int) []byte {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, picture(w, h), nil); err != nil {
		panic(err)
	}
	return b.Bytes()
}

type mediaWorld struct {
	h          http.Handler
	owner, api *pgxpool.Pool
	w          *authztest.World
	fs         *files.Service
	store      files.Store
	crs        *courses.Service
	sem        uuid.UUID // a semester of org A
}

// newMedia serves the file, org, course, class, account and public lookup
// routes over MinIO, the media URLs signed on a fixed clock (one URL all
// test long, so answers compare).
func newMedia(t *testing.T) mediaWorld {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	store := files.TestStore(t)
	fs := files.New(api, store, defaults)
	now := time.Now()
	fs.SetClock(func() time.Time { return now })
	svc.WithMedia(fs)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	fs.Routes(reg)
	orgs.New(api, fs).Routes(reg)
	crs := courses.New(api).WithFiles(fs)
	crs.Routes(reg)
	classes.New(api).WithFiles(fs).Routes(reg)
	invites.New(api, invites.Config{Media: fs}).Routes(reg)
	reg.Handle("GET /app/me", authz.Self, svc.HandleMe)
	reg.Handle("GET /app/me/orgs", authz.Professor, svc.HandleMyOrgs)
	reg.Handle("POST /public/classes/lookup", authz.Public, svc.HandleJoinLookup)
	w := authztest.NewWorld(t, svc, owner)
	m := mediaWorld{h: mux, owner: owner, api: api, w: w, fs: fs, store: store, crs: crs}
	q := dbq.New(owner)
	start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
	y, err := q.CreateAcademicYear(context.Background(), dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: w.A.Org.ID, Label: "2025-2026", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
	if err != nil {
		t.Fatal(err)
	}
	s, err := q.CreateSemester(context.Background(), dbq.CreateSemesterParams{ID: db.NewID(), OrgID: w.A.Org.ID, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
	if err != nil {
		t.Fatal(err)
	}
	m.sem = s.ID
	return m
}

func (m mediaWorld) do(method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(m.h, method, path, body, c)
}

func (m mediaWorld) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := m.owner.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// signed asks for an upload (POST path with body); 201 expected.
func (m mediaWorld) signed(t *testing.T, path, body string, c *http.Cookie) created {
	t.Helper()
	rec := m.do("POST", path, body, c)
	if rec.Code != http.StatusCreated {
		t.Fatalf("sign %s: %d %s", path, rec.Code, rec.Body)
	}
	return decode[created](t, rec)
}

// upload signs at path (an entity's media route) and sends data: its file.
func (m mediaWorld) upload(t *testing.T, path, name string, data []byte, c *http.Cookie) uuid.UUID {
	t.Helper()
	up := m.signed(t, path, fmt.Sprintf(`{"name":%q,"size":%d}`, name, len(data)), c)
	if code := send(t, up.Upload, data); code != http.StatusOK {
		t.Fatalf("upload %s: HTTP %d", name, code)
	}
	return up.File.ID
}

// uploadOrg signs an org_logo / org_banner upload as the admin and sends data.
func (m mediaWorld) uploadOrg(t *testing.T, purpose string, org uuid.UUID, name string, data []byte) uuid.UUID {
	t.Helper()
	up := m.signed(t, "/app/files", fmt.Sprintf(`{"purpose":%q,"org_id":%q,"name":%q,"size":%d}`, purpose, org, name, len(data)), m.w.AdminC)
	if code := send(t, up.Upload, data); code != http.StatusOK {
		t.Fatalf("upload %s: HTTP %d", name, code)
	}
	return up.File.ID
}

func (m mediaWorld) set(path string, file uuid.UUID, c *http.Cookie) *httptest.ResponseRecorder {
	return m.do("PUT", path, fmt.Sprintf(`{"file_id":%q}`, file), c)
}

func (m mediaWorld) refCount(t *testing.T, id uuid.UUID) int {
	t.Helper()
	var n int
	if err := m.owner.QueryRow(context.Background(), "SELECT ref_count FROM files WHERE id = $1", id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (m mediaWorld) fileRow(id uuid.UUID) bool {
	var n int
	_ = m.owner.QueryRow(context.Background(), "SELECT count(*) FROM files WHERE id = $1", id).Scan(&n)
	return n == 1
}

// auditMeta lists action and meta of the audit rows about target, in order.
func (m mediaWorld) auditMeta(t *testing.T, target uuid.UUID, prefix string) []string {
	t.Helper()
	rows, err := m.owner.Query(context.Background(), `SELECT action || ' ' || meta::text FROM audit_log
		WHERE target_id = $1 AND action LIKE $2 ORDER BY at, id`, target, prefix+"%")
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

// runDeleteJobs runs the queued files.delete_object jobs: their keys.
func (m mediaWorld) runDeleteJobs(t *testing.T) []string {
	t.Helper()
	ctx := context.Background()
	rows, err := m.owner.Query(ctx, `DELETE FROM jobs WHERE kind = $1 RETURNING id, payload`, files.KindDeleteObject)
	if err != nil {
		t.Fatal(err)
	}
	var js []jobs.Job
	for rows.Next() {
		var j jobs.Job
		_ = rows.Scan(&j.ID, &j.Payload)
		js = append(js, j)
	}
	rows.Close()
	h := files.DeleteObjectHandler(m.store, m.api)
	var keys []string
	for _, j := range js {
		var p files.DeleteObjectPayload
		_ = json.Unmarshal(j.Payload, &p)
		keys = append(keys, p.Key)
		if err := h(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	return keys
}

// fetchBody GETs a media URL's bytes.
func fetchBody(t *testing.T, u *string) []byte {
	t.Helper()
	if u == nil {
		t.Fatal("no URL")
	}
	resp, err := http.Get(*u)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return b
}

// fetch GETs a media URL from the bucket.
func fetch(t *testing.T, u *string) (int, string, string) {
	t.Helper()
	if u == nil {
		t.Fatal("no URL")
	}
	resp, err := http.Get(*u)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	return resp.StatusCode, resp.Header.Get("Content-Type"), resp.Header.Get("Cache-Control")
}

func same(a, b *string) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }

func str(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

// TestOrgMedia: the org banner beside the logo (the logo's rules), the
// decode check on both, and the reads that show them (the admin's org, the
// account, the org switcher, the invite page).
func TestOrgMedia(t *testing.T) {
	m := newMedia(t)
	w := m.w
	orgA := w.A.Org.ID
	base := "/app/admin/orgs/" + orgA.String()

	// Only the admin signs; the banner's own size cap.
	for _, c := range []*http.Cookie{w.ProfA, w.StudentAC} {
		if rec := m.do("POST", "/app/files", fmt.Sprintf(`{"purpose":"org_banner","org_id":%q,"name":"b.jpg","size":10}`, orgA), c); rec.Code != http.StatusForbidden {
			t.Errorf("non-admin banner upload: %d %s", rec.Code, rec.Body)
		}
	}
	if rec := m.do("POST", "/app/files", fmt.Sprintf(`{"purpose":"org_banner","org_id":%q,"name":"b.jpg","size":%d}`, orgA, files.BannerMaxBytes+1), w.AdminC); rec.Code != http.StatusBadRequest || errCode(rec) != "file_too_large" {
		t.Errorf("banner over 1 MiB: %d %s", rec.Code, rec.Body)
	}

	// Refusals at set: a wrong ratio, the other slot's file, bytes that are
	// not an image of their extension.
	wide := m.uploadOrg(t, files.PurposeOrgBanner, orgA, "wide.png", imagePNG(1000, 500))
	if rec := m.set(base+"/banner", wide, w.AdminC); rec.Code != http.StatusBadRequest || errCode(rec) != "image_dimensions" {
		t.Errorf("2:1 banner: %d %s", rec.Code, rec.Body)
	}
	banner := m.uploadOrg(t, files.PurposeOrgBanner, orgA, "banner.jpg", imageJPEG(1500, 500))
	if rec := m.set(base+"/logo", banner, w.AdminC); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_file_id" {
		t.Errorf("a banner as the logo: %d %s", rec.Code, rec.Body)
	}
	html := m.uploadOrg(t, files.PurposeOrgLogo, orgA, "x.png", []byte("<!doctype html><script>alert(1)</script>"))
	if rec := m.set(base+"/logo", html, w.AdminC); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_image" {
		t.Errorf("html named .png: %d %s", rec.Code, rec.Body)
	}
	if n := m.refCount(t, html); n != 0 {
		t.Errorf("refused file referenced: %d", n)
	}

	rec := m.set(base+"/banner", banner, w.AdminC)
	if rec.Code != http.StatusOK {
		t.Fatalf("set banner: %d %s", rec.Code, rec.Body)
	}
	org := decode[orgBody](t, rec).Org
	if org.BannerFileID == nil || *org.BannerFileID != banner || org.BannerURL == nil || org.LogoURL != nil ||
		!strings.Contains(*org.BannerURL, "response-cache-control=private%2C%20max-age%3D3600") || !strings.Contains(*org.BannerURL, "X-Amz-Expires=7200") {
		t.Fatalf("org after banner: %+v %s", org, str(org.BannerURL))
	}
	if code, ct, cc := fetch(t, org.BannerURL); code != http.StatusOK || ct != "image/jpeg" || cc != files.MediaCacheControl {
		t.Errorf("banner fetch: %d %q %q", code, ct, cc)
	}
	if rec := m.set(base+"/banner", banner, w.AdminC); rec.Code != http.StatusOK || m.refCount(t, banner) != 1 {
		t.Errorf("set again: %d, ref_count %d", rec.Code, m.refCount(t, banner))
	}
	logo := m.uploadOrg(t, files.PurposeOrgLogo, orgA, "logo.png", imagePNG(64, 64))
	rec = m.set(base+"/logo", logo, w.AdminC)
	if rec.Code != http.StatusOK {
		t.Fatalf("set logo: %d %s", rec.Code, rec.Body)
	}
	org = decode[orgBody](t, rec).Org

	// The reads.
	var list struct{ Orgs []orgs.View }
	_ = json.Unmarshal(m.do("GET", "/app/admin/orgs", "", w.AdminC).Body.Bytes(), &list)
	for _, o := range list.Orgs {
		if o.ID == orgA && (!same(o.LogoURL, org.LogoURL) || !same(o.BannerURL, org.BannerURL)) {
			t.Errorf("admin list: %+v", o)
		}
	}
	type account struct {
		Account struct {
			LogoURL   *string `json:"active_org_logo_url"`
			BannerURL *string `json:"active_org_banner_url"`
		}
	}
	for name, c := range map[string]*http.Cookie{"professor": w.ProfA, "student": w.StudentAC} {
		a := decode[account](t, m.do("GET", "/app/me", "", c)).Account
		if !same(a.LogoURL, org.LogoURL) || !same(a.BannerURL, org.BannerURL) {
			t.Errorf("%s /app/me: %s %s", name, str(a.LogoURL), str(a.BannerURL))
		}
	}
	if a := decode[account](t, m.do("GET", "/app/me", "", w.ProfB)).Account; a.LogoURL != nil || a.BannerURL != nil {
		t.Errorf("org B's account sees media: %+v", a)
	}
	my := decode[struct {
		Orgs []struct {
			ID      uuid.UUID
			LogoURL *string `json:"logo_url"`
		}
	}](t, m.do("GET", "/app/me/orgs", "", w.ProfA))
	if len(my.Orgs) != 1 || !same(my.Orgs[0].LogoURL, org.LogoURL) {
		t.Errorf("/app/me/orgs: %+v", my)
	}
	token := "invite-token-for-the-media-test"
	sum := sha256.Sum256([]byte(token))
	m.exec(t, `INSERT INTO invites (id, org_id, email, locale, token_hash, expires_at, invited_by) VALUES ($1, $2, 'new@prof.test', 'fr', $3, now() + interval '1 day', $4)`,
		uuid.New(), orgA, sum[:], w.Admin.ID)
	inv := decode[struct {
		Invite struct {
			LogoURL   *string `json:"org_logo_url"`
			BannerURL *string `json:"org_banner_url"`
		}
	}](t, m.do("POST", "/public/invites/lookup", fmt.Sprintf(`{"token":%q}`, token), nil)).Invite
	if !same(inv.LogoURL, org.LogoURL) || !same(inv.BannerURL, org.BannerURL) {
		t.Errorf("invite lookup: %s %s", str(inv.LogoURL), str(inv.BannerURL))
	}

	// Replace: the old banner loses its reference.
	banner2 := m.uploadOrg(t, files.PurposeOrgBanner, orgA, "banner2.png", imagePNG(1200, 400))
	if rec := m.set(base+"/banner", banner2, w.AdminC); rec.Code != http.StatusOK || m.refCount(t, banner) != 0 || m.refCount(t, banner2) != 1 {
		t.Errorf("replace: %d %s", rec.Code, rec.Body)
	}
	// Archived: no new banner (nor upload), removal allowed and idempotent.
	if rec := m.do("POST", base+"/archive", "", w.AdminC); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if rec := m.set(base+"/banner", banner, w.AdminC); rec.Code != http.StatusConflict || errCode(rec) != "org_archived" {
		t.Errorf("set on an archived org: %d %s", rec.Code, rec.Body)
	}
	if rec := m.do("POST", "/app/files", fmt.Sprintf(`{"purpose":"org_banner","org_id":%q,"name":"b.jpg","size":10}`, orgA), w.AdminC); rec.Code != http.StatusConflict {
		t.Errorf("sign on an archived org: %d %s", rec.Code, rec.Body)
	}
	for range 2 {
		rec := m.do("DELETE", base+"/banner", "", w.AdminC)
		if o := decode[orgBody](t, rec).Org; rec.Code != http.StatusOK || o.BannerFileID != nil || o.BannerURL != nil || o.LogoURL == nil {
			t.Errorf("remove on an archived org: %d %s", rec.Code, rec.Body)
		}
	}
	if n := m.refCount(t, banner2); n != 0 {
		t.Errorf("removed banner ref_count %d", n)
	}
	// Impersonation reaches no admin route.
	w.EnsureImpersonation(t)
	if rec := m.do("DELETE", base+"/logo", "", w.ImpersonatingA); rec.Code != http.StatusForbidden {
		t.Errorf("remove during impersonation: %d", rec.Code)
	}
	want := []string{
		fmt.Sprintf(`org.banner_set {"file_id": "%s"}`, banner),
		fmt.Sprintf(`org.banner_set {"file_id": "%s"}`, banner2),
		fmt.Sprintf(`org.banner_removed {"file_id": "%s"}`, banner2),
	}
	if got := m.auditMeta(t, orgA, "org.banner"); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("audit:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

type courseBody struct {
	Course courses.View `json:"course"`
}

type classBody struct {
	Class classes.View `json:"class"`
}

// newCourse creates a course as c.
func (m mediaWorld) newCourse(t *testing.T, c *http.Cookie, title string) uuid.UUID {
	t.Helper()
	rec := m.do("POST", "/app/courses", fmt.Sprintf(`{"title":%q,"description":"","language":"fr"}`, title), c)
	if rec.Code != http.StatusCreated {
		t.Fatalf("course: %d %s", rec.Code, rec.Body)
	}
	return decode[courseBody](t, rec).Course.ID
}

// TestCourseMedia: the course's logo and banner, the owner's only; the
// refusals; replace and remove delete the professor file and its object at
// once; an abandoned upload goes with the hourly cleanup.
func TestCourseMedia(t *testing.T) {
	m := newMedia(t)
	w := m.w
	ctx := context.Background()
	course := m.newCourse(t, w.ProfA, "Algèbre")
	base := "/app/courses/" + course.String() + "/media/"

	// Sign refusals.
	for _, tc := range []struct {
		slot, name string
		size       int
		code       string
	}{
		{"logo", "logo.svg", 10, "type_not_allowed"},
		{"logo", "logo.gif", 10, "type_not_allowed"},
		{"logo", "logo.png", files.LogoMaxBytes + 1, "file_too_large"},
		{"banner", "banner.jpg", files.BannerMaxBytes + 1, "file_too_large"},
		{"logo", "logo.png", 0, "invalid_size"},
	} {
		if rec := m.do("POST", base+tc.slot+"/upload", fmt.Sprintf(`{"name":%q,"size":%d}`, tc.name, tc.size), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != tc.code {
			t.Errorf("%s %s: %d %s, want %s", tc.slot, tc.name, rec.Code, rec.Body, tc.code)
		}
	}
	if rec := m.do("POST", base+"icon/upload", `{"name":"a.png","size":10}`, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("unknown slot: %d", rec.Code)
	}
	// Who may: another professor 404, a student and the admin 403,
	// impersonation reads only.
	body := `{"name":"a.png","size":10}`
	if rec := m.do("POST", base+"logo/upload", body, w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("other professor: %d", rec.Code)
	}
	for name, c := range map[string]*http.Cookie{"student": w.StudentAC, "admin": w.AdminC} {
		if rec := m.do("POST", base+"logo/upload", body, c); rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	w.EnsureImpersonation(t)
	if rec := m.do("POST", base+"logo/upload", body, w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation sign: %d %s", rec.Code, rec.Body)
	}

	// Not uploaded yet; then a mismatched object.
	up := m.signed(t, base+"logo/upload", fmt.Sprintf(`{"name":"logo.png","size":%d}`, len(png)), w.ProfA)
	if rec := m.set(base+"logo", up.File.ID, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "upload_missing" {
		t.Errorf("set before upload: %d %s", rec.Code, rec.Body)
	}
	other := append(append([]byte(nil), png...), 0)
	p := m.store.PresignPut(files.MediaUploadKey(files.ProfessorObjectKey(w.A.Professor.ID, up.File.ID)), int64(len(other)), "image/png", time.Minute)
	if code := send(t, p, other); code != http.StatusOK {
		t.Fatalf("mismatched put: %d", code)
	}
	if rec := m.set(base+"logo", up.File.ID, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "upload_mismatch" {
		t.Errorf("mismatched upload: %d %s", rec.Code, rec.Body)
	}

	// The logo's upload, kept to send again after the set.
	logoBytes := imagePNG(64, 64)
	logoUp := m.signed(t, base+"logo/upload", fmt.Sprintf(`{"name":"logo.png","size":%d}`, len(logoBytes)), w.ProfA)
	if code := send(t, logoUp.Upload, logoBytes); code != http.StatusOK {
		t.Fatalf("upload: %d", code)
	}
	logo := logoUp.File.ID
	if rec := m.set(base+"banner", logo, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_file_id" {
		t.Errorf("a logo as the banner: %d %s", rec.Code, rec.Body)
	}
	html := m.upload(t, base+"logo/upload", "x.png", []byte("<html>not an image</html>"), w.ProfA)
	if rec := m.set(base+"logo", html, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_image" {
		t.Errorf("html named .png: %d %s", rec.Code, rec.Body)
	}
	// Another professor's own upload is not a file of this course's owner.
	courseB := m.newCourse(t, w.ProfB, "Physique")
	foreign := m.upload(t, "/app/courses/"+courseB.String()+"/media/logo/upload", "logo.png", imagePNG(64, 64), w.ProfB)
	if rec := m.set(base+"logo", foreign, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_file_id" {
		t.Errorf("another professor's file: %d %s", rec.Code, rec.Body)
	}
	for name, c := range map[string]*http.Cookie{"impersonation": w.ImpersonatingA, "other professor": w.ProfB} {
		if rec := m.set(base+"logo", logo, c); rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
			t.Errorf("%s set: %d", name, rec.Code)
		}
	}

	rec := m.set(base+"logo", logo, w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("set logo: %d %s", rec.Code, rec.Body)
	}
	v := decode[courseBody](t, rec).Course
	if v.LogoURL == nil || v.BannerURL != nil || v.Access != courses.RoleOwner || v.SyllabusMD == nil {
		t.Fatalf("course after logo: %s", rec.Body)
	}
	if code, ct, cc := fetch(t, v.LogoURL); code != http.StatusOK || ct != "image/png" || cc != files.MediaCacheControl {
		t.Errorf("logo fetch: %d %q %q", code, ct, cc)
	}
	// The slot shows the server's checked copy at the file's own key: the
	// upload key's object goes with a job, and sending other bytes with the
	// still-valid presigned PUT changes nothing that is shown.
	if keys := m.runDeleteJobs(t); len(keys) != 1 || keys[0] != files.MediaUploadKey(files.ProfessorObjectKey(w.A.Professor.ID, logo)) {
		t.Errorf("upload key not removed: %v", keys)
	}
	forged := append([]byte(nil), logoBytes...)
	copy(forged[len(forged)-30:], "<script>alert(1)</script>....")
	if code := send(t, logoUp.Upload, forged); code != http.StatusOK {
		t.Fatalf("re-PUT: HTTP %d", code)
	}
	if b := fetchBody(t, v.LogoURL); !bytes.Equal(b, logoBytes) {
		t.Error("the re-PUT changed the served logo")
	}
	if b := fetchBody(t, decode[courseBody](t, m.do("GET", "/app/courses/"+course.String(), "", w.ProfA)).Course.LogoURL); !bytes.Equal(b, logoBytes) {
		t.Error("the re-PUT changed the logo read again")
	}
	list := decode[struct{ Courses []courses.View }](t, m.do("GET", "/app/courses", "", w.ProfA))
	if len(list.Courses) != 1 || !same(list.Courses[0].LogoURL, v.LogoURL) {
		t.Errorf("list: %+v", list)
	}
	got := decode[courseBody](t, m.do("GET", "/app/courses/"+course.String(), "", w.ImpersonatingA)).Course
	if !same(got.LogoURL, v.LogoURL) {
		t.Errorf("impersonation read: %s", str(got.LogoURL))
	}

	// A collaborator (B joins A's org, the course shared for reading) sees
	// the media and cannot change them.
	m.exec(t, `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, w.A.Org.ID, w.B.Professor.ID)
	m.exec(t, `INSERT INTO course_collaborators (course_id, owner_id, professor_id, role, created_by) VALUES ($1, $2, $3, 'edit', $2)`,
		course, w.A.Professor.ID, w.B.Professor.ID)
	shared := decode[struct{ Courses []courses.View }](t, m.do("GET", "/app/courses?shared=1", "", w.ProfB))
	if len(shared.Courses) != 1 || !same(shared.Courses[0].LogoURL, v.LogoURL) {
		t.Errorf("shared list: %+v", shared)
	}
	if got := decode[courseBody](t, m.do("GET", "/app/courses/"+course.String(), "", w.ProfB)).Course; !same(got.LogoURL, v.LogoURL) {
		t.Errorf("collaborator read: %s", str(got.LogoURL))
	}
	for _, r := range []*httptest.ResponseRecorder{
		m.do("POST", base+"logo/upload", body, w.ProfB),
		m.set(base+"logo", logo, w.ProfB),
		m.do("DELETE", base+"logo", "", w.ProfB),
	} {
		if r.Code != http.StatusForbidden || errCode(r) != authz.CodeForbidden {
			t.Errorf("collaborator write: %d %s", r.Code, r.Body)
		}
	}

	// Replace: the old logo's row goes at once and its object with the job.
	logo2 := m.upload(t, base+"logo/upload", "logo2.png", imagePNG(128, 96), w.ProfA)
	if rec := m.set(base+"logo", logo2, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("replace: %d %s", rec.Code, rec.Body)
	}
	if m.fileRow(logo) || m.refCount(t, logo2) != 1 {
		t.Errorf("after replace: old row %v, new ref %d", m.fileRow(logo), m.refCount(t, logo2))
	}
	oldKey := files.ProfessorObjectKey(w.A.Professor.ID, logo)
	if keys := m.runDeleteJobs(t); !slices.Contains(keys, oldKey) || len(keys) != 2 {
		t.Errorf("delete jobs %v", keys)
	}
	if _, err := m.store.Stat(ctx, oldKey); !errors.Is(err, files.ErrNotFound) {
		t.Errorf("old logo still in the bucket: %v", err)
	}
	banner := m.upload(t, base+"banner/upload", "banner.jpg", imageJPEG(1500, 500), w.ProfA)
	if rec := m.set(base+"banner", banner, w.ProfA); rec.Code != http.StatusOK || decode[courseBody](t, rec).Course.BannerURL == nil {
		t.Fatalf("banner: %d %s", rec.Code, rec.Body)
	}
	// Remove: idempotent, the row and the object go.
	for range 2 {
		rec := m.do("DELETE", base+"logo", "", w.ProfA)
		if c := decode[courseBody](t, rec).Course; rec.Code != http.StatusOK || c.LogoURL != nil || c.BannerURL == nil {
			t.Errorf("remove: %d %s", rec.Code, rec.Body)
		}
	}
	if m.fileRow(logo2) {
		t.Error("removed logo row kept")
	}
	if keys := m.runDeleteJobs(t); !slices.Contains(keys, files.ProfessorObjectKey(w.A.Professor.ID, logo2)) {
		t.Errorf("delete jobs after remove %v", keys)
	}
	want := []string{
		fmt.Sprintf(`course.media_set {"slot": "logo", "file_id": "%s"}`, logo),
		fmt.Sprintf(`course.media_set {"slot": "logo", "file_id": "%s"}`, logo2),
		fmt.Sprintf(`course.media_set {"slot": "banner", "file_id": "%s"}`, banner),
		fmt.Sprintf(`course.media_removed {"slot": "logo", "file_id": "%s"}`, logo2),
	}
	if got := m.auditMeta(t, course, "course.media"); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("audit:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// An upload signed and never set, a day old, goes with the cleanup; the
	// banner in use stays, whatever its age.
	abandoned := m.signed(t, base+"banner/upload", `{"name":"b.png","size":10}`, w.ProfA).File.ID
	m.exec(t, `UPDATE files SET created_at = now() - interval '25 hours' WHERE id = ANY($1)`, []uuid.UUID{abandoned, banner, html, up.File.ID})
	if err := m.crs.CleanOrphanFiles(ctx); err != nil {
		t.Fatal(err)
	}
	if m.fileRow(abandoned) || m.fileRow(html) || m.fileRow(up.File.ID) || !m.fileRow(banner) {
		t.Errorf("cleanup: abandoned %v, html %v, mismatched %v, banner %v", m.fileRow(abandoned), m.fileRow(html), m.fileRow(up.File.ID), m.fileRow(banner))
	}
	var n int
	_ = m.owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'course.upload_abandoned' AND target_id = ANY($1)`, []uuid.UUID{abandoned, html, up.File.ID}).Scan(&n)
	if n != 3 {
		t.Errorf("abandoned audits: %d", n)
	}
}

// newClass creates a class of course as c: its id and join code.
func (m mediaWorld) newClass(t *testing.T, c *http.Cookie, course uuid.UUID) (uuid.UUID, string) {
	t.Helper()
	rec := m.do("POST", "/app/classes", fmt.Sprintf(`{"title":"L1 Maths","course_id":%q,"semester_id":%q}`, course, m.sem), c)
	if rec.Code != http.StatusCreated {
		t.Fatalf("class: %d %s", rec.Code, rec.Body)
	}
	v := decode[classBody](t, rec).Class
	return v.ID, v.JoinCode
}

type myClass struct {
	ClassID uuid.UUID    `json:"class_id"`
	Media   *files.Media `json:"media"`
}

// TestClassMedia: the class's slots, the fallback to the course in the
// professor's and the student's reads, the public join lookup, read-only
// classes, and the cleanup of replaced and purged media.
func TestClassMedia(t *testing.T) {
	m := newMedia(t)
	w := m.w
	ctx := context.Background()
	orgA := w.A.Org.ID
	course := m.newCourse(t, w.ProfA, "Algèbre")
	class, code := m.newClass(t, w.ProfA, course)
	cbase := "/app/courses/" + course.String() + "/media/"
	base := "/app/classes/" + class.String() + "/media/"

	// Nothing set: no media anywhere.
	v := decode[classBody](t, m.do("GET", "/app/classes/"+class.String(), "", w.ProfA)).Class
	if v.LogoURL != nil || v.BannerURL != nil || v.Media != (files.Media{}) {
		t.Fatalf("empty class media: %+v", v.Media)
	}

	// The course's logo and banner.
	courseLogo := m.upload(t, cbase+"logo/upload", "logo.png", imagePNG(64, 64), w.ProfA)
	courseBanner := m.upload(t, cbase+"banner/upload", "banner.jpg", imageJPEG(1200, 400), w.ProfA)
	for slot, id := range map[string]uuid.UUID{"logo": courseLogo, "banner": courseBanner} {
		if rec := m.set(cbase+slot, id, w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("course %s: %d %s", slot, rec.Code, rec.Body)
		}
	}
	cv := decode[courseBody](t, m.do("GET", "/app/courses/"+course.String(), "", w.ProfA)).Course

	// Who may sign: another org's professor 404, a student 403,
	// impersonation read-only.
	body := `{"name":"b.png","size":10}`
	if rec := m.do("POST", base+"banner/upload", body, w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("other professor: %d", rec.Code)
	}
	if rec := m.do("POST", base+"banner/upload", body, w.StudentAC); rec.Code != http.StatusForbidden {
		t.Errorf("student: %d", rec.Code)
	}
	w.EnsureImpersonation(t)
	if rec := m.do("POST", base+"banner/upload", body, w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation: %d %s", rec.Code, rec.Body)
	}
	if rec := m.do("POST", "/app/classes/"+class.String()+"/media/icon/upload", body, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("unknown slot: %d", rec.Code)
	}

	banner := m.upload(t, base+"banner/upload", "banner.png", imagePNG(1500, 500), w.ProfA)
	if rec := m.set(base+"logo", banner, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_file_id" {
		t.Errorf("a banner as the logo: %d %s", rec.Code, rec.Body)
	}
	// An org file of another purpose (the org's own banner) is not a class's.
	orgBanner := m.uploadOrg(t, files.PurposeOrgBanner, orgA, "org.jpg", imageJPEG(1500, 500))
	if rec := m.set(base+"banner", orgBanner, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_file_id" {
		t.Errorf("the org's banner as the class's: %d %s", rec.Code, rec.Body)
	}
	rec := m.set(base+"banner", banner, w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("set banner: %d %s", rec.Code, rec.Body)
	}
	v = decode[classBody](t, rec).Class
	if v.BannerURL == nil || v.LogoURL != nil || !same(v.Media.BannerURL, v.BannerURL) || str(v.Media.BannerFrom) != "class" ||
		!same(v.Media.LogoURL, cv.LogoURL) || str(v.Media.LogoFrom) != "course" {
		t.Fatalf("class media: %s", rec.Body)
	}
	if code, ct, cc := fetch(t, v.BannerURL); code != http.StatusOK || ct != "image/png" || cc != files.MediaCacheControl {
		t.Errorf("banner fetch: %d %q %q", code, ct, cc)
	}
	list := decode[struct{ Classes []classes.View }](t, m.do("GET", "/app/classes", "", w.ProfA))
	if len(list.Classes) != 1 || !same(list.Classes[0].Media.LogoURL, v.Media.LogoURL) || !same(list.Classes[0].Media.BannerURL, v.Media.BannerURL) || !same(list.Classes[0].BannerURL, v.BannerURL) {
		t.Errorf("class list media: %+v", list.Classes)
	}

	// The student's reads: pending and active see the media; rejected and
	// removed do not, nor another org's student or an outsider.
	member := uuid.New()
	m.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'pending')`, member, orgA, class, w.StudentA.ID)
	for _, status := range []string{"pending", "active"} {
		m.exec(t, `UPDATE class_members SET status = $2 WHERE id = $1`, member, status)
		mine := decode[struct{ Classes []myClass }](t, m.do("GET", "/app/me/classes", "", w.StudentAC))
		one := decode[struct{ Class myClass }](t, m.do("GET", "/app/me/classes/"+class.String(), "", w.StudentAC))
		for _, c := range []myClass{one.Class, func() myClass {
			if len(mine.Classes) == 1 {
				return mine.Classes[0]
			}
			return myClass{}
		}()} {
			if c.Media == nil || !same(c.Media.BannerURL, v.BannerURL) || str(c.Media.BannerFrom) != "class" ||
				!same(c.Media.LogoURL, cv.LogoURL) || str(c.Media.LogoFrom) != "course" {
				t.Errorf("%s student media: %+v", status, c.Media)
			}
		}
	}
	studentB, err := dbq.New(m.owner).CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &w.B.Org.ID, Email: "b@world-b.test", DisplayName: "B"})
	if err != nil {
		t.Fatal(err)
	}
	definer := func(org, account uuid.UUID) int {
		var n int
		err := db.InTx(ctx, m.api, db.Scope{OrgID: org, AccountID: account, Role: db.RoleStudent, ReadOnly: true}, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM app_member_class_media($1, $2)`, org, account).Scan(&n)
		})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := definer(orgA, w.StudentA.ID); n != 1 {
		t.Errorf("definer for an active member: %d rows", n)
	}
	for _, status := range []string{"rejected", "removed"} {
		m.exec(t, `UPDATE class_members SET status = $2 WHERE id = $1`, member, status)
		if rec := m.do("GET", "/app/me/classes/"+class.String(), "", w.StudentAC); rec.Code != http.StatusNotFound {
			t.Errorf("%s student reads the class: %d", status, rec.Code)
		}
		if n := definer(orgA, w.StudentA.ID); n != 0 {
			t.Errorf("definer for a %s member: %d rows", status, n)
		}
	}
	if definer(orgA, studentB.ID) != 0 || definer(w.B.Org.ID, studentB.ID) != 0 || definer(w.B.Org.ID, w.StudentA.ID) != 0 || definer(orgA, uuid.New()) != 0 {
		t.Error("the definer answers outside the account's memberships")
	}
	m.exec(t, `UPDATE class_members SET status = 'active' WHERE id = $1`, member)

	// The public join lookup: the org's logo; the banner class → course → org.
	orgLogo := m.uploadOrg(t, files.PurposeOrgLogo, orgA, "logo.png", imagePNG(96, 96))
	for slot, id := range map[string]uuid.UUID{"logo": orgLogo, "banner": orgBanner} {
		if rec := m.set("/app/admin/orgs/"+orgA.String()+"/"+slot, id, w.AdminC); rec.Code != http.StatusOK {
			t.Fatalf("org %s: %d %s", slot, rec.Code, rec.Body)
		}
	}
	org := decode[orgBody](t, m.do("GET", "/app/admin/orgs/"+orgA.String(), "", w.AdminC)).Org
	type lookup struct {
		Class struct {
			Title     string  `json:"class_title"`
			LogoURL   *string `json:"org_logo_url"`
			BannerURL *string `json:"banner_url"`
		}
	}
	look := func() lookup {
		return decode[lookup](t, m.do("POST", "/public/classes/lookup", fmt.Sprintf(`{"code":%q}`, code), nil))
	}
	if l := look(); !same(l.Class.LogoURL, org.LogoURL) || !same(l.Class.BannerURL, v.BannerURL) {
		t.Errorf("lookup with the class banner: %+v", l)
	}
	if rec := m.do("DELETE", base+"banner", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if l := look(); !same(l.Class.BannerURL, cv.BannerURL) {
		t.Errorf("lookup with the course banner: %s", str(l.Class.BannerURL))
	}
	if rec := m.do("DELETE", cbase+"banner", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if l := look(); !same(l.Class.BannerURL, org.BannerURL) {
		t.Errorf("lookup with the org banner: %s", str(l.Class.BannerURL))
	}
	// Inside the app a class never takes the org's banner.
	if v := decode[classBody](t, m.do("GET", "/app/classes/"+class.String(), "", w.ProfA)).Class; v.Media.BannerURL != nil || v.Media.BannerFrom != nil {
		t.Errorf("class fell back to the org banner: %+v", v.Media)
	}
	m.exec(t, `UPDATE classes SET join_enabled = false WHERE id = $1`, class)
	if rec := m.do("POST", "/public/classes/lookup", fmt.Sprintf(`{"code":%q}`, code), nil); rec.Code != http.StatusNotFound {
		t.Errorf("lookup with joining closed: %d %s", rec.Code, rec.Body)
	}
	m.exec(t, `UPDATE classes SET join_enabled = true WHERE id = $1`, class)

	// Replace: the replaced banner is swept a day later, the current kept.
	b1 := m.upload(t, base+"banner/upload", "b1.png", imagePNG(900, 300), w.ProfA)
	b2 := m.upload(t, base+"banner/upload", "b2.png", imagePNG(1200, 400), w.ProfA)
	logo := m.upload(t, base+"logo/upload", "logo.png", imagePNG(64, 64), w.ProfA)
	for _, x := range []struct {
		slot string
		id   uuid.UUID
	}{{"banner", b1}, {"banner", b2}, {"logo", logo}} {
		if rec := m.set(base+x.slot, x.id, w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("set %s: %d %s", x.slot, rec.Code, rec.Body)
		}
	}
	if m.refCount(t, banner) != 0 || m.refCount(t, b1) != 0 || m.refCount(t, b2) != 1 {
		t.Errorf("ref counts: %d %d %d", m.refCount(t, banner), m.refCount(t, b1), m.refCount(t, b2))
	}
	m.exec(t, `UPDATE files SET created_at = now() - interval '25 hours' WHERE id = ANY($1)`, []uuid.UUID{banner, b1, b2, logo})
	if err := m.fs.CleanUnreferenced(ctx); err != nil {
		t.Fatal(err)
	}
	if m.fileRow(banner) || m.fileRow(b1) || !m.fileRow(b2) || !m.fileRow(logo) || !m.fileRow(orgBanner) || !m.fileRow(orgLogo) {
		t.Errorf("sweep: replaced %v %v, current %v %v, org %v %v", m.fileRow(banner), m.fileRow(b1), m.fileRow(b2), m.fileRow(logo), m.fileRow(orgBanner), m.fileRow(orgLogo))
	}
	_ = m.runDeleteJobs(t)

	// Read-only (archived): no upload, no set; removal allowed.
	if rec := m.do("POST", "/app/classes/"+class.String()+"/archive", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if rec := m.do("POST", base+"banner/upload", body, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("sign on a read-only class: %d %s", rec.Code, rec.Body)
	}
	if rec := m.set(base+"banner", b1, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("set on a read-only class: %d %s", rec.Code, rec.Body)
	}
	for range 2 {
		rec := m.do("DELETE", base+"banner", "", w.ProfA)
		if c := decode[classBody](t, rec).Class; rec.Code != http.StatusOK || c.BannerURL != nil || c.LogoURL == nil {
			t.Errorf("remove on a read-only class: %d %s", rec.Code, rec.Body)
		}
	}
	want := []string{
		fmt.Sprintf(`class.media_set {"slot": "banner", "file_id": "%s"}`, banner),
		fmt.Sprintf(`class.media_removed {"slot": "banner", "file_id": "%s"}`, banner),
		fmt.Sprintf(`class.media_set {"slot": "banner", "file_id": "%s"}`, b1),
		fmt.Sprintf(`class.media_set {"slot": "banner", "file_id": "%s"}`, b2),
		fmt.Sprintf(`class.media_set {"slot": "logo", "file_id": "%s"}`, logo),
		fmt.Sprintf(`class.media_removed {"slot": "banner", "file_id": "%s"}`, b2),
	}
	if got := m.auditMeta(t, class, "class.media"); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("audit:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// The purge deletes the class: its logo is unreferenced and swept.
	m.exec(t, `UPDATE classes SET purge_at = now() - interval '1 day', purge_notice_at = now() - interval '31 days', archived_at = now() - interval '40 days' WHERE id = $1`, class)
	var purged bool
	if err := m.owner.QueryRow(ctx, `SELECT bool_or(purged) FROM app_purge_class($1, $2)`, class, orgA).Scan(&purged); err != nil || !purged {
		t.Fatalf("purge: %v %v", purged, err)
	}
	if err := m.fs.CleanUnreferenced(ctx); err != nil {
		t.Fatal(err)
	}
	if m.fileRow(logo) || m.fileRow(b2) {
		t.Errorf("purged class's media kept: logo %v banner %v", m.fileRow(logo), m.fileRow(b2))
	}
}

// semStart is the start of the test semesters.
func (mediaWorld) semStart() time.Time { return time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC) }

// TestMediaCheckedCopySwept: a set that checked the upload (CheckMedia wrote
// the checked copy at the file's own key) and was then refused leaves the row
// at its upload key; when the row goes (the org sweep, the course cleanup of
// an abandoned upload), both objects leave the bucket.
func TestMediaCheckedCopySwept(t *testing.T) {
	m := newMedia(t)
	w := m.w
	ctx := context.Background()
	orgA := w.A.Org.ID
	course := m.newCourse(t, w.ProfA, "Analyse")
	orgLogo := m.uploadOrg(t, files.PurposeOrgLogo, orgA, "logo.png", imagePNG(64, 64))
	courseLogo := m.upload(t, "/app/courses/"+course.String()+"/media/logo/upload", "logo.png", imagePNG(64, 64), w.ProfA)
	own := map[uuid.UUID]string{orgLogo: files.OrgObjectKey(orgA, orgLogo), courseLogo: files.ProfessorObjectKey(w.A.Professor.ID, courseLogo)}
	for id, key := range own {
		f, err := dbq.New(m.owner).GetFile(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if err := m.fs.CheckMedia(ctx, f); err != nil { // the set's check; its transaction then refused
			t.Fatal(err)
		}
		for _, k := range []string{key, files.MediaUploadKey(key)} {
			if _, err := m.store.Stat(ctx, k); err != nil {
				t.Fatalf("%s before the sweep: %v", k, err)
			}
		}
	}
	m.exec(t, `UPDATE files SET created_at = now() - interval '25 hours' WHERE id = ANY($1)`, []uuid.UUID{orgLogo, courseLogo})
	if err := m.fs.CleanUnreferenced(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.crs.CleanOrphanFiles(ctx); err != nil {
		t.Fatal(err)
	}
	if m.fileRow(orgLogo) || m.fileRow(courseLogo) {
		t.Fatalf("rows kept: org %v course %v", m.fileRow(orgLogo), m.fileRow(courseLogo))
	}
	_ = m.runDeleteJobs(t)
	for _, key := range own {
		for _, k := range []string{key, files.MediaUploadKey(key)} {
			if _, err := m.store.Stat(ctx, k); !errors.Is(err, files.ErrNotFound) {
				t.Errorf("%s after the sweep: %v", k, err)
			}
		}
	}
}
