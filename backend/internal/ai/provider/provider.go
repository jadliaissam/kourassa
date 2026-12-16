// Package provider is the AI provider contract (M9 decision 4,
// docs/specs/ai.md "Outbound calls"): a Provider completes one request with
// JSON matching a schema; failures are an *Error carrying a stable code.
// Adapters call out only through internal/ai/netguard.
package provider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jadliaissam/kourassa/backend/internal/ai/netguard"
)

// Error codes, stable: stored on a request and shown in the web.
const (
	CodeKeyRejected    = "ai_key_rejected"    // 401, 403
	CodeProviderBusy   = "ai_provider_busy"   // 429
	CodeProviderError  = "ai_provider_error"  // 5xx, other non-2xx, transport failure, timeout
	CodeBadOutput      = "ai_bad_output"      // body too large, unreadable envelope, content not valid JSON
	CodeAddressRefused = "ai_address_refused" // the SSRF guard refused the base URL
)

// Request is one completion. Schema is the JSON Schema the answer must match
// (strict structured output); MaxTokens 0 leaves the provider's default.
type Request struct {
	System     string
	User       string
	SchemaName string
	Schema     json.RawMessage
	MaxTokens  int
	// Images are sent before the user text, in order (a photo to read);
	// none: a text-only request, sent as before.
	Images []Image
}

// Image is one picture sent with a request: its media type (image/jpeg,
// image/png or image/webp) and its bytes.
type Image struct {
	MediaType string
	Data      []byte
}

// Usage is the provider's token count.
type Usage struct {
	TokensIn  int
	TokensOut int
}

// Add sums two usages.
func (u Usage) Add(v Usage) Usage {
	return Usage{TokensIn: u.TokensIn + v.TokensIn, TokensOut: u.TokensOut + v.TokensOut}
}

// Response is a completion's JSON content and its usage.
type Response struct {
	JSON  json.RawMessage
	Usage Usage
}

// Provider completes a request. On error the Response still carries the
// usage when the provider reported one (an answer that was not JSON was
// still billed).
type Provider interface {
	Complete(ctx context.Context, req Request) (Response, error)
}

// Error is a provider failure. Its text holds only the code and the
// provider's own error code (sanitized), never the provider's message, a
// header or the key.
type Error struct {
	Code         string // one of the Code* constants
	ProviderCode string // the provider's error code or type, [A-Za-z0-9_.-]{1,40}, or ""
	cause        error
}

func (e *Error) Error() string {
	if e.ProviderCode != "" {
		return "ai: " + e.Code + " (provider code " + e.ProviderCode + ")"
	}
	return "ai: " + e.Code
}

// Unwrap returns the cause (a netguard sentinel, a context error, …), for
// errors.Is; it is not meant for display.
func (e *Error) Unwrap() error { return e.cause }

// NewError builds an *Error; providerCode is sanitized (dropped when it does
// not look like a code).
func NewError(code, providerCode string, cause error) *Error {
	return &Error{Code: code, ProviderCode: SanitizeCode(providerCode), cause: cause}
}

// CodeOf returns err's code: the *Error's, or CodeProviderError for any
// other non-nil error.
func CodeOf(err error) string {
	if err == nil {
		return ""
	}
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return CodeProviderError
}

var codeRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,40}$`)

// SanitizeCode keeps a provider error code only when it is 1–40 characters
// of [A-Za-z0-9_.-]; anything else (a sentence, an echoed value) is dropped.
// An adapter also drops a code that looks like its key (codeWithoutKey).
func SanitizeCode(s string) string {
	if codeRe.MatchString(s) {
		return s
	}
	return ""
}

// codeWithoutKey returns code unless it may be (part of) the key: it
// contains the key, or is 8 characters or more and the key contains it (an
// echoing gateway must not put the key into a stored error code).
func codeWithoutKey(code, key string) string {
	if code == "" || key == "" {
		return code
	}
	if strings.Contains(code, key) || (len(code) >= 8 && strings.Contains(key, code)) {
		return ""
	}
	return code
}

// transportError maps a failed HTTP call: a guard refusal is
// ai_address_refused, a cap ai_bad_output, anything else (timeout,
// redirect, connection) ai_provider_error.
func transportError(err error) *Error {
	switch {
	case errors.Is(err, netguard.ErrAddressRefused):
		return NewError(CodeAddressRefused, "", netguard.ErrAddressRefused)
	case errors.Is(err, netguard.ErrTooLarge):
		return NewError(CodeBadOutput, "", netguard.ErrTooLarge)
	case errors.Is(err, netguard.ErrRedirect):
		return NewError(CodeProviderError, "", netguard.ErrRedirect)
	case errors.Is(err, context.DeadlineExceeded):
		return NewError(CodeProviderError, "", context.DeadlineExceeded)
	case errors.Is(err, context.Canceled):
		return NewError(CodeProviderError, "", context.Canceled)
	default:
		// The transport's own text names the URL; keep it out of the chain.
		return NewError(CodeProviderError, "", nil)
	}
}

// statusError maps a non-2xx status.
func statusError(status int, providerCode string) *Error {
	switch {
	case status == 401 || status == 403:
		return NewError(CodeKeyRejected, providerCode, nil)
	case status == 429:
		return NewError(CodeProviderBusy, providerCode, nil)
	default:
		return NewError(CodeProviderError, providerCode, fmt.Errorf("http status %d", status))
	}
}

// CompleteJSON calls p and checks the answer with validate (nil: any JSON).
// An answer that is not JSON (or an unreadable envelope), or fails validate,
// is asked once more; a second failure is ai_bad_output. An answer over the
// size cap is not asked again (it would likely be as large, and as slow). The usage of both attempts is summed in
// the returned Response, also on error.
func CompleteJSON(ctx context.Context, p Provider, req Request, validate func(json.RawMessage) error) (Response, error) {
	var total Usage
	for attempt := 0; ; attempt++ {
		resp, err := p.Complete(ctx, req)
		total = total.Add(resp.Usage)
		if err == nil && validate != nil {
			if verr := validate(resp.JSON); verr != nil {
				err = NewError(CodeBadOutput, "", nil)
			}
		}
		if err == nil {
			resp.Usage = total
			return resp, nil
		}
		if CodeOf(err) != CodeBadOutput || errors.Is(err, netguard.ErrTooLarge) || attempt >= 1 {
			return Response{Usage: total}, err
		}
		if ctx.Err() != nil {
			return Response{Usage: total}, transportError(ctx.Err())
		}
	}
}

// b64 is an image's bytes as standard base64, as the three APIs take them.
func (i Image) b64() string { return base64.StdEncoding.EncodeToString(i.Data) }
