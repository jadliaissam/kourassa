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

// Many IPs against one address: past LOGIN_EMAIL_ALL_IPS_FAILURES failures
// the address is refused (even with the right password), whatever the IP;
// another address is untouched; a success clears the count (SG-T02h).
func TestLoginPerEmailThrottleAcrossIPs(t *testing.T) {
	e := newEnv(t, func(c *config.Config) { c.LoginEmailAllIPsFailures = 4; c.LoginFailureDelayMaxMS = 0 })
	e.account(db.RoleProfessor, "p@example.test", testPassword)
	e.account(db.RoleProfessor, "q@example.test", testPassword)
	fail := func(i int) {
		t.Helper()
		if rec := e.do("POST", "/app/auth/login", creds("p@example.test", "wrong password!"), fromIP(i)); rec.Code != http.StatusUnauthorized {
			t.Fatalf("failure %d: %d", i, rec.Code)
		}
	}
	for i := range 3 {
		fail(i)
	}
	if rec := e.do("POST", "/app/auth/login", creds("p@example.test", testPassword), fromIP(50)); rec.Code != http.StatusOK {
		t.Fatalf("right password under the bar: %d", rec.Code)
	}
	for i := range 4 { // counted from zero again after the success
		fail(10 + i)
	}
	rec := e.do("POST", "/app/auth/login", creds(" P@Example.TEST ", testPassword), fromIP(99))
	if rec.Code != http.StatusTooManyRequests || errorCode(t, rec) != "rate_limited" || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("attempt past the bar from a new IP: %d %s Retry-After=%q", rec.Code, rec.Body, rec.Header().Get("Retry-After"))
	}
	if rec := e.do("POST", "/app/auth/login", creds("q@example.test", testPassword), fromIP(99)); rec.Code != http.StatusOK {
		t.Errorf("another address is throttled too: %d", rec.Code)
	}
}

// One IP against one address: past LOGIN_EMAIL_FAILURES the pair is refused;
// the same address from another IP and another address from this IP are not.
func TestLoginPerEmailAndIPThrottle(t *testing.T) {
	e := newEnv(t, func(c *config.Config) {
		c.LoginEmailFailures = 3
		c.LoginRatePerMin = 1000
		c.LoginFailureDelayMaxMS = 0
	})
	e.account(db.RoleProfessor, "p@example.test", testPassword)
	e.account(db.RoleProfessor, "q@example.test", testPassword)
	for range 3 {
		e.do("POST", "/app/auth/login", creds("p@example.test", "wrong password!"), fromIP(1))
	}
	if rec := e.do("POST", "/app/auth/login", creds("p@example.test", testPassword), fromIP(1)); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("the pair past its bar: %d", rec.Code)
	}
	if rec := e.do("POST", "/app/auth/login", creds("q@example.test", testPassword), fromIP(1)); rec.Code != http.StatusOK {
		t.Errorf("another address from the IP: %d", rec.Code)
	}
	if rec := e.do("POST", "/app/auth/login", creds("p@example.test", testPassword), fromIP(2)); rec.Code != http.StatusOK {
		t.Errorf("the address from another IP: %d", rec.Code)
	}
}

// The per-IP limit counts failures only: successful sign-ins give their
// attempt back.
func TestLoginPerIPCountsFailuresOnly(t *testing.T) {
	e := newEnv(t, func(c *config.Config) { c.LoginRatePerMin = 2 })
	e.account(db.RoleProfessor, "p@example.test", testPassword)
	for i := range 5 {
		if rec := e.login("p@example.test", testPassword); rec.Code != http.StatusOK {
			t.Fatalf("success %d refused: %d", i, rec.Code)
		}
	}
}

// A known and an unknown address are throttled alike: the same answers in
// the same order, so the throttle reveals nothing about which exists.
func TestLoginThrottleSameForUnknownEmail(t *testing.T) {
	e := newEnv(t, func(c *config.Config) { c.LoginEmailAllIPsFailures = 3; c.LoginFailureDelayMaxMS = 0 })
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

// Forgot-password requests are counted per (address, IP) and per address
// across IPs, alike for an unknown address: one IP cannot use up an
// address's resets.
func TestForgotPerEmailThrottle(t *testing.T) {
	e := newEnv(t, func(c *config.Config) {
		c.EmailRequestPerIPHour = 2
		c.EmailRequestPerHour = 3
		c.ResetRatePerMin = 1000
	})
	e.account(db.RoleProfessor, "p@example.test", testPassword)
	mux := e.h.(*http.ServeMux)
	mux.Handle("POST /public/password/forgot", httpx.Handle(e.svc.HandleForgot))
	for _, email := range []string{"p@example.test", "ghost@example.test"} {
		var got []int
		for _, ip := range []int{1, 1, 1, 2, 3} {
			got = append(got, e.do("POST", "/public/password/forgot", `{"email":"`+email+`"}`, fromIP(ip)).Code)
		}
		want := []int{http.StatusAccepted, http.StatusAccepted, http.StatusTooManyRequests, http.StatusAccepted, http.StatusTooManyRequests}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%s: %v, want %v", email, got, want)
				break
			}
		}
	}
}
