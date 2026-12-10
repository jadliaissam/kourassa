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
)

// Defaults of a Config that leaves the per-address limits unset (tests that
// build a Config by hand).
const (
	defaultLoginEmailFailures  = 10
	defaultLoginEmailWindow    = 15 * time.Minute
	defaultEmailRequestPerHour = 5
	// failureDelayFree: failures within the window answered with no delay.
	failureDelayFree = 3
	failureDelayStep = 250 * time.Millisecond
)

// emailThrottle holds the per-address limiters.
type emailThrottle struct {
	key []byte
	// loginFails counts failed sign-ins per address; past the limit the
	// address is refused until the oldest failure leaves the window.
	loginFails *Limiter
	// requests counts the requests that send an email to an address
	// (forgot password, student sign-up).
	requests *Limiter
	delayMax time.Duration
}

func newEmailThrottle(failures int, window time.Duration, perHour, delayMaxMS int) emailThrottle {
	if failures <= 0 {
		failures = defaultLoginEmailFailures
	}
	if window <= 0 {
		window = defaultLoginEmailWindow
	}
	if perHour <= 0 {
		perHour = defaultEmailRequestPerHour
	}
	k := make([]byte, 32)
	_, _ = rand.Read(k)
	return emailThrottle{key: k, loginFails: NewLimiter(failures, window), requests: NewLimiter(perHour, time.Hour),
		delayMax: time.Duration(max(delayMaxMS, 0)) * time.Millisecond}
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
