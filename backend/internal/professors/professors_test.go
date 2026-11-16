package professors_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/professors"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

type fixture struct {
	h     http.Handler
	authn *auth.Service
	owner *pgxpool.Pool
	world *authztest.World
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	cfg := config.Default()
	cfg.CookieSecure = false
	authn := auth.New(cfg, api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, authn)
	professors.New(api).Routes(reg)
	reg.Handle("POST /app/auth/login", authz.Public, authn.HandleLogin)
	reg.Handle("GET /app/me", authz.Self, authn.HandleMe)
	return fixture{h: mux, authn: authn, owner: owner, world: authztest.NewWorld(t, authn, owner)}
}

func (f fixture) as(c *http.Cookie, method, path string) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, "", c)
}

func (f fixture) admin(method, path string) *httptest.ResponseRecorder {
	return f.as(f.world.AdminC, method, path)
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %d %q: %v", rec.Code, rec.Body.String(), err)
	}
	return v
}

type page struct {
	Professors []professors.Professor
	Next       string
}

func emails(ps []professors.Professor) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Email)
	}
	return out
}

func (f fixture) addProfessor(t *testing.T, email, name string) {
	t.Helper()
	if _, err := f.owner.Exec(context.Background(), `INSERT INTO accounts (id, kind, email, display_name) VALUES ($1, 'professor', $2, $3)`, db.NewID(), email, name); err != nil {
		t.Fatal(err)
	}
}

func TestDirectory(t *testing.T) {
	f := newFixture(t)
	for _, e := range []string{"alpha@univ.test", "beta@univ.test", "percent%@univ.test"} {
		f.addProfessor(t, e, "Prof "+e)
	}
	all := decode[page](t, f.admin("GET", "/app/admin/professors")).Professors
	got := emails(all)
	for _, want := range []string{"alpha@univ.test", f.world.A.Professor.Email, f.world.B.Professor.Email} {
		if !slices.Contains(got, want) {
			t.Errorf("directory lacks %s: %v", want, got)
		}
	}
	if slices.Contains(got, f.world.Admin.Email) || slices.Contains(got, f.world.StudentA.Email) {
		t.Errorf("the directory lists non-professors: %v", got)
	}
	if got := emails(decode[page](t, f.admin("GET", "/app/admin/professors?q=ALPHA")).Professors); !slices.Equal(got, []string{"alpha@univ.test"}) {
		t.Errorf("search: %v", got)
	}
	// LIKE wildcards in a search are literal.
	if got := emails(decode[page](t, f.admin("GET", "/app/admin/professors?q="+url.QueryEscape("%"))).Professors); !slices.Equal(got, []string{"percent%@univ.test"}) {
		t.Errorf("search for %%: %v", got)
	}
	// Pages of two walk the whole directory once, in email order.
	var walked []string
	cursor := ""
	for range 10 {
		p := decode[page](t, f.admin("GET", "/app/admin/professors?limit=2&cursor="+cursor))
		walked = append(walked, emails(p.Professors)...)
		if p.Next == "" {
			break
		}
		cursor = p.Next
	}
	if !slices.Equal(walked, got) {
		t.Errorf("paged %v, want %v", walked, got)
	}
	if !slices.IsSortedFunc(walked, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) }) {
		t.Errorf("not in email order: %v", walked)
	}
	for _, q := range []string{"status=gone", "limit=0", "cursor=!!!"} {
		if rec := f.admin("GET", "/app/admin/professors?"+q); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", q, rec.Code)
		}
	}
}

func TestDetailShowsOrgsAndOpenInvites(t *testing.T) {
	f := newFixture(t)
	a, b := f.world.A, f.world.B
	ctx := context.Background()
	if _, err := f.owner.Exec(ctx, `INSERT INTO invites (id, org_id, email, locale, token_hash, expires_at, invited_by)
		VALUES ($1, $2, upper($3), 'fr', $4, now() + interval '1 day', $5)`, db.NewID(), b.Org.ID, a.Professor.Email, []byte(db.NewID().String()), f.world.Admin.ID); err != nil {
		t.Fatal(err)
	}
	d := decode[struct {
		Professor professors.Professor
		Orgs      []professors.Membership
		Invites   []professors.PendingInvite
	}](t, f.admin("GET", "/app/admin/professors/"+a.Professor.ID.String()))
	if d.Professor.Email != a.Professor.Email || len(d.Orgs) != 1 || d.Orgs[0].OrgID != a.Org.ID || d.Orgs[0].Status != "active" {
		t.Errorf("detail: %+v", d)
	}
	if len(d.Invites) != 1 || d.Invites[0].OrgID != b.Org.ID || d.Invites[0].Expired {
		t.Errorf("open invites across orgs: %+v", d.Invites)
	}
	for _, id := range []string{f.world.Admin.ID.String(), f.world.StudentA.ID.String(), "nope"} {
		if rec := f.admin("GET", "/app/admin/professors/"+id); rec.Code != http.StatusNotFound {
			t.Errorf("detail of %s: %d, want 404", id, rec.Code)
		}
	}
}

type auditPage struct {
	Entries []audit.Entry
	Next    string
}

func (f fixture) actions(t *testing.T, query string) []string {
	t.Helper()
	rec := f.admin("GET", "/app/admin/audit?"+query)
	if rec.Code != http.StatusOK {
		t.Fatalf("audit %s: %d %s", query, rec.Code, rec.Body)
	}
	var out []string
	for _, e := range decode[auditPage](t, rec).Entries {
		out = append(out, e.Action)
	}
	return out
}

// The task's acceptance checks: a deactivated professor cannot log in and
// existing sessions die; each action appears in the audit view.
func TestDeactivateAndReactivate(t *testing.T) {
	f := newFixture(t)
	prof := f.world.A.Professor
	hash, err := auth.NewHasher(1).Hash(context.Background(), "prof-password-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(context.Background(), `UPDATE accounts SET password_hash = $1 WHERE id = $2`, hash, prof.ID); err != nil {
		t.Fatal(err)
	}
	login := func() int {
		return authztest.Request(f.h, "POST", "/app/auth/login", `{"email":"`+prof.Email+`","password":"prof-password-1"}`, nil).Code
	}
	path := "/app/admin/professors/" + prof.ID.String()

	for range 2 { // idempotent
		rec := f.admin("POST", path+"/deactivate")
		if rec.Code != http.StatusOK || decode[struct{ Professor professors.Professor }](t, rec).Professor.Status != "disabled" {
			t.Fatalf("deactivate: %d %s", rec.Code, rec.Body)
		}
	}
	for name, c := range map[string]*http.Cookie{"own": f.world.ProfA, "impersonation": f.world.ImpersonatingA} {
		if rec := f.as(c, "GET", "/app/me"); rec.Code != http.StatusUnauthorized {
			t.Errorf("an existing %s session survived: %d", name, rec.Code)
		}
	}
	if code := login(); code != http.StatusUnauthorized {
		t.Errorf("a disabled professor logged in: %d", code)
	}
	// A login that read the account before the deactivation committed (the
	// slow password check) still cannot start a session.
	stale, err := dbq.New(f.owner).GetAccount(context.Background(), prof.ID)
	if err != nil {
		t.Fatal(err)
	}
	stale.Status = "active"
	if _, _, err := f.authn.StartSession(context.Background(), stale, auth.Client{}); !errors.Is(err, auth.ErrAccountInactive) {
		t.Errorf("session start for a disabled account: %v", err)
	}

	rec := f.admin("POST", path+"/reactivate")
	if rec.Code != http.StatusOK || decode[struct{ Professor professors.Professor }](t, rec).Professor.Status != "active" {
		t.Fatalf("reactivate: %d %s", rec.Code, rec.Body)
	}
	if code := login(); code != http.StatusOK {
		t.Errorf("login after reactivation: %d", code)
	}
	// The old session stays dead: reactivation does not revive it.
	if rec := f.as(f.world.ProfA, "GET", "/app/me"); rec.Code != http.StatusUnauthorized {
		t.Errorf("an ended session came back: %d", rec.Code)
	}

	got := f.actions(t, "action=professor.")
	if !slices.Equal(got, []string{"professor.reactivated", "professor.deactivated"}) {
		t.Errorf("audit (newest first, no repeats): %v", got)
	}
	off := decode[auditPage](t, f.admin("GET", "/app/admin/audit?action=professor.deactivated")).Entries
	if len(off) != 1 || off[0].OrgID != nil || off[0].TargetID == nil || *off[0].TargetID != prof.ID || !strings.Contains(string(off[0].Meta), `"sessions_ended":2`) {
		t.Errorf("deactivation entry: %+v meta %s", off, off[0].Meta)
	}
	for _, c := range []*http.Cookie{f.world.ProfB, f.world.StudentAC} {
		if rec := f.as(c, "POST", path+"/deactivate"); rec.Code != http.StatusForbidden {
			t.Errorf("non-admin deactivate: %d", rec.Code)
		}
	}
}

func TestAuditFilters(t *testing.T) {
	f := newFixture(t)
	a, b := f.world.A, f.world.B
	ctx := context.Background()
	at := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	insert := func(org *string, actor, action string, when time.Time) {
		t.Helper()
		if _, err := f.owner.Exec(ctx, `INSERT INTO audit_log (id, at, org_id, actor_id, action, meta) VALUES ($1, $2, $3::uuid, $4, $5, '{}')`,
			db.NewID(), when, org, actor, action); err != nil {
			t.Fatal(err)
		}
	}
	orgA, orgB := a.Org.ID.String(), b.Org.ID.String()
	insert(&orgA, a.Professor.ID.String(), "test.one", at)
	insert(&orgA, f.world.Admin.ID.String(), "test.two", at.Add(time.Hour))
	insert(&orgB, b.Professor.ID.String(), "test.one", at.Add(2*time.Hour))
	insert(nil, f.world.Admin.ID.String(), "test.platform", at.Add(3*time.Hour))

	if got := f.actions(t, "action=test."); !slices.Equal(got, []string{"test.platform", "test.one", "test.two", "test.one"}) {
		t.Errorf("prefix: %v", got)
	}
	if got := f.actions(t, "action=test.&org="+orgA); !slices.Equal(got, []string{"test.two", "test.one"}) {
		t.Errorf("org: %v", got)
	}
	if got := f.actions(t, "action=test.&actor="+url.QueryEscape(strings.ToUpper(f.world.Admin.Email))); !slices.Equal(got, []string{"test.platform", "test.two"}) {
		t.Errorf("actor: %v", got)
	}
	if got := f.actions(t, "action=test.&actor=nobody@univ.test"); len(got) != 0 {
		t.Errorf("unknown actor: %v", got)
	}
	since, until := url.QueryEscape(at.Add(30*time.Minute).Format(time.RFC3339)), url.QueryEscape(at.Add(150*time.Minute).Format(time.RFC3339))
	if got := f.actions(t, "action=test.&from="+since+"&to="+until); !slices.Equal(got, []string{"test.one", "test.two"}) {
		t.Errorf("dates: %v", got)
	}
	// Pages of one walk all four, newest first, no repeats.
	var walked []string
	cursor := ""
	for range 10 {
		p := decode[auditPage](t, f.admin("GET", "/app/admin/audit?action=test.&limit=1&cursor="+cursor))
		for _, e := range p.Entries {
			walked = append(walked, e.Action)
		}
		if p.Next == "" {
			break
		}
		cursor = p.Next
	}
	if !slices.Equal(walked, []string{"test.platform", "test.one", "test.two", "test.one"}) {
		t.Errorf("paged: %v", walked)
	}
	entries := decode[auditPage](t, f.admin("GET", "/app/admin/audit?action=test.two")).Entries
	if len(entries) != 1 || entries[0].OrgName == nil || *entries[0].OrgName != a.Org.Name || entries[0].ActorEmail == nil || *entries[0].ActorEmail != f.world.Admin.Email {
		t.Errorf("entry details: %+v", entries)
	}
	for _, q := range []string{"org=nope", "from=yesterday", "cursor=!!!", "limit=99"} {
		if rec := f.admin("GET", "/app/admin/audit?"+q); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", q, rec.Code)
		}
	}
	if rec := f.as(f.world.ProfA, "GET", "/app/admin/audit"); rec.Code != http.StatusForbidden {
		t.Errorf("professor reads the audit log: %d", rec.Code)
	}
}

// TestAdminRowsCarryOrgTimezone (M7-T09): the console's rows tied to an org
// carry its zone (memberships, open invites, audit entries); a row without
// an org has none.
func TestAdminRowsCarryOrgTimezone(t *testing.T) {
	f := newFixture(t)
	a, b := f.world.A, f.world.B
	ctx := context.Background()
	for org, zone := range map[uuid.UUID]string{a.Org.ID: "Pacific/Honolulu", b.Org.ID: "Asia/Tokyo"} {
		if _, err := f.owner.Exec(ctx, `UPDATE orgs SET timezone = $2 WHERE id = $1`, org, zone); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.owner.Exec(ctx, `INSERT INTO invites (id, org_id, email, locale, token_hash, expires_at, invited_by)
		VALUES ($1, $2, $3, 'fr', $4, now() + interval '1 day', $5)`, db.NewID(), b.Org.ID, a.Professor.Email, []byte(db.NewID().String()), f.world.Admin.ID); err != nil {
		t.Fatal(err)
	}
	d := decode[struct {
		Orgs    []professors.Membership
		Invites []professors.PendingInvite
	}](t, f.admin("GET", "/app/admin/professors/"+a.Professor.ID.String()))
	if len(d.Orgs) != 1 || d.Orgs[0].OrgTimezone != "Pacific/Honolulu" {
		t.Errorf("membership: %+v", d.Orgs)
	}
	if len(d.Invites) != 1 || d.Invites[0].OrgTimezone != "Asia/Tokyo" {
		t.Errorf("invite: %+v", d.Invites)
	}
	orgA := a.Org.ID.String()
	for _, org := range []*string{&orgA, nil} {
		if _, err := f.owner.Exec(ctx, `INSERT INTO audit_log (id, at, org_id, action, meta) VALUES ($1, now(), $2::uuid, 'tz.check', '{}')`, db.NewID(), org); err != nil {
			t.Fatal(err)
		}
	}
	entries := decode[auditPage](t, f.admin("GET", "/app/admin/audit?action=tz.check")).Entries
	if len(entries) != 2 {
		t.Fatalf("entries: %+v", entries)
	}
	for _, e := range entries {
		switch {
		case e.OrgID != nil && (e.OrgTimezone == nil || *e.OrgTimezone != "Pacific/Honolulu"):
			t.Errorf("org row: %+v", e)
		case e.OrgID == nil && e.OrgTimezone != nil:
			t.Errorf("platform row has a zone: %q", *e.OrgTimezone)
		}
	}
}
