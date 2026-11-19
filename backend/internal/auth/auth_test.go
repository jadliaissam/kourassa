package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) {
	argonMemoryKiB = 1024 // production hashes 64 MiB; this keeps the -race suite fast
	testdb.Main(m)
}

const testPassword = "correct horse battery"

// env is a Service on the restricted request role of a fresh database, behind
// the real routes, with a controllable clock.
type env struct {
	t      *testing.T
	svc    *Service
	h      http.Handler
	owner  *pgxpool.Pool // schema owner: seeding and inspection
	now    time.Time
	hasher *Hasher
}

func newEnv(t *testing.T, mut ...func(*config.Config)) *env {
	t.Helper()
	cfg := config.Default()
	for _, m := range mut {
		m(&cfg)
	}
	owner, api := testdb.NewAPI(t)
	e := &env{t: t, owner: owner, now: time.Now().Truncate(time.Second), hasher: NewHasher(2)}
	e.svc = New(cfg, api)
	e.svc.now = func() time.Time { return e.now }
	e.svc.limiter.now = e.svc.now
	mux := http.NewServeMux()
	mux.Handle("POST /app/auth/login", httpx.Handle(e.svc.HandleLogin))
	mux.Handle("POST /app/auth/logout", httpx.Handle(e.svc.HandleLogout))
	mux.Handle("GET /app/me", httpx.Handle(e.svc.RequireSession(e.svc.HandleMe)))
	e.h = mux
	return e
}

func (e *env) account(kind, email, password string) dbq.Account {
	e.t.Helper()
	var hash *string
	if password != "" {
		h, err := e.hasher.Hash(context.Background(), password)
		if err != nil {
			e.t.Fatal(err)
		}
		hash = &h
	}
	var org *uuid.UUID
	if kind == db.RoleStudent {
		o, err := dbq.New(e.owner).CreateOrg(context.Background(), dbq.CreateOrgParams{ID: db.NewID(), Name: "O", Slug: "o-" + uuid.NewString()[:8], Timezone: "Africa/Casablanca", LocaleDefault: "fr"})
		if err != nil {
			e.t.Fatal(err)
		}
		org = &o.ID
	}
	a, err := dbq.New(e.owner).CreatePasswordAccount(context.Background(), dbq.CreatePasswordAccountParams{
		ID: db.NewID(), Kind: kind, OrgID: org, Email: email, PasswordHash: hash, DisplayName: "Test " + kind,
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return a
}

func (e *env) do(method, path, body string, mut ...func(*http.Request)) *httptest.ResponseRecorder {
	e.t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = "192.0.2.1:4321"
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for _, m := range mut {
		m(r)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	return rec
}

func creds(email, password string) string {
	b, _ := json.Marshal(map[string]string{"email": email, "password": password})
	return string(b)
}

func (e *env) login(email, password string) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.do("POST", "/app/auth/login", creds(email, password))
}

func withCookie(c *http.Cookie) func(*http.Request) {
	return func(r *http.Request) {
		if c != nil {
			r.AddCookie(c)
		}
	}
}

func sessionCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == CookieName {
			return c
		}
	}
	t.Fatalf("no %s cookie in %v", CookieName, rec.Result().Header["Set-Cookie"])
	return nil
}

func (e *env) me(c *http.Cookie) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.do("GET", "/app/me", "", withCookie(c))
}

func (e *env) auditActions() []string {
	e.t.Helper()
	rows, err := e.owner.Query(context.Background(), `SELECT action FROM audit_log ORDER BY at, id`)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, a)
	}
	return out
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var b struct{ Error struct{ Code string } }
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatalf("body %q: %v", rec.Body, err)
	}
	return b.Error.Code
}

func TestLoginAndMe(t *testing.T) {
	e := newEnv(t)
	prof := e.account(db.RoleProfessor, "Prof@Example.test", testPassword)
	rec := e.login("  prof@example.TEST ", testPassword) // trimmed, case-insensitive
	if rec.Code != http.StatusOK {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	c := sessionCookie(t, rec)
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Domain != "" {
		t.Errorf("cookie flags: %+v", c)
	}
	if want := int((168 * time.Hour).Seconds()); c.MaxAge != want {
		t.Errorf("cookie Max-Age %d, want %d", c.MaxAge, want)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("login Cache-Control %q", cc)
	}
	if strings.Contains(rec.Body.String(), "password") {
		t.Errorf("login body mentions the password: %s", rec.Body)
	}

	me := e.me(c)
	if me.Code != http.StatusOK {
		t.Fatalf("me: %d %s", me.Code, me.Body)
	}
	var got struct{ Account accountView }
	if err := json.Unmarshal(me.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Account.ID != prof.ID || got.Account.Kind != db.RoleProfessor || got.Account.Email != "Prof@Example.test" ||
		got.Account.Locale != "fr" || got.Account.ActiveOrgID != nil {
		t.Errorf("me: %+v", got.Account)
	}
	var last *time.Time
	if err := e.owner.QueryRow(context.Background(), `SELECT last_seen_at FROM accounts WHERE id = $1`, prof.ID).Scan(&last); err != nil || last == nil {
		t.Errorf("last_seen_at not set: %v %v", last, err)
	}
	if a := e.auditActions(); len(a) != 1 || a[0] != "auth.login" {
		t.Errorf("audit: %v", a)
	}
}

func TestMeRequiresSession(t *testing.T) {
	e := newEnv(t)
	if rec := e.me(nil); rec.Code != http.StatusUnauthorized || errorCode(t, rec) != "unauthenticated" {
		t.Errorf("no cookie: %d %s", rec.Code, rec.Body)
	}
	rec := e.me(&http.Cookie{Name: CookieName, Value: "bogus"})
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("bogus cookie: %d", rec.Code)
	}
	if c := sessionCookie(t, rec); c.MaxAge >= 0 {
		t.Errorf("stale cookie not cleared: %+v", c)
	}
}

func TestSessionTokenIsHashedAtRest(t *testing.T) {
	e := newEnv(t)
	e.account(db.RoleProfessor, "p@example.test", testPassword)
	c := sessionCookie(t, e.login("p@example.test", testPassword))
	var n int
	err := e.owner.QueryRow(context.Background(), `SELECT count(*) FROM sessions WHERE token_hash = $1 AND ip = '192.0.2.1'`, hashToken(c.Value)).Scan(&n)
	if err != nil || n != 1 {
		t.Fatalf("session by hash: %d %v", n, err)
	}
	if len(c.Value) < 43 {
		t.Errorf("token too short: %d chars", len(c.Value))
	}
}

func TestLoginFailuresAreIndistinguishableAndAudited(t *testing.T) {
	e := newEnv(t)
	prof := e.account(db.RoleProfessor, "p@example.test", testPassword)
	e.account(db.RoleProfessor, "nopw@example.test", "")
	disabled := e.account(db.RoleProfessor, "off@example.test", testPassword)
	if _, err := e.owner.Exec(context.Background(), `UPDATE accounts SET status = 'disabled' WHERE id = $1`, disabled.ID); err != nil {
		t.Fatal(err)
	}
	e.svc.limiter.limit = 100

	var first string
	for i, c := range []struct{ email, pw string }{
		{"p@example.test", "wrong password!"},
		{"nobody@example.test", testPassword},
		{"nopw@example.test", testPassword},
		{"off@example.test", testPassword}, // right password, disabled account
	} {
		rec := e.login(c.email, c.pw)
		if rec.Code != http.StatusUnauthorized || errorCode(t, rec) != "invalid_credentials" {
			t.Fatalf("%s: %d %s", c.email, rec.Code, rec.Body)
		}
		if i == 0 {
			first = rec.Body.String()
		} else if rec.Body.String() != first {
			t.Errorf("%s: response differs from the wrong-password one: %s vs %s", c.email, rec.Body, first)
		}
		if len(rec.Result().Cookies()) != 0 {
			t.Errorf("%s: failed login set a cookie", c.email)
		}
	}

	rows, err := e.owner.Query(context.Background(), `SELECT action, target_id, meta::text FROM audit_log ORDER BY at, id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var reasons []string
	for rows.Next() {
		var action, meta string
		var target *uuid.UUID
		if err := rows.Scan(&action, &target, &meta); err != nil {
			t.Fatal(err)
		}
		if action != "auth.login_failed" {
			t.Errorf("action %s", action)
		}
		if strings.Contains(meta, "@") || strings.Contains(meta, testPassword) {
			t.Errorf("audit meta holds PII: %s", meta)
		}
		var m struct{ Reason string }
		_ = json.Unmarshal([]byte(meta), &m)
		reasons = append(reasons, m.Reason)
		if m.Reason == "bad_password" && (target == nil || *target != prof.ID) {
			t.Errorf("bad_password target %v, want %s", target, prof.ID)
		}
		if m.Reason == "unknown_account" && target != nil {
			t.Errorf("unknown account has target %v", target)
		}
	}
	if got, want := strings.Join(reasons, ","), "bad_password,unknown_account,no_password,inactive"; got != want {
		t.Errorf("reasons %s, want %s", got, want)
	}
}

func TestLoginRequestValidation(t *testing.T) {
	e := newEnv(t)
	post := func(ct, body string) *httptest.ResponseRecorder {
		return e.do("POST", "/app/auth/login", body, func(r *http.Request) {
			if ct == "" {
				r.Header.Del("Content-Type")
			} else {
				r.Header.Set("Content-Type", ct)
			}
		})
	}
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"form encoded":  post("application/x-www-form-urlencoded", "email=a&password=b"),
		"no type":       post("", creds("a@b.test", "pw")),
		"not json":      post("application/json", "{"),
		"unknown field": post("application/json", `{"email":"a@b.test","password":"x","admin":true}`),
		"trailing data": post("application/json", creds("a@b.test", "x")+`{}`),
		"empty":         post("application/json", creds("", "")),
		"huge password": post("application/json", creds("a@b.test", strings.Repeat("x", 2000))),
	} {
		if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "bad_request" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := e.do("GET", "/app/auth/login", ""); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET login: %d", rec.Code)
	}
}

func TestLoginRateLimit(t *testing.T) {
	e := newEnv(t, func(c *config.Config) { c.LoginRatePerMin = 3 })
	e.account(db.RoleProfessor, "p@example.test", testPassword)
	for i := range 3 {
		if rec := e.login("p@example.test", "wrong password!"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: %d", i, rec.Code)
		}
	}
	rec := e.login("p@example.test", testPassword) // even the right password is refused now
	if rec.Code != http.StatusTooManyRequests || errorCode(t, rec) != "rate_limited" {
		t.Fatalf("4th attempt: %d %s", rec.Code, rec.Body)
	}
	if ra := rec.Header().Get("Retry-After"); ra != "60" {
		t.Errorf("Retry-After %q, want 60", ra)
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Error("rate-limited response set a cookie")
	}
	other := e.do("POST", "/app/auth/login", creds("p@example.test", testPassword), func(r *http.Request) { r.RemoteAddr = "192.0.2.77:1" })
	if other.Code != http.StatusOK {
		t.Errorf("another IP is limited too: %d", other.Code)
	}
	e.now = e.now.Add(61 * time.Second)
	if rec := e.login("p@example.test", testPassword); rec.Code != http.StatusOK {
		t.Errorf("after the window: %d %s", rec.Code, rec.Body)
	}
}

// X-Real-IP is only honored behind the trusted proxy; otherwise a client could
// pick its own rate-limit bucket.
func TestLoginRateLimitClientIP(t *testing.T) {
	spread := func(e *env) (statuses []int) {
		for i := range 3 {
			ip := "198.51.100." + string(rune('1'+i))
			rec := e.do("POST", "/app/auth/login", creds("x@example.test", "wrong password!"), func(r *http.Request) { r.Header.Set("X-Real-IP", ip) })
			statuses = append(statuses, rec.Code)
		}
		return statuses
	}
	untrusted := newEnv(t, func(c *config.Config) { c.LoginRatePerMin = 2 })
	if got := spread(untrusted); got[2] != http.StatusTooManyRequests {
		t.Errorf("untrusted proxy headers: statuses %v, want the 3rd refused", got)
	}
	trusted := newEnv(t, func(c *config.Config) { c.LoginRatePerMin = 2; c.TrustProxyHeaders = true })
	if got := spread(trusted); got[2] != http.StatusUnauthorized {
		t.Errorf("trusted proxy headers: statuses %v, want none refused", got)
	}
}

func TestSlidingExpiry(t *testing.T) {
	e := newEnv(t)
	e.account(db.RoleProfessor, "p@example.test", testPassword)
	login := e.login("p@example.test", testPassword)
	c := sessionCookie(t, login)
	expires := func() time.Time {
		var x time.Time
		if err := e.owner.QueryRow(context.Background(), `SELECT expires_at FROM sessions WHERE token_hash = $1`, hashToken(c.Value)).Scan(&x); err != nil {
			t.Fatal(err)
		}
		return x
	}
	ttl := 168 * time.Hour
	start := expires()
	if !start.Equal(e.now.Add(ttl)) {
		t.Fatalf("initial expiry %s, want %s", start, e.now.Add(ttl))
	}

	// Within the touch interval nothing is written and no cookie is reissued.
	e.now = e.now.Add(30 * time.Second)
	rec := e.me(c)
	if rec.Code != http.StatusOK || len(rec.Result().Cookies()) != 0 || !expires().Equal(start) {
		t.Fatalf("within interval: %d cookies=%v expiry moved=%v", rec.Code, rec.Result().Cookies(), !expires().Equal(start))
	}

	// Later use pushes the expiry out and reissues the cookie.
	e.now = e.now.Add(2 * time.Minute)
	rec = e.me(c)
	if rec.Code != http.StatusOK {
		t.Fatalf("after interval: %d", rec.Code)
	}
	if want := e.now.Add(ttl); !expires().Equal(want) {
		t.Errorf("expiry %s, want %s", expires(), want)
	}
	if re := sessionCookie(t, rec); re.Value != c.Value || re.MaxAge != int(ttl.Seconds()) || !re.HttpOnly {
		t.Errorf("reissued cookie: %+v", re)
	}

	// Idle for longer than the TTL: the session is dead (and the cookie cleared).
	e.now = e.now.Add(ttl + time.Second)
	rec = e.me(c)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("after expiry: %d", rec.Code)
	}
	if cc := sessionCookie(t, rec); cc.MaxAge >= 0 {
		t.Errorf("cookie not cleared: %+v", cc)
	}
}

// The admin session ends 12 h after login, however active the admin is.
func TestAdminSessionDoesNotSlide(t *testing.T) {
	e := newEnv(t)
	e.account(db.RolePlatformAdmin, "admin@example.test", testPassword)
	c := sessionCookie(t, e.login("admin@example.test", testPassword))
	if want := int((12 * time.Hour).Seconds()); c.MaxAge != want {
		t.Errorf("admin cookie Max-Age %d, want %d", c.MaxAge, want)
	}
	for range 3 { // active every 3 h
		e.now = e.now.Add(3 * time.Hour)
		if rec := e.me(c); rec.Code != http.StatusOK || len(rec.Result().Cookies()) != 0 {
			t.Fatalf("at %s: %d, cookies %v", e.now.Format(time.TimeOnly), rec.Code, rec.Result().Cookies())
		}
	}
	e.now = e.now.Add(3*time.Hour + time.Minute) // 12 h 1 min after login
	if rec := e.me(c); rec.Code != http.StatusUnauthorized {
		t.Errorf("after 12 h: %d, want 401", rec.Code)
	}
}

func TestLogout(t *testing.T) {
	e := newEnv(t)
	e.account(db.RoleProfessor, "p@example.test", testPassword)
	c := sessionCookie(t, e.login("p@example.test", testPassword))
	other := sessionCookie(t, e.login("p@example.test", testPassword)) // a second device

	rec := e.do("POST", "/app/auth/logout", "", withCookie(c))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("logout: %d %s", rec.Code, rec.Body)
	}
	if cc := sessionCookie(t, rec); cc.MaxAge >= 0 || cc.Value != "" {
		t.Errorf("cookie not cleared: %+v", cc)
	}
	// The browser drops the account's cache and storage too (M8-T09, privacy/privacy).
	if got := rec.Header().Get("Clear-Site-Data"); got != `"cache", "storage"` {
		t.Errorf("Clear-Site-Data: %q", got)
	}
	if rec := e.me(c); rec.Code != http.StatusUnauthorized {
		t.Errorf("session usable after logout: %d", rec.Code)
	}
	if rec := e.me(other); rec.Code != http.StatusOK {
		t.Errorf("logout ended another device's session: %d", rec.Code)
	}
	var n int
	if err := e.owner.QueryRow(context.Background(), `SELECT count(*) FROM sessions WHERE token_hash = $1`, hashToken(c.Value)).Scan(&n); err != nil || n != 0 {
		t.Errorf("session row kept: %d %v", n, err)
	}
	if a := e.auditActions(); strings.Join(a, ",") != "auth.login,auth.login,auth.logout" {
		t.Errorf("audit: %v", a)
	}

	// Logging out again, or without a cookie, is harmless.
	for _, ck := range []*http.Cookie{c, nil} {
		if rec := e.do("POST", "/app/auth/logout", "", withCookie(ck)); rec.Code != http.StatusNoContent {
			t.Errorf("repeat logout: %d", rec.Code)
		}
	}
}

// Logout deletes the row even when Resolve would refuse the session, so
// re-enabling the account does not bring the session back.
func TestLogoutOfDisabledAccountDeletesSession(t *testing.T) {
	e := newEnv(t)
	prof := e.account(db.RoleProfessor, "p@example.test", testPassword)
	c := sessionCookie(t, e.login("p@example.test", testPassword))
	if _, err := e.owner.Exec(context.Background(), `UPDATE accounts SET status = 'disabled' WHERE id = $1`, prof.ID); err != nil {
		t.Fatal(err)
	}
	if rec := e.do("POST", "/app/auth/logout", "", withCookie(c)); rec.Code != http.StatusNoContent {
		t.Fatalf("logout: %d", rec.Code)
	}
	if _, err := e.owner.Exec(context.Background(), `UPDATE accounts SET status = 'active' WHERE id = $1`, prof.ID); err != nil {
		t.Fatal(err)
	}
	if rec := e.me(c); rec.Code != http.StatusUnauthorized {
		t.Errorf("session came back after re-enabling: %d", rec.Code)
	}
}

// A client that disconnects mid-login must not make the failed attempt
// unaudited.
func TestFailedLoginAuditedAfterClientCancel(t *testing.T) {
	e := newEnv(t)
	e.account(db.RoleProfessor, "p@example.test", testPassword)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	e.svc.auditLoginFailure(ctx, nil, "unknown_account")
	if a := e.auditActions(); len(a) != 1 || a[0] != "auth.login_failed" {
		t.Errorf("audit after a cancelled context: %v", a)
	}
}

// A corrupt stored hash fails like a wrong password instead of a 500.
func TestMalformedStoredHashIsAFailedLogin(t *testing.T) {
	e := newEnv(t)
	prof := e.account(db.RoleProfessor, "p@example.test", testPassword)
	if _, err := e.owner.Exec(context.Background(), `UPDATE accounts SET password_hash = 'garbage' WHERE id = $1`, prof.ID); err != nil {
		t.Fatal(err)
	}
	if rec := e.login("p@example.test", testPassword); rec.Code != http.StatusUnauthorized || errorCode(t, rec) != "invalid_credentials" {
		t.Errorf("malformed hash: %d %s", rec.Code, rec.Body)
	}
}

func TestLimitKey(t *testing.T) {
	for in, want := range map[string]string{
		"192.0.2.1":               "192.0.2.1",
		"2001:db8:1:2:aaaa::1":    "2001:db8:1:2::/64",
		"2001:db8:1:2:bbbb::ffff": "2001:db8:1:2::/64", // same /64, same bucket
	} {
		if got := LimitKey(netip.MustParseAddr(in)); got != want {
			t.Errorf("LimitKey(%s) = %s, want %s", in, got, want)
		}
	}
}

// Over plain http (COOKIE_SECURE=false) the cookie keeps the old name: a
// browser refuses a __Host- cookie without Secure (M8-T09).
func TestCookieSecureFlagFollowsConfig(t *testing.T) {
	e := newEnv(t, func(c *config.Config) { c.CookieSecure = false })
	e.account(db.RoleProfessor, "p@example.test", testPassword)
	rec := e.login("p@example.test", testPassword)
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != LegacyCookieName || cookies[0].Secure || !cookies[0].HttpOnly {
		t.Fatalf("cookies: %v", rec.Result().Header["Set-Cookie"])
	}
	if rec := e.me(&http.Cookie{Name: LegacyCookieName, Value: cookies[0].Value}); rec.Code != http.StatusOK || len(rec.Result().Cookies()) != 0 {
		t.Errorf("me over http: %d %v", rec.Code, rec.Result().Header["Set-Cookie"])
	}
	rec = e.do("POST", "/app/auth/logout", "", withCookie(&http.Cookie{Name: LegacyCookieName, Value: cookies[0].Value}))
	if c := setCookies(rec)[LegacyCookieName]; rec.Code != http.StatusNoContent || c == nil || c.MaxAge >= 0 || setCookies(rec)[CookieName] != nil {
		t.Errorf("logout over http: %d %v", rec.Code, rec.Result().Header["Set-Cookie"])
	}
}

// Over plain http the plain cookie is read first: a dead __Host- cookie left
// on localhost by a run with COOKIE_SECURE on (which the plain clearCookie
// cannot remove) does not lock the browser out once it signs in again.
func TestPlainCookieWinsOverHTTP(t *testing.T) {
	e := newEnv(t, func(c *config.Config) { c.CookieSecure = false })
	e.account(db.RoleProfessor, "p@example.test", testPassword)
	dead := &http.Cookie{Name: CookieName, Value: "dead-token"}
	if rec := e.me(dead); rec.Code != http.StatusUnauthorized {
		t.Fatalf("dead __Host- cookie alone: %d", rec.Code)
	}
	token := setCookies(e.login("p@example.test", testPassword))[LegacyCookieName].Value
	rec := e.do("GET", "/app/me", "", withCookie(dead), withCookie(&http.Cookie{Name: LegacyCookieName, Value: token}))
	if rec.Code != http.StatusOK {
		t.Errorf("plain cookie beside a dead __Host- one: %d %s", rec.Code, rec.Body)
	}
	// Without a plain cookie the __Host- one is still read (tests, a Secure run's live session).
	if rec := e.me(&http.Cookie{Name: CookieName, Value: token}); rec.Code != http.StatusOK {
		t.Errorf("__Host- cookie alone over http: %d", rec.Code)
	}
}

// setCookies maps each Set-Cookie of rec by name (the last one wins, as in a browser).
func setCookies(rec *httptest.ResponseRecorder) map[string]*http.Cookie {
	out := map[string]*http.Cookie{}
	for _, c := range rec.Result().Cookies() {
		out[c.Name] = c
	}
	return out
}

// The session cookie is __Host-kourassa_session (M8-T09): Secure, Path=/, no
// Domain, HttpOnly, SameSite=Lax; each time it is set, the pre-rename cookie
// is expired.
func TestSessionCookieIsHostPrefixed(t *testing.T) {
	e := newEnv(t)
	e.account(db.RoleProfessor, "p@example.test", testPassword)
	rec := e.login("p@example.test", testPassword)
	got := setCookies(rec)
	c := got[CookieName]
	if CookieName != "__Host-kourassa_session" || c == nil || c.Value == "" || !c.Secure || c.Path != "/" || c.Domain != "" || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
		t.Fatalf("session cookie: %v", rec.Result().Header["Set-Cookie"])
	}
	if old := got[LegacyCookieName]; old == nil || old.MaxAge >= 0 || old.Path != "/" {
		t.Errorf("legacy cookie not expired: %v", rec.Result().Header["Set-Cookie"])
	}
}

// The rename's rollout (M8-T09): a browser still holding the old cookie
// stays signed in; its next request moves the session to the new name and
// expires the old cookie. The new cookie wins when both are sent.
func TestLegacySessionCookieIsReadAndReissued(t *testing.T) {
	e := newEnv(t)
	e.account(db.RoleProfessor, "p@example.test", testPassword)
	e.account(db.RoleProfessor, "q@example.test", testPassword)
	token := sessionCookie(t, e.login("p@example.test", testPassword)).Value
	legacy := &http.Cookie{Name: LegacyCookieName, Value: token}

	rec := e.me(legacy)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "p@example.test") {
		t.Fatalf("me with the old cookie: %d %s", rec.Code, rec.Body)
	}
	got := setCookies(rec)
	if c := got[CookieName]; c == nil || c.Value != token || !c.Secure || c.Path != "/" || c.MaxAge <= 0 {
		t.Errorf("not re-issued under %s: %v", CookieName, rec.Result().Header["Set-Cookie"])
	}
	if c := got[LegacyCookieName]; c == nil || c.MaxAge >= 0 {
		t.Errorf("old cookie not expired: %v", rec.Result().Header["Set-Cookie"])
	}

	// Already moved: the new cookie alone, nothing to set.
	if rec := e.me(&http.Cookie{Name: CookieName, Value: token}); rec.Code != http.StatusOK || len(rec.Result().Cookies()) != 0 {
		t.Errorf("me with the new cookie: %d %v", rec.Code, rec.Result().Header["Set-Cookie"])
	}

	// Both sent: the __Host- cookie is the session (a sibling subdomain can
	// plant the old name, not this one).
	other := sessionCookie(t, e.login("q@example.test", testPassword)).Value
	rec = e.do("GET", "/app/me", "", withCookie(&http.Cookie{Name: LegacyCookieName, Value: other}), withCookie(&http.Cookie{Name: CookieName, Value: token}))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "p@example.test") {
		t.Errorf("both cookies: %d %s", rec.Code, rec.Body)
	}

	// A dead session under the old name: 401, both names cleared.
	rec = e.me(&http.Cookie{Name: LegacyCookieName, Value: "bogus"})
	got = setCookies(rec)
	if rec.Code != http.StatusUnauthorized || got[CookieName] == nil || got[CookieName].MaxAge >= 0 || got[LegacyCookieName] == nil || got[LegacyCookieName].MaxAge >= 0 {
		t.Errorf("dead old cookie: %d %v", rec.Code, rec.Result().Header["Set-Cookie"])
	}

	// Logout with the old cookie ends the session.
	if rec := e.do("POST", "/app/auth/logout", "", withCookie(legacy)); rec.Code != http.StatusNoContent {
		t.Fatalf("logout with the old cookie: %d", rec.Code)
	}
	if rec := e.me(&http.Cookie{Name: CookieName, Value: token}); rec.Code != http.StatusUnauthorized {
		t.Errorf("session alive after a logout with the old cookie: %d", rec.Code)
	}
}

func TestDisabledAccountLosesItsSession(t *testing.T) {
	e := newEnv(t)
	prof := e.account(db.RoleProfessor, "p@example.test", testPassword)
	c := sessionCookie(t, e.login("p@example.test", testPassword))
	if _, err := e.owner.Exec(context.Background(), `UPDATE accounts SET status = 'disabled' WHERE id = $1`, prof.ID); err != nil {
		t.Fatal(err)
	}
	if rec := e.me(c); rec.Code != http.StatusUnauthorized {
		t.Errorf("disabled account's session: %d, want 401", rec.Code)
	}
}

func TestActiveOrgFromMemberships(t *testing.T) {
	e := newEnv(t)
	q := dbq.New(e.owner)
	one := e.account(db.RoleProfessor, "one@example.test", testPassword)
	two := e.account(db.RoleProfessor, "two@example.test", testPassword)
	var orgs []dbq.Org
	for _, slug := range []string{"org-a", "org-b"} {
		o, err := q.CreateOrg(context.Background(), dbq.CreateOrgParams{ID: db.NewID(), Name: slug, Slug: slug, Timezone: "Africa/Casablanca", LocaleDefault: "fr"})
		if err != nil {
			t.Fatal(err)
		}
		orgs = append(orgs, o)
	}
	add := func(o dbq.Org, p dbq.Account) {
		if _, err := q.AddOrgMembership(context.Background(), dbq.AddOrgMembershipParams{OrgID: o.ID, ProfessorID: p.ID}); err != nil {
			t.Fatal(err)
		}
	}
	add(orgs[0], one)
	add(orgs[0], two)
	add(orgs[1], two)

	activeOrg := func(email string) *uuid.UUID {
		rec := e.login(email, testPassword)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", email, rec.Code, rec.Body)
		}
		var b struct{ Account accountView }
		if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
			t.Fatal(err)
		}
		return b.Account.ActiveOrgID
	}
	e.svc.limiter.limit = 100
	if got := activeOrg("one@example.test"); got == nil || *got != orgs[0].ID {
		t.Errorf("one membership: active org %v, want %s", got, orgs[0].ID)
	}
	if got := activeOrg("two@example.test"); got != nil {
		t.Errorf("two memberships: active org %v, want none (org switcher)", got)
	}
}

func TestSeedAdmin(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	created, err := SeedAdmin(ctx, e.owner, e.hasher, " Admin@Example.test ", testPassword)
	if err != nil || !created {
		t.Fatalf("first seed: %v %v", created, err)
	}
	// Rerun with another password: nothing changes.
	created, err = SeedAdmin(ctx, e.owner, e.hasher, "admin@example.test", "another password!")
	if err != nil || created {
		t.Fatalf("second seed: %v %v", created, err)
	}
	var kind string
	var verified *time.Time
	if err := e.owner.QueryRow(ctx, `SELECT kind, email_verified_at FROM accounts WHERE lower(email) = 'admin@example.test'`).Scan(&kind, &verified); err != nil {
		t.Fatal(err)
	}
	if kind != db.RolePlatformAdmin || verified == nil {
		t.Errorf("seeded account: kind %s verified %v", kind, verified)
	}
	if rec := e.login("admin@example.test", testPassword); rec.Code != http.StatusOK {
		t.Errorf("seeded admin cannot log in: %d %s", rec.Code, rec.Body)
	}
	if rec := e.login("admin@example.test", "another password!"); rec.Code != http.StatusUnauthorized {
		t.Errorf("the second seed's password works: %d", rec.Code)
	}
	for _, c := range []struct{ email, pw string }{{"admin2@example.test", "short"}, {"not-an-email", testPassword}, {"", testPassword}} {
		if created, err := SeedAdmin(ctx, e.owner, e.hasher, c.email, c.pw); err == nil || created {
			t.Errorf("SeedAdmin(%q, %q) = %v, %v; want an error", c.email, c.pw, created, err)
		}
	}
}

// Students log in through the same endpoint (M1-T04a): an address without a
// global account is checked against its student accounts.
func TestLoginStudent(t *testing.T) {
	e := newEnv(t)
	e.account(db.RoleStudent, "s@example.test", testPassword)
	if rec := e.login("s@example.test", testPassword); rec.Code != http.StatusOK {
		t.Errorf("student login: %d, want 200", rec.Code)
	}
	if rec := e.login("s@example.test", "not the password"); rec.Code != http.StatusUnauthorized {
		t.Errorf("wrong student password: %d, want 401", rec.Code)
	}
}

// A professor removed from (or disabled in) the session's org keeps the
// session but loses the org scope.
func TestRemovedMembershipDropsOrgScope(t *testing.T) {
	e := newEnv(t)
	q := dbq.New(e.owner)
	prof := e.account(db.RoleProfessor, "p@example.test", testPassword)
	org, err := q.CreateOrg(context.Background(), dbq.CreateOrgParams{ID: db.NewID(), Name: "O", Slug: "org-m", Timezone: "Africa/Casablanca", LocaleDefault: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.AddOrgMembership(context.Background(), dbq.AddOrgMembershipParams{OrgID: org.ID, ProfessorID: prof.ID}); err != nil {
		t.Fatal(err)
	}
	c := sessionCookie(t, e.login("p@example.test", testPassword))
	active := func() *uuid.UUID {
		rec := e.me(c)
		if rec.Code != http.StatusOK {
			t.Fatalf("me: %d", rec.Code)
		}
		var b struct{ Account accountView }
		if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
			t.Fatal(err)
		}
		return b.Account.ActiveOrgID
	}
	if got := active(); got == nil || *got != org.ID {
		t.Fatalf("active org %v, want %s", got, org.ID)
	}
	for _, sql := range []string{
		`UPDATE org_memberships SET status = 'disabled'`,
		`DELETE FROM org_memberships`,
	} {
		if _, err := e.owner.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
		if got := active(); got != nil {
			t.Errorf("after %q the session still has org %s", sql, got)
		}
		if _, err := e.owner.Exec(context.Background(), `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, org.ID, prof.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := e.owner.Exec(context.Background(), `UPDATE org_memberships SET status = 'active'`); err != nil {
			t.Fatal(err)
		}
		if got := active(); got == nil {
			t.Fatal("re-activated membership does not restore the org")
		}
	}
}

// An impersonation session keeps its fixed lifetime however active it is, and
// its actor's scope is read-only at the database.
func TestImpersonationSessionDoesNotSlide(t *testing.T) {
	e := newEnv(t)
	prof := e.account(db.RoleProfessor, "p@example.test", testPassword)
	admin := e.account(db.RolePlatformAdmin, "root@example.test", testPassword)
	exp := e.now.Add(time.Hour)
	if _, err := e.owner.Exec(context.Background(), `INSERT INTO sessions (id, account_id, token_hash, expires_at, impersonator_id, impersonation_reason, last_used_at)
		VALUES ($1, $2, sha256('imp-token'::bytea), $3, $4, 'support', $5)`, db.NewID(), prof.ID, exp, admin.ID, e.now); err != nil {
		t.Fatal(err)
	}
	c := &http.Cookie{Name: CookieName, Value: "imp-token"}
	e.now = e.now.Add(10 * time.Minute)
	rec := e.me(c)
	if rec.Code != http.StatusOK || len(rec.Result().Cookies()) != 0 {
		t.Fatalf("me: %d cookies %v", rec.Code, rec.Result().Cookies())
	}
	var got time.Time
	if err := e.owner.QueryRow(context.Background(), `SELECT expires_at FROM sessions WHERE token_hash = sha256('imp-token'::bytea)`).Scan(&got); err != nil || !got.Equal(exp) {
		t.Errorf("expiry %v (err %v), want unchanged %v", got, err, exp)
	}
	a, _, err := e.svc.Resolve(context.Background(), "imp-token")
	if err != nil || !a.Impersonating() || a.ImpersonatorID != admin.ID || a.AccountID != prof.ID {
		t.Fatalf("actor %+v, %v", a, err)
	}
	if !a.Scope().ReadOnly {
		t.Error("an impersonating actor's scope is not read-only")
	}
	if (Actor{Kind: db.RoleProfessor}).Scope().ReadOnly {
		t.Error("a normal actor's scope is read-only")
	}
	e.now = e.now.Add(time.Hour)
	if rec := e.me(c); rec.Code != http.StatusUnauthorized {
		t.Errorf("after its fixed lifetime: %d, want 401", rec.Code)
	}
}

// The sweeper's housekeeping removes expired sessions, and only those.
func TestPurgeExpiredSessions(t *testing.T) {
	e := newEnv(t)
	e.account(db.RoleProfessor, "p@example.test", testPassword)
	e.login("p@example.test", testPassword)
	e.login("p@example.test", testPassword)
	count := func() (n int) {
		if err := e.owner.QueryRow(context.Background(), `SELECT count(*) FROM sessions`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if err := e.svc.PurgeExpiredSessions(context.Background()); err != nil || count() != 2 {
		t.Fatalf("live sessions purged: %d, %v", count(), err)
	}
	if _, err := e.owner.Exec(context.Background(), `UPDATE sessions SET expires_at = $1 WHERE id = (SELECT id FROM sessions LIMIT 1)`, e.now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.PurgeExpiredSessions(context.Background()); err != nil || count() != 1 {
		t.Fatalf("after purge: %d sessions, %v", count(), err)
	}
}

// Sign-ins of one account at the same moment (two tabs, parallel e2e
// workers) all succeed: the account lock then the last_seen_at update used
// to deadlock when two transactions held a share lock on the row.
func TestConcurrentSignInsOfOneAccount(t *testing.T) {
	e := newEnv(t)
	acct := e.account(db.RoleProfessor, "busy@univ.test", "")
	var wg sync.WaitGroup
	errs := make(chan error, 40)
	for range 40 {
		wg.Go(func() {
			if _, _, err := e.svc.StartSession(context.Background(), acct, Client{}); err != nil {
				errs <- err
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}
