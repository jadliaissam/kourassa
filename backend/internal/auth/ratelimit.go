package auth

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// Limiter is an in-process sliding-window rate limiter: at most `limit`
// events per key in any `window`. State is per process and lost on restart,
// which is enough for a single API instance.
type Limiter struct {
	limit  int
	window time.Duration
	now    func() time.Time

	mu     sync.Mutex
	hits   map[string][]time.Time
	lastGC time.Time
}

// NewLimiter returns a limiter allowing limit events per key per window.
func NewLimiter(limit int, window time.Duration) *Limiter {
	return &Limiter{limit: limit, window: window, now: time.Now, hits: map[string][]time.Time{}}
}

// Allow records an event for key and reports whether it is within the limit.
// When it is not, retryAfter is how long until the oldest event leaves the
// window; a refused event is not recorded.
func (l *Limiter) Allow(key string) (ok bool, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.gc(now)
	h := l.prune(key, now)
	if len(h) >= l.limit {
		return false, h[0].Add(l.window).Sub(now)
	}
	l.hits[key] = append(h, now)
	return true, 0
}

// Blocked reports, without recording an event, whether key is at its limit
// (and how long until it is not): for limits that count failures only, the
// caller checks first and records with Allow when the attempt fails.
func (l *Limiter) Blocked(key string) (blocked bool, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	h := l.prune(key, now)
	if len(h) >= l.limit {
		return true, h[0].Add(l.window).Sub(now)
	}
	return false, 0
}

// Release gives back key's latest event: an Allow taken up front for an
// attempt that turned out not to count.
func (l *Limiter) Release(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if h := l.hits[key]; len(h) > 0 {
		l.hits[key] = h[:len(h)-1]
	}
}

func (l *Limiter) prune(key string, now time.Time) []time.Time {
	h := l.hits[key]
	cut := now.Add(-l.window)
	i := 0
	for i < len(h) && !h[i].After(cut) {
		i++
	}
	if i > 0 {
		h = h[i:]
		l.hits[key] = h
	}
	return h
}

// gc drops idle keys once per window, so the map stays bounded by the number
// of distinct keys seen in the last two windows.
func (l *Limiter) gc(now time.Time) {
	if now.Sub(l.lastGC) < l.window {
		return
	}
	l.lastGC = now
	for k := range l.hits {
		if len(l.prune(k, now)) == 0 {
			delete(l.hits, k)
		}
	}
}

// LimitKey is the rate-limit bucket of ip: the address for IPv4, the /64 for
// IPv6 (one subscriber typically controls a whole /64, so per-address buckets
// would be free for an attacker).
func LimitKey(ip netip.Addr) string {
	if ip.Is6() {
		return netip.PrefixFrom(ip, 64).Masked().String()
	}
	return ip.String()
}

// ClientIP is the address the request came from. With trustProxy it is the
// X-Real-IP set by the web nginx (the only way in), otherwise the socket peer.
// ok is false when no valid address is found.
func ClientIP(r *http.Request, trustProxy bool) (ip netip.Addr, ok bool) {
	if trustProxy {
		if a, err := netip.ParseAddr(strings.TrimSpace(r.Header.Get("X-Real-IP"))); err == nil {
			return a.Unmap(), true
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	a, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	return a.Unmap(), true
}
