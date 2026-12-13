package oauth

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/ai/netguard"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// cimdServer serves a Client ID Metadata Document for any path of
// example.com (resolved to the local TLS server, whose certificate names
// example.com) and counts the fetches.
type cimdServer struct {
	fetches atomic.Int32
	port    int
}

func newCIMDServer(t *testing.T, f *fixture, redirect string) *cimdServer {
	t.Helper()
	cs := &cimdServer{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cs.fetches.Add(1)
		id := "https://" + r.Host + r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"client_id":%q,"client_name":"Agent","redirect_uris":[%q],"logo_uri":"https://evil.example/logo.png"}`, id, redirect)
	}))
	t.Cleanup(srv.Close)
	cs.port = srv.Listener.Addr().(*net.TCPAddr).Port
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	f.svc.WithFetcher(netguard.New(netguard.Options{AllowInsecureLocal: true, Resolver: fixedResolver{},
		TLSConfig: &tls.Config{RootCAs: roots}, Timeout: time.Second}))
	return cs
}

func (cs *cimdServer) idFor(path string) string {
	return fmt.Sprintf("https://example.com:%d/%s", cs.port, path)
}

func (f *fixture) doH(method, path, body string, c *http.Cookie, headers ...string) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, body, c, headers...)
}

func (f *fixture) count(sql string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

// Review fix 1: a CIMD client_id on a host no enabled provider lists is
// refused on the consent page before anything is fetched or cached, even
// with "Local tools" on and a loopback redirect; a DCR client of a disabled
// provider never gets the browser back.
func TestUnlistedCIMDHostRefusedWithoutFetch(t *testing.T) {
	f := newFixture(t)
	// example.com is no provider's document host (yet).
	cs := newCIMDServer(t, f, "https://example.com/cb")
	f.exec(`UPDATE mcp_providers SET enabled = true WHERE name = 'Local tools'`)
	_, challenge := pkce()
	for _, c := range []struct{ id, redirect string }{
		{cs.idFor("c.json"), "https://example.com/cb"},
		{cs.idFor("native.json"), "http://127.0.0.1:8123/cb"},
	} {
		// Bad parameters (no PKCE, a token response) still end on the consent page.
		rec := f.do("GET", authorizeURL(c.id, c.redirect, challenge, map[string]string{"code_challenge": "", "response_type": "token"}), "", nil)
		if loc := rec.Header().Get("Location"); rec.Code != http.StatusFound || loc != PathConsent+"?error=invalid_client" {
			t.Errorf("%s: %d %q", c.id, rec.Code, loc)
		}
	}
	if n := cs.fetches.Load(); n != 0 {
		t.Errorf("fetched %d documents of an unlisted host", n)
	}
	if n := f.count(`SELECT count(*) FROM oauth_clients WHERE kind = 'cimd'`); n != 0 {
		t.Errorf("%d CIMD rows cached", n)
	}

	// A listed host is fetched and cached; once its provider is off it is
	// refused again, before any fetch.
	listed := f.addProvider("Listed", true, MatchCIMDHost, "example.com")
	id := cs.idFor("c.json")
	f.startAuthorize(id, "https://example.com/cb", challenge)
	if n := cs.fetches.Load(); n != 1 {
		t.Fatalf("listed host fetched %d times", n)
	}
	f.exec(`UPDATE mcp_providers SET enabled = false WHERE id = $1`, listed)
	f.exec(`UPDATE oauth_clients SET fetched_at = now() - interval '2 days' WHERE client_id = $1`, id)
	rec := f.do("GET", authorizeURL(id, "https://example.com/cb", challenge, map[string]string{"scope": "openid"}), "", nil)
	if loc := rec.Header().Get("Location"); loc != PathConsent+"?error=invalid_client" {
		t.Errorf("disabled CIMD provider: %q", loc)
	}
	if n := cs.fetches.Load(); n != 1 {
		t.Errorf("fetched %d times after its provider went off", n)
	}
}

// Review fix 11: the consent view shows the provider's logo, never the
// client's; verified only for a CIMD client matched by its document's host.
func TestConsentViewLogoAndVerified(t *testing.T) {
	f := newFixture(t)
	f.exec(`UPDATE mcp_providers SET logo_url = 'https://kourassa.test/logo.svg' WHERE id = $1`, f.dcrProvider)
	rec, client := f.register(`{"client_name":"DCR","redirect_uris":["` + dcrRedirect + `"],"logo_uri":"https://evil.example/x.png"}`)
	if client == "" {
		t.Fatalf("register: %d %s", rec.Code, rec.Body)
	}
	_, challenge := pkce()
	req := f.startAuthorize(client, dcrRedirect, challenge)
	got := f.do("GET", "/app/oauth/requests/"+req.String(), "", f.w.ProfA)
	if strings.Contains(got.Body.String(), "logo_uri") || strings.Contains(got.Body.String(), "evil.example") {
		t.Errorf("the client's logo is shown: %s", got.Body)
	}
	view := decode[map[string]ConsentRequest](t, got)["request"]
	if view.Client.Verified || view.Provider.LogoURL == nil || *view.Provider.LogoURL != "https://kourassa.test/logo.svg" || view.RedirectHost != "client.example" {
		t.Errorf("DCR view %+v", view)
	}

	cs := newCIMDServer(t, f, "https://example.com/cb")
	f.addProvider("CIMD", true, MatchCIMDHost, "example.com")
	id := cs.idFor("c.json")
	got = f.do("GET", "/app/oauth/requests/"+f.startAuthorize(id, "https://example.com/cb", challenge).String(), "", f.w.ProfA)
	if strings.Contains(got.Body.String(), "logo_uri") || strings.Contains(got.Body.String(), "evil.example") {
		t.Errorf("the CIMD document's logo is shown: %s", got.Body)
	}
	view = decode[map[string]ConsentRequest](t, got)["request"]
	if !view.Client.Verified || view.Client.Domain != "example.com" {
		t.Errorf("CIMD view %+v", view)
	}
	if !verifiedClient(dbq.OauthClient{Kind: "cimd"}, "https://example.com/cb") || verifiedClient(dbq.OauthClient{Kind: "cimd"}, "http://127.0.0.1:9/cb") ||
		verifiedClient(dbq.OauthClient{Kind: "dcr"}, "https://example.com/cb") {
		t.Error("verifiedClient")
	}
}

// Review fix 3: redirect_uri at the token endpoint is required only when the
// authorization request named it; when sent it must match exactly.
func TestTokenRedirectURIOnlyWhenSent(t *testing.T) {
	f := newFixture(t)
	client := f.dcrClient()
	token := func(code, verifier string, redirect *string) *httptest.ResponseRecorder {
		v := url.Values{"grant_type": {"authorization_code"}, "client_id": {client}, "code": {code}, "code_verifier": {verifier}}
		if redirect != nil {
			v.Set("redirect_uri", *redirect)
		}
		return f.form(PathToken, v)
	}
	approveFrom := func(rec *httptest.ResponseRecorder) string {
		loc := rec.Header().Get("Location")
		if !strings.HasPrefix(loc, PathConsent+"?request=") {
			t.Fatalf("authorize: %d %q", rec.Code, loc)
		}
		return f.approve(uuid.MustParse(strings.TrimPrefix(loc, PathConsent+"?request=")), f.w.ProfA, f.w.A.Org.ID, `["kourassa.read"]`)
	}
	// Not sent at authorization (one registered URI): not needed at the token.
	verifier, challenge := pkce()
	code := approveFrom(f.do("GET", authorizeURL(client, "", challenge, map[string]string{"redirect_uri": ""}), "", nil))
	if rec := token(code, verifier, nil); rec.Code != http.StatusOK {
		t.Errorf("no redirect_uri anywhere: %d %s", rec.Code, rec.Body)
	}
	// Sent at authorization: required, and exact.
	verifier, challenge = pkce()
	code = approveFrom(f.do("GET", authorizeURL(client, dcrRedirect, challenge, nil), "", nil))
	if rec := token(code, verifier, nil); errCode(rec) != "invalid_grant" {
		t.Errorf("missing redirect_uri: %d %s", rec.Code, rec.Body)
	}
	other := dcrRedirect + "/"
	if rec := token(code, verifier, &other); errCode(rec) != "invalid_grant" {
		t.Errorf("other redirect_uri: %d %s", rec.Code, rec.Body)
	}
	r := dcrRedirect
	if rec := token(code, verifier, &r); rec.Code != http.StatusOK {
		t.Errorf("same redirect_uri: %d %s", rec.Code, rec.Body)
	}
}

// Review fix 8: only the code's own client, with its PKCE verifier, revokes
// the grant by replaying a used code; anyone else gets invalid_grant and
// changes nothing.
func TestReusedCodeRevokesOnlyForItsClient(t *testing.T) {
	f := newFixture(t)
	client, other := f.dcrClient(), f.dcrClient()
	verifier, challenge := pkce()
	code := f.approve(f.startAuthorize(client, dcrRedirect, challenge), f.w.ProfA, f.w.A.Org.ID, `["kourassa.read"]`)
	rec := f.exchange(client, code, verifier, dcrRedirect, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("token: %d %s", rec.Code, rec.Body)
	}
	tk := decode[tokens](t, rec)
	bad, _ := pkce()
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"another client": f.exchange(other, code, verifier, dcrRedirect, nil),
		"no verifier":    f.exchange(client, code, bad, dcrRedirect, nil),
	} {
		if errCode(rec) != "invalid_grant" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
		if _, err := f.authenticate(tk.Access); err != nil {
			t.Fatalf("%s revoked the grant: %v", name, err)
		}
	}
	if rec := f.exchange(client, code, verifier, dcrRedirect, nil); errCode(rec) != "invalid_grant" {
		t.Errorf("replay: %d %s", rec.Code, rec.Body)
	}
	_, err := f.authenticate(tk.Access)
	wantAuthErr(t, err, http.StatusUnauthorized, CodeInvalidToken)
}

// Review fix 7: two consents saved at once for one professor, org and
// client: the second is 409 grant_conflict, not a 500.
func TestConcurrentApprovalConflict(t *testing.T) {
	f := newFixture(t)
	client := f.dcrClient()
	_, challenge := pkce()
	req := f.startAuthorize(client, dcrRedirect, challenge)
	path := "/app/oauth/requests/" + req.String()
	if rec := f.do("GET", path, "", f.w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("consent get: %d %s", rec.Code, rec.Body)
	}
	ctx := context.Background()
	tx, err := f.owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `INSERT INTO mcp_grants (id, account_id, org_id, client_id, provider_id, scopes) VALUES ($1, $2, $3, $4, $5, ARRAY['kourassa.read'])`,
		db.NewID(), f.w.A.Professor.ID, f.w.A.Org.ID, client, f.dcrProvider); err != nil {
		t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- f.do("POST", path+"/approve", fmt.Sprintf(`{"org_id":%q,"scopes":["kourassa.read"]}`, f.w.A.Org.ID), f.w.ProfA)
	}()
	// Wait until the approval waits on the uncommitted grant, then commit it.
	deadline := time.Now().Add(5 * time.Second)
	for {
		var waiting int
		if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the approval never waited on the other grant")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	rec := <-done
	if rec.Code != http.StatusConflict || errCode(rec) != CodeGrantConflict {
		t.Errorf("concurrent approval: %d %s", rec.Code, rec.Body)
	}
}

// Review fix 6: a membership made active again (an invite accepted again,
// UpsertActiveMembership) revokes the professor's grants for that org; an
// upsert of an already active membership changes nothing.
func TestMembershipReactivationRevokesGrants(t *testing.T) {
	f := newFixture(t)
	client := f.dcrClient()
	b := f.connect(client, f.w.ProfB, f.w.B.Org.ID)
	upsert := func() {
		t.Helper()
		// The invite acceptance's scope: the org only, no account, no role.
		err := db.InTx(context.Background(), f.svc.pool, db.Scope{OrgID: f.w.B.Org.ID}, func(tx pgx.Tx) error {
			return dbq.New(tx).UpsertActiveMembership(context.Background(), dbq.UpsertActiveMembershipParams{OrgID: f.w.B.Org.ID, ProfessorID: f.w.B.Professor.ID})
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	upsert() // already active: no change
	if _, err := f.authenticate(b.Access); err != nil {
		t.Fatalf("after a no-op re-accept: %v", err)
	}
	// A grant that outlived a disabled membership (made before this rule):
	// accepting an invite again revokes it.
	f.exec(`UPDATE org_memberships SET status = 'disabled' WHERE professor_id = $1 AND org_id = $2`, f.w.B.Professor.ID, f.w.B.Org.ID)
	f.exec(`UPDATE mcp_grants SET revoked_at = NULL, revoked_by = NULL, revoked_reason = NULL WHERE account_id = $1`, f.w.B.Professor.ID)
	f.exec(`UPDATE oauth_tokens SET revoked_at = NULL WHERE account_id = $1`, f.w.B.Professor.ID)
	upsert()
	_, err := f.authenticate(b.Access)
	wantAuthErr(t, err, http.StatusUnauthorized, CodeInvalidToken)
	if n := f.count(`SELECT count(*) FROM mcp_grants WHERE account_id = $1 AND revoked_reason = 'membership_changed'`, f.w.B.Professor.ID); n != 1 {
		t.Errorf("grants revoked by the re-accept: %d", n)
	}
	if n := f.count(`SELECT count(*) FROM oauth_tokens WHERE account_id = $1 AND revoked_at IS NULL`, f.w.B.Professor.ID); n != 0 {
		t.Errorf("%d tokens still live", n)
	}
	if n := f.count(`SELECT count(*) FROM audit_log WHERE action = 'mcp.grant_revoked' AND meta->>'reason' = 'membership_changed'`); n != 2 {
		t.Errorf("membership audit rows: %d", n)
	}
	// Deleting a membership revokes too.
	b = f.connect(client, f.w.ProfB, f.w.B.Org.ID)
	f.exec(`DELETE FROM org_memberships WHERE professor_id = $1 AND org_id = $2`, f.w.B.Professor.ID, f.w.B.Org.ID)
	_, err = f.authenticate(b.Access)
	wantAuthErr(t, err, http.StatusUnauthorized, CodeInvalidToken)
	if n := f.count(`SELECT count(*) FROM mcp_grants WHERE account_id = $1 AND revoked_at IS NULL`, f.w.B.Professor.ID); n != 0 {
		t.Errorf("%d grants live after the membership went", n)
	}
}

// Review fix 9: the token, registration and revocation endpoints and the
// discovery documents answer CORS for any origin, without credentials, take
// any Origin, and ignore a session cookie.
func TestCrossOriginEndpoints(t *testing.T) {
	f := newFixture(t)
	evil := "https://agent.example"
	for _, p := range []string{PathToken, PathRegister, PathRevoke, PathAuthorizationServer, PathProtectedResource, pathProtectedResourceMCP} {
		rec := f.doH("OPTIONS", p, "", nil, "Origin", evil, "Access-Control-Request-Method", "POST", "Access-Control-Request-Headers", "content-type")
		h := rec.Header()
		if rec.Code != http.StatusNoContent || h.Get("Access-Control-Allow-Origin") != "*" || h.Get("Access-Control-Allow-Credentials") != "" ||
			!strings.Contains(h.Get("Access-Control-Allow-Headers"), "Content-Type") || !strings.Contains(h.Get("Access-Control-Allow-Headers"), "Authorization") {
			t.Errorf("preflight %s: %d %v", p, rec.Code, h)
		}
	}
	if m := f.do("OPTIONS", PathToken, "", nil).Header().Get("Access-Control-Allow-Methods"); !strings.Contains(m, "POST") {
		t.Errorf("token preflight methods %q", m)
	}
	rec := f.doH("GET", PathAuthorizationServer, "", f.w.ProfA, "Origin", evil)
	if rec.Code != 200 || rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("metadata: %d %v", rec.Code, rec.Header())
	}
	// A foreign Origin and a professor's cookie: registered as for anyone.
	rec = f.doH("POST", PathRegister, `{"redirect_uris":["`+dcrRedirect+`"]}`, f.w.ProfA, "Origin", evil)
	if rec.Code != http.StatusCreated || rec.Header().Get("Access-Control-Allow-Origin") != "*" || rec.Header().Get("Set-Cookie") != "" ||
		rec.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Errorf("register: %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	client := decode[map[string]any](t, rec)["client_id"].(string)
	// Errors carry CORS too; the cookie authenticates nothing.
	r := httptest.NewRequest("POST", PathToken, strings.NewReader(url.Values{"grant_type": {"authorization_code"}, "code": {"x"}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", evil)
	r.AddCookie(f.w.ProfA)
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized || errCode(w) != "invalid_client" || w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("token without client: %d %v %s", w.Code, w.Header(), w.Body)
	}
	tk := f.connect(client, f.w.ProfA, f.w.A.Org.ID)
	r = httptest.NewRequest("POST", PathRevoke, strings.NewReader(url.Values{"client_id": {client}, "token": {tk.Refresh}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", evil)
	r.AddCookie(f.w.ProfB)
	w = httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if w.Code != http.StatusOK || w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("revoke: %d %v", w.Code, w.Header())
	}
	// The revocation acted as the client, not as the cookie's professor.
	var by *uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT revoked_by FROM mcp_grants WHERE client_id = $1`, client).Scan(&by); err != nil || by != nil {
		t.Errorf("revoked_by %v %v", by, err)
	}
	// The authorization endpoint (a navigation) has no CORS.
	if rec := f.do("OPTIONS", PathAuthorize, "", nil); rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("authorize preflight: %d %v", rec.Code, rec.Header())
	}
}

// Review fix 4: the per-IP windows and each endpoint's ceiling come from the
// configuration.
func TestOAuthRateLimits(t *testing.T) {
	_, api := testdb.NewAPI(t)
	cfg := config.Default()
	cfg.PublicBaseURL = testBase
	cfg.OAuthRegisterPerIPHour = 2
	cfg.OAuthTokenGlobalPerSec = 1
	svc := New(cfg, api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, auth.New(cfg, api))
	svc.Routes(reg)
	send := func(path, body, ip, ct string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.RemoteAddr = ip + ":1234"
		r.Header.Set("Content-Type", ct)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	for i := range 3 {
		rec := send(PathRegister, `{}`, "192.0.2.7", "application/json")
		if want := http.StatusBadRequest; i == 2 {
			if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
				t.Errorf("third registration: %d", rec.Code)
			}
		} else if rec.Code != want {
			t.Errorf("registration %d: %d", i, rec.Code)
		}
	}
	// The token endpoint's ceiling: 1/s, burst 5, whatever the IP.
	var refused int
	for i := range 8 {
		rec := send(PathToken, "grant_type=x", fmt.Sprintf("198.51.100.%d", i+1), "application/x-www-form-urlencoded")
		if rec.Code == http.StatusServiceUnavailable && errCode(rec) == "rate_limited" {
			refused++
		}
	}
	if refused < 2 {
		t.Errorf("token ceiling refused %d of 8", refused)
	}
}

// Review fix 5: the housekeeping deletes stale rows only.
func TestPrune(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	old, fresh, client := f.dcrClient(), f.dcrClient(), f.dcrClient()
	f.exec(`UPDATE oauth_clients SET created_at = now() - interval '31 days' WHERE client_id IN ($1, $2)`, old, client)
	// client: 31 days old with a grant (kept); its tokens are for the token checks.
	tk := f.connect(client, f.w.ProfA, f.w.A.Org.ID)
	_ = tk
	f.exec(`INSERT INTO oauth_clients (client_id, kind, name, redirect_uris, fetched_at, last_used_at) VALUES
		('https://gone.example/c', 'cimd', 'Gone', ARRAY['https://gone.example/cb'], now() - interval '40 days', now() - interval '31 days'),
		('https://kept.example/c', 'cimd', 'Kept', ARRAY['https://kept.example/cb'], now() - interval '40 days', now() - interval '1 day')`)
	_, challenge := pkce()
	expired := f.startAuthorize(client, dcrRedirect, challenge)
	live := f.startAuthorize(client, dcrRedirect, challenge)
	f.exec(`UPDATE oauth_auth_requests SET expires_at = now() - interval '1 second' WHERE id = $1`, expired)
	// A second grant (B's), revoked 14 months ago; A's stays active.
	b := f.connect(client, f.w.ProfB, f.w.B.Org.ID)
	_ = b
	f.exec(`UPDATE mcp_grants SET revoked_at = now() - interval '14 months', revoked_reason = 'professor_revoked' WHERE account_id = $1`, f.w.B.Professor.ID)
	f.exec(`UPDATE oauth_codes SET expires_at = now() - interval '2 hours'`)
	f.exec(`UPDATE oauth_tokens SET absolute_expires_at = now() - interval '1 second', expires_at = now() - interval '1 second'
		WHERE account_id = $1 AND kind = 'access'`, f.w.A.Professor.ID)
	var grantA uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT id FROM mcp_grants WHERE account_id = $1`, f.w.A.Professor.ID).Scan(&grantA); err != nil {
		t.Fatal(err)
	}
	f.exec(`INSERT INTO mcp_sessions (id, grant_id, protocol_version, last_seen_at) VALUES ($1, $3, '2025-11-25', now() - interval '25 hours'),
		($2, $3, '2025-11-25', now())`, db.NewID(), db.NewID(), grantA)
	f.exec(`INSERT INTO mcp_usage (account_id, bucket, window_start, count) VALUES ($1, 'day', now() - interval '3 days', 5), ($1, 'minute', now(), 1)`,
		f.w.A.Professor.ID)

	if err := f.svc.Prune(ctx); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, sql string
		want      int
	}{
		{"expired request", `SELECT count(*) FROM oauth_auth_requests WHERE id = '` + expired.String() + `'`, 0},
		{"live request", `SELECT count(*) FROM oauth_auth_requests WHERE id = '` + live.String() + `'`, 1},
		{"old codes", `SELECT count(*) FROM oauth_codes`, 0},
		{"A's access tokens", `SELECT count(*) FROM oauth_tokens WHERE account_id = '` + f.w.A.Professor.ID.String() + `' AND kind = 'access'`, 0},
		{"A's refresh tokens", `SELECT count(*) FROM oauth_tokens WHERE account_id = '` + f.w.A.Professor.ID.String() + `' AND kind = 'refresh'`, 1},
		{"idle session", `SELECT count(*) FROM mcp_sessions`, 1},
		{"old usage", `SELECT count(*) FROM mcp_usage`, 1},
		{"old revoked grant", `SELECT count(*) FROM mcp_grants WHERE account_id = '` + f.w.B.Professor.ID.String() + `'`, 0},
		{"its tokens", `SELECT count(*) FROM oauth_tokens WHERE account_id = '` + f.w.B.Professor.ID.String() + `'`, 0},
		{"active grant", `SELECT count(*) FROM mcp_grants WHERE account_id = '` + f.w.A.Professor.ID.String() + `'`, 1},
		{"old DCR client without grant", `SELECT count(*) FROM oauth_clients WHERE client_id = '` + old + `'`, 0},
		{"recent DCR client", `SELECT count(*) FROM oauth_clients WHERE client_id = '` + fresh + `'`, 1},
		{"old DCR client with a grant", `SELECT count(*) FROM oauth_clients WHERE client_id = '` + client + `'`, 1},
		{"unused CIMD document", `SELECT count(*) FROM oauth_clients WHERE client_id = 'https://gone.example/c'`, 0},
		{"used CIMD document", `SELECT count(*) FROM oauth_clients WHERE client_id = 'https://kept.example/c'`, 1},
		{"audit kept", `SELECT count(*) FROM audit_log WHERE action = 'mcp.grant_created'`, 2},
	} {
		if got := f.count(c.sql); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}
