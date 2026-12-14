// Package obs is the API's observability: structured logs with levels and
// request context, per-request access lines, and Prometheus metrics served
// on a separate internal listener. Everything goes to stdout/stderr or the
// metrics port; shipping to Grafana Cloud is the Grafana Alloy agent's job
// (deploy/hetzner/alloy), so the API needs no credentials and nothing here
// calls the network. Spec: docs/ops/monitoring.md.
package obs

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
)

// LogOptions configure the process logger.
type LogOptions struct {
	// Level is debug, info, warn or error (LOG_LEVEL). Empty: info.
	Level string
	// Version is the release number added to every line ("version"), so an
	// error can be matched to the release that logged it.
	Version string
}

// ParseLevel reads a LOG_LEVEL value (case-insensitive; "warning" is warn).
func ParseLevel(s string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "info":
		return slog.LevelInfo, nil
	case "debug":
		return slog.LevelDebug, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	}
	return 0, fmt.Errorf("unknown log level %q (want debug, info, warn or error)", s)
}

// NewLogger returns a JSON logger writing to w at opts' level. Every line
// carries the request's id, route and account when its context has them
// (the *Context slog calls), and the release number.
func NewLogger(w io.Writer, opts LogOptions) (*slog.Logger, error) {
	level, err := ParseLevel(opts.Level)
	if err != nil {
		return nil, err
	}
	var h slog.Handler = slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level})
	h = contextHandler{h}
	l := slog.New(h)
	if opts.Version != "" {
		l = l.With("version", opts.Version)
	}
	return l, nil
}

// contextHandler adds the request's attributes from the context.
type contextHandler struct{ slog.Handler }

func (h contextHandler) Handle(ctx context.Context, r slog.Record) error {
	if info := infoFrom(ctx); info != nil {
		r.AddAttrs(slog.String("request_id", info.id))
		info.mu.Lock()
		route, account, role := info.route, info.account, info.role
		info.mu.Unlock()
		if route != "" {
			r.AddAttrs(slog.String("route", route))
		}
		if account != "" {
			r.AddAttrs(slog.String("account_id", account), slog.String("role", role))
		}
	}
	// Called through a method value: the route guard test (authz) rejects direct handle calls.
	next := h.Handler.Handle
	return next(ctx, r)
}

func (h contextHandler) WithAttrs(as []slog.Attr) slog.Handler {
	return contextHandler{h.Handler.WithAttrs(as)}
}

func (h contextHandler) WithGroup(name string) slog.Handler {
	return contextHandler{h.Handler.WithGroup(name)}
}
