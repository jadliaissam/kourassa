package orgs_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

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
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	orgs.New(api, files.New(api, nil, files.Limits{})).Routes(reg)
	return fixture{h: mux, owner: owner, world: authztest.NewWorld(t, svc, owner)}
}

func (f fixture) admin(method, path, body string) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, body, f.world.AdminC)
}

type orgBody struct {
	Org orgs.View `json:"org"`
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

func (f fixture) create(t *testing.T, name, slug string) orgs.View {
	t.Helper()
	rec := f.admin("POST", "/app/admin/orgs", fmt.Sprintf(`{"name":%q,"slug":%q}`, name, slug))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create %s: %d %s", slug, rec.Code, rec.Body)
	}
	return decode[orgBody](t, rec).Org
}

type auditRow struct {
	Action string
	Meta   string
	Actor  uuid.UUID
}

func (f fixture) audits(t *testing.T, org uuid.UUID) []auditRow {
	t.Helper()
	rows, err := f.owner.Query(context.Background(),
		`SELECT action, meta::text, actor_id FROM audit_log WHERE org_id = $1 AND target_id = $1 ORDER BY at, id`, org)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []auditRow
	for rows.Next() {
		var a auditRow
		if err := rows.Scan(&a.Action, &a.Meta, &a.Actor); err != nil {
			t.Fatal(err)
		}
		out = append(out, a)
	}
	return out
}

func TestCreateWithDefaultsAndAudit(t *testing.T) {
	f := newFixture(t)
	o := f.create(t, "  Université Hassan II  ", "UH2")

	if o.Name != "Université Hassan II" || o.Slug != "uh2" {
		t.Errorf("name/slug not normalized: %+v", o)
	}
	if o.Timezone != "Africa/Casablanca" || o.LocaleDefault != "fr" || !o.GradeEmailEnabled || o.ArchivedAt != nil {
		t.Errorf("defaults: %+v", o)
	}
	if o.UploadMaxBytes != nil || o.UploadTypes != nil {
		t.Errorf("overrides should start unset: %+v", o)
	}
	a := f.audits(t, o.ID)
	if len(a) != 1 || a[0].Action != "org.created" || a[0].Actor != f.world.Admin.ID {
		t.Fatalf("audit: %+v", a)
	}
	if strings.Contains(a[0].Meta, "Hassan") {
		t.Errorf("audit meta holds the name: %s", a[0].Meta)
	}

	rec := f.admin("GET", "/app/admin/orgs/"+o.ID.String(), "")
	if rec.Code != http.StatusOK || decode[orgBody](t, rec).Org.ID != o.ID {
		t.Errorf("get: %d %s", rec.Code, rec.Body)
	}
}

func TestCreateValidation(t *testing.T) {
	f := newFixture(t)
	f.create(t, "Taken", "taken")
	cases := []struct{ body, code string }{
		{`{"name":"","slug":"a"}`, "invalid_name"},
		{`{"name":"` + strings.Repeat("x", 201) + `","slug":"a"}`, "invalid_name"},
		{`{"name":"A","slug":"-a"}`, "invalid_slug"},
		{`{"name":"A","slug":"a_b"}`, "invalid_slug"},
		{`{"name":"A","slug":"` + strings.Repeat("a", 64) + `"}`, "invalid_slug"},
		{`{"name":"A","slug":"a","timezone":"Mars/Base"}`, "invalid_timezone"},
		{`{"name":"A","slug":"a","timezone":"Local"}`, "invalid_timezone"},
		{`{"name":"A","slug":"a","locale_default":"en"}`, "invalid_locale_default"},
		{`{"name":"A","slug":"a","extra":1}`, "bad_request"},
	}
	for _, c := range cases {
		if rec := f.admin("POST", "/app/admin/orgs", c.body); rec.Code != http.StatusBadRequest || errCode(rec) != c.code {
			t.Errorf("%s: %d %s, want 400 %s", c.body, rec.Code, rec.Body, c.code)
		}
	}
	if rec := f.admin("POST", "/app/admin/orgs", `{"name":"Again","slug":"TAKEN"}`); rec.Code != http.StatusConflict || errCode(rec) != "slug_taken" {
		t.Errorf("duplicate slug: %d %s", rec.Code, rec.Body)
	}
}

func TestUpdateSettings(t *testing.T) {
	f := newFixture(t)
	o := f.create(t, "Org", "org")
	other := f.create(t, "Other", "other")
	path := "/app/admin/orgs/" + o.ID.String()

	rec := f.admin("PUT", path, `{"name":"Org Renamed","slug":"org-2","timezone":"Europe/Paris","locale_default":"ar",
		"upload_max_bytes":10485760,"upload_types":[".PDF","pdf","Docx"],"grade_email_enabled":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	got := decode[orgBody](t, rec).Org
	if got.Name != "Org Renamed" || got.Slug != "org-2" || got.Timezone != "Europe/Paris" || got.LocaleDefault != "ar" ||
		got.UploadMaxBytes == nil || *got.UploadMaxBytes != 10485760 || !slices.Equal(got.UploadTypes, []string{"pdf", "docx"}) ||
		got.GradeEmailEnabled {
		t.Errorf("updated org: %+v", got)
	}
	a := f.audits(t, o.ID)
	if len(a) != 2 || a[1].Action != "org.updated" {
		t.Fatalf("audit: %+v", a)
	}
	var meta struct{ Fields []string }
	_ = json.Unmarshal([]byte(a[1].Meta), &meta)
	want := []string{"name", "slug", "timezone", "locale_default", "upload_max_bytes", "upload_types", "grade_email_enabled"}
	if !slices.Equal(meta.Fields, want) {
		t.Errorf("audit fields %v, want %v", meta.Fields, want)
	}

	// Saving the same values again changes nothing and writes no audit row.
	same := `{"name":"Org Renamed","slug":"org-2","timezone":"Europe/Paris","locale_default":"ar","upload_max_bytes":10485760,"upload_types":["pdf","docx"],"grade_email_enabled":false}`
	if rec := f.admin("PUT", path, same); rec.Code != http.StatusOK {
		t.Fatalf("no-op update: %d %s", rec.Code, rec.Body)
	}
	if n := len(f.audits(t, o.ID)); n != 2 {
		t.Errorf("no-op update wrote an audit row (%d rows)", n)
	}

	// null clears an override back to the default.
	rec = f.admin("PUT", path, `{"name":"Org Renamed","slug":"org-2","timezone":"Europe/Paris","locale_default":"ar","upload_max_bytes":null,"upload_types":null,"grade_email_enabled":false}`)
	if got := decode[orgBody](t, rec).Org; got.UploadMaxBytes != nil || got.UploadTypes != nil {
		t.Errorf("null did not clear the overrides: %+v", got)
	}

	for body, code := range map[string]string{
		`{"name":"A","slug":"a","upload_max_bytes":0}`:          "invalid_upload_max_bytes",
		`{"name":"A","slug":"a","upload_max_bytes":1073741825}`: "invalid_upload_max_bytes",
		`{"name":"A","slug":"a","upload_types":[]}`:             "invalid_upload_types",
		`{"name":"A","slug":"a","upload_types":["p d f"]}`:      "invalid_upload_types",
		`{"name":"A","slug":"` + other.Slug + `"}`:              "slug_taken",
	} {
		if rec := f.admin("PUT", path, body); errCode(rec) != code {
			t.Errorf("%s: %d %s, want %s", body, rec.Code, rec.Body, code)
		}
	}

	for _, p := range []string{"/app/admin/orgs/" + uuid.NewString(), "/app/admin/orgs/not-a-uuid"} {
		if rec := f.admin("PUT", p, same); rec.Code != http.StatusNotFound {
			t.Errorf("PUT %s: %d, want 404", p, rec.Code)
		}
		if rec := f.admin("GET", p, ""); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s: %d, want 404", p, rec.Code)
		}
	}
}

func TestArchiveAndList(t *testing.T) {
	f := newFixture(t)
	o := f.create(t, "Archivable", "archivable")
	path := "/app/admin/orgs/" + o.ID.String()

	for range 2 { // idempotent
		rec := f.admin("POST", path+"/archive", "")
		if rec.Code != http.StatusOK || decode[orgBody](t, rec).Org.ArchivedAt == nil {
			t.Fatalf("archive: %d %s", rec.Code, rec.Body)
		}
	}
	list := func(status string) []string {
		rec := f.admin("GET", "/app/admin/orgs?status="+status, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("list %s: %d %s", status, rec.Code, rec.Body)
		}
		var b struct{ Orgs []orgs.View }
		_ = json.Unmarshal(rec.Body.Bytes(), &b)
		var slugs []string
		for _, v := range b.Orgs {
			slugs = append(slugs, v.Slug)
		}
		return slugs
	}
	if s := list("active"); slices.Contains(s, "archivable") {
		t.Errorf("active list has the archived org: %v", s)
	}
	if s := list("archived"); !slices.Equal(s, []string{"archivable"}) {
		t.Errorf("archived list: %v", s)
	}
	if s := list("all"); !slices.Contains(s, "archivable") || !slices.Contains(s, f.world.A.Org.Slug) {
		t.Errorf("all list: %v", s)
	}

	for range 2 {
		if rec := f.admin("POST", path+"/unarchive", ""); rec.Code != http.StatusOK || decode[orgBody](t, rec).Org.ArchivedAt != nil {
			t.Fatalf("unarchive: %d %s", rec.Code, rec.Body)
		}
	}
	var actions []string
	for _, a := range f.audits(t, o.ID) {
		actions = append(actions, a.Action)
	}
	if !slices.Equal(actions, []string{"org.created", "org.archived", "org.unarchived"}) {
		t.Errorf("audit actions %v (repeats must not be audited)", actions)
	}
	if rec := f.admin("GET", "/app/admin/orgs?status=deleted", ""); errCode(rec) != "bad_status" {
		t.Errorf("bad status: %d %s", rec.Code, rec.Body)
	}
}

func TestListPagination(t *testing.T) {
	f := newFixture(t)
	for _, n := range []string{"delta", "Alpha", "charlie", "Bravo", "echo"} {
		f.create(t, n, "p-"+strings.ToLower(n))
	}
	// Equal under lower(): the id breaks the tie, across a page boundary too.
	f.create(t, "alpha", "p-alpha-2")
	var names []string
	cursor := ""
	for page := 0; ; page++ {
		if page > 10 {
			t.Fatal("pagination does not end")
		}
		rec := f.admin("GET", "/app/admin/orgs?limit=2&cursor="+cursor, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("page %d: %d %s", page, rec.Code, rec.Body)
		}
		var b struct {
			Orgs []orgs.View
			Next string
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &b)
		if len(b.Orgs) > 2 {
			t.Fatalf("page of %d", len(b.Orgs))
		}
		for _, o := range b.Orgs {
			names = append(names, o.Name)
		}
		if b.Next == "" {
			break
		}
		cursor = b.Next
	}
	// The world's two tenants ("Org world-a", "Org world-b") are listed too.
	want := []string{"Alpha", "alpha", "Bravo", "charlie", "delta", "echo", "Org world-a", "Org world-b"}
	// The two alphas come in id (creation) order.
	if !slices.Equal(names, want) {
		t.Errorf("paged names %v, want %v (case-insensitive order, no repeats)", names, want)
	}
	for _, q := range []string{"limit=0", "limit=51", "cursor=!!!", "cursor=YWJj"} {
		if rec := f.admin("GET", "/app/admin/orgs?"+q, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", q, rec.Code)
		}
	}
}

// The task's acceptance check: a professor or a student is denied (403), and
// nothing is created; an impersonating admin cannot write either.
func TestOnlyThePlatformAdmin(t *testing.T) {
	f := newFixture(t)
	o := f.create(t, "Mine", "mine")
	for _, c := range []*http.Cookie{f.world.ProfA, f.world.StudentAC, f.world.ImpersonatingA} {
		for _, req := range [][3]string{
			{"GET", "/app/admin/orgs", ""},
			{"POST", "/app/admin/orgs", `{"name":"X","slug":"x-by-other"}`},
			{"GET", "/app/admin/orgs/" + o.ID.String(), ""},
			{"PUT", "/app/admin/orgs/" + o.ID.String(), `{"name":"Hijack","slug":"mine"}`},
			{"POST", "/app/admin/orgs/" + o.ID.String() + "/archive", ""},
		} {
			rec := authztest.Request(f.h, req[0], req[1], req[2], c)
			if rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), "Mine") {
				t.Errorf("%s %s: %d %s, want 403 without data", req[0], req[1], rec.Code, rec.Body)
			}
		}
	}
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM orgs WHERE slug = 'x-by-other' OR name = 'Hijack'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("a denied request wrote: %d %v", n, err)
	}
}
