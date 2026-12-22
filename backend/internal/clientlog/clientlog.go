// Package clientlog receives the web app's own log events (uncaught errors,
// failed API calls, route error pages) at POST /public/client-logs and
// writes each as one structured log line with source "web", so the browser
// side shows up in the same logs as the API (Grafana Loki once Alloy ships
// them, docs/ops/monitoring.md). Nothing is stored.
//
// The events are cut to a few short fields: page and API paths lose their
// query strings, and ids and tokens in them become placeholders, so a
// survey link's token or a student's id never reaches the logs. Per-IP and
// global limits bound the volume, for Grafana Cloud's free log quota.
package clientlog

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/obs"
)

const (
	// maxBody caps a POST; the web app batches at most maxEvents events.
	maxBody = 32 << 10
	// maxEvents is how many events of one POST are logged.
	maxEvents = 10
	// globalPerMin bounds the POSTs whatever the number of clients.
	globalPerMin = 600
	// Field caps (characters).
	maxMessage = 300
	maxStack   = 2000
	maxPath    = 200
	maxShort   = 64
	maxAgent   = 200
)

// Config is what the service needs.
type Config struct {
	// Enabled (CLIENT_LOGS): false answers 204 and logs nothing.
	Enabled bool
	// PerMin (CLIENT_LOG_RATE_PER_MIN): POSTs per client IP per minute.
	PerMin            int
	TrustProxyHeaders bool // the client IP from X-Real-IP (behind the web nginx)
}

// Service serves POST /public/client-logs.
type Service struct {
	cfg    Config
	perIP  *auth.Limiter
	global *auth.Limiter
}

// New returns a Service.
func New(cfg Config) *Service {
	if cfg.PerMin <= 0 {
		cfg.PerMin = 12
	}
	return &Service{cfg: cfg, perIP: auth.NewLimiter(cfg.PerMin, time.Minute), global: auth.NewLimiter(globalPerMin, time.Minute)}
}

// Routes registers the public route.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("POST /public/client-logs", authz.Public, s.handle)
}

// Event is one browser log event, as the web app sends it
// (web/src/observability/client-log.ts). Unknown fields are ignored, so an
// older cached app keeps working.
type Event struct {
	Level   string `json:"level"`   // error, warn, info
	Kind    string `json:"kind"`    // uncaught, unhandled_rejection, api, route_error, ...
	Message string `json:"message"` // the error's message
	Stack   string `json:"stack"`
	Page    string `json:"page"` // location.pathname
	// API call that failed (kind api).
	Method    string `json:"method"`
	Path      string `json:"path"`
	Status    int    `json:"status"`
	Code      string `json:"code"`       // the API's error code
	RequestID string `json:"request_id"` // the API's X-Request-Id answer
	// The app's release and revision, and how many times the event repeated
	// since the last report.
	Version  string `json:"version"`
	Revision string `json:"revision"`
	Count    int    `json:"count"`
	// Online is navigator.onLine when the event happened.
	Online *bool `json:"online"`
}

type batch struct {
	Events []Event `json:"events"`
}

// handle answers POST /public/client-logs: 204 once logged (or dropped when
// disabled), 429 past the per-IP or global rate, 415 for another media
// type, 400 for a body over 32 KiB or not JSON.
func (s *Service) handle(w http.ResponseWriter, r *http.Request) error {
	if !s.cfg.Enabled {
		_, _ = io.Copy(io.Discard, http.MaxBytesReader(w, r.Body, maxBody))
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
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
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" && mt != "text/plain" {
		return &httpx.Error{Status: http.StatusUnsupportedMediaType, Code: "unsupported_media_type", Message: "expected application/json"}
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return httpx.BadRequest("too_large", "a log batch is at most 32 KiB")
	}
	if err != nil {
		return httpx.BadRequest("bad_request", "unreadable body")
	}
	var b batch
	if err := json.Unmarshal(raw, &b); err != nil {
		return httpx.BadRequest("bad_request", "invalid log batch")
	}
	agent := clip(r.UserAgent(), maxAgent)
	for i, ev := range b.Events {
		if i == maxEvents {
			slog.WarnContext(r.Context(), "browser log: more events dropped", "source", "web", "dropped", len(b.Events)-maxEvents)
			break
		}
		level, attrs := Summary(ev)
		attrs = append(attrs, slog.String("user_agent", agent))
		obs.Default.ClientEvent(levelName(level))
		slog.LogAttrs(r.Context(), level, "browser "+levelName(level), attrs...)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func levelName(l slog.Level) string {
	switch l {
	case slog.LevelError:
		return "error"
	case slog.LevelWarn:
		return "warn"
	}
	return "info"
}

// Summary is the log level and attributes of one event, every field cut
// and cleaned.
func Summary(ev Event) (slog.Level, []slog.Attr) {
	level := slog.LevelInfo
	switch strings.ToLower(ev.Level) {
	case "error":
		level = slog.LevelError
	case "warn", "warning":
		level = slog.LevelWarn
	}
	attrs := []slog.Attr{
		slog.String("source", "web"),
		slog.String("kind", token(ev.Kind)),
		slog.String("error_message", clip(ev.Message, maxMessage)),
	}
	if ev.Page != "" {
		attrs = append(attrs, slog.String("page", CleanPath(ev.Page)))
	}
	if ev.Stack != "" {
		attrs = append(attrs, slog.String("stack", clip(ev.Stack, maxStack)))
	}
	if ev.Path != "" {
		attrs = append(attrs, slog.String("api_method", token(ev.Method)), slog.String("api_path", CleanPath(ev.Path)))
	}
	if ev.Status != 0 {
		attrs = append(attrs, slog.Int("api_status", ev.Status))
	}
	if ev.Code != "" {
		attrs = append(attrs, slog.String("api_code", token(ev.Code)))
	}
	if ev.RequestID != "" {
		attrs = append(attrs, slog.String("api_request_id", token(ev.RequestID)))
	}
	if ev.Version != "" {
		attrs = append(attrs, slog.String("web_version", token(ev.Version)))
	}
	if ev.Revision != "" {
		attrs = append(attrs, slog.String("web_revision", token(ev.Revision)))
	}
	if ev.Count > 1 {
		attrs = append(attrs, slog.Int("count", min(ev.Count, 1_000_000)))
	}
	if ev.Online != nil {
		attrs = append(attrs, slog.Bool("online", *ev.Online))
	}
	return level, attrs
}

var (
	uuidRe   = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	numberRe = regexp.MustCompile(`^[0-9]+$`)
	// A long run of letters, digits, - and _ is a token (survey links,
	// invites, calendar feeds, file keys): never logged.
	tokenRe = regexp.MustCompile(`^[A-Za-z0-9_\-]{16,}$`)
	// The characters kept in short fields.
	shortRe = regexp.MustCompile(`[^A-Za-z0-9_.:\-]`)
)

// CleanPath drops a path's query and fragment and puts placeholders in
// place of its ids (:id, :n) and tokens (:token).
func CleanPath(p string) string {
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	// A full URL keeps its path only.
	if i := strings.Index(p, "://"); i >= 0 {
		rest := p[i+3:]
		if j := strings.IndexByte(rest, '/'); j >= 0 {
			p = rest[j:]
		} else {
			p = "/"
		}
	}
	segs := strings.Split(p, "/")
	for i, s := range segs {
		switch {
		case s == "":
		case uuidRe.MatchString(s):
			segs[i] = ":id"
		case numberRe.MatchString(s):
			segs[i] = ":n"
		case tokenRe.MatchString(s) || len(s) > 40:
			segs[i] = ":token"
		}
	}
	return clip(strings.Join(segs, "/"), maxPath)
}

// token keeps a short identifier-like field: letters, digits and _.:-
// only, at most 64 characters.
func token(s string) string {
	return clip(shortRe.ReplaceAllString(s, ""), maxShort)
}

// clip cuts s to max runes, with no invalid UTF-8 and no control
// characters but newlines and tabs (a stack keeps its lines).
func clip(s string, max int) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	n := 0
	for i := range s {
		if n == max {
			return s[:i] + "…"
		}
		n++
	}
	return s
}
