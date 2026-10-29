package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/config"
)

func do(t *testing.T, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	cfg := config.Default()
	cfg.Revision = "abc123"
	rec := httptest.NewRecorder()
	New(cfg).ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func TestHealthz(t *testing.T) {
	rec := do(t, http.MethodGet, "/healthz")
	if rec.Code != http.StatusOK || rec.Body.String() != "{\"status\":\"ok\"}\n" {
		t.Fatalf("%d %q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Fatalf("content-type %q", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("cache-control %q", cc)
	}
}

func TestRevision(t *testing.T) {
	rec := do(t, http.MethodGet, "/revision.txt")
	if rec.Code != http.StatusOK || rec.Body.String() != "abc123\n" {
		t.Fatalf("%d %q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Fatalf("content-type %q", ct)
	}
}

func TestHeadAllowed(t *testing.T) {
	// GET patterns also match HEAD (uptime monitors often use HEAD).
	if rec := do(t, http.MethodHead, "/healthz"); rec.Code != http.StatusOK {
		t.Fatalf("HEAD /healthz: %d", rec.Code)
	}
}

func TestMethodAndPath(t *testing.T) {
	if rec := do(t, http.MethodPost, "/healthz"); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /healthz: %d", rec.Code)
	}
	if rec := do(t, http.MethodGet, "/nope"); rec.Code != http.StatusNotFound {
		t.Fatalf("GET /nope: %d", rec.Code)
	}
}

func TestDeliberateFailure(t *testing.T) { t.Fatal("deliberate failure to prove CI blocks the PR") }
