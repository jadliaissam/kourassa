package auth_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

const resetBase = "https://kourassa.test"

type resetFixture struct {
	h     http.Handler
	owner *pgxpool.Pool
	api   *pgxpool.Pool
	world *authztest.World
	svc   *auth.Service
}

func newResetFixture(t *testing.T) *resetFixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	cfg := config.Default()
	cfg.PublicBaseURL = resetBase
	cfg.CookieSecure = false
	svc := auth.New(cfg, api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	reg.Handle("POST /app/auth/login", authz.Public, svc.HandleLogin)
	reg.Handle("GET /app/me", authz.Self, svc.HandleMe)
	reg.Handle("GET /app/me/sessions", authz.Self, svc.HandleDevices)
	reg.Handle("DELETE /app/me/sessions/{id}", authz.Self, svc.HandleRevokeDevice)
	reg.Handle("POST /app/me/sessions/revoke-others", authz.Self, svc.HandleRevokeOtherDevices)
	reg.Handle("POST /app/me/password", authz.Self, svc.HandleChangePassword)
	reg.Handle("PUT /app/me/preferences", authz.Self, svc.HandlePreferences)
	reg.Handle("PUT /app/me/pinned-sections", authz.Professor, svc.HandlePinnedSections)
	reg.Handle("PUT /app/me/app-installed", authz.Self, svc.HandleAppInstalled)
	reg.Handle("PUT /app/me/name", authz.Professor, svc.HandleProfessorNames)
	reg.Handle("POST /public/password/forgot", authz.Public, svc.HandleForgot)
	reg.Handle("POST /public/password/reset", authz.Public, svc.HandleReset)
	reg.Handle("POST /app/admin/professors/{accountId}/password-reset", authz.Platform, svc.HandleAdminReset)
	f := &resetFixture{h: mux, owner: owner, api: api, svc: svc, world: authztest.NewWorld(t, svc, owner)}
	// A known password for A's professor.
	if _, err := owner.Exec(context.Background(), `UPDATE accounts SET password_hash = NULL WHERE id = $1`, f.world.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	return f
}

// reqIP numbers the client addresses; atomic: some tests send at once.
var reqIP atomic.Int64

// req sends from a distinct client IP each time unless sameIP is set, so the
// per-IP limit does not interfere unless a test wants it to.
func (f *resetFixture) req(c *http.Cookie, method, path, body string) *httptest.ResponseRecorder {
	ip := reqIP.Add(1)
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = "192.0.2." + itoa(int(ip%250)+1) + ":1234"
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if c != nil {
		r.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, r)
	return rec
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func code(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

// resetTokens lists the reset tokens queued for to, oldest first.
func (f *resetFixture) resetTokens(t *testing.T, to string) []string {
	t.Helper()
	rows, err := f.owner.Query(context.Background(), `SELECT payload FROM jobs WHERE kind = 'send_email' ORDER BY created_at, id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p struct {
			Template, To string
			Data         map[string]string
		}
		if err := rows.Scan(&p); err != nil {
			t.Fatal(err)
		}
		if p.Template == "password_reset" && p.To == to {
			if !strings.HasPrefix(p.Data["url"], resetBase+"/reset#") {
				t.Fatalf("reset url %q", p.Data["url"])
			}
			out = append(out, strings.TrimPrefix(p.Data["url"], resetBase+"/reset#"))
		}
	}
	return out
}

func (f *resetFixture) login(email, password string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(map[string]string{"email": email, "password": password})
	return f.req(nil, "POST", "/app/auth/login", string(b))
}

func (f *resetFixture) forgot(email string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(map[string]string{"email": email})
	return f.req(nil, "POST", "/public/password/forgot", string(b))
}

func (f *resetFixture) reset(token, password string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(map[string]string{"token": token, "password": password})
	return f.req(nil, "POST", "/public/password/reset", string(b))
}

// The task's acceptance check: the flow works end to end and old sessions
// are revoked.
func TestResetEndToEnd(t *testing.T) {
	f := newResetFixture(t)
	prof := f.world.A.Professor
	if rec := f.forgot(" " + strings.ToUpper(prof.Email) + " "); rec.Code != http.StatusAccepted {
		t.Fatalf("forgot: %d %s", rec.Code, rec.Body)
	}
	toks := f.resetTokens(t, prof.Email)
	if len(toks) != 1 {
		t.Fatalf("%d reset emails, want 1", len(toks))
	}
	if rec := f.reset(toks[0], "short"); code(rec) != "invalid_password" {
		t.Errorf("short password: %d %s", rec.Code, rec.Body)
	}
	if rec := f.reset(toks[0], "brand-new-password"); rec.Code != http.StatusNoContent {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	// Every earlier session ended (the world's session of this professor).
	if rec := f.req(f.world.ProfA, "GET", "/app/me", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("an old session survived the reset: %d", rec.Code)
	}
	// Including an admin's impersonation of this professor.
	if rec := f.req(f.world.ImpersonatingA, "GET", "/app/me", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("an impersonation session survived the reset: %d", rec.Code)
	}
	if rec := f.login(prof.Email, "brand-new-password"); rec.Code != http.StatusOK {
		t.Errorf("login with the new password: %d %s", rec.Code, rec.Body)
	}
	if rec := f.reset(toks[0], "another-password-1"); code(rec) != "reset_used" {
		t.Errorf("reuse: %d %s", rec.Code, rec.Body)
	}
	if rec := f.reset("not-a-token", "another-password-1"); rec.Code != http.StatusNotFound || code(rec) != "reset_not_found" {
		t.Errorf("unknown token: %d %s", rec.Code, rec.Body)
	}
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = 'auth.password_reset' AND target_id = $1`, prof.ID).Scan(&n); err != nil || n != 1 {
		t.Errorf("audit: %d %v", n, err)
	}
}

func TestResetLinksExpireAndSpendEachOther(t *testing.T) {
	f := newResetFixture(t)
	prof := f.world.A.Professor
	ctx := context.Background()
	f.forgot(prof.Email)
	// A second request within the cooldown sends nothing more.
	f.forgot(prof.Email)
	if toks := f.resetTokens(t, prof.Email); len(toks) != 1 {
		t.Fatalf("cooldown: %d emails, want 1", len(toks))
	}
	first := f.resetTokens(t, prof.Email)[0]
	if _, err := f.owner.Exec(ctx, `UPDATE password_resets SET created_at = now() - interval '2 minutes'`); err != nil {
		t.Fatal(err)
	}
	f.forgot(prof.Email)
	toks := f.resetTokens(t, prof.Email)
	if len(toks) != 2 {
		t.Fatalf("after the cooldown: %d emails, want 2", len(toks))
	}
	// Using the newer link spends the older one too.
	if rec := f.reset(toks[1], "brand-new-password"); rec.Code != http.StatusNoContent {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	if rec := f.reset(first, "brand-new-password"); code(rec) != "reset_used" {
		t.Errorf("older link: %d %s", rec.Code, rec.Body)
	}
	// An expired link.
	if _, err := f.owner.Exec(ctx, `UPDATE password_resets SET created_at = now() - interval '1 hour'`); err != nil {
		t.Fatal(err)
	}
	f.forgot(prof.Email)
	late := f.resetTokens(t, prof.Email)[2]
	if _, err := f.owner.Exec(ctx, `UPDATE password_resets SET expires_at = now() - interval '1 second' WHERE used_at IS NULL`); err != nil {
		t.Fatal(err)
	}
	if rec := f.reset(late, "brand-new-password"); rec.Code != http.StatusGone || code(rec) != "reset_expired" {
		t.Errorf("expired: %d %s", rec.Code, rec.Body)
	}
}

// The task's acceptance check: no account enumeration.
func TestForgotDoesNotRevealAccounts(t *testing.T) {
	f := newResetFixture(t)
	if _, err := f.owner.Exec(context.Background(), `UPDATE accounts SET status = 'disabled' WHERE id = $1`, f.world.B.Professor.ID); err != nil {
		t.Fatal(err)
	}
	var bodies []string
	// A student's address (M1-T04a) gets its link like a professor's.
	for _, email := range []string{f.world.A.Professor.Email, "nobody@univ.test", f.world.B.Professor.Email, f.world.StudentA.Email} {
		start := time.Now()
		rec := f.forgot(email)
		if d := time.Since(start); d < auth.ForgotMinDuration {
			t.Errorf("%s answered in %v, before the %v floor", email, d, auth.ForgotMinDuration)
		}
		if rec.Code != http.StatusAccepted {
			t.Errorf("%s: %d", email, rec.Code)
		}
		bodies = append(bodies, rec.Body.String()+rec.Header().Get("Content-Type"))
	}
	if bodies[0] != bodies[1] || bodies[1] != bodies[2] || bodies[2] != bodies[3] {
		t.Errorf("answers differ: %q", bodies)
	}
	if len(f.resetTokens(t, "nobody@univ.test"))+len(f.resetTokens(t, f.world.B.Professor.Email)) != 0 {
		t.Error("an email went to an unknown or disabled address")
	}
	if len(f.resetTokens(t, f.world.StudentA.Email)) != 1 {
		t.Error("the student got no reset link")
	}
}

func TestResetRateLimitPerIP(t *testing.T) {
	f := newResetFixture(t)
	var last *httptest.ResponseRecorder
	for range config.Default().ResetRatePerMin + 1 {
		r := httptest.NewRequest("POST", "/public/password/forgot", strings.NewReader(`{"email":"x@univ.test"}`))
		r.RemoteAddr = "198.51.100.7:1234"
		r.Header.Set("Content-Type", "application/json")
		last = httptest.NewRecorder()
		f.h.ServeHTTP(last, r)
	}
	if last.Code != http.StatusTooManyRequests {
		t.Errorf("request %d from one IP: %d, want 429", config.Default().ResetRatePerMin+1, last.Code)
	}
}

func TestAdminSendsAResetLink(t *testing.T) {
	f := newResetFixture(t)
	prof := f.world.A.Professor
	path := "/app/admin/professors/" + prof.ID.String() + "/password-reset"
	if rec := f.req(f.world.AdminC, "POST", path, ""); rec.Code != http.StatusAccepted {
		t.Fatalf("admin reset: %d %s", rec.Code, rec.Body)
	}
	if toks := f.resetTokens(t, prof.Email); len(toks) != 1 {
		t.Errorf("%d emails, want 1", len(toks))
	}
	for _, c := range []*http.Cookie{f.world.ProfA, f.world.StudentAC} {
		if rec := f.req(c, "POST", path, ""); rec.Code != http.StatusForbidden {
			t.Errorf("non-admin: %d, want 403", rec.Code)
		}
	}
	if _, err := f.owner.Exec(context.Background(), `UPDATE accounts SET status = 'disabled' WHERE id = $1`, f.world.B.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.req(f.world.AdminC, "POST", "/app/admin/professors/"+f.world.B.Professor.ID.String()+"/password-reset", ""); code(rec) != "account_disabled" {
		t.Errorf("disabled professor: %d %s", rec.Code, rec.Body)
	}
	for _, id := range []string{f.world.Admin.ID.String(), f.world.StudentA.ID.String(), "not-a-uuid"} {
		if rec := f.req(f.world.AdminC, "POST", "/app/admin/professors/"+id+"/password-reset", ""); rec.Code != http.StatusNotFound {
			t.Errorf("reset for %s: %d, want 404", id, rec.Code)
		}
	}
}

func TestDevices(t *testing.T) {
	f := newResetFixture(t)
	prof := f.world.A.Professor
	// Under impersonation the list is readable, nothing can be revoked
	// (checked first: the reset below ends every session of the professor).
	if rec := f.req(f.world.ImpersonatingA, "GET", "/app/me/sessions", ""); rec.Code != http.StatusOK {
		t.Errorf("list while impersonating: %d", rec.Code)
	}
	if rec := f.req(f.world.ImpersonatingA, "POST", "/app/me/sessions/revoke-others", ""); rec.Code != http.StatusForbidden {
		t.Errorf("revoke while impersonating: %d", rec.Code)
	}
	// Three sessions of the professor (with the password set by a reset).
	f.forgot(prof.Email)
	f.reset(f.resetTokens(t, prof.Email)[0], "devices-password-1")
	var cookies []*http.Cookie
	for range 3 {
		rec := f.login(prof.Email, "devices-password-1")
		for _, c := range rec.Result().Cookies() {
			if c.Name == auth.PlainCookieName {
				cookies = append(cookies, &http.Cookie{Name: c.Name, Value: c.Value})
			}
		}
	}
	me := cookies[0]
	var list struct {
		Sessions []auth.Device
	}
	_ = json.Unmarshal(f.req(me, "GET", "/app/me/sessions", "").Body.Bytes(), &list)
	if len(list.Sessions) != 3 {
		t.Fatalf("devices: %+v", list.Sessions)
	}
	var current, other string
	for _, d := range list.Sessions {
		if d.Current {
			current = d.ID.String()
		} else {
			other = d.ID.String()
		}
	}
	if current == "" || other == "" {
		t.Fatalf("current %q other %q", current, other)
	}
	if rec := f.req(me, "DELETE", "/app/me/sessions/"+current, ""); code(rec) != "current_session" {
		t.Errorf("delete current: %d %s", rec.Code, rec.Body)
	}
	if rec := f.req(me, "DELETE", "/app/me/sessions/"+other, ""); rec.Code != http.StatusNoContent {
		t.Errorf("delete other: %d %s", rec.Code, rec.Body)
	}
	// Another account's session id is not found.
	if rec := f.req(f.world.ProfB, "DELETE", "/app/me/sessions/"+current, ""); rec.Code != http.StatusNotFound {
		t.Errorf("delete someone else's: %d", rec.Code)
	}
	rec := f.req(me, "POST", "/app/me/sessions/revoke-others", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"revoked":1`) {
		t.Errorf("revoke others: %d %s", rec.Code, rec.Body)
	}
	alive := 0
	for _, c := range cookies {
		if f.req(c, "GET", "/app/me", "").Code == http.StatusOK {
			alive++
		}
	}
	if alive != 1 || f.req(me, "GET", "/app/me", "").Code != http.StatusOK {
		t.Errorf("%d sessions alive, want only the current one", alive)
	}
}
