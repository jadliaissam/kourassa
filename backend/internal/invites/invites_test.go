package invites_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/invites"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

const base = "https://kourassa.test"

type fixture struct {
	h     http.Handler
	svc   *invites.Service
	owner *pgxpool.Pool
	world *authztest.World
	now   time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, authn)
	f := &fixture{h: mux, svc: invites.New(api, invites.Config{BaseURL: base + "/", Auth: authn}), owner: owner, world: authztest.NewWorld(t, authn, owner), now: time.Now()}
	f.svc.SetClock(func() time.Time { return f.now })
	f.svc.Routes(reg)
	reg.Handle("POST /app/auth/login", authz.Public, authn.HandleLogin)
	reg.Handle("GET /app/me", authz.Self, authn.HandleMe)
	reg.Handle("GET /app/me/orgs", authz.Professor, authn.HandleMyOrgs)
	reg.Handle("POST /app/me/active-org", authz.Professor, authn.HandleSwitchOrg)
	return f
}

func (f *fixture) as(c *http.Cookie, method, path, body string) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, body, c)
}

func (f *fixture) admin(method, path, body string) *httptest.ResponseRecorder {
	return f.as(f.world.AdminC, method, path, body)
}

func path(org uuid.UUID) string { return "/app/admin/orgs/" + org.String() + "/invites" }

func errCode(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

func view(t *testing.T, rec *httptest.ResponseRecorder) invites.View {
	t.Helper()
	var b struct{ Invite invites.View }
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return b.Invite
}

type email struct {
	To, Locale string
	Data       map[string]string
}

// emails returns the queued invite emails, oldest first.
func (f *fixture) emails(t *testing.T) []email {
	t.Helper()
	rows, err := f.owner.Query(context.Background(), `SELECT payload FROM jobs WHERE kind = 'send_email' ORDER BY created_at, id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []email
	for rows.Next() {
		var p struct {
			Template, To, Locale string
			Data                 map[string]string
		}
		if err := rows.Scan(&p); err != nil {
			t.Fatal(err)
		}
		if p.Template == "invite" {
			out = append(out, email{p.To, p.Locale, p.Data})
		}
	}
	return out
}

// token is the link token of the last invite email.
func (f *fixture) token(t *testing.T) string {
	t.Helper()
	e := f.emails(t)
	if len(e) == 0 {
		t.Fatal("no invite email queued")
	}
	url := e[len(e)-1].Data["url"]
	// The token is in the fragment, so it never reaches a server log.
	if !strings.HasPrefix(url, base+"/invite#") {
		t.Fatalf("invite url %q", url)
	}
	return strings.TrimPrefix(url, base+"/invite#")
}

func (f *fixture) check(token string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(map[string]string{"token": token})
	return f.as(nil, "POST", "/public/invites/lookup", string(b))
}

func (f *fixture) audit(t *testing.T, org uuid.UUID) []string {
	t.Helper()
	rows, err := f.owner.Query(context.Background(), `SELECT action || ' ' || meta::text FROM audit_log WHERE org_id = $1 AND action LIKE 'invite.%' ORDER BY at, id`, org)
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

func TestInviteEmailAndLink(t *testing.T) {
	f := newFixture(t)
	org := f.world.A.Org
	rec := f.admin("POST", path(org.ID), `{"email":" new.prof@univ.test ","locale":"ar"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	inv := view(t, rec)
	if inv.Email != "new.prof@univ.test" || inv.Status != invites.StatusPending || inv.Locale != "ar" ||
		inv.ExpiresAt.Sub(f.now) < invites.TTL-time.Minute {
		t.Errorf("invite: %+v", inv)
	}
	if strings.Contains(rec.Body.String(), "token") {
		t.Errorf("the admin view exposes a token: %s", rec.Body)
	}
	e := f.emails(t)
	if len(e) != 1 || e[0].To != "new.prof@univ.test" || e[0].Locale != "ar" || e[0].Data["org"] != org.Name || e[0].Data["expires"] == "" {
		t.Fatalf("email: %+v", e)
	}

	rec = f.check(f.token(t))
	var link struct{ Invite invites.Link }
	_ = json.Unmarshal(rec.Body.Bytes(), &link)
	if rec.Code != http.StatusOK || link.Invite.OrgName != org.Name || link.Invite.Email != "new.prof@univ.test" {
		t.Errorf("check: %d %s", rec.Code, rec.Body)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("cache-control %q", cc)
	}
	for _, tok := range []string{"nope", strings.Repeat("a", 200)} {
		if rec := f.check(tok); rec.Code != http.StatusNotFound || errCode(rec) != "invite_not_found" {
			t.Errorf("unknown token: %d %s", rec.Code, rec.Body)
		}
	}
	if a := f.audit(t, org.ID); len(a) != 1 || !strings.HasPrefix(a[0], "invite.created ") || strings.Contains(a[0], "univ.test") {
		t.Errorf("audit (no email in meta): %v", a)
	}
}

// The task's acceptance check: a resend invalidates the old link.
func TestResendInvalidatesTheOldLink(t *testing.T) {
	f := newFixture(t)
	org := f.world.A.Org.ID
	first := view(t, f.admin("POST", path(org), `{"email":"p@univ.test"}`))
	oldToken := f.token(t)

	rec := f.admin("POST", path(org)+"/"+first.ID.String()+"/resend", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("resend: %d %s", rec.Code, rec.Body)
	}
	second := view(t, rec)
	newToken := f.token(t)
	if second.ID == first.ID || newToken == oldToken || len(f.emails(t)) != 2 {
		t.Fatalf("resend made no new invite/token: %+v", second)
	}
	if rec := f.check(oldToken); rec.Code != http.StatusGone || errCode(rec) != "invite_revoked" {
		t.Errorf("old link: %d %s, want 410 invite_revoked", rec.Code, rec.Body)
	}
	if rec := f.check(newToken); rec.Code != http.StatusOK {
		t.Errorf("new link: %d %s", rec.Code, rec.Body)
	}
	// The old one cannot be resent again.
	if rec := f.admin("POST", path(org)+"/"+first.ID.String()+"/resend", ""); errCode(rec) != "invite_closed" {
		t.Errorf("resend a revoked invite: %d %s", rec.Code, rec.Body)
	}
	a := f.audit(t, org)
	if len(a) != 2 || !strings.HasPrefix(a[1], "invite.resent ") || !strings.Contains(a[1], first.ID.String()) {
		t.Errorf("audit: %v", a)
	}
}

// The task's acceptance check: expired and revoked tokens are refused.
func TestExpiredRevokedAndUsedLinksAreRefused(t *testing.T) {
	f := newFixture(t)
	org := f.world.A.Org.ID

	revoked := view(t, f.admin("POST", path(org), `{"email":"revoked@univ.test"}`))
	revokedToken := f.token(t)
	if rec := f.admin("POST", path(org)+"/"+revoked.ID.String()+"/revoke", ""); rec.Code != http.StatusOK || view(t, rec).Status != invites.StatusRevoked {
		t.Fatalf("revoke: %d %s", rec.Code, rec.Body)
	}
	if rec := f.check(revokedToken); errCode(rec) != "invite_revoked" {
		t.Errorf("revoked: %d %s", rec.Code, rec.Body)
	}
	if rec := f.admin("POST", path(org)+"/"+revoked.ID.String()+"/revoke", ""); rec.Code != http.StatusConflict || errCode(rec) != "invite_closed" {
		t.Errorf("revoke twice: %d %s", rec.Code, rec.Body)
	}

	used := view(t, f.admin("POST", path(org), `{"email":"used@univ.test"}`))
	usedToken := f.token(t)
	if _, err := f.owner.Exec(context.Background(), `UPDATE invites SET accepted_at = now() WHERE id = $1`, used.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.check(usedToken); errCode(rec) != "invite_used" {
		t.Errorf("used: %d %s", rec.Code, rec.Body)
	}

	view(t, f.admin("POST", path(org), `{"email":"late@univ.test"}`))
	lateToken := f.token(t)
	f.now = f.now.Add(invites.TTL + time.Minute)
	if rec := f.check(lateToken); rec.Code != http.StatusGone || errCode(rec) != "invite_expired" {
		t.Errorf("expired: %d %s", rec.Code, rec.Body)
	}
	var list struct{ Invites []invites.View }
	_ = json.Unmarshal(f.admin("GET", path(org), "").Body.Bytes(), &list)
	if len(list.Invites) != 1 || list.Invites[0].Status != invites.StatusExpired {
		t.Errorf("open list after expiry: %+v", list.Invites)
	}
	// Inviting the address again replaces the expired invite.
	rec := f.admin("POST", path(org), `{"email":"LATE@univ.test"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("re-invite after expiry: %d %s", rec.Code, rec.Body)
	}
	if rec := f.check(f.token(t)); rec.Code != http.StatusOK {
		t.Errorf("new link after re-invite: %d %s", rec.Code, rec.Body)
	}
	_ = json.Unmarshal(f.admin("GET", path(org)+"?status=all", "").Body.Bytes(), &list)
	if len(list.Invites) != 4 {
		t.Errorf("all invites: %d, want 4", len(list.Invites))
	}

	// An archived org's links stop working.
	if _, err := f.owner.Exec(context.Background(), `UPDATE orgs SET archived_at = now() WHERE id = $1`, org); err != nil {
		t.Fatal(err)
	}
	if rec := f.check(f.token(t)); errCode(rec) != "invite_org_archived" {
		t.Errorf("archived org: %d %s", rec.Code, rec.Body)
	}
	if rec := f.admin("POST", path(org), `{"email":"another@univ.test"}`); errCode(rec) != "org_archived" {
		t.Errorf("invite into an archived org: %d %s", rec.Code, rec.Body)
	}
}

func TestInviteConflictsAndAccounts(t *testing.T) {
	f := newFixture(t)
	a, b := f.world.A, f.world.B

	for body, code := range map[string]string{
		`{"email":"not an email"}`:                "invalid_email",
		`{"email":"Name <x@univ.test>"}`:          "invalid_email",
		`{"email":"x@univ.test","locale":"en"}`:   "invalid_locale",
		`{"email":"` + a.Professor.Email + `"}`:   "already_member",
		`{"email":"` + f.world.Admin.Email + `"}`: "not_a_professor",
	} {
		if rec := f.admin("POST", path(a.Org.ID), body); errCode(rec) != code {
			t.Errorf("%s: %d %s, want %s", body, rec.Code, rec.Body, code)
		}
	}

	// B's professor joins A by invite; the email goes out in their own language.
	if _, err := f.owner.Exec(context.Background(), `UPDATE accounts SET locale = 'ar' WHERE id = $1`, b.Professor.ID); err != nil {
		t.Fatal(err)
	}
	rec := f.admin("POST", path(a.Org.ID), `{"email":"`+strings.ToUpper(b.Professor.Email)+`","locale":"fr"}`)
	if rec.Code != http.StatusCreated || view(t, rec).Locale != "ar" {
		t.Fatalf("invite an existing professor: %d %s", rec.Code, rec.Body)
	}
	if rec := f.admin("POST", path(a.Org.ID), `{"email":"`+b.Professor.Email+`"}`); rec.Code != http.StatusConflict || errCode(rec) != "invite_pending" {
		t.Errorf("second open invite: %d %s", rec.Code, rec.Body)
	}
	if got := f.audit(t, a.Org.ID); len(got) != 1 || !strings.Contains(got[0], `"existing_account": true`) {
		t.Errorf("audit: %v", got)
	}
}

func TestOrgIsolationAndAccess(t *testing.T) {
	f := newFixture(t)
	a, b := f.world.A.Org.ID, f.world.B.Org.ID
	inB := view(t, f.admin("POST", path(b), `{"email":"b-only@univ.test"}`))

	for _, p := range []string{path(a) + "/" + inB.ID.String() + "/resend", path(a) + "/" + inB.ID.String() + "/revoke", path(a) + "/not-a-uuid/revoke"} {
		if rec := f.admin("POST", p, ""); rec.Code != http.StatusNotFound {
			t.Errorf("POST %s: %d, want 404", p, rec.Code)
		}
	}
	var list struct{ Invites []invites.View }
	_ = json.Unmarshal(f.admin("GET", path(a)+"?status=all", "").Body.Bytes(), &list)
	if len(list.Invites) != 0 {
		t.Errorf("A lists B's invite: %+v", list.Invites)
	}
	if rec := f.admin("GET", path(uuid.New()), ""); rec.Code != http.StatusNotFound {
		t.Errorf("unknown org: %d", rec.Code)
	}
	if rec := f.admin("GET", path(a)+"?status=bogus", ""); errCode(rec) != "bad_status" {
		t.Errorf("bad status: %d %s", rec.Code, rec.Body)
	}

	for _, c := range []*http.Cookie{f.world.ProfA, f.world.StudentAC, f.world.ImpersonatingA} {
		for _, req := range [][3]string{{"GET", path(a), ""}, {"POST", path(a), `{"email":"x@univ.test"}`}, {"POST", path(b) + "/" + inB.ID.String() + "/revoke", ""}} {
			if rec := f.as(c, req[0], req[1], req[2]); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s: %d, want 403", req[0], req[1], rec.Code)
			}
		}
	}
	if got := f.emails(t); len(got) != 1 || !slices.ContainsFunc(got, func(e email) bool { return e.To == "b-only@univ.test" }) {
		t.Errorf("emails: %+v", got)
	}
}

func TestEligibilityAlsoOnResend(t *testing.T) {
	f := newFixture(t)
	a, b := f.world.A, f.world.B
	ctx := context.Background()
	// A disabled professor account cannot be invited.
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET status = 'disabled' WHERE id = $1`, b.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.admin("POST", path(a.Org.ID), `{"email":"`+b.Professor.Email+`"}`); errCode(rec) != "account_disabled" {
		t.Errorf("disabled account: %d %s", rec.Code, rec.Body)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET status = 'active' WHERE id = $1`, b.Professor.ID); err != nil {
		t.Fatal(err)
	}
	inv := view(t, f.admin("POST", path(a.Org.ID), `{"email":"`+b.Professor.Email+`"}`))
	// The professor's language changes, then they join the org another way:
	// a resend re-checks and refuses.
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET locale = 'ar' WHERE id = $1`, b.Professor.ID); err != nil {
		t.Fatal(err)
	}
	rec := f.admin("POST", path(a.Org.ID)+"/"+inv.ID.String()+"/resend", "")
	if rec.Code != http.StatusOK || view(t, rec).Locale != "ar" {
		t.Fatalf("resend picks the account's current language: %d %s", rec.Code, rec.Body)
	}
	inv = view(t, rec)
	if _, err := f.owner.Exec(ctx, `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, a.Org.ID, b.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.admin("POST", path(a.Org.ID)+"/"+inv.ID.String()+"/resend", ""); errCode(rec) != "already_member" {
		t.Errorf("resend to a member: %d %s", rec.Code, rec.Body)
	}
}

func TestLookupIsRateLimited(t *testing.T) {
	f := newFixture(t)
	var last *httptest.ResponseRecorder
	for range invites.LookupRatePerMin + 1 {
		last = f.check("nope")
	}
	if last.Code != http.StatusTooManyRequests || last.Header().Get("Retry-After") == "" {
		t.Errorf("lookup %d: %d, want 429 with Retry-After", invites.LookupRatePerMin+1, last.Code)
	}
}

// INVITE_LOOKUP_RATE_PER_MIN: the configured bound replaces the default.
func TestLookupRateIsConfigurable(t *testing.T) {
	_, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	invites.New(api, invites.Config{BaseURL: base, Auth: authn, LookupPerMin: 3}).Routes(authz.NewRegistry(mux, authn))
	for i := range 4 {
		rec := authztest.Request(mux, "POST", "/public/invites/lookup", `{"token":"nope"}`, nil)
		if got, want := rec.Code == http.StatusTooManyRequests, i == 3; got != want {
			t.Fatalf("lookup %d with a limit of 3: %d", i+1, rec.Code)
		}
	}
}

// Two admins invite the same address at once: one invite, one 409.
func TestConcurrentCreatesForOneAddress(t *testing.T) {
	f := newFixture(t)
	org := f.world.A.Org.ID
	codes := make(chan int, 2)
	for range 2 {
		go func() { codes <- f.admin("POST", path(org), `{"email":"race@univ.test"}`).Code }()
	}
	got := []int{<-codes, <-codes}
	slices.Sort(got)
	if !slices.Equal(got, []int{http.StatusCreated, http.StatusConflict}) {
		t.Errorf("concurrent creates: %v, want one 201 and one 409", got)
	}
	if n := len(f.emails(t)); n != 1 {
		t.Errorf("%d emails queued, want 1", n)
	}
}

func (f *fixture) accept(token, name, password string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(map[string]string{"token": token, "display_name": name, "password": password})
	return f.as(nil, "POST", "/public/invites/accept", string(b))
}

func sessionCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.CookieName && c.Value != "" {
			return &http.Cookie{Name: c.Name, Value: c.Value}
		}
	}
	t.Fatalf("no session cookie in %v", rec.Result().Cookies())
	return nil
}

type me struct {
	Account struct {
		ID          uuid.UUID
		Kind        string
		Email       string
		DisplayName string     `json:"display_name"`
		ActiveOrgID *uuid.UUID `json:"active_org_id"`
	}
}

type orgList struct {
	Orgs []struct {
		ID   uuid.UUID
		Name string
	}
}

func decodeAs[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %d %q: %v", rec.Code, rec.Body.String(), err)
	}
	return v
}

// The task's acceptance path: a new professor accepts, is signed in in the
// invite's org; a second org's invite for the same professor adds a
// membership, and the switcher lists both and switches.
func TestAcceptNewProfessorThenSecondOrg(t *testing.T) {
	f := newFixture(t)
	a, b := f.world.A.Org, f.world.B.Org

	f.admin("POST", path(a.ID), `{"email":"newprof@univ.test"}`)
	tokA := f.token(t)
	link := decodeAs[struct{ Invite invites.Link }](t, f.check(tokA)).Invite
	if link.HasAccount {
		t.Fatal("a new address reported as having an account")
	}
	for _, c := range []struct{ name, pw, code string }{
		{"", "long-enough-pw", "invalid_display_name"},
		{"Prof", "short", "invalid_password"},
	} {
		if rec := f.accept(tokA, c.name, c.pw); errCode(rec) != c.code {
			t.Errorf("accept %q/%q: %d %s, want %s", c.name, c.pw, rec.Code, rec.Body, c.code)
		}
	}
	rec := f.accept(tokA, " Nouvelle Prof ", "long-enough-pw")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), invites.AcceptedSignedIn) {
		t.Fatalf("accept: %d %s", rec.Code, rec.Body)
	}
	cookie := sessionCookie(t, rec)
	m := decodeAs[me](t, f.as(cookie, "GET", "/app/me", ""))
	if m.Account.Kind != "professor" || m.Account.Email != "newprof@univ.test" || m.Account.DisplayName != "Nouvelle Prof" ||
		m.Account.ActiveOrgID == nil || *m.Account.ActiveOrgID != a.ID {
		t.Fatalf("signed in as %+v", m.Account)
	}
	if rec := f.accept(tokA, "Again", "long-enough-pw"); errCode(rec) != "invite_used" {
		t.Errorf("reuse: %d %s", rec.Code, rec.Body)
	}

	// Second org: the professor exists, so no password is asked.
	f.admin("POST", path(b.ID), `{"email":"NewProf@univ.test"}`)
	tokB := f.token(t)
	if !decodeAs[struct{ Invite invites.Link }](t, f.check(tokB)).Invite.HasAccount {
		t.Error("an existing professor reported as new")
	}
	rec = f.accept(tokB, "", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), invites.AcceptedSignIn) {
		t.Fatalf("accept second org: %d %s", rec.Code, rec.Body)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.CookieName {
			t.Error("an existing professor was signed in by the invite link")
		}
	}

	// A fresh login with two orgs starts without an active org; the
	// switcher lists both and switches.
	rec = f.as(nil, "POST", "/app/auth/login", `{"email":"newprof@univ.test","password":"long-enough-pw"}`)
	login := sessionCookie(t, rec)
	if m := decodeAs[me](t, f.as(login, "GET", "/app/me", "")); m.Account.ActiveOrgID != nil {
		t.Errorf("two orgs: active org %v, want none until chosen", m.Account.ActiveOrgID)
	}
	orgs := decodeAs[orgList](t, f.as(login, "GET", "/app/me/orgs", "")).Orgs
	if len(orgs) != 2 {
		t.Fatalf("my orgs: %+v", orgs)
	}
	rec = f.as(login, "POST", "/app/me/active-org", `{"org_id":"`+b.ID.String()+`"}`)
	if m := decodeAs[me](t, rec); rec.Code != http.StatusOK || m.Account.ActiveOrgID == nil || *m.Account.ActiveOrgID != b.ID {
		t.Fatalf("switch: %d %s", rec.Code, rec.Body)
	}
	if m := decodeAs[me](t, f.as(login, "GET", "/app/me", "")); m.Account.ActiveOrgID == nil || *m.Account.ActiveOrgID != b.ID {
		t.Errorf("the switch did not stick: %+v", m.Account)
	}
	// Not a member, unknown, or archived: 404.
	other := testdb.NewTenant(t, f.owner, "other-org").Org.ID
	for _, id := range []uuid.UUID{other, uuid.New()} {
		if rec := f.as(login, "POST", "/app/me/active-org", `{"org_id":"`+id.String()+`"}`); rec.Code != http.StatusNotFound {
			t.Errorf("switch to %s: %d, want 404", id, rec.Code)
		}
	}
	if _, err := f.owner.Exec(context.Background(), `UPDATE orgs SET archived_at = now() WHERE id = $1`, a.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.as(login, "POST", "/app/me/active-org", `{"org_id":"`+a.ID.String()+`"}`); rec.Code != http.StatusNotFound {
		t.Errorf("switch to an archived org: %d, want 404", rec.Code)
	}
	if orgs := decodeAs[orgList](t, f.as(login, "GET", "/app/me/orgs", "")).Orgs; len(orgs) != 1 || orgs[0].ID != b.ID {
		t.Errorf("my orgs leave out the archived one: %+v", orgs)
	}

	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = 'invite.accepted'`).Scan(&n); err != nil || n != 2 {
		t.Errorf("invite.accepted rows: %d %v", n, err)
	}
	// The admin home refetches live (M0-T23): each acceptance, like each
	// create, emits admin.home_changed on the admin's user: topic.
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM events WHERE topic = $1 AND type = 'admin.home_changed'`,
		"user:"+f.world.Admin.ID.String()).Scan(&n); err != nil || n != 4 {
		t.Errorf("admin.home_changed events: %d %v, want 2 creates + 2 acceptances", n, err)
	}
}

func TestAcceptReactivatesAndRefuses(t *testing.T) {
	f := newFixture(t)
	a := f.world.A
	ctx := context.Background()
	// A's professor had been disabled in A: an invite re-activates the membership.
	if _, err := f.owner.Exec(ctx, `UPDATE org_memberships SET status = 'disabled' WHERE org_id = $1 AND professor_id = $2`, a.Org.ID, a.Professor.ID); err != nil {
		t.Fatal(err)
	}
	f.admin("POST", path(a.Org.ID), `{"email":"`+a.Professor.Email+`"}`)
	if rec := f.accept(f.token(t), "", ""); rec.Code != http.StatusOK {
		t.Fatalf("accept: %d %s", rec.Code, rec.Body)
	}
	var status string
	if err := f.owner.QueryRow(ctx, `SELECT status FROM org_memberships WHERE org_id = $1 AND professor_id = $2`, a.Org.ID, a.Professor.ID).Scan(&status); err != nil || status != "active" {
		t.Errorf("membership %q %v, want active", status, err)
	}

	// Revoked and expired links cannot be accepted.
	inv := view(t, f.admin("POST", path(a.Org.ID), `{"email":"r@univ.test"}`))
	tok := f.token(t)
	f.admin("POST", path(a.Org.ID)+"/"+inv.ID.String()+"/revoke", "")
	if rec := f.accept(tok, "R", "long-enough-pw"); errCode(rec) != "invite_revoked" {
		t.Errorf("accept revoked: %d %s", rec.Code, rec.Body)
	}
	f.admin("POST", path(a.Org.ID), `{"email":"x@univ.test"}`)
	tok = f.token(t)
	f.now = f.now.Add(invites.TTL + time.Minute)
	if rec := f.accept(tok, "X", "long-enough-pw"); errCode(rec) != "invite_expired" {
		t.Errorf("accept expired: %d %s", rec.Code, rec.Body)
	}
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM accounts WHERE email IN ('r@univ.test', 'x@univ.test')`).Scan(&n); err != nil || n != 0 {
		t.Errorf("refused acceptances created %d accounts (%v)", n, err)
	}
}

// The key property: a link for an address that already has an account never
// sets a password on it, whatever the request carries.
func TestAcceptNeverTouchesAnExistingAccount(t *testing.T) {
	f := newFixture(t)
	a, b := f.world.A, f.world.B
	ctx := context.Background()
	var before string
	if err := f.owner.QueryRow(ctx, `SELECT coalesce(password_hash, '') FROM accounts WHERE id = $1`, b.Professor.ID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	f.admin("POST", path(a.Org.ID), `{"email":"`+b.Professor.Email+`"}`)
	rec := f.accept(f.token(t), "Attacker", "attacker-password-123")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), invites.AcceptedSignIn) {
		t.Fatalf("accept: %d %s", rec.Code, rec.Body)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.CookieName && c.Value != "" {
			t.Error("a session was started for an existing account")
		}
	}
	var after, name string
	if err := f.owner.QueryRow(ctx, `SELECT coalesce(password_hash, ''), display_name FROM accounts WHERE id = $1`, b.Professor.ID).Scan(&after, &name); err != nil {
		t.Fatal(err)
	}
	if after != before || name == "Attacker" {
		t.Errorf("the existing account changed: hash changed %v, name %q", after != before, name)
	}
	if rec := f.as(nil, "POST", "/app/auth/login", `{"email":"`+b.Professor.Email+`","password":"attacker-password-123"}`); rec.Code == http.StatusOK {
		t.Error("the password sent with the invite logs in")
	}
}

func TestAcceptRefusesNonProfessorsAndDisabled(t *testing.T) {
	f := newFixture(t)
	a, b := f.world.A, f.world.B
	ctx := context.Background()
	// Invited while active, then disabled before accepting.
	f.admin("POST", path(a.Org.ID), `{"email":"`+b.Professor.Email+`"}`)
	tok := f.token(t)
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET status = 'disabled' WHERE id = $1`, b.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.accept(tok, "", ""); errCode(rec) != "account_disabled" {
		t.Errorf("disabled: %d %s", rec.Code, rec.Body)
	}
	// An invite created for an address that later became the admin's.
	f.admin("POST", path(a.Org.ID), `{"email":"future-admin@univ.test"}`)
	tok = f.token(t)
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET email = 'future-admin@univ.test' WHERE id = $1`, f.world.Admin.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.accept(tok, "", ""); errCode(rec) != "not_a_professor" {
		t.Errorf("admin address: %d %s", rec.Code, rec.Body)
	}
}

// A student's address, of this org or another, is never invited (A-T01s):
// not on create, not on resend, and not accepted when the student signed up
// after the invite went out.
func TestStudentAddressIsRefused(t *testing.T) {
	f := newFixture(t)
	a, b := f.world.A, f.world.B
	for _, org := range []uuid.UUID{a.Org.ID, b.Org.ID} {
		rec := f.admin("POST", path(org), `{"email":"`+strings.ToUpper(f.world.StudentA.Email)+`"}`)
		if rec.Code != http.StatusConflict || errCode(rec) != "not_a_professor" || strings.Contains(rec.Body.String(), a.Org.Name) {
			t.Errorf("create: %d %s", rec.Code, rec.Body)
		}
	}

	inv := view(t, f.admin("POST", path(b.Org.ID), `{"email":"later@univ.test"}`))
	tok := f.token(t)
	if _, err := dbq.New(f.owner).CreateAccount(context.Background(), dbq.CreateAccountParams{
		ID: db.NewID(), Kind: db.RoleStudent, OrgID: &a.Org.ID, Email: "Later@univ.test", DisplayName: "Later"}); err != nil {
		t.Fatal(err)
	}
	if rec := f.admin("POST", path(b.Org.ID)+"/"+inv.ID.String()+"/resend", ""); errCode(rec) != "not_a_professor" {
		t.Errorf("resend: %d %s", rec.Code, rec.Body)
	}
	if rec := f.accept(tok, "Later", "long-enough-pw"); rec.Code != http.StatusConflict || errCode(rec) != "not_a_professor" {
		t.Errorf("accept: %d %s", rec.Code, rec.Body)
	}
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM accounts WHERE lower(email) = 'later@univ.test'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("accounts: %d %v", n, err)
	}
}

func TestNewAccountTakesTheInviteLanguage(t *testing.T) {
	f := newFixture(t)
	f.admin("POST", path(f.world.A.Org.ID), `{"email":"arabe@univ.test","locale":"ar"}`)
	if rec := f.accept(f.token(t), "Ostadha", "long-enough-pw"); rec.Code != http.StatusOK {
		t.Fatalf("accept: %d %s", rec.Code, rec.Body)
	}
	var locale string
	if err := f.owner.QueryRow(context.Background(), `SELECT locale FROM accounts WHERE email = 'arabe@univ.test'`).Scan(&locale); err != nil || locale != "ar" {
		t.Errorf("account locale %q %v, want ar", locale, err)
	}
}

// TestAcceptNameParts (NM-T01s): a new professor gives the four parts (the
// Arabic pair optional, both or neither); per-part errors; the account
// stores the parts and the composed full names; /app/me carries them.
func TestAcceptNameParts(t *testing.T) {
	const arF, arL = "نادية", "العلوي"
	f := newFixture(t)
	f.admin("POST", path(f.world.A.Org.ID), `{"email":"parts@univ.test"}`)
	tok := f.token(t)
	accept := func(kv ...string) *httptest.ResponseRecorder {
		body := map[string]string{"token": tok, "password": "long-enough-pw"}
		for i := 0; i+1 < len(kv); i += 2 {
			body[kv[i]] = kv[i+1]
		}
		b, _ := json.Marshal(body)
		return f.as(nil, "POST", "/public/invites/accept", string(b))
	}
	for _, c := range []struct {
		kv   []string
		code string
	}{
		{[]string{"first_name", " ", "last_name", "Alaoui"}, "invalid_first_name"},
		{[]string{"first_name", "Nadia", "last_name", "Alaoui 2"}, "last_name_not_latin"},
		{[]string{"first_name", "Nadia", "last_name", "Alaoui", "first_name_ar", arF}, "invalid_last_name_ar"},
		{[]string{"first_name", "Nadia", "last_name", "Alaoui", "first_name_ar", arF, "last_name_ar", "Alaoui"}, "last_name_ar_not_arabic"},
		// Parts sent: the single display_name does not stand in for them.
		{[]string{"display_name", "Nadia Alaoui", "first_name", "Nadia"}, "invalid_last_name"},
	} {
		if rec := accept(c.kv...); errCode(rec) != c.code {
			t.Errorf("%v: %d %s, want %s", c.kv, rec.Code, rec.Body, c.code)
		}
	}
	rec := accept("first_name", "Nadia", "last_name", " Alaoui", "first_name_ar", arF, "last_name_ar", arL)
	if rec.Code != http.StatusOK {
		t.Fatalf("accept: %d %s", rec.Code, rec.Body)
	}
	m := decodeAs[struct {
		Account struct {
			DisplayName   string  `json:"display_name"`
			DisplayNameAr *string `json:"display_name_ar"`
			FirstName     *string `json:"first_name"`
			LastName      *string `json:"last_name"`
			FirstNameAr   *string `json:"first_name_ar"`
			LastNameAr    *string `json:"last_name_ar"`
		}
	}](t, f.as(sessionCookie(t, rec), "GET", "/app/me", ""))
	a := m.Account
	if a.DisplayName != "Nadia Alaoui" || a.DisplayNameAr == nil || *a.DisplayNameAr != arF+" "+arL || a.FirstName == nil || *a.FirstName != "Nadia" ||
		a.LastName == nil || *a.LastName != "Alaoui" || a.FirstNameAr == nil || *a.FirstNameAr != arF || a.LastNameAr == nil || *a.LastNameAr != arL {
		t.Errorf("me %+v", a)
	}
	var first, last string
	if err := f.owner.QueryRow(context.Background(), `SELECT first_name, last_name FROM accounts WHERE email = 'parts@univ.test'`).Scan(&first, &last); err != nil ||
		first != "Nadia" || last != "Alaoui" {
		t.Errorf("stored: %q %q %v", first, last, err)
	}
}

// TestAcceptNames (N-T01s): a new professor gives the Latin name and an
// optional Arabic one; each script's errors; /app/me carries both.
func TestAcceptNames(t *testing.T) {
	f := newFixture(t)
	f.admin("POST", path(f.world.A.Org.ID), `{"email":"names@univ.test"}`)
	tok := f.token(t)
	accept := func(name, nameAr string) *httptest.ResponseRecorder {
		b, _ := json.Marshal(map[string]string{"token": tok, "display_name": name, "display_name_ar": nameAr, "password": "long-enough-pw"})
		return f.as(nil, "POST", "/public/invites/accept", string(b))
	}
	for _, c := range []struct{ name, nameAr, code string }{
		{"  ", "", "invalid_display_name"},
		{"أستاذة", "", "name_not_latin"},
		{"Prof 2", "", "name_not_latin"},
		{"Prof", "Prof", "name_ar_not_arabic"},
		{"Prof", "أستاذة\u200f", "invalid_name_ar"},
	} {
		if rec := accept(c.name, c.nameAr); errCode(rec) != c.code {
			t.Errorf("%q %q: %d %s, want %s", c.name, c.nameAr, rec.Code, rec.Body, c.code)
		}
	}
	rec := accept("Nadia  Alaoui", "نادية  العلوي")
	if rec.Code != http.StatusOK {
		t.Fatalf("accept: %d %s", rec.Code, rec.Body)
	}
	m := decodeAs[struct {
		Account struct {
			DisplayName   string  `json:"display_name"`
			DisplayNameAr *string `json:"display_name_ar"`
		}
	}](t, f.as(sessionCookie(t, rec), "GET", "/app/me", ""))
	if m.Account.DisplayName != "Nadia Alaoui" || m.Account.DisplayNameAr == nil || *m.Account.DisplayNameAr != "نادية العلوي" {
		t.Errorf("me %+v", m.Account)
	}
	// The audit names no name.
	for _, meta := range f.audit(t, f.world.A.Org.ID) {
		if strings.Contains(meta, "Nadia") || strings.Contains(meta, "نادية") {
			t.Errorf("a name in the audit: %s", meta)
		}
	}
}
