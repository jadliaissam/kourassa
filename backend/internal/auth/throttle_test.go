package auth

import (
	"net/http"
	"strconv"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

func fromIP(i int) func(*http.Request) {
	return func(r *http.Request) { r.RemoteAddr = "198.51.100." + strconv.Itoa(i%250+1) + ":1" }
}

// Many IPs against one address: past LOGIN_EMAIL_FAILURES failures the
// address is refused (even with the right password) for the window, whatever
// the IP; another address is untouched (SG-T02h).
func TestLoginPerEmailThrottleAcrossIPs(t *testing.T) {
	e := newEnv(t, func(c *config.Config) { c.LoginEmailFailures = 4; c.LoginFailureDelayMaxMS = 0 })
	e.account(db.RoleProfessor, "p@example.test", testPassword)
	e.account(db.RoleProfessor, "q@example.test", testPassword)
	for i := range 4 {
		if rec := e.do("POST", "/app/auth/login", creds("p@example.test", "wrong password!"), fromIP(i)); rec.Code != http.StatusUnauthorized {
			t.Fatalf("failure %d: %d", i, rec.Code)
		}
	}
	rec := e.do("POST", "/app/auth/login", creds(" P@Example.TEST ", testPassword), fromIP(99))
	if rec.Code != http.StatusTooManyRequests || errorCode(t, rec) != "rate_limited" || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("5th attempt from a new IP: %d %s Retry-After=%q", rec.Code, rec.Body, rec.Header().Get("Retry-After"))
	}
	if rec := e.do("POST", "/app/auth/login", creds("q@example.test", testPassword), fromIP(99)); rec.Code != http.StatusOK {
		t.Errorf("another address is throttled too: %d", rec.Code)
	}
}

// A known and an unknown address are throttled alike: the same answers in
// the same order, so the throttle reveals nothing about which exists.
func TestLoginThrottleSameForUnknownEmail(t *testing.T) {
	e := newEnv(t, func(c *config.Config) { c.LoginEmailFailures = 3; c.LoginFailureDelayMaxMS = 0 })
	e.account(db.RoleProfessor, "known@example.test", testPassword)
	run := func(email string) (out []string) {
		for i := range 5 {
			rec := e.do("POST", "/app/auth/login", creds(email, "wrong password!"), fromIP(i))
			out = append(out, strconv.Itoa(rec.Code)+" "+errorCode(t, rec)+" "+rec.Header().Get("Retry-After"))
		}
		return out
	}
	known, unknown := run("known@example.test"), run("nobody@example.test")
	for i := range known {
		if known[i] != unknown[i] {
			t.Fatalf("attempt %d: known %q, unknown %q", i, known[i], unknown[i])
		}
	}
	if known[3][:3] != "429" {
		t.Errorf("4th failure not refused: %v", known)
	}
}

// Forgot-password requests are counted per address across IPs, alike for an
// unknown address.
func TestForgotPerEmailThrottle(t *testing.T) {
	e := newEnv(t, func(c *config.Config) { c.EmailRequestPerHour = 2; c.ResetRatePerMin = 1000 })
	e.account(db.RoleProfessor, "p@example.test", testPassword)
	mux := e.h.(*http.ServeMux)
	mux.Handle("POST /public/password/forgot", httpx.Handle(e.svc.HandleForgot))
	for _, email := range []string{"p@example.test", "ghost@example.test"} {
		var got []int
		for i := range 3 {
			got = append(got, e.do("POST", "/public/password/forgot", `{"email":"`+email+`"}`, fromIP(i)).Code)
		}
		if got[0] != http.StatusAccepted || got[1] != http.StatusAccepted || got[2] != http.StatusTooManyRequests {
			t.Errorf("%s: %v, want 202 202 429", email, got)
		}
	}
}
