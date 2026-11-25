package server

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/academic"
	"github.com/jadliaissam/kourassa/backend/internal/adminhome"
	"github.com/jadliaissam/kourassa/backend/internal/attendance"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/chat"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/feedback"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/invites"
	"github.com/jadliaissam/kourassa/backend/internal/orgs"
	"github.com/jadliaissam/kourassa/backend/internal/participation"
	"github.com/jadliaissam/kourassa/backend/internal/professors"
	"github.com/jadliaissam/kourassa/backend/internal/projects"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
	"github.com/jadliaissam/kourassa/backend/internal/roster"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

const adminPassword = "admin-password-for-tests"

type impFixture struct {
	h     http.Handler
	reg   *authz.Registry
	hub   *realtime.Hub
	svc   *auth.Service
	owner *pgxpool.Pool
	world *authztest.World
}

// newImpFixture serves every production route; the world's admin has a
// password (for the re-authentication).
func newImpFixture(t *testing.T) impFixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	cfg := config.Default()
	svc := auth.New(cfg, api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	hub := realtime.New(api, svc, nil, realtime.Options{})
	fs := files.New(api, nil, files.Limits{})
	Routes(reg, cfg, api, Services{Auth: svc, Orgs: orgs.New(api, fs), Files: fs, Academic: academic.New(api), Invites: invites.New(api, invites.Config{BaseURL: cfg.PublicBaseURL, Auth: svc}), Professors: professors.New(api), Realtime: hub, AdminHome: adminhome.New(api, cfg.Revision, hub.Connections), Courses: courses.New(api), Classes: classes.New(api), Roster: roster.New(api, fs), Attendance: attendance.New(api, attendance.Config{}), Participation: participation.New(api), Feedback: feedback.New(api, fs, feedback.Config{}), Chat: chat.New(api, chat.Config{}), Projects: projects.New(api)})
	world := authztest.NewWorld(t, svc, owner)
	hash, err := svc.HashPassword(context.Background(), adminPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(context.Background(), `UPDATE accounts SET password_hash = $1 WHERE id = $2`, hash, world.Admin.ID); err != nil {
		t.Fatal(err)
	}
	return impFixture{h: mux, reg: reg, hub: hub, svc: svc, owner: owner, world: world}
}

// req sends a request with any number of cookies.
func (f impFixture) req(method, path, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = "192.0.2.1:1234"
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		if c != nil {
			r.AddCookie(c)
		}
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, r)
	return rec
}

// setCookie is the last Set-Cookie for name (a browser keeps the last one).
func setCookie(rec *httptest.ResponseRecorder, name string) (last *http.Cookie) {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			last = c
		}
	}
	return last
}

func errCode(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

func (f impFixture) startBody(account, org uuid.UUID, reason string) string {
	b, _ := json.Marshal(map[string]any{"account_id": account, "org_id": org, "reason": reason})
	return string(b)
}

func (f impFixture) reauth(t *testing.T) {
	t.Helper()
	if rec := f.req("POST", "/app/auth/reauth", `{"password":"`+adminPassword+`"}`, f.world.AdminC); rec.Code != http.StatusNoContent {
		t.Fatalf("reauth: %d %s", rec.Code, rec.Body)
	}
}

// start re-authenticates and impersonates A's professor in A's org; it
// returns the impersonation cookie and the parked admin cookie.
func (f impFixture) start(t *testing.T) (imp, parked *http.Cookie) {
	t.Helper()
	f.reauth(t)
	rec := f.req("POST", "/app/admin/impersonations", f.startBody(f.world.A.Professor.ID, f.world.A.Org.ID, "Ticket 42: missing grades"), f.world.AdminC)
	if rec.Code != http.StatusOK {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	imp, parked = setCookie(rec, auth.CookieName), setCookie(rec, auth.AdminCookieName)
	if imp == nil || parked == nil || parked.Value != f.world.AdminC.Value || parked.Path != "/app/auth/" || !parked.HttpOnly {
		t.Fatalf("start cookies: %+v %+v", imp, parked)
	}
	return &http.Cookie{Name: imp.Name, Value: imp.Value}, &http.Cookie{Name: parked.Name, Value: parked.Value}
}

func (f impFixture) auditCount(t *testing.T, action string, org uuid.UUID, meta string) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = $1 AND org_id = $2
		AND actor_id = $3 AND target_id = $4 AND meta @> $5::jsonb`, action, org, f.world.Admin.ID, f.world.A.Professor.ID, meta).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestImpersonationStartNeedsFreshReauth(t *testing.T) {
	f := newImpFixture(t)
	w := f.world
	body := f.startBody(w.A.Professor.ID, w.A.Org.ID, "support")
	if rec := f.req("POST", "/app/admin/impersonations", body, w.AdminC); rec.Code != http.StatusForbidden || errCode(rec) != "reauth_required" {
		t.Fatalf("start without reauth: %d %s", rec.Code, rec.Body)
	}
	if rec := f.req("POST", "/app/auth/reauth", `{"password":"nope"}`, w.AdminC); rec.Code != http.StatusForbidden || errCode(rec) != "wrong_password" {
		t.Fatalf("wrong password: %d %s", rec.Code, rec.Body)
	}
	var failed int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = 'auth.reauth_failed' AND actor_id = $1`, w.Admin.ID).Scan(&failed); err != nil || failed != 1 {
		t.Fatalf("reauth_failed audit rows: %d %v", failed, err)
	}
	if rec := f.req("POST", "/app/admin/impersonations", body, w.AdminC); rec.Code != http.StatusForbidden || errCode(rec) != "reauth_required" {
		t.Fatalf("start after a wrong password: %d %s", rec.Code, rec.Body)
	}

	f.reauth(t)
	// Refusals roll back and do not spend the re-authentication.
	for _, tc := range []struct {
		name, body string
		status     int
		code       string
	}{
		{"no reason", f.startBody(w.A.Professor.ID, w.A.Org.ID, "  "), 400, "invalid_reason"},
		{"long reason", f.startBody(w.A.Professor.ID, w.A.Org.ID, strings.Repeat("x", 501)), 400, "invalid_reason"},
		{"control character", f.startBody(w.A.Professor.ID, w.A.Org.ID, "a\nb"), 400, "invalid_reason"},
		{"another org", f.startBody(w.A.Professor.ID, w.B.Org.ID, "support"), 404, "not_found"},
		{"unknown account", f.startBody(uuid.New(), w.A.Org.ID, "support"), 404, "not_found"},
		{"a student", f.startBody(w.StudentA.ID, w.A.Org.ID, "support"), 404, "not_found"},
		{"the admin", f.startBody(w.Admin.ID, w.A.Org.ID, "support"), 404, "not_found"},
	} {
		if rec := f.req("POST", "/app/admin/impersonations", tc.body, w.AdminC); rec.Code != tc.status || errCode(rec) != tc.code {
			t.Errorf("%s: %d %s, want %d %s", tc.name, rec.Code, rec.Body, tc.status, tc.code)
		}
	}
	// A re-authentication older than 5 minutes is stale.
	if _, err := f.owner.Exec(context.Background(), `UPDATE sessions SET reauthenticated_at = now() - interval '6 minutes' WHERE impersonator_id IS NULL AND account_id = $1`, w.Admin.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.req("POST", "/app/admin/impersonations", body, w.AdminC); rec.Code != http.StatusForbidden || errCode(rec) != "reauth_required" {
		t.Fatalf("start with a stale reauth: %d %s", rec.Code, rec.Body)
	}
	// One re-authentication starts one impersonation.
	f.start(t)
	if rec := f.req("POST", "/app/admin/impersonations", body, w.AdminC); rec.Code != http.StatusForbidden || errCode(rec) != "reauth_required" {
		t.Fatalf("second start on one reauth: %d %s", rec.Code, rec.Body)
	}
	// A disabled professor cannot be impersonated.
	if _, err := f.owner.Exec(context.Background(), `UPDATE accounts SET status = 'disabled' WHERE id = $1`, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	f.reauth(t)
	if rec := f.req("POST", "/app/admin/impersonations", body, w.AdminC); rec.Code != http.StatusConflict || errCode(rec) != "account_disabled" {
		t.Fatalf("disabled professor: %d %s", rec.Code, rec.Body)
	}
}

// The task's acceptance suite: academic reads only inside impersonation, every
// mutating REST route and every WS write type refused, start and stop audited.
func TestImpersonationSuite(t *testing.T) {
	f := newImpFixture(t)
	w := f.world

	// Outside impersonation the admin reaches no academic route.
	var academicReads int
	for _, rt := range f.reg.Routes() {
		if rt.Mutates || (rt.Access != authz.Academic && rt.Access != authz.Professor && rt.Access != authz.Student) {
			continue
		}
		academicReads++
		path := strings.NewReplacer("{id}", uuid.NewString()).Replace(rt.Path)
		if rec := f.req(rt.Method, path, "", w.AdminC); rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
			t.Errorf("admin on %s outside impersonation: %d", rt.Pattern(), rec.Code)
		}
	}
	if academicReads == 0 {
		t.Fatal("no academic read route enumerated")
	}

	imp, parked := f.start(t)
	if n := f.auditCount(t, "impersonation.started", w.A.Org.ID, `{}`); n != 1 {
		t.Errorf("impersonation.started rows: %d", n)
	}
	var reason string
	if err := f.owner.QueryRow(context.Background(), `SELECT reason FROM impersonations WHERE admin_id = $1 AND account_id = $2 AND org_id = $3`,
		w.Admin.ID, w.A.Professor.ID, w.A.Org.ID).Scan(&reason); err != nil || reason != "Ticket 42: missing grades" {
		t.Errorf("impersonations row: %q %v", reason, err)
	}

	// The session acts as the professor, flagged for the banner.
	rec := f.req("GET", "/app/me", "", imp)
	var me struct {
		Account struct {
			ID             uuid.UUID  `json:"id"`
			Kind           string     `json:"kind"`
			ActiveOrgID    *uuid.UUID `json:"active_org_id"`
			ImpersonatorID *uuid.UUID `json:"impersonator_id"`
		} `json:"account"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil || rec.Code != 200 || me.Account.ID != w.A.Professor.ID ||
		me.Account.ImpersonatorID == nil || *me.Account.ImpersonatorID != w.Admin.ID || *me.Account.ActiveOrgID != w.A.Org.ID {
		t.Fatalf("me while impersonating: %d %s", rec.Code, rec.Body)
	}
	// Academic reads work inside it.
	if rec := f.req("GET", "/app/years", "", imp); rec.Code != http.StatusOK {
		t.Errorf("academic read while impersonating: %d %s", rec.Code, rec.Body)
	}
	// The admin console does not.
	if rec := f.req("GET", "/app/admin/orgs", "", imp); rec.Code != http.StatusForbidden {
		t.Errorf("admin console while impersonating: %d", rec.Code)
	}

	// Every mutating route but the allow-list is refused, before its handler.
	allowed := map[string]bool{}
	var refused int
	for _, rt := range f.reg.Mutating() {
		if rt.Access == authz.Public {
			continue // login, logout, public tokens: no session involved
		}
		if rt.ImpersonationWrite {
			allowed[rt.Pattern()] = true
			continue
		}
		refused++
		path := strings.NewReplacer("{id}", uuid.NewString(), "{orgId}", w.A.Org.ID.String(), "{accountId}", w.A.Professor.ID.String(),
			"{yearId}", uuid.NewString(), "{semesterId}", uuid.NewString(), "{inviteId}", uuid.NewString(), "{studentId}", uuid.NewString(), "{mid}", uuid.NewString()).Replace(rt.Path)
		rec := f.req(rt.Method, path, `{}`, imp, parked)
		want := authz.CodeReadOnlyImpersonation
		if !rt.Access.Permits("professor") {
			want = authz.CodeForbidden
		}
		if rec.Code != http.StatusForbidden || errCode(rec) != want {
			t.Errorf("%s while impersonating: %d %s, want 403 %s", rt.Pattern(), rec.Code, rec.Body, want)
		}
	}
	if refused < 10 {
		t.Fatalf("only %d mutating routes checked", refused)
	}
	if len(allowed) != 1 || !allowed["POST /app/auth/impersonation/stop"] {
		t.Errorf("impersonation write allow-list %v, want only the stop route", allowed)
	}
	// Every WS write type is refused (the dispatcher runs the same Guard; the
	// hub tests prove it on a live socket).
	// Production allow-lists no WS write; while it registers no write type
	// (only the projector's read, M1-T12), test types stand in so the loop
	// always asserts.
	imper := auth.Actor{Kind: "professor", ImpersonatorID: w.Admin.ID}
	for typ, hd := range f.hub.Handlers() {
		if hd.Write && hd.ImpersonationWrite {
			t.Errorf("WS type %s is allow-listed during impersonation", typ)
		}
	}
	if !slices.ContainsFunc(slices.Collect(maps.Values(f.hub.Handlers())), func(hd realtime.Handler) bool { return hd.Write }) {
		noop := func(context.Context, auth.Actor, json.RawMessage) (any, error) { return nil, nil }
		f.hub.Register("t.write", realtime.Handler{Access: authz.Academic, Write: true, Run: noop})
		f.hub.Register("t.self", realtime.Handler{Access: authz.Self, Write: true, Run: noop})
		f.hub.Register("t.read", realtime.Handler{Access: authz.Academic, Run: noop})
	}
	var wsWrites int
	for typ, hd := range f.hub.Handlers() {
		err := authz.Guard(imper, hd.Access, hd.Write, hd.ImpersonationWrite)
		switch {
		case hd.Write:
			wsWrites++
			if err == nil {
				t.Errorf("WS type %s: a write allowed during impersonation", typ)
			}
		case err != nil:
			t.Errorf("WS read type %s refused during impersonation: %v", typ, err)
		}
	}
	if wsWrites == 0 {
		t.Fatal("no WS write type checked")
	}

	// Stop: the impersonation ends and the admin's own session comes back.
	rec = f.req("POST", "/app/auth/impersonation/stop", "", imp, parked)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), w.Admin.ID.String()) {
		t.Fatalf("stop: %d %s", rec.Code, rec.Body)
	}
	if c := setCookie(rec, auth.CookieName); c == nil || c.Value != w.AdminC.Value {
		t.Errorf("stop did not restore the admin cookie: %+v", c)
	}
	if c := setCookie(rec, auth.AdminCookieName); c == nil || c.MaxAge >= 0 {
		t.Errorf("stop did not clear the parked cookie: %+v", c)
	}
	if rec := f.req("GET", "/app/me", "", imp); rec.Code != http.StatusUnauthorized {
		t.Errorf("impersonation session after stop: %d", rec.Code)
	}
	if rec := f.req("GET", "/app/admin/orgs", "", w.AdminC); rec.Code != http.StatusOK {
		t.Errorf("admin session after stop: %d", rec.Code)
	}
	if n := f.auditCount(t, "impersonation.stopped", w.A.Org.ID, `{"via":"stop"}`); n != 1 {
		t.Errorf("impersonation.stopped rows: %d", n)
	}
	// Stop outside an impersonation.
	if rec := f.req("POST", "/app/auth/impersonation/stop", "", w.AdminC); rec.Code != http.StatusConflict || errCode(rec) != "not_impersonating" {
		t.Errorf("stop as the admin: %d %s", rec.Code, rec.Body)
	}
	// A parked cookie of someone else's session is not restored.
	imp, _ = f.start(t)
	rec = f.req("POST", "/app/auth/impersonation/stop", "", imp, &http.Cookie{Name: auth.AdminCookieName, Value: w.ProfB.Value})
	if rec.Code != http.StatusNoContent {
		t.Errorf("stop with a foreign parked cookie: %d %s", rec.Code, rec.Body)
	}
}

// Signing out during an impersonation ends it (audited as a stop) and the
// parked admin session too.
func TestImpersonationLogout(t *testing.T) {
	f := newImpFixture(t)
	imp, parked := f.start(t)
	if rec := f.req("POST", "/app/auth/logout", "", imp, parked); rec.Code != http.StatusNoContent {
		t.Fatalf("logout: %d %s", rec.Code, rec.Body)
	}
	for _, c := range []*http.Cookie{imp, f.world.AdminC} {
		if rec := f.req("GET", "/app/me", "", c); rec.Code != http.StatusUnauthorized {
			t.Errorf("a session survived the logout: %d", rec.Code)
		}
	}
	if n := f.auditCount(t, "impersonation.stopped", f.world.A.Org.ID, `{"via":"logout"}`); n != 1 {
		t.Errorf("impersonation.stopped via logout rows: %d", n)
	}
}

// An impersonation session cannot re-authenticate (a write) and ends with the
// admin's session: password reset of the admin or "sign out other devices".
func TestImpersonationSessionBounds(t *testing.T) {
	f := newImpFixture(t)
	imp, _ := f.start(t)
	if rec := f.req("POST", "/app/auth/reauth", `{"password":"x"}`, imp); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("reauth while impersonating: %d %s", rec.Code, rec.Body)
	}
	var impExp, adminExp string
	if err := f.owner.QueryRow(context.Background(), `SELECT i.expires_at::text, a.expires_at::text FROM sessions i, sessions a
		WHERE i.impersonator_id = $1 AND i.impersonation_reason <> 'test' AND a.token_hash = sha256($2::bytea)`, f.world.Admin.ID, f.world.AdminC.Value).Scan(&impExp, &adminExp); err != nil {
		t.Fatal(err)
	}
	if impExp != adminExp {
		t.Errorf("impersonation expires %s, admin session %s", impExp, adminExp)
	}
	if rec := f.req("POST", "/app/me/sessions/revoke-others", "", f.world.AdminC); rec.Code != http.StatusOK && rec.Code != http.StatusNoContent {
		t.Fatalf("revoke others: %d %s", rec.Code, rec.Body)
	}
	if rec := f.req("GET", "/app/me", "", imp); rec.Code != http.StatusUnauthorized {
		t.Errorf("impersonation survived sign-out of other devices: %d", rec.Code)
	}
}

// The session cookie (M8-T09, M9-T01c): the pre-rename name no longer
// signs an admin in; under __Host-kourassa_session an impersonation starts
// (the new name carries it, the old one is not touched) and stopping it
// restores the admin's own session under that name.
func TestImpersonationUnderTheHostCookie(t *testing.T) {
	f := newImpFixture(t)
	w := f.world
	old := &http.Cookie{Name: auth.PlainCookieName, Value: w.AdminC.Value}
	if rec := f.req("POST", "/app/auth/reauth", `{"password":"`+adminPassword+`"}`, old); rec.Code != http.StatusUnauthorized {
		t.Fatalf("reauth with the old cookie name: %d %s", rec.Code, rec.Body)
	}
	if rec := f.req("POST", "/app/auth/reauth", `{"password":"`+adminPassword+`"}`, w.AdminC); rec.Code != http.StatusNoContent {
		t.Fatalf("reauth: %d %s", rec.Code, rec.Body)
	}
	rec := f.req("POST", "/app/admin/impersonations", f.startBody(w.A.Professor.ID, w.A.Org.ID, "Ticket 43: cookie rename"), w.AdminC)
	if rec.Code != http.StatusOK {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	imp, parked := setCookie(rec, auth.CookieName), setCookie(rec, auth.AdminCookieName)
	if imp == nil || imp.Value == "" || imp.Value == w.AdminC.Value || parked == nil || parked.Value != w.AdminC.Value || setCookie(rec, auth.PlainCookieName) != nil {
		t.Fatalf("start cookies: imp %+v parked %+v %v", imp, parked, rec.Result().Header["Set-Cookie"])
	}
	impC := &http.Cookie{Name: auth.CookieName, Value: imp.Value}
	if rec := f.req("GET", "/app/me", "", impC); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), w.A.Professor.ID.String()) {
		t.Fatalf("me during the impersonation: %d %s", rec.Code, rec.Body)
	}
	rec = f.req("POST", "/app/auth/impersonation/stop", "", impC, &http.Cookie{Name: auth.AdminCookieName, Value: parked.Value})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), w.Admin.ID.String()) {
		t.Fatalf("stop: %d %s", rec.Code, rec.Body)
	}
	if c := setCookie(rec, auth.CookieName); c == nil || c.Value != w.AdminC.Value || c.MaxAge <= 0 || !c.Secure || c.Path != "/" {
		t.Errorf("admin session not restored under %s: %+v", auth.CookieName, c)
	}
	// The stop answer is not a sign-out: nothing is cleared in the browser.
	if got := rec.Header().Get("Clear-Site-Data"); got != "" {
		t.Errorf("stop sent Clear-Site-Data %q", got)
	}
}
