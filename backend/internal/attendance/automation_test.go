package attendance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/attendance"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
)

// UX5-T01s: auto-open of planned sessions, the "to verify" flag and its
// confirmation. Spec: docs/specs/attendance.md ("Automation (UX5-T01s)").

// plan inserts a planned session of org A's class (group nil: the whole
// class) starting at start, as a generated or hand-planned one would be.
func (f fixture) plan(t *testing.T, class uuid.UUID, group *uuid.UUID, start time.Time, minutes int) uuid.UUID {
	t.Helper()
	id := db.NewID()
	if _, err := f.owner.Exec(context.Background(), `INSERT INTO attendance_sessions
		(id, org_id, class_id, group_id, status, planned_for, ends_at, late_after_minutes, secret, created_by)
		VALUES ($1, $2, $3, $4, 'planned', $5, $6, 10, $7, $8)`,
		id, f.world.A.Org.ID, class, group, start, start.Add(time.Duration(minutes)*time.Minute), make([]byte, 32), f.world.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	return id
}

func (f fixture) autoOpen(t *testing.T, class uuid.UUID, on bool) {
	t.Helper()
	rec := f.do("PUT", "/app/classes/"+class.String()+"/attendance-settings", fmt.Sprintf(`{"attendance_auto_open":%v}`, on), f.world.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("attendance-settings: %d %s", rec.Code, rec.Body)
	}
}

type sessionState struct {
	Status                          string
	OpenedAt, PlannedFor            *time.Time
	EndsAt                          time.Time
	ClosedBy                        *uuid.UUID
	AutoOpened, ToVerifyAt, Verfied bool
}

func (f fixture) state(t *testing.T, id uuid.UUID) (x sessionState) {
	t.Helper()
	err := f.owner.QueryRow(context.Background(), `SELECT status, opened_at, planned_for, ends_at, closed_by, auto_opened_at IS NOT NULL,
		to_verify_at IS NOT NULL, verified_at IS NOT NULL FROM attendance_sessions WHERE id = $1`, id).
		Scan(&x.Status, &x.OpenedAt, &x.PlannedFor, &x.EndsAt, &x.ClosedBy, &x.AutoOpened, &x.ToVerifyAt, &x.Verfied)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// autoAudits counts the audits of the system's opens.
func (f fixture) autoAudits(t *testing.T) (n int) {
	t.Helper()
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = 'attendance.session_opened'
		AND actor_id IS NULL AND meta->>'auto' = 'true'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (f fixture) sweepOpen(t *testing.T) {
	t.Helper()
	if err := f.svc.AutoOpenDue(context.Background()); err != nil {
		t.Fatal(err)
	}
}

type pastAnswer struct {
	Sessions      []attendance.Session `json:"sessions"`
	ToVerifyCount int                  `json:"to_verify_count"`
}

func (f fixture) past(t *testing.T, class uuid.UUID, query string) pastAnswer {
	t.Helper()
	rec := f.do("GET", "/app/classes/"+class.String()+"/attendance/past"+query, "", f.world.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("past%s: %d %s", query, rec.Code, rec.Body)
	}
	return decode[pastAnswer](t, rec)
}

func (f fixture) listed(t *testing.T, class, id uuid.UUID) attendance.Session {
	t.Helper()
	for _, x := range decode[struct{ Sessions []attendance.Session }](t, f.do("GET", sessionsPath(class), "", f.world.ProfA)).Sessions {
		if x.ID == id {
			return x
		}
	}
	t.Fatalf("session %s not listed", id)
	return attendance.Session{}
}

// TestAutoOpen: a planned session of a switched-on class opens at its start
// and not before, keeps its end, is audited by the system (and not flagged
// "to verify" by itself), opens once; a switched-off class, a session that already ended and a future one
// stay planned.
func TestAutoOpen(t *testing.T) {
	f := newFixture(t)
	base := f.clock.now()
	on, _, _ := f.class(t, 2, 0)
	off, _, _ := f.class(t, 2, 0)
	f.autoOpen(t, on, true)
	now := f.plan(t, on, nil, base.Add(10*time.Minute), 60)
	future := f.plan(t, on, nil, base.Add(2*time.Hour), 60)
	ended := f.plan(t, on, nil, base.Add(-2*time.Hour), 60)
	switchedOff := f.plan(t, off, nil, base.Add(10*time.Minute), 60)

	f.clock.set(base.Add(10*time.Minute - time.Second))
	f.sweepOpen(t)
	if s := f.state(t, now); s.Status != "planned" {
		t.Fatalf("opened before its start: %+v", s)
	}
	events := f.events(t, on)
	f.clock.set(base.Add(10 * time.Minute))
	f.sweepOpen(t)
	s := f.state(t, now)
	if s.Status != "open" || !s.OpenedAt.Equal(base.Add(10*time.Minute)) || !s.EndsAt.Equal(base.Add(70*time.Minute)) || !s.AutoOpened || s.ToVerifyAt || s.Verfied {
		t.Fatalf("auto-opened: %+v", s)
	}
	for name, id := range map[string]uuid.UUID{"future": future, "ended": ended, "switched off": switchedOff} {
		if s := f.state(t, id); s.Status != "planned" || s.AutoOpened {
			t.Errorf("%s: %+v", name, s)
		}
	}
	if n := f.events(t, on) - events; n != 1 {
		t.Errorf("%d class events, want 1", n)
	}
	if n := f.autoAudits(t); n != 1 {
		t.Errorf("%d system audits, want 1", n)
	}
	live := f.listed(t, on, now)
	if live.Status != "open" || !live.AutoOpened || live.ToVerify {
		t.Errorf("list: %+v", live)
	}
	// Never twice; the stale session is never opened later either.
	f.sweepOpen(t)
	f.clock.set(base.Add(30 * time.Minute))
	f.sweepOpen(t)
	if n := f.autoAudits(t); n != 1 {
		t.Errorf("%d system audits after more runs, want 1", n)
	}
	if s := f.state(t, ended); s.Status != "planned" {
		t.Errorf("an ended session opened: %+v", s)
	}
	// Switching on later opens a session whose time has come, until its end.
	f.autoOpen(t, off, true)
	f.sweepOpen(t)
	if s := f.state(t, switchedOff); s.Status != "open" || !s.AutoOpened {
		t.Errorf("after the switch: %+v", s)
	}
}

// TestAutoOpenMidSlot: a prompt open counts as opened at the planned start;
// a switch turned on mid-slot opens it as of now, so a check-in right after is
// not late.
func TestAutoOpenMidSlot(t *testing.T) {
	f := newFixture(t)
	base := f.clock.now()
	class, _, _ := f.class(t, 0, 0)
	st, _ := f.student(t, class, uuid.Nil, "active")
	planned := f.plan(t, class, nil, base.Add(10*time.Minute), 60) // late window: 10 minutes
	f.clock.set(base.Add(40 * time.Minute))
	f.autoOpen(t, class, true) // switched on 30 minutes into the slot
	f.sweepOpen(t)
	s := f.state(t, planned)
	if s.Status != "open" || !s.OpenedAt.Equal(base.Add(40*time.Minute)) || !s.EndsAt.Equal(base.Add(70*time.Minute)) {
		t.Fatalf("mid-slot open: %+v", s)
	}
	f.clock.set(base.Add(41 * time.Minute))
	rec := f.checkIn(st, planned, "code", f.code(t, class, planned).Code.Code)
	if got := decode[checkInResp](t, rec).CheckIn; rec.Code != http.StatusOK || got.Status != "present" {
		t.Errorf("a check-in right after a mid-slot open: %d %s", rec.Code, rec.Body)
	}

	prompt := f.plan(t, class, nil, base.Add(100*time.Minute), 30)
	f.clock.set(base.Add(100*time.Minute + 30*time.Second))
	// The first session is long over (the sweeper closes it); the prompt one opens at its start.
	if err := f.svc.CloseDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.sweepOpen(t)
	if s := f.state(t, prompt); s.Status != "open" || !s.OpenedAt.Equal(base.Add(100*time.Minute)) {
		t.Errorf("prompt open: %+v", s)
	}
}

// TestAutoOpenReadOnly: an archived class or org, a deactivated owner or
// membership never auto-opens; writable again, it does at the next run.
func TestAutoOpenReadOnly(t *testing.T) {
	f := newFixture(t)
	base := f.clock.now()
	for _, tc := range []struct{ name, set, reset string }{
		{"class archived", `UPDATE classes SET archived_at = now() WHERE id = $1`, `UPDATE classes SET archived_at = NULL WHERE id = $1`},
		{"org archived", `UPDATE orgs SET archived_at = now() WHERE id = (SELECT org_id FROM classes WHERE id = $1)`,
			`UPDATE orgs SET archived_at = NULL WHERE id = (SELECT org_id FROM classes WHERE id = $1)`},
		{"owner deactivated", `UPDATE accounts SET status = 'disabled' WHERE id = (SELECT owner_id FROM classes WHERE id = $1)`,
			`UPDATE accounts SET status = 'active' WHERE id = (SELECT owner_id FROM classes WHERE id = $1)`},
		{"membership disabled", `UPDATE org_memberships SET status = 'disabled' WHERE professor_id = (SELECT owner_id FROM classes WHERE id = $1)`,
			`UPDATE org_memberships SET status = 'active' WHERE professor_id = (SELECT owner_id FROM classes WHERE id = $1)`},
	} {
		class, _, _ := f.class(t, 1, 0)
		f.autoOpen(t, class, true)
		id := f.plan(t, class, nil, base.Add(10*time.Minute), 60)
		f.clock.set(base.Add(10 * time.Minute))
		if _, err := f.owner.Exec(context.Background(), tc.set, class); err != nil {
			t.Fatal(err)
		}
		f.sweepOpen(t)
		if s := f.state(t, id); s.Status != "planned" {
			t.Errorf("%s: opened: %+v", tc.name, s)
		}
		if _, err := f.owner.Exec(context.Background(), tc.reset, class); err != nil {
			t.Fatal(err)
		}
		f.sweepOpen(t)
		if s := f.state(t, id); s.Status != "open" || !s.AutoOpened {
			t.Errorf("%s: writable again: %+v", tc.name, s)
		}
	}
}

// TestAutoOpenRaces: a manual open, a delete, the switch turned off or an
// archive between the sweeper's batch and a session's transaction win cleanly;
// a group already running a session is never opened over.
func TestAutoOpenRaces(t *testing.T) {
	f := newFixture(t)
	w := f.world
	base := f.clock.now()
	start := base.Add(10 * time.Minute)
	mk := func() (uuid.UUID, uuid.UUID) {
		class, _, _ := f.class(t, 1, 0)
		f.autoOpen(t, class, true)
		return class, f.plan(t, class, nil, start, 60)
	}
	manualC, manual := mk()
	deleteC, deleted := mk()
	offC, switched := mk()
	archC, archived := mk()
	f.clock.set(start)
	racers := map[uuid.UUID]func(){
		manual: func() {
			if rec := f.do("POST", sessionsPath(manualC)+"/"+manual.String()+"/open", "", w.ProfA); rec.Code != http.StatusOK {
				t.Errorf("manual open: %d %s", rec.Code, rec.Body)
			}
		},
		deleted: func() {
			if rec := f.do("DELETE", sessionsPath(deleteC)+"/"+deleted.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
				t.Errorf("delete: %d %s", rec.Code, rec.Body)
			}
		},
		switched: func() { f.autoOpen(t, offC, false) },
		archived: func() {
			if rec := f.do("POST", "/app/classes/"+archC.String()+"/archive", "", w.ProfA); rec.Code != http.StatusOK {
				t.Errorf("archive: %d %s", rec.Code, rec.Body)
			}
		},
	}
	f.svc.SetBeforeAutoOpen(func(id uuid.UUID) {
		if r, ok := racers[id]; ok {
			r()
		}
	})
	f.sweepOpen(t)
	if s := f.state(t, manual); s.Status != "open" || s.AutoOpened || s.ToVerifyAt {
		t.Errorf("manual open lost the race: %+v", s)
	}
	if n := f.auditsIn(t, "attendance.session_opened", w.A.Org.ID); n != 1 {
		t.Errorf("%d open audits, want the manual one only", n)
	}
	var gone int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM attendance_sessions WHERE id = $1`, deleted).Scan(&gone); err != nil || gone != 0 {
		t.Errorf("a deleted session came back: %d %v", gone, err)
	}
	for name, id := range map[string]uuid.UUID{"switched off": switched, "archived": archived} {
		if s := f.state(t, id); s.Status != "planned" {
			t.Errorf("%s: %+v", name, s)
		}
	}
	if n := f.autoAudits(t); n != 0 {
		t.Errorf("%d system audits, want 0", n)
	}
	f.svc.SetBeforeAutoOpen(nil)

	// A group running a session keeps it; two due sessions of a group open one.
	class, td1, _ := f.class(t, 2, 2)
	f.autoOpen(t, class, true)
	running := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	blocked := f.plan(t, class, &td1, start, 60)
	f.sweepOpen(t)
	if s := f.state(t, blocked); s.Status != "planned" {
		t.Errorf("opened over a running session: %+v", s)
	}
	f.clock.set(running.EndsAt.Add(time.Minute)) // the sweeper closes it
	if err := f.svc.CloseDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	class2, td2, _ := f.class(t, 1, 1)
	f.autoOpen(t, class2, true)
	f.clock.set(start)
	a, b := f.plan(t, class2, &td2, start, 60), f.plan(t, class2, &td2, start, 60)
	f.sweepOpen(t)
	open := 0
	for _, id := range []uuid.UUID{a, b} {
		if f.state(t, id).Status == "open" {
			open++
		}
	}
	if open != 1 {
		t.Errorf("%d of two due sessions of one group open, want 1", open)
	}
}

// TestToVerifyLifecycle: a session is to verify when the sweeper closed it
// (writable class) with nobody checked in: a professor's close, a check-in,
// and an auto-open by itself never flag it; the verify route, an idempotent
// repeat, a correction clear it; the past filter, the count, the grid, the
// list and the live roster carry the flag.
func TestToVerifyLifecycle(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	base := f.clock.now()
	class, _, members := f.class(t, 2, 0)
	f.autoOpen(t, class, true)
	came, _ := f.student(t, class, uuid.Nil, "active")

	// 1. Hand-made, closed by the professor: never flagged.
	hand := f.start(t, class, `{"minutes":60}`)
	if rec := f.do("POST", sessionsPath(class)+"/"+hand.ID.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK || decode[one](t, rec).Session.ToVerify {
		t.Fatalf("close by hand: %d %s", rec.Code, rec.Body)
	}
	// 2. Hand-made, nobody checked in, closed by the sweeper (the professor forgot): flagged.
	forgot := f.start(t, class, `{"minutes":60}`)
	f.clock.set(base.Add(61 * time.Minute))
	if err := f.svc.CloseDue(ctx); err != nil {
		t.Fatal(err)
	}
	// 3. Auto-opened, one check-in, closed by the sweeper: not flagged.
	start := base.Add(70 * time.Minute)
	withCheckIn := f.plan(t, class, nil, start, 20)
	f.clock.set(start)
	f.sweepOpen(t)
	if s := f.state(t, withCheckIn); s.Status != "open" || !s.AutoOpened || s.ToVerifyAt {
		t.Fatalf("auto-opened: %+v", s)
	}
	f.clock.set(start.Add(time.Minute))
	if rec := f.checkIn(came, withCheckIn, "code", f.code(t, class, withCheckIn).Code.Code); rec.Code != http.StatusOK {
		t.Fatalf("check-in: %d %s", rec.Code, rec.Body)
	}
	f.clock.set(start.Add(21 * time.Minute))
	if err := f.svc.CloseDue(ctx); err != nil {
		t.Fatal(err)
	}
	// 4. Auto-opened, nobody checked in, closed by the sweeper: flagged.
	start2 := base.Add(100 * time.Minute)
	auto := f.plan(t, class, nil, start2, 20)
	f.clock.set(start2)
	f.sweepOpen(t)
	f.clock.set(start2.Add(21 * time.Minute))
	if err := f.svc.CloseDue(ctx); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]struct {
		id   uuid.UUID
		flag bool
	}{"forgot": {forgot.ID, true}, "auto": {auto, true}, "with check-in": {withCheckIn, false}, "hand": {hand.ID, false}} {
		if s := f.state(t, want.id); s.Status != "closed" || s.ToVerifyAt != want.flag || s.Verfied {
			t.Errorf("%s: %+v", name, s)
		}
	}
	if s := f.state(t, forgot.ID); s.ClosedBy != nil {
		t.Errorf("forgot closed by %v", s.ClosedBy)
	}
	if r := f.records(t, auto); r["absent/auto_close"] != len(members)+1 {
		t.Errorf("auto records: %v", r)
	}
	all := f.past(t, class, "")
	if len(all.Sessions) != 4 || all.ToVerifyCount != 2 {
		t.Fatalf("past: %d sessions, count %d", len(all.Sessions), all.ToVerifyCount)
	}
	flagged := f.past(t, class, "?to_verify=true")
	if len(flagged.Sessions) != 2 || flagged.ToVerifyCount != 2 {
		t.Fatalf("filter: %+v", flagged)
	}
	for _, x := range flagged.Sessions {
		if (x.ID != forgot.ID && x.ID != auto) || !x.ToVerify {
			t.Errorf("filter shows %+v", x)
		}
		if x.ID == auto && !x.AutoOpened {
			t.Errorf("auto_opened missing: %+v", x)
		}
	}
	for _, x := range all.Sessions {
		if (x.ID == hand.ID || x.ID == withCheckIn) && x.ToVerify {
			t.Errorf("flagged: %+v", x)
		}
	}
	if rec := f.do("GET", "/app/classes/"+class.String()+"/attendance/past?to_verify=maybe", "", w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_to_verify" {
		t.Errorf("bad filter: %d %s", rec.Code, rec.Body)
	}
	g := decode[struct{ Sessions []attendance.GridSession }](t, f.do("GET", "/app/classes/"+class.String()+"/attendance/grid", "", w.ProfA))
	if len(g.Sessions) != 4 {
		t.Errorf("grid: %+v", g.Sessions)
	}
	for _, c := range g.Sessions {
		if (c.ID == auto && (!c.ToVerify || !c.AutoOpened)) || (c.ID == withCheckIn && (c.ToVerify || !c.AutoOpened)) || (c.ID == hand.ID && c.ToVerify) {
			t.Errorf("grid column: %+v", c)
		}
	}
	// The live roster carries the flags.
	ws := f.socket(t, srv, w.ProfA)
	var roster attendance.Roster
	if err := json.Unmarshal(askRoster(t, ws, auto).Data, &roster); err != nil {
		t.Fatal(err)
	}
	if roster.Status != "closed" || !roster.ToVerify || !roster.AutoOpened {
		t.Errorf("roster of the flagged session: %+v", roster)
	}
	roster = attendance.Roster{}
	if err := json.Unmarshal(askRoster(t, ws, withCheckIn).Data, &roster); err != nil {
		t.Fatal(err)
	}
	if roster.ToVerify || !roster.AutoOpened {
		t.Errorf("roster of the unflagged session: %+v", roster)
	}

	// Verify: 200, audited once, idempotent; leaves the filter.
	vp := sessionsPath(class) + "/" + auto.String() + "/verify"
	rec := f.do("POST", vp, "", w.ProfA)
	if v := decode[one](t, rec).Session; rec.Code != http.StatusOK || v.ToVerify || !v.AutoOpened {
		t.Fatalf("verify: %d %s", rec.Code, rec.Body)
	}
	events := f.events(t, class)
	if rec := f.do("POST", vp, "", w.ProfA); rec.Code != http.StatusOK || decode[one](t, rec).Session.ToVerify {
		t.Errorf("verify again: %d %s", rec.Code, rec.Body)
	}
	if n := f.audits(t, "attendance.session_verified"); n != 1 {
		t.Errorf("%d verify audits, want 1", n)
	}
	if f.events(t, class) != events {
		t.Error("an idempotent verify emitted")
	}
	if p := f.past(t, class, "?to_verify=true"); len(p.Sessions) != 1 || p.Sessions[0].ID != forgot.ID || p.ToVerifyCount != 1 {
		t.Errorf("after verify: %+v", p)
	}
	// An unflagged session: verify is a no-op 200.
	if rec := f.do("POST", sessionsPath(class)+"/"+hand.ID.String()+"/verify", "", w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("verify an unflagged session: %d", rec.Code)
	}
	// A planned session has nothing to verify.
	planned := f.plan(t, class, nil, start.Add(24*time.Hour), 60)
	if rec := f.do("POST", sessionsPath(class)+"/"+planned.String()+"/verify", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "session_not_open" {
		t.Errorf("verify planned: %d %s", rec.Code, rec.Body)
	}

	// A correction confirms a flagged closed session.
	if rec := f.correct(class, forgot.ID, members[0], `{"status":"excused","reason":"certificat"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("correct: %d %s", rec.Code, rec.Body)
	}
	if s := f.state(t, forgot.ID); !s.Verfied {
		t.Errorf("a correction did not verify: %+v", s)
	}
	if p := f.past(t, class, "?to_verify=true"); len(p.Sessions) != 0 || p.ToVerifyCount != 0 {
		t.Errorf("after correction: %+v", p)
	}
}

// TestToVerifyRules: a mark counts as a check-in; excused and absent records
// do not; a professor's close of an auto-opened empty session is not flagged;
// a session closed by the sweeper in a read-only class (archived at the end, or
// closed at once) is never flagged, since nothing could clear it.
func TestToVerifyRules(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	base := f.clock.now()
	class, _, members := f.class(t, 3, 0)
	f.autoOpen(t, class, true)
	open := func(at time.Time) uuid.UUID {
		id := f.plan(t, class, nil, at, 20)
		f.clock.set(at)
		f.sweepOpen(t)
		if s := f.state(t, id); s.Status != "open" || s.ToVerifyAt {
			t.Fatalf("auto-open: %+v", s)
		}
		return id
	}
	sweepClose := func(at time.Time) {
		t.Helper()
		f.clock.set(at)
		if err := f.svc.CloseDue(ctx); err != nil {
			t.Fatal(err)
		}
	}

	byMark := open(base.Add(10 * time.Minute))
	rec := f.do("POST", sessionsPath(class)+"/"+byMark.String()+"/mark", fmt.Sprintf(`{"member_id":%q}`, members[0]), w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("mark: %d %s", rec.Code, rec.Body)
	}
	sweepClose(base.Add(31 * time.Minute))
	if s := f.state(t, byMark); s.Status != "closed" || s.ToVerifyAt {
		t.Errorf("a mark is a check-in: %+v", s)
	}

	excused := open(base.Add(40 * time.Minute))
	if rec := f.correct(class, excused, members[0], `{"status":"excused","reason":"certificat"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("excuse: %d %s", rec.Code, rec.Body)
	}
	sweepClose(base.Add(61 * time.Minute))
	if s := f.state(t, excused); !s.ToVerifyAt || s.Verfied {
		t.Errorf("excused only is nobody checked in: %+v", s)
	}

	byClose := open(base.Add(70 * time.Minute))
	if rec := f.do("POST", sessionsPath(class)+"/"+byClose.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK || decode[one](t, rec).Session.ToVerify {
		t.Fatalf("close by hand: %d %s", rec.Code, rec.Body)
	}
	if s := f.state(t, byClose); s.ToVerifyAt || s.ClosedBy == nil {
		t.Errorf("close by hand: %+v", s)
	}

	// Verify while open: nothing to confirm, no change.
	live := open(base.Add(100 * time.Minute))
	if rec := f.do("POST", sessionsPath(class)+"/"+live.String()+"/verify", "", w.ProfA); rec.Code != http.StatusOK || decode[one](t, rec).Session.ToVerify {
		t.Fatalf("verify while open: %d %s", rec.Code, rec.Body)
	}
	if s := f.state(t, live); s.Verfied {
		t.Errorf("verified an unflagged session: %+v", s)
	}
	// Archived before its end: the read-only close does not flag it.
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET archived_at = now() WHERE id = $1`, class); err != nil {
		t.Fatal(err)
	}
	sweepClose(base.Add(105 * time.Minute))
	if s := f.state(t, live); s.Status != "closed" || s.ClosedBy != nil || s.ToVerifyAt {
		t.Errorf("read-only close: %+v", s)
	}
	// A due session of a class archived since its start: also not flagged.
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET archived_at = NULL WHERE id = $1`, class); err != nil {
		t.Fatal(err)
	}
	due := f.start(t, class, `{"minutes":10}`)
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET archived_at = now() WHERE id = $1`, class); err != nil {
		t.Fatal(err)
	}
	sweepClose(due.EndsAt.Add(time.Minute))
	if s := f.state(t, due.ID); s.Status != "closed" || s.ToVerifyAt {
		t.Errorf("due session of a read-only class: %+v", s)
	}
}

// TestVerifyAccess: the owner only; another org's professor 404, a student
// 403, impersonation refused, a read-only class 409.
func TestVerifyAccess(t *testing.T) {
	f := newFixture(t)
	w := f.world
	base := f.clock.now()
	class, _, _ := f.class(t, 1, 0)
	f.autoOpen(t, class, true)
	id := f.plan(t, class, nil, base.Add(time.Minute), 60)
	f.clock.set(base.Add(time.Minute))
	f.sweepOpen(t)
	f.clock.set(base.Add(62 * time.Minute))
	if err := f.svc.CloseDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := f.state(t, id); !s.ToVerifyAt {
		t.Fatalf("not flagged: %+v", s)
	}
	path := sessionsPath(class) + "/" + id.String() + "/verify"
	cases := []authztest.IDORCase{
		{Name: "verify", Method: "POST", Path: path},
		{Name: "settings", Method: "PUT", Path: "/app/classes/" + class.String() + "/attendance-settings", Body: `{"attendance_auto_open":false}`},
	}
	authztest.RunIDOR(t, f.h, w.ProfB, cases)
	authztest.RunIDOR(t, f.h, w.StudentAC, cases)
	authztest.RunIDOR(t, f.h, w.AdminC, cases)
	if s := f.state(t, id); s.Verfied {
		t.Error("an attacker verified the session")
	}
	// Another professor of the same org: not the owner.
	other := f.otherProfessor(t)
	if rec := f.do("POST", path, "", other); rec.Code != http.StatusNotFound {
		t.Errorf("another professor: %d %s", rec.Code, rec.Body)
	}
	// Through another class of the owner.
	otherClass, _, _ := f.class(t, 0, 0)
	if rec := f.do("POST", sessionsPath(otherClass)+"/"+id.String()+"/verify", "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("through another class: %d", rec.Code)
	}
	w.EnsureImpersonation(t)
	if rec := f.do("POST", path, "", w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation: %d %s", rec.Code, rec.Body)
	}
	if s := f.state(t, id); s.Verfied {
		t.Error("impersonation verified the session")
	}
	if rec := f.do("POST", "/app/classes/"+class.String()+"/archive", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("archive: %d", rec.Code)
	}
	if rec := f.do("POST", path, "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived: %d %s", rec.Code, rec.Body)
	}
}

// TestAttendanceSettings: the switch is off by default, set by the owner
// (audited, an unchanged save writes nothing), returned by the class read.
func TestAttendanceSettings(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class, _, _ := f.class(t, 0, 0)
	ep := "/app/classes/" + class.String() + "/attendance-settings"
	get := func() classes.View {
		return decode[struct{ Class classes.View }](t, f.do("GET", "/app/classes/"+class.String(), "", w.ProfA)).Class
	}
	if get().AttendanceAutoOpen {
		t.Fatal("on by default")
	}
	rec := f.do("PUT", ep, `{"attendance_auto_open":true}`, w.ProfA)
	if v := decode[struct{ Class classes.View }](t, rec).Class; rec.Code != http.StatusOK || !v.AttendanceAutoOpen || !get().AttendanceAutoOpen {
		t.Fatalf("on: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", ep, `{"attendance_auto_open":true}`, w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("unchanged: %d", rec.Code)
	}
	if n := f.audits(t, "class.attendance_settings_changed"); n != 1 {
		t.Errorf("%d audits after an unchanged save, want 1", n)
	}
	for b, code := range map[string]string{`{}`: "invalid_settings", `{"attendance_auto_open":null}`: "invalid_settings",
		`{"attendance_auto_open":"yes"}`: "invalid_settings", `{"nope":true}`: "bad_request", `[]`: "bad_request"} {
		if rec := f.do("PUT", ep, b, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != code {
			t.Errorf("%s: %d %s, want %s", b, rec.Code, rec.Body, code)
		}
	}
	if rec := f.do("PUT", "/app/classes/"+class.String(), `{"attendance_auto_open":false}`, w.ProfA); rec.Code != http.StatusBadRequest {
		t.Errorf("through the class settings: %d", rec.Code)
	}
	f.autoOpen(t, class, false)
	if get().AttendanceAutoOpen || f.audits(t, "class.attendance_settings_changed") != 2 {
		t.Error("off")
	}
	if rec := f.do("PUT", ep, `{"attendance_auto_open":true}`, w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", "/app/classes/"+class.String()+"/archive", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("archive: %d", rec.Code)
	}
	if rec := f.do("PUT", ep, `{"attendance_auto_open":true}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived: %d %s", rec.Code, rec.Body)
	}
}
