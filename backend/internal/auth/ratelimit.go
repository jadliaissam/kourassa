package auth

import (
	"container/list"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// DefaultMaxKeys bounds the keys a Limiter keeps (RATE_LIMIT_MAX_KEYS,
// SG-T02h): a flood from many distinct addresses cannot grow its memory
// without bound. Past the cap the least recently seen key is evicted.
const DefaultMaxKeys = 100_000

var defaultMaxKeys atomic.Int64

func init() { defaultMaxKeys.Store(DefaultMaxKeys) }

// SetDefaultMaxKeys sets the key cap of the limiters made after the call
// (main, from RATE_LIMIT_MAX_KEYS). n <= 0 keeps the current cap.
func SetDefaultMaxKeys(n int) {
	if n > 0 {
		defaultMaxKeys.Store(int64(n))
	}
}

// Limiter is an in-process sliding-window rate limiter: at most `limit`
// events per key in any `window`. State is per process and lost on restart,
// which is enough for a single API instance. Memory is bounded: at most
// maxKeys keys (the least recently seen is evicted past it), each holding at
// most limit timestamps (keys x limit stays under maxStamps); idle keys are
// swept once per window, by the next call and by a timer that runs only
// while keys are held.
type Limiter struct {
	limit   int
	window  time.Duration
	maxKeys int
	now     func() time.Time

	mu      sync.Mutex
	hits    map[string]*list.Element // of *limitEntry, most recently seen first
	order   *list.List
	lastGC  time.Time
	sweeper *time.Timer
}

type limitEntry struct {
	key  string
	hits []time.Time
	seen time.Time
}

// NewLimiter returns a limiter allowing limit events per key per window.
func NewLimiter(limit int, window time.Duration) *Limiter {
	return &Limiter{limit: limit, window: window, maxKeys: keysFor(limit), now: time.Now,
		hits: map[string]*list.Element{}, order: list.New()}
}

// maxStamps bounds the timestamps one limiter holds (keys x limit), so a
// limiter with a large per-key limit keeps fewer keys (at least minKeys).
const (
	maxStamps = 2_000_000
	minKeys   = 100
)

func keysFor(limit int) int {
	return min(int(defaultMaxKeys.Load()), max(maxStamps/max(limit, 1), minKeys))
}

// WithMaxKeys sets the key cap (tests, or a limiter with few expected keys).
func (l *Limiter) WithMaxKeys(n int) *Limiter {
	l.mu.Lock()
	defer l.mu.Unlock()
	if n > 0 {
		l.maxKeys = n
	}
	return l
}

// Len is the number of keys held.
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.hits)
}

// Allow records an event for key and reports whether it is within the limit.
// When it is not, retryAfter is how long until the oldest event leaves the
// window; a refused event is not recorded.
func (l *Limiter) Allow(key string) (ok bool, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.gc(now)
	e := l.entry(key, now, true)
	if len(e.hits) >= l.limit {
		return false, e.hits[0].Add(l.window).Sub(now)
	}
	e.hits = append(e.hits, now)
	return true, 0
}

// Blocked reports, without recording an event, whether key is at its limit
// (and how long until it is not): for limits that count failures only, the
// caller checks first and records with Allow when the attempt fails.
func (l *Limiter) Blocked(key string) (blocked bool, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	e := l.entry(key, now, false)
	if e != nil && len(e.hits) >= l.limit {
		return true, e.hits[0].Add(l.window).Sub(now)
	}
	return false, 0
}

// Count is the number of key's events in the current window.
func (l *Limiter) Count(key string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if e := l.entry(key, l.now(), false); e != nil {
		return len(e.hits)
	}
	return 0
}

// Reset forgets key's events (a success that clears its failures).
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if el, ok := l.hits[key]; ok {
		l.remove(el)
	}
}

// Release gives back key's latest event: an Allow taken up front for an
// attempt that turned out not to count.
func (l *Limiter) Release(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if el, ok := l.hits[key]; ok {
		e := el.Value.(*limitEntry)
		if len(e.hits) > 0 {
			e.hits = e.hits[:len(e.hits)-1]
		}
	}
}

// entry returns key's entry with its expired events dropped, marked seen.
// With create a missing key is added (evicting the least recently seen key
// at the cap); without it a missing key is nil.
func (l *Limiter) entry(key string, now time.Time, create bool) *limitEntry {
	el, ok := l.hits[key]
	if !ok {
		if !create {
			return nil
		}
		for len(l.hits) >= l.maxKeys && l.order.Len() > 0 {
			l.remove(l.order.Back())
		}
		el = l.order.PushFront(&limitEntry{key: key})
		l.hits[key] = el
		l.arm()
	} else {
		l.order.MoveToFront(el)
	}
	e := el.Value.(*limitEntry)
	e.seen = now
	l.prune(e, now)
	return e
}

func (l *Limiter) remove(el *list.Element) {
	delete(l.hits, el.Value.(*limitEntry).key)
	l.order.Remove(el)
}

func (l *Limiter) prune(e *limitEntry, now time.Time) {
	cut := now.Add(-l.window)
	i := 0
	for i < len(e.hits) && !e.hits[i].After(cut) {
		i++
	}
	if i > 0 {
		e.hits = append(e.hits[:0], e.hits[i:]...)
	}
}

// gc drops idle keys once per window, so the map stays bounded by the number
// of distinct keys seen in the last two windows (and by maxKeys).
func (l *Limiter) gc(now time.Time) {
	if now.Sub(l.lastGC) < l.window {
		return
	}
	l.lastGC = now
	for el := l.order.Back(); el != nil; {
		prev := el.Prev()
		e := el.Value.(*limitEntry)
		if l.prune(e, now); len(e.hits) == 0 {
			l.remove(el)
		}
		el = prev
	}
}

// arm starts the sweep timer when none is pending. It reschedules itself
// while keys remain, so an idle limiter holds no timer and no keys.
func (l *Limiter) arm() {
	if l.sweeper != nil {
		return
	}
	l.sweeper = time.AfterFunc(l.window, l.sweep)
}

func (l *Limiter) sweep() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sweeper = nil
	l.lastGC = time.Time{}
	l.gc(l.now())
	if len(l.hits) > 0 {
		l.arm()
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
