package obs

import (
	"bufio"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"time"
)

// AccessLog selects the per-request log lines (LOG_ACCESS).
type AccessLog string

const (
	// AccessAll logs every request but the health probes (default).
	AccessAll AccessLog = "all"
	// AccessErrors logs only 4xx and 5xx answers and slow requests.
	AccessErrors AccessLog = "errors"
	// AccessOff logs none (handler errors and panics are still logged).
	AccessOff AccessLog = "off"
)

// ParseAccessLog reads a LOG_ACCESS value; empty is all.
func ParseAccessLog(s string) (AccessLog, error) {
	switch a := AccessLog(strings.ToLower(strings.TrimSpace(s))); a {
	case "":
		return AccessAll, nil
	case AccessAll, AccessErrors, AccessOff:
		return a, nil
	}
	return "", fmt.Errorf("unknown access log mode %q (want all, errors or off)", s)
}

// MiddlewareOptions configure Middleware.
type MiddlewareOptions struct {
	Access AccessLog
	// Slow: a request that takes longer is logged at warn, whatever Access
	// says (but off). Zero: 1 s.
	Slow time.Duration
	// Metrics records the requests; nil: Default.
	Metrics *Metrics
}

// quietPaths are polled by health checks every few seconds: counted in the
// metrics, never in the access log.
var quietPaths = map[string]bool{"/livez": true, "/healthz": true, "/revision.txt": true}

// RequestIDHeader carries the request id in and out: the web nginx sends
// its own; the API answers it, so a browser error report can name it.
const RequestIDHeader = "X-Request-Id"

// Middleware wraps the API's handler: a request id (kept from the web nginx
// or new) in the context and the X-Request-Id answer header, panic recovery,
// one access log line per request and the HTTP metrics. It never logs
// bodies, query strings, cookies or client addresses: the route pattern
// stands for the path, so ids in URLs are not logged either.
func Middleware(next http.Handler, opts MiddlewareOptions) http.Handler {
	m := opts.Metrics
	if m == nil {
		m = Default
	}
	slow := opts.Slow
	if slow <= 0 {
		slow = time.Second
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		id := r.Header.Get(RequestIDHeader)
		if !validRequestID(id) {
			id = newRequestID()
		}
		info := &requestInfo{id: id}
		w.Header().Set(RequestIDHeader, id)
		rw := &recorder{ResponseWriter: w}
		r = r.WithContext(withInfo(r.Context(), info))
		m.inFlight.Add(1)
		defer func() {
			m.inFlight.Add(-1)
			rec := recover()
			if rec == http.ErrAbortHandler {
				panic(rec)
			}
			if rec != nil {
				m.panics.Add(1)
				slog.ErrorContext(r.Context(), "handler panic", "method", r.Method, "panic", fmt.Sprint(rec), "stack", trimStack(debug.Stack()))
				if !rw.wroteHeader && !rw.hijacked {
					rw.Header().Set("Content-Type", "application/json; charset=utf-8")
					rw.WriteHeader(http.StatusInternalServerError)
					_, _ = rw.Write([]byte(`{"error":{"code":"internal","message":"internal error"}}` + "\n"))
				}
			}
			// ServeMux sets r.Pattern on this request when a route matched.
			pattern := r.Pattern
			status := rw.status
			if status == 0 {
				status = http.StatusOK
			}
			if rw.hijacked {
				status = http.StatusSwitchingProtocols
			}
			d := time.Since(start)
			m.ObserveRequest(pattern, status, d)
			logAccess(r, opts.Access, slow, pattern, status, rw.bytes, d)
		}()
		next.ServeHTTP(rw, r)
	})
}

func logAccess(r *http.Request, mode AccessLog, slow time.Duration, pattern string, status int, bytes int64, d time.Duration) {
	if mode == AccessOff {
		return
	}
	_, route := splitPattern(pattern)
	if quietPaths[route] && status < 500 {
		return
	}
	isSlow := d > slow && status != http.StatusSwitchingProtocols
	level := slog.LevelInfo
	switch {
	case status >= 500:
		level = slog.LevelError
	case isSlow, status == http.StatusTooManyRequests:
		level = slog.LevelWarn
	}
	if mode == AccessErrors && status < 400 && !isSlow {
		return
	}
	// The route attribute comes from the context (SetRoute) when the
	// registry served it; an unmatched request is logged as such.
	attrs := []slog.Attr{
		slog.String("method", r.Method),
		slog.Int("status", status),
		slog.Float64("duration_ms", float64(d.Microseconds())/1000),
		slog.Int64("bytes", bytes),
	}
	if pattern == "" {
		attrs = append(attrs, slog.String("route", "unmatched"))
	} else if info := infoFrom(r.Context()); info != nil {
		info.mu.Lock()
		if info.route == "" {
			info.route = pattern
		}
		info.mu.Unlock()
	}
	if isSlow {
		attrs = append(attrs, slog.Bool("slow", true))
	}
	slog.LogAttrs(r.Context(), level, "http request", attrs...)
}

// trimStack keeps the first 4 KiB of a stack trace (one log line stays
// small; the top frames are the useful ones).
func trimStack(s []byte) string {
	const max = 4 << 10
	if len(s) > max {
		s = s[:max]
	}
	return string(s)
}

// recorder notes the status and size written, and keeps the writer's
// optional abilities: Flush, Hijack (the WebSocket upgrade) and, through
// Unwrap, the http.ResponseController deadlines.
type recorder struct {
	http.ResponseWriter
	status      int
	bytes       int64
	wroteHeader bool
	hijacked    bool
}

func (w *recorder) WriteHeader(code int) {
	if !w.wroteHeader {
		w.status = code
		// 1xx answers are informational: the final one comes later.
		if code >= 200 {
			w.wroteHeader = true
		}
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *recorder) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.wroteHeader = true
		if w.status == 0 {
			w.status = http.StatusOK
		}
	}
	n, err := w.ResponseWriter.Write(p)
	w.bytes += int64(n)
	return n, err
}

func (w *recorder) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *recorder) Flush() {
	if !w.wroteHeader {
		w.wroteHeader = true
		if w.status == 0 {
			w.status = http.StatusOK
		}
	}
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *recorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	c, rw, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err == nil {
		w.hijacked = true
	}
	return c, rw, err
}
