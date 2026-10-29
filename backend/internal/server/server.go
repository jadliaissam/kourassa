// Package server wires the HTTP routes of the API.
package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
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
	Routes(authz.NewRegistry(mux, authn), cfg, database, authn)
	return mux
}

// Routes registers every production route on reg. Tests build their own
// registry with it to add routes or enumerate them.
func Routes(reg *authz.Registry, cfg config.Config, database Pinger, authn *auth.Service) {
	reg.Handle("GET /livez", authz.Public, livez)
	reg.Handle("GET /healthz", authz.Public, healthz(database))
	reg.Handle("GET /revision.txt", authz.Public, revision(cfg.Revision))
	if authn != nil {
		reg.Handle("POST /app/auth/login", authz.Public, authn.HandleLogin)
		// Logout works for any session, and for an impersonation session too.
		reg.Handle("POST /app/auth/logout", authz.Public, authn.HandleLogout)
		reg.Handle("GET /app/me", authz.Self, authn.HandleMe)
	}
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
func revision(rev string) httpx.HandlerFunc {
	body := rev + "\n"
	return func(w http.ResponseWriter, _ *http.Request) error {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, err := io.WriteString(w, body)
		return err
	}
}
