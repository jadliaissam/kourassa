package oauth

import (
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
	"github.com/jadliaissam/kourassa/backend/internal/ai/netguard"
)

// docServer serves, for any path of example.com, the document doc returns
// for that client_id (status 200), or status alone when it is set.
type docServer struct {
	port    int
	fetches atomic.Int32
	status  atomic.Int32
	doc     atomic.Value // func(id string) string
}

func newDocServer(t *testing.T, f *fixture) *docServer {
	t.Helper()
	ds := &docServer{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ds.fetches.Add(1)
		if st := ds.status.Load(); st != 0 {
			w.WriteHeader(int(st))
			return
		}
		id := "https://" + r.Host + r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(ds.doc.Load().(func(string) string)(id)))
	}))
	t.Cleanup(srv.Close)
	ds.port = srv.Listener.Addr().(*net.TCPAddr).Port
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	f.svc.WithFetcher(netguard.New(netguard.Options{AllowInsecureLocal: true, Resolver: fixedResolver{},
		TLSConfig: &tls.Config{RootCAs: roots}, Timeout: time.Second}))
	return ds
}

func (ds *docServer) id(path string) string {
	return fmt.Sprintf("https://example.com:%d/%s", ds.port, path)
}

// The documents Claude and ChatGPT publish today: Claude's lists the
// jwt-bearer grant beside the code flow; ChatGPT's prefers private_key_jwt
// but also lists none. Both are public clients here and complete the flow.
func TestAIProviderDocuments(t *testing.T) {
	f := newFixture(t)
	f.addProvider("Example", true, MatchCIMDHost, "example.com")
	ds := newDocServer(t, f)
	docs := map[string]string{
		"claude": `{"client_id":%q,"client_name":"Claude","client_uri":"https://claude.ai","redirect_uris":["https://example.com/api/mcp/auth_callback"],` +
			`"grant_types":["authorization_code","refresh_token","urn:ietf:params:oauth:grant-type:jwt-bearer"],"response_types":["code"],"token_endpoint_auth_method":"none"}`,
		"chatgpt": `{"client_id":%q,"client_uri":"https://chatgpt.com/","redirect_uris":["https://example.com/api/mcp/auth_callback"],` +
			`"token_endpoint_auth_method":"private_key_jwt","token_endpoint_auth_methods_supported":["none","private_key_jwt"],` +
			`"grant_types":["authorization_code","refresh_token"],"response_types":["code"],"client_name":"ChatGPT",` +
			`"logo_uri":"https://example.com/logo.png","token_endpoint_auth_signing_alg":"RS256","jwks_uri":"https://example.com/oauth/jwks.json"}`,
	}
	const redirect = "https://example.com/api/mcp/auth_callback"
	for name, tmpl := range docs {
		ds.doc.Store(func(id string) string { return fmt.Sprintf(tmpl, id) })
		client := ds.id(name + ".json")
		verifier, challenge := pkce()
		code := f.approve(f.startAuthorize(client, redirect, challenge), f.w.ProfA, f.w.A.Org.ID, `["kourassa.read"]`)
		if rec := f.exchange(client, code, verifier, redirect, nil); rec.Code != http.StatusOK {
			t.Errorf("%s token: %d %s", name, rec.Code, rec.Body)
		}
	}
	// Still refused: no code flow, or only a method Kourassa does not offer.
	for name, body := range map[string]string{
		"no code grant": `{"client_id":%q,"redirect_uris":["` + redirect + `"],"grant_types":["refresh_token","urn:ietf:params:oauth:grant-type:jwt-bearer"]}`,
		"jwt only":      `{"client_id":%q,"redirect_uris":["` + redirect + `"],"token_endpoint_auth_method":"private_key_jwt","token_endpoint_auth_methods_supported":["private_key_jwt"]}`,
	} {
		ds.doc.Store(func(id string) string { return fmt.Sprintf(body, id) })
		_, challenge := pkce()
		rec := f.do("GET", authorizeURL(ds.id(strings.ReplaceAll(name, " ", "-")+".json"), redirect, challenge, nil), "", nil)
		if loc := rec.Header().Get("Location"); loc != PathConsent+"?error=invalid_client" {
			t.Errorf("%s: %d %q", name, rec.Code, loc)
		}
	}
}

// A known client whose document host stops answering (claude.ai's bot wall
// refuses some server addresses) keeps working from its cached copy for a
// week, trying the host again only every cimdRetryAfter; a client never
// fetched, a withdrawn or invalid document, or a disabled provider does not.
func TestCIMDStaleCopyWhenUnreachable(t *testing.T) {
	f := newFixture(t)
	provider := f.addProvider("Example", true, MatchCIMDHost, "example.com")
	ds := newDocServer(t, f)
	valid := func(id string) string { return `{"client_id":"` + id + `","redirect_uris":["https://example.com/cb"]}` }
	ds.doc.Store(valid)
	const redirect = "https://example.com/cb"
	_, challenge := pkce()
	refused := func(name, id string) {
		t.Helper()
		rec := f.do("GET", authorizeURL(id, redirect, challenge, nil), "", nil)
		if loc := rec.Header().Get("Location"); loc != PathConsent+"?error=invalid_client" {
			t.Errorf("%s: %d %q", name, rec.Code, loc)
		}
	}
	start := time.Now()
	at := func(d time.Duration) { f.svc.now = func() time.Time { return start.Add(d) } }
	known := func(name string) string {
		id := ds.id(name + ".json")
		at(0)
		ds.status.Store(0)
		ds.doc.Store(valid)
		f.startAuthorize(id, redirect, challenge)
		return id
	}

	client := known("known")
	ds.status.Store(http.StatusForbidden)
	before := ds.fetches.Load()
	at(3 * 24 * time.Hour)
	f.startAuthorize(client, redirect, challenge)
	at(3*24*time.Hour + time.Minute)
	f.startAuthorize(client, redirect, challenge) // within the retry window: no fetch
	if n := ds.fetches.Load() - before; n != 1 {
		t.Errorf("fetched %d times during the outage, want 1", n)
	}
	at(8 * 24 * time.Hour)
	refused("too old", client)
	at(0)
	refused("never fetched", ds.id("new.json"))

	withdrawn := known("withdrawn")
	ds.status.Store(http.StatusNotFound)
	at(2 * 24 * time.Hour)
	refused("withdrawn (404)", withdrawn)

	invalid := known("invalid")
	ds.doc.Store(func(string) string {
		return `{"client_id":"https://evil.example/c","redirect_uris":["https://example.com/cb"]}`
	})
	at(2 * 24 * time.Hour)
	refused("invalid document", invalid)

	off := known("off")
	ds.status.Store(http.StatusServiceUnavailable)
	f.exec(`UPDATE mcp_providers SET enabled = false WHERE id = $1`, provider)
	at(2 * 24 * time.Hour)
	refused("provider disabled", off)
}

// A registration that prefers a method Kourassa does not offer but lists
// none is a public client; client_secret_post stays confidential.
func TestRegistrationAuthMethodFallback(t *testing.T) {
	f := newFixture(t)
	rec, id := f.register(`{"redirect_uris":["` + dcrRedirect + `"],"token_endpoint_auth_method":"private_key_jwt","token_endpoint_auth_methods_supported":["none","private_key_jwt"]}`)
	out := decode[map[string]any](t, rec)
	if id == "" || out["token_endpoint_auth_method"] != "none" || out["client_secret"] != nil {
		t.Errorf("private_key_jwt with none: %d %s", rec.Code, rec.Body)
	}
	rec, id = f.register(`{"redirect_uris":["` + dcrRedirect + `"],"token_endpoint_auth_method":"client_secret_post","token_endpoint_auth_methods_supported":["none"]}`)
	if out := decode[map[string]any](t, rec); id == "" || out["token_endpoint_auth_method"] != "client_secret_post" || out["client_secret"] == nil {
		t.Errorf("client_secret_post: %d %s", rec.Code, rec.Body)
	}
}

// The site answers on www and the bare host: a resource indicator under
// either names the MCP endpoint.
func TestResourceTwinHost(t *testing.T) {
	for base, twin := range map[string]string{
		"https://www.kourassa.online":  "https://kourassa.online",
		"https://kourassa.online":      "https://www.kourassa.online",
		"https://www.localhost":        "https://www.localhost",
		"http://kourassa.online":       "http://kourassa.online",
		"https://kourassa.online:8443": "https://kourassa.online:8443",
	} {
		if got := twinHost(base); got != twin {
			t.Errorf("twinHost(%s) = %s, want %s", base, got, twin)
		}
	}
	s := &Service{resource: "https://www.kourassa.online/mcp", resourceTwin: twinHost("https://www.kourassa.online") + PathMCP}
	for v, want := range map[string]bool{
		"https://www.kourassa.online/mcp": true, "https://kourassa.online/mcp/": true,
		"https://evil.online/mcp": false, "https://kourassa.online/other": false,
	} {
		if s.sameResource(v) != want {
			t.Errorf("sameResource(%s) = %v", v, !want)
		}
	}
}

// A code asked for and exchanged under the twin resource gives tokens bound
// to the canonical one.
func TestTwinResourceExchange(t *testing.T) {
	f := newFixture(t)
	client := f.dcrClient()
	twin := "https://www.kourassa.test/mcp"
	verifier, challenge := pkce()
	rec := f.do("GET", authorizeURL(client, dcrRedirect, challenge, map[string]string{"resource": twin}), "", nil)
	loc := rec.Header().Get("Location")
	if !strings.HasPrefix(loc, PathConsent+"?request=") {
		t.Fatalf("authorize: %d %q", rec.Code, loc)
	}
	req := uuid.MustParse(strings.TrimPrefix(loc, PathConsent+"?request="))
	code := f.approve(req, f.w.ProfA, f.w.A.Org.ID, `["kourassa.read"]`)
	if rec := f.exchange(client, code, verifier, dcrRedirect, url.Values{"resource": {twin}}); rec.Code != http.StatusOK {
		t.Fatalf("token: %d %s", rec.Code, rec.Body)
	}
	if n := f.count(`SELECT count(*) FROM oauth_tokens WHERE client_id = $1 AND resource <> $2`, client, testResource); n != 0 {
		t.Errorf("%d tokens bound to another resource", n)
	}
}
