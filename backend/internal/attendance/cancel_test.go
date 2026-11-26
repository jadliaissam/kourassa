package attendance_test

// H-T01s: cancelling a planned or open session, and a cancelled session
// counting nowhere. Spec: docs/specs/attendance.md ("Cancellation (H-T01s)").

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/attendance"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/datarights"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/labs"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
)

// reason is the professor's text: no student read may carry any of it.
const reason = "Grève des transports, séance reportée"

func (f fixture) cancel(class, session uuid.UUID, body string) *httptest.ResponseRecorder {
	return f.do("POST", sessionsPath(class)+"/"+session.String()+"/cancel", body, f.world.ProfA)
}

func (f fixture) mustCancel(t *testing.T, class, session uuid.UUID) attendance.Session {
	t.Helper()
	rec := f.cancel(class, session, fmt.Sprintf(`{"reason":%q}`, "  "+reason+"  "))
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", rec.Code, rec.Body)
	}
	return decode[one](t, rec).Session
}

func (f fixture) checkInNow(t *testing.T, c *http.Cookie, class, session uuid.UUID) {
	t.Helper()
	if rec := f.checkIn(c, session, "code", f.code(t, class, session).Code.Code); rec.Code != http.StatusOK {
		t.Fatalf("check-in: %d %s", rec.Code, rec.Body)
	}
}

func (f fixture) correctTo(t *testing.T, class, session, member uuid.UUID, status string) {
	t.Helper()
	rec := f.do("PUT", sessionsPath(class)+"/"+session.String()+"/records/"+member.String(), fmt.Sprintf(`{"status":%q,"reason":"appel"}`, status), f.world.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("correct: %d %s", rec.Code, rec.Body)
	}
}

func (f fixture) sessionStatus(t *testing.T, id uuid.UUID) string {
	t.Helper()
	var s string
	if err := f.owner.QueryRow(context.Background(), `SELECT status FROM attendance_sessions WHERE id = $1`, id).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func noReason(t *testing.T, what, body string) {
	t.Helper()
	if strings.Contains(body, "Grève") || strings.Contains(body, "reportée") || strings.Contains(body, "cancel_reason") {
		t.Errorf("%s carries the reason: %s", what, body)
	}
}

func TestCancelSession(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	class, td1, _ := f.class(t, 0, 0)
	s1c, s1 := f.namedStudent(t, class, td1, "active", "Amina")
	_, s2 := f.namedStudent(t, class, uuid.Nil, "active", "Badr")
	_, _ = f.namedStudent(t, class, uuid.Nil, "pending", "Pending")
	a1, a2 := f.accountOf(t, s1), f.accountOf(t, s2)
	base := f.clock.now()

	// An open session with a check-in: cancelled.
	open := f.start(t, class, `{"minutes":60}`)
	f.checkInNow(t, s1c, class, open.ID)
	f.clock.set(base.Add(5 * time.Minute))
	events := f.events(t, class)
	got := f.mustCancel(t, class, open.ID)
	if got.Status != "cancelled" || got.CancelledAt == nil || !got.CancelledAt.Equal(base.Add(5*time.Minute)) || got.CancelReason == nil || *got.CancelReason != reason ||
		got.ClosedAt != nil || got.OpenedAt == nil || got.Present != 1 || got.Absent != 0 {
		t.Fatalf("cancelled open session: %+v", got)
	}
	// No absent record (it never closes); the check-in is kept.
	if r := f.records(t, open.ID); len(r) != 1 || r["present/code"] != 1 {
		t.Errorf("records: %v", r)
	}
	if n := f.events(t, class) - events; n != 1 {
		t.Errorf("%d class events, want 1", n)
	}
	var payload string
	if err := f.owner.QueryRow(ctx, `SELECT payload::text FROM events WHERE topic = $1 AND type = $2 ORDER BY seq DESC LIMIT 1`, "class:"+class.String(), attendance.SessionChanged).Scan(&payload); err != nil ||
		!strings.Contains(payload, `"cancelled"`) {
		t.Errorf("class event: %s %v", payload, err)
	}
	noReason(t, "the class event", payload)
	var meta string
	if err := f.owner.QueryRow(ctx, `SELECT meta::text FROM audit_log WHERE action = 'attendance.session_cancelled' AND org_id = $1`, w.A.Org.ID).Scan(&meta); err != nil ||
		!strings.Contains(meta, `"from": "open"`) || !strings.Contains(meta, fmt.Sprintf(`"length": %d`, len([]rune(reason)))) {
		t.Errorf("audit: %s %v", meta, err)
	}
	noReason(t, "the audit", meta)

	// A planned session of TD1: cancelled, its group told.
	planned := f.plan(t, class, &td1, base.Add(2*time.Hour), 90)
	if got := f.mustCancel(t, class, planned); got.Status != "cancelled" || got.OpenedAt != nil || got.PlannedFor == nil {
		t.Errorf("cancelled planned session: %+v", got)
	}
	if err := f.owner.QueryRow(ctx, `SELECT meta::text FROM audit_log WHERE action = 'attendance.session_cancelled' AND meta->>'session' = $1`, planned.String()).Scan(&meta); err != nil ||
		!strings.Contains(meta, `"from": "planned"`) {
		t.Errorf("audit (planned): %s %v", meta, err)
	}

	// The bells: the whole class's active students for the open one, TD1's for
	// the planned one; never the professor or a pending member; never the reason.
	rows, err := f.owner.Query(ctx, `SELECT account_id, payload::text FROM notifications WHERE kind = $1 ORDER BY created_at, account_id`, notify.SessionCancelled)
	if err != nil {
		t.Fatal(err)
	}
	told := map[uuid.UUID]int{}
	for rows.Next() {
		var a uuid.UUID
		var p string
		if err := rows.Scan(&a, &p); err != nil {
			t.Fatal(err)
		}
		told[a]++
		noReason(t, "a notification", p)
		var keys map[string]any
		_ = json.Unmarshal([]byte(p), &keys)
		if len(keys) != 4 || keys["class"] != class.String() || keys["class_title"] != "L3" || keys["session"] == nil || keys["starts_at"] == nil {
			t.Errorf("payload: %s", p)
		}
	}
	rows.Close()
	if len(told) != 2 || told[a1] != 2 || told[a2] != 1 {
		t.Errorf("told %v, want Amina twice and Badr once", told)
	}
	if notify.Category(notify.SessionCancelled) != "" {
		t.Errorf("the cancel bell has an email category")
	}

	// The owner's list shows both with the reason; a student's read shows none.
	list := decode[struct{ Sessions []attendance.Session }](t, f.do("GET", sessionsPath(class), "", w.ProfA)).Sessions
	if len(list) != 2 || list[0].ID != open.ID || list[1].ID != planned || list[0].CancelReason == nil || *list[1].CancelReason != reason {
		t.Errorf("owner's list: %+v", list)
	}
	for _, path := range []string{"/app/me/classes/" + class.String() + "/attendance", "/app/me/classes/" + class.String() + "/justifications"} {
		rec := f.do("GET", path, "", s1c)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		noReason(t, path, rec.Body.String())
	}
	var cal []dbq.StudentCalendarSessionsRow
	if cal, err = dbq.New(f.owner).StudentCalendarSessions(ctx, dbq.StudentCalendarSessionsParams{OrgID: w.A.Org.ID, AccountID: a1, FromAt: base.Add(-time.Hour), ToAt: base.Add(5 * time.Hour)}); err != nil || len(cal) != 0 {
		t.Errorf("student calendar: %+v %v", cal, err)
	}
	// The student's export: her record of it, marked, never the reason.
	rec := f.do("GET", "/app/me/export", "", s1c)
	if rec.Code != http.StatusOK {
		t.Fatalf("export: %d", rec.Code)
	}
	z, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, zf := range z.File {
		r, _ := zf.Open()
		b, _ := io.ReadAll(r)
		files[zf.Name] = string(b)
		noReason(t, "export "+zf.Name, string(b))
	}
	var e datarights.Export
	if err := json.Unmarshal([]byte(files["data.json"]), &e); err != nil {
		t.Fatal(err)
	}
	if len(e.Attendance) != 1 || !e.Attendance[0].SessionCancelled || e.Attendance[0].Status != "present" ||
		!strings.HasSuffix(strings.SplitN(files["attendance.csv"], "\n", 2)[0], ",session_cancelled") || !strings.Contains(files["attendance.csv"], ",true") {
		t.Errorf("export attendance: %+v\n%s", e.Attendance, files["attendance.csv"])
	}
	if len(e.Notifications) != 2 {
		t.Errorf("export notifications: %+v", e.Notifications)
	}

	// Final: every action on a cancelled session is refused.
	sp := sessionsPath(class) + "/" + open.ID.String()
	for _, c := range []struct{ method, path, body string }{
		{"POST", sp + "/cancel", `{"reason":"encore"}`},
		{"PUT", sp, `{"minutes":30}`},
		{"POST", sp + "/open", ``},
		{"POST", sp + "/close", ``},
		{"DELETE", sp, ``},
		{"POST", sp + "/verify", ``},
		{"POST", sp + "/mark", fmt.Sprintf(`{"member_id":%q}`, s2)},
		{"PUT", sp + "/records/" + s2.String(), `{"status":"absent","reason":"x"}`},
	} {
		if rec := f.do(c.method, c.path, c.body, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "session_cancelled" {
			t.Errorf("%s %s: %d %s", c.method, c.path, rec.Code, rec.Body)
		}
	}
	if rec := f.checkIn(s1c, open.ID, "code", "000000"); rec.Code != http.StatusConflict || errCode(rec) != "session_cancelled" {
		t.Errorf("check-in: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", sessionsPath(class)+"/"+planned.String()+"/open", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "session_cancelled" {
		t.Errorf("open a cancelled planned session: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", sp+"/code", "", w.ProfA); rec.Code != http.StatusConflict {
		t.Errorf("code of a cancelled session: %d %s", rec.Code, rec.Body)
	}
	if st := f.sessionStatus(t, open.ID); st != "cancelled" {
		t.Errorf("status %s", st)
	}
}

func TestCancelRefusals(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	class, _, _ := f.class(t, 1, 0)
	base := f.clock.now()
	x := f.start(t, class, `{"minutes":30}`)
	for _, body := range []string{`{}`, `{"reason":""}`, `{"reason":"   "}`, `{"reason":null}`, fmt.Sprintf(`{"reason":%q}`, strings.Repeat("é", 501))} {
		if rec := f.cancel(class, x.ID, body); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_reason" {
			t.Errorf("%.30s: %d %s", body, rec.Code, rec.Body)
		}
	}
	if rec := f.cancel(class, x.ID, `{"reason":"x","other":1}`); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown field: %d", rec.Code)
	}
	ok := fmt.Sprintf(`{"reason":%q}`, strings.Repeat("é", 500))
	// Not the owner, a student, the admin, an impersonation.
	sp := sessionsPath(class) + "/" + x.ID.String() + "/cancel"
	if rec := f.do("POST", sp, ok, w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another org's professor: %d", rec.Code)
	}
	if rec := f.do("POST", sp, ok, w.StudentAC); rec.Code != http.StatusForbidden {
		t.Errorf("student: %d", rec.Code)
	}
	if rec := f.do("POST", sp, ok, w.AdminC); rec.Code != http.StatusForbidden {
		t.Errorf("admin: %d", rec.Code)
	}
	w.EnsureImpersonation(t)
	if rec := f.do("POST", sp, ok, w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", sessionsPath(class)+"/"+uuid.NewString()+"/cancel", ok, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("unknown session: %d", rec.Code)
	}
	// At its end: ended; a second before: cancelled (500 characters).
	f.clock.set(base.Add(30 * time.Minute))
	if rec := f.cancel(class, x.ID, ok); rec.Code != http.StatusConflict || errCode(rec) != "session_ended" {
		t.Errorf("at the end: %d %s", rec.Code, rec.Body)
	}
	f.clock.set(base.Add(30*time.Minute - time.Second))
	if rec := f.cancel(class, x.ID, ok); rec.Code != http.StatusOK {
		t.Errorf("a second before the end: %d %s", rec.Code, rec.Body)
	}
	// The sweeper past its end finds nothing to close.
	f.clock.set(base.Add(31 * time.Minute))
	if err := f.svc.CloseDue(ctx); err != nil {
		t.Fatal(err)
	}
	if st := f.sessionStatus(t, x.ID); st != "cancelled" || len(f.records(t, x.ID)) != 0 {
		t.Errorf("after the sweeper: %s %v", st, f.records(t, x.ID))
	}
	// A planned session whose time passed unopened, and a closed one.
	stale := f.plan(t, class, nil, base.Add(-2*time.Hour), 60)
	if rec := f.cancel(class, stale, ok); rec.Code != http.StatusConflict || errCode(rec) != "session_ended" {
		t.Errorf("stale planned: %d %s", rec.Code, rec.Body)
	}
	y := f.start(t, class, `{"minutes":30}`)
	if rec := f.do("POST", sessionsPath(class)+"/"+y.ID.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if rec := f.cancel(class, y.ID, ok); rec.Code != http.StatusConflict || errCode(rec) != "session_closed" {
		t.Errorf("closed: %d %s", rec.Code, rec.Body)
	}
	// An archived class.
	z := f.start(t, class, `{"minutes":30}`)
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET archived_at = now() WHERE id = $1`, class); err != nil {
		t.Fatal(err)
	}
	if rec := f.cancel(class, z.ID, ok); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived class: %d %s", rec.Code, rec.Body)
	}
}

// A cancel and a close at once (the professor's, the sweeper's): one wins.
func TestCancelRacesClose(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	class, _, _ := f.class(t, 2, 0)
	for range 5 {
		x := f.start(t, class, `{"minutes":30}`)
		var wg sync.WaitGroup
		var cancel, closed int
		wg.Add(2)
		go func() { defer wg.Done(); cancel = f.cancel(class, x.ID, `{"reason":"r"}`).Code }()
		go func() {
			defer wg.Done()
			closed = f.do("POST", sessionsPath(class)+"/"+x.ID.String()+"/close", "", f.world.ProfA).Code
		}()
		wg.Wait()
		st := f.sessionStatus(t, x.ID)
		absent := f.records(t, x.ID)["absent/auto_close"]
		switch {
		case cancel == http.StatusOK && closed == http.StatusConflict && st == "cancelled" && absent == 0:
		case closed == http.StatusOK && cancel == http.StatusConflict && st == "closed" && absent == 2:
		default:
			t.Fatalf("cancel %d, close %d, status %s, absent %d", cancel, closed, st, absent)
		}
	}
	// The sweeper's close racing a cancel at the last second.
	for range 3 {
		start := f.clock.now()
		x := f.start(t, class, `{"minutes":10}`)
		f.clock.set(start.Add(10*time.Minute - time.Second))
		var wg sync.WaitGroup
		var code int
		wg.Add(2)
		go func() { defer wg.Done(); code = f.cancel(class, x.ID, `{"reason":"r"}`).Code }()
		go func() {
			defer wg.Done()
			// The sweeper's own clock is past the end.
			if err := db.InTx(ctx, f.api, db.Scope{OrgID: f.world.A.Org.ID}, func(tx pgx.Tx) error {
				_, err := dbq.New(tx).CloseAttendanceSession(ctx, dbq.CloseAttendanceSessionParams{Now: start.Add(11 * time.Minute), ID: x.ID, OrgID: f.world.A.Org.ID, DueOnly: true})
				if err == pgx.ErrNoRows {
					return nil
				}
				return err
			}); err != nil {
				t.Error(err)
			}
		}()
		wg.Wait()
		st := f.sessionStatus(t, x.ID)
		if (code == http.StatusOK) != (st == "cancelled") || (code != http.StatusOK && st != "closed") {
			t.Fatalf("cancel %d, status %s", code, st)
		}
		f.clock.set(start.Add(15 * time.Minute))
	}
}

// labsHandler serves the labs routes on the fixture's database.
func (f fixture) labsHandler() http.Handler {
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, f.authn)
	labs.New(f.api).Routes(reg)
	return mux
}

// TestCancelCountsNowhere builds a class's history with two sessions
// cancelled while open (check-ins, a marked absence, a justification, a live
// lab), one cancelled while planned (a live lab), one closed and one planned,
// and checks every read the spec's table changes (each assertion marked
// "changed" fails on the queries before H-T01s) and those it keeps.
func TestCancelCountsNowhere(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	q := dbq.New(f.owner)
	org := w.A.Org.ID
	class, td1, _ := f.class(t, 0, 0)
	s1c, s1 := f.namedStudent(t, class, td1, "active", "Amina")
	s2c, s2 := f.namedStudent(t, class, uuid.Nil, "active", "Badr")
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET absence_limit = 2 WHERE id = $1`, class); err != nil {
		t.Fatal(err)
	}
	base := f.clock.now()

	// B: open, Amina checks in, Badr marked absent and justifies; cancelled.
	b := f.start(t, class, `{"minutes":60}`)
	f.checkInNow(t, s1c, class, b.ID)
	f.correctTo(t, class, b.ID, s2, "absent")
	rec := f.do("POST", "/app/me/classes/"+class.String()+"/justifications", fmt.Sprintf(`{"session_id":%q,"note":"Malade"}`, b.ID), s2c)
	if rec.Code != http.StatusCreated {
		t.Fatalf("justify: %d %s", rec.Code, rec.Body)
	}
	jid := decode[struct {
		Justification struct{ ID uuid.UUID } `json:"justification"`
	}](t, rec).Justification.ID
	f.clock.set(base.Add(5 * time.Minute))
	f.mustCancel(t, class, b.ID)

	// A: open, Amina checks in, closed (Badr absent).
	f.clock.set(base.Add(10 * time.Minute))
	a := f.start(t, class, `{"minutes":60}`)
	f.checkInNow(t, s1c, class, a.ID)
	f.clock.set(base.Add(15 * time.Minute))
	if rec := f.do("POST", sessionsPath(class)+"/"+a.ID.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}

	// E: open with a live lab and a help request, Amina checks in; cancelled.
	f.clock.set(base.Add(20 * time.Minute))
	e := f.start(t, class, `{"minutes":60}`)
	labE, labC, labD := db.NewID(), db.NewID(), db.NewID()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.owner.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO labs (id, org_id, class_id, kind, title, session_id, state) VALUES ($1, $2, $3, 'live', 'TP E', $4, 'open'), ($5, $2, $3, 'live', 'TP D', $4, 'draft')`, labE, org, class, e.ID, labD)
	f.checkInNow(t, s1c, class, e.ID)
	exec(`INSERT INTO lab_help_requests (id, org_id, class_id, lab_id, member_id) VALUES (gen_random_uuid(), $1, $2, $3, $4)`, org, class, labE, s1)
	f.clock.set(base.Add(25 * time.Minute))
	f.mustCancel(t, class, e.ID)

	// C: planned for TD1 with an open live lab; cancelled. D: planned.
	c := f.plan(t, class, &td1, base.Add(2*time.Hour), 60)
	exec(`INSERT INTO labs (id, org_id, class_id, kind, title, session_id, state) VALUES ($1, $2, $3, 'live', 'TP C', $4, 'open')`, labC, org, class, c)
	f.mustCancel(t, class, c)
	d := f.plan(t, class, nil, base.Add(3*time.Hour), 60)
	now := f.clock.now()

	// Grid and export (changed): A only.
	grid, err := q.GridSessions(ctx, dbq.GridSessionsParams{OrgID: org, ClassID: class, Lim: 50})
	if err != nil || len(grid) != 1 || grid[0].ID != a.ID {
		t.Errorf("grid columns: %+v %v", grid, err)
	} else {
		// The export is the grid: a student column, A, five totals.
		rec = f.do("GET", "/app/classes/"+class.String()+"/attendance/export?format=csv", "", w.ProfA)
		if lines := strings.Split(strings.TrimSpace(rec.Body.String()), "\n"); rec.Code != http.StatusOK || strings.Count(lines[0], ";") != 6 {
			t.Errorf("export: %d %q", rec.Code, lines[0])
		}
	}
	// Stats (closed only): Amina 1 present, Badr 1 absent.
	tot, err := q.StudentAttendanceTotals(ctx, dbq.StudentAttendanceTotalsParams{OrgID: org, ClassID: class})
	if err != nil || len(tot) != 2 || tot[0].Present != 1 || tot[0].Absent != 0 || tot[1].Absent != 1 || tot[1].Present != 0 {
		t.Errorf("stats: %+v %v", tot, err)
	}
	// Overview (changed): A is S1; the next session D is S2.
	ov, err := q.OverviewAttendance(ctx, dbq.OverviewAttendanceParams{OrgID: org, ClassID: class})
	if err != nil || len(ov) != 1 || ov[0].ID != a.ID || ov[0].Number != 1 {
		t.Errorf("overview chart: %+v %v", ov, err)
	}
	next, err := q.OverviewNextSession(ctx, dbq.OverviewNextSessionParams{OrgID: org, ClassID: class, Now: now})
	if err != nil || next.ID != d || next.Number != 2 {
		t.Errorf("next session: %+v %v", next, err)
	}
	// The member page (changed): Amina's record at A only.
	ma, err := q.MemberAttendance(ctx, dbq.MemberAttendanceParams{MemberID: s1, OrgID: org, ClassID: class})
	if err != nil || len(ma) != 1 || ma[0].SessionID != a.ID {
		t.Errorf("member attendance: %+v %v", ma, err)
	}
	// Early warning's activity (changed): A's time, not E's.
	act, err := q.RiskActivity(ctx, dbq.RiskActivityParams{ClassID: class, OrgID: org})
	if err != nil || len(act) != 1 || act[0].MemberID != s1 || !act[0].LastAt.Equal(*a.OpenedAt) {
		t.Errorf("risk activity: %+v %v (A at %v)", act, err, a.OpenedAt)
	}
	ra, err := q.RiskAttendance(ctx, dbq.RiskAttendanceParams{ClassID: class, OrgID: org})
	if err != nil || len(ra) != 2 {
		t.Errorf("risk attendance: %+v %v", ra, err)
	}
	// Engagement (changed): one present record, not three.
	ec, err := q.EngagementCounts(ctx, dbq.EngagementCountsParams{ClassID: class, OrgID: org, MemberID: &s1, PassMark: 10})
	if err != nil || len(ec) != 1 || ec[0].AttendancePresent != 1 {
		t.Errorf("engagement: %+v %v", ec, err)
	}
	bs, err := q.BadgeSessions(ctx, dbq.BadgeSessionsParams{ClassID: class, OrgID: org})
	if err != nil || len(bs) != 2 || bs[0].SessionID != a.ID || bs[1].SessionID != a.ID {
		t.Errorf("badge sessions: %+v %v", bs, err)
	}
	// Absences (closed only): Badr 1, a warning at a limit of 2, no limit alert.
	ac, err := q.AbsenceCounts(ctx, dbq.AbsenceCountsParams{OrgID: org, ClassID: class})
	if err != nil || len(ac) != 2 {
		t.Fatalf("absence counts: %+v %v", ac, err)
	}
	for _, x := range ac {
		if want := map[uuid.UUID]int32{s1: 0, s2: 1}[x.MemberID]; x.Absent != want {
			t.Errorf("absences of %s: %d, want %d", x.MemberID, x.Absent, want)
		}
	}
	alerts, err := q.ListAbsenceAlerts(ctx, dbq.ListAbsenceAlertsParams{ClassID: class, OrgID: org})
	if err != nil || len(alerts) != 1 || alerts[0].MemberID != s2 || alerts[0].Level != "warning" {
		t.Errorf("alerts: %+v %v", alerts, err)
	}
	// Justifications (changed): Badr's of B leaves both lists; deciding it and
	// a new one are refused.
	mj, err := q.MyJustifiableRecords(ctx, dbq.MyJustifiableRecordsParams{ClassID: class, OrgID: org, AccountID: f.accountOf(t, s2)})
	if err != nil || len(mj) != 1 || mj[0].SessionID != a.ID {
		t.Errorf("Badr's justifiable records: %+v %v", mj, err)
	}
	lj, err := q.ListJustifications(ctx, dbq.ListJustificationsParams{OrgID: org, ClassID: class})
	if err != nil || len(lj) != 0 {
		t.Errorf("the owner's justifications: %+v %v", lj, err)
	}
	if rec := f.do("POST", "/app/classes/"+class.String()+"/justifications/"+jid.String()+"/approve", `{}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "session_cancelled" {
		t.Errorf("decide: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", "/app/me/classes/"+class.String()+"/justifications", fmt.Sprintf(`{"session_id":%q,"note":"Encore"}`, b.ID), s2c); rec.Code != http.StatusConflict || errCode(rec) != "session_cancelled" {
		t.Errorf("justify a cancelled session: %d %s", rec.Code, rec.Body)
	}
	// Participation (changed): a mark cannot name B.
	if _, err := q.SessionOfClass(ctx, dbq.SessionOfClassParams{ID: b.ID, ClassID: class, OrgID: org}); err != pgx.ErrNoRows {
		t.Errorf("participation session: %v", err)
	}
	if _, err := q.SessionOfClass(ctx, dbq.SessionOfClassParams{ID: a.ID, ClassID: class, OrgID: org}); err != nil {
		t.Errorf("participation session A: %v", err)
	}
	// The admin home (changed): one session held.
	if act, err := q.AdminHomeActivity(ctx, base.Add(-time.Minute)); err != nil || act.SessionsWeek != 1 {
		t.Errorf("admin activity: %+v %v", act, err)
	}
	// The calendar: D only.
	cal, err := q.StudentCalendarSessions(ctx, dbq.StudentCalendarSessionsParams{OrgID: org, AccountID: f.accountOf(t, s1), FromAt: base.Add(-time.Hour), ToAt: base.Add(5 * time.Hour)})
	if err != nil || len(cal) != 1 || cal[0].ID != d {
		t.Errorf("calendar: %+v %v", cal, err)
	}
	// Past sessions: A only.
	past := decode[struct{ Sessions []attendance.Session }](t, f.do("GET", "/app/classes/"+class.String()+"/attendance/past", "", w.ProfA)).Sessions
	if len(past) != 1 || past[0].ID != a.ID {
		t.Errorf("past: %+v", past)
	}

	// Live labs: E's closed with its help request (audited by the system),
	// its draft kept; C's closed. Amina sees E's (changed: not C's).
	var stE, stC, stD, help string
	if err := f.owner.QueryRow(ctx, `SELECT (SELECT state FROM labs WHERE id = $1), (SELECT state FROM labs WHERE id = $2), (SELECT state FROM labs WHERE id = $3),
		(SELECT state || '/' || closed_reason FROM lab_help_requests WHERE lab_id = $1)`, labE, labC, labD).Scan(&stE, &stC, &stD, &help); err != nil ||
		stE != "closed" || stC != "closed" || stD != "draft" || help != "closed/lab_closed" {
		t.Errorf("labs: %s %s %s %s %v", stE, stC, stD, help, err)
	}
	var k int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'lab.closed' AND actor_id IS NULL AND meta->>'reason' = 'session_cancelled'`).Scan(&k); err != nil || k != 2 {
		t.Errorf("lab.closed audits: %d %v", k, err)
	}
	ml, err := q.MyLabs(ctx, dbq.MyLabsParams{AccountID: f.accountOf(t, s1), Now: now, ClassID: class, OrgID: org})
	if err != nil || len(ml) != 1 || ml[0].ID != labE {
		t.Errorf("Amina's labs: %+v %v", ml, err)
	}
	if bell, err := q.LabExtensionMember(ctx, dbq.LabExtensionMemberParams{MemberID: s1, LabID: labC, OrgID: org}); err != nil || bell.Bell {
		t.Errorf("C's lab bell: %+v %v", bell, err)
	}
	lh := f.labsHandler()
	labsPath := "/app/classes/" + class.String() + "/labs"
	if rec := f.req(lh, "POST", labsPath+"/"+labD.String()+"/open", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "session_cancelled" {
		t.Errorf("open a draft live lab of a cancelled session: %d %s", rec.Code, rec.Body)
	}
	if rec := f.req(lh, "POST", labsPath, fmt.Sprintf(`{"title":"TP","kind":"live","session_id":%q}`, c), w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "session_cancelled" {
		t.Errorf("a live lab on a cancelled session: %d %s", rec.Code, rec.Body)
	}
}

func (f fixture) req(h http.Handler, method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(h, method, path, body, c)
}


// A generated session cancelled stays cancelled through generation runs, a
// slot change and the prune; the list shows it until a day past its end.
func TestCancelTimetable(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	class, _, _ := f.class(t, 0, 0)
	f.clock.set(time.Date(2026, 11, 16, 7, 0, 0, 0, time.UTC))
	slot := f.createSlot(t, class, `{"weekday":1,"starts_local":"08:30","minutes":90}`).Slot
	var mon uuid.UUID
	for _, g := range f.generated(t, class) {
		if g.OccursOn == "2026-11-16" {
			mon = g.ID
		}
	}
	f.mustCancel(t, class, mon)
	occ := func() string {
		t.Helper()
		var out []string
		for _, g := range f.generated(t, class) {
			out = append(out, g.OccursOn+"/"+g.Status)
		}
		return strings.Join(out, " ")
	}
	if err := f.svc.GenerateTimetable(ctx); err != nil {
		t.Fatal(err)
	}
	f.putSlot(t, class, slot.ID, `{"starts_local":"09:00"}`)
	if got, want := occ(), "2026-11-16/cancelled 2026-11-23/planned"; got != want {
		t.Errorf("after a run and a slot change: %s, want %s", got, want)
	}
	var skips int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM timetable_skips WHERE slot_id = $1 AND occurs_on = '2026-11-16'`, slot.ID).Scan(&skips); err != nil || skips != 1 {
		t.Errorf("skip: %d %v", skips, err)
	}
	listed := func() bool {
		for _, s := range decode[struct{ Sessions []attendance.Session }](t, f.do("GET", sessionsPath(class), "", w.ProfA)).Sessions {
			if s.ID == mon {
				return s.Status == "cancelled"
			}
		}
		return false
	}
	// It ended at 10:00 on the 16th: listed until 10:00 on the 17th.
	f.clock.set(time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC))
	if !listed() {
		t.Errorf("not listed 23 h after its end")
	}
	f.clock.set(time.Date(2026, 11, 18, 11, 0, 0, 0, time.UTC))
	if err := f.svc.GenerateTimetable(ctx); err != nil {
		t.Fatal(err)
	}
	if listed() || !strings.HasPrefix(occ(), "2026-11-16/cancelled") {
		t.Errorf("after the prune: listed %v, %s", listed(), occ())
	}
	// Deleting the slot keeps the cancelled session (as a record).
	if rec := f.do("DELETE", slotsPath(class)+"/"+slot.ID.String(), "", w.ProfA); rec.Code != http.StatusOK && rec.Code != http.StatusNoContent {
		t.Fatalf("delete slot: %d %s", rec.Code, rec.Body)
	}
	if st := f.sessionStatus(t, mon); st != "cancelled" {
		t.Errorf("after the slot's delete: %s", st)
	}
}

// The plans of the queries H-T01s changed, as the application role, with
// another class's sessions and records outnumbering the class's: under custom
// and generic plans, every table is reached by an index (none read whole).
func TestCancelPlans(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	org := w.A.Org.ID
	target, _, members := f.class(t, 3, 0)
	noise, _, noiseMembers := f.class(t, 40, 0)
	now := f.clock.now()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.owner.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	secret := make([]byte, 32)
	ins := `INSERT INTO attendance_sessions (id, org_id, class_id, status, opened_at, ends_at, late_after_minutes, secret, created_by, closed_at, cancelled_at, cancelled_by, cancel_reason)
		SELECT gen_random_uuid(), $1, $2, CASE WHEN g %% 10 = 0 THEN 'cancelled' ELSE 'closed' END, $3::timestamptz - make_interval(mins => g * 90),
		       $3::timestamptz - make_interval(mins => g * 90) + interval '60 minutes', 10, $4, $5::uuid,
		       CASE WHEN g %% 10 = 0 THEN NULL ELSE $3::timestamptz - make_interval(mins => g * 90) + interval '60 minutes' END,
		       CASE WHEN g %% 10 = 0 THEN $3::timestamptz END, CASE WHEN g %% 10 = 0 THEN $5::uuid END, CASE WHEN g %% 10 = 0 THEN 'r' END
		FROM generate_series(1, %d) g`
	exec(fmt.Sprintf(ins, 3000), org, noise, now, secret, w.A.Professor.ID)
	exec(fmt.Sprintf(ins, 30), org, target, now, secret, w.A.Professor.ID)
	recs := `INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, source)
		SELECT s.id, m, $2, $1, 'present', 'manual' FROM attendance_sessions s, unnest($3::uuid[]) m WHERE s.class_id = $2`
	exec(recs, org, noise, noiseMembers)
	exec(recs, org, target, members)
	exec(`ANALYZE attendance_sessions`)
	exec(`ANALYZE attendance_records`)

	lit := func(typ, v string) string { return "'" + v + "'::" + typ }
	params := map[string]string{
		"org_id": lit("uuid", org.String()), "class_id": lit("uuid", target.String()), "group_id": "NULL::uuid", "lim": "51::integer",
		"stale_before": lit("timestamptz", now.Add(-24*time.Hour).Format(time.RFC3339)), "now": lit("timestamptz", now.Format(time.RFC3339)),
		"member_id": lit("uuid", members[0].String()), "optin_only": "NULL::boolean", "pass_mark": "10::float8",
	}
	for _, c := range []struct{ file, name string }{
		{"attendance.sql", "ListCurrentAttendanceSessions"}, {"attendance.sql", "GridSessions"},
		{"engagement.sql", "EngagementCounts"}, {"engagement.sql", "BadgeSessions"},
		{"member_details.sql", "MemberAttendance"}, {"overview.sql", "OverviewNextSession"}, {"overview.sql", "OverviewAttendance"},
		{"risk.sql", "RiskActivity"},
	} {
		sql, names := realQuery(t, c.file, c.name)
		var lits []string
		for _, n := range names {
			v, ok := params[n]
			if !ok {
				t.Fatalf("%s: unknown parameter %s", c.name, n)
			}
			lits = append(lits, v)
		}
		for _, mode := range []string{"force_custom_plan", "force_generic_plan"} {
			// Sequential scans discouraged (as internal/risk's plan test): a
			// table with no index path for the class would still be scanned.
			p := f.explainAsApp(t, org, mode+"; SET LOCAL enable_seqscan = off", sql, lits)
			if strings.Contains(p, "Seq Scan on attendance_sessions") || strings.Contains(p, "Seq Scan on attendance_records") {
				t.Errorf("%s %s: a sequential scan:\n%s", c.name, mode, p)
			}
		}
	}
}

