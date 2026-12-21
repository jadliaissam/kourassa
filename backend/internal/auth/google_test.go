package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth/googlefake"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

type googleEnv struct {
	*env
	fake *googlefake.Server
}

func newGoogleEnv(t *testing.T, mut ...func(*config.Config)) *googleEnv {
	t.Helper()
	fake := googlefake.New()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	fake.Issuer, fake.ClientSecret = srv.URL, "test-secret"
	e := newEnv(t, append([]func(*config.Config){func(c *config.Config) {
		c.GoogleClientID, c.GoogleClientSecret, c.GoogleIssuerURL = "test-client", "test-secret", srv.URL
		c.LoginRatePerMin, c.GoogleStartRatePerMin, c.SignupRatePerMin = 1000, 1000, 1000
	}}, mut...)...)
	mux := e.h.(*http.ServeMux)
	mux.Handle("POST /app/auth/google/start", httpx.Handle(e.svc.HandleGoogleStart))
	mux.Handle("GET "+GoogleCallbackPath, httpx.Handle(e.svc.HandleGoogleCallback))
	return &googleEnv{env: e, fake: fake}
}

// start runs the start route: the provider URL and the flow cookie.
func (e *googleEnv) start(body string) (string, *http.Cookie) {
	e.t.Helper()
	rec := e.do("POST", "/app/auth/google/start", body)
	var b struct{ URL string }
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil || rec.Code != http.StatusOK {
		e.t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == googleCookie {
			if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.MaxAge != 600 {
				e.t.Fatalf("flow cookie %+v", c)
			}
			return b.URL, c
		}
	}
	e.t.Fatal("no flow cookie")
	return "", nil
}

func (e *googleEnv) approve(authURL string, u googlefake.User) string {
	e.t.Helper()
	back, err := e.fake.Approve(authURL, u)
	if err != nil {
		e.t.Fatal(err)
	}
	return back
}

func (e *googleEnv) callback(back string, c *http.Cookie) *httptest.ResponseRecorder {
	e.t.Helper()
	u, err := url.Parse(back)
	if err != nil {
		e.t.Fatal(err)
	}
	rec := e.do("GET", u.RequestURI(), "", withCookie(c))
	if rec.Code != http.StatusSeeOther {
		e.t.Fatalf("callback: %d %s", rec.Code, rec.Body)
	}
	return rec
}

func (e *googleEnv) signIn(u googlefake.User, body string) *httptest.ResponseRecorder {
	e.t.Helper()
	authURL, c := e.start(body)
	return e.callback(e.approve(authURL, u), c)
}

func hasSession(rec *httptest.ResponseRecorder) bool {
	return slices.ContainsFunc(rec.Result().Cookies(), func(c *http.Cookie) bool { return c.Name == CookieName && c.Value != "" })
}

func wantError(t *testing.T, rec *httptest.ResponseRecorder, code string) {
	t.Helper()
	if loc := rec.Header().Get("Location"); loc != "/login?google_error="+code || hasSession(rec) {
		t.Errorf("want %s: location %q, session %v", code, loc, hasSession(rec))
	}
}

func (e *googleEnv) sub(email string) (sub string) {
	e.t.Helper()
	if err := e.owner.QueryRow(context.Background(), `SELECT coalesce(google_sub, '') FROM accounts WHERE email = $1`, email).Scan(&sub); err != nil {
		e.t.Fatal(err)
	}
	return sub
}

func (e *googleEnv) count(query string) (n int) {
	e.t.Helper()
	if err := e.owner.QueryRow(context.Background(), query).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func TestGoogleSignInLinksThenKnowsBySubject(t *testing.T) {
	e := newGoogleEnv(t)
	e.account(db.RoleProfessor, "prof@example.test", testPassword)

	authURL, c := e.start(`{"return_to":"/workspace/x?tab=1"}`)
	q, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{
		"scope": "openid email profile", "code_challenge_method": "S256", "client_id": "test-client",
		"redirect_uri": "http://localhost:5173/app/auth/google/callback",
	} {
		if got := q.Query().Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if q.Query().Get("state") == "" || q.Query().Get("nonce") == "" || q.Query().Get("code_challenge") == "" {
		t.Error("missing state, nonce or challenge")
	}
	back := e.approve(authURL, googlefake.User{Subject: "sub-1", Email: "Prof@Example.test", EmailVerified: true, HostedDomain: "example.TEST"})
	rec := e.callback(back, c)
	if loc := rec.Header().Get("Location"); loc != "/workspace/x?tab=1" || !hasSession(rec) {
		t.Fatalf("location %q, session %v", loc, hasSession(rec))
	}
	if me := e.me(sessionCookie(t, rec)); me.Code != http.StatusOK || !strings.Contains(me.Body.String(), "prof@example.test") {
		t.Errorf("me: %d %s", me.Code, me.Body)
	}
	if got := e.sub("prof@example.test"); got != "sub-1" {
		t.Errorf("google_sub %q", got)
	}
	// The code is single use.
	wantError(t, e.do("GET", mustURI(t, back), "", withCookie(c)), "google_failed&returnTo=%2Fworkspace%2Fx%3Ftab%3D1")
	// Known by subject, even with another, unverified address.
	rec = e.signIn(googlefake.User{Subject: "sub-1", Email: "new@example.test"}, `{}`)
	if rec.Header().Get("Location") != "/workspace" || !hasSession(rec) {
		t.Errorf("by subject: %q", rec.Header().Get("Location"))
	}
	// Another identity with the same address is not linked over it.
	wantError(t, e.signIn(googlefake.User{Subject: "sub-2", Email: "prof@example.test", EmailVerified: true, HostedDomain: "example.test"}, `{}`), GoogleAccountMismatch)
	if got := e.sub("prof@example.test"); got != "sub-1" {
		t.Errorf("google_sub overwritten: %q", got)
	}
	// The password still works.
	if rec := e.login("prof@example.test", testPassword); rec.Code != http.StatusOK {
		t.Errorf("password login: %d", rec.Code)
	}
	if n := e.count(`SELECT count(*) FROM audit_log WHERE action = 'auth.google_linked'`); n != 1 {
		t.Errorf("links audited: %d", n)
	}
	if n := e.count(`SELECT count(*) FROM audit_log WHERE action = 'auth.login' AND meta->>'method' = 'google'`); n != 2 {
		t.Errorf("google logins audited: %d", n)
	}
	if n := e.count(`SELECT count(*) FROM audit_log WHERE action = 'auth.login_failed' AND meta->>'method' = 'google'`); n != 1 {
		t.Errorf("google failures audited: %d", n)
	}
}

func mustURI(t *testing.T, raw string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u.RequestURI()
}

func TestGoogleSignInRefusals(t *testing.T) {
	e := newGoogleEnv(t)
	e.account(db.RolePlatformAdmin, "admin@example.test", testPassword)
	e.account(db.RoleProfessor, "off@example.test", testPassword)
	e.account(db.RoleProfessor, "leaving@example.test", testPassword)
	e.account(db.RoleProfessor, "unlinked@example.test", testPassword)
	e.account(db.RoleStudent, "student@example.test", testPassword)
	for email, st := range map[string]string{"off@example.test": "disabled", "leaving@example.test": "pending_deletion"} {
		if _, err := e.owner.Exec(context.Background(), `UPDATE accounts SET status = $2 WHERE email = $1`, email, st); err != nil {
			t.Fatal(err)
		}
	}
	before := e.count(`SELECT count(*) FROM accounts`)
	for _, c := range []struct {
		email    string
		verified bool
		code     string
	}{
		{"nobody@example.test", true, googleNeedClassLink},
		{"unlinked@example.test", false, GoogleUnverifiedEmail},
		{"admin@example.test", true, googlePasswordOnly},
		{"off@example.test", true, googleAccountDisabled},
		{"leaving@example.test", true, googleAccountDisabled},
	} {
		wantError(t, e.signIn(googlefake.User{Subject: "s-" + c.email, Email: c.email, EmailVerified: c.verified, HostedDomain: "example.test"}, `{}`), c.code)
	}
	if n := e.count(`SELECT count(*) FROM accounts WHERE google_sub IS NOT NULL`); n != 0 {
		t.Errorf("%d accounts linked by a refusal", n)
	}
	if n := e.count(`SELECT count(*) FROM accounts`); n != before {
		t.Errorf("accounts %d -> %d: Google must create none", before, n)
	}
}

func TestGoogleTokenVerification(t *testing.T) {
	e := newGoogleEnv(t)
	e.account(db.RoleProfessor, "prof@example.test", testPassword)
	u := googlefake.User{Subject: "sub-1", Email: "prof@example.test", EmailVerified: true, HostedDomain: "example.test"}
	claim := func(k string, v any) func() {
		return func() { e.fake.Mutate = func(c map[string]any) { c[k] = v } }
	}
	for name, set := range map[string]func(){
		"issuer":   claim("iss", "https://evil.example"),
		"audience": claim("aud", "other"),
		"azp":      claim("azp", "other"),
		"expired":  claim("exp", time.Now().Add(-time.Hour).Unix()),
		"nonce":    claim("nonce", "other"),
		"subject":  claim("sub", ""),
		"key":      func() { e.fake.ForeignKey = true },
	} {
		e.fake.Mutate, e.fake.ForeignKey = nil, false
		set()
		t.Run(name, func(t *testing.T) { wantError(t, e.signIn(u, `{}`), googleFailed) })
	}
	if got := e.sub("prof@example.test"); got != "" {
		t.Errorf("linked from a bad token: %q", got)
	}
}

func TestGoogleFlowIsBoundToTheBrowser(t *testing.T) {
	e := newGoogleEnv(t)
	e.account(db.RoleProfessor, "prof@example.test", testPassword)
	u := googlefake.User{Subject: "sub-1", Email: "prof@example.test", EmailVerified: true, HostedDomain: "example.test"}
	authURL, c := e.start(`{}`)
	back := e.approve(authURL, u)
	wantError(t, e.callback(back, nil), googleFailed)
	// Another browser's flow: a wrong state, which keeps the cookie.
	_, other := e.start(`{}`)
	rec := e.callback(back, other)
	wantError(t, rec, googleFailed)
	if h := rec.Header()["Set-Cookie"]; len(h) != 0 {
		t.Errorf("a wrong state touched cookies: %v", h)
	}
	// The right state with another flow's PKCE verifier does not redeem the code.
	authURL2, c2 := e.start(`{}`)
	q, err := url.Parse(authURL2)
	if err != nil {
		t.Fatal(err)
	}
	b, err := url.Parse(back)
	if err != nil {
		t.Fatal(err)
	}
	stolen := url.Values{"code": {b.Query().Get("code")}, "state": {q.Query().Get("state")}}
	wantError(t, e.callback(GoogleCallbackPath+"?"+stolen.Encode(), c2), googleFailed)
	// Cancelled at Google.
	authURL3, c3 := e.start(`{}`)
	q3, err := url.Parse(authURL3)
	if err != nil {
		t.Fatal(err)
	}
	wantError(t, e.callback(GoogleCallbackPath+"?error=access_denied&state="+q3.Query().Get("state"), c3), googleCancelled)
	// The flow expires.
	authURL4, c4 := e.start(`{}`)
	back4 := e.approve(authURL4, u)
	e.now = e.now.Add(googleFlowTTL)
	wantError(t, e.callback(back4, c4), googleFailed)
	if hasSession(e.callback(back, c)) {
		t.Error("an old flow signed in")
	}
}

func TestGoogleReturnPathAndRateLimit(t *testing.T) {
	for v, want := range map[string]string{
		"/workspace": "/workspace", "/join?code=a%20b#x": "/join?code=a%20b#x",
		"": "", "https://evil.example": "", "//evil.example": "", `/\evil.example`: "", "evil": "", "/a\r\nb": "",
		"/\t/evil.example": "", "/login?x=1": "", "/" + strings.Repeat("a", maxReturnToLen): "",
	} {
		if got := safeReturnPath(v); got != want {
			t.Errorf("safeReturnPath(%q) = %q, want %q", v, got, want)
		}
	}
	e := newGoogleEnv(t, func(c *config.Config) { c.LoginRatePerMin, c.GoogleStartRatePerMin = 2, 2 })
	u := googlefake.User{Subject: "s", Email: "nobody@example.test", EmailVerified: true}
	wantError(t, e.signIn(u, `{"return_to":"//evil.example"}`), googleNeedClassLink)
	authURL, c := e.start(`{}`)
	if rec := e.do("POST", "/app/auth/google/start", `{}`); rec.Code != http.StatusTooManyRequests {
		t.Errorf("third start: %d", rec.Code)
	}
	// The callback shares the password login's limit.
	if rec := e.login("nobody@example.test", testPassword); rec.Code != http.StatusUnauthorized {
		t.Fatalf("login: %d", rec.Code)
	}
	wantError(t, e.callback(e.approve(authURL, u), c), googleRateLimited)
}

func TestGoogleOff(t *testing.T) {
	svc := New(config.Default(), nil)
	if svc.GoogleEnabled() {
		t.Fatal("on without a client")
	}
	rec := httptest.NewRecorder()
	err := svc.HandleProviders(rec, httptest.NewRequest("GET", "/public/auth/providers", nil))
	if err != nil || strings.TrimSpace(rec.Body.String()) != `{"google":false,"google_native":false}` {
		t.Errorf("providers: %v %s", err, rec.Body)
	}
}

// An existing account is linked by email only when Google runs the address.
func TestGoogleLinksOnlyAuthoritativeAddresses(t *testing.T) {
	e := newGoogleEnv(t)
	for _, c := range []struct {
		email, hd string
		linked    bool
	}{
		{"a@gmail.com", "", true},
		{"b@GoogleMail.com", "", true},
		{"c@school.test", "School.test", true},
		{"d@school.test", "", false},
		{"e@school.test", "other.test", false},
		{"f@notgmail.com", "", false},
		{"g@sub.school.test", "school.test", false},
	} {
		e.account(db.RoleProfessor, c.email, testPassword)
		u := googlefake.User{Subject: "s-" + c.email, Email: c.email, EmailVerified: true, HostedDomain: c.hd}
		rec := e.signIn(u, `{}`)
		if !c.linked {
			wantError(t, rec, googleNotLinkable)
		} else if !hasSession(rec) {
			t.Errorf("%s: %q", c.email, rec.Header().Get("Location"))
		}
		if got := e.sub(c.email); (got != "") != c.linked {
			t.Errorf("%s: google_sub %q", c.email, got)
		}
	}
	// Once linked, the subject is enough.
	if _, err := e.owner.Exec(context.Background(), `UPDATE accounts SET google_sub = 'known' WHERE email = 'd@school.test'`); err != nil {
		t.Fatal(err)
	}
	if rec := e.signIn(googlefake.User{Subject: "known", Email: "d@school.test", EmailVerified: true}, `{}`); !hasSession(rec) {
		t.Errorf("linked account: %q", rec.Header().Get("Location"))
	}
}

func TestLinkGoogleRestoresTheScope(t *testing.T) {
	e := newGoogleEnv(t)
	a := e.account(db.RoleProfessor, "prof@example.test", testPassword)
	err := db.InTx(context.Background(), e.svc.pool, db.Scope{}, func(tx pgx.Tx) error {
		for range 2 { // a first link, then an already linked account
			if err := LinkGoogle(context.Background(), tx, a.ID, "sub-1", ""); err != nil {
				return err
			}
			var after string
			if err := tx.QueryRow(context.Background(), `SELECT coalesce(current_setting('app.account_id', true), '')`).Scan(&after); err != nil {
				return err
			}
			if after == a.ID.String() {
				t.Errorf("app.account_id left at %q", after)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
