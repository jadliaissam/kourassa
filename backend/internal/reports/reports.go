// Package reports receives the browser's reports (M8-T09): the
// Reporting-Endpoints header of the web nginx points CSP and Trusted Types
// violations here. Reports of any other type (deprecation, intervention,
// crash: a client could still send them) are dropped unlogged. Nothing
// is stored: each report is logged as a short summary, without query
// strings, fragments or the user's text. Spec: docs/specs/web-app.md
// ("Trusted Types and security headers").
package reports

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

const (
	// maxBody caps a request body; a browser batches a few reports per POST.
	maxBody = 64 << 10
	// maxLogged is how many reports of one POST are logged.
	maxLogged = 10
	// maxField caps every logged string.
	maxField = 200
	// globalPerMin bounds the log volume whatever the number of clients.
	globalPerMin = 600
)

// Config is what the service needs.
type Config struct {
	PerMin            int  // REPORT_RATE_PER_MIN: POSTs per client IP per minute
	TrustProxyHeaders bool // the client IP from X-Real-IP (behind the web nginx)
}

// Service serves POST /public/reports.
type Service struct {
	cfg    Config
	perIP  *auth.Limiter
	global *auth.Limiter
}

// New returns a Service.
func New(cfg Config) *Service {
	if cfg.PerMin <= 0 {
		cfg.PerMin = 30
	}
	return &Service{cfg: cfg, perIP: auth.NewLimiter(cfg.PerMin, time.Minute), global: auth.NewLimiter(globalPerMin, time.Minute)}
}

// Routes registers the public route.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("POST /public/reports", authz.Public, s.handle, authz.AllowNullOrigin())
}

// report is one report of the Reporting API (application/reports+json).
type report struct {
	Type      string         `json:"type"`
	URL       string         `json:"url"`
	UserAgent string         `json:"user_agent"`
	Body      map[string]any `json:"body"`
}

// legacyKeys maps the report-uri body (application/csp-report) to the
// Reporting API's names.
var legacyKeys = map[string]string{
	"document-uri": "documentURL", "blocked-uri": "blockedURL", "effective-directive": "effectiveDirective",
	"violated-directive": "effectiveDirective", "disposition": "disposition", "source-file": "sourceFile",
	"line-number": "lineNumber", "column-number": "columnNumber", "status-code": "statusCode", "script-sample": "sample",
}

// handle answers POST /public/reports: 204 once the CSP reports are logged
// (`Origin: null` is accepted: an opaque-origin upload); 429
// past REPORT_RATE_PER_MIN per client IP (or the global cap), 415 for
// another media type, 400 for a body over 64 KiB or not JSON.
func (s *Service) handle(w http.ResponseWriter, r *http.Request) error {
	key := "unknown"
	if ip, ok := auth.ClientIP(r, s.cfg.TrustProxyHeaders); ok {
		key = auth.LimitKey(ip)
	}
	if ok, retry := s.perIP.Allow(key); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
		return httpx.TooManyRequests()
	}
	if ok, retry := s.global.Allow(""); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
		return httpx.TooManyRequests()
	}
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "application/reports+json" && mt != "application/csp-report" && mt != "application/json" {
		return &httpx.Error{Status: http.StatusUnsupportedMediaType, Code: "unsupported_media_type", Message: "expected application/reports+json or application/csp-report"}
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return httpx.BadRequest("too_large", "a report body is at most 64 KiB")
	}
	if err != nil {
		return httpx.BadRequest("bad_request", "unreadable body")
	}
	reports, ok := parse(raw)
	if !ok {
		return httpx.BadRequest("bad_request", "invalid report body")
	}
	logged := 0
	for _, rep := range reports {
		if rep.Type != "csp-violation" {
			continue
		}
		if logged == maxLogged {
			slog.InfoContext(r.Context(), "browser report: more dropped", "dropped", countCSP(reports)-maxLogged)
			break
		}
		slog.InfoContext(r.Context(), "browser report", summary(rep, r.UserAgent())...)
		logged++
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func countCSP(reports []report) int {
	n := 0
	for _, rep := range reports {
		if rep.Type == "csp-violation" {
			n++
		}
	}
	return n
}

// parse reads a Reporting API array, or a single report-uri object.
func parse(raw []byte) ([]report, bool) {
	var list []report
	if err := json.Unmarshal(raw, &list); err == nil {
		return list, true
	}
	var legacy struct {
		Report map[string]any `json:"csp-report"`
	}
	if err := json.Unmarshal(raw, &legacy); err != nil || legacy.Report == nil {
		return nil, false
	}
	body := map[string]any{}
	for k, v := range legacy.Report {
		if name, ok := legacyKeys[k]; ok {
			body[name] = v
		}
	}
	return []report{{Type: "csp-violation", URL: str(legacy.Report["document-uri"]), Body: body}}, true
}

// summary is the log attributes of one report: its type, the page (path
// only), and the body fields that say what happened. A Trusted Types sample
// keeps only the sink's name ("Element innerHTML"), never the text written
// to it; any other sample is dropped.
func summary(rep report, ua string) []any {
	attrs := []any{"type", clip(rep.Type), "url", cleanURL(rep.URL)}
	if rep.UserAgent != "" {
		ua = rep.UserAgent
	}
	b := rep.Body
	for _, k := range []string{"effectiveDirective", "disposition", "blockedURL", "sourceFile", "documentURL"} {
		if v := str(b[k]); v != "" {
			if k == "effectiveDirective" || k == "disposition" {
				attrs = append(attrs, k, clip(v))
			} else {
				attrs = append(attrs, k, cleanURL(v))
			}
		}
	}
	for _, k := range []string{"lineNumber", "columnNumber", "statusCode"} {
		if n, ok := b[k].(float64); ok {
			attrs = append(attrs, k, int64(n))
		}
	}
	if strings.HasPrefix(str(b["effectiveDirective"]), "require-trusted-types-for") || str(b["effectiveDirective"]) == "trusted-types" {
		if sink, _, ok := strings.Cut(str(b["sample"]), "|"); ok {
			attrs = append(attrs, "sink", clip(sink))
		}
	}
	return append(attrs, "user_agent", clip(ua))
}

// cleanURL keeps a URL's scheme, host and path (no user, query or
// fragment: they may carry tokens); a keyword such as "inline" or "eval"
// is kept as it is.
func cleanURL(v string) string {
	u, err := url.Parse(v)
	if err != nil || u.Scheme == "" {
		before, _, _ := strings.Cut(v, "?")
		before, _, _ = strings.Cut(before, "#")
		return clip(before)
	}
	return clip((&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}).String())
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// clip cuts v to maxField bytes on a rune boundary.
func clip(v string) string {
	if len(v) <= maxField {
		return v
	}
	v = v[:maxField]
	for !utf8.ValidString(v) {
		v = v[:len(v)-1]
	}
	return v
}
