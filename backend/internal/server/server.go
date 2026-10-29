// Package server wires the HTTP routes of the API.
package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Pinger checks the database (*pgxpool.Pool implements it).
type Pinger interface {
	Ping(ctx context.Context) error
}

// healthzDBTimeout bounds the database check, so /healthz answers quickly
// even when the database hangs.
const healthzDBTimeout = 2 * time.Second

// New returns the root handler for cfg, using database for health checks.
// authn serves the /app auth endpoints; nil leaves them out (health-only tests).
func New(cfg config.Config, database Pinger, authn *auth.Service) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /livez", httpx.Handle(livez))
	mux.Handle("GET /healthz", httpx.Handle(healthz(database)))
	mux.Handle("GET /revision.txt", revision(cfg.Revision))
	if authn != nil {
		authn.Routes(mux)
	}
	return mux
}

// livez reports that the process serves HTTP, without touching the database.
// The Docker HEALTHCHECK (kourassa -healthcheck) uses it: swarm replaces
// unhealthy containers, and restarting the API does not fix a database
// outage or a saturated pool.
func livez(w http.ResponseWriter, _ *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// healthz reports readiness including the database: 200
// {"db":"up","status":"ok"} or 503 {"db":"down","status":"degraded"}. The
// uptime monitor and scripts/smoke.sh use it.
func healthz(database Pinger) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		w.Header().Set("Cache-Control", "no-store")
		ctx, cancel := context.WithTimeout(r.Context(), healthzDBTimeout)
		defer cancel()
		if err := database.Ping(ctx); err != nil {
			slog.WarnContext(r.Context(), "healthz: database ping failed", "err", err)
			return httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"status": "degraded", "db": "down"})
		}
		return httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok", "db": "up"})
	}
}

// revision serves the deployed git sha as plain text (one line). The deploy
// job polls it until the new sha is live.
func revision(rev string) http.Handler {
	body := rev + "\n"
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, body)
	})
}
