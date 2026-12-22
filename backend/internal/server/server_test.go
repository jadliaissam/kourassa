package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/academic"
	"github.com/jadliaissam/kourassa/backend/internal/adminhome"
	"github.com/jadliaissam/kourassa/backend/internal/ai"
	"github.com/jadliaissam/kourassa/backend/internal/ai/keyring"
	"github.com/jadliaissam/kourassa/backend/internal/announcements"
	"github.com/jadliaissam/kourassa/backend/internal/assignments"
	"github.com/jadliaissam/kourassa/backend/internal/attempts"
	"github.com/jadliaissam/kourassa/backend/internal/attendance"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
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
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
	"github.com/jadliaissam/kourassa/backend/internal/writtenexams"
)

type pinger func(context.Context) error

func (p pinger) Ping(ctx context.Context) error { return p(ctx) }

var dbUp = pinger(func(context.Context) error { return nil })

func serve(t *testing.T, p Pinger, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	cfg := config.Default()
	cfg.Revision = "abc123"
	rec := httptest.NewRecorder()
	New(cfg, p, Services{}).ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func do(t *testing.T, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	return serve(t, dbUp, method, path)
}

func TestHealthz(t *testing.T) {
	rec := do(t, http.MethodGet, "/healthz")
	if rec.Code != http.StatusOK || rec.Body.String() != "{\"db\":\"up\",\"status\":\"ok\"}\n" {
		t.Fatalf("%d %q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Fatalf("content-type %q", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("cache-control %q", cc)
	}
}

func TestRevision(t *testing.T) {
	rec := do(t, http.MethodGet, "/revision.txt")
	if rec.Code != http.StatusOK || rec.Body.String() != "abc123\n" {
		t.Fatalf("%d %q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Fatalf("content-type %q", ct)
	}
}

func TestHeadAllowed(t *testing.T) {
	// GET patterns also match HEAD (uptime monitors often use HEAD).
	if rec := do(t, http.MethodHead, "/healthz"); rec.Code != http.StatusOK {
		t.Fatalf("HEAD /healthz: %d", rec.Code)
	}
}

func TestMethodAndPath(t *testing.T) {
	if rec := do(t, http.MethodPost, "/healthz"); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /healthz: %d", rec.Code)
	}
	if rec := do(t, http.MethodGet, "/nope"); rec.Code != http.StatusNotFound {
		t.Fatalf("GET /nope: %d", rec.Code)
	}
}

func TestHealthzDBDown(t *testing.T) {
	down := pinger(func(context.Context) error { return errors.New("connection refused") })
	rec := serve(t, down, http.MethodGet, "/healthz")
	if rec.Code != http.StatusServiceUnavailable || rec.Body.String() != "{\"db\":\"down\",\"status\":\"degraded\"}\n" {
		t.Fatalf("%d %q", rec.Code, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("cache-control %q", cc)
	}
}

// A hanging database must not hang /healthz.
func TestHealthzDBTimeout(t *testing.T) {
	hang := pinger(func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
	start := time.Now()
	rec := serve(t, hang, http.MethodGet, "/healthz")
	if rec.Code != http.StatusServiceUnavailable || time.Since(start) > healthzDBTimeout+time.Second {
		t.Fatalf("%d after %s", rec.Code, time.Since(start))
	}
}

func TestMain(m *testing.M) { testdb.Main(m) }

func TestHealthzRealDB(t *testing.T) {
	pool := testdb.New(t)
	if rec := serve(t, pool, http.MethodGet, "/healthz"); rec.Code != http.StatusOK {
		t.Fatalf("db up: %d %s", rec.Code, rec.Body)
	}
	pool.Close()
	if rec := serve(t, pool, http.MethodGet, "/healthz"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("pool closed: %d %s", rec.Code, rec.Body)
	}
}

// /livez never depends on the database.
func TestLivez(t *testing.T) {
	down := pinger(func(context.Context) error { t.Error("livez pinged the database"); return errors.New("down") })
	rec := serve(t, down, http.MethodGet, "/livez")
	if rec.Code != http.StatusOK || rec.Body.String() != "{\"status\":\"ok\"}\n" {
		t.Fatalf("%d %q", rec.Code, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("cache-control %q", cc)
	}
}

// Every production route obeys the access matrix (the checks the authz
// package runs on test routes, here on the real registry).
func TestProductionRoutesFollowAccessRules(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	Routes(reg, config.Default(), api, Services{Auth: svc, Contact: contact.New(api, contact.Config{}), Reports: reports.New(reports.Config{}), ClientLog: clientlog.New(clientlog.Config{Enabled: true}), Materials: materials.New(api), Grading: grading.New(api), Quizzes: quizzes.New(api), Labs: labs.New(api), Assignments: assignments.New(api), Presentations: presentations.New(api), WrittenExams: writtenexams.New(api), Surveys: surveys.New(api, surveys.Config{}), Rubrics: rubrics.New(api), AI: ai.New(api, testRing(t)), Notify: notify.New(api), Announcements: announcements.New(api), Chat: chat.New(api, chat.Config{}), Calendar: calendar.New(api), Attempts: attempts.New(api), Orgs: orgs.New(api, files.New(api, nil, files.Limits{})), Files: files.New(api, nil, files.Limits{}), Academic: academic.New(api), Invites: invites.New(api, invites.Config{BaseURL: config.Default().PublicBaseURL, Auth: svc}), Professors: professors.New(api), Realtime: realtime.New(api, svc, nil, realtime.Options{}), AdminHome: adminhome.New(api, "test", nil), StudentMerge: studentmerge.New(api), Engagement: engagement.New(api), Risk: risk.New(api), Search: search.New(api), Overview: overview.New(api), Students: students.New(api, chat.New(api, chat.Config{})), Projects: projects.New(api), PhD: phd.New(api), Courses: courses.New(api), Classes: classes.New(api), Roster: roster.New(api, files.New(api, nil, files.Limits{})), Attendance: attendance.New(api, attendance.Config{}), Participation: participation.New(api), Feedback: feedback.New(api, files.New(api, nil, files.Limits{}), feedback.Config{}), Profiles: profiles.New(api, files.New(api, nil, files.Limits{})), OAuth: oauth.New(config.Default(), api), MCP: mcp.New(config.Default(), api, svc, oauth.New(config.Default(), api))})
	world := authztest.NewWorld(t, svc, owner)
	if n := authztest.CheckRegistry(t, mux, world, reg.Routes()); n < 1 {
		t.Fatalf("checked %d routes", n)
	}
	want := map[string]authz.Access{
		"GET /app/me": authz.Self, "POST /app/auth/login": authz.Public, "POST /app/auth/logout": authz.Public, "GET /public/auth/providers": authz.Public,
		"GET /healthz": authz.Public, "GET /livez": authz.Public, "GET /revision.txt": authz.Public,
		"GET /app/admin/orgs": authz.Platform, "POST /app/admin/orgs": authz.Platform,
		"GET /app/admin/orgs/{id}": authz.Platform, "PUT /app/admin/orgs/{id}": authz.Platform,
		"POST /app/admin/orgs/{id}/archive": authz.Platform, "POST /app/admin/orgs/{id}/unarchive": authz.Platform,
		"PUT /app/admin/orgs/{id}/public-surveys": authz.Platform, // SV-T01s
		"GET /app/admin/orgs/{orgId}/years":       authz.Platform, "POST /app/admin/orgs/{orgId}/years": authz.Platform,
		"PUT /app/admin/orgs/{orgId}/years/{yearId}": authz.Platform, "DELETE /app/admin/orgs/{orgId}/years/{yearId}": authz.Platform,
		"POST /app/admin/orgs/{orgId}/years/{yearId}/semesters":                authz.Platform,
		"PUT /app/admin/orgs/{orgId}/years/{yearId}/semesters/{semesterId}":    authz.Platform,
		"DELETE /app/admin/orgs/{orgId}/years/{yearId}/semesters/{semesterId}": authz.Platform,
		"GET /app/years":                             authz.Professor,
		"GET /app/orgs/{org}/search":                 authz.Professor,
		"GET /app/classes/{id}/overview":             authz.Professor,
		"GET /app/classes/summary":                   authz.Professor,
		"GET /app/classes/{id}/students":             authz.Professor,
		"POST /app/classes/{id}/students/bulk/group": authz.Professor, "POST /app/classes/{id}/students/bulk/points": authz.Professor,
		"POST /app/classes/{id}/students/bulk/mute": authz.Professor, "POST /app/classes/{id}/students/bulk/remove": authz.Professor,
		"POST /app/classes/{id}/students/bulk/message":        authz.Professor,
		"GET /app/classes/{id}/students/{memberId}/profile":   authz.Professor,
		"POST /app/classes/{id}/students/{memberId}/reminder": authz.Professor,
		"GET /app/admin/orgs/{orgId}/invites":                 authz.Platform, "POST /app/admin/orgs/{orgId}/invites": authz.Platform,
		"POST /app/admin/orgs/{orgId}/invites/{inviteId}/resend": authz.Platform,
		"POST /app/admin/orgs/{orgId}/invites/{inviteId}/revoke": authz.Platform,
		"POST /public/invites/lookup":                            authz.Public,
		"GET /app/me/orgs":                                       authz.Professor, "POST /app/me/active-org": authz.Professor,
		"POST /public/invites/accept": authz.Public,
		"GET /app/me/invites":         authz.Professor, "POST /app/me/invites/{inviteId}/accept": authz.Professor,
		"GET /app/me/sessions": authz.Self, "DELETE /app/me/sessions/{id}": authz.Self,
		"POST /app/me/sessions/revoke-others": authz.Self,
		"POST /public/password/forgot":        authz.Public, "POST /public/password/reset": authz.Public,
		"POST /app/admin/professors/{accountId}/password-reset": authz.Platform,
		"GET /app/admin/accounts/{accountId}/logins":            authz.Platform, "PUT /app/admin/accounts/{accountId}/email": authz.Platform,
		"POST /app/admin/accounts/{accountId}/password-reset": authz.Platform, "POST /app/admin/accounts/{accountId}/emails": authz.Platform,
		"DELETE /app/admin/accounts/{accountId}/emails/{emailId}":              authz.Platform,
		"POST /app/admin/accounts/{accountId}/emails/{emailId}/password-reset": authz.Platform,
		"GET /app/me/emails": authz.Self, "POST /app/me/emails/{emailId}/password": authz.Self, "DELETE /app/me/emails/{emailId}": authz.Self,
		"POST /app/me/emails/{emailId}/accept": authz.Self,
		"GET /app/admin/professors":            authz.Platform, "GET /app/admin/professors/{id}": authz.Platform,
		"POST /app/admin/professors/{id}/deactivate": authz.Platform, "POST /app/admin/professors/{id}/reactivate": authz.Platform,
		"GET /app/admin/audit":          authz.Platform,
		"PUT /app/admin/orgs/{id}/logo": authz.Platform, "DELETE /app/admin/orgs/{id}/logo": authz.Platform,
		// Logos and banners (MD-T01s).
		"PUT /app/admin/orgs/{id}/banner": authz.Platform, "DELETE /app/admin/orgs/{id}/banner": authz.Platform,
		"POST /app/courses/{id}/media/{slot}/upload": authz.Professor, "PUT /app/courses/{id}/media/{slot}": authz.Professor,
		"DELETE /app/courses/{id}/media/{slot}":      authz.Professor,
		"POST /app/classes/{id}/media/{slot}/upload": authz.Professor, "PUT /app/classes/{id}/media/{slot}": authz.Professor,
		"DELETE /app/classes/{id}/media/{slot}": authz.Professor,
		"POST /app/files":                       authz.Self, "GET /app/files/{id}": authz.Self, "GET /app/admin/files/usage": authz.Platform,
		"GET /app/admin/home":               authz.Platform,
		"GET /app/admin/orgs/{id}/students": authz.Platform, "POST /app/admin/orgs/{id}/student-merges/preview": authz.Platform,
		"POST /app/admin/orgs/{id}/student-merges": authz.Platform,
		"GET /app/courses":                         authz.Professor, "POST /app/courses": authz.Professor,
		"GET /app/courses/{id}": authz.Professor, "PUT /app/courses/{id}": authz.Professor,
		"GET /app/classes": authz.Professor, "POST /app/classes": authz.Professor,
		"GET /app/classes/{id}": authz.Professor, "PUT /app/classes/{id}": authz.Professor,
		"POST /app/classes/{id}/join-code":          authz.Professor,
		"PUT /app/classes/{id}/email-settings":      authz.Professor,
		"PUT /app/classes/{id}/ai-settings":         authz.Professor,
		"PUT /app/classes/{id}/attendance-settings": authz.Professor,
		"GET /app/classes/{id}/engagement":          authz.Professor, "PUT /app/classes/{id}/engagement": authz.Professor,
		"GET /app/classes/{id}/engagement/points": authz.Professor, "GET /app/me/classes/{id}/engagement": authz.Student,
		"DELETE /app/classes/{id}/members/{memberId}/badges/{badge}": authz.Professor,
		"GET /app/me/classes/{id}/leaderboard":                       authz.Student, "PUT /app/me/classes/{id}/engagement/leaderboard": authz.Student,
		"GET /app/classes/{id}/risk-rules": authz.Professor, "PUT /app/classes/{id}/risk-rules": authz.Professor, "GET /app/classes/{id}/risk": authz.Professor,
		"PUT /app/classes/{id}/members/{memberId}/risk/{rule}/snooze": authz.Professor, "DELETE /app/classes/{id}/members/{memberId}/risk/{rule}/snooze": authz.Professor,
		"POST /app/classes/{id}/archive":   authz.Professor,
		"POST /app/classes/{id}/unarchive": authz.Professor,
		"POST /app/classes/{id}/reuse":     authz.Professor,
		"GET /app/classes/{id}/groups":     authz.Professor, "POST /app/classes/{id}/groups": authz.Professor,
		"PUT /app/classes/{id}/groups/{groupId}": authz.Professor, "DELETE /app/classes/{id}/groups/{groupId}": authz.Professor,
		"GET /app/classes/{id}/members": authz.Professor, "POST /app/classes/{id}/members/move": authz.Professor,
		"POST /app/classes/{id}/members/{memberId}/remove": authz.Professor, "GET /app/classes/{id}/members/{memberId}/deletion-preview": authz.Professor, "POST /app/classes/{id}/members/{memberId}/delete": authz.Professor, "GET /app/classes/{id}/members/{memberId}": authz.Professor, "PUT /app/classes/{id}/members/{memberId}/note": authz.Professor, "GET /app/me/classes/{id}/justifications": authz.Student, "POST /app/me/classes/{id}/justifications": authz.Student, "GET /app/classes/{id}/justifications": authz.Professor, "POST /app/classes/{id}/justifications/{jid}/approve": authz.Professor, "POST /app/classes/{id}/justifications/{jid}/reject": authz.Professor,
		"POST /public/contact":                                                               authz.Public,
		"POST /public/reports":                                                               authz.Public,
		"POST /public/client-logs":                                                           authz.Public,
		"PUT /app/courses/{id}/syllabus":                                                     authz.Professor,
		"GET /app/courses/{id}/classes":                                                      authz.Professor,
		"GET /app/courses/{id}/collaborators":                                                authz.Professor,
		"POST /app/courses/{id}/collaborators/lookup":                                        authz.Professor,
		"PUT /app/courses/{id}/collaborators/{professorId}":                                  authz.Professor,
		"DELETE /app/courses/{id}/collaborators/{professorId}":                               authz.Professor,
		"GET /app/courses/{id}/sections":                                                     authz.Professor,
		"POST /app/courses/{id}/sections":                                                    authz.Professor,
		"POST /app/courses/{id}/sections/copy":                                               authz.Professor,
		"POST /app/courses/{id}/sections/import":                                             authz.Professor,
		"PUT /app/courses/{id}/sections/order":                                               authz.Professor,
		"PUT /app/courses/{id}/sections/{sid}":                                               authz.Professor,
		"DELETE /app/courses/{id}/sections/{sid}":                                            authz.Professor,
		"GET /app/courses/{id}/sections/{sid}/items":                                         authz.Professor,
		"POST /app/courses/{id}/sections/{sid}/items":                                        authz.Professor,
		"PUT /app/courses/{id}/sections/{sid}/items/order":                                   authz.Professor,
		"GET /app/courses/{id}/items/{iid}":                                                  authz.Professor,
		"PUT /app/courses/{id}/items/{iid}":                                                  authz.Professor,
		"DELETE /app/courses/{id}/items/{iid}":                                               authz.Professor,
		"POST /app/courses/{id}/items/{iid}/move":                                            authz.Professor,
		"POST /app/courses/{id}/outline":                                                     authz.Professor,
		"POST /app/courses/{id}/outline/check":                                               authz.Professor,
		"POST /app/courses/{id}/files/inline":                                                authz.Professor,
		"POST /app/courses/{id}/files/fetch":                                                 authz.Professor,
		"GET /app/courses/{id}/questions":                                                    authz.Professor,
		"POST /app/courses/{id}/questions":                                                   authz.Professor,
		"POST /app/courses/{id}/questions/copy":                                              authz.Professor,
		"GET /app/courses/{id}/questions/{qid}":                                              authz.Professor,
		"PUT /app/courses/{id}/questions/{qid}":                                              authz.Professor,
		"DELETE /app/courses/{id}/questions/{qid}":                                           authz.Professor,
		"GET /app/courses/{id}/questions/{qid}/uses":                                         authz.Professor,
		"POST /app/courses/{id}/questions/{qid}/retire":                                      authz.Professor,
		"POST /app/courses/{id}/questions/{qid}/restore":                                     authz.Professor,
		"PUT /app/courses/{id}/questions/{qid}/rubric":                                       authz.Professor,
		"DELETE /app/courses/{id}/questions/{qid}/rubric":                                    authz.Professor,
		"DELETE /app/classes/{id}/quizzes/{qid}/items/{questionId}":                          authz.Professor,
		"POST /app/courses/{id}/files":                                                       authz.Professor,
		"POST /app/courses/{id}/files/{fid}/confirm":                                         authz.Professor,
		"GET /app/courses/{id}/sections/{sid}/releases":                                      authz.Professor,
		"GET /app/classes/{id}/materials":                                                    authz.Professor,
		"PUT /app/classes/{id}/materials/{sid}":                                              authz.Professor,
		"GET /app/classes/{id}/materials/overview":                                           authz.Professor,
		"GET /app/classes/{id}/materials/not-finished":                                       authz.Professor,
		"PUT /app/classes/{id}/materials/settings":                                           authz.Professor,
		"POST /app/classes/{id}/materials/release":                                           authz.Professor,
		"GET /app/classes/{id}/grading":                                                      authz.Professor,
		"GET /app/classes/{id}/gradebook":                                                    authz.Professor,
		"GET /app/classes/{id}/gradebook/export":                                             authz.Professor,
		"GET /app/ai/keys":                                                                   authz.Professor,
		"PUT /app/ai/keys/{provider}":                                                        authz.Professor,
		"DELETE /app/ai/keys/{provider}":                                                     authz.Professor,
		"POST /app/ai/keys/{provider}/test":                                                  authz.Professor,
		"GET /app/ai/requests/{id}":                                                          authz.Professor,
		"GET /app/ai/usage":                                                                  authz.Professor,
		"POST /app/courses/{id}/ai/generate":                                                 authz.Professor,
		"GET /app/courses/{id}/ai/generations":                                               authz.Professor,
		"GET /app/ai/prompt":                                                                 authz.Professor,
		"PUT /app/ai/prompt":                                                                 authz.Professor,
		"GET /app/classes/{id}/ai/prompt":                                                    authz.Professor,
		"PUT /app/classes/{id}/ai/prompt":                                                    authz.Professor,
		"GET /app/courses/{id}/sections/{sid}/ai/prompt":                                     authz.Professor,
		"PUT /app/courses/{id}/sections/{sid}/ai/prompt":                                     authz.Professor,
		"POST /app/courses/{id}/sections/{sid}/ai/generate":                                  authz.Professor,
		"GET /app/courses/{id}/sections/{sid}/ai/drafts":                                     authz.Professor,
		"POST /app/courses/{id}/items/{iid}/ai/generate":                                     authz.Professor,
		"POST /app/courses/{id}/ai/generations/{gid}/cancel":                                 authz.Professor,
		"POST /app/classes/{id}/assignments/{aid}/grades/{memberId}/ai/suggest":              authz.Professor,
		"GET /app/classes/{id}/assignments/{aid}/ai/suggestions":                             authz.Professor,
		"POST /app/classes/{id}/quizzes/{qid}/attempts/{aid}/grades/{questionId}/ai/suggest": authz.Professor,
		"GET /app/classes/{id}/quizzes/{qid}/questions/{questionId}/ai/suggestions":          authz.Professor,
		"GET /app/courses/{id}/ai/drafts":                                                    authz.Professor,
		"POST /app/courses/{id}/ai/drafts/{did}/accept":                                      authz.Professor,
		"POST /app/courses/{id}/ai/drafts/accept-ready":                                      authz.Professor,
		"POST /app/courses/{id}/ai/drafts/{did}/regenerate":                                  authz.Professor,
		"DELETE /app/courses/{id}/ai/drafts":                                                 authz.Professor,
		"DELETE /app/courses/{id}/ai/drafts/{did}":                                           authz.Professor,
		"GET /app/admin/orgs/{orgId}/ai/keys":                                                authz.Platform,
		"PUT /app/admin/orgs/{orgId}/ai/keys/{provider}":                                     authz.Platform,
		"DELETE /app/admin/orgs/{orgId}/ai/keys/{provider}":                                  authz.Platform,
		"POST /app/admin/orgs/{orgId}/ai/keys/{provider}/test":                               authz.Platform,
		"GET /app/admin/ai/requests/{id}":                                                    authz.Platform,
		"GET /app/admin/orgs/{orgId}/ai/classes":                                             authz.Platform,
		"PUT /app/admin/orgs/{orgId}/ai/classes/{classId}":                                   authz.Platform,
		"GET /app/admin/orgs/{orgId}/ai/usage":                                               authz.Platform,
		"PUT /app/admin/orgs/{orgId}/ai/budget":                                              authz.Platform,
		"GET /app/rubrics":                                                                   authz.Professor,
		"POST /app/rubrics":                                                                  authz.Professor,
		"GET /app/rubrics/{id}":                                                              authz.Professor,
		"PUT /app/rubrics/{id}":                                                              authz.Professor,
		"DELETE /app/rubrics/{id}":                                                           authz.Professor,
		"POST /app/rubrics/{id}/duplicate":                                                   authz.Professor,
		"GET /app/rubrics/templates":                                                         authz.Professor,
		"POST /app/rubrics/from-template":                                                    authz.Professor,
		"GET /app/rubrics/import/course/{courseId}":                                          authz.Professor,
		"POST /app/rubrics/import/course":                                                    authz.Professor,
		"POST /app/rubrics/import/csv":                                                       authz.Professor,
		"GET /app/classes/{id}/assignments":                                                  authz.Professor,
		"POST /app/classes/{id}/assignments":                                                 authz.Professor,
		"GET /app/classes/{id}/assignments/{aid}":                                            authz.Professor,
		"PUT /app/classes/{id}/assignments/{aid}":                                            authz.Professor,
		"POST /app/classes/{id}/assignments/{aid}/open":                                      authz.Professor,
		"POST /app/classes/{id}/assignments/{aid}/close":                                     authz.Professor,
		"DELETE /app/classes/{id}/assignments/{aid}":                                         authz.Professor,
		"GET /app/classes/{id}/assignments/{aid}/submissions":                                authz.Professor,
		"GET /app/classes/{id}/assignments/{aid}/submissions/{sid}":                          authz.Professor,
		"PUT /app/classes/{id}/assignments/{aid}/extensions/{memberId}":                      authz.Professor,
		"DELETE /app/classes/{id}/assignments/{aid}/extensions/{memberId}":                   authz.Professor,
		"PUT /app/classes/{id}/assignments/{aid}/rubric":                                     authz.Professor,
		"DELETE /app/classes/{id}/assignments/{aid}/rubric":                                  authz.Professor,
		"PUT /app/classes/{id}/assignments/{aid}/show-rubric":                                authz.Professor,
		"GET /app/classes/{id}/assignments/{aid}/grading":                                    authz.Professor,
		"PUT /app/classes/{id}/assignments/{aid}/grades/{memberId}":                          authz.Professor,
		"POST /app/classes/{id}/assignments/{aid}/reminders/{memberId}":                      authz.Professor, // UX9-T01s
		"GET /app/classes/{id}/assignments/{aid}/submissions/{sid}/annotations":              authz.Professor, // UX9-T04s
		"POST /app/classes/{id}/assignments/{aid}/submissions/{sid}/annotations":             authz.Professor, // UX9-T04s
		"PUT /app/classes/{id}/assignments/{aid}/submissions/{sid}/annotations/{nid}":        authz.Professor, // UX9-T04s
		"DELETE /app/classes/{id}/assignments/{aid}/submissions/{sid}/annotations/{nid}":     authz.Professor, // UX9-T04s
		"PUT /app/classes/{id}/late-penalty":                                                 authz.Professor, // UX9-T01s
		"GET /app/me/classes/{id}/assignments":                                               authz.Student,
		"PUT /app/me/classes/{id}/assignments/{aid}/submission":                              authz.Student,
		"GET /app/me/classes/{id}/assignments/{aid}/annotations":                             authz.Student, // UX9-T04s
		"GET /app/classes/{id}/labs":                                                         authz.Professor,
		"POST /app/classes/{id}/labs/import":                                                 authz.Professor,
		"GET /app/me/classes/{id}/labs":                                                      authz.Student,
		"PUT /app/me/classes/{id}/labs/{lid}/exercises/{eid}/submission":                     authz.Student,
		"GET /app/classes/{id}/labs/{lid}/submissions":                                       authz.Professor,
		"GET /app/classes/{id}/labs/{lid}/submissions/{sid}":                                 authz.Professor,
		"PUT /app/classes/{id}/labs/{lid}/submissions/{sid}/feedback":                        authz.Professor,
		"DELETE /app/classes/{id}/labs/{lid}/submissions/{sid}/feedback":                     authz.Professor,
		"GET /app/me/classes/{id}/labs/{lid}":                                                authz.Student,
		"POST /app/classes/{id}/labs":                                                        authz.Professor,
		"GET /app/classes/{id}/labs/{lid}":                                                   authz.Professor,
		"PUT /app/classes/{id}/labs/{lid}":                                                   authz.Professor,
		"DELETE /app/classes/{id}/labs/{lid}":                                                authz.Professor,
		"POST /app/classes/{id}/labs/{lid}/open":                                             authz.Professor,
		"POST /app/classes/{id}/labs/{lid}/close":                                            authz.Professor,
		"POST /app/classes/{id}/labs/{lid}/exercises":                                        authz.Professor,
		"PUT /app/classes/{id}/labs/{lid}/exercises/order":                                   authz.Professor,
		"PUT /app/classes/{id}/labs/{lid}/exercises/{eid}":                                   authz.Professor,
		"DELETE /app/classes/{id}/labs/{lid}/exercises/{eid}":                                authz.Professor,
		"POST /app/classes/{id}/labs/{lid}/files":                                            authz.Professor,
		"DELETE /app/classes/{id}/labs/{lid}/files/{fid}":                                    authz.Professor,
		"PUT /app/classes/{id}/labs/{lid}/exercises/{eid}/file":                              authz.Professor,
		"POST /app/classes/{id}/labs/{lid}/exercises/{eid}/release":                          authz.Professor,
		"PUT /app/classes/{id}/labs/{lid}/auto-release":                                      authz.Professor, // UX10-T02s
		"GET /app/classes/{id}/labs/{lid}/room":                                              authz.Professor, // UX10-T02s
		"GET /app/classes/{id}/labs/{lid}/projection":                                        authz.Professor, // UX10-T02s
		"POST /app/classes/{id}/labs/{lid}/message":                                          authz.Professor, // UX10-T02s
		"POST /app/classes/{id}/labs/{lid}/help/{hid}/take":                                  authz.Professor, // UX10-T02s
		"POST /app/classes/{id}/labs/{lid}/help/{hid}/close":                                 authz.Professor, // UX10-T02s
		"POST /app/me/classes/{id}/labs/{lid}/help":                                          authz.Student,   // UX10-T02s
		"DELETE /app/me/classes/{id}/labs/{lid}/help":                                        authz.Student,   // UX10-T02s
		"PUT /app/classes/{id}/labs/{lid}/extensions/{memberId}":                             authz.Professor,
		"DELETE /app/classes/{id}/labs/{lid}/extensions/{memberId}":                          authz.Professor,
		"PUT /app/classes/{id}/labs/{lid}/grade":                                             authz.Professor,
		"DELETE /app/classes/{id}/labs/{lid}/grade":                                          authz.Professor,
		"POST /app/classes/{id}/gradebook/unpublish":                                         authz.Professor,
		"POST /app/classes/{id}/gradebook/finalize":                                          authz.Professor,
		"POST /app/classes/{id}/gradebook/unfinalize":                                        authz.Professor,
		"POST /app/classes/{id}/gradebook/publish":                                           authz.Professor,
		"POST /app/classes/{id}/gradebook/columns":                                           authz.Professor,
		"PUT /app/classes/{id}/gradebook/columns/{aid}":                                      authz.Professor,
		"DELETE /app/classes/{id}/gradebook/columns/{aid}":                                   authz.Professor,
		"PUT /app/classes/{id}/gradebook/columns/{aid}/excluded":                             authz.Professor,
		"PUT /app/classes/{id}/gradebook/columns/{aid}/grades/{mid}":                         authz.Professor,
		"PUT /app/classes/{id}/gradebook/columns/{aid}/overrides/{mid}":                      authz.Professor,
		"DELETE /app/classes/{id}/gradebook/columns/{aid}/overrides/{mid}":                   authz.Professor,
		"PUT /app/classes/{id}/grading":                                                      authz.Professor,
		"POST /app/classes/{id}/grade-categories":                                            authz.Professor,
		"PUT /app/classes/{id}/grade-categories/order":                                       authz.Professor,
		"PUT /app/classes/{id}/grade-categories/{cid}":                                       authz.Professor,
		"DELETE /app/classes/{id}/grade-categories/{cid}":                                    authz.Professor,
		"GET /app/classes/{id}/quizzes":                                                      authz.Professor,
		"POST /app/classes/{id}/quizzes":                                                     authz.Professor,
		"POST /app/classes/{id}/quizzes/import":                                              authz.Professor,
		"GET /app/classes/{id}/quizzes/{qid}":                                                authz.Professor,
		"PUT /app/classes/{id}/quizzes/{qid}":                                                authz.Professor,
		"DELETE /app/classes/{id}/quizzes/{qid}":                                             authz.Professor,
		"PUT /app/classes/{id}/quizzes/{qid}/items":                                          authz.Professor,
		"POST /app/classes/{id}/quizzes/{qid}/publish":                                       authz.Professor,
		"POST /app/classes/{id}/quizzes/{qid}/unpublish":                                     authz.Professor,
		"POST /app/classes/{id}/quizzes/{qid}/close":                                         authz.Professor,
		"PUT /app/classes/{id}/quizzes/{qid}/extensions/{memberId}":                          authz.Professor,
		"PUT /app/classes/{id}/quizzes/{qid}/review":                                         authz.Professor,
		"GET /app/classes/{id}/quizzes/{qid}/results":                                        authz.Professor,
		"POST /app/me/classes/{id}/quizzes/{qid}/attempts":                                   authz.Student,
		"GET /app/me/classes/{id}/quizzes/{qid}/review":                                      authz.Student,
		"GET /app/attempts/{id}":                                                             authz.Student,
		"GET /app/me/classes/{id}/materials":                                                 authz.Student,
		"GET /app/me/classes/{id}/quizzes":                                                   authz.Student,
		"POST /app/attempts/{id}/submit":                                                     authz.Student,
		"GET /app/me/classes/{id}/quiz-results":                                              authz.Student,
		"GET /app/me/classes/{id}/grades":                                                    authz.Student,
		"GET /app/classes/{id}/members/{memberId}/grades":                                    authz.Professor,
		"GET /app/classes/{id}/quizzes/{qid}/progress":                                       authz.Professor,
		"GET /app/classes/{id}/quizzes/{qid}/attempts/{aid}":                                 authz.Professor,
		"PUT /app/classes/{id}/quizzes/{qid}/attempts/{aid}/grades/{questionId}":             authz.Professor,
		"GET /app/classes/{id}/quizzes/{qid}/questions/{questionId}/grading":                 authz.Professor,
		"GET /app/me/classes/{id}/items/{iid}":                                               authz.Student,
		"PUT /app/me/classes/{id}/items/{iid}/done":                                          authz.Student,
		"GET /app/classes/{id}/progress":                                                     authz.Professor,
		"GET /app/classes/{id}/members/{memberId}/progress":                                  authz.Professor,
		"GET /app/me/classes/{id}/syllabus":                                                  authz.Student,
		"POST /app/classes/{id}/roster-imports":                                              authz.Professor, "POST /app/classes/{id}/roster-imports/{importId}/preview": authz.Professor,
		"POST /app/classes/{id}/roster-imports/{importId}/commit": authz.Professor, "POST /app/classes/{id}/roster-imports/{importId}/discard": authz.Professor,
		// MCP-T07: an inline list (roster_import) and its dry run.
		"POST /app/classes/{id}/roster-imports/inline": authz.Professor, "POST /app/classes/{id}/roster-imports/check": authz.Professor,
		"GET /app/classes/{id}/roster":              authz.Professor,
		"GET /app/classes/{id}/attendance/sessions": authz.Professor, "POST /app/classes/{id}/attendance/sessions": authz.Professor,
		"PUT /app/classes/{id}/attendance/sessions/{sessionId}": authz.Professor, "DELETE /app/classes/{id}/attendance/sessions/{sessionId}": authz.Professor,
		"POST /app/classes/{id}/attendance/sessions/{sessionId}/open": authz.Professor, "POST /app/classes/{id}/attendance/sessions/{sessionId}/close": authz.Professor,
		"POST /app/classes/{id}/attendance/sessions/{sessionId}/verify": authz.Professor,
		"POST /app/classes/{id}/attendance/sessions/{sessionId}/cancel": authz.Professor,
		"GET /app/classes/{id}/attendance/sessions/{sessionId}/code":    authz.Professor, "POST /app/classes/{id}/attendance/sessions/{sessionId}/mark": authz.Professor, "PUT /app/classes/{id}/attendance/sessions/{sessionId}/records/{memberId}": authz.Professor, "GET /app/classes/{id}/attendance/sessions/{sessionId}/flags": authz.Professor, "GET /app/classes/{id}/attendance/past": authz.Professor, "GET /app/classes/{id}/attendance/grid": authz.Professor, "GET /app/classes/{id}/attendance/stats": authz.Professor, "GET /app/classes/{id}/attendance/export": authz.Professor, "POST /app/attendance/check-in": authz.Student, "POST /app/classes/{id}/participation": authz.Professor, "GET /app/classes/{id}/participation": authz.Professor, "GET /app/classes/{id}/participation/totals": authz.Professor, "DELETE /app/classes/{id}/participation/{markId}": authz.Professor,
		"POST /public/attendance/tickets": authz.Public,
		"POST /public/classes/lookup":     authz.Public, "POST /public/students/signup": authz.Public, "POST /public/email/verify": authz.Public,
		"POST /app/me/email/verify": authz.Self, "POST /app/me/email/resend": authz.Self,
		"POST /app/join": authz.Student, "GET /app/me/classes": authz.Student, "GET /app/me/classes/{id}": authz.Student, "GET /app/me/classes/{id}/attendance": authz.Student,
		"GET /app/classes/{id}/matches": authz.Professor, "POST /app/classes/{id}/matches/confirm": authz.Professor,
		"POST /app/classes/{id}/roster/accounts": authz.Professor, "POST /app/classes/{id}/prepared-merges": authz.Professor, // PA-T01s
		"GET /app/classes/{id}/identity-reviews": authz.Professor, "POST /app/classes/{id}/identity-reviews/{reviewId}/approve": authz.Professor,
		"POST /app/classes/{id}/identity-reviews/{reviewId}/reject": authz.Professor,
		"GET /app/me/profile": authz.Student, "PUT /app/me/profile": authz.Student, "PUT /app/me/photo": authz.Student, "DELETE /app/me/photo": authz.Student,
		"PUT /app/me/institutional-id": authz.Student, "POST /app/me/institutional-email": authz.Student,
		"POST /app/me/institutional-email/verify": authz.Student, "DELETE /app/me/institutional-email": authz.Student, "DELETE /app/me/institutional-email/pending": authz.Student,
		"POST /app/classes/{id}/members/approve": authz.Professor, "POST /app/classes/{id}/members/reject": authz.Professor,
		"POST /app/feedback": authz.Professor, "GET /app/admin/feedback": authz.Platform, "PUT /app/admin/feedback/{id}/handled": authz.Platform,
		"POST /app/auth/reauth": authz.Self, "POST /app/me/password": authz.Self, "PUT /app/me/preferences": authz.Self, "PUT /app/me/pinned-sections": authz.Professor, "PUT /app/me/app-installed": authz.Self, "PUT /app/me/name": authz.Professor, "POST /app/admin/impersonations": authz.Platform,
		"POST /app/auth/impersonation/stop": authz.Self,
		"GET /app/ws":                       authz.Self,
		"GET /app/notifications":            authz.Self, "GET /app/notifications/unread-count": authz.Self,
		"POST /app/notifications/{id}/read": authz.Self, "POST /app/notifications/read-all": authz.Self,
		"GET /app/notifications/prefs": authz.Self, "PUT /app/notifications/prefs": authz.Self,
		"GET /app/classes/{id}/announcements": authz.Professor, "POST /app/classes/{id}/announcements": authz.Professor,
		"PUT /app/classes/{id}/announcements/{aid}": authz.Professor, "DELETE /app/classes/{id}/announcements/{aid}": authz.Professor,
		"GET /app/me/classes/{id}/announcements": authz.Student,
		"GET /app/me/calendar":                   authz.Student, "GET /app/calendar": authz.Professor,
		"GET /app/me/calendar/feed": authz.Academic, "POST /app/me/calendar/feed": authz.Academic,
		"DELETE /app/me/calendar/feed": authz.Academic, "GET /cal/{file}": authz.Public,
		"GET /app/office-hours": authz.Professor, "POST /app/office-hours": authz.Professor, // UX12-T02s
		"PUT /app/office-hours/{id}": authz.Professor, "DELETE /app/office-hours/{id}": authz.Professor,
		// PR-T01s: student presentations.
		"GET /app/classes/{id}/presentations": authz.Professor, "POST /app/classes/{id}/presentations": authz.Professor,
		"GET /app/classes/{id}/presentations/{pid}": authz.Professor, "PUT /app/classes/{id}/presentations/{pid}": authz.Professor,
		"DELETE /app/classes/{id}/presentations/{pid}": authz.Professor, "PUT /app/classes/{id}/presentations/{pid}/assignees": authz.Professor,
		"PUT /app/classes/{id}/presentations/{pid}/categories": authz.Professor, "PUT /app/classes/{id}/presentations/{pid}/marks": authz.Professor,
		"POST /app/classes/{id}/presentations/{pid}/marks/publish": authz.Professor, "DELETE /app/classes/{id}/presentations/{pid}/marks/publish": authz.Professor,
		"PUT /app/classes/{id}/presentations/{pid}/gradebook": authz.Professor, "DELETE /app/classes/{id}/presentations/{pid}/gradebook": authz.Professor,
		"PUT /app/classes/{id}/presentations/{pid}/status": authz.Professor, "PUT /app/classes/{id}/presentations/{pid}/uploads": authz.Professor,
		"POST /app/classes/{id}/presentations/{pid}/resources": authz.Professor, "GET /app/classes/{id}/presentations/{pid}/resources/{rid}": authz.Professor,
		"DELETE /app/classes/{id}/presentations/{pid}/resources/{rid}": authz.Professor,
		"GET /app/me/classes/{id}/presentations":                       authz.Student, "GET /app/me/classes/{id}/presentations/{pid}": authz.Student,
		"PUT /app/me/classes/{id}/presentations/{pid}/status": authz.Student, "POST /app/me/classes/{id}/presentations/{pid}/resources": authz.Student,
		"GET /app/me/classes/{id}/presentations/{pid}/resources/{rid}": authz.Student, "DELETE /app/me/classes/{id}/presentations/{pid}/resources/{rid}": authz.Student,
		// WE-T01: written exams and their scanned copies.
		"GET /app/classes/{id}/written-exams": authz.Professor, "POST /app/classes/{id}/written-exams": authz.Professor,
		"GET /app/classes/{id}/written-exams/{aid}": authz.Professor, "POST /app/classes/{id}/written-exams/{aid}/copies": authz.Professor,
		"GET /app/classes/{id}/written-exams/{aid}/copies/{cid}": authz.Professor, "DELETE /app/classes/{id}/written-exams/{aid}/copies/{cid}": authz.Professor,
		"GET /app/me/classes/{id}/written-exams/{aid}/copies/{cid}": authz.Student,
		"POST /app/classes/{id}/written-exams/{aid}/copies/inline":  authz.Professor,
		// SV-T01s: surveys (the professor's, the students', the public link).
		"GET /app/surveys/templates":    authz.Professor,
		"GET /app/classes/{id}/surveys": authz.Professor, "POST /app/classes/{id}/surveys": authz.Professor,
		"GET /app/classes/{id}/surveys/{sid}": authz.Professor, "PUT /app/classes/{id}/surveys/{sid}": authz.Professor,
		"DELETE /app/classes/{id}/surveys/{sid}": authz.Professor, "PUT /app/classes/{id}/surveys/{sid}/form": authz.Professor,
		"PUT /app/classes/{id}/surveys/{sid}/access": authz.Professor, "POST /app/classes/{id}/surveys/{sid}/public-link/token": authz.Professor,
		"PUT /app/classes/{id}/surveys/{sid}/public-link": authz.Professor, "POST /app/classes/{id}/surveys/{sid}/open": authz.Professor,
		"POST /app/classes/{id}/surveys/{sid}/close": authz.Professor, "POST /app/classes/{id}/surveys/{sid}/duplicate": authz.Professor,
		"GET /app/me/classes/{id}/surveys": authz.Student, "GET /app/me/classes/{id}/surveys/{sid}": authz.Student,
		"PUT /app/me/classes/{id}/surveys/{sid}/draft": authz.Student, "POST /app/me/classes/{id}/surveys/{sid}/responses": authz.Student,
		"PUT /app/me/classes/{id}/surveys/{sid}/responses/{rid}": authz.Student,
		// SV-T02s: results.
		"GET /app/classes/{id}/surveys/{sid}/results": authz.Professor, "GET /app/classes/{id}/surveys/{sid}/responses": authz.Professor,
		"GET /app/classes/{id}/surveys/{sid}/responses/{rid}": authz.Professor, "GET /app/classes/{id}/surveys/{sid}/respondents": authz.Professor,
		// SV-T05s: the export and its recipes.
		"POST /app/classes/{id}/surveys/{sid}/export": authz.Professor, "POST /app/classes/{id}/surveys/{sid}/export/preview": authz.Professor,
		"GET /app/classes/{id}/surveys/{sid}/export/recipes": authz.Professor, "POST /app/classes/{id}/surveys/{sid}/export/recipes": authz.Professor,
		"PUT /app/classes/{id}/surveys/{sid}/export/recipes/{rid}": authz.Professor, "DELETE /app/classes/{id}/surveys/{sid}/export/recipes/{rid}": authz.Professor,
		"GET /app/surveys/export-recipes": authz.Professor,
		"GET /public/surveys/{token}":     authz.Public, "POST /public/surveys/{token}/responses": authz.Public,
		// SG-T02s: global surveys (no respondents route).
		"GET /app/global-surveys": authz.Professor, "POST /app/global-surveys": authz.Professor,
		"GET /app/global-surveys/{sid}": authz.Professor, "PUT /app/global-surveys/{sid}": authz.Professor,
		"DELETE /app/global-surveys/{sid}": authz.Professor, "PUT /app/global-surveys/{sid}/form": authz.Professor,
		"PUT /app/global-surveys/{sid}/access": authz.Professor, "POST /app/global-surveys/{sid}/public-link/token": authz.Professor,
		"PUT /app/global-surveys/{sid}/public-link": authz.Professor, "POST /app/global-surveys/{sid}/open": authz.Professor,
		"POST /app/global-surveys/{sid}/close": authz.Professor, "POST /app/global-surveys/{sid}/duplicate": authz.Professor,
		"GET /app/global-surveys/{sid}/results": authz.Professor, "GET /app/global-surveys/{sid}/responses": authz.Professor,
		"GET /app/global-surveys/{sid}/responses/{rid}": authz.Professor,
		"POST /app/global-surveys/{sid}/export":         authz.Professor, "POST /app/global-surveys/{sid}/export/preview": authz.Professor,
		"GET /app/global-surveys/{sid}/export/recipes": authz.Professor, "POST /app/global-surveys/{sid}/export/recipes": authz.Professor,
		"PUT /app/global-surveys/{sid}/export/recipes/{rid}": authz.Professor, "DELETE /app/global-surveys/{sid}/export/recipes/{rid}": authz.Professor,
		"GET /app/classes/{id}/timetable/slots": authz.Professor, "POST /app/classes/{id}/timetable/slots": authz.Professor,
		"PUT /app/classes/{id}/timetable/slots/{slotId}": authz.Professor, "DELETE /app/classes/{id}/timetable/slots/{slotId}": authz.Professor,
		"PUT /app/classes/{id}/chat-settings": authz.Professor, "GET /app/classes/{id}/chat": authz.Academic,
		"GET /app/chat/channels/{id}/messages": authz.Academic, "POST /app/chat/channels/{id}/messages": authz.Academic,
		"DELETE /app/chat/messages/{id}":  authz.Academic,
		"POST /app/classes/{id}/chat/dms": authz.Academic, "GET /app/classes/{id}/chat/dms": authz.Professor,
		"PUT /app/classes/{id}/members/{memberId}/chat-mute": authz.Professor, "POST /app/chat/messages/{id}/report": authz.Student,
		"GET /app/classes/{id}/chat/reports": authz.Professor, "PUT /app/classes/{id}/chat/reports/{reportId}/handled": authz.Professor,
		"GET /app/classes/{id}/chat/reports/{reportId}": authz.Professor, "POST /app/classes/{id}/chat/reports/{reportId}/decision": authz.Professor, "GET /app/classes/{id}/chat/decisions": authz.Professor,
		"PUT /app/chat/channels/{id}/read": authz.Academic, "GET /app/chat/unread": authz.Academic,
		"GET /app/classes/{id}/chat/presence": authz.Academic,
		// UX3-T03s: search, jump to a message, shared files.
		"GET /app/classes/{id}/chat/search": authz.Academic, "GET /app/chat/channels/{id}/around/{messageId}": authz.Academic, "GET /app/chat/channels/{id}/files": authz.Academic,
		"PUT /app/chat/messages/{id}/reaction": authz.Academic, "GET /app/chat/channels/{id}/pins": authz.Academic,
		"PUT /app/chat/messages/{id}/pin": authz.Professor, "DELETE /app/chat/messages/{id}/pin": authz.Professor,
		"PUT /app/chat/messages/{id}/answer": authz.Professor, "DELETE /app/chat/messages/{id}/answer": authz.Professor,
		"GET /app/projects": authz.Professor, "POST /app/projects": authz.Professor,
		"GET /app/projects/students": authz.Professor,
		"GET /app/projects/{id}":     authz.Professor, "PATCH /app/projects/{id}": authz.Professor, "DELETE /app/projects/{id}": authz.Professor,
		"POST /app/projects/{id}/students": authz.Professor, "DELETE /app/projects/{id}/students/{studentId}": authz.Professor,
		"GET /app/projects/{id}/milestones": authz.Professor, "POST /app/projects/{id}/milestones": authz.Professor,
		"PATCH /app/projects/{id}/milestones/{mid}": authz.Professor, "PUT /app/projects/{id}/milestones/reorder": authz.Professor,
		"DELETE /app/projects/{id}/milestones/{mid}": authz.Professor,
		"GET /app/projects/{id}/meetings":            authz.Professor, "POST /app/projects/{id}/meetings": authz.Professor,
		"PATCH /app/projects/{id}/meetings/{mid}": authz.Professor, "DELETE /app/projects/{id}/meetings/{mid}": authz.Professor,
		"GET /app/projects/{id}/reports": authz.Professor, "POST /app/projects/{id}/reports/{rid}/feedback": authz.Professor,
		"GET /app/projects/{id}/reports/files/{fileId}/download": authz.Professor,
		"GET /app/projects/{id}/chat":                            authz.Professor, "POST /app/projects/{id}/chat/messages": authz.Professor,
		"GET /app/me/projects": authz.Student, "GET /app/me/projects/{id}": authz.Student,
		"GET /app/me/projects/{id}/milestones": authz.Student, "PATCH /app/me/projects/{id}/milestones/{mid}": authz.Student,
		"GET /app/me/projects/{id}/meetings": authz.Student,
		"GET /app/me/projects/{id}/reports":  authz.Student, "POST /app/me/projects/{id}/reports": authz.Student,
		"GET /app/me/projects/{id}/reports/files/{fileId}/download": authz.Student,
		"GET /app/me/projects/{id}/chat":                            authz.Student, "POST /app/me/projects/{id}/chat/messages": authz.Student,
		"GET /app/phd": authz.Professor, "POST /app/phd": authz.Professor,
		"GET /app/phd/students": authz.Professor, "GET /app/phd/professors": authz.Professor,
		"GET /app/phd/{id}": authz.Professor, "PATCH /app/phd/{id}": authz.Professor, "DELETE /app/phd/{id}": authz.Professor,
		"POST /app/phd/{id}/cosupervisors": authz.Professor, "DELETE /app/phd/{id}/cosupervisors/{professorId}": authz.Professor,
		"GET /app/phd/{id}/comments": authz.Professor, "POST /app/phd/{id}/comments": authz.Professor,
		"GET /app/phd/{id}/stages": authz.Professor, "POST /app/phd/{id}/stages": authz.Professor,
		"PATCH /app/phd/{id}/stages/{stageId}": authz.Professor, "PUT /app/phd/{id}/stages/reorder": authz.Professor,
		"DELETE /app/phd/{id}/stages/{stageId}": authz.Professor,
		"GET /app/me/phd":                       authz.Student, "GET /app/me/phd/{id}": authz.Student,
		"GET /app/me/phd/{id}/comments": authz.Student, "POST /app/me/phd/{id}/comments": authz.Student,
		"GET /app/me/phd/{id}/stages": authz.Student,
		"GET /app/phd/{id}/reports":   authz.Professor, "PUT /app/phd/{id}/reports/{reportId}/review": authz.Professor,
		"GET /app/phd/{id}/reports/files/{fileId}/download": authz.Professor,
		"GET /app/me/phd/{id}/reports":                      authz.Student, "POST /app/me/phd/{id}/reports": authz.Student,
		"PATCH /app/me/phd/{id}/reports/{reportId}":            authz.Student,
		"GET /app/me/phd/{id}/reports/files/{fileId}/download": authz.Student,
		"GET /app/phd/{id}/deliverables":                       authz.Professor, "POST /app/phd/{id}/deliverables": authz.Professor,
		"PATCH /app/phd/{id}/deliverables/{deliverableId}":  authz.Professor,
		"DELETE /app/phd/{id}/deliverables/{deliverableId}": authz.Professor,
		"GET /app/me/phd/{id}/deliverables":                 authz.Student, "POST /app/me/phd/{id}/deliverables": authz.Student,
		"PATCH /app/me/phd/{id}/deliverables/{deliverableId}":  authz.Student,
		"DELETE /app/me/phd/{id}/deliverables/{deliverableId}": authz.Student,
		"GET /app/phd/{id}/timeline":                           authz.Professor, "GET /app/me/phd/{id}/timeline": authz.Student,
		// MCP connector's authorization server (MCP-T01).
		"GET /.well-known/oauth-protected-resource": authz.Public, "GET /.well-known/oauth-protected-resource/mcp": authz.Public,
		"GET /.well-known/oauth-authorization-server": authz.Public, "GET /oauth/authorize": authz.Public,
		"POST /oauth/token": authz.Public, "POST /oauth/register": authz.Public, "POST /oauth/revoke": authz.Public,
		// The CORS preflights of the cross-origin OAuth endpoints (authz.CrossOrigin).
		"OPTIONS /.well-known/oauth-protected-resource": authz.Public, "OPTIONS /.well-known/oauth-protected-resource/mcp": authz.Public,
		"OPTIONS /.well-known/oauth-authorization-server": authz.Public, "OPTIONS /oauth/token": authz.Public,
		"OPTIONS /oauth/register": authz.Public, "OPTIONS /oauth/revoke": authz.Public,
		"GET /app/oauth/requests/{id}": authz.Self, "POST /app/oauth/requests/{id}/approve": authz.Self,
		"POST /app/oauth/requests/{id}/deny": authz.Self,
		"POST /mcp":                          authz.Public, "GET /mcp": authz.Public, "DELETE /mcp": authz.Public, "OPTIONS /mcp": authz.Public, // MCP-T02
		"GET /mcp/files/{token}": authz.Public, "OPTIONS /mcp/files/{token}": authz.Public,
		"GET /app/mcp/grants": authz.Professor, "DELETE /app/mcp/grants/{id}": authz.Professor,
		"GET /app/admin/mcp/providers": authz.Platform, "POST /app/admin/mcp/providers": authz.Platform,
		"PUT /app/admin/mcp/providers/{id}": authz.Platform, "DELETE /app/admin/mcp/providers/{id}": authz.Platform,
		"GET /app/admin/mcp/settings": authz.Platform, "PUT /app/admin/mcp/settings": authz.Platform,
		"GET /app/admin/professors/{id}/mcp-limits": authz.Platform, "PUT /app/admin/professors/{id}/mcp-limits": authz.Platform,
		"DELETE /app/admin/professors/{id}/mcp-limits": authz.Platform,
		"GET /app/admin/mcp/usage":                     authz.Platform, "GET /app/admin/professors/{id}/mcp-usage": authz.Platform, // MCP-T03
		"POST /app/admin/professors/{id}/mcp-grants/{grantId}/revoke": authz.Platform,
		"GET /app/admin/mcp/alerts":                                   authz.Platform, "POST /app/admin/mcp/alerts/read": authz.Platform,
		"GET /app/admin/mcp/alerts/count": authz.Platform,
	}
	got := map[string]authz.Access{}
	for _, r := range reg.Routes() {
		got[r.Pattern()] = r.Access
	}
	for p, a := range want {
		if g, ok := got[p]; !ok || g != a {
			t.Errorf("%s: access %v (registered %v), want %v", p, g, ok, a)
		}
	}
	if len(got) != len(want) {
		t.Errorf("registered routes %v; update this list with the new route's access class", got)
	}
	// The Origin check covers public mutating routes too (CheckRegistry skips them).
	for _, p := range []string{"/app/auth/login", "/app/auth/logout"} {
		rec := authztest.Request(mux, "POST", p, "", nil, "Origin", "https://evil.example")
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "bad_origin") {
			t.Errorf("POST %s with a foreign Origin: %d %s", p, rec.Code, rec.Body)
		}
	}
	// Logout works under impersonation, and ends that session only.
	if rec := authztest.Request(mux, "POST", "/app/auth/logout", "", world.ImpersonatingA); rec.Code != http.StatusNoContent {
		t.Errorf("logout while impersonating: %d", rec.Code)
	}
	if rec := authztest.Request(mux, "GET", "/app/me", "", world.ImpersonatingA); rec.Code != http.StatusUnauthorized {
		t.Errorf("impersonation session after logout: %d", rec.Code)
	}
}

// testRing is a throwaway AI keyring so the AI routes are registered live.
func testRing(t *testing.T) *keyring.Keyring {
	t.Helper()
	r, err := keyring.Parse("1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The Google routes exist only when a client is configured, and are public;
// the start keeps the Origin check.
func TestGoogleRoutesOnlyWhenConfigured(t *testing.T) {
	_, api := testdb.NewAPI(t)
	for _, on := range []bool{false, true} {
		cfg := config.Default()
		if on {
			cfg.GoogleClientID, cfg.GoogleClientSecret = "id", "secret"
		}
		svc := auth.New(cfg, api)
		mux := http.NewServeMux()
		reg := authz.NewRegistry(mux, svc)
		Routes(reg, cfg, api, Services{Auth: svc})
		got := map[string]authz.Access{}
		for _, r := range reg.Routes() {
			got[r.Pattern()] = r.Access
		}
		for _, p := range []string{"POST /app/auth/google/start", "GET /app/auth/google/callback"} {
			if a, ok := got[p]; ok != on || (ok && a != authz.Public) {
				t.Errorf("configured %v: %s registered %v as %v", on, p, ok, a)
			}
		}
		for _, p := range []string{"POST /app/me/google/link", "POST /app/me/google/reauth", "DELETE /app/me/google"} {
			if a, ok := got[p]; ok != on || (ok && a != authz.Self) {
				t.Errorf("configured %v: %s registered %v as %v", on, p, ok, a)
			}
		}
		if on {
			rec := authztest.Request(mux, "POST", "/app/auth/google/start", "{}", nil, "Origin", "https://evil.example")
			if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "bad_origin") {
				t.Errorf("start with a foreign Origin: %d %s", rec.Code, rec.Body)
			}
		}
	}
}
