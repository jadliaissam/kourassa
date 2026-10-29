// Package httpx is the small HTTP toolkit shared by all handlers: typed
// errors, a handler adapter and JSON encoding.
package httpx

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
)

// Error is an API error rendered as {"error":{"code":...,"message":...}}.
type Error struct {
	Status        int
	Code, Message string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// NotFound is a 404 with the given code.
func NotFound(code string) *Error { return &Error{http.StatusNotFound, code, "not found"} }

type errBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// HandlerFunc is a handler that returns an error instead of writing it.
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

// Handle adapts h: *Error values are rendered with their status; any other
// error becomes a generic 500 and is logged (never sent to the client).
func Handle(h HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := h(w, r)
		if err == nil {
			return
		}
		var he *Error
		if !errors.As(err, &he) {
			slog.ErrorContext(r.Context(), "handler error", "method", r.Method, "path", r.Pattern, "err", err)
			he = &Error{http.StatusInternalServerError, "internal", "internal error"}
		}
		var b errBody
		b.Error.Code, b.Error.Message = he.Code, he.Message
		_ = JSON(w, he.Status, &b)
	})
}

// JSON writes v as a JSON response with the given status.
func JSON(w http.ResponseWriter, status int, v any) error {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(v)
}
