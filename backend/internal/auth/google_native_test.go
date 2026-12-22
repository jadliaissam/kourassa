package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/auth/googlefake"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// newNativeEnv is a Google env with the native routes on: the Android client
// id is set and the two routes are mounted as server.go does.
func newNativeEnv(t *testing.T) *googleEnv {
	t.Helper()
	e := newGoogleEnv(t, func(c *config.Config) { c.GoogleAndroidClientID = "test-android" })
	mux := e.h.(*http.ServeMux)
	mux.Handle("POST /app/auth/google/native/start", httpx.Handle(e.svc.HandleGoogleNativeStart))
	mux.Handle("POST /app/auth/google/native", httpx.Handle(e.svc.HandleGoogleNative))
	return e
}

// nativeStart runs the native start route: the nonce and the flow cookie.
func (e *googleEnv) nativeStart(body string) (string, *http.Cookie) {
	e.t.Helper()
	rec := e.do("POST", "/app/auth/google/native/start", body)
	var b struct{ Nonce string }
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil || rec.Code != http.StatusOK || b.Nonce == "" {
		e.t.Fatalf("native start: %d %s", rec.Code, rec.Body)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == googleCookie {
			return b.Nonce, c
		}
	}
	e.t.Fatal("no flow cookie")
	return "", nil
}

// native posts an ID token and returns the recorder and the redirect it names.
func (e *googleEnv) native(idToken string, c *http.Cookie) (*httptest.ResponseRecorder, string) {
	e.t.Helper()
	body, err := json.Marshal(map[string]string{"id_token": idToken})
	if err != nil {
		e.t.Fatal(err)
	}
	var opts []func(*http.Request)
	if c != nil {
		opts = append(opts, withCookie(c))
	}
	rec := e.do("POST", "/app/auth/google/native", string(body), opts...)
	var b struct{ Redirect string }
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &b) != nil {
		e.t.Fatalf("native: %d %s", rec.Code, rec.Body)
	}
	return rec, b.Redirect
}

func TestGoogleNativeSignIn(t *testing.T) {
	e := newNativeEnv(t)
	e.account(db.RoleProfessor, "prof@example.test", testPassword)
	user := googlefake.User{Subject: "sub-n", Email: "prof@example.test", EmailVerified: true, HostedDomain: "example.test"}

	nonce, c := e.nativeStart(`{"return_to":"/workspace/x?tab=1"}`)
	tok, err := e.fake.IDToken(user, "test-client", "test-android", nonce)
	if err != nil {
		t.Fatal(err)
	}
	rec, redirect := e.native(tok, c)
	if redirect != "/workspace/x?tab=1" || !hasSession(rec) {
		t.Fatalf("redirect %q, session %v", redirect, hasSession(rec))
	}
	if got := e.sub("prof@example.test"); got != "sub-n" {
		t.Errorf("google_sub %q", got)
	}
	if n := e.count(`SELECT count(*) FROM audit_log WHERE action = 'auth.login' AND meta->>'method' = 'google'`); n != 1 {
		t.Errorf("google logins audited: %d", n)
	}
}

func TestGoogleNativeRefusals(t *testing.T) {
	user := googlefake.User{Subject: "sub-n", Email: "prof@example.test", EmailVerified: true, HostedDomain: "example.test"}
	for name, tc := range map[string]struct {
		aud, azp string
		nonce    string // empty: the flow's own
		mutate   func(map[string]any)
		foreign  bool
		noCookie bool
	}{
		"another authorized party": {aud: "test-client", azp: "other-android"},
		"another audience":         {aud: "other-client", azp: "test-android"},
		"another nonce":            {aud: "test-client", azp: "test-android", nonce: "forged"},
		"expired":                  {aud: "test-client", azp: "test-android", mutate: func(c map[string]any) { c["exp"] = int64(1) }},
		"foreign key":              {aud: "test-client", azp: "test-android", foreign: true},
		"no flow cookie":           {aud: "test-client", azp: "test-android", noCookie: true},
	} {
		t.Run(name, func(t *testing.T) {
			e := newNativeEnv(t)
			e.account(db.RoleProfessor, "prof@example.test", testPassword)
			nonce, c := e.nativeStart(`{}`)
			if tc.nonce != "" {
				nonce = tc.nonce
			}
			if tc.noCookie {
				c = nil
			}
			e.fake.Mutate, e.fake.ForeignKey = tc.mutate, tc.foreign
			tok, err := e.fake.IDToken(user, tc.aud, tc.azp, nonce)
			if err != nil {
				t.Fatal(err)
			}
			rec, redirect := e.native(tok, c)
			if redirect != "/login?google_error=google_failed" || hasSession(rec) {
				t.Errorf("redirect %q, session %v", redirect, hasSession(rec))
			}
			if got := e.sub("prof@example.test"); got != "" {
				t.Errorf("linked anyway: %q", got)
			}
		})
	}
}

// The Android client is accepted on the native route only: a web code flow
// whose token names it as authorized party is refused.
func TestGoogleAndroidClientIsNotAcceptedOnTheWebFlow(t *testing.T) {
	e := newGoogleEnv(t, func(c *config.Config) { c.GoogleAndroidClientID = "test-android" })
	e.account(db.RoleProfessor, "prof@example.test", testPassword)
	e.fake.Mutate = func(c map[string]any) { c["azp"] = "test-android" }
	wantError(t, e.signIn(googlefake.User{Subject: "s", Email: "prof@example.test", EmailVerified: true, HostedDomain: "example.test"}, `{}`), googleFailed)
}

func TestGoogleNativeIsOffWithoutTheAndroidClient(t *testing.T) {
	e := newGoogleEnv(t)
	if e.svc.NativeGoogleEnabled() {
		t.Error("native sign-in on without GOOGLE_ANDROID_CLIENT_ID")
	}
	if !newNativeEnv(t).svc.NativeGoogleEnabled() {
		t.Error("native sign-in off with GOOGLE_ANDROID_CLIENT_ID")
	}
}
