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
	f := &fixture{h: mux, svc: invites.New(api, invites.Config{BaseURL: base + "/"}), owner: owner, world: authztest.NewWorld(t, authn, owner), now: time.Now()}
	f.svc.SetClock(func() time.Time { return f.now })
	f.svc.Routes(reg)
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
