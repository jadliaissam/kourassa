package main

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/ai"
	"github.com/jadliaissam/kourassa/backend/internal/announcements"
	"github.com/jadliaissam/kourassa/backend/internal/attempts"
	"github.com/jadliaissam/kourassa/backend/internal/attendance"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/datarights"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/engagement"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
	"github.com/jadliaissam/kourassa/backend/internal/labs"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
	"github.com/jadliaissam/kourassa/backend/internal/materials"
	"github.com/jadliaissam/kourassa/backend/internal/mcp"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/oauth"
	"github.com/jadliaissam/kourassa/backend/internal/push"
	"github.com/jadliaissam/kourassa/backend/internal/quizzes"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
	"github.com/jadliaissam/kourassa/backend/internal/surveys"
	"github.com/jadliaissam/kourassa/backend/internal/sweeper"
)

const (
	// deadJobRetention is how long dead jobs (and their payloads) are kept for
	// inspection before the sweeper deletes them.
	deadJobRetention = 30 * 24 * time.Hour
)

// background is the job worker, the sweeper and the stored-event listener,
// running next to the HTTP server in the API process (the first two on the
// request pool, the listener on its own connection).
type background struct {
	worker *jobs.Worker
	// aiWorker runs only AI requests (nil: AI off).
	aiWorker *jobs.Worker
	// mcpWorker runs only MCP tasks.
	mcpWorker *jobs.Worker
	sweeper   *sweeper.Sweeper
	// quick runs the quiz auto-submit alone (M3-T09).
	quick  *sweeper.Sweeper
	hub    *realtime.Hub
	listen realtime.Connect
}

// newBackground registers the job handlers and the sweeper tasks.
// lockPoolConns is the size of the sweepers' lock pool: one connection per
// task that may run at once (the main sweeper's, plus the quiz sweeper's one).
const lockPoolConns = sweeper.DefaultMaxConcurrent + 1

// openLockPool opens the small pool for the sweeper's advisory locks, as the
// same restricted user as the request pool.
func openLockPool(ctx context.Context, cfg config.Config) (*pgxpool.Pool, error) {
	url := cfg.DatabaseURL
	if cfg.APIDatabaseURL != "" {
		url = cfg.APIDatabaseURL
	}
	p, err := db.Open(url, lockPoolConns)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	if err := db.WaitReady(ctx, p, dbReadyTimeout); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

// listen opens the listener's connection (nil: no listener, in tests).
func newBackground(pool, lockPool *pgxpool.Pool, m mailer.Mailer, authn *auth.Service, hub *realtime.Hub, att *attendance.Service, dr *datarights.Service, mat *materials.Service, crs *courses.Service, quizSvc *quizzes.Service, quizAttempts *attempts.Service, grd *grading.Service, cls *classes.Service, fsvc *files.Service, lab *labs.Service, ntf *notify.Service, ann *announcements.Service, aiSvc *ai.Service, eng *engagement.Service, srv *surveys.Service, oauthSvc *oauth.Service, mcpSvc *mcp.Service, pushSvc *push.Service, store files.Store, listen realtime.Connect) (*background, error) {
	w := jobs.NewWorker(pool, jobs.Options{})
	w.Register(mailer.KindSendEmail, mailer.Handler(m))
	// A deleted file's object leaves the bucket (Round 102).
	w.Register(files.KindDeleteObject, files.DeleteObjectHandler(store, pool))
	// Pushes to the Android app (docs/specs/mobile.md); queued by notify.Tell.
	w.Register(push.KindNotify, pushSvc.Handler())
	// AI requests run on a worker of their own (M9-T02b): a slow provider
	// (up to 60 s a call, twice) never holds the mail and file jobs. It runs
	// only when AI is set up; otherwise requests stay queued until the
	// sweeper fails them.
	var aiWorker *jobs.Worker
	if aiSvc.Enabled() {
		aiWorker = jobs.NewWorker(pool, jobs.Options{Concurrency: ai.WorkerConcurrency})
		aiWorker.Register(ai.KindRequest, aiSvc.RequestHandler())
	}
	// MCP tasks run on a worker of their own (MCP-T07): a task may wait
	// minutes on an AI request, so it never holds the mail and file jobs;
	// its lease outlasts a task's run limit.
	mcpWorker := jobs.NewWorker(pool, jobs.Options{Concurrency: mcp.WorkerConcurrency, Lease: mcp.TaskLease})
	mcpWorker.Register(mcp.KindTask, mcpSvc.TaskHandler())

	// PGLocker makes each task single-run across API replicas; its connections
	// come from lockPool, at most MaxConcurrent of them.
	s := sweeper.New(sweeper.Options{Locker: sweeper.PGLocker{Pool: lockPool}, MaxConcurrent: sweeper.DefaultMaxConcurrent})
	// The quiz auto-submit has a sweeper of its own (M3-T09): long tasks of the
	// main one never hold it past its second.
	quick := sweeper.New(sweeper.Options{Locker: sweeper.PGLocker{Pool: lockPool}, MaxConcurrent: 1})
	if err := quick.Register(sweeper.Task{Name: "attempts.submit_due", Interval: attempts.SubmitEvery, Run: quizAttempts.SubmitDue}); err != nil {
		return nil, fmt.Errorf("sweeper: %w", err)
	}
	for _, t := range []sweeper.Task{
		{Name: "sessions.purge_expired", Interval: time.Hour, Run: authn.PurgeExpiredSessions},
		{Name: "jobs.bury_expired", Interval: time.Minute, Run: func(ctx context.Context) error {
			n, err := jobs.BuryExpired(ctx, pool, time.Now())
			if n > 0 {
				slog.WarnContext(ctx, "jobs: lease expired during the last attempt, marked dead", "count", n)
			}
			return err
		}},
		// Open attendance sessions close at their end, with absent records (M1-T10).
		{Name: "attendance.close_due", Interval: attendance.CloseEvery, Run: att.CloseDue},
		// Planned sessions of classes with the auto-open switch open at their start (UX5-T01s).
		{Name: "attendance.open_due", Interval: attendance.AutoOpenEvery, Run: att.AutoOpenDue},
		// The weekly timetable's planned sessions of the next 14 days (M7-T06a).
		{Name: "attendance.timetable_generate", Interval: attendance.TimetableEvery, Run: att.GenerateTimetable},
		// Archived classes: the owner prompted 30 days ahead, then purged (M3-T19c).
		{Name: "classes.purge_due", Interval: classes.PurgeEvery, Run: cls.PurgeDue},
		// Students whose 7 days of grace are over are purged (M1-T23b).
		{Name: "datarights.purge_due", Interval: datarights.PurgeEvery, Run: dr.PurgeDue},
		// Scheduled course content opens: content.released on the class (M2-T06).
		{Name: "materials.release_due", Interval: materials.ReleaseEvery, Run: mat.ReleaseDue},
		// Normal labs close at their due date (M4-T02a).
		{Name: "labs.close_due", Interval: labs.CloseEvery, Run: lab.CloseDue},
		// Normal labs whose opening date came: their students are told once (M7-T01c).
		{Name: "labs.announce_openings", Interval: labs.AnnounceOpeningsEvery, Run: lab.AnnounceOpenings},
		// Surveys: the scheduled opening's notice, the reminder and the closing date (SV-T02s).
		{Name: "surveys.run_due", Interval: surveys.DueEvery, Run: srv.RunDue},
		// Scheduled announcements whose time came are published, once (M7-T02a).
		{Name: "announcements.publish_due", Interval: announcements.PublishEvery, Run: ann.PublishDue},
		// Org files nothing points to after a day go, objects included (M3-T19e).
		{Name: "files.clean_unreferenced", Interval: files.CleanEvery, Run: fsvc.CleanUnreferenced},
		// Course files nothing uses after a day (an image never saved) go (Round 102).
		{Name: "courses.clean_orphan_files", Interval: courses.CleanEvery, Run: crs.CleanOrphanFiles},
		// Quizzes opening or closing with the clock are announced to their class (M3-T10).
		{Name: "quizzes.announce_windows", Interval: quizzes.AnnounceEvery, Run: quizSvc.AnnounceDue},
		// A deactivated professor's open quizzes close (M3-T19b).
		{Name: "quizzes.close_inactive_owners", Interval: quizzes.CloseInactiveEvery, Run: quizSvc.CloseInactiveOwners},
		// Classes in auto mode: closed, fully scored quizzes are published (M3-T16).
		{Name: "grading.publish_due", Interval: grading.PublishEvery, Run: grd.PublishDue},
		// Classes with engagement on: newly earned badges, once each (M11-T02a).
		{Name: "engagement.award_badges", Interval: engagement.SweepEvery, Timeout: engagement.SweepTimeout, Run: eng.AwardBadges},
		{Name: "ws.dedupe_prune", Interval: time.Hour, Run: hub.PruneDedupe},
		{Name: "events.prune", Interval: time.Hour, Run: hub.PruneEvents},
		// Notifications older than 90 days go, in bounded batches (M7-T01a).
		// AI requests running 5 minutes or queued 10 fail with ai_timeout (M9-T02b).
		{Name: "ai.fail_stale", Interval: ai.SweepEvery, Run: aiSvc.FailStale},
		{Name: "ai.purge_drafts", Interval: ai.PurgeEvery, Run: aiSvc.PurgeDrafts},
		{Name: "notifications.prune", Interval: notify.PruneEvery, Run: ntf.Prune},
		// MCP connector: expired OAuth requests, codes and tokens, idle
		// sessions, old quota counters, old revoked grants and unused
		// clients, in bounded batches (MCP-T01); the exports' files past
		// their life (MCP-T02); expired write confirmations (MCP-T05); lost and expired tasks (MCP-T07).
		{Name: "mcp.prune", Interval: oauth.PruneEvery, Run: func(ctx context.Context) error {
			if err := oauthSvc.Prune(ctx); err != nil {
				return err
			}
			if err := mcp.PruneFiles(ctx, pool); err != nil {
				return err
			}
			if err := mcp.PruneConfirmations(ctx, pool); err != nil {
				return err
			}
			return mcp.PruneTasks(ctx, pool)
		}},
		// MCP alerts to the platform admins (MCP-T03): the weekly "refused
		// on 3 of the last 7 days" suggestion, from Monday 08:00 Casablanca
		// once a week, and the global capacity check, at most an alert an
		// hour (each throttled by its alert row).
		{Name: "mcp.alerts_repeated", Interval: mcp.RepeatedEvery, Run: func(ctx context.Context) error {
			_, err := mcp.RepeatedAlerts(ctx, pool, oauthSvc.Issuer(), time.Now())
			return err
		}},
		{Name: "mcp.alerts_capacity", Interval: mcp.CapacityEvery, Run: func(ctx context.Context) error {
			_, err := mcp.CapacityAlerts(ctx, pool, oauthSvc.Issuer(), time.Now())
			return err
		}},
		// Professors who turned it on: the weekly summary, Monday from 07:00 org time, once a week (UX12-T07s).
		{Name: "notifications.weekly_summary", Interval: notify.WeeklyEvery, Run: ntf.SendWeeklySummaries},
		{Name: "jobs.prune_dead", Interval: time.Hour, Run: func(ctx context.Context) error {
			n, err := jobs.PruneDead(ctx, pool, time.Now().Add(-deadJobRetention))
			if n > 0 {
				slog.InfoContext(ctx, "jobs: pruned dead jobs", "count", n)
			}
			return err
		}},
	} {
		if err := s.Register(t); err != nil {
			return nil, fmt.Errorf("sweeper: %w", err)
		}
	}
	return &background{worker: w, aiWorker: aiWorker, mcpWorker: mcpWorker, sweeper: s, quick: quick, hub: hub, listen: listen}, nil
}

// start runs the worker and the sweeper until ctx ends. The returned channel
// closes once both have stopped (the worker lets in-flight jobs finish for up
// to its shutdown grace first).
func (b *background) start(ctx context.Context) <-chan struct{} {
	var wg sync.WaitGroup
	wg.Go(func() { _ = b.worker.Run(ctx) })
	if b.aiWorker != nil {
		wg.Go(func() { _ = b.aiWorker.Run(ctx) })
	}
	wg.Go(func() { _ = b.mcpWorker.Run(ctx) })
	wg.Go(func() { _ = b.sweeper.Run(ctx) })
	wg.Go(func() { _ = b.quick.Run(ctx) })
	if b.listen != nil {
		wg.Go(func() { b.hub.Listen(ctx, b.listen) })
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	return done
}
