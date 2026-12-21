// Package server wires the HTTP routes of the API.
package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/academic"
	"github.com/jadliaissam/kourassa/backend/internal/adminhome"
	"github.com/jadliaissam/kourassa/backend/internal/ai"
	"github.com/jadliaissam/kourassa/backend/internal/announcements"
	"github.com/jadliaissam/kourassa/backend/internal/assignments"
	"github.com/jadliaissam/kourassa/backend/internal/attempts"
	"github.com/jadliaissam/kourassa/backend/internal/attendance"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/calendar"
	"github.com/jadliaissam/kourassa/backend/internal/chat"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/clientlog"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/contact"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/engagement"
	"github.com/jadliaissam/kourassa/backend/internal/feedback"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/invites"
	"github.com/jadliaissam/kourassa/backend/internal/labs"
	"github.com/jadliaissam/kourassa/backend/internal/materials"
	"github.com/jadliaissam/kourassa/backend/internal/mcp"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/oauth"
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
	"github.com/jadliaissam/kourassa/backend/internal/studentmerge"
	"github.com/jadliaissam/kourassa/backend/internal/students"
	"github.com/jadliaissam/kourassa/backend/internal/surveys"
	"github.com/jadliaissam/kourassa/backend/internal/writtenexams"
)

// Pinger checks the database (*pgxpool.Pool implements it).
type Pinger interface {
	Ping(ctx context.Context) error
}

// healthzDBTimeout bounds the database check, so /healthz answers quickly
// even when the database hangs.
const healthzDBTimeout = 2 * time.Second

// Services are the domain services whose routes the API serves. A nil one
// leaves its routes out (health-only tests use the zero value).
type Services struct {
	Auth          *auth.Service
	Orgs          *orgs.Service
	Files         *files.Service
	Academic      *academic.Service
	Invites       *invites.Service
	Professors    *professors.Service
	Realtime      *realtime.Hub
	AdminHome     *adminhome.Service
	Courses       *courses.Service
	Classes       *classes.Service
	Roster        *roster.Service
	Attendance    *attendance.Service
	Participation *participation.Service
	Feedback      *feedback.Service
	Profiles      *profiles.Service
	Contact       *contact.Service
	Reports       *reports.Service
	Materials     *materials.Service
	// Grading serves a class's grade categories and grading rules (M3-T04).
	Grading *grading.Service
	// Quizzes serves a class's quiz builder (M3-T05).
	Quizzes *quizzes.Service
	// Labs (M4).
	Labs *labs.Service
	// File-submission assignments (M5-T02a).
	Assignments *assignments.Service
	// Presentations: the student presentations (PR-T01s).
	Presentations *presentations.Service
	// WrittenExams: the written exams and their scanned copies (WE-T01).
	WrittenExams *writtenexams.Service
	// Surveys: the class surveys and their public links (SV-T01s).
	Surveys *surveys.Service
	// Attempts serves the students' quiz attempts (M3-T06).
	Attempts *attempts.Service
	// Rubrics serves the professor's rubric library (M5-T03a).
	Rubrics *rubrics.Service
	// Notify serves the notification center (M7-T01a).
	Notify *notify.Service
	// Push serves the Android app's device routes (docs/specs/mobile.md).
	Push *push.Service
	// Announcements serves a class's announcements (M7-T02a).
	Announcements *announcements.Service
	// AI serves the AI keys (M9-T01a).
	AI *ai.Service
	// Chat serves a class's chat (M8-T01a).
	Chat *chat.Service
	// Calendar serves the students' and professors' calendar reads (M7-T05a).
	Calendar *calendar.Service
	// StudentMerge serves the admin's merge of duplicate student accounts
	// (M10-T07a).
	StudentMerge *studentmerge.Service
	// Engagement serves a class's points settings and points (M11-T01a).
	Engagement *engagement.Service
	// Risk serves a class's at-risk rules, flags and snoozes (M11-T03a).
	Risk *risk.Service
	// Search serves the professor's global search (UX1-T02s).
	Search *search.Service
	// Overview serves a class's overview read (UX2-T01s).
	Overview *overview.Service
	// Students serves the students list and its bulk actions (UX4-T01s).
	Students *students.Service
	// Projects serves student projects and internships (M12-T01a).
	Projects *projects.Service
	// PhD serves PhD supervision records, co-supervisors, and comments (M13-T01a).
	PhD *phd.Service
	// OAuth is the MCP connector's authorization server, the professors'
	// grants and the admin's providers, switch and limits (MCP-T01).
	OAuth *oauth.Service
	// MCP is the MCP connector's endpoint, /mcp (MCP-T02). Its tools run
	// the handlers registered here, in process.
	MCP *mcp.Service
	// ClientLog receives the web app's error reports at
	// POST /public/client-logs (docs/ops/monitoring.md).
	ClientLog *clientlog.Service
}

// New returns the root handler for cfg, using database for health checks.
func New(cfg config.Config, database Pinger, svc Services) http.Handler {
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc.Auth)
	reg.SetPublicGates(PublicGates(cfg))
	Routes(reg, cfg, database, svc)
	return mux
}

// PublicGates are the per-process ceilings of the unauthenticated routes
// (SG-T02h, docs/specs/rate-limits.md).
func PublicGates(cfg config.Config) authz.PublicGates {
	return authz.PublicGates{
		Surveys: httpx.NewGate(cfg.SurveyPublicRatePerSec, cfg.SurveyPublicBurst, cfg.SurveyPublicMaxInFlight),
		Auth:    httpx.NewGate(cfg.AuthRatePerSec, cfg.AuthBurst, cfg.AuthMaxInFlight),
		Other:   httpx.NewGate(cfg.PublicRatePerSec, cfg.PublicBurst, cfg.PublicMaxInFlight),
	}
}

// Routes registers every production route on reg. Tests build their own
// registry with it to add routes or enumerate them.
func Routes(reg *authz.Registry, cfg config.Config, database Pinger, svc Services) {
	reg.Handle("GET /livez", authz.Public, livez, authz.Ungated())
	reg.Handle("GET /healthz", authz.Public, healthz(database), authz.Ungated())
	reg.Handle("GET /revision.txt", authz.Public, revision(cfg.Revision), authz.Ungated())
	if authn := svc.Auth; authn != nil {
		reg.Handle("POST /app/auth/login", authz.Public, authn.HandleLogin)
		// Logout works for any session, and for an impersonation session too.
		reg.Handle("POST /app/auth/logout", authz.Public, authn.HandleLogout, authz.Ungated())
		reg.Handle("GET /app/me", authz.Self, authn.HandleMe)
		reg.Handle("GET /app/me/orgs", authz.Professor, authn.HandleMyOrgs)
		reg.Handle("POST /app/me/active-org", authz.Professor, authn.HandleSwitchOrg)
		reg.Handle("GET /app/me/sessions", authz.Self, authn.HandleDevices)
		reg.Handle("DELETE /app/me/sessions/{id}", authz.Self, authn.HandleRevokeDevice)
		reg.Handle("POST /app/me/sessions/revoke-others", authz.Self, authn.HandleRevokeOtherDevices)
		reg.Handle("POST /app/me/password", authz.Self, authn.HandleChangePassword)
		reg.Handle("PUT /app/me/preferences", authz.Self, authn.HandlePreferences)
		reg.Handle("PUT /app/me/pinned-sections", authz.Professor, authn.HandlePinnedSections)
		reg.Handle("PUT /app/me/app-installed", authz.Self, authn.HandleAppInstalled)
		reg.Handle("PUT /app/me/name", authz.Professor, authn.HandleProfessorNames)
		reg.Handle("POST /public/password/forgot", authz.Public, authn.HandleForgot)
		reg.Handle("POST /public/password/reset", authz.Public, authn.HandleReset)
		// Google sign-in (G-T01s): off without a client id and secret.
		reg.Handle("GET /public/auth/providers", authz.Public, authn.HandleProviders)
		if authn.GoogleEnabled() {
			reg.Handle("POST /app/auth/google/start", authz.Public, authn.HandleGoogleStart)
			reg.Handle("GET "+auth.GoogleCallbackPath, authz.Public, authn.HandleGoogleCallback)
			reg.Handle("POST /app/me/google/link", authz.Self, authn.HandleGoogleLink)
			reg.Handle("POST /app/me/google/reauth", authz.Self, authn.HandleGoogleReauth)
			reg.Handle("DELETE /app/me/google", authz.Self, authn.HandleGoogleUnlink)
		}
		// Native Google sign-in from the Android app (docs/specs/mobile.md).
		if authn.NativeGoogleEnabled() {
			reg.Handle("POST /public/auth/google/nonce", authz.Public, authn.HandleNativeNonce)
			reg.Handle("POST /app/auth/google/native", authz.Public, authn.HandleNativeGoogle)
		}
		// Student accounts (M1-T04a).
		reg.Handle("POST /public/classes/lookup", authz.Public, authn.HandleJoinLookup)
		reg.Handle("POST /public/students/signup", authz.Public, authn.HandleSignup)
		reg.Handle("POST /public/email/verify", authz.Public, authn.HandleVerifyLink)
		reg.Handle("POST /app/me/email/verify", authz.Self, authn.HandleVerifyCode)
		reg.Handle("POST /app/me/email/resend", authz.Self, authn.HandleVerifyResend)
		reg.Handle("POST /app/admin/professors/{accountId}/password-reset", authz.Platform, authn.HandleAdminReset)
		// Login emails (LE-T01s): the admin changes a primary address and
		// sends its reset link (no Google), adds and removes login emails; the
		// account changes a login email's password or gives it up.
		reg.Handle("GET /app/admin/accounts/{accountId}/logins", authz.Platform, authn.HandleAdminLogins)
		reg.Handle("PUT /app/admin/accounts/{accountId}/email", authz.Platform, authn.HandleAdminChangeEmail)
		reg.Handle("POST /app/admin/accounts/{accountId}/password-reset", authz.Platform, authn.HandleAdminSendReset)
		reg.Handle("POST /app/admin/accounts/{accountId}/emails", authz.Platform, authn.HandleAdminAddEmail)
		reg.Handle("DELETE /app/admin/accounts/{accountId}/emails/{emailId}", authz.Platform, authn.HandleAdminRemoveEmail)
		reg.Handle("POST /app/admin/accounts/{accountId}/emails/{emailId}/password-reset", authz.Platform, authn.HandleAdminEmailReset)
		reg.Handle("GET /app/me/emails", authz.Self, authn.HandleMyEmails)
		reg.Handle("POST /app/me/emails/{emailId}/password", authz.Self, authn.HandleMyEmailPassword)
		reg.Handle("DELETE /app/me/emails/{emailId}", authz.Self, authn.HandleMyEmailRemove)
		reg.Handle("POST /app/me/emails/{emailId}/accept", authz.Self, authn.HandleMyEmailAccept)
		// Read-only impersonation (M0-T20): stop is the one write an
		// impersonation session may make.
		reg.Handle("POST /app/auth/reauth", authz.Self, authn.HandleReauth)
		reg.Handle("POST /app/admin/impersonations", authz.Platform, authn.HandleStartImpersonation)
		reg.Handle("POST /app/auth/impersonation/stop", authz.Self, authn.HandleStopImpersonation, authz.AllowDuringImpersonation())
	}
	if svc.Orgs != nil {
		svc.Orgs.Routes(reg)
	}
	if svc.Files != nil {
		svc.Files.Routes(reg)
	}
	if svc.Academic != nil {
		svc.Academic.Routes(reg)
	}
	if svc.Invites != nil {
		svc.Invites.Routes(reg)
	}
	if svc.Professors != nil {
		svc.Professors.Routes(reg)
	}
	if svc.Feedback != nil {
		svc.Feedback.Routes(reg)
	}
	if svc.Profiles != nil {
		svc.Profiles.Routes(reg)
	}
	if svc.Contact != nil {
		svc.Contact.Routes(reg)
	}
	if svc.Reports != nil {
		svc.Reports.Routes(reg)
	}
	if svc.ClientLog != nil {
		svc.ClientLog.Routes(reg)
	}
	if svc.Materials != nil {
		svc.Materials.Routes(reg)
	}
	if svc.Grading != nil {
		svc.Grading.Routes(reg)
	}
	if svc.Assignments != nil {
		svc.Assignments.Routes(reg)
	}
	if svc.Presentations != nil {
		svc.Presentations.Routes(reg)
	}
	if svc.WrittenExams != nil {
		svc.WrittenExams.Routes(reg)
	}
	if svc.Surveys != nil {
		svc.Surveys.Routes(reg)
	}
	if svc.Rubrics != nil {
		svc.Rubrics.Routes(reg)
	}
	if svc.Notify != nil {
		svc.Notify.Routes(reg)
	}
	if svc.Push != nil {
		svc.Push.Routes(reg)
	}
	if svc.Announcements != nil {
		svc.Announcements.Routes(reg)
	}
	if svc.Calendar != nil {
		svc.Calendar.Routes(reg)
	}
	if svc.Chat != nil {
		svc.Chat.Routes(reg)
	}
	if svc.AI != nil {
		svc.AI.Routes(reg)
	}
	if svc.Labs != nil {
		svc.Labs.Routes(reg)
		svc.Labs.StudentRoutes(reg)
		svc.Labs.SubmissionRoutes(reg)
		svc.Labs.FeedbackRoutes(reg)
	}
	if svc.Quizzes != nil {
		svc.Quizzes.Routes(reg)
	}
	if svc.Attempts != nil {
		svc.Attempts.Routes(reg)
	}
	if svc.Roster != nil {
		svc.Roster.Routes(reg)
	}
	if svc.Classes != nil {
		svc.Classes.Routes(reg)
	}
	if svc.Attendance != nil {
		svc.Attendance.Routes(reg)
	}
	if svc.Participation != nil {
		svc.Participation.Routes(reg)
	}
	if svc.Courses != nil {
		svc.Courses.Routes(reg)
	}
	if svc.AdminHome != nil {
		svc.AdminHome.Routes(reg)
	}
	if svc.StudentMerge != nil {
		svc.StudentMerge.Routes(reg)
		svc.StudentMerge.PreparedRoutes(reg)
	}
	if svc.Engagement != nil {
		svc.Engagement.Routes(reg)
	}
	if svc.Risk != nil {
		svc.Risk.Routes(reg)
	}
	if svc.Search != nil {
		svc.Search.Routes(reg)
	}
	if svc.Overview != nil {
		svc.Overview.Routes(reg)
	}
	if svc.Students != nil {
		svc.Students.Routes(reg)
	}
	if svc.Projects != nil {
		svc.Projects.Routes(reg)
	}
	if svc.PhD != nil {
		svc.PhD.Routes(reg)
	}
	if svc.OAuth != nil {
		svc.OAuth.Routes(reg)
	}
	if svc.Realtime != nil && svc.Attendance != nil {
		svc.Attendance.Socket(svc.Realtime)
	}
	if svc.Realtime != nil && svc.Attempts != nil {
		svc.Attempts.Socket(svc.Realtime)
	}
	if svc.Realtime != nil && svc.Labs != nil {
		// The progress grid's channel (M4-T04).
		svc.Labs.Socket(svc.Realtime)
	}
	if svc.Realtime != nil && svc.Chat != nil {
		// chat.send (M8-T01a).
		svc.Chat.Socket(svc.Realtime)
	}
	if svc.Realtime != nil && svc.Quizzes != nil {
		// Moved deadlines and extensions reach the live progress (M3-T11).
		svc.Quizzes.WithPublisher(svc.Realtime)
	}
	if svc.Realtime != nil {
		// Any signed-in account; the hub guards each client message itself.
		reg.Handle("GET /app/ws", authz.Self, svc.Realtime.Serve)
	}
	if svc.MCP != nil {
		svc.MCP.Routes(reg)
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
