package obs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// captureLogs points slog's default logger at a buffer for the test.
func captureLogs(t *testing.T, level string) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	l, err := NewLogger(&buf, LogOptions{Level: level, Version: "9.9.9"})
	if err != nil {
		t.Fatal(err)
	}
	prev := slog.Default()
	slog.SetDefault(l)
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func lines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if l == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("not JSON: %q", l)
		}
		out = append(out, m)
	}
	return out
}

func TestParseLevel(t *testing.T) {
	for in, want := range map[string]slog.Level{"": slog.LevelInfo, "DEBUG": slog.LevelDebug, "warning": slog.LevelWarn, " error ": slog.LevelError} {
		got, err := ParseLevel(in)
		if err != nil || got != want {
			t.Errorf("ParseLevel(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	if _, err := ParseLevel("loud"); err == nil {
		t.Error("ParseLevel(loud): want an error")
	}
	if _, err := ParseAccessLog("some"); err == nil {
		t.Error("ParseAccessLog(some): want an error")
	}
}

func TestLevelFilters(t *testing.T) {
	buf := captureLogs(t, "warn")
	slog.Info("hidden")
	slog.Warn("shown")
	got := lines(t, buf)
	if len(got) != 1 || got[0]["msg"] != "shown" || got[0]["version"] != "9.9.9" {
		t.Fatalf("lines = %v", got)
	}
}

func newMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /app/classes/{id}", func(w http.ResponseWriter, r *http.Request) {
		// As the authz registry does for every route.
		SetRoute(r.Context(), r.Pattern)
		SetAccount(r.Context(), "acc-1", "professor")
		slog.InfoContext(r.Context(), "inside")
		w.WriteHeader(http.StatusTeapot)
	})
	mux.HandleFunc("GET /app/boom", func(http.ResponseWriter, *http.Request) { panic("boom") })
	mux.HandleFunc("GET /livez", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("GET /app/slow", func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(15 * time.Millisecond)
		_, _ = w.Write([]byte("done"))
	})
	return mux
}

func TestMiddlewareLogsAndCounts(t *testing.T) {
	buf := captureLogs(t, "info")
	m := NewMetrics()
	h := Middleware(newMux(), MiddlewareOptions{Metrics: m, Slow: 10 * time.Millisecond})

	req := httptest.NewRequest("GET", "/app/classes/123?secret=x", nil)
	req.Header.Set(RequestIDHeader, "abcdef0123456789")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusTeapot || rec.Header().Get(RequestIDHeader) != "abcdef0123456789" {
		t.Fatalf("code %d id %q", rec.Code, rec.Header().Get(RequestIDHeader))
	}
	for _, p := range []string{"/livez", "/nope", "/app/boom", "/app/slow"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", p, nil))
		if p == "/app/boom" && rec.Code != http.StatusInternalServerError {
			t.Fatalf("panic answered %d", rec.Code)
		}
	}

	got := lines(t, buf)
	var inside, access, slow, panicked, unmatched bool
	for _, l := range got {
		switch {
		case l["msg"] == "inside":
			inside = l["request_id"] == "abcdef0123456789" && l["account_id"] == "acc-1" && l["route"] == "GET /app/classes/{id}"
		case l["msg"] == "http request" && l["route"] == "GET /app/classes/{id}":
			access = l["status"] == float64(418) && l["level"] == "INFO"
		case l["msg"] == "http request" && l["route"] == "GET /app/slow":
			slow = l["level"] == "WARN" && l["slow"] == true
		case l["msg"] == "handler panic":
			panicked = l["level"] == "ERROR" && l["panic"] == "boom"
		case l["msg"] == "http request" && l["route"] == "unmatched":
			unmatched = true
		}
		if route, _ := l["route"].(string); strings.Contains(route, "livez") && l["msg"] == "http request" {
			t.Error("health probe logged")
		}
		if s, _ := json.Marshal(l); strings.Contains(string(s), "secret") {
			t.Errorf("query string logged: %s", s)
		}
	}
	if !inside || !access || !slow || !panicked || !unmatched {
		t.Fatalf("inside=%v access=%v slow=%v panic=%v unmatched=%v\n%s", inside, access, slow, panicked, unmatched, buf)
	}

	var out bytes.Buffer
	e := newExpo(&out)
	m.writeTo(e)
	if err := e.flush(); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{
		`kourassa_http_requests_total{method="GET",route="/app/classes/{id}",status="4xx"} 1`,
		`kourassa_http_requests_total{method="GET",route="/livez",status="2xx"} 1`,
		`kourassa_http_requests_total{method="other",route="unmatched",status="4xx"} 1`,
		`kourassa_http_requests_total{method="GET",route="/app/boom",status="5xx"} 1`,
		`kourassa_http_panics_total 1`,
		`kourassa_http_request_duration_seconds_count{group="app"} 3`,
		`kourassa_http_request_duration_seconds_bucket{group="app",le="+Inf"} 3`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("metrics lack %q\n%s", want, text)
		}
	}
}

func TestAccessErrorsMode(t *testing.T) {
	buf := captureLogs(t, "info")
	h := Middleware(newMux(), MiddlewareOptions{Metrics: NewMetrics(), Access: AccessErrors, Slow: time.Hour})
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/app/slow", nil))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/app/classes/1", nil))
	n := 0
	for _, l := range lines(t, buf) {
		if l["msg"] == "http request" {
			n++
			if l["status"] != float64(418) {
				t.Errorf("a 2xx logged in errors mode: %v", l)
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d access lines, want 1", n)
	}
}

func TestBadRequestIDReplaced(t *testing.T) {
	captureLogs(t, "error")
	h := Middleware(newMux(), MiddlewareOptions{Metrics: NewMetrics()})
	req := httptest.NewRequest("GET", "/livez", nil)
	req.Header.Set(RequestIDHeader, "bad id\nwith newline")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if id := rec.Header().Get(RequestIDHeader); !validRequestID(id) || len(id) != 16 {
		t.Fatalf("id %q", id)
	}
}

func TestMetricsHandler(t *testing.T) {
	m := NewMetrics()
	m.JobFinished("mail.send", "done", 1500*time.Millisecond)
	m.ClientEvent("error")
	m.ClientEvent("weird")
	h := MetricsHandler(Sources{
		Version: "2.17.0", Revision: "abc", Env: "production", Start: time.Unix(1000, 0), Metrics: m,
		Ping:       func(context.Context) error { return errors.New("down") },
		Pool:       func() PoolStats { return PoolStats{Total: 3, Acquired: 1, Idle: 2, Max: 10} },
		DBSize:     func(context.Context) (int64, error) { return 4096, nil },
		WebSockets: func() int { return 7 },
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	text := rec.Body.String()
	for _, want := range []string{
		`kourassa_build_info{version="2.17.0",revision="abc",env="production",go_version="`,
		"kourassa_db_up 0\n",
		"kourassa_db_pool_acquired_conns 1\n",
		"kourassa_db_size_bytes 4096\n",
		"kourassa_websocket_connections 7\n",
		`kourassa_jobs_total{kind="mail.send",outcome="done"} 1`,
		`kourassa_jobs_seconds_total{kind="mail.send",outcome="done"} 1.5`,
		`kourassa_client_log_events_total{level="other"} 1`,
		"go_goroutines ",
		"kourassa_start_time_seconds 1000\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("metrics lack %q", want)
		}
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/metrics", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST answered %d", rec.Code)
	}
}

func TestEscapeLabel(t *testing.T) {
	if got := escapeLabel("a\"b\\c\nd"); got != `a\"b\\c\nd` {
		t.Errorf("escapeLabel = %q", got)
	}
}
