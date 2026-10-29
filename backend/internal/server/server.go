// Package server wires the HTTP routes of the API.
package server

import (
	"io"
	"net/http"

	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// New returns the root handler for cfg.
func New(cfg config.Config) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /healthz", httpx.Handle(healthz))
	mux.Handle("GET /revision.txt", revision(cfg.Revision))
	return mux
}

// healthz reports liveness. The database check arrives with the DB layer.
func healthz(w http.ResponseWriter, _ *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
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
