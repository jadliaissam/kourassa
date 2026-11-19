package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/jadliaissam/kourassa/backend/internal/ai/netguard"
)

// post sends body as JSON to url with header and returns the 2xx body. A
// non-2xx status is mapped by statusError after errCode, which reads the
// provider code from the error body (nil when unreadable) and may remap the
// status (0 keeps it);
// a transport failure by transportError; an answer over the cap is
// ai_bad_output.
func post(ctx context.Context, client *http.Client, url string, header http.Header, body any, errCode func(status int, body []byte) (int, string)) ([]byte, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("ai: encoding the request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		// Only a malformed stored base URL gets here; refuse it like the guard.
		return nil, NewError(CodeAddressRefused, "", netguard.ErrAddressRefused)
	}
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, transportError(err)
	}
	defer func() {
		// Drain a little so the connection can be reused, then close.
		_, _ = io.CopyN(io.Discard, resp.Body, 4096)
		_ = resp.Body.Close()
	}()
	data, err := netguard.ReadBody(resp.Body, netguard.MaxBody)
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		if err != nil {
			data = nil
		}
		status, code := errCode(resp.StatusCode, data)
		if status == 0 {
			status = resp.StatusCode
		}
		return nil, statusError(status, code)
	}
	if err != nil {
		if errors.Is(err, netguard.ErrTooLarge) {
			return nil, NewError(CodeBadOutput, "", netguard.ErrTooLarge)
		}
		return nil, transportError(err)
	}
	return data, nil
}

// firstCode returns the first of raws that is a JSON string passing
// SanitizeCode and not looking like key.
func firstCode(key string, raws ...json.RawMessage) string {
	for _, raw := range raws {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			if c := codeWithoutKey(SanitizeCode(s), key); c != "" {
				return c
			}
		}
	}
	return ""
}
