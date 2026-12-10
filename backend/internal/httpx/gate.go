package httpx

import (
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Gate is a per-process ceiling on a class of routes (SG-T02h): a token
// bucket (Rate requests per second, Burst at once) and a cap on the requests
// in flight. A request past either is refused at once, before any database
// work, with 503 rate_limited and a Retry-After, so a flood of the public
// routes cannot take the connections the signed-in app needs.
type Gate struct {
	rate     float64
	burst    float64
	inflight chan struct{}
	now      func() time.Time

	mu     sync.Mutex
	tokens float64
	last   time.Time
}

// NewGate returns a gate of rate requests per second, burst at once and
// maxInFlight concurrent requests. A zero or negative value disables that
// bound; NewGate(0, 0, 0) lets everything through.
func NewGate(rate, burst, maxInFlight int) *Gate {
	g := &Gate{rate: float64(rate), burst: float64(max(burst, rate)), now: time.Now}
	g.tokens = g.burst
	if maxInFlight > 0 {
		g.inflight = make(chan struct{}, maxInFlight)
	}
	return g
}

// WithClock sets the clock (tests).
func (g *Gate) WithClock(now func() time.Time) *Gate {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = now
	g.last = time.Time{}
	return g
}

// Enter admits one request: release must be called when it ends. A refusal
// is an *Error to return as is (its RetryAfter is set).
func (g *Gate) Enter() (release func(), err *Error) {
	if g == nil {
		return func() {}, nil
	}
	if g.rate > 0 {
		g.mu.Lock()
		now := g.now()
		if !g.last.IsZero() {
			g.tokens = math.Min(g.burst, g.tokens+now.Sub(g.last).Seconds()*g.rate)
		}
		g.last = now
		if g.tokens < 1 {
			wait := time.Duration((1 - g.tokens) / g.rate * float64(time.Second))
			g.mu.Unlock()
			return nil, Overloaded(wait)
		}
		g.tokens--
		g.mu.Unlock()
	}
	if g.inflight == nil {
		return func() {}, nil
	}
	select {
	case g.inflight <- struct{}{}:
		return func() { <-g.inflight }, nil
	default:
		return nil, Overloaded(time.Second)
	}
}

// Wrap runs h behind the gate.
func (g *Gate) Wrap(h HandlerFunc) HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		release, err := g.Enter()
		if err != nil {
			return err
		}
		defer release()
		return h(w, r)
	}
}

// RateLimited is a 429 rate_limited whose Retry-After is retry (at least one
// second).
func RateLimited(retry time.Duration) *Error {
	e := TooManyRequests()
	e.RetryAfter = retry
	return e
}

// Overloaded is a 503 rate_limited: the server refuses work past a gate.
func Overloaded(retry time.Duration) *Error {
	return &Error{Status: http.StatusServiceUnavailable, Code: "rate_limited", Message: "the server is busy, try again shortly", RetryAfter: retry}
}

// SetRetryAfter writes d as a Retry-After header in whole seconds, at least 1.
func SetRetryAfter(w http.ResponseWriter, d time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(d.Seconds())))))
}

// Default Retry-After of a 429 or 503 that names none.
const (
	defaultRetry429 = 60 * time.Second
	defaultRetry503 = 5 * time.Second
)

// retryHeader makes sure a 429 or 503 carries a Retry-After: the error's
// own, else one already set by the handler, else a default.
func retryHeader(w http.ResponseWriter, e *Error) {
	switch {
	case e.RetryAfter > 0:
		SetRetryAfter(w, e.RetryAfter)
	case w.Header().Get("Retry-After") != "":
	case e.Status == http.StatusTooManyRequests:
		SetRetryAfter(w, defaultRetry429)
	case e.Status == http.StatusServiceUnavailable:
		SetRetryAfter(w, defaultRetry503)
	}
}
