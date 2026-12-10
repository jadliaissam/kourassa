package auth

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// The key cap holds under many distinct keys: the least recently seen is
// evicted, a recently seen key keeps its count (SG-T02h).
func TestLimiterBoundedMemory(t *testing.T) {
	now := time.Unix(1000, 0)
	l := NewLimiter(2, time.Minute).WithMaxKeys(100)
	l.now = func() time.Time { return now }
	l.Allow("hot")
	l.Allow("hot")
	for i := range 10000 {
		l.Allow("ip-" + strconv.Itoa(i))
		if i%50 == 0 {
			l.Blocked("hot") // seen: stays among the recent keys
		}
		if n := l.Len(); n > 100 {
			t.Fatalf("%d keys held, cap 100", n)
		}
	}
	if ok, _ := l.Allow("hot"); ok {
		t.Error("a recently seen key lost its count to the eviction")
	}
	if l.Count("ip-0") != 0 {
		t.Error("the oldest key was not evicted")
	}
}

// The timer sweeps idle keys with no further call, and stops once the
// limiter is empty.
func TestLimiterTimerSweep(t *testing.T) {
	l := NewLimiter(5, 20*time.Millisecond)
	for i := range 50 {
		l.Allow("k" + strconv.Itoa(i))
	}
	deadline := time.Now().Add(2 * time.Second)
	for l.Len() > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := l.Len(); n != 0 {
		t.Fatalf("%d idle keys left after the sweep", n)
	}
	l.mu.Lock()
	pending := l.sweeper != nil
	l.mu.Unlock()
	if pending {
		t.Error("the sweep timer is still armed on an empty limiter")
	}
}

func TestLimiterCountBlockedRelease(t *testing.T) {
	now := time.Unix(1000, 0)
	l := NewLimiter(2, time.Minute)
	l.now = func() time.Time { return now }
	if b, _ := l.Blocked("a"); b || l.Len() != 0 {
		t.Fatal("Blocked on an unknown key blocks or adds it")
	}
	l.Allow("a")
	l.Allow("a")
	if b, retry := l.Blocked("a"); !b || retry != time.Minute {
		t.Fatalf("at the limit: blocked=%v retry=%s", b, retry)
	}
	l.Release("a")
	if l.Count("a") != 1 {
		t.Fatalf("count after release %d", l.Count("a"))
	}
	now = now.Add(61 * time.Second)
	if l.Count("a") != 0 {
		t.Error("events outside the window counted")
	}
}

func TestFailureDelay(t *testing.T) {
	th := newEmailThrottle(ThrottleConfig{DelayMaxMS: 2000})
	want := map[int]time.Duration{1: 0, 3: 0, 4: 250 * time.Millisecond, 5: 500 * time.Millisecond, 6: time.Second, 7: 2 * time.Second, 20: 2 * time.Second}
	for n, d := range want {
		if got := th.failureDelay(n); got != d {
			t.Errorf("failureDelay(%d) = %s, want %s", n, got, d)
		}
	}
	if newEmailThrottle(ThrottleConfig{DelayMaxMS: -1}).failureDelay(50) != 0 {
		t.Error("delay with the max at 0")
	}
	if th.emailKey("login", " A@Example.test ") != th.emailKey("login", "a@example.test") {
		t.Error("the address is not normalised")
	}
	if th.emailKey("login", "a@example.test") == th.emailKey("email", "a@example.test") {
		t.Error("purposes share a key")
	}
}

// A limiter with a large per-key limit keeps fewer keys: keys x limit stays
// bounded.
func TestLimiterTimestampCap(t *testing.T) {
	if n := NewLimiter(100000, time.Hour).maxKeys; n != minKeys {
		t.Errorf("limit 100000: %d keys, want %d", n, minKeys)
	}
	if n := NewLimiter(300, time.Hour).maxKeys; n != maxStamps/300 {
		t.Errorf("limit 300: %d keys", n)
	}
	if n := NewLimiter(5, time.Minute).maxKeys; n != DefaultMaxKeys {
		t.Errorf("limit 5: %d keys, want the default cap", n)
	}
	l := NewLimiter(2, time.Minute)
	l.Allow("a")
	l.Reset("a")
	if l.Len() != 0 || l.Count("a") != 0 {
		t.Error("Reset kept the key")
	}
}

// A password reset clears the address's failures across IPs.
func TestThrottleResetClears(t *testing.T) {
	th := newEmailThrottle(ThrottleConfig{LoginAllIPsFailures: 2, DelayMaxMS: -1})
	th.loginFailed("a@example.test", "1.1.1.1")
	th.loginFailed("a@example.test", "2.2.2.2")
	if b, _ := th.loginBlocked("a@example.test", "3.3.3.3"); !b {
		t.Fatal("not blocked at the bar")
	}
	th.passwordReset(" A@example.test")
	if b, _ := th.loginBlocked("a@example.test", "3.3.3.3"); b {
		t.Error("still blocked after the reset")
	}
}

// A wait for a hash slot past the bound is a 503 rate_limited, not a hang.
func TestHasherBoundedWait(t *testing.T) {
	h := NewHasher(1).WithMaxWait(30 * time.Millisecond)
	release, err := h.acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	start := time.Now()
	_, err = h.Verify(context.Background(), "x", h.dummy)
	var he *httpx.Error
	if !errors.As(err, &he) || he.Status != http.StatusServiceUnavailable || he.Code != "rate_limited" {
		t.Fatalf("busy hasher: %v", err)
	}
	if time.Since(start) > time.Second {
		t.Errorf("waited %s", time.Since(start))
	}
}
