// Command kourassa is the Kourassa API server.
//
//	kourassa               run the server (migrates the database first)
//	kourassa seed-admin    migrate, then create the platform admin from
//	                       SEED_ADMIN_EMAIL / SEED_ADMIN_PASSWORD if missing
//	                       (the server does the same at startup when both are set)
//	kourassa send-test-email --to <addr> [--locale fr|ar] [--queue]
//	                       send a test email through the configured mailer (see
//	                       sendtest.go, docs/ops/email.md)
//	kourassa -healthcheck  GET localhost:$PORT/livez; exit 0 when the process
//	                       answers (the Docker HEALTHCHECK of the distroless
//	                       image; liveness only, no database check)
package main

import (
	// Embedded IANA zones (ROADMAP 2.7): org time zones validate and format the
	// same on every host, whatever zoneinfo the image has.
	_ "time/tzdata"

	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/academic"
	"github.com/jadliaissam/kourassa/backend/internal/adminhome"
	"github.com/jadliaissam/kourassa/backend/internal/ai"
	"github.com/jadliaissam/kourassa/backend/internal/ai/keyring"
	"github.com/jadliaissam/kourassa/backend/internal/ai/netguard"
	"github.com/jadliaissam/kourassa/backend/internal/announcements"
	"github.com/jadliaissam/kourassa/backend/internal/assignments"
	"github.com/jadliaissam/kourassa/backend/internal/attempts"
	"github.com/jadliaissam/kourassa/backend/internal/attendance"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/calendar"
	"github.com/jadliaissam/kourassa/backend/internal/chat"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/clientlog"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/contact"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/datarights"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/engagement"
	"github.com/jadliaissam/kourassa/backend/internal/feedback"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/invites"
	"github.com/jadliaissam/kourassa/backend/internal/labs"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
	"github.com/jadliaissam/kourassa/backend/internal/materials"
	"github.com/jadliaissam/kourassa/backend/internal/mcp"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/oauth"
	"github.com/jadliaissam/kourassa/backend/internal/obs"
	"github.com/jadliaissam/kourassa/backend/internal/orgs"
	"github.com/jadliaissam/kourassa/backend/internal/overview"
	"github.com/jadliaissam/kourassa/backend/internal/participation"
	"github.com/jadliaissam/kourassa/backend/internal/phd"
	"github.com/jadliaissam/kourassa/backend/internal/presentations"
	"github.com/jadliaissam/kourassa/backend/internal/professors"
	"github.com/jadliaissam/kourassa/backend/internal/profiles"
	"github.com/jadliaissam/kourassa/backend/internal/projects"
	"github.com/jadliaissam/kourassa/backend/internal/push"
	"github.com/jadliaissam/kourassa/backend/internal/quizzes"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
	"github.com/jadliaissam/kourassa/backend/internal/reports"
	"github.com/jadliaissam/kourassa/backend/internal/risk"
	"github.com/jadliaissam/kourassa/backend/internal/roster"
	"github.com/jadliaissam/kourassa/backend/internal/rubrics"
	"github.com/jadliaissam/kourassa/backend/internal/search"
	"github.com/jadliaissam/kourassa/backend/internal/server"
	"github.com/jadliaissam/kourassa/backend/internal/studentmerge"
	"github.com/jadliaissam/kourassa/backend/internal/students"
	"github.com/jadliaissam/kourassa/backend/internal/surveys"
	"github.com/jadliaissam/kourassa/backend/internal/writtenexams"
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
	// backgroundStopTimeout bounds waiting for the worker and the sweeper at
	// shutdown. The worker returns after its 8 s grace plus 1 s, which fits
	// Docker's default 10 s stop timeout (docs/ops/email.md).
	backgroundStopTimeout = 9500 * time.Millisecond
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
	var err error
	switch flag.Arg(0) {
	case "":
		err = run(ctx)
	case "seed-admin":
		err = runSeedAdmin(ctx)
	case "send-test-email":
		err = runSendTestEmail(ctx, flag.Args()[1:], os.Stdout)
	case "ai-rekey":
		err = runAIRekey(ctx, os.Stdout)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", flag.Arg(0))
		os.Exit(2)
	}
	if err != nil {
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

// startup connects as the DATABASE_URL user (the schema owner), waits for
// Postgres, migrates and seeds the platform admin when SEED_ADMIN_* is set.
// The returned pool is the owner's: the caller closes it once startup is done.
func startup(ctx context.Context, cfg config.Config) (*pgxpool.Pool, error) {
	owner, err := db.Open(cfg.DatabaseURL, 2)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	if err := db.WaitReady(ctx, owner, dbReadyTimeout); err != nil {
		owner.Close()
		return nil, err
	}
	res, err := db.Migrate(ctx, cfg.DatabaseURL, migrateLockTimeout)
	if err != nil {
		owner.Close()
		return nil, err
	}
	slog.Info("database migrated", "applied", len(res.Applied), "versions", res.Applied, "db_version", res.DBVersion, "binary_version", res.Binary)
	if cfg.SeedAdminEmail != "" {
		created, err := auth.SeedAdmin(ctx, owner, auth.NewHasher(1), cfg.SeedAdminEmail, cfg.SeedAdminPassword)
		if err != nil {
			owner.Close()
			return nil, err
		}
		slog.Info("platform admin seeded", "created", created)
	}
	return owner, nil
}

func runSeedAdmin(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	if cfg.SeedAdminEmail == "" {
		return errors.New("SEED_ADMIN_EMAIL and SEED_ADMIN_PASSWORD are required")
	}
	owner, err := startup(ctx, cfg)
	if err != nil {
		return err
	}
	owner.Close()
	return nil
}

// runAIRekey re-seals every AI key under AI_KEYRING's newest version
// (docs/specs/ai.md, Rotation). Idempotent; it prints only a count.
func runAIRekey(ctx context.Context, out io.Writer) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	ring, err := keyring.Parse(cfg.AIKeyring)
	if err != nil {
		return fmt.Errorf("AI_KEYRING: %w", err)
	}
	if ring == nil {
		return errors.New("AI_KEYRING is not set")
	}
	owner, err := startup(ctx, cfg)
	if err != nil {
		return err
	}
	defer owner.Close()
	n, err := ai.Rekey(ctx, owner, ring)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "ai-rekey: %d key(s) sealed with version %d\n", n, ring.Current())
	return nil
}

// requestPool opens the pool the handlers use. With API_DATABASE_URL it
// creates that restricted LOGIN role first (as the owner) and refuses to run
// if the role could bypass RLS; without it the pool uses DATABASE_URL and RLS
// rests on the per-transaction SET ROLE alone.
func requestPool(ctx context.Context, cfg config.Config, owner *pgxpool.Pool) (*pgxpool.Pool, error) {
	url := cfg.DatabaseURL
	if cfg.APIDatabaseURL != "" {
		url = cfg.APIDatabaseURL
		if err := db.EnsureLoginRole(ctx, owner, url); err != nil {
			return nil, fmt.Errorf("API_DATABASE_URL: %w", err)
		}
	} else {
		slog.Warn("API_DATABASE_URL is not set: requests connect as the DATABASE_URL user")
	}
	if staleCasablanca() {
		slog.Error("time zone data predates Morocco's permanent UTC+0 (tz 2026c): Casablanca times are an hour off; set ZONEINFO to a current zoneinfo.zip")
	}
	pool, err := db.Open(url, cfg.DBMaxConns)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	if err := db.WaitReady(ctx, pool, dbReadyTimeout); err != nil {
		pool.Close()
		return nil, err
	}
	if cfg.APIDatabaseURL != "" {
		if err := db.CheckRestricted(ctx, pool); err != nil {
			pool.Close()
			return nil, err
		}
	}
	return pool, nil
}

func run(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	// LOG_LEVEL and the release number on every line (docs/ops/monitoring.md).
	logger, err := obs.NewLogger(os.Stderr, obs.LogOptions{Level: cfg.LogLevel, Version: cfg.Version})
	if err != nil {
		return fmt.Errorf("config: LOG_LEVEL: %w", err)
	}
	slog.SetDefault(logger)
	start := time.Now()
	owner, err := startup(ctx, cfg)
	if err != nil {
		return err
	}
	pool, err := requestPool(ctx, cfg, owner)
	owner.Close()
	if err != nil {
		return err
	}
	defer pool.Close()

	m, err := mailer.New(cfg)
	if err != nil {
		return err
	}
	// Every in-memory limiter made from here keeps at most this many keys.
	auth.SetDefaultMaxKeys(cfg.RateLimitMaxKeys)
	authn := auth.New(cfg, pool)
	ring, err := keyring.Parse(cfg.AIKeyring)
	if err != nil {
		return fmt.Errorf("AI_KEYRING: %w", err)
	}
	// The sweeper's advisory locks live on their own small pool, so they can
	// never take connections from requests (docs/specs/jobs.md).
	lockPool, err := openLockPool(ctx, cfg)
	if err != nil {
		return err
	}
	defer lockPool.Close()
	hub := realtime.New(pool, authn, classes.Topics(pool), realtime.Options{})
	// The stored-event listener holds one dedicated connection (LISTEN), as
	// the request pool's user.
	listen := func(ctx context.Context) (*pgx.Conn, error) {
		return pgx.ConnectConfig(ctx, pool.Config().ConnConfig.Copy())
	}
	att := attendance.New(pool, attendance.Config{BaseURL: cfg.PublicBaseURL, TrustProxyHeaders: cfg.TrustProxyHeaders, WrongCodePerMin: cfg.CheckinWrongRatePerMin})
	fs, err := newFiles(cfg, pool)
	if err != nil {
		return err
	}
	// The account answers and the join lookup carry the orgs' media URLs (MD-T01s).
	authn.WithMedia(fs)
	mat := materials.New(pool)
	crs := courses.New(pool).WithFiles(fs).WithVideoProviders(cfg.VideoProviders)
	dr := datarights.New(pool, datarights.Config{Store: fs.Store()})
	quizAttempts := attempts.New(pool)
	quizSvc := quizzes.New(pool)
	grd := grading.New(pool).WithBaseURL(cfg.PublicBaseURL)
	cls := classes.New(pool).WithBaseURL(cfg.PublicBaseURL).WithFiles(fs)
	ntf := notify.New(pool)
	fcm, err := push.NewFCM(ctx, cfg)
	if err != nil {
		return err
	}
	var sender push.Sender
	if fcm != nil {
		sender = fcm
	}
	pushSvc := push.New(cfg, pool, sender)
	// The notifications' emails link back to the site (M7-T01d1).
	notify.SetBaseURL(cfg.PublicBaseURL)
	labSvc := labs.New(pool).WithFiles(fs)
	ann := announcements.New(pool)
	// Every AI provider call goes through the one guarded client (M9-T02a).
	aiSvc := ai.New(pool, ring).WithClient(netguard.New(netguard.Options{AllowInsecureLocal: cfg.AIAllowInsecureLocal, Timeout: ai.CallTimeout})).WithInsecureLocal(cfg.AIAllowInsecureLocal).WithProviderURLs(cfg.AIAnthropicBaseURL, cfg.AIGeminiBaseURL).WithLimits(ai.Limits{MonthlyRequests: cfg.AIMonthlyRequests, PerMinute: cfg.AIRatePerMinute})
	eng := engagement.New(pool)
	oauthSvc := oauth.New(cfg, pool)
	srv := surveys.New(pool, surveys.Config{TrustProxyHeaders: cfg.TrustProxyHeaders, CookieSecure: cfg.CookieSecure, ReadPerIPMin: cfg.SurveyReadPerIPMin, ReadPerLinkMin: cfg.SurveyReadPerLinkMin, SubmitPerIPMin: cfg.SurveySubmitPerIPMin, SubmitPerLinkMin: cfg.SurveySubmitPerLinkMin, SubmitGlobalPerLinkMin: cfg.SurveySubmitGlobalPerLinkMin, MissPerIPMin: cfg.SurveyMissPerIPMin})
	mcpSvc := mcp.New(cfg, pool, authn, oauthSvc)
	bg, err := newBackground(pool, lockPool, m, authn, hub, att, dr, mat, crs, quizSvc, quizAttempts, grd, cls, fs, labSvc, ntf, ann, aiSvc, eng, srv, oauthSvc, mcpSvc, pushSvc, fs.Store(), listen)
	if err != nil {
		return err
	}
	att.WithFiles(fs)
	ln, err := net.Listen("tcp", cfg.Addr())
	if err != nil {
		return err
	}
	slog.Info("kourassa starting", "addr", ln.Addr().String(), "revision", cfg.Revision, "env", cfg.DeployEnv, "log_level", cfg.LogLevel, "log_access", cfg.LogAccess, "metrics_addr", cfg.MetricsAddr, "mailer", cfg.Mailer, "files", cfg.FilesEnabled())

	// The worker and the sweeper stop with ctx, in parallel with the HTTP
	// drain; the pool closes only after both are done. If the server fails on
	// its own, stop them too.
	// The routes are registered before the workers start: an MCP task's
	// run reaches the web app's handlers through the registry.
	chatSvc := chat.New(pool, chat.Config{SendRate: cfg.ChatSendRate}).WithFiles(fs)
	handler := server.New(cfg, pool, server.Services{Auth: authn, Orgs: orgs.New(pool, fs), Files: fs, Academic: academic.New(pool), Invites: invites.New(pool, invites.Config{BaseURL: cfg.PublicBaseURL, TrustProxyHeaders: cfg.TrustProxyHeaders, LookupPerMin: cfg.InviteLookupRatePerMin, Auth: authn, Media: fs}), Professors: professors.New(pool), Realtime: hub, AdminHome: adminhome.New(pool, cfg.Revision, hub.Connections), StudentMerge: studentmerge.New(pool), Engagement: eng, Risk: risk.New(pool), Search: search.New(pool), Overview: overview.New(pool), Courses: crs, Classes: cls, Roster: roster.New(pool, fs).WithBaseURL(cfg.PublicBaseURL), Attendance: att, Participation: participation.New(pool), Feedback: feedback.New(pool, fs, feedback.Config{BaseURL: cfg.PublicBaseURL, PerHour: cfg.FeedbackRatePerHour}), Profiles: profiles.New(pool, fs), Materials: mat, Grading: grd, Quizzes: quizSvc, Labs: labSvc, Assignments: assignments.New(pool).WithFiles(fs), Presentations: presentations.New(pool).WithFiles(fs), WrittenExams: writtenexams.New(pool).WithFiles(fs), Surveys: srv, Rubrics: rubrics.New(pool), AI: aiSvc, Notify: ntf, Push: pushSvc, Announcements: ann, Chat: chatSvc, Students: students.New(pool, chatSvc), Projects: projects.New(pool).WithFiles(fs).WithChat(chatSvc), PhD: phd.New(pool).WithFiles(fs), OAuth: oauthSvc, MCP: mcpSvc, Calendar: calendar.New(pool).WithFeed(calendar.FeedConfig{BaseURL: cfg.PublicBaseURL, PerHour: cfg.CalendarFeedRatePerHour, PerIPHour: cfg.CalendarFeedIPRatePerHour, TrustProxyHeaders: cfg.TrustProxyHeaders}), Attempts: quizAttempts, Contact: contact.New(pool, contact.Config{PerHour: cfg.ContactRatePerHour, MaxPerDay: cfg.ContactMaxPerDay, TrustProxyHeaders: cfg.TrustProxyHeaders}), Reports: reports.New(reports.Config{PerMin: cfg.ReportRatePerMin, TrustProxyHeaders: cfg.TrustProxyHeaders}), ClientLog: clientlog.New(clientlog.Config{Enabled: cfg.ClientLogs, PerMin: cfg.ClientLogRatePerMin, TrustProxyHeaders: cfg.TrustProxyHeaders})})
	access, err := obs.ParseAccessLog(cfg.LogAccess)
	if err != nil {
		return fmt.Errorf("config: LOG_ACCESS: %w", err)
	}
	// Request ids, access lines, panic recovery and the HTTP metrics.
	handler = obs.Middleware(handler, obs.MiddlewareOptions{Access: access, Slow: cfg.LogSlow})
	if cfg.MetricsAddr != "" {
		stopMetrics, err := serveMetrics(cfg.MetricsAddr, obs.Sources{
			Version: cfg.Version, Revision: cfg.Revision, Env: cfg.DeployEnv, Start: start,
			Ping: pool.Ping, Pool: func() obs.PoolStats { return poolStats(pool) }, DBSize: dbSize(pool), WebSockets: hub.Connections,
		})
		if err != nil {
			return fmt.Errorf("METRICS_ADDR: %w", err)
		}
		defer stopMetrics()
	}
	bctx, stopBackground := context.WithCancel(ctx)
	bgDone := bg.start(bctx)
	err = serve(ctx, ln, handler, hub.Shutdown)
	stopBackground()
	select {
	case <-bgDone:
	case <-time.After(backgroundStopTimeout):
		// Jobs still running stay leased and run again after the lease.
		slog.Error("background tasks did not stop in time; exiting anyway", "timeout", backgroundStopTimeout.String())
	}
	return err
}

// serveMetrics serves GET /metrics (Prometheus text format) on addr, an
// internal port that neither Caddy nor the web nginx exposes: Grafana Alloy
// scrapes it on the compose network. The returned func stops it.
func serveMetrics(addr string, src obs.Sources) (func(), error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	// One path, no mux: public routes all go through authz.Registry.
	metrics := obs.MetricsHandler(src)
	only := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/metrics" {
			http.NotFound(w, r)
			return
		}
		metrics.ServeHTTP(w, r)
	})
	srv := &http.Server{Handler: only, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 30 * time.Second, ErrorLog: slog.NewLogLogger(slog.Default().Handler(), slog.LevelWarn)}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("metrics listener stopped", "err", err)
		}
	}()
	slog.Info("metrics listening", "addr", ln.Addr().String())
	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}, nil
}

func poolStats(pool *pgxpool.Pool) obs.PoolStats {
	st := pool.Stat()
	return obs.PoolStats{
		Total: st.TotalConns(), Acquired: st.AcquiredConns(), Idle: st.IdleConns(), Max: st.MaxConns(),
		AcquireCount: st.AcquireCount(), EmptyAcquire: st.EmptyAcquireCount(), AcquireWait: st.AcquireDuration(),
	}
}

// dbSize reads the database's size (one cheap catalog call per scrape).
func dbSize(pool *pgxpool.Pool) func(context.Context) (int64, error) {
	return func(ctx context.Context) (int64, error) {
		var n int64
		err := pool.QueryRow(ctx, "SELECT pg_database_size(current_database())").Scan(&n)
		return n, err
	}
}

// newFiles returns the files service: on the S3_* bucket, or without storage
// (routes answer 503) while the settings are unset or CHANGE_ME placeholders,
// so a deploy before the R2 bucket exists still starts.
func newFiles(cfg config.Config, pool *pgxpool.Pool) (*files.Service, error) {
	limits := files.Limits{MaxBytes: cfg.UploadMaxBytes, Types: cfg.UploadTypes}
	if !cfg.FilesEnabled() {
		slog.Warn("S3_* is not set: file uploads and downloads answer 503 files_not_configured")
		return files.New(pool, nil, limits), nil
	}
	store, err := files.NewS3(files.S3Config{
		Endpoint: cfg.S3Endpoint, Bucket: cfg.S3Bucket, Region: cfg.S3Region,
		AccessKeyID: cfg.S3AccessKeyID, SecretAccessKey: cfg.S3SecretAccessKey,
	})
	if err != nil {
		return nil, err
	}
	return files.New(pool, store, limits), nil
}

// serve runs h on ln until ctx is cancelled, then drains in-flight requests
// for up to shutdownTimeout.
// onShutdown (the WebSocket hub's) runs after the server stops accepting
// requests, with the same deadline: hijacked connections are not tracked by
// http.Server.
func serve(ctx context.Context, ln net.Listener, h http.Handler, onShutdown func(context.Context)) error {
	// The 30 s read/write deadlines apply to every connection, hijacked ones
	// included: the WebSocket hub (internal/realtime) clears them before the
	// upgrade and pings every 25 s, under the CapRover front nginx's 60 s.
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
		// The server's own errors (TLS, bad requests) as JSON log lines.
		ErrorLog: slog.NewLogLogger(slog.Default().Handler(), slog.LevelWarn),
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
	err := srv.Shutdown(sctx)
	if onShutdown != nil {
		onShutdown(sctx)
	}
	if err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// staleCasablanca reports zone data that still puts Casablanca at UTC+1
// after 2026-09-20 (Morocco stays at UTC+0 for good from then).
func staleCasablanca() bool {
	l, err := time.LoadLocation("Africa/Casablanca")
	if err != nil {
		return true
	}
	_, off := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC).In(l).Zone()
	return off != 0
}
