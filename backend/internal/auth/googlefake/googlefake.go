// Package googlefake is a stand-in for Google's OpenID provider, for tests
// and local development only (GOOGLE_ISSUER_URL): /authorize, /token and
// /jwks, with the code, redirect URI and PKCE checks of the real one.
package googlefake

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
	"math/big"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// User is who signs in at the fake provider.
type User struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
	HostedDomain  string // the hd claim; empty: not sent
}

type grant struct {
	user                               User
	clientID, redirectURI, nonce, chal string
}

// Server is one fake provider. Set Issuer to its own origin before use.
type Server struct {
	Issuer       string
	ClientSecret string // empty: any secret is accepted
	// Mutate changes the ID token's claims before signing (tests of the
	// verification).
	Mutate func(claims map[string]any)
	// ForeignKey signs with a key that /jwks does not publish.
	ForeignKey bool

	key, other *rsa.PrivateKey
	mu         sync.Mutex
	codes      map[string]grant
}

// New returns a provider with fresh keys.
func New() *Server {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	other, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return &Server{key: key, other: other, codes: map[string]grant{}}
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// Approve is u consenting to the authorization request authURL: it returns
// the redirect back to the application, with the code and the state.
func (s *Server) Approve(authURL string, u User) (string, error) {
	au, err := url.Parse(authURL)
	if err != nil {
		return "", err
	}
	q := au.Query()
	if q.Get("response_type") != "code" || q.Get("client_id") == "" || q.Get("redirect_uri") == "" ||
		q.Get("state") == "" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
		return "", errors.New("incomplete authorization request")
	}
	back, err := url.Parse(q.Get("redirect_uri"))
	if err != nil {
		return "", err
	}
	r := make([]byte, 16)
	if _, err := rand.Read(r); err != nil {
		return "", err
	}
	code := b64(r)
	s.mu.Lock()
	s.codes[code] = grant{user: u, clientID: q.Get("client_id"), redirectURI: q.Get("redirect_uri"), nonce: q.Get("nonce"), chal: q.Get("code_challenge")}
	s.mu.Unlock()
	back.RawQuery = url.Values{"code": {code}, "state": {q.Get("state")}}.Encode()
	return back.String(), nil
}

var form = template.Must(template.New("f").Parse(`<!doctype html><meta charset="utf-8"><title>Fake Google</title>
<h1>Fake Google (development only)</h1><form method="post" action="/authorize">
<input type="hidden" name="request" value="{{.}}">
<p><label>Email <input name="email" type="email" required data-testid="fake-google-email"></label></p>
<p><label>Name <input name="name" data-testid="fake-google-name"></label></p>
<p><label>Workspace domain (hd) <input name="hd" data-testid="fake-google-hd"></label></p>
<p><label><input name="verified" type="checkbox" checked data-testid="fake-google-verified"> verified email</label></p>
<button data-testid="fake-google-submit">Continue</button></form>`))

// ServeHTTP serves /authorize (a form), /token and /jwks.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.Method + " " + r.URL.Path {
	case "GET /authorize":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = form.Execute(w, r.URL.RawQuery)
	case "POST /authorize":
		email := r.PostFormValue("email")
		sum := sha256.Sum256([]byte(email))
		to, err := s.Approve("/authorize?"+r.PostFormValue("request"), User{
			Subject: "fake-" + b64(sum[:12]), Email: email, Name: r.PostFormValue("name"), EmailVerified: r.PostFormValue("verified") != "",
			HostedDomain: r.PostFormValue("hd"),
		})
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, to, http.StatusSeeOther)
	case "POST /token":
		s.token(w, r)
	case "GET /jwks":
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "fake",
			"n": b64(s.key.N.Bytes()), "e": b64(big.NewInt(int64(s.key.E)).Bytes()),
		}}})
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	code := r.PostFormValue("code")
	s.mu.Lock()
	g, ok := s.codes[code]
	delete(s.codes, code) // single use
	s.mu.Unlock()
	sum := sha256.Sum256([]byte(r.PostFormValue("code_verifier")))
	w.Header().Set("Content-Type", "application/json")
	if !ok || r.PostFormValue("grant_type") != "authorization_code" || r.PostFormValue("client_id") != g.clientID ||
		r.PostFormValue("redirect_uri") != g.redirectURI || b64(sum[:]) != g.chal ||
		(s.ClientSecret != "" && r.PostFormValue("client_secret") != s.ClientSecret) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
		return
	}
	signed, err := s.sign(g.user, g.clientID, g.clientID, g.nonce)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"access_token": "fake", "token_type": "Bearer", "expires_in": 3600, "id_token": signed,
	})
}

// IDToken signs an ID token for u as a native (Android) sign-in returns it:
// the audience is the server's client id, the authorized party the app's.
func (s *Server) IDToken(u User, audience, azp, nonce string) (string, error) {
	return s.sign(u, audience, azp, nonce)
}

func (s *Server) sign(u User, audience, azp, nonce string) (string, error) {
	now := time.Now()
	claims := map[string]any{
		"iss": s.Issuer, "aud": audience, "azp": azp, "sub": u.Subject, "nonce": nonce,
		"email": u.Email, "email_verified": u.EmailVerified, "name": u.Name,
		"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
	}
	if u.HostedDomain != "" {
		claims["hd"] = u.HostedDomain
	}
	if s.Mutate != nil {
		s.Mutate(claims)
	}
	key := s.key
	if s.ForeignKey {
		key = s.other
	}
	header, err := json.Marshal(map[string]string{"alg": "RS256", "kid": "fake", "typ": "JWT"})
	if err != nil {
		return "", errors.New("header")
	}
	body, err := json.Marshal(claims)
	if err != nil {
		return "", errors.New("claims")
	}
	signed := b64(header) + "." + b64(body)
	digest := sha256.Sum256([]byte(signed))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		return "", errors.New("sign")
	}
	return signed + "." + b64(sig), nil
}
