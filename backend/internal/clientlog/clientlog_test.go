package clientlog

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/authz"
)

func TestCleanPath(t *testing.T) {
	for in, want := range map[string]string{
		"/app/classes/0b7c2f9e-1d2a-4c55-9f0e-0123456789ab/quizzes/42?tab=x#top": "/app/classes/:id/quizzes/:n",
		"/s/Ab3dEf6hIj9kLm2nOp5q":             "/s/:token",
		"https://www.kourassa.online/login?x": "/login",
		"https://example.com":                 "/",
		"/app/me":                             "/app/me",
	} {
		if got := CleanPath(in); got != want {
			t.Errorf("CleanPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSummaryCleansFields(t *testing.T) {
	online := true
	level, attrs := Summary(Event{
		Level: "ERROR", Kind: "api<script>", Message: strings.Repeat("é", 400) + "\x00", Page: "/s/Ab3dEf6hIj9kLm2nOp5q",
		Method: "POST", Path: "/public/surveys/Ab3dEf6hIj9kLm2nOp5q/answers?x=1", Status: 500, Code: "internal",
		RequestID: "abc123\nforged", Version: "2.17.0", Count: 3, Online: &online,
	})
	if level != slog.LevelError {
		t.Fatalf("level %v", level)
	}
	got := map[string]string{}
	for _, a := range attrs {
		got[a.Key] = a.Value.String()
	}
	if got["kind"] != "apiscript" || got["page"] != "/s/:token" || got["api_path"] != "/public/surveys/:token/answers" ||
		got["api_request_id"] != "abc123forged" || got["count"] != "3" || got["online"] != "true" || got["source"] != "web" {
		t.Fatalf("attrs %v", got)
	}
	if n := len([]rune(got["error_message"])); n != maxMessage+1 || strings.ContainsRune(got["error_message"], 0) {
		t.Fatalf("message cut to %d runes", n)
	}
	if lvl, _ := Summary(Event{Level: "shout"}); lvl != slog.LevelInfo {
		t.Errorf("unknown level read as %v", lvl)
	}
}

func serve(t *testing.T, cfg Config) (http.Handler, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, nil)
	New(cfg).Routes(reg)
	return mux, &buf
}

func post(h http.Handler, body, ctype string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/public/client-logs", strings.NewReader(body))
	req.Header.Set("Content-Type", ctype)
	req.RemoteAddr = "192.0.2.1:1234"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHandleLogsEvents(t *testing.T) {
	h, buf := serve(t, Config{Enabled: true, PerMin: 2})
	events := make([]Event, maxEvents+2)
	for i := range events {
		events[i] = Event{Level: "warn", Kind: "uncaught", Message: "boom"}
	}
	body, _ := json.Marshal(batch{Events: events})
	if rec := post(h, string(body), "application/json"); rec.Code != http.StatusNoContent {
		t.Fatalf("answered %d: %s", rec.Code, rec.Body)
	}
	if n := strings.Count(buf.String(), `"msg":"browser warn"`); n != maxEvents {
		t.Fatalf("%d events logged, want %d", n, maxEvents)
	}
	if !strings.Contains(buf.String(), "more events dropped") {
		t.Fatal("dropped events not reported")
	}
	if rec := post(h, `{"events":[]}`, "text/html"); rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("text/html answered %d", rec.Code)
	}
	if rec := post(h, `{"events":[]}`, "application/json"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("third POST answered %d, want 429", rec.Code)
	}
}

func TestHandleDisabled(t *testing.T) {
	h, buf := serve(t, Config{Enabled: false})
	if rec := post(h, `{"events":[{"level":"error","message":"x"}]}`, "application/json"); rec.Code != http.StatusNoContent {
		t.Fatalf("answered %d", rec.Code)
	}
	if buf.Len() != 0 {
		t.Fatalf("logged while disabled: %s", buf)
	}
}

func TestHandleBadBody(t *testing.T) {
	h, _ := serve(t, Config{Enabled: true, PerMin: 100})
	if rec := post(h, `not json`, "application/json"); rec.Code != http.StatusBadRequest {
		t.Fatalf("answered %d", rec.Code)
	}
	if rec := post(h, `{"events":[{"message":"`+strings.Repeat("x", maxBody)+`"}]}`, "application/json"); rec.Code != http.StatusBadRequest {
		t.Fatalf("oversized body answered %d", rec.Code)
	}
}
