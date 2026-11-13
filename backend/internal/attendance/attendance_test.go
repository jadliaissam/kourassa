package attendance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/academic"
	"github.com/jadliaissam/kourassa/backend/internal/attendance"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/datarights"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

// clock is the service's time, moved by the tests.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time  { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) set(t time.Time) { c.mu.Lock(); c.t = t; c.mu.Unlock() }

type fixture struct {
	h     http.Handler
	owner *pgxpool.Pool
	api   *pgxpool.Pool
	world *authztest.World
	svc   *attendance.Service
	authn *auth.Service
	clock *clock
	sem   uuid.UUID // a semester of org A
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, authn)
	classes.New(api).Routes(reg)
	courses.New(api).Routes(reg)
	academic.New(api).Routes(reg)
	datarights.New(api, datarights.Config{Auth: authn}).Routes(reg)
	svc := attendance.New(api, attendance.Config{BaseURL: "https://kourassa.test"})
	// Hours in the past: app_due_attendance_sessions lists only sessions due by
	// the database's own clock, so the tests move this one within it.
	clk := &clock{t: time.Now().Add(-3 * time.Hour).Truncate(time.Second)}
	svc.SetClock(clk.now)
	svc.Routes(reg)
	hub := realtime.New(api, authn, classes.Topics(api), realtime.Options{})
	svc.Socket(hub)
	reg.Handle("GET /app/ws", authz.Self, hub.Serve)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		hub.Shutdown(ctx)
	})
	w := authztest.NewWorld(t, authn, owner)
	ctx := context.Background()
	q := dbq.New(owner)
	start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
	y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: w.A.Org.ID, Label: "2025-2026", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
	if err != nil {
		t.Fatal(err)
	}
	sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: w.A.Org.ID, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
	if err != nil {
		t.Fatal(err)
	}
	return fixture{h: mux, owner: owner, api: api, world: w, svc: svc, authn: authn, clock: clk, sem: sem.ID}
}

func (f fixture) do(method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, body, c)
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %d %q: %v", rec.Code, rec.Body.String(), err)
	}
	return v
}

func errCode(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

type one struct {
	Session attendance.Session `json:"session"`
}

// class creates a class of org A's professor with a TD1 group holding the
// first inTD1 of n active students; the others are in no group.
func (f fixture) class(t *testing.T, n, inTD1 int) (class, td1 uuid.UUID, members []uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	w := f.world
	q := dbq.New(f.owner)
	rec := f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)
	course := decode[struct{ Course courses.View }](t, rec).Course.ID
	rec = f.do("POST", "/app/classes", fmt.Sprintf(`{"title":"L3","course_id":%q,"semester_id":%q}`, course, f.sem), w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("class: %d %s", rec.Code, rec.Body)
	}
	class = decode[struct{ Class classes.View }](t, rec).Class.ID
	rec = f.do("POST", "/app/classes/"+class.String()+"/groups", `{"kind":"td","name":"TD1"}`, w.ProfA)
	td1 = decode[struct{ Group classes.Group }](t, rec).Group.ID
	for i := range n {
		acct, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &w.A.Org.ID,
			Email: fmt.Sprintf("s%03d-%s@test", i, class), DisplayName: fmt.Sprintf("Student %03d", i)})
		if err != nil {
			t.Fatal(err)
		}
		m, err := q.CreateClassMember(ctx, dbq.CreateClassMemberParams{ID: db.NewID(), OrgID: w.A.Org.ID, ClassID: class, AccountID: acct.ID, Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		members = append(members, m.ID)
	}
	if inTD1 > 0 {
		if _, err := q.MoveMembersToGroup(ctx, dbq.MoveMembersToGroupParams{GroupID: td1, Kind: "td", OrgID: w.A.Org.ID, ClassID: class, Ids: members[:inTD1]}); err != nil {
			t.Fatal(err)
		}
	}
	return class, td1, members
}

func sessionsPath(class uuid.UUID) string {
	return "/app/classes/" + class.String() + "/attendance/sessions"
}

func (f fixture) start(t *testing.T, class uuid.UUID, body string) attendance.Session {
	t.Helper()
	rec := f.do("POST", sessionsPath(class), body, f.world.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("start %s: %d %s", body, rec.Code, rec.Body)
	}
	return decode[one](t, rec).Session
}

// records counts the session's records by status.
func (f fixture) records(t *testing.T, session uuid.UUID) map[string]int {
	t.Helper()
	rows, err := f.owner.Query(context.Background(), `SELECT status, source, count(*) FROM attendance_records WHERE session_id = $1 GROUP BY 1, 2`, session)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var status, source string
		var n int
		if err := rows.Scan(&status, &source, &n); err != nil {
			t.Fatal(err)
		}
		out[status+"/"+source] = n
	}
	return out
}

func (f fixture) events(t *testing.T, class uuid.UUID) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM events WHERE topic = $1 AND type = $2`,
		classes.ClassTopic(class), attendance.SessionChanged).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// auditsIn counts action's rows written in org (the admin's org filter).
func (f fixture) auditsIn(t *testing.T, action string, org uuid.UUID) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = $1 AND org_id = $2`, action, org).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (f fixture) audits(t *testing.T, action string) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = $1`, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSessionJourney(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class, td1, members := f.class(t, 3, 2)
	now := f.clock.now()

	x := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	if x.Status != "open" || x.GroupName != "TD1" || !x.OpenedAt.Equal(now) || !x.EndsAt.Equal(now.Add(120*time.Minute)) || x.LateAfterMinutes != 10 {
		t.Fatalf("started with the class defaults: %+v", x)
	}
	if rec := f.do("POST", sessionsPath(class), fmt.Sprintf(`{"group_id":%q}`, td1), w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "session_open" {
		t.Errorf("second open session of TD1: %d %s", rec.Code, rec.Body)
	}
	whole := f.start(t, class, `{"minutes":60,"late_after_minutes":0}`)
	if whole.GroupID != nil || !whole.EndsAt.Equal(now.Add(time.Hour)) || whole.LateAfterMinutes != 0 {
		t.Errorf("whole-class session: %+v", whole)
	}
	for _, b := range []string{`{"minutes":9}`, `{"minutes":481}`, `{"late_after_minutes":121}`, `{"group_id":"` + uuid.NewString() + `"}`, `{"group_id":"x"}`} {
		if rec := f.do("POST", sessionsPath(class), b, w.ProfA); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", b, rec.Code, rec.Body)
		}
	}
	list := decode[struct{ Sessions []attendance.Session }](t, f.do("GET", sessionsPath(class), "", w.ProfA)).Sessions
	if len(list) != 2 {
		t.Errorf("list: %+v", list)
	}

	// Ending earlier, during the session; group and start are for planned sessions.
	path := sessionsPath(class) + "/" + x.ID.String()
	rec := f.do("PUT", path, `{"minutes":90,"late_after_minutes":15}`, w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	if u := decode[one](t, rec).Session; !u.EndsAt.Equal(now.Add(90*time.Minute)) || u.LateAfterMinutes != 15 {
		t.Errorf("updated: %+v", u)
	}
	if rec := f.do("PUT", path, `{"group_id":null}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "session_not_planned" {
		t.Errorf("group change while open: %d %s", rec.Code, rec.Body)
	}
	f.clock.set(now.Add(30 * time.Minute))
	if rec := f.do("PUT", path, `{"minutes":20}`, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "ends_in_past" {
		t.Errorf("end before now: %d %s", rec.Code, rec.Body)
	}
	if n := f.audits(t, "attendance.session_updated"); n != 1 {
		t.Errorf("%d update audits", n)
	}

	// A check-in (M1-T11) wrote member 0's record; closing marks member 1
	// absent and leaves member 2 (not in TD1) out.
	if _, err := f.owner.Exec(context.Background(), `INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, checked_in_at, source)
		VALUES ($1, $2, $3, $4, 'present', now(), 'qr')`, x.ID, members[0], class, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	rec = f.do("POST", path+"/close", "", w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("close: %d %s", rec.Code, rec.Body)
	}
	if c := decode[one](t, rec).Session; c.Status != "closed" || c.Present != 1 || c.Absent != 1 || c.ClosedAt == nil {
		t.Errorf("closed: %+v", c)
	}
	if r := f.records(t, x.ID); r["present/qr"] != 1 || r["absent/auto_close"] != 1 || len(r) != 2 {
		t.Errorf("records %v", r)
	}
	for _, p := range []string{"/close", "/open"} {
		if rec := f.do("POST", path+p, "", w.ProfA); rec.Code != http.StatusConflict {
			t.Errorf("%s a closed session: %d %s", p, rec.Code, rec.Body)
		}
	}
	if rec := f.do("PUT", path, `{"minutes":200}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "session_closed" {
		t.Errorf("update a closed session: %d %s", rec.Code, rec.Body)
	}
	// A new TD1 session can start once the first is closed.
	f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))

	// The whole-class session closes with all three absent but none twice.
	if rec := f.do("POST", sessionsPath(class)+"/"+whole.ID.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("close whole: %d %s", rec.Code, rec.Body)
	}
	if r := f.records(t, whole.ID); r["absent/auto_close"] != 3 {
		t.Errorf("whole-class records %v", r)
	}

	// The group's attendance history keeps it.
	if rec := f.do("DELETE", "/app/classes/"+class.String()+"/groups/"+td1.String(), "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "group_has_sessions" {
		t.Errorf("delete a group with sessions: %d %s", rec.Code, rec.Body)
	}
	for _, a := range []string{"attendance.session_started", "attendance.session_closed"} {
		if f.audits(t, a) == 0 {
			t.Errorf("no %s audit", a)
		}
	}
	// start ×3, update, close ×2: one event each.
	if n := f.events(t, class); n != 6 {
		t.Errorf("%d events, want 6", n)
	}
	// The secret never leaves the server.
	if b := f.do("GET", sessionsPath(class), "", w.ProfA).Body.String(); strings.Contains(b, "secret") {
		t.Errorf("list shows the secret: %s", b)
	}
}

func TestPlannedSession(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class, td1, _ := f.class(t, 2, 2)
	// Org A's zone is Africa/Casablanca (the default): +01 on 2026-03-24.
	f.clock.set(time.Date(2026, 3, 23, 12, 0, 0, 0, time.UTC))

	x := f.start(t, class, fmt.Sprintf(`{"group_id":%q,"planned_for":"2026-03-24T10:00","minutes":90}`, td1))
	if x.Status != "planned" || x.OpenedAt != nil || !x.PlannedFor.Equal(time.Date(2026, 3, 24, 9, 0, 0, 0, time.UTC)) ||
		!x.EndsAt.Equal(time.Date(2026, 3, 24, 10, 30, 0, 0, time.UTC)) {
		t.Fatalf("planned: %+v", x)
	}
	for b, code := range map[string]string{
		`{"planned_for":"2026-03-23T12:00"}`:  "planned_in_past", // 11:00Z
		`{"planned_for":"24/03/2026 10:00"}`:  "invalid_planned_for",
		`{"planned_for":"2026-03-24T10:00Z"}`: "invalid_planned_for",
	} {
		if rec := f.do("POST", sessionsPath(class), b, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != code {
			t.Errorf("%s: %d %s", b, rec.Code, rec.Body)
		}
	}
	// A planned session does not block an open one of its group.
	open := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))

	path := sessionsPath(class) + "/" + x.ID.String()
	rec := f.do("PUT", path, `{"planned_for":"2026-03-25T08:30","group_id":null}`, w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("update planned: %d %s", rec.Code, rec.Body)
	}
	if u := decode[one](t, rec).Session; u.GroupID != nil || !u.PlannedFor.Equal(time.Date(2026, 3, 25, 7, 30, 0, 0, time.UTC)) ||
		!u.EndsAt.Equal(time.Date(2026, 3, 25, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("updated planned (length kept): %+v", u)
	}
	if rec := f.do("POST", path+"/close", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "session_not_open" {
		t.Errorf("close a planned session: %d %s", rec.Code, rec.Body)
	}
	list := decode[struct{ Sessions []attendance.Session }](t, f.do("GET", sessionsPath(class), "", w.ProfA)).Sessions
	if len(list) != 2 || list[0].ID != open.ID || list[1].ID != x.ID {
		t.Errorf("open first, then planned: %+v", list)
	}

	// Opened early: it starts now and keeps its 90 minutes.
	now := f.clock.now()
	rec = f.do("POST", path+"/open", "", w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("open: %d %s", rec.Code, rec.Body)
	}
	if o := decode[one](t, rec).Session; o.Status != "open" || !o.OpenedAt.Equal(now) || !o.EndsAt.Equal(now.Add(90*time.Minute)) {
		t.Errorf("opened: %+v", o)
	}
	if rec := f.do("DELETE", path, "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "session_not_planned" {
		t.Errorf("delete an open session: %d %s", rec.Code, rec.Body)
	}

	// Two planned sessions of TD1 cannot both open.
	p1 := f.start(t, class, fmt.Sprintf(`{"group_id":%q,"planned_for":"2026-03-26T08:00"}`, td1))
	if rec := f.do("POST", sessionsPath(class)+"/"+p1.ID.String()+"/open", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "session_open" {
		t.Errorf("open while TD1 has one open: %d %s", rec.Code, rec.Body)
	}
	// Its start passed and it was not opened: resending the same start still saves.
	f.clock.set(time.Date(2026, 3, 26, 9, 30, 0, 0, time.UTC))
	if rec := f.do("PUT", sessionsPath(class)+"/"+p1.ID.String(), `{"planned_for":"2026-03-26T08:00","late_after_minutes":5}`, w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("edit a planned session past its start: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", sessionsPath(class)+"/"+p1.ID.String(), `{"planned_for":"2026-03-26T08:30"}`, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "planned_in_past" {
		t.Errorf("move a planned session into the past: %d %s", rec.Code, rec.Body)
	}
	// A live lab belongs to it (M4-T01a): kept, 409; deleted once the lab goes.
	if _, err := f.owner.Exec(context.Background(), `INSERT INTO labs (id, org_id, class_id, kind, title, session_id) VALUES ('00000000-0000-0000-0000-00000000aaaa', $1, $2, 'live', 'TP', $3)`, w.A.Org.ID, class, p1.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("DELETE", sessionsPath(class)+"/"+p1.ID.String(), "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "session_has_labs" {
		t.Errorf("delete a planned session with a lab: %d %s", rec.Code, rec.Body)
	}
	if _, err := f.owner.Exec(context.Background(), `DELETE FROM labs WHERE id = '00000000-0000-0000-0000-00000000aaaa'`); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("DELETE", sessionsPath(class)+"/"+p1.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Errorf("delete planned: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", sessionsPath(class)+"/"+p1.ID.String(), "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("delete twice: %d", rec.Code)
	}
	for _, a := range []string{"attendance.session_planned", "attendance.session_opened", "attendance.session_deleted"} {
		if f.audits(t, a) == 0 {
			t.Errorf("no %s audit", a)
		}
	}
}

// The sweeper closes a due session exactly once, whatever runs at the same
// time: absent rows, one event, no closer (M1-T10 accept).
func TestAutoCloseWritesAbsentOnce(t *testing.T) {
	f := newFixture(t)
	class, td1, members := f.class(t, 5, 4)
	now := f.clock.now()
	x := f.start(t, class, fmt.Sprintf(`{"group_id":%q,"minutes":10}`, td1))
	later := f.start(t, class, `{"minutes":30}`)
	if _, err := f.owner.Exec(context.Background(), `INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, checked_in_at, source)
		VALUES ($1, $2, $3, $4, 'late', now(), 'code')`, x.ID, members[3], class, f.world.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	events := f.events(t, class)

	f.clock.set(now.Add(10*time.Minute - time.Second))
	if err := f.svc.CloseDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := f.records(t, x.ID); len(r) != 1 {
		t.Fatalf("closed before its end: %v", r)
	}

	f.clock.set(now.Add(10 * time.Minute))
	// Due but not yet swept: the late window still changes; a new end in the past does not.
	path := sessionsPath(class) + "/" + x.ID.String()
	if rec := f.do("PUT", path, `{"minutes":10,"late_after_minutes":5}`, f.world.ProfA); rec.Code != http.StatusOK {
		t.Errorf("late window of a due session: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", path, `{"minutes":11}`, f.world.ProfA); rec.Code != http.StatusOK {
		t.Errorf("extend a due session: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", path, `{"minutes":10}`, f.world.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "ends_in_past" {
		t.Errorf("end moved back to now: %d %s", rec.Code, rec.Body)
	}
	if _, err := f.owner.Exec(context.Background(), `UPDATE attendance_sessions SET ends_at = $2 WHERE id = $1`, x.ID, now.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	events = f.events(t, class)
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 { // replicas, retries
		wg.Go(func() { errs <- f.svc.CloseDue(context.Background()) })
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := f.svc.CloseDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := f.records(t, x.ID); r["absent/auto_close"] != 3 || r["late/code"] != 1 || len(r) != 2 {
		t.Errorf("records %v, want 3 absent and the late one", r)
	}
	var status string
	var closedBy *uuid.UUID
	var closedAt time.Time
	if err := f.owner.QueryRow(context.Background(), `SELECT status, closed_by, closed_at FROM attendance_sessions WHERE id = $1`, x.ID).Scan(&status, &closedBy, &closedAt); err != nil {
		t.Fatal(err)
	}
	if status != "closed" || closedBy != nil || !closedAt.Equal(now.Add(10*time.Minute)) {
		t.Errorf("closed %s by %v at %v", status, closedBy, closedAt)
	}
	if n := f.events(t, class) - events; n != 1 {
		t.Errorf("%d close events, want 1", n)
	}
	var open string
	if err := f.owner.QueryRow(context.Background(), `SELECT status FROM attendance_sessions WHERE id = $1`, later.ID).Scan(&open); err != nil || open != "open" {
		t.Errorf("the 30-minute session: %q %v", open, err)
	}
}

// A session spanning Morocco's Ramadan clock change closes at the right UTC
// instant (ROADMAP M1-T10): the end is the start plus its length, never a
// wall-clock sum. tzdata: on 2026-03-22 at 02:00Z Casablanca went from +00 to
// +01 (the last such shift: +00 is permanent since 2026-09-20).
func TestRamadanShift(t *testing.T) {
	f := newFixture(t)
	class, _, members := f.class(t, 1, 0)
	f.clock.set(time.Date(2026, 3, 21, 20, 0, 0, 0, time.UTC))

	// Planned at 01:30 local (+00), 120 minutes: ends at 04:30 local (+01).
	x := f.start(t, class, `{"planned_for":"2026-03-22T01:30","minutes":120}`)
	if !x.PlannedFor.Equal(time.Date(2026, 3, 22, 1, 30, 0, 0, time.UTC)) || !x.EndsAt.Equal(time.Date(2026, 3, 22, 3, 30, 0, 0, time.UTC)) {
		t.Fatalf("planned across the shift: %+v", x)
	}
	// After the shift, local wall time is UTC+1.
	y := f.start(t, class, `{"planned_for":"2026-03-22T10:00","minutes":60}`)
	if !y.PlannedFor.Equal(time.Date(2026, 3, 22, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("planned after the shift: %v", y.PlannedFor)
	}
	f.clock.set(time.Date(2026, 3, 22, 1, 30, 0, 0, time.UTC))
	if rec := f.do("POST", sessionsPath(class)+"/"+x.ID.String()+"/open", "", f.world.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("open: %d %s", rec.Code, rec.Body)
	}
	f.clock.set(time.Date(2026, 3, 22, 3, 29, 59, 0, time.UTC))
	if err := f.svc.CloseDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := f.records(t, x.ID); len(r) != 0 {
		t.Fatalf("closed a second early: %v", r)
	}
	f.clock.set(time.Date(2026, 3, 22, 3, 30, 0, 0, time.UTC))
	if err := f.svc.CloseDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := f.records(t, x.ID); r["absent/auto_close"] != len(members) {
		t.Errorf("records at 03:30Z: %v", r)
	}
}

// TestReadOnlyClassSessionsClose (M1-T22): archiving a class (or its org)
// or deactivating its owner (or their membership) closes its open sessions
// at the sweeper's next run, before their end, absentees recorded; another
// class's session stays open when only one class is archived.
func TestReadOnlyClassSessionsClose(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	other, _, _ := f.class(t, 1, 0)
	kept := f.start(t, other, `{}`)
	for _, tc := range []struct{ name, set, reset string }{
		{"class archived", `UPDATE classes SET archived_at = now() WHERE id = $1`, `UPDATE classes SET archived_at = NULL WHERE id = $1`},
		{"org archived", `UPDATE orgs SET archived_at = now() WHERE id = (SELECT org_id FROM classes WHERE id = $1)`,
			`UPDATE orgs SET archived_at = NULL WHERE id = (SELECT org_id FROM classes WHERE id = $1)`},
		{"owner deactivated", `UPDATE accounts SET status = 'disabled' WHERE id = (SELECT owner_id FROM classes WHERE id = $1)`,
			`UPDATE accounts SET status = 'active' WHERE id = (SELECT owner_id FROM classes WHERE id = $1)`},
		{"membership disabled", `UPDATE org_memberships SET status = 'disabled' WHERE professor_id = (SELECT owner_id FROM classes WHERE id = $1)`,
			`UPDATE org_memberships SET status = 'active' WHERE professor_id = (SELECT owner_id FROM classes WHERE id = $1)`},
	} {
		if tc.name == "org archived" {
			// Archiving only a class left the other class's session open.
			var status string
			if err := f.owner.QueryRow(ctx, `SELECT status FROM attendance_sessions WHERE id = $1`, kept.ID).Scan(&status); err != nil || status != "open" {
				t.Errorf("another class's session: %s %v", status, err)
			}
		}
		class, _, members := f.class(t, 2, 0)
		x := f.start(t, class, `{}`)
		if err := f.svc.CloseDue(ctx); err != nil {
			t.Fatal(err)
		}
		if r := f.records(t, x.ID); len(r) != 0 {
			t.Fatalf("%s: closed before: %v", tc.name, r)
		}
		if _, err := f.owner.Exec(ctx, tc.set, class); err != nil {
			t.Fatal(err)
		}
		if err := f.svc.CloseDue(ctx); err != nil {
			t.Fatal(err)
		}
		var status string
		if err := f.owner.QueryRow(ctx, `SELECT status FROM attendance_sessions WHERE id = $1`, x.ID).Scan(&status); err != nil || status != "closed" {
			t.Errorf("%s: session %s %v", tc.name, status, err)
		}
		if r := f.records(t, x.ID); r["absent/auto_close"] != len(members) {
			t.Errorf("%s: records %v", tc.name, r)
		}
		if _, err := f.owner.Exec(ctx, tc.reset, class); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSessionAccess(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class, td1, _ := f.class(t, 1, 1)
	x := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	p := sessionsPath(class)
	s := p + "/" + x.ID.String()
	cases := []authztest.IDORCase{
		{Name: "list", Method: "GET", Path: p, Leak: x.ID.String()},
		{Name: "start", Method: "POST", Path: p, Body: `{}`},
		{Name: "update", Method: "PUT", Path: s, Body: `{"minutes":60}`},
		{Name: "open", Method: "POST", Path: s + "/open"},
		{Name: "close", Method: "POST", Path: s + "/close"},
		{Name: "delete", Method: "DELETE", Path: s},
		{Name: "code", Method: "GET", Path: s + "/code"},
	}
	authztest.RunIDOR(t, f.h, w.ProfB, cases)
	authztest.RunIDOR(t, f.h, w.StudentAC, cases)
	authztest.RunIDOR(t, f.h, w.AdminC, cases)
	var status string
	if err := f.owner.QueryRow(context.Background(), `SELECT status FROM attendance_sessions WHERE id = $1`, x.ID).Scan(&status); err != nil || status != "open" {
		t.Errorf("an attacker changed the session: %q %v", status, err)
	}

	// Another class's session, through this class.
	other, _, _ := f.class(t, 0, 0)
	if rec := f.do("POST", sessionsPath(other)+"/"+x.ID.String()+"/close", "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("session through another class: %d", rec.Code)
	}

	w.EnsureImpersonation(t)
	if rec := f.do("GET", p, "", w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("impersonation list: %d", rec.Code)
	}
	if rec := f.do("POST", s+"/close", "", w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation close: %d %s", rec.Code, rec.Body)
	}

	// An archived class takes no new session; the sweeper still closes its open one.
	if _, err := f.owner.Exec(context.Background(), `UPDATE classes SET archived_at = now() WHERE id = $1`, class); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("POST", p, `{}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("start on an archived class: %d %s", rec.Code, rec.Body)
	}
	f.clock.set(x.EndsAt)
	if err := f.svc.CloseDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := f.records(t, x.ID); r["absent/auto_close"] != 1 {
		t.Errorf("archived class's session not auto-closed: %v", r)
	}
}
