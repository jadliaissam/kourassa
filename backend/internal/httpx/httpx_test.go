package httpx

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func serve(h HandlerFunc) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	Handle(h).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	return rec
}

func TestHandleOK(t *testing.T) {
	rec := serve(func(w http.ResponseWriter, _ *http.Request) error {
		return JSON(w, http.StatusCreated, map[string]int{"n": 1})
	})
	if rec.Code != http.StatusCreated || strings.TrimSpace(rec.Body.String()) != `{"n":1}` {
		t.Fatalf("%d %q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Fatalf("content-type %q", ct)
	}
}

func TestHandleTypedError(t *testing.T) {
	rec := serve(func(http.ResponseWriter, *http.Request) error { return NotFound("org_not_found") })
	want := `{"error":{"code":"org_not_found","message":"not found"}}`
	if rec.Code != http.StatusNotFound || strings.TrimSpace(rec.Body.String()) != want {
		t.Fatalf("%d %q", rec.Code, rec.Body.String())
	}
}

func TestHandleInternalErrorHidesDetails(t *testing.T) {
	rec := serve(func(http.ResponseWriter, *http.Request) error { return errors.New("db password leaked") })
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "leaked") {
		t.Fatalf("%d %q", rec.Code, rec.Body.String())
	}
}

func TestHandleContextErrors(t *testing.T) {
	// A disconnected client gets nothing; a deadline is a 503, not a logged 500.
	canceled := serve(func(http.ResponseWriter, *http.Request) error { return fmt.Errorf("wait: %w", context.Canceled) })
	if canceled.Body.Len() != 0 {
		t.Errorf("canceled: wrote %q", canceled.Body.String())
	}
	deadline := serve(func(http.ResponseWriter, *http.Request) error {
		return fmt.Errorf("wait: %w", context.DeadlineExceeded)
	})
	if deadline.Code != http.StatusServiceUnavailable || !strings.Contains(deadline.Body.String(), `"timeout"`) {
		t.Errorf("deadline: %d %q", deadline.Code, deadline.Body.String())
	}
}
