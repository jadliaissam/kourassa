package auth

// Per-account-identifier throttling (SG-T02h, docs/specs/rate-limits.md):
// the per-IP limits do not stop many IPs aiming at one email address, so the
// sign-in failures and the email-sending requests are also counted per
// address. The key is a keyed hash of the normalised address (the key is
// random per process: memory never holds a usable address), and it is
// counted the same whether or not an account has the address, so a refusal
// tells nothing about which addresses exist.

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Defaults of a Config that leaves the per-address limits unset (tests that
// build a Config by hand).
const (
	defaultLoginEmailFailures       = 10
	defaultLoginEmailAllIPsFailures = 50
	defaultLoginEmailWindow         = 15 * time.Minute
	defaultEmailRequestPerHour      = 20
	defaultEmailRequestPerIPHour    = 5
	// failureDelayFree: failures within the window answered with no delay.
	failureDelayFree = 3
	failureDelayStep = 250 * time.Millisecond
)

// ThrottleConfig sets the per-address limits; zero fields take the defaults.
type ThrottleConfig struct {
	// LoginFailures: failed sign-ins per (address, client IP) per Window,
	// then that pair is refused until the oldest failure leaves the window.
	LoginFailures int
	// LoginAllIPsFailures: the same across every IP, a higher bar (many IPs
	// against one address); below it the answers slow down.
	LoginAllIPsFailures int
	Window              time.Duration
	// RequestsPerHour, RequestsPerIPHour: requests that send an email to an
	// address (forgot password, student sign-up), in all and per client IP.
	RequestsPerHour, RequestsPerIPHour int
	// DelayMaxMS: the longest progressive delay of a failure answer.
	DelayMaxMS int
}

// emailThrottle holds the per-address limiters. The sliding windows never
// record a refused attempt, so a block always ends when its oldest failure
// leaves the window (at most Window after the failure that set it).
type emailThrottle struct {
	key []byte
	// loginPair counts failed sign-ins per (address, IP); loginAll per
	// address across IPs.
	loginPair, loginAll *Limiter
	// requests and requestsPair count the email-sending requests per address
	// and per (address, IP): one IP cannot use up an address's budget.
	requests, requestsPair *Limiter
	delayMax               time.Duration
}

func newEmailThrottle(c ThrottleConfig) emailThrottle {
	def := func(v *int, d int) {
		if *v <= 0 {
			*v = d
		}
	}
	def(&c.LoginFailures, defaultLoginEmailFailures)
	def(&c.LoginAllIPsFailures, defaultLoginEmailAllIPsFailures)
	def(&c.RequestsPerHour, defaultEmailRequestPerHour)
	def(&c.RequestsPerIPHour, defaultEmailRequestPerIPHour)
	if c.Window <= 0 {
		c.Window = defaultLoginEmailWindow
	}
	k := make([]byte, 32)
	_, _ = rand.Read(k)
	return emailThrottle{key: k,
		loginPair: NewLimiter(c.LoginFailures, c.Window), loginAll: NewLimiter(c.LoginAllIPsFailures, c.Window),
		requests: NewLimiter(c.RequestsPerHour, time.Hour), requestsPair: NewLimiter(c.RequestsPerIPHour, time.Hour),
		delayMax: time.Duration(max(c.DelayMaxMS, 0)) * time.Millisecond}
}

// emailKey is the limiter key of email for purpose: a keyed hash of the
// trimmed, lower-cased address.
func (t emailThrottle) emailKey(purpose, email string) string {
	m := hmac.New(sha256.New, t.key)
	m.Write([]byte(purpose))
	m.Write([]byte{0})
	m.Write([]byte(strings.ToLower(strings.TrimSpace(email))))
	return hex.EncodeToString(m.Sum(nil)[:16])
}

// pairKey is the key of (email, ip) for purpose (ip: a LimitKey).
func (t emailThrottle) pairKey(purpose, email, ip string) string {
	return t.emailKey(purpose, email) + "|" + ip
}

// loginBlocked reports whether a sign-in with email from ip is refused.
func (t emailThrottle) loginBlocked(email, ip string) (bool, time.Duration) {
	if b, retry := t.loginPair.Blocked(t.pairKey("login", email, ip)); b {
		return b, retry
	}
	return t.loginAll.Blocked(t.emailKey("login", email))
}

// loginFailed records a failed sign-in and returns the answer's delay.
func (t emailThrottle) loginFailed(email, ip string) time.Duration {
	t.loginPair.Allow(t.pairKey("login", email, ip))
	k := t.emailKey("login", email)
	t.loginAll.Allow(k)
	return t.failureDelay(t.loginAll.Count(k))
}

// loginSucceeded clears the address's failures (all IPs) and this IP's.
func (t emailThrottle) loginSucceeded(email, ip string) {
	t.loginPair.Reset(t.pairKey("login", email, ip))
	t.loginAll.Reset(t.emailKey("login", email))
}

// passwordReset clears the address's failures across IPs: its holder just
// proved the mailbox.
func (t emailThrottle) passwordReset(email string) {
	t.loginAll.Reset(t.emailKey("login", email))
}

// request takes one email-sending request for email from ip; release gives
// it back (the request ended before any email was queued).
func (t emailThrottle) request(email, ip string) (release func(), err error) {
	pk := t.pairKey("email", email, ip)
	if ok, retry := t.requestsPair.Allow(pk); !ok {
		return nil, httpx.RateLimited(retry)
	}
	k := t.emailKey("email", email)
	if ok, retry := t.requests.Allow(k); !ok {
		t.requestsPair.Release(pk)
		return nil, httpx.RateLimited(retry)
	}
	return func() { t.requestsPair.Release(pk); t.requests.Release(k) }, nil
}

// failureDelay is the progressive delay of the answer to the nth failure in
// the window: none for the first failureDelayFree, then doubling from
// failureDelayStep up to delayMax.
func (t emailThrottle) failureDelay(n int) time.Duration {
	if t.delayMax <= 0 || n <= failureDelayFree {
		return 0
	}
	d := failureDelayStep
	for i := failureDelayFree + 1; i < n && d < t.delayMax; i++ {
		d *= 2
	}
	return min(d, t.delayMax)
}

// sleep waits d, or until ctx ends.
func sleep(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	tm := time.NewTimer(d)
	defer tm.Stop()
	select {
	case <-tm.C:
	case <-ctx.Done():
	}
}
