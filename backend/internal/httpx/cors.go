package httpx

import (
	"net/http"
	"strings"
)

// Cross-origin access for public, cookie-less endpoints that browser-based
// clients call from another site (the MCP connector's OAuth endpoints and
// discovery documents, later /mcp): any origin, never credentials. The
// registry applies them (authz.CrossOrigin); nothing else should.

// CORSDefaultHeaders are the request headers a cross-origin caller may send.
var CORSDefaultHeaders = []string{"Authorization", "Content-Type"}

// corsMaxAge is how long a browser may cache a preflight answer (seconds).
const corsMaxAge = "600"

// SetCORS marks a response readable from any origin, without credentials.
// expose lists the response headers a script may read besides the simple
// ones (WWW-Authenticate for a bearer challenge).
func SetCORS(w http.ResponseWriter, expose ...string) {
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", "*")
	if len(expose) > 0 {
		h.Set("Access-Control-Expose-Headers", strings.Join(expose, ", "))
	}
}

// CORSPreflight answers an OPTIONS preflight: 204 with the methods and
// request headers allowed from any origin, no credentials.
func CORSPreflight(methods, headers []string) HandlerFunc {
	allowMethods := strings.Join(append(append([]string(nil), methods...), http.MethodOptions), ", ")
	allowHeaders := strings.Join(headers, ", ")
	return func(w http.ResponseWriter, _ *http.Request) error {
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Access-Control-Allow-Methods", allowMethods)
		h.Set("Access-Control-Allow-Headers", allowHeaders)
		h.Set("Access-Control-Max-Age", corsMaxAge)
		h.Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
}
