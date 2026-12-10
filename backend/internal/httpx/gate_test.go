package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestGateRateAndBurst(t *testing.T) {
	now := time.Unix(1000, 0)
	g := NewGate(2, 4, 0).WithClock(func() time.Time { return now })
	for i := range 4 {
		if _, err := g.Enter(); err != nil {
			t.Fatalf("burst request %d refused", i)
		}
	}
	_, err := g.Enter()
	if err == nil || err.Status != http.StatusServiceUnavailable || err.Code != "rate_limited" || err.RetryAfter <= 0 {
		t.Fatalf("past the burst: %+v", err)
	}
	now = now.Add(500 * time.Millisecond) // one token back at 2/s
	if _, err := g.Enter(); err != nil {
		t.Fatal("refused after a token came back")
	}
	if _, err := g.Enter(); err == nil {
		t.Fatal("a second request passed on one token")
	}
	now = now.Add(time.Hour) // never more than the burst
	for range 4 {
		if _, err := g.Enter(); err != nil {
			t.Fatal("burst not refilled")
		}
	}
	if _, err := g.Enter(); err == nil {
		t.Fatal("bucket grew past the burst")
	}
}

func TestGateInFlight(t *testing.T) {
	g := NewGate(0, 0, 2)
	r1, _ := g.Enter()
	r2, _ := g.Enter()
	if _, err := g.Enter(); err == nil {
		t.Fatal("third request in flight admitted")
	}
	r1()
	r3, err := g.Enter()
	if err != nil {
		t.Fatal("refused after a release")
	}
	r2()
	r3()
	var nilGate *Gate
	if rel, err := nilGate.Enter(); err != nil || rel == nil {
		t.Fatal("nil gate refused")
	}
}

// Every 429 and 503 carries a Retry-After: the error's own, the handler's,
// or a default.
func TestRetryAfterAlways(t *testing.T) {
	for _, c := range []struct {
		name string
		h    HandlerFunc
		want string
	}{
		{"error's", func(w http.ResponseWriter, r *http.Request) error { return RateLimited(1500 * time.Millisecond) }, "2"},
		{"handler's", func(w http.ResponseWriter, r *http.Request) error {
			w.Header().Set("Retry-After", "7")
			return TooManyRequests()
		}, "7"},
		{"default 429", func(w http.ResponseWriter, r *http.Request) error { return TooManyRequests() }, "60"},
		{"default 503", func(w http.ResponseWriter, r *http.Request) error { return Overloaded(0) }, "5"},
	} {
		rec := httptest.NewRecorder()
		Handle(c.h).ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
		if got := rec.Header().Get("Retry-After"); got != c.want {
			t.Errorf("%s: Retry-After %q, want %q", c.name, got, c.want)
		}
	}
}
