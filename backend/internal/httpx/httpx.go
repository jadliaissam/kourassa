// Package httpx is the small HTTP toolkit shared by all handlers: typed
// errors, a handler adapter and JSON encoding.
package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// maxJSONBody bounds a request body read by DecodeJSON.
const maxJSONBody = 1 << 16

// Error is an API error rendered as {"error":{"code":...,"message":...}};
// Line, when set, adds "line" (the 1-based line of a pasted text at fault).
type Error struct {
	Status        int
	Code, Message string
	Line          int
	// RetryAfter, when set, is sent as Retry-After. A 429 or 503 always
	// carries one (a default when neither the error nor the handler set it).
	RetryAfter time.Duration
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// NotFound is a 404 with the given code.
func NotFound(code string) *Error {
	return &Error{Status: http.StatusNotFound, Code: code, Message: "not found"}
}

// BadRequest is a 400 with the given code and message.
func BadRequest(code, message string) *Error {
	return &Error{Status: http.StatusBadRequest, Code: code, Message: message}
}

// Unauthorized is a 401 with the given code.
func Unauthorized(code string) *Error {
	return &Error{Status: http.StatusUnauthorized, Code: code, Message: "authentication required"}
}

// Conflict is a 409 with the given code and message (a unique value taken).
func Conflict(code, message string) *Error {
	return &Error{Status: http.StatusConflict, Code: code, Message: message}
}

// Forbidden is a 403 with the given code.
func Forbidden(code string) *Error {
	return &Error{Status: http.StatusForbidden, Code: code, Message: "forbidden"}
}

// TooManyRequests is a 429 with code "rate_limited".
func TooManyRequests() *Error {
	return &Error{Status: http.StatusTooManyRequests, Code: "rate_limited", Message: "too many requests, try again later"}
}

// CodeReadOnly is the neutral code of a write refused by a READ ONLY
// transaction. Under impersonation authz answers read_only_impersonation
// instead (authz.ReadOnlyRefusal).
const CodeReadOnly = "read_only"

// IsReadOnlyTx reports a write Postgres refused because the transaction is
// READ ONLY (SQLSTATE 25006): a "read that writes" that slipped past the
// route classification. It is a bug to fix, so it is logged, and answered 403
// rather than 500.
func IsReadOnlyTx(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "25006"
}

type errBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Line    int    `json:"line,omitempty"`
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
		switch {
		case errors.As(err, &he):
		case errors.Is(err, context.Canceled):
			return // the client went away; nobody reads a response
		case errors.Is(err, context.DeadlineExceeded):
			he = &Error{Status: http.StatusServiceUnavailable, Code: "timeout", Message: "the server is busy, try again"}
		case IsReadOnlyTx(err):
			slog.ErrorContext(r.Context(), "write in a read-only transaction", "method", r.Method, "path", r.Pattern, "err", err)
			he = Forbidden(CodeReadOnly)
		default:
			slog.ErrorContext(r.Context(), "handler error", "method", r.Method, "path", r.Pattern, "err", err)
			he = &Error{Status: http.StatusInternalServerError, Code: "internal", Message: "internal error"}
		}
		if he.Status == http.StatusTooManyRequests || he.Status == http.StatusServiceUnavailable {
			retryHeader(w, he)
		}
		var b errBody
		b.Error.Code, b.Error.Message, b.Error.Line = he.Code, he.Message, he.Line
		_ = JSON(w, he.Status, &b)
	})
}

// JSON writes v as a JSON response with the given status.
func JSON(w http.ResponseWriter, status int, v any) error {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(v)
}

// DecodeJSON reads the request body into v. The body must be
// application/json, at most 64 KiB, hold one object and no unknown fields;
// otherwise it returns a 400. Requiring the content type also keeps
// cross-site HTML forms from reaching state-changing endpoints.
func DecodeJSON(w http.ResponseWriter, r *http.Request, v any) error {
	return DecodeJSONLimit(w, r, v, maxJSONBody)
}

// DecodeJSONLimit is DecodeJSON with another size cap, for a body that holds
// a long text (a course syllabus or page: M2). A body over max is a 400.
func DecodeJSONLimit(w http.ResponseWriter, r *http.Request, v any, max int64) error {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		return BadRequest("bad_request", "expected application/json")
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, max))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return BadRequest("bad_request", "invalid JSON body")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return BadRequest("bad_request", "invalid JSON body")
	}
	return nil
}
