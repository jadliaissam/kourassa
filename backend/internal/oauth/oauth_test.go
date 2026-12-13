package oauth

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/ai/netguard"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

const (
	testBase     = "https://kourassa.test"
	testResource = testBase + "/mcp"
	dcrRedirect  = "https://client.example/cb"
)

type fixture struct {
	t     *testing.T
	h     http.Handler
	reg   *authz.Registry
	owner *pgxpool.Pool
	svc   *Service
	as    *auth.Service
	w     *authztest.World
	// dcrProvider: an enabled provider for redirect host client.example.
	dcrProvider uuid.UUID
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	cfg := config.Default()
	cfg.PublicBaseURL = testBase
	as := auth.New(cfg, api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, as)
	svc := New(cfg, api)
	svc.Routes(reg)
	reg.Handle("POST /app/me/sessions/revoke-others", authz.Self, as.HandleRevokeOtherDevices)
	f := &fixture{t: t, h: mux, reg: reg, owner: owner, svc: svc, as: as, w: authztest.NewWorld(t, as, owner)}
	f.dcrProvider = f.addProvider("Test client", true, MatchRedirectHost, "client.example")
	return f
}

func (f *fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.owner.Exec(context.Background(), sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) addProvider(name string, enabled bool, kind, host string) uuid.UUID {
	f.t.Helper()
	id := db.NewID()
	f.exec(`INSERT INTO mcp_providers (id, name, enabled) VALUES ($1, $2, $3)`, id, name, enabled)
	f.exec(`INSERT INTO mcp_provider_matches (provider_id, match_kind, match_value) VALUES ($1, $2, $3)`, id, kind, host)
	return id
}

func (f *fixture) do(method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, body, c)
}

func (f *fixture) form(path string, v url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(v.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, r)
	return rec
}

func errCode(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error any `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	switch e := b.Error.(type) {
	case string:
		return e
	case map[string]any:
		s, _ := e["code"].(string)
		return s
	}
	return ""
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return v
}

// pkce returns a verifier and its S256 challenge.
func pkce() (string, string) {
	v := strings.Repeat("v", 20) + uuid.NewString()
	sum := sha256.Sum256([]byte(v))
	return v, base64.RawURLEncoding.EncodeToString(sum[:])
}

// register makes a DCR client and returns its id.
func (f *fixture) register(body string) (*httptest.ResponseRecorder, string) {
	f.t.Helper()
	rec := f.do("POST", PathRegister, body, nil)
	if rec.Code != http.StatusCreated {
		return rec, ""
	}
	return rec, decode[map[string]any](f.t, rec)["client_id"].(string)
}

func (f *fixture) dcrClient() string {
	f.t.Helper()
	rec, id := f.register(`{"client_name":"Test","redirect_uris":["` + dcrRedirect + `"]}`)
	if id == "" {
		f.t.Fatalf("register: %d %s", rec.Code, rec.Body)
	}
	return id
}

// authorizeURL builds a GET /oauth/authorize.
func authorizeURL(client, redirect, challenge string, extra map[string]string) string {
	v := url.Values{"client_id": {client}, "redirect_uri": {redirect}, "response_type": {"code"},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"}, "state": {"st-1"},
		"scope": {"kourassa.read kourassa.write"}, "resource": {testResource}}
	for k, x := range extra {
		if x == "" {
			v.Del(k)
		} else {
			v.Set(k, x)
		}
	}
	return PathAuthorize + "?" + v.Encode()
}

// startAuthorize runs GET /oauth/authorize and returns the request id.
func (f *fixture) startAuthorize(client, redirect, challenge string) uuid.UUID {
	f.t.Helper()
	rec := f.do("GET", authorizeURL(client, redirect, challenge, nil), "", nil)
	loc := rec.Header().Get("Location")
	if rec.Code != http.StatusFound || !strings.HasPrefix(loc, PathConsent+"?request=") {
		f.t.Fatalf("authorize: %d %q %s", rec.Code, loc, rec.Body)
	}
	return uuid.MustParse(strings.TrimPrefix(loc, PathConsent+"?request="))
}

// approve consents as the cookie's professor in org and returns the code.
func (f *fixture) approve(req uuid.UUID, c *http.Cookie, org uuid.UUID, scopes string) string {
	f.t.Helper()
	path := "/app/oauth/requests/" + req.String()
	if rec := f.do("GET", path, "", c); rec.Code != http.StatusOK {
		f.t.Fatalf("consent get: %d %s", rec.Code, rec.Body)
	}
	rec := f.do("POST", path+"/approve", fmt.Sprintf(`{"org_id":%q,"scopes":%s}`, org, scopes), c)
	if rec.Code != http.StatusOK {
		f.t.Fatalf("approve: %d %s", rec.Code, rec.Body)
	}
	u, err := url.Parse(decode[map[string]string](f.t, rec)["redirect_to"])
	if err != nil {
		f.t.Fatal(err)
	}
	q := u.Query()
	if q.Get("state") != "st-1" || q.Get("iss") != testBase || q.Get("code") == "" {
		f.t.Fatalf("redirect_to %s", u)
	}
	return q.Get("code")
}

type tokens struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Scope   string `json:"scope"`
	Type    string `json:"token_type"`
	Expires int    `json:"expires_in"`
}

func (f *fixture) exchange(client, code, verifier, redirect string, extra url.Values) *httptest.ResponseRecorder {
	v := url.Values{"grant_type": {"authorization_code"}, "client_id": {client}, "code": {code},
		"code_verifier": {verifier}, "redirect_uri": {redirect}, "resource": {testResource}}
	for k, x := range extra {
		v[k] = x
	}
	return f.form(PathToken, v)
}

// connect runs the whole flow for professor cookie c in org and returns the
// tokens.
func (f *fixture) connect(client string, c *http.Cookie, org uuid.UUID) tokens {
	f.t.Helper()
	verifier, challenge := pkce()
	code := f.approve(f.startAuthorize(client, dcrRedirect, challenge), c, org, `["kourassa.read","kourassa.write"]`)
	rec := f.exchange(client, code, verifier, dcrRedirect, nil)
	if rec.Code != http.StatusOK {
		f.t.Fatalf("token: %d %s", rec.Code, rec.Body)
	}
	return decode[tokens](f.t, rec)
}

func (f *fixture) authenticate(access string) (Principal, error) {
	r := httptest.NewRequest("POST", "/mcp", nil)
	if access != "" {
		r.Header.Set("Authorization", "Bearer "+access)
	}
	return f.svc.Authenticate(r)
}

func wantAuthErr(t *testing.T, err error, status int, code string) {
	t.Helper()
	ae, ok := err.(*AuthError)
	if !ok || ae.Status != status || ae.Code != code {
		t.Fatalf("Authenticate: %v, want %d %s", err, status, code)
	}
	if status == http.StatusUnauthorized && !strings.Contains(ae.Challenge, `resource_metadata="`+testBase+`/.well-known/oauth-protected-resource/mcp"`) {
		t.Errorf("challenge %q", ae.Challenge)
	}
}

func TestMetadataDocuments(t *testing.T) {
	f := newFixture(t)
	for _, p := range []string{PathProtectedResource, pathProtectedResourceMCP} {
		rec := f.do("GET", p, "", nil)
		m := decode[map[string]any](t, rec)
		if rec.Code != 200 || m["resource"] != testResource || fmt.Sprint(m["authorization_servers"]) != "["+testBase+"]" ||
			fmt.Sprint(m["scopes_supported"]) != "[kourassa.read kourassa.write]" {
			t.Errorf("%s: %d %v", p, rec.Code, m)
		}
	}
	rec := f.do("GET", PathAuthorizationServer, "", nil)
	m := decode[map[string]any](t, rec)
	for k, want := range map[string]string{
		"issuer": testBase, "authorization_endpoint": testBase + "/oauth/authorize", "token_endpoint": testBase + "/oauth/token",
		"registration_endpoint": testBase + "/oauth/register", "revocation_endpoint": testBase + "/oauth/revoke",
		"code_challenge_methods_supported": "[S256]", "client_id_metadata_document_supported": "true",
		"authorization_response_iss_parameter_supported": "true", "grant_types_supported": "[authorization_code refresh_token]",
		"token_endpoint_auth_methods_supported": "[none client_secret_post]",
	} {
		if got := fmt.Sprint(m[k]); got != want {
			t.Errorf("%s = %s, want %s", k, got, want)
		}
	}
}

func TestCodeFlowWithPKCE(t *testing.T) {
	f := newFixture(t)
	client := f.dcrClient()
	verifier, challenge := pkce()
	code := f.approve(f.startAuthorize(client, dcrRedirect, challenge), f.w.ProfA, f.w.A.Org.ID, `["kourassa.write"]`)

	// Refusals that leave the code usable.
	if rec := f.exchange(client, code, verifier, "https://client.example/other", nil); errCode(rec) != "invalid_grant" {
		t.Errorf("wrong redirect: %d %s", rec.Code, rec.Body)
	}
	if rec := f.exchange(client, code, verifier, dcrRedirect, url.Values{"resource": {"https://elsewhere.test/mcp"}}); errCode(rec) != "invalid_target" {
		t.Errorf("wrong resource: %d %s", rec.Code, rec.Body)
	}
	bad, _ := pkce()
	if rec := f.exchange(client, code, bad, dcrRedirect, nil); errCode(rec) != "invalid_grant" {
		t.Errorf("bad verifier: %d %s", rec.Code, rec.Body)
	}
	other := f.dcrClient()
	if rec := f.exchange(other, code, verifier, dcrRedirect, nil); errCode(rec) != "invalid_grant" {
		t.Errorf("another client: %d %s", rec.Code, rec.Body)
	}

	rec := f.exchange(client, code, verifier, dcrRedirect, nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("token: %d %s", rec.Code, rec.Body)
	}
	tk := decode[tokens](t, rec)
	if tk.Type != "Bearer" || tk.Expires != 3600 || tk.Scope != "kourassa.read kourassa.write" || tk.Access == "" || tk.Refresh == "" {
		t.Fatalf("tokens %+v", tk)
	}
	p, err := f.authenticate(tk.Access)
	if err != nil || p.AccountID != f.w.A.Professor.ID || p.OrgID != f.w.A.Org.ID || !p.HasScope(ScopeWrite) || p.ClientID != client ||
		p.Limits != (Limits{60, 2000, 120}) {
		t.Fatalf("Authenticate: %+v %v", p, err)
	}
	// Only hashes are stored.
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM oauth_tokens WHERE token_hash = $1 OR token_hash = convert_to($2, 'UTF8')`,
		hashSecret(tk.Access), tk.Access).Scan(&n); err != nil || n != 1 {
		t.Errorf("stored tokens: %d %v", n, err)
	}

	// A replayed code is refused and revokes the grant it made.
	if rec := f.exchange(client, code, verifier, dcrRedirect, nil); errCode(rec) != "invalid_grant" {
		t.Errorf("reused code: %d %s", rec.Code, rec.Body)
	}
	_, err = f.authenticate(tk.Access)
	wantAuthErr(t, err, http.StatusUnauthorized, CodeInvalidToken)

	// An expired code.
	verifier, challenge = pkce()
	code = f.approve(f.startAuthorize(client, dcrRedirect, challenge), f.w.ProfA, f.w.A.Org.ID, `["kourassa.read"]`)
	f.exec(`UPDATE oauth_codes SET expires_at = now() - interval '1 second' WHERE used_at IS NULL`)
	if rec := f.exchange(client, code, verifier, dcrRedirect, nil); errCode(rec) != "invalid_grant" {
		t.Errorf("expired code: %d %s", rec.Code, rec.Body)
	}

	// No token, or a wrong one.
	_, err = f.authenticate("")
	wantAuthErr(t, err, http.StatusUnauthorized, CodeInvalidToken)
	_, err = f.authenticate("kat_nope")
	wantAuthErr(t, err, http.StatusUnauthorized, CodeInvalidToken)
}

func TestAuthorizeRefusals(t *testing.T) {
	f := newFixture(t)
	client := f.dcrClient()
	_, challenge := pkce()
	consentErr := func(rec *httptest.ResponseRecorder) string {
		loc := rec.Header().Get("Location")
		if rec.Code != http.StatusFound || !strings.HasPrefix(loc, PathConsent+"?error=") {
			return "redirect " + loc
		}
		return strings.TrimPrefix(loc, PathConsent+"?error=")
	}
	clientErr := func(rec *httptest.ResponseRecorder) string {
		u, err := url.Parse(rec.Header().Get("Location"))
		if rec.Code != http.StatusFound || err != nil || !strings.HasPrefix(u.String(), dcrRedirect) {
			return "redirect " + rec.Header().Get("Location")
		}
		if u.Query().Get("iss") != testBase || u.Query().Get("state") != "st-1" {
			return "no iss or state"
		}
		return u.Query().Get("error")
	}
	cases := []struct {
		name  string
		extra map[string]string
		want  string
		check func(*httptest.ResponseRecorder) string
	}{
		{"unknown client", map[string]string{"client_id": "kc_nobody"}, "invalid_client", consentErr},
		{"unregistered redirect", map[string]string{"redirect_uri": "https://client.example/evil"}, "invalid_redirect_uri", consentErr},
		{"no PKCE", map[string]string{"code_challenge": ""}, "invalid_request", clientErr},
		{"plain PKCE", map[string]string{"code_challenge_method": "plain"}, "invalid_request", clientErr},
		{"token response", map[string]string{"response_type": "token"}, "unsupported_response_type", clientErr},
		{"unknown scope", map[string]string{"scope": "openid"}, "invalid_scope", clientErr},
		{"other resource", map[string]string{"resource": "https://other.test/mcp"}, "invalid_target", clientErr},
	}
	for _, c := range cases {
		rec := f.do("GET", authorizeURL(client, dcrRedirect, challenge, c.extra), "", nil)
		if got := c.check(rec); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	// Repeated parameter.
	if rec := f.do("GET", authorizeURL(client, dcrRedirect, challenge, nil)+"&state=x", "", nil); consentErr(rec) != "invalid_request" {
		t.Errorf("repeated parameter: %s", consentErr(rec))
	}
	// The provider turned off: unauthorized_client on the consent page, never
	// back to the client (even with bad parameters); the kill switch:
	// access_denied to the client.
	f.exec(`UPDATE mcp_providers SET enabled = false WHERE id = $1`, f.dcrProvider)
	for _, extra := range []map[string]string{nil, {"response_type": "token"}, {"code_challenge": ""}} {
		if got := consentErr(f.do("GET", authorizeURL(client, dcrRedirect, challenge, extra), "", nil)); got != "unauthorized_client" {
			t.Errorf("disabled provider %v: %s", extra, got)
		}
	}
	f.exec(`UPDATE mcp_providers SET enabled = true WHERE id = $1`, f.dcrProvider)
	f.exec(`UPDATE mcp_settings SET enabled = false`)
	if got := clientErr(f.do("GET", authorizeURL(client, dcrRedirect, challenge, nil), "", nil)); got != "access_denied" {
		t.Errorf("kill switch: %s", got)
	}
}

func TestRefreshRotationAndReuse(t *testing.T) {
	f := newFixture(t)
	client := f.dcrClient()
	first := f.connect(client, f.w.ProfA, f.w.A.Org.ID)
	refresh := func(tok string, extra url.Values) *httptest.ResponseRecorder {
		v := url.Values{"grant_type": {"refresh_token"}, "client_id": {client}, "refresh_token": {tok}}
		for k, x := range extra {
			v[k] = x
		}
		return f.form(PathToken, v)
	}
	// Narrowing the scope on refresh, then a widening refused.
	rec := refresh(first.Refresh, url.Values{"scope": {"kourassa.read"}})
	if rec.Code != 200 {
		t.Fatalf("refresh: %d %s", rec.Code, rec.Body)
	}
	second := decode[tokens](t, rec)
	if second.Scope != "kourassa.read" || second.Refresh == first.Refresh {
		t.Fatalf("rotated %+v", second)
	}
	if rec := refresh(second.Refresh, url.Values{"scope": {"kourassa.write"}}); errCode(rec) != "invalid_scope" {
		t.Errorf("widened scope: %d %s", rec.Code, rec.Body)
	}
	if _, err := f.authenticate(second.Access); err != nil {
		t.Fatalf("rotated access: %v", err)
	}
	// Another client cannot use it.
	if rec := refresh(second.Refresh, url.Values{"client_id": {f.dcrClient()}}); errCode(rec) != "invalid_grant" {
		t.Errorf("other client: %d %s", rec.Code, rec.Body)
	}
	// Reusing the first (rotated) refresh token revokes the family and the grant.
	if rec := refresh(first.Refresh, nil); errCode(rec) != "invalid_grant" {
		t.Errorf("reuse: %d %s", rec.Code, rec.Body)
	}
	_, err := f.authenticate(second.Access)
	wantAuthErr(t, err, http.StatusUnauthorized, CodeInvalidToken)
	if rec := refresh(second.Refresh, nil); errCode(rec) != "invalid_grant" {
		t.Errorf("family after reuse: %d %s", rec.Code, rec.Body)
	}
	var reason string
	if err := f.owner.QueryRow(context.Background(), `SELECT revoked_reason FROM mcp_grants WHERE client_id = $1`, client).Scan(&reason); err != nil || reason != auth.MCPRevokedTokenReuse {
		t.Errorf("grant reason %q %v", reason, err)
	}

	// Idle (30 days) and absolute (90 days) limits.
	third := f.connect(client, f.w.ProfA, f.w.A.Org.ID)
	f.svc.WithClock(func() time.Time { return time.Now().Add(31 * 24 * time.Hour) })
	if rec := refresh(third.Refresh, nil); errCode(rec) != "invalid_grant" {
		t.Errorf("idle refresh: %d %s", rec.Code, rec.Body)
	}
	f.svc.WithClock(time.Now)
	f.exec(`UPDATE oauth_tokens SET absolute_expires_at = now() - interval '1 second' WHERE kind = 'refresh' AND revoked_at IS NULL`)
	if rec := refresh(third.Refresh, nil); errCode(rec) != "invalid_grant" {
		t.Errorf("absolute limit: %d %s", rec.Code, rec.Body)
	}

	// RFC 7009: revoking a refresh token disconnects the client.
	fourth := f.connect(client, f.w.ProfA, f.w.A.Org.ID)
	if rec := f.form(PathRevoke, url.Values{"client_id": {client}, "token": {fourth.Refresh}}); rec.Code != 200 {
		t.Fatalf("revoke: %d %s", rec.Code, rec.Body)
	}
	_, err = f.authenticate(fourth.Access)
	wantAuthErr(t, err, http.StatusUnauthorized, CodeInvalidToken)
	if rec := f.form(PathRevoke, url.Values{"client_id": {client}, "token": {"unknown"}}); rec.Code != 200 {
		t.Errorf("unknown token revoke: %d", rec.Code)
	}
}

func TestRegistrationValidation(t *testing.T) {
	f := newFixture(t)
	bad := []struct{ name, body, code string }{
		{"no redirect", `{"client_name":"x"}`, "invalid_redirect_uri"},
		{"plain http", `{"redirect_uris":["http://client.example/cb"]}`, "invalid_redirect_uri"},
		{"web on loopback http", `{"application_type":"web","redirect_uris":["http://127.0.0.1:3000/cb"]}`, "invalid_redirect_uri"},
		{"fragment", `{"redirect_uris":["https://client.example/cb#x"]}`, "invalid_redirect_uri"},
		{"custom scheme", `{"redirect_uris":["myapp://cb"]}`, "invalid_redirect_uri"},
		{"implicit", `{"redirect_uris":["` + dcrRedirect + `"],"grant_types":["implicit"]}`, "invalid_client_metadata"},
		{"jwt auth", `{"redirect_uris":["` + dcrRedirect + `"],"token_endpoint_auth_method":"private_key_jwt"}`, "invalid_client_metadata"},
		{"unknown provider", `{"redirect_uris":["https://unknown.example/cb"]}`, "invalid_redirect_uri"},
		{"two providers", `{"redirect_uris":["` + dcrRedirect + `","https://claude.ai/cb"]}`, "invalid_redirect_uri"},
		{"local tools off", `{"redirect_uris":["http://127.0.0.1:8080/cb"]}`, "invalid_redirect_uri"},
		{"not json", `[1]`, "invalid_client_metadata"},
	}
	for _, c := range bad {
		if rec, _ := f.register(c.body); rec.Code != 400 || errCode(rec) != c.code {
			t.Errorf("%s: %d %s, want %s", c.name, rec.Code, rec.Body, c.code)
		}
	}
	long := `{"redirect_uris":["` + dcrRedirect + `"],"client_name":"` + strings.Repeat("x", 20<<10) + `"}`
	if rec, _ := f.register(long); rec.Code != 400 {
		t.Errorf("oversized body: %d", rec.Code)
	}
	// Local tools on: a native loopback client registers, its type recorded.
	f.exec(`UPDATE mcp_providers SET enabled = true WHERE name = 'Local tools'`)
	rec, id := f.register(`{"client_name":"CLI","redirect_uris":["http://127.0.0.1:8080/cb","http://localhost:9000/cb"]}`)
	if id == "" || decode[map[string]any](t, rec)["application_type"] != "native" {
		t.Fatalf("native: %d %s", rec.Code, rec.Body)
	}
	// Any loopback port is accepted at authorization for a native client.
	_, challenge := pkce()
	rec = f.do("GET", authorizeURL(id, "http://127.0.0.1:51234/cb", challenge, nil), "", nil)
	if !strings.HasPrefix(rec.Header().Get("Location"), PathConsent+"?request=") {
		t.Errorf("loopback port: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	// A confidential client proves its secret at the token endpoint.
	rec, conf := f.register(`{"redirect_uris":["` + dcrRedirect + `"],"token_endpoint_auth_method":"client_secret_post"}`)
	secret, _ := decode[map[string]any](t, rec)["client_secret"].(string)
	if conf == "" || secret == "" {
		t.Fatalf("confidential: %d %s", rec.Code, rec.Body)
	}
	verifier, challenge := pkce()
	code := f.approve(f.startAuthorize(conf, dcrRedirect, challenge), f.w.ProfA, f.w.A.Org.ID, `["kourassa.read"]`)
	if rec := f.exchange(conf, code, verifier, dcrRedirect, nil); rec.Code != 401 || errCode(rec) != "invalid_client" {
		t.Errorf("no secret: %d %s", rec.Code, rec.Body)
	}
	if rec := f.exchange(conf, code, verifier, dcrRedirect, url.Values{"client_secret": {secret}}); rec.Code != 200 {
		t.Errorf("with secret: %d %s", rec.Code, rec.Body)
	}
}

// fixedResolver answers every name with 127.0.0.1 (the test TLS server).
type fixedResolver struct{}

func (fixedResolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
}

func TestClientIDMetadataDocument(t *testing.T) {
	f := newFixture(t)
	f.addProvider("Example", true, MatchCIMDHost, "example.com")
	var fetches int
	var doc func(clientID string) string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetches++
		id := "https://example.com:" + strings.Split(r.Host, ":")[1] + r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(doc(id)))
	}))
	defer srv.Close()
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	f.svc.WithFetcher(netguard.New(netguard.Options{AllowInsecureLocal: true, Resolver: fixedResolver{},
		TLSConfig: &tls.Config{RootCAs: roots}, Timeout: time.Second}))
	clientID := fmt.Sprintf("https://example.com:%d/client.json", port)
	doc = func(id string) string {
		return `{"client_id":"` + id + `","client_name":"Example agent","redirect_uris":["https://example.com/cb"],` +
			`"token_endpoint_auth_method":"none","logo_uri":"https://example.com/logo.png"}`
	}
	verifier, challenge := pkce()
	rec := f.do("GET", authorizeURL(clientID, "https://example.com/cb", challenge, nil), "", nil)
	loc := rec.Header().Get("Location")
	if !strings.HasPrefix(loc, PathConsent+"?request=") {
		t.Fatalf("authorize: %d %s %s", rec.Code, loc, rec.Body)
	}
	req := uuid.MustParse(strings.TrimPrefix(loc, PathConsent+"?request="))
	got := f.do("GET", "/app/oauth/requests/"+req.String(), "", f.w.ProfA)
	view := decode[map[string]ConsentRequest](t, got)["request"]
	if view.Client.Name != "Example agent" || !view.Client.Verified || view.Client.Domain != "example.com" || view.Provider.Name != "Example" ||
		view.RedirectHost != "example.com" || len(view.Orgs) != 1 || view.Orgs[0].ID != f.w.A.Org.ID {
		t.Fatalf("consent view %+v", view)
	}
	rec = f.do("POST", "/app/oauth/requests/"+req.String()+"/approve", fmt.Sprintf(`{"org_id":%q,"scopes":["kourassa.read"]}`, f.w.A.Org.ID), f.w.ProfA)
	u, _ := url.Parse(decode[map[string]string](t, rec)["redirect_to"])
	tr := f.form(PathToken, url.Values{"grant_type": {"authorization_code"}, "client_id": {clientID}, "code": {u.Query().Get("code")},
		"code_verifier": {verifier}, "redirect_uri": {"https://example.com/cb"}})
	if tr.Code != 200 {
		t.Fatalf("token: %d %s", tr.Code, tr.Body)
	}
	// Cached: a second authorization does not fetch again.
	f.startAuthorize(clientID, "https://example.com/cb", challenge)
	if fetches != 1 {
		t.Errorf("fetched %d times", fetches)
	}
	// A document that names another client_id, or is too large, is refused.
	for name, body := range map[string]func(string) string{
		"other id": func(string) string {
			return `{"client_id":"https://evil.example/c","redirect_uris":["https://example.com/cb"]}`
		},
		"too large": func(id string) string {
			return `{"client_id":"` + id + `","client_name":"` + strings.Repeat("x", 6<<10) + `","redirect_uris":["https://example.com/cb"]}`
		},
		"secret": func(id string) string {
			return `{"client_id":"` + id + `","redirect_uris":["https://example.com/cb"],"token_endpoint_auth_method":"client_secret_post"}`
		},
	} {
		doc = body
		other := fmt.Sprintf("https://example.com:%d/%s.json", port, strings.ReplaceAll(name, " ", "-"))
		rec := f.do("GET", authorizeURL(other, "https://example.com/cb", challenge, nil), "", nil)
		if rec.Header().Get("Location") != PathConsent+"?error=invalid_client" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Header().Get("Location"))
		}
	}
	// The production fetcher refuses a private address (SSRF).
	prod := New(config.Config{PublicBaseURL: testBase}, nil)
	if _, err := prod.fetchCIMD(context.Background(), fmt.Sprintf("https://127.0.0.1:%d/client.json", port)); err == nil {
		t.Error("loopback CIMD fetched")
	}
	for _, id := range []string{"https://example.com/", "https://example.com/a?b=c", "https://u@example.com/a", "https://example.com/a/../b"} {
		if _, err := cimdURL(id); err == nil {
			t.Errorf("client_id %s accepted", id)
		}
	}
}

func TestConsentRules(t *testing.T) {
	f := newFixture(t)
	client := f.dcrClient()
	_, challenge := pkce()
	req := f.startAuthorize(client, dcrRedirect, challenge)
	path := "/app/oauth/requests/" + req.String()
	for name, c := range map[string]*http.Cookie{"student": f.w.StudentAC, "admin": f.w.AdminC} {
		for _, m := range []struct{ method, p, body string }{{"GET", path, ""}, {"POST", path + "/approve", `{}`}, {"POST", path + "/deny", ""}} {
			if rec := f.do(m.method, m.p, m.body, c); rec.Code != 403 || errCode(rec) != CodeProfessorOnly {
				t.Errorf("%s %s %s: %d %s", name, m.method, m.p, rec.Code, rec.Body)
			}
		}
	}
	if rec := f.do("GET", path, "", f.w.ImpersonatingA); rec.Code != 403 || errCode(rec) != CodeImpersonation {
		t.Errorf("impersonation: %d %s", rec.Code, rec.Body)
	}
	// A sign-in older than 12 h must re-authenticate first.
	f.exec(`UPDATE sessions SET created_at = now() - interval '13 hours', reauthenticated_at = NULL WHERE account_id = $1`, f.w.A.Professor.ID)
	if rec := f.do("GET", path, "", f.w.ProfA); rec.Code != 403 || errCode(rec) != CodeReauth {
		t.Errorf("stale session: %d %s", rec.Code, rec.Body)
	}
	f.exec(`UPDATE sessions SET reauthenticated_at = now() WHERE account_id = $1`, f.w.A.Professor.ID)
	if rec := f.do("GET", path, "", f.w.ProfA); rec.Code != 200 {
		t.Errorf("after re-authentication: %d %s", rec.Code, rec.Body)
	}
	// Bound to A's professor: B's professor cannot open or approve it.
	if rec := f.do("GET", path, "", f.w.ProfB); rec.Code != 404 {
		t.Errorf("other professor: %d %s", rec.Code, rec.Body)
	}
	body := fmt.Sprintf(`{"org_id":%q,"scopes":["kourassa.read"]}`, f.w.B.Org.ID)
	if rec := f.do("POST", path+"/approve", body, f.w.ProfB); rec.Code != 404 {
		t.Errorf("other professor approves: %d %s", rec.Code, rec.Body)
	}
	// A's professor cannot bind the grant to an org they are not in, nor widen scopes.
	if rec := f.do("POST", path+"/approve", body, f.w.ProfA); rec.Code != 400 || errCode(rec) != "bad_org" {
		t.Errorf("foreign org: %d %s", rec.Code, rec.Body)
	}
	// Deny: access_denied to the client, and the request is spent.
	rec := f.do("POST", path+"/deny", "", f.w.ProfA)
	u, _ := url.Parse(decode[map[string]string](t, rec)["redirect_to"])
	if rec.Code != 200 || u.Query().Get("error") != "access_denied" || u.Query().Get("state") != "st-1" || u.Query().Get("iss") != testBase {
		t.Errorf("deny: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", path, "", f.w.ProfA); rec.Code != 404 {
		t.Errorf("spent request: %d", rec.Code)
	}
	// Scopes beyond the request.
	f.exec(`UPDATE oauth_auth_requests SET scopes = ARRAY['kourassa.read']`)
	req = f.startAuthorize(client, dcrRedirect, challenge)
	f.exec(`UPDATE oauth_auth_requests SET scopes = ARRAY['kourassa.read'] WHERE id = $1`, req)
	rec = f.do("POST", "/app/oauth/requests/"+req.String()+"/approve", fmt.Sprintf(`{"org_id":%q,"scopes":["kourassa.write"]}`, f.w.A.Org.ID), f.w.ProfA)
	if rec.Code != 400 || errCode(rec) != "bad_scopes" {
		t.Errorf("widened scopes: %d %s", rec.Code, rec.Body)
	}
}

func TestGrantsAndRevocation(t *testing.T) {
	f := newFixture(t)
	client := f.dcrClient()
	a := f.connect(client, f.w.ProfA, f.w.A.Org.ID)
	b := f.connect(client, f.w.ProfB, f.w.B.Org.ID)

	list := func(c *http.Cookie) []Grant {
		rec := f.do("GET", "/app/mcp/grants", "", c)
		if rec.Code != 200 {
			t.Fatalf("grants: %d %s", rec.Code, rec.Body)
		}
		return decode[map[string][]Grant](t, rec)["grants"]
	}
	ga, gb := list(f.w.ProfA), list(f.w.ProfB)
	if len(ga) != 1 || len(gb) != 1 || ga[0].Org.ID != f.w.A.Org.ID || ga[0].Provider.Name != "Test client" || ga[0].Client.Verified {
		t.Fatalf("grants A %+v B %+v", ga, gb)
	}
	// A second consent for the same client and org replaces the grant.
	a2 := f.connect(client, f.w.ProfA, f.w.A.Org.ID)
	if g := list(f.w.ProfA); len(g) != 1 || g[0].ID == ga[0].ID {
		t.Fatalf("after re-consent %+v", g)
	}
	_, err := f.authenticate(a.Access)
	wantAuthErr(t, err, http.StatusUnauthorized, CodeInvalidToken)
	// IDOR: B cannot revoke A's grant.
	if rec := f.do("DELETE", "/app/mcp/grants/"+list(f.w.ProfA)[0].ID.String(), "", f.w.ProfB); rec.Code != 404 {
		t.Errorf("B revokes A's grant: %d", rec.Code)
	}
	if _, err := f.authenticate(a2.Access); err != nil {
		t.Fatalf("A's token after B's attempt: %v", err)
	}
	if rec := f.do("DELETE", "/app/mcp/grants/"+list(f.w.ProfA)[0].ID.String(), "", f.w.ProfA); rec.Code != 204 {
		t.Errorf("revoke: %d %s", rec.Code, rec.Body)
	}
	_, err = f.authenticate(a2.Access)
	wantAuthErr(t, err, http.StatusUnauthorized, CodeInvalidToken)
	if len(list(f.w.ProfA)) != 0 {
		t.Error("revoked grant still listed")
	}
	var n int
	_ = f.owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = 'mcp.grant_revoked' AND meta->>'reason' = 'professor_revoked'`).Scan(&n)
	if n != 1 {
		t.Errorf("revocation audit rows: %d", n)
	}

	// Kill switch, per-professor switch, removed membership.
	if _, err := f.authenticate(b.Access); err != nil {
		t.Fatalf("B: %v", err)
	}
	f.exec(`UPDATE mcp_settings SET enabled = false`)
	_, err = f.authenticate(b.Access)
	wantAuthErr(t, err, http.StatusServiceUnavailable, CodeDisabled)
	f.exec(`UPDATE mcp_settings SET enabled = true`)
	f.exec(`INSERT INTO mcp_limit_overrides (account_id, enabled, calls_per_day) VALUES ($1, false, 10)`, f.w.B.Professor.ID)
	_, err = f.authenticate(b.Access)
	wantAuthErr(t, err, http.StatusForbidden, CodeDisabledForAccount)
	f.exec(`UPDATE mcp_limit_overrides SET enabled = NULL WHERE account_id = $1`, f.w.B.Professor.ID)
	if p, err := f.authenticate(b.Access); err != nil || p.Limits.CallsPerDay != 10 || p.Limits.CallsPerMinute != 60 {
		t.Fatalf("override limits: %+v %v", p, err)
	}
	// A membership that leaves 'active' revokes the grant for good: the
	// token stays refused once the membership is active again.
	f.exec(`UPDATE org_memberships SET status = 'disabled' WHERE professor_id = $1`, f.w.B.Professor.ID)
	_, err = f.authenticate(b.Access)
	wantAuthErr(t, err, http.StatusUnauthorized, CodeInvalidToken)
	f.exec(`UPDATE org_memberships SET status = 'active' WHERE professor_id = $1`, f.w.B.Professor.ID)
	_, err = f.authenticate(b.Access)
	wantAuthErr(t, err, http.StatusUnauthorized, CodeInvalidToken)
	var reason string
	if err := f.owner.QueryRow(context.Background(), `SELECT revoked_reason FROM mcp_grants WHERE account_id = $1`, f.w.B.Professor.ID).Scan(&reason); err != nil ||
		reason != auth.MCPRevokedMembershipChanged {
		t.Errorf("membership grant reason %q %v", reason, err)
	}
	b = f.connect(client, f.w.ProfB, f.w.B.Org.ID)
	f.exec(`UPDATE accounts SET status = 'disabled' WHERE id = $1`, f.w.B.Professor.ID)
	_, err = f.authenticate(b.Access)
	wantAuthErr(t, err, http.StatusUnauthorized, CodeInvalidToken)
	f.exec(`UPDATE accounts SET status = 'active' WHERE id = $1`, f.w.B.Professor.ID)
	if _, err := f.authenticate(b.Access); err != nil {
		t.Fatalf("B restored: %v", err)
	}
	// "Sign out other devices" revokes the account's grants too.
	if rec := f.do("POST", "/app/me/sessions/revoke-others", "", f.w.ProfB); rec.Code != 200 {
		t.Fatalf("revoke others: %d %s", rec.Code, rec.Body)
	}
	_, err = f.authenticate(b.Access)
	wantAuthErr(t, err, http.StatusUnauthorized, CodeInvalidToken)

	// Step-up answer for a write with a read-only grant.
	if e := f.svc.InsufficientScope(ScopeWrite); e.Status != 403 || !strings.Contains(e.Challenge, `error="insufficient_scope"`) ||
		!strings.Contains(e.Challenge, `scope="kourassa.write"`) {
		t.Errorf("insufficient scope %+v", e)
	}
}

func TestAdminProvidersSettingsLimits(t *testing.T) {
	f := newFixture(t)
	admin := f.w.AdminC
	// Professors and students get 403 on the admin routes.
	for _, c := range []*http.Cookie{f.w.ProfA, f.w.StudentAC} {
		for _, p := range []string{"/app/admin/mcp/providers", "/app/admin/mcp/settings", "/app/admin/professors/" + f.w.A.Professor.ID.String() + "/mcp-limits"} {
			if rec := f.do("GET", p, "", c); rec.Code != 403 {
				t.Errorf("GET %s: %d", p, rec.Code)
			}
		}
	}
	rec := f.do("GET", "/app/admin/mcp/providers", "", admin)
	ps := decode[map[string][]Provider](t, rec)["providers"]
	names := map[string]bool{}
	for _, p := range ps {
		names[p.Name] = p.Enabled
	}
	if v, ok := names["Local tools"]; !ok || v || !names["Claude"] || !names["ChatGPT"] || !names["Gemini"] {
		t.Fatalf("seeded providers %v", names)
	}
	// Create, conflict, update.
	rec = f.do("POST", "/app/admin/mcp/providers", `{"name":"Mistral","enabled":true,"matches":[{"kind":"redirect_host","value":"Chat.Mistral.AI"}]}`, admin)
	if rec.Code != 201 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	mistral := decode[map[string]Provider](t, rec)["provider"]
	if mistral.Matches[0].Value != "chat.mistral.ai" {
		t.Errorf("match not lower-cased: %+v", mistral)
	}
	if rec := f.do("POST", "/app/admin/mcp/providers", `{"name":"Dup","enabled":true,"matches":[{"kind":"redirect_host","value":"chat.mistral.ai"}]}`, admin); rec.Code != 409 {
		t.Errorf("taken host: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", "/app/admin/mcp/providers", `{"name":"Bad","enabled":true,"matches":[{"kind":"redirect_host","value":"*.evil.com"}]}`, admin); rec.Code != 400 {
		t.Errorf("wildcard host: %d %s", rec.Code, rec.Body)
	}
	// Turning a provider off revokes its grants at once.
	client := f.dcrClient()
	tk := f.connect(client, f.w.ProfA, f.w.A.Org.ID)
	body := `{"name":"Test client","enabled":false,"matches":[{"kind":"redirect_host","value":"client.example"}]}`
	if rec := f.do("PUT", "/app/admin/mcp/providers/"+f.dcrProvider.String(), body, admin); rec.Code != 200 {
		t.Fatalf("disable: %d %s", rec.Code, rec.Body)
	}
	_, err := f.authenticate(tk.Access)
	wantAuthErr(t, err, http.StatusUnauthorized, CodeInvalidToken)
	var reason string
	if err := f.owner.QueryRow(context.Background(), `SELECT revoked_reason FROM mcp_grants WHERE client_id = $1`, client).Scan(&reason); err != nil || reason != auth.MCPRevokedProviderOff {
		t.Errorf("grant reason %q %v", reason, err)
	}
	if rec := f.do("DELETE", "/app/admin/mcp/providers/"+mistral.ID.String(), "", admin); rec.Code != 204 {
		t.Errorf("delete: %d %s", rec.Code, rec.Body)
	}
	// A provider with grant history (here revoked) is kept: 409, turn it off.
	if rec := f.do("DELETE", "/app/admin/mcp/providers/"+f.dcrProvider.String(), "", admin); rec.Code != 409 || errCode(rec) != CodeProviderHasGrants {
		t.Errorf("delete with grants: %d %s", rec.Code, rec.Body)
	}
	if _, err := f.owner.Exec(context.Background(), `DELETE FROM mcp_providers WHERE id = $1`, f.dcrProvider); err == nil {
		t.Error("the database deleted a provider that grants name")
	}

	// Settings: the kill switch and the limits, audited.
	put := `{"enabled":false,"calls_per_minute":30,"calls_per_day":1000,"writes_per_hour":50,"alerts_enabled":true,"alert_warn_percent":90,"alert_email":false,"global_capacity_per_day":null}`
	if rec := f.do("PUT", "/app/admin/mcp/settings", put, admin); rec.Code != 200 {
		t.Fatalf("settings: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", "/app/admin/mcp/settings", `{"enabled":true}`, admin); rec.Code != 400 {
		t.Errorf("partial settings: %d", rec.Code)
	}
	rec = f.do("GET", "/app/admin/mcp/settings", "", admin)
	st := decode[map[string]Settings](t, rec)["settings"]
	if *st.Enabled || *st.CallsPerMinute != 30 || *st.AlertWarnPercent != 90 || st.GlobalCapacityPerDay != nil {
		t.Errorf("settings %+v", st)
	}
	for _, action := range []string{"mcp.kill_switch", "mcp.limits_changed", "mcp.alert_settings_changed", "mcp.provider_changed"} {
		var n int
		_ = f.owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = $1`, action).Scan(&n)
		if n == 0 {
			t.Errorf("no %s audit row", action)
		}
	}

	// Per-professor limits: null inherits.
	lp := "/app/admin/professors/" + f.w.A.Professor.ID.String() + "/mcp-limits"
	rec = f.do("PUT", lp, `{"enabled":true,"calls_per_minute":null,"calls_per_day":5,"writes_per_hour":0,"note":"pilot"}`, admin)
	lv := decode[map[string]LimitsView](t, rec)["limits"]
	if rec.Code != 200 || lv.Effective != (Limits{30, 5, 0}) || lv.Global != (Limits{30, 1000, 50}) || *lv.Override.Note != "pilot" {
		t.Fatalf("put limits: %d %+v", rec.Code, lv)
	}
	if rec := f.do("PUT", lp, `{"calls_per_day":-1}`, admin); rec.Code != 400 {
		t.Errorf("negative limit: %d", rec.Code)
	}
	rec = f.do("DELETE", lp, "", admin)
	if lv := decode[map[string]LimitsView](t, rec)["limits"]; rec.Code != 200 || lv.Effective != lv.Global || lv.Override.CallsPerDay != nil {
		t.Errorf("delete limits: %d %+v", rec.Code, lv)
	}
	// A student or an unknown id is not a professor.
	for _, id := range []uuid.UUID{f.w.StudentA.ID, uuid.New()} {
		if rec := f.do("GET", "/app/admin/professors/"+id.String()+"/mcp-limits", "", admin); rec.Code != 404 {
			t.Errorf("limits of %s: %d", id, rec.Code)
		}
	}
}
