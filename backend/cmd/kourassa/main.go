// Command kourassa is the Kourassa API server.
//
//	kourassa               run the server (migrates the database first)
//	kourassa -healthcheck  GET localhost:$PORT/livez; exit 0 when the process
//	                       answers (the Docker HEALTHCHECK of the distroless
//	                       image; liveness only, no database check)
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/server"
)

const (
	shutdownTimeout = 15 * time.Second
	// dbReadyTimeout is how long startup waits for Postgres (it may start
	// after the API, or be restarting).
	dbReadyTimeout = 60 * time.Second
	// migrateLockTimeout is how long an instance waits for another one's
	// migration run to release the advisory lock.
	migrateLockTimeout = 5 * time.Minute
	healthcheckTimeout = 5 * time.Second
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "check GET /livez on localhost:$PORT and exit 0 (alive) or 1")
	flag.Parse()
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	if *healthcheck {
		if err := runHealthcheck(); err != nil {
			fmt.Fprintln(os.Stderr, "unhealthy:", err)
			os.Exit(1)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		slog.Error("kourassa failed", "err", err)
		os.Exit(1)
	}
}

func runHealthcheck() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), healthcheckTimeout)
	defer cancel()
	return checkHealth(ctx, fmt.Sprintf("http://127.0.0.1:%d/livez", cfg.Port))
}

// checkHealth succeeds only on HTTP 200.
func checkHealth(ctx context.Context, url string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	return nil
}

func run(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	pool, err := db.Open(cfg.DatabaseURL, cfg.DBMaxConns)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer pool.Close()
	if err := db.WaitReady(ctx, pool, dbReadyTimeout); err != nil {
		return err
	}
	res, err := db.Migrate(ctx, cfg.DatabaseURL, migrateLockTimeout)
	if err != nil {
		return err
	}
	slog.Info("database migrated", "applied", len(res.Applied), "versions", res.Applied, "db_version", res.DBVersion, "binary_version", res.Binary)

	ln, err := net.Listen("tcp", cfg.Addr())
	if err != nil {
		return err
	}
	slog.Info("kourassa starting", "addr", ln.Addr().String(), "revision", cfg.Revision)
	return serve(ctx, ln, server.New(cfg, pool))
}

// serve runs h on ln until ctx is cancelled, then drains in-flight requests
// for up to shutdownTimeout.
func serve(ctx context.Context, ln net.Listener, h http.Handler) error {
	// The 30 s read/write deadlines apply to every connection, hijacked ones
	// included: WebSocket handlers (M0 realtime task) must clear them on the
	// hijacked conn (http.ResponseController SetReadDeadline/SetWriteDeadline
	// with time.Time{}) and keep the heartbeat under 60 s, the CapRover front
	// nginx proxy timeout.
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	slog.Info("shutting down")
	sctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(sctx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
