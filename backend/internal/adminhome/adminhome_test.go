package adminhome_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/adminhome"
	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/invites"
	"github.com/jadliaissam/kourassa/backend/internal/professors"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

type fixture struct {
	h     http.Handler
	owner *pgxpool.Pool
	world *authztest.World
	home  *adminhome.Service
	now   *time.Time
}

// newFixture serves the admin home with the invite and professor routes
// (the writes that notify it), on a clock the test moves.
func newFixture(t *testing.T) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	now := time.Now().Truncate(time.Second)
	home := adminhome.New(api, "abc123", func() int { return 3 })
	home.SetClock(func() time.Time { return now })
	home.Routes(reg)
	invites.New(api, invites.Config{BaseURL: "http://localhost:5173"}).Routes(reg)
	professors.New(api).Routes(reg)
	return fixture{h: mux, owner: owner, world: authztest.NewWorld(t, svc, owner), home: home, now: &now}
}

func (f fixture) get(t *testing.T) adminhome.Home {
	t.Helper()
	rec := authztest.Request(f.h, "GET", "/app/admin/home", "", f.world.AdminC)
	if rec.Code != http.StatusOK {
		t.Fatalf("home: %d %s", rec.Code, rec.Body)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control %q", cc)
	}
	var h adminhome.Home
	if err := json.Unmarshal(rec.Body.Bytes(), &h); err != nil {
		t.Fatal(err)
	}
	return h
}

func (f fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.owner.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

// invite inserts an open invite of org that expires at exp.
func (f fixture) invite(t *testing.T, org uuid.UUID, email string, exp time.Time) uuid.UUID {
	t.Helper()
	id := db.NewID()
	f.exec(t, `INSERT INTO invites (id, org_id, email, locale, token_hash, expires_at, invited_by, created_at)
		VALUES ($1, $2, $3, 'fr', sha256($7::bytea), $4, $5, $6)`, id, org, email, exp, f.world.Admin.ID, exp.Add(-7*24*time.Hour), id.String())
	return id
}

// file inserts an uploaded file: an org file when org is set, else the owner's own.
func (f fixture) file(t *testing.T, org *uuid.UUID, owner uuid.UUID, size int64) {
	t.Helper()
	id := db.NewID()
	kind := "professor"
	if org != nil {
		kind = "org"
	}
	f.exec(t, `INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size, uploaded_at)
		VALUES ($1, $2, $3, $4, 'test', $6, 'f.pdf', 'application/pdf', $5, now())`, id, kind, org, owner, size, id.String())
}

func TestAccess(t *testing.T) {
	f := newFixture(t)
	w := f.world
	for name, c := range map[string]*http.Cookie{"professor": w.ProfA, "student": w.StudentAC, "impersonation": w.ImpersonatingA} {
		if rec := authztest.Request(f.h, "GET", "/app/admin/home", "", c); rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	if rec := authztest.Request(f.h, "GET", "/app/admin/home", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("anonymous: %d", rec.Code)
	}
}

func TestHomeContents(t *testing.T) {
	f := newFixture(t)
	w := f.world
	now := *f.now
	// Professor A was seen this week, B two weeks ago.
	f.exec(t, `UPDATE accounts SET last_seen_at = $1 WHERE id = $2`, now.Add(-time.Hour), w.A.Professor.ID)
	f.exec(t, `UPDATE accounts SET last_seen_at = $1 WHERE id = $2`, now.Add(-14*24*time.Hour), w.B.Professor.ID)
	pendingA := f.invite(t, w.A.Org.ID, "new-a@univ.test", now.Add(48*time.Hour))
	expiredB := f.invite(t, w.B.Org.ID, "late-b@univ.test", now.Add(-time.Hour))
	// Each invite carries its org's zone (M7-T09).
	f.exec(t, `UPDATE orgs SET timezone = 'Pacific/Honolulu' WHERE id = $1`, w.B.Org.ID)
	accepted := f.invite(t, w.A.Org.ID, "done@univ.test", now.Add(time.Hour))
	f.exec(t, `UPDATE invites SET accepted_at = $1 WHERE id = $2`, now.Add(-time.Hour), accepted)
	revoked := f.invite(t, w.A.Org.ID, "gone@univ.test", now.Add(time.Hour))
	f.exec(t, `UPDATE invites SET revoked_at = $1 WHERE id = $2`, now, revoked)
	// An archived org's invite counts nowhere.
	archived := testdb.NewTenant(t, f.owner, "archived")
	f.exec(t, `UPDATE orgs SET archived_at = now() WHERE id = $1`, archived.Org.ID)
	f.invite(t, archived.Org.ID, "x@univ.test", now.Add(time.Hour))
	archivedAccepted := f.invite(t, archived.Org.ID, "y@univ.test", now.Add(time.Hour))
	f.exec(t, `UPDATE invites SET accepted_at = $1 WHERE id = $2`, now.Add(-time.Hour), archivedAccepted)
	f.file(t, &w.A.Org.ID, w.Admin.ID, 300)
	f.file(t, &w.B.Org.ID, w.Admin.ID, 100)
	f.file(t, &w.B.Org.ID, w.Admin.ID, 100)
	f.file(t, nil, w.A.Professor.ID, 50)
	f.exec(t, `INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size)
		VALUES ($1, 'org', $2, $3, 'test', 'never-arrived', 'f.pdf', 'application/pdf', 999)`, db.NewID(), w.A.Org.ID, w.Admin.ID)

	h := f.get(t)
	if h.System.Revision != "abc123" || h.System.WSConnections != 3 || h.System.Backup != nil {
		t.Errorf("system: %+v", h.System)
	}
	st := h.System.Storage
	if st.DBBytes <= 0 || st.Files != 4 || st.FileBytes != 550 {
		t.Errorf("storage: %+v", st)
	}
	if len(st.TopOrgs) != 2 || st.TopOrgs[0].OrgID != w.A.Org.ID || st.TopOrgs[0].Bytes != 300 || st.TopOrgs[0].OrgName != w.A.Org.Name ||
		st.TopOrgs[1].Files != 2 || st.TopOrgs[1].Bytes != 200 {
		t.Errorf("top orgs: %+v", st.TopOrgs)
	}
	if len(st.TopProfs) != 1 || st.TopProfs[0].AccountID != w.A.Professor.ID || st.TopProfs[0].Bytes != 50 || st.TopProfs[0].DisplayName == "" {
		t.Errorf("top professors: %+v", st.TopProfs)
	}

	o := h.Onboarding
	if o.Pending != 1 || o.Expired != 1 || len(o.Invites) != 2 {
		t.Fatalf("onboarding: %+v", o)
	}
	// Expired first: it needs a resend.
	if o.Invites[0].ID != expiredB || o.Invites[0].Status != "expired" || o.Invites[0].OrgID != w.B.Org.ID || o.Invites[0].OrgName != w.B.Org.Name ||
		o.Invites[1].ID != pendingA || o.Invites[1].Status != "pending" || o.Invites[1].Email != "new-a@univ.test" ||
		o.Invites[0].OrgTimezone != "Pacific/Honolulu" || o.Invites[1].OrgTimezone != "Africa/Casablanca" {
		t.Errorf("invites: %+v", o.Invites)
	}

	// Orgs A and B (archived excluded); professors A, B and the archived tenant's.
	a := h.Activity
	if a.Orgs != 2 || a.Professors != 3 || a.SeenThisWeek != 1 || a.AcceptedThisWeek != 1 {
		t.Errorf("activity: %+v", a)
	}
	if h.Audit == nil || !h.GeneratedAt.Equal(now) {
		t.Errorf("audit %v, generated_at %v", h.Audit, h.GeneratedAt)
	}
}

func TestRecentAudit(t *testing.T) {
	f := newFixture(t)
	for i := range 10 {
		f.exec(t, `INSERT INTO audit_log (id, org_id, actor_id, action, meta, at) VALUES ($1, $2, $3, 'test.event', '{}', now() - make_interval(mins => $4))`,
			db.NewID(), f.world.A.Org.ID, f.world.Admin.ID, i)
	}
	h := f.get(t)
	if len(h.Audit) != 8 {
		t.Fatalf("audit entries: %d", len(h.Audit))
	}
	if !slices.IsSortedFunc(h.Audit, func(a, b audit.Entry) int { return b.At.Compare(a.At) }) || h.Audit[0].OrgName == nil || *h.Audit[0].OrgName != f.world.A.Org.Name {
		t.Errorf("audit order or join: %+v", h.Audit[0])
	}
}

// The storage aggregates are reused for CacheTTL; the counters are not.
func TestStorageCachedCountersLive(t *testing.T) {
	f := newFixture(t)
	w := f.world
	f.file(t, &w.A.Org.ID, w.Admin.ID, 10)
	first := f.get(t)
	f.file(t, &w.A.Org.ID, w.Admin.ID, 10)
	f.invite(t, w.A.Org.ID, "live@univ.test", f.now.Add(time.Hour))

	*f.now = f.now.Add(adminhome.CacheTTL - time.Second)
	h := f.get(t)
	if h.System.Storage.Files != 1 || !h.System.Storage.MeasuredAt.Equal(first.System.Storage.MeasuredAt) {
		t.Errorf("storage measured again within the TTL: %+v", h.System.Storage)
	}
	if h.Onboarding.Pending != 1 {
		t.Errorf("pending invites not live: %d", h.Onboarding.Pending)
	}

	*f.now = f.now.Add(2 * time.Second)
	if h := f.get(t); h.System.Storage.Files != 2 || h.System.Storage.FileBytes != 20 {
		t.Errorf("storage not measured again after the TTL: %+v", h.System.Storage)
	}
}

type event struct {
	Topic, Type string
	Payload     map[string]string
}

func (f fixture) events(t *testing.T) []event {
	t.Helper()
	rows, _ := f.owner.Query(context.Background(), `SELECT topic, type, payload FROM events ORDER BY created_at, id`)
	evs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[event])
	if err != nil {
		t.Fatal(err)
	}
	return evs
}

// Every active platform admin's user: topic gets admin.home_changed when an
// invite is created, resent or revoked, or a professor is deactivated.
func TestNotify(t *testing.T) {
	f := newFixture(t)
	w := f.world
	second, disabled := db.NewID(), db.NewID()
	f.exec(t, `INSERT INTO accounts (id, kind, email, display_name, status) VALUES
		($1, 'platform_admin', 'second-admin@kourassa.test', 'Second', 'active'),
		($2, 'platform_admin', 'disabled-admin@kourassa.test', 'Disabled', 'disabled')`, second, disabled)
	// Each write emits once per active admin, in sorted topic order.
	want := []string{"user:" + w.Admin.ID.String(), "user:" + second.String()}
	slices.Sort(want)
	seen := 0
	expect := func(what, kind string, n int) {
		t.Helper()
		evs := f.events(t)
		if len(evs) != seen+n*len(want) {
			t.Fatalf("%s: %d events, want %d", what, len(evs), seen+n*len(want))
		}
		for i, e := range evs[seen:] {
			if e.Type != adminhome.ChangedEvent || e.Payload["kind"] != kind || e.Topic != want[i%len(want)] {
				t.Errorf("%s: event %d %+v", what, i, e)
			}
		}
		seen = len(evs)
	}
	post := func(path string, code int) {
		t.Helper()
		body := ""
		if strings.HasSuffix(path, "/invites") {
			body = `{"email":"n@univ.test"}`
		}
		if rec := authztest.Request(f.h, "POST", path, body, w.AdminC); rec.Code != code {
			t.Fatalf("POST %s: %d %s", path, rec.Code, rec.Body)
		}
	}
	invitesPath := "/app/admin/orgs/" + w.A.Org.ID.String() + "/invites"
	newest := func() uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := f.owner.QueryRow(context.Background(), `SELECT id FROM invites WHERE revoked_at IS NULL ORDER BY created_at DESC, id LIMIT 1`).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}

	post(invitesPath, http.StatusCreated)
	expect("create", "invite", 1)
	post(invitesPath+"/"+newest().String()+"/resend", http.StatusOK)
	expect("resend", "invite", 1)
	post(invitesPath+"/"+newest().String()+"/revoke", http.StatusOK)
	expect("revoke", "invite", 1)

	prof := "/app/admin/professors/" + w.B.Professor.ID.String()
	post(prof+"/deactivate", http.StatusOK)
	expect("deactivate", "professor", 1)
	post(prof+"/deactivate", http.StatusOK) // already disabled: nothing changes
	expect("repeated deactivate", "professor", 0)
	post(prof+"/reactivate", http.StatusOK)
	expect("reactivate", "professor", 1)

	// A refused write emits nothing (rolled back with it).
	post(invitesPath, http.StatusCreated)
	expect("second create", "invite", 1)
	post(invitesPath, http.StatusConflict)
	expect("refused create", "invite", 0)
}

// Concurrent requests share one measurement and all get the page.
func TestConcurrentRequests(t *testing.T) {
	f := newFixture(t)
	var wg sync.WaitGroup
	errs := make(chan string, 8)
	for range 8 {
		wg.Go(func() {
			if rec := authztest.Request(f.h, "GET", "/app/admin/home", "", f.world.AdminC); rec.Code != http.StatusOK {
				errs <- rec.Body.String()
			}
		})
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}

// TestM1Counters (M1-T26): classes in use, active students, sessions opened
// this week and professors without a class, across orgs; archived classes
// and orgs, disabled students and older sessions do not count.
func TestM1Counters(t *testing.T) {
	f := newFixture(t)
	w := f.world
	now := *f.now
	year, sem, course := db.NewID(), db.NewID(), db.NewID()
	f.exec(t, `INSERT INTO academic_years (id, org_id, label, starts_on, ends_on) VALUES ($1, $2, '2026-2027', '2026-09-01', '2027-08-31')`, year, w.A.Org.ID)
	f.exec(t, `INSERT INTO semesters (id, org_id, year_id, label, starts_on, ends_on) VALUES ($1, $2, $3, 'S1', '2026-09-01', '2027-01-31')`, sem, w.A.Org.ID, year)
	f.exec(t, `INSERT INTO courses (id, owner_id, title, language) VALUES ($1, $2, 'Algo', 'fr')`, course, w.A.Professor.ID)
	class := func(code string, archived bool) uuid.UUID {
		id := db.NewID()
		f.exec(t, `INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code) VALUES ($1, $2, $3, $4, $5, 'L3', $6)`,
			id, w.A.Org.ID, course, sem, w.A.Professor.ID, code)
		if archived {
			f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, id)
		}
		return id
	}
	k := class("ABCDEFGH", false)
	class("ABCDEFGJ", true)
	session := func(opened time.Time) {
		f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, status, opened_at, ends_at, closed_at, late_after_minutes, secret, created_by)
			VALUES ($1, $2, $3, 'closed', $4, $4::timestamptz + interval '2 hours', $4::timestamptz + interval '2 hours', 10, decode(repeat('ab', 32), 'hex'), $5)`, db.NewID(), w.A.Org.ID, k, opened, w.A.Professor.ID)
	}
	session(now.Add(-24 * time.Hour))
	session(now.Add(-10 * 24 * time.Hour))
	// A disabled student does not count (the world has one active student).
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name, status) VALUES ($1, 'student', $2, 'off@etu.test', 'Off', 'disabled')`, db.NewID(), w.A.Org.ID)

	a := f.get(t).Activity
	// Professor A has a class; B and the others none.
	if a.Classes != 1 || a.Students != 1 || a.SessionsThisWeek != 1 || a.ProfessorsWithoutClass != a.Professors-1 {
		t.Errorf("M1 counters: %+v", a)
	}
	if a.QuizzesOpen != 0 || a.AttemptsThisWeek != 0 || a.PublicationsThisWeek != 0 {
		t.Errorf("quiz counters, none yet: %+v", a)
	}

	// M3-T21: a quiz open now (with an attempt this week and one older),
	// one closed, one scheduled later, a draft; a publication this week and
	// an older one.
	quiz := func(state string, opens, closes time.Time) uuid.UUID {
		id := db.NewID()
		f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, opens_at, closes_at, state, published_at)
			VALUES ($1, $2, $3, 'quiz', 'Q', 10, $4, $5, $6, CASE WHEN $6 = 'draft' THEN NULL ELSE now() END)`, id, w.A.Org.ID, k, opens, closes, state)
		return id
	}
	open := quiz("scheduled", time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	quiz("closed", time.Now().Add(-3*time.Hour), time.Now().Add(-2*time.Hour))
	quiz("scheduled", time.Now().Add(time.Hour), time.Now().Add(2*time.Hour))
	quiz("draft", time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	var member uuid.UUID
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES (gen_random_uuid(), $1, $2, $3, 'active')`, w.A.Org.ID, k, w.StudentA.ID)
	if err := f.owner.QueryRow(context.Background(), `SELECT id FROM class_members WHERE class_id = $1`, k).Scan(&member); err != nil {
		t.Fatal(err)
	}
	for i, started := range []time.Time{now.Add(-time.Hour), now.Add(-10 * 24 * time.Hour)} {
		f.exec(t, `INSERT INTO attempts (id, org_id, class_id, assessment_id, member_id, attempt_no, started_at, deadline_at, state, submitted_at)
			VALUES (gen_random_uuid(), $1, $2, $3, $4, $5, $6, $6::timestamptz + interval '20 minutes', 'submitted', $6::timestamptz + interval '10 minutes')`,
			w.A.Org.ID, k, open, member, i+1, started)
	}
	for _, at := range []time.Time{now.Add(-time.Hour), now.Add(-10 * 24 * time.Hour)} {
		f.exec(t, `INSERT INTO grade_publications (id, org_id, class_id, assessment_ids, published_by, students, emails, created_at) VALUES (gen_random_uuid(), $1, $2, ARRAY[$3::uuid], $4, 1, 0, $5)`,
			w.A.Org.ID, k, open, w.A.Professor.ID, at)
	}
	if a := f.get(t).Activity; a.QuizzesOpen != 1 || a.AttemptsThisWeek != 1 || a.PublicationsThisWeek != 1 {
		t.Errorf("quiz counters: %+v", a)
	}
}
