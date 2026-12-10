package auth

import (
	"strconv"
	"testing"
	"time"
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
	th := newEmailThrottle(10, time.Minute, 5, 2000)
	want := map[int]time.Duration{1: 0, 3: 0, 4: 250 * time.Millisecond, 5: 500 * time.Millisecond, 6: time.Second, 7: 2 * time.Second, 20: 2 * time.Second}
	for n, d := range want {
		if got := th.failureDelay(n); got != d {
			t.Errorf("failureDelay(%d) = %s, want %s", n, got, d)
		}
	}
	if newEmailThrottle(10, time.Minute, 5, 0).failureDelay(50) != 0 {
		t.Error("delay with the max at 0")
	}
	if th.emailKey("login", " A@Example.test ") != th.emailKey("login", "a@example.test") {
		t.Error("the address is not normalised")
	}
	if th.emailKey("login", "a@example.test") == th.emailKey("email", "a@example.test") {
		t.Error("purposes share a key")
	}
}
