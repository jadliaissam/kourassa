package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/auth/googlefake"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

const testAndroidClient = "android-client"

func newNativeEnv(t *testing.T) *googleEnv {
	t.Helper()
	e := newGoogleEnv(t, func(c *config.Config) { c.GoogleAndroidClientIDs = []string{testAndroidClient} })
	mux := e.h.(*http.ServeMux)
	mux.Handle("POST /public/auth/google/nonce", httpx.Handle(e.svc.HandleNativeNonce))
	mux.Handle("POST /app/auth/google/native", httpx.Handle(e.svc.HandleNativeGoogle))
	return e
}

func (e *googleEnv) nonce() string {
	e.t.Helper()
	rec := e.do("POST", "/public/auth/google/nonce", `{}`)
	var b struct{ Nonce string }
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &b) != nil || b.Nonce == "" {
		e.t.Fatalf("nonce: %d %s", rec.Code, rec.Body)
	}
	return b.Nonce
}

func (e *googleEnv) native(u googlefake.User, azp, tokenNonce, sentNonce, extra string) *httptest.ResponseRecorder {
	e.t.Helper()
	tok, err := e.fake.IDToken(u, "test-client", azp, tokenNonce)
	if err != nil {
		e.t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]string{"id_token": tok, "nonce": sentNonce})
	if extra != "" {
		body = append(body[:len(body)-1], []byte(","+extra+"}")...)
	}
	return e.do("POST", "/app/auth/google/native", string(body))
}

func TestNativeGoogleSignIn(t *testing.T) {
	e := newNativeEnv(t)
	e.account(db.RoleProfessor, "prof@example.test", testPassword)
	u := googlefake.User{Subject: "sub-n", Email: "prof@example.test", EmailVerified: true, HostedDomain: "example.test"}

	n := e.nonce()
	rec := e.native(u, testAndroidClient, n, n, "")
	if rec.Code != http.StatusOK || !hasSession(rec) || !strings.Contains(rec.Body.String(), `"kind":"professor"`) {
		t.Fatalf("sign-in: %d %s", rec.Code, rec.Body)
	}
	if got := e.sub("prof@example.test"); got != "sub-n" {
		t.Errorf("google_sub %q", got)
	}
	// A nonce is spent once.
	if rec := e.native(u, testAndroidClient, n, n, ""); rec.Code != http.StatusUnauthorized || hasSession(rec) {
		t.Errorf("replay: %d", rec.Code)
	}
	// The token must carry the nonce sent.
	n2, n3 := e.nonce(), e.nonce()
	if rec := e.native(u, testAndroidClient, n2, n3, ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("other nonce: %d", rec.Code)
	}
	// Only the app's client ids are accepted as the authorized party.
	n4 := e.nonce()
	if rec := e.native(u, "someone-else", n4, n4, ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("foreign azp: %d", rec.Code)
	}
	// A forged nonce is refused.
	if rec := e.native(u, testAndroidClient, "x.y", "x.y", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("forged nonce: %d", rec.Code)
	}
	// An expired nonce is refused.
	n5 := e.nonce()
	e.svc.now = func() time.Time { return time.Now().Add(11 * time.Minute) }
	if rec := e.native(u, testAndroidClient, n5, n5, ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("expired nonce: %d", rec.Code)
	}
}

func TestNativeGoogleRefusals(t *testing.T) {
	e := newNativeEnv(t)
	e.account(db.RolePlatformAdmin, "admin@example.test", testPassword)
	for email, code := range map[string]string{
		"nobody@example.test": googleNeedClassLink,
		"admin@example.test":  googlePasswordOnly,
	} {
		n := e.nonce()
		rec := e.native(googlefake.User{Subject: "s-" + email, Email: email, EmailVerified: true, HostedDomain: "example.test"}, testAndroidClient, n, n, "")
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), code) || hasSession(rec) {
			t.Errorf("%s: %d %s", email, rec.Code, rec.Body)
		}
	}
	if rec := e.do("POST", "/app/auth/google/native", `{"id_token":"","nonce":""}`); rec.Code != http.StatusBadRequest {
		t.Errorf("empty: %d", rec.Code)
	}
}

func TestNativeGoogleOffWithoutAndroidClient(t *testing.T) {
	if e := newGoogleEnv(t); e.svc.NativeGoogleEnabled() {
		t.Error("native sign-in on without an Android client id")
	}
}
