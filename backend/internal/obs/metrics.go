package obs

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Metrics are the API's own counters, kept in memory and written in the
// Prometheus text format at each scrape. Every label takes values from a
// bounded set (route patterns, status classes, job kinds, log levels), so
// the number of series stays small: Grafana Cloud's free tier counts active
// series (docs/ops/monitoring.md).
type Metrics struct {
	inFlight atomic.Int64
	panics   atomic.Uint64

	mu        sync.Mutex
	requests  map[requestKey]uint64
	durations map[string]*histogram // by route group
	jobs      map[jobKey]*jobStat
	client    map[string]uint64 // browser log events by level
}

type requestKey struct{ method, route, status string }

type jobKey struct{ kind, outcome string }

type jobStat struct {
	count   uint64
	seconds float64
}

// Default is the process's metrics: the HTTP middleware, the job worker and
// the browser log endpoint record here; Handler writes them.
var Default = NewMetrics()

// NewMetrics returns empty metrics.
func NewMetrics() *Metrics {
	return &Metrics{
		requests:  map[requestKey]uint64{},
		durations: map[string]*histogram{},
		jobs:      map[jobKey]*jobStat{},
		client:    map[string]uint64{},
	}
}

// durationBuckets are the request latency buckets, in seconds.
var durationBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

type histogram struct {
	counts []uint64 // per bucket, not cumulative
	sum    float64
	count  uint64
}

func (h *histogram) observe(v float64) {
	i, _ := slices.BinarySearch(durationBuckets, v)
	if i < len(h.counts) {
		h.counts[i]++
	}
	h.sum += v
	h.count++
}

// ObserveRequest records one answered request. pattern is the matched route
// ("GET /app/classes/{id}"), "" when no route matched.
func (m *Metrics) ObserveRequest(pattern string, status int, d time.Duration) {
	method, route := splitPattern(pattern)
	key := requestKey{method: method, route: route, status: statusClass(status)}
	group := routeGroup(route)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests[key]++
	if group == "" {
		return
	}
	h := m.durations[group]
	if h == nil {
		h = &histogram{counts: make([]uint64, len(durationBuckets))}
		m.durations[group] = h
	}
	h.observe(d.Seconds())
}

// JobFinished records one attempt of a background job: outcome is done,
// retry, dead or released.
func (m *Metrics) JobFinished(kind, outcome string, d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := jobKey{kind, outcome}
	s := m.jobs[k]
	if s == nil {
		s = &jobStat{}
		m.jobs[k] = s
	}
	s.count++
	s.seconds += d.Seconds()
}

// ClientEvent counts one browser log event at level (error, warn, info).
func (m *Metrics) ClientEvent(level string) {
	switch level {
	case "error", "warn", "info":
	default:
		level = "other"
	}
	m.mu.Lock()
	m.client[level]++
	m.mu.Unlock()
}

// splitPattern turns "GET /app/x/{id}" into ("GET", "/app/x/{id}"); an
// unmatched request is ("other", "unmatched"), whatever its method and path,
// so a scan of random URLs adds no series.
func splitPattern(p string) (method, route string) {
	if p == "" {
		return "other", "unmatched"
	}
	if m, r, ok := strings.Cut(p, " "); ok {
		return m, r
	}
	return "any", p
}

func statusClass(s int) string {
	if s < 100 || s > 599 {
		return "other"
	}
	return strconv.Itoa(s/100) + "xx"
}

// routeGroup is the latency histogram a route counts in; "" for none (the
// WebSocket: its "request" lasts the whole session).
func routeGroup(route string) string {
	switch {
	case route == "/app/ws":
		return ""
	case strings.HasPrefix(route, "/app/"):
		return "app"
	case strings.HasPrefix(route, "/public/"):
		return "public"
	case route == "/mcp" || strings.HasPrefix(route, "/mcp/"):
		return "mcp"
	case strings.HasPrefix(route, "/oauth/") || strings.HasPrefix(route, "/.well-known/"):
		return "oauth"
	case strings.HasPrefix(route, "/cal/"):
		return "calendar"
	case route == "unmatched":
		return "unmatched"
	}
	return "other"
}

// writeTo writes m in the Prometheus text format.
func (m *Metrics) writeTo(e *expo) {
	e.gauge("kourassa_http_requests_in_flight", "Requests being served now.", float64(m.inFlight.Load()))
	e.counter("kourassa_http_panics_total", "Handler panics recovered by the middleware.", float64(m.panics.Load()))

	m.mu.Lock()
	defer m.mu.Unlock()

	e.header("kourassa_http_requests_total", "counter", "Answered requests by route, method and status class.")
	keys := make([]requestKey, 0, len(m.requests))
	for k := range m.requests {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b requestKey) int {
		return strings.Compare(a.route+" "+a.method+" "+a.status, b.route+" "+b.method+" "+b.status)
	})
	for _, k := range keys {
		e.sample("kourassa_http_requests_total", float64(m.requests[k]), "method", k.method, "route", k.route, "status", k.status)
	}

	e.header("kourassa_http_request_duration_seconds", "histogram", "Request latency by route group (app, public, mcp, oauth, calendar, other).")
	groups := make([]string, 0, len(m.durations))
	for g := range m.durations {
		groups = append(groups, g)
	}
	slices.Sort(groups)
	for _, g := range groups {
		h := m.durations[g]
		var cum uint64
		for i, le := range durationBuckets {
			cum += h.counts[i]
			e.sample("kourassa_http_request_duration_seconds_bucket", float64(cum), "group", g, "le", formatFloat(le))
		}
		e.sample("kourassa_http_request_duration_seconds_bucket", float64(h.count), "group", g, "le", "+Inf")
		e.sample("kourassa_http_request_duration_seconds_sum", h.sum, "group", g)
		e.sample("kourassa_http_request_duration_seconds_count", float64(h.count), "group", g)
	}

	jk := make([]jobKey, 0, len(m.jobs))
	for k := range m.jobs {
		jk = append(jk, k)
	}
	slices.SortFunc(jk, func(a, b jobKey) int { return strings.Compare(a.kind+" "+a.outcome, b.kind+" "+b.outcome) })
	e.header("kourassa_jobs_total", "counter", "Background job attempts by kind and outcome (done, retry, dead, released).")
	for _, k := range jk {
		e.sample("kourassa_jobs_total", float64(m.jobs[k].count), "kind", k.kind, "outcome", k.outcome)
	}
	e.header("kourassa_jobs_seconds_total", "counter", "Time spent in background job attempts by kind and outcome.")
	for _, k := range jk {
		e.sample("kourassa_jobs_seconds_total", m.jobs[k].seconds, "kind", k.kind, "outcome", k.outcome)
	}

	e.header("kourassa_client_log_events_total", "counter", "Browser log events received, by level.")
	levels := make([]string, 0, len(m.client))
	for l := range m.client {
		levels = append(levels, l)
	}
	slices.Sort(levels)
	for _, l := range levels {
		e.sample("kourassa_client_log_events_total", float64(m.client[l]), "level", l)
	}
}

// expo writes the Prometheus text exposition format (version 0.0.4).
type expo struct {
	w   *bufio.Writer
	err error
}

func newExpo(w io.Writer) *expo { return &expo{w: bufio.NewWriter(w)} }

func (e *expo) printf(format string, args ...any) {
	if e.err == nil {
		_, e.err = fmt.Fprintf(e.w, format, args...)
	}
}

func (e *expo) flush() error {
	if e.err != nil {
		return e.err
	}
	return e.w.Flush()
}

func (e *expo) header(name, kind, help string) {
	e.printf("# HELP %s %s\n# TYPE %s %s\n", name, help, name, kind)
}

func (e *expo) gauge(name, help string, v float64, labels ...string) {
	e.header(name, "gauge", help)
	e.sample(name, v, labels...)
}

func (e *expo) counter(name, help string, v float64, labels ...string) {
	e.header(name, "counter", help)
	e.sample(name, v, labels...)
}

// sample writes one line; labels are name, value pairs.
func (e *expo) sample(name string, v float64, labels ...string) {
	var b strings.Builder
	b.WriteString(name)
	if len(labels) > 0 {
		b.WriteByte('{')
		for i := 0; i+1 < len(labels); i += 2 {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(labels[i])
			b.WriteString(`="`)
			b.WriteString(escapeLabel(labels[i+1]))
			b.WriteByte('"')
		}
		b.WriteByte('}')
	}
	e.printf("%s %s\n", b.String(), formatFloat(v))
}

var labelEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

func escapeLabel(s string) string { return labelEscaper.Replace(s) }

func formatFloat(v float64) string {
	switch {
	case math.IsInf(v, 1):
		return "+Inf"
	case math.IsInf(v, -1):
		return "-Inf"
	case math.IsNaN(v):
		return "NaN"
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}
