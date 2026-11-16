package attendance_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/attendance"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
)

func slotsPath(class uuid.UUID) string {
	return "/app/classes/" + class.String() + "/timetable/slots"
}

type slotAnswer struct {
	Slot    attendance.Slot `json:"slot"`
	Created int             `json:"created"`
	Removed int             `json:"removed"`
}

func (f fixture) createSlot(t *testing.T, class uuid.UUID, body string) slotAnswer {
	t.Helper()
	rec := f.do("POST", slotsPath(class), body, f.world.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create slot %s: %d %s", body, rec.Code, rec.Body)
	}
	return decode[slotAnswer](t, rec)
}

func (f fixture) putSlot(t *testing.T, class, slot uuid.UUID, body string) slotAnswer {
	t.Helper()
	rec := f.do("PUT", slotsPath(class)+"/"+slot.String(), body, f.world.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("update slot %s: %d %s", body, rec.Code, rec.Body)
	}
	return decode[slotAnswer](t, rec)
}

// genSession is a session of the class with a slot (or that had one).
type genSession struct {
	ID         uuid.UUID
	SlotID     *uuid.UUID
	OccursOn   string
	Status     string
	PlannedFor time.Time
	EndsAt     time.Time
	GroupID    *uuid.UUID
	Late       int32
}

// generated lists the class's sessions that remember an occurrence, by
// start.
func (f fixture) generated(t *testing.T, class uuid.UUID) []genSession {
	t.Helper()
	rows, err := f.owner.Query(context.Background(), `SELECT id, slot_id, occurs_on::text, status, coalesce(planned_for, opened_at), ends_at, group_id, late_after_minutes
		FROM attendance_sessions WHERE class_id = $1 AND occurs_on IS NOT NULL ORDER BY coalesce(planned_for, opened_at), id`, class)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []genSession
	for rows.Next() {
		var g genSession
		if err := rows.Scan(&g.ID, &g.SlotID, &g.OccursOn, &g.Status, &g.PlannedFor, &g.EndsAt, &g.GroupID, &g.Late); err != nil {
			t.Fatal(err)
		}
		out = append(out, g)
	}
	return out
}

func occurrences(gs []genSession) string {
	var b []string
	for _, g := range gs {
		b = append(b, g.OccursOn+"@"+g.PlannedFor.UTC().Format("15:04")+"/"+g.Status)
	}
	return strings.Join(b, " ")
}

func (f fixture) count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (f fixture) sweepTimetable(t *testing.T) {
	t.Helper()
	if err := f.svc.GenerateTimetable(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// TestTimetableJourney (M7-T06 accept): two slots create two weeks of
// planned sessions once, in the org's zone (Casablanca, UTC+0 for good
// since 2026-09-20); the sweeper and concurrent runs create nothing more;
// a deleted generated session is not recreated; a hand-edited one is kept
// through a slot change; a slot change moves only its untouched future
// planned sessions; open and closed sessions are never touched.
func TestTimetableJourney(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	class, td1, _ := f.class(t, 2, 1)
	// Monday 2026-11-16, 07:00 in Casablanca (+00).
	f.clock.set(time.Date(2026, 11, 16, 7, 0, 0, 0, time.UTC))
	events := f.events(t, class)

	mon := f.createSlot(t, class, fmt.Sprintf(`{"group_id":%q,"weekday":1,"starts_local":"08:30","minutes":90,"room":"  B12  "}`, td1))
	if s := mon.Slot; s.Weekday != 1 || s.StartsLocal != "08:30" || s.Minutes != 90 || s.Room != "B12" || s.GroupID == nil || *s.GroupID != td1 ||
		s.ActiveFrom != "2026-11-16" || s.ActiveTo != nil || mon.Created != 2 {
		t.Fatalf("Monday slot: %+v", mon)
	}
	wed := f.createSlot(t, class, `{"weekday":3,"starts_local":"14:00"}`)
	if wed.Slot.Minutes != 120 || wed.Slot.GroupID != nil || wed.Created != 2 {
		t.Fatalf("Wednesday slot (class default length): %+v", wed)
	}
	gs := f.generated(t, class)
	// Today to today + 13: Monday the 30th is outside the window.
	if got, want := occurrences(gs), "2026-11-16@08:30/planned 2026-11-18@14:00/planned 2026-11-23@08:30/planned 2026-11-25@14:00/planned"; got != want {
		t.Fatalf("generated %s, want %s", got, want)
	}
	g0 := gs[0]
	if g0.SlotID == nil || *g0.SlotID != mon.Slot.ID || !g0.EndsAt.Equal(g0.PlannedFor.Add(90*time.Minute)) || g0.GroupID == nil || *g0.GroupID != td1 || g0.Late != 10 {
		t.Errorf("a generated session: %+v", g0)
	}
	if n := f.events(t, class) - events; n != 2 {
		t.Errorf("%d events for two slots, want 2", n)
	}
	// The sessions list marks them, with the room (one join).
	list := decode[struct{ Sessions []attendance.Session }](t, f.do("GET", sessionsPath(class), "", w.ProfA)).Sessions
	if len(list) != 4 || list[0].SlotID == nil || *list[0].SlotID != mon.Slot.ID || list[0].Room != "B12" || list[1].Room != "" || list[1].SlotID == nil {
		t.Errorf("sessions list: %+v", list)
	}
	hand := f.start(t, class, `{"planned_for":"2026-11-20T10:00"}`)
	if hand.SlotID != nil {
		t.Errorf("a session planned by hand has a slot: %+v", hand)
	}

	// Run again, then four at once: nothing more, no event.
	events = f.events(t, class)
	f.sweepTimetable(t)
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Go(func() { errs <- f.svc.GenerateTimetable(ctx) })
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := len(f.generated(t, class)); n != 4 {
		t.Errorf("%d generated sessions after five runs, want 4", n)
	}
	if n := f.events(t, class) - events; n != 0 {
		t.Errorf("%d events from runs that created nothing", n)
	}

	// The next day the window reaches Monday the 30th.
	f.clock.set(time.Date(2026, 11, 17, 7, 0, 0, 0, time.UTC))
	f.sweepTimetable(t)
	gs = f.generated(t, class)
	if got, want := occurrences(gs), "2026-11-16@08:30/planned 2026-11-18@14:00/planned 2026-11-23@08:30/planned 2026-11-25@14:00/planned 2026-11-30@08:30/planned"; got != want {
		t.Fatalf("next day: %s, want %s", got, want)
	}
	if n := f.events(t, class) - events; n != 1 {
		t.Errorf("%d events for the new day, want 1", n)
	}

	// Deleting the 23rd's session (a holiday) records a skip: never recreated.
	byDay := func(day string) genSession {
		t.Helper()
		for _, g := range f.generated(t, class) {
			if g.OccursOn == day {
				return g
			}
		}
		t.Fatalf("no session on %s", day)
		return genSession{}
	}
	if rec := f.do("DELETE", sessionsPath(class)+"/"+byDay("2026-11-23").ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete a generated session: %d %s", rec.Code, rec.Body)
	}
	f.sweepTimetable(t)
	if got := occurrences(f.generated(t, class)); strings.Contains(got, "2026-11-23") {
		t.Errorf("a deleted session came back: %s", got)
	}
	if n := f.count(t, `SELECT count(*) FROM timetable_skips WHERE slot_id = $1`, mon.Slot.ID); n != 1 {
		t.Errorf("%d skips after the delete", n)
	}

	// The 30th is edited by hand: it keeps its row, its skip, through a slot change.
	edited := byDay("2026-11-30")
	if rec := f.do("PUT", sessionsPath(class)+"/"+edited.ID.String(), `{"late_after_minutes":5}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("edit a generated session: %d %s", rec.Code, rec.Body)
	} else if s := decode[one](t, rec).Session; s.SlotID == nil || s.Room != "B12" {
		t.Errorf("the edited session's view: %+v", s)
	}
	// An unchanged save of a generated session records nothing.
	other := byDay("2026-11-18")
	if rec := f.do("PUT", sessionsPath(class)+"/"+other.ID.String(), `{"late_after_minutes":10}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("unchanged save: %d %s", rec.Code, rec.Body)
	}
	if n := f.count(t, `SELECT count(*) FROM timetable_skips WHERE slot_id = $1`, wed.Slot.ID); n != 0 {
		t.Errorf("an unchanged save recorded %d skips", n)
	}

	// Move the Monday slot to Tuesday 09:00 (now: Tuesday the 17th, 07:00):
	// the 16th's (started, still planned) stays, the 23rd stays deleted, the
	// 30th (edited) stays; Tuesdays the 17th and the 24th are created.
	events = f.events(t, class)
	moved := f.putSlot(t, class, mon.Slot.ID, `{"weekday":2,"starts_local":"09:00"}`)
	if moved.Removed != 0 || moved.Created != 2 {
		t.Errorf("Monday → Tuesday: %+v", moved)
	}
	if got, want := occurrences(f.generated(t, class)), "2026-11-16@08:30/planned 2026-11-17@09:00/planned 2026-11-18@14:00/planned 2026-11-24@09:00/planned 2026-11-25@14:00/planned 2026-11-30@08:30/planned"; got != want {
		t.Errorf("after the move: %s, want %s", got, want)
	}
	// A later time on Tuesday: the two untouched future Tuesdays move.
	moved = f.putSlot(t, class, mon.Slot.ID, `{"starts_local":"10:15"}`)
	if moved.Removed != 2 || moved.Created != 2 {
		t.Errorf("Tuesday 10:15: %+v", moved)
	}
	if got, want := occurrences(f.generated(t, class)), "2026-11-16@08:30/planned 2026-11-17@10:15/planned 2026-11-18@14:00/planned 2026-11-24@10:15/planned 2026-11-25@14:00/planned 2026-11-30@08:30/planned"; got != want {
		t.Errorf("after 10:15: %s, want %s", got, want)
	}
	if n := f.events(t, class) - events; n != 2 {
		t.Errorf("%d events for two slot changes, want 2", n)
	}
	// A room-only change touches no session; an unchanged save writes nothing.
	audits := f.audits(t, "timetable.slot_updated")
	if r := f.putSlot(t, class, mon.Slot.ID, `{"room":"Amphi A"}`); r.Removed != 0 || r.Created != 0 || r.Slot.Room != "Amphi A" {
		t.Errorf("room change: %+v", r)
	}
	events = f.events(t, class)
	if r := f.putSlot(t, class, mon.Slot.ID, `{"room":"Amphi A","weekday":2,"starts_local":"10:15","minutes":90}`); r.Removed != 0 || r.Created != 0 {
		t.Errorf("unchanged save: %+v", r)
	}
	if n := f.audits(t, "timetable.slot_updated") - audits; n != 1 {
		t.Errorf("%d update audits for a room change and an unchanged save, want 1", n)
	}
	if n := f.events(t, class) - events; n != 0 {
		t.Errorf("%d events for an unchanged save", n)
	}
	var fields string
	if err := f.owner.QueryRow(ctx, `SELECT meta->>'fields' FROM audit_log WHERE action = 'timetable.slot_updated' ORDER BY at DESC, id DESC LIMIT 1`).Scan(&fields); err != nil || fields != `["room"]` {
		t.Errorf("room change audit fields %s %v", fields, err)
	}

	// Open the 18th's Wednesday session and close it; open the 25th's. A
	// slot change leaves both (closed, open) as they are.
	wed18, wed25 := byDay("2026-11-18"), byDay("2026-11-25")
	for _, p := range []string{"/" + wed18.ID.String() + "/open", "/" + wed18.ID.String() + "/close"} {
		if rec := f.do("POST", sessionsPath(class)+p, "", w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", p, rec.Code, rec.Body)
		}
	}
	if rec := f.do("POST", sessionsPath(class)+"/"+wed25.ID.String()+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("open the 25th: %d %s", rec.Code, rec.Body)
	}
	opened := byDay("2026-11-25")
	if r := f.putSlot(t, class, wed.Slot.ID, `{"minutes":60}`); r.Removed != 0 || r.Created != 0 {
		t.Errorf("a slot whose sessions are all open or closed: %+v", r)
	}
	if g := byDay("2026-11-25"); g.Status != "open" || !g.EndsAt.Equal(opened.EndsAt) || g.ID != opened.ID {
		t.Errorf("the open session changed: %+v", g)
	}
	// A lab on a planned generated session keeps it (touched).
	if _, err := f.owner.Exec(ctx, `INSERT INTO labs (id, org_id, class_id, kind, title, session_id) VALUES (gen_random_uuid(), $1, $2, 'live', 'TP', $3)`,
		w.A.Org.ID, class, byDay("2026-11-24").ID); err != nil {
		t.Fatal(err)
	}
	tue24 := byDay("2026-11-24")
	if r := f.putSlot(t, class, mon.Slot.ID, `{"minutes":60}`); r.Removed != 1 || r.Created != 1 {
		t.Errorf("60 minutes with a lab on the 24th: %+v, want the 17th moved only", r)
	}
	if g := byDay("2026-11-24"); g.ID != tue24.ID || !g.EndsAt.Equal(g.PlannedFor.Add(90*time.Minute)) {
		t.Errorf("the session with a lab changed: %+v", g)
	}
	if g := byDay("2026-11-17"); !g.EndsAt.Equal(g.PlannedFor.Add(60 * time.Minute)) {
		t.Errorf("the 17th did not move to 60 minutes: %+v", g)
	}

	// Deleting the Wednesday slot keeps its closed and open sessions without a slot.
	if rec := f.do("DELETE", slotsPath(class)+"/"+wed.Slot.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete slot: %d %s", rec.Code, rec.Body)
	}
	var slotted, kept int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FILTER (WHERE slot_id IS NOT NULL), count(*) FROM attendance_sessions WHERE id = ANY($1)`,
		[]uuid.UUID{wed18.ID, wed25.ID}).Scan(&slotted, &kept); err != nil || slotted != 0 || kept != 2 {
		t.Errorf("Wednesday sessions after the slot's delete: %d with a slot of %d kept, %v", slotted, kept, err)
	}
	if n := f.count(t, `SELECT count(*) FROM timetable_slots WHERE id = $1`, wed.Slot.ID); n != 0 {
		t.Errorf("slot still there")
	}
	// Deleting the Tuesday slot removes its untouched future session (the
	// 17th's) and keeps the started one (16th), the edited one (30th) and
	// the one with a lab (24th), without a slot; its skips go with it.
	keep := []uuid.UUID{byDay("2026-11-16").ID, byDay("2026-11-30").ID, byDay("2026-11-24").ID}
	gone := byDay("2026-11-17").ID
	if rec := f.do("DELETE", slotsPath(class)+"/"+mon.Slot.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete the Tuesday slot: %d %s", rec.Code, rec.Body)
	}
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FILTER (WHERE slot_id IS NOT NULL), count(*) FROM attendance_sessions WHERE id = ANY($1)`,
		keep).Scan(&slotted, &kept); err != nil || slotted != 0 || kept != 3 {
		t.Errorf("Tuesday sessions after the slot's delete: %d with a slot of %d kept, %v", slotted, kept, err)
	}
	if n := f.count(t, `SELECT count(*) FROM attendance_sessions WHERE id = $1`, gone); n != 0 {
		t.Errorf("the untouched future session stayed")
	}
	if n := f.count(t, `SELECT count(*) FROM timetable_skips`); n != 0 {
		t.Errorf("%d skips left", n)
	}
	if n := f.count(t, `SELECT (meta->>'sessions_removed')::int FROM audit_log WHERE action = 'timetable.slot_deleted' AND meta->>'slot' = $1`, mon.Slot.ID.String()); n != 1 {
		t.Errorf("the delete's audit: %d removed", n)
	}
	for action, want := range map[string]int{"timetable.slot_created": 2, "timetable.slot_deleted": 2} {
		if n := f.audits(t, action); n != want {
			t.Errorf("%d %s audits, want %d", n, action, want)
		}
	}
	// The audit holds ids and field names, never the room.
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action LIKE 'timetable.%' AND (meta::text LIKE '%B12%' OR meta::text LIKE '%Amphi%')`); n != 0 {
		t.Errorf("%d audits hold the room", n)
	}
}

// TestTimetableZones: the occurrences are the org's days and wall-clock
// times: a Honolulu org (UTC−10) on a UTC Monday that is still Sunday
// there; a clock-change day (Casablanca's last Ramadan shift, 2026-03-22
// 02:00Z, +00 → +01: 02:30 does not exist and becomes 03:30 +01, time.Date's
// normalisation); an ambiguous time (Paris, 2026-10-25, 02:30 twice) takes
// the later offset.
func TestTimetableZones(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	setZone := func(tz string) {
		t.Helper()
		if _, err := f.owner.Exec(ctx, `UPDATE orgs SET timezone = $2 WHERE id = $1`, f.world.A.Org.ID, tz); err != nil {
			t.Fatal(err)
		}
	}

	// 2026-11-16 05:00Z is Sunday the 15th, 19:00 in Honolulu.
	setZone("Pacific/Honolulu")
	f.clock.set(time.Date(2026, 11, 16, 5, 0, 0, 0, time.UTC))
	class, _, _ := f.class(t, 0, 0)
	sun := f.createSlot(t, class, `{"weekday":7,"starts_local":"20:00","minutes":60}`)
	if sun.Slot.ActiveFrom != "2026-11-15" || sun.Created != 2 {
		t.Errorf("Honolulu Sunday slot (today is the 15th there): %+v", sun)
	}
	// The 15th's 20:00 HST is the 16th's 06:00Z; the 29th is outside 15..28.
	if got, want := occurrences(f.generated(t, class)), "2026-11-15@06:00/planned 2026-11-22@06:00/planned"; got != want {
		t.Errorf("Honolulu: %s, want %s", got, want)
	}
	var list struct {
		Slots    []attendance.Slot
		Timezone string
	}
	list = decode[struct {
		Slots    []attendance.Slot
		Timezone string
	}](t, f.do("GET", slotsPath(class), "", f.world.ProfA))
	if list.Timezone != "Pacific/Honolulu" || len(list.Slots) != 1 {
		t.Errorf("list: %+v", list)
	}
	// A Monday 08:30 slot: the 16th's 08:30 HST (18:30Z), not yet started.
	if r := f.createSlot(t, class, `{"weekday":1,"starts_local":"08:30"}`); r.Created != 2 {
		t.Errorf("Honolulu Monday: %+v", r)
	}
	gs := f.generated(t, class)
	if gs[1].OccursOn != "2026-11-16" || !gs[1].PlannedFor.Equal(time.Date(2026, 11, 16, 18, 30, 0, 0, time.UTC)) {
		t.Errorf("Honolulu Monday 08:30: %+v", gs[1])
	}

	// The clock change: Saturday 2026-03-21, noon.
	setZone("Africa/Casablanca")
	f.clock.set(time.Date(2026, 3, 21, 12, 0, 0, 0, time.UTC))
	shift, _, _ := f.class(t, 0, 0)
	for _, at := range []string{"01:30", "02:30", "10:00"} {
		f.createSlot(t, shift, `{"weekday":7,"starts_local":"`+at+`","minutes":120}`)
	}
	gs = f.generated(t, shift)
	if got, want := occurrences(gs), "2026-03-22@01:30/planned 2026-03-22@02:30/planned 2026-03-22@09:00/planned 2026-03-29@00:30/planned 2026-03-29@01:30/planned 2026-03-29@09:00/planned"; got != want {
		t.Errorf("Casablanca around the shift: %s, want %s", got, want)
	}
	// 01:30 (+00) for 120 minutes ends at 03:30Z (04:30 local): absolute time.
	if !gs[0].EndsAt.Equal(time.Date(2026, 3, 22, 3, 30, 0, 0, time.UTC)) {
		t.Errorf("across the shift: %+v", gs[0])
	}

	setZone("Europe/Paris")
	f.clock.set(time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC))
	paris, _, _ := f.class(t, 0, 0)
	f.createSlot(t, paris, `{"weekday":7,"starts_local":"02:30"}`)
	if gs := f.generated(t, paris); len(gs) == 0 || gs[0].OccursOn != "2026-10-25" || !gs[0].PlannedFor.Equal(time.Date(2026, 10, 25, 1, 30, 0, 0, time.UTC)) {
		t.Errorf("Paris, an ambiguous 02:30: %+v", gs)
	}
	setZone("Africa/Casablanca")
}

// TestTimetableBounds: never in the past, active_from and active_to bound
// the occurrences, a read-only class gets nothing (on save: 409; from the
// sweeper: nothing until it is writable again).
func TestTimetableBounds(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	class, _, _ := f.class(t, 0, 0)
	// Monday 2026-11-16, 09:00 in Casablanca.
	f.clock.set(time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC))
	// Today's 08:30 has started: next week's only. Today's 09:00 is now: not after it.
	if r := f.createSlot(t, class, `{"weekday":1,"starts_local":"08:30"}`); r.Created != 1 {
		t.Errorf("Monday 08:30 at 09:00: %+v", r)
	}
	if r := f.createSlot(t, class, `{"weekday":1,"starts_local":"09:00"}`); r.Created != 1 {
		t.Errorf("Monday 09:00 at 09:00: %+v", r)
	}
	if r := f.createSlot(t, class, `{"weekday":1,"starts_local":"09:01"}`); r.Created != 2 {
		t.Errorf("Monday 09:01 at 09:00: %+v", r)
	}
	from := f.createSlot(t, class, `{"weekday":2,"starts_local":"10:00","active_from":"2026-11-20"}`)
	to := f.createSlot(t, class, `{"weekday":4,"starts_local":"10:00","active_from":"2026-11-01","active_to":"2026-11-19"}`)
	one := f.createSlot(t, class, `{"weekday":5,"starts_local":"10:00","active_from":"2026-11-27","active_to":"2026-11-27"}`)
	ended := f.createSlot(t, class, `{"weekday":5,"starts_local":"11:00","active_from":"2026-11-01","active_to":"2026-11-15"}`)
	future := f.createSlot(t, class, `{"weekday":5,"starts_local":"12:00","active_from":"2026-12-01"}`)
	for name, c := range map[string]struct {
		r    slotAnswer
		want int
	}{"from the 20th": {from, 1}, "to the 19th": {to, 1}, "one day": {one, 1}, "ended": {ended, 0}, "later": {future, 0}} {
		if c.r.Created != c.want {
			t.Errorf("%s: %+v, want %d", name, c.r, c.want)
		}
	}
	byOn := map[string]bool{}
	for _, g := range f.generated(t, class) {
		byOn[g.OccursOn+"@"+g.PlannedFor.UTC().Format("15:04")] = true
	}
	for _, want := range []string{"2026-11-24@10:00", "2026-11-19@10:00", "2026-11-27@10:00"} {
		if !byOn[want] {
			t.Errorf("no %s in %v", want, byOn)
		}
	}
	// Moving active_to back: the occurrences after it go; forward: they come.
	if r := f.putSlot(t, class, to.Slot.ID, `{"active_to":"2026-11-17"}`); r.Removed != 1 || r.Created != 0 {
		t.Errorf("active_to before the 19th: %+v", r)
	}
	if r := f.putSlot(t, class, to.Slot.ID, `{"active_to":null}`); r.Created != 2 || r.Slot.ActiveTo != nil {
		t.Errorf("open-ended: %+v", r)
	}

	// Read-only: archived class.
	before := len(f.generated(t, class))
	if _, err := f.owner.Exec(ctx, `DELETE FROM attendance_sessions WHERE class_id = $1 AND status = 'planned'`, class); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, set, reset string }{
		{"class archived", `UPDATE classes SET archived_at = now() WHERE id = $1`, `UPDATE classes SET archived_at = NULL WHERE id = $1`},
		{"org archived", `UPDATE orgs SET archived_at = now() WHERE id = (SELECT org_id FROM classes WHERE id = $1)`,
			`UPDATE orgs SET archived_at = NULL WHERE id = (SELECT org_id FROM classes WHERE id = $1)`},
		{"owner deactivated", `UPDATE accounts SET status = 'disabled' WHERE id = (SELECT owner_id FROM classes WHERE id = $1)`,
			`UPDATE accounts SET status = 'active' WHERE id = (SELECT owner_id FROM classes WHERE id = $1)`},
		{"membership disabled", `UPDATE org_memberships SET status = 'disabled' WHERE professor_id = (SELECT owner_id FROM classes WHERE id = $1)`,
			`UPDATE org_memberships SET status = 'active' WHERE professor_id = (SELECT owner_id FROM classes WHERE id = $1)`},
	} {
		if _, err := f.owner.Exec(ctx, tc.set, class); err != nil {
			t.Fatal(err)
		}
		f.sweepTimetable(t)
		if n := len(f.generated(t, class)); n != 0 {
			t.Errorf("%s: %d sessions generated", tc.name, n)
		}
		if tc.name == "class archived" {
			if rec := f.do("POST", slotsPath(class), `{"weekday":1,"starts_local":"08:00"}`, f.world.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
				t.Errorf("create on an archived class: %d %s", rec.Code, rec.Body)
			}
			for _, m := range []string{"PUT", "DELETE"} {
				if rec := f.do(m, slotsPath(class)+"/"+from.Slot.ID.String(), `{"minutes":60}`, f.world.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
					t.Errorf("%s on an archived class: %d %s", m, rec.Code, rec.Body)
				}
			}
			if rec := f.do("GET", slotsPath(class), "", f.world.ProfA); rec.Code != http.StatusOK {
				t.Errorf("list on an archived class: %d", rec.Code)
			}
		}
		if _, err := f.owner.Exec(ctx, tc.reset, class); err != nil {
			t.Fatal(err)
		}
	}
	// Writable again: the sweeper creates them.
	f.sweepTimetable(t)
	if n := len(f.generated(t, class)); n != before {
		t.Errorf("after the reset: %d sessions, want %d", n, before)
	}
}

func TestTimetableValidation(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class, _, _ := f.class(t, 0, 0)
	_, otherTD, _ := f.class(t, 0, 0)
	f.clock.set(time.Date(2026, 11, 16, 7, 0, 0, 0, time.UTC))
	for body, code := range map[string]string{
		`{"starts_local":"08:00"}`:                                                      "invalid_weekday",
		`{"weekday":0,"starts_local":"08:00"}`:                                          "invalid_weekday",
		`{"weekday":8,"starts_local":"08:00"}`:                                          "invalid_weekday",
		`{"weekday":1}`:                                                                 "invalid_starts_local",
		`{"weekday":1,"starts_local":"8:00"}`:                                           "invalid_starts_local",
		`{"weekday":1,"starts_local":"24:00"}`:                                          "invalid_starts_local",
		`{"weekday":1,"starts_local":"08:00:00"}`:                                       "invalid_starts_local",
		`{"weekday":1,"starts_local":"08:00","minutes":9}`:                              "invalid_minutes",
		`{"weekday":1,"starts_local":"08:00","minutes":481}`:                            "invalid_minutes",
		`{"weekday":1,"starts_local":"08:00","room":"` + strings.Repeat("é", 61) + `"}`: "invalid_room",
		`{"weekday":1,"starts_local":"08:00","room":"a\u0000b"}`:                        "invalid_room",
		`{"weekday":1,"starts_local":"08:00","room":"a\nb"}`:                            "invalid_room",
		fmt.Sprintf(`{"weekday":1,"starts_local":"08:00","group_id":%q}`, otherTD):      "invalid_group",
		`{"weekday":1,"starts_local":"08:00","group_id":"x"}`:                           "invalid_group",
		`{"weekday":1,"starts_local":"08:00","active_from":"16/11/2026"}`:               "invalid_active_from",
		`{"weekday":1,"starts_local":"08:00","active_to":"2026-11-15"}`:                 "invalid_active_to",
		`{"weekday":1,"starts_local":"08:00","active_to":"tomorrow"}`:                   "invalid_active_to",
		`{"weekday":1,"starts_local":"08:00","active_to":7}`:                            "invalid_active_to",
	} {
		if rec := f.do("POST", slotsPath(class), body, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != code {
			t.Errorf("%s: %d %s, want %s", body, rec.Code, rec.Body, code)
		}
	}
	// 60 characters (after the trim) is the limit.
	ok := f.createSlot(t, class, `{"weekday":1,"starts_local":"23:59","minutes":10,"room":" `+strings.Repeat("é", 60)+` "}`)
	if len([]rune(ok.Slot.Room)) != 60 {
		t.Errorf("room: %q", ok.Slot.Room)
	}
	// An update validates the same and keeps the stored fields.
	p := slotsPath(class) + "/" + ok.Slot.ID.String()
	for body, code := range map[string]string{`{"weekday":9}`: "invalid_weekday", `{"active_to":"2026-11-01"}`: "invalid_active_to", `{"minutes":5}`: "invalid_minutes"} {
		if rec := f.do("PUT", p, body, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != code {
			t.Errorf("update %s: %d %s", body, rec.Code, rec.Body)
		}
	}
	if rec := f.do("PUT", slotsPath(class)+"/"+uuid.NewString(), `{}`, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown slot: %d", rec.Code)
	}
	// 50 slots at most.
	for i := 1; i < attendance.MaxSlots; i++ {
		f.createSlot(t, class, fmt.Sprintf(`{"weekday":%d,"starts_local":"%02d:%02d","active_from":"2027-01-01"}`, i%7+1, i%24, i%60))
	}
	if rec := f.do("POST", slotsPath(class), `{"weekday":1,"starts_local":"08:00"}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "too_many_slots" {
		t.Errorf("a 51st slot: %d %s", rec.Code, rec.Body)
	}
	if n := len(decode[struct{ Slots []attendance.Slot }](t, f.do("GET", slotsPath(class), "", w.ProfA)).Slots); n != attendance.MaxSlots {
		t.Errorf("list: %d slots", n)
	}
}

func TestTimetableAccess(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class, _, _ := f.class(t, 1, 1)
	f.clock.set(time.Date(2026, 11, 16, 7, 0, 0, 0, time.UTC))
	x := f.createSlot(t, class, `{"weekday":2,"starts_local":"08:00","room":"Salle secrète"}`).Slot
	p := slotsPath(class)
	s := p + "/" + x.ID.String()
	cases := []authztest.IDORCase{
		{Name: "list", Method: "GET", Path: p, Leak: x.ID.String()},
		{Name: "create", Method: "POST", Path: p, Body: `{"weekday":1,"starts_local":"08:00"}`},
		{Name: "update", Method: "PUT", Path: s, Body: `{"minutes":60}`, Leak: "secrète"},
		{Name: "delete", Method: "DELETE", Path: s},
	}
	authztest.RunIDOR(t, f.h, w.ProfB, cases)
	authztest.RunIDOR(t, f.h, w.StudentAC, cases)
	authztest.RunIDOR(t, f.h, w.AdminC, cases)
	// A same-org professor: 404; a student and the admin: 403.
	colleague := f.otherProfessor(t)
	for _, c := range cases {
		if rec := f.do(c.Method, c.Path, c.Body, colleague); rec.Code != http.StatusNotFound {
			t.Errorf("colleague %s: %d %s", c.Name, rec.Code, rec.Body)
		}
		for name, who := range map[string]*http.Cookie{"student": w.StudentAC, "admin": w.AdminC} {
			if rec := f.do(c.Method, c.Path, c.Body, who); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s: %d", name, c.Name, rec.Code)
			}
		}
	}
	if n := f.count(t, `SELECT count(*) FROM timetable_slots WHERE class_id = $1 AND minutes = 120`, class); n != 1 {
		t.Errorf("an attacker changed the slot")
	}
	// Another class's slot, through this class.
	other, _, _ := f.class(t, 0, 0)
	for _, m := range []string{"PUT", "DELETE"} {
		if rec := f.do(m, slotsPath(other)+"/"+x.ID.String(), `{"minutes":60}`, w.ProfA); rec.Code != http.StatusNotFound {
			t.Errorf("%s a slot through another class: %d", m, rec.Code)
		}
	}
	w.EnsureImpersonation(t)
	if rec := f.do("GET", p, "", w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("impersonation list: %d", rec.Code)
	}
	for _, c := range cases[1:] {
		if rec := f.do(c.Method, c.Path, c.Body, w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
			t.Errorf("impersonation %s: %d %s", c.Name, rec.Code, rec.Body)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM timetable_slots WHERE class_id = $1`, class); n != 1 {
		t.Errorf("%d slots after the refusals", n)
	}
}

// TestTimetablePrune (review): a generated session never opened stays in
// the current list until a day after its end, then is deleted by the
// sweeper; one with a lab, one ended 2 h ago and one planned by hand stay
// (the hand-planned one listed and openable whatever its date).
func TestTimetablePrune(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	class, _, _ := f.class(t, 0, 0)
	f.clock.set(time.Date(2026, 11, 16, 7, 0, 0, 0, time.UTC))
	f.createSlot(t, class, `{"weekday":1,"starts_local":"08:30","minutes":90}`)
	f.createSlot(t, class, `{"weekday":2,"starts_local":"08:00","minutes":90}`)
	f.createSlot(t, class, `{"weekday":3,"starts_local":"08:00","minutes":60}`)
	hand := f.start(t, class, `{"planned_for":"2026-11-16T12:00","minutes":60}`)
	day := func(on string) uuid.UUID {
		t.Helper()
		for _, g := range f.generated(t, class) {
			if g.OccursOn == on {
				return g.ID
			}
		}
		t.Fatalf("no session on %s", on)
		return uuid.Nil
	}
	mon16, tue17, wed18 := day("2026-11-16"), day("2026-11-17"), day("2026-11-18")
	if _, err := f.owner.Exec(ctx, `INSERT INTO labs (id, org_id, class_id, kind, title, session_id) VALUES (gen_random_uuid(), $1, $2, 'live', 'TP', $3)`,
		w.A.Org.ID, class, tue17); err != nil {
		t.Fatal(err)
	}
	// Wednesday the 18th, 11:00: Monday's ended 49 h ago, Tuesday's 25.5 h
	// ago (a lab), Wednesday's 2 h ago, the hand-planned one 46 h ago.
	f.clock.set(time.Date(2026, 11, 18, 11, 0, 0, 0, time.UTC))
	// The current list keeps the hand-planned one and the generated ones
	// ended less than a day ago; Monday's (49 h) is out.
	listed := func() map[uuid.UUID]bool {
		t.Helper()
		out := map[uuid.UUID]bool{}
		for _, s := range decode[struct{ Sessions []attendance.Session }](t, f.do("GET", sessionsPath(class), "", w.ProfA)).Sessions {
			out[s.ID] = true
		}
		return out
	}
	l := listed()
	if l[mon16] || !l[wed18] || !l[hand.ID] || len(l) != 5 { // Wed 18th, hand, 23rd, 24th, 25th
		t.Errorf("current list before the sweep: %v (mon16 %v, wed18 %v, hand %v)", l, l[mon16], l[wed18], l[hand.ID])
	}
	events := f.events(t, class)
	f.sweepTimetable(t)
	exists := func(id uuid.UUID) bool {
		return f.count(t, `SELECT count(*) FROM attendance_sessions WHERE id = $1`, id) == 1
	}
	if exists(mon16) {
		t.Error("the stale generated session was not pruned")
	}
	for name, id := range map[string]uuid.UUID{"with a lab": tue17, "ended 2 h ago": wed18, "planned by hand": hand.ID} {
		if !exists(id) {
			t.Errorf("the session %s was pruned", name)
		}
	}
	if n := f.events(t, class) - events; n != 1 {
		t.Errorf("%d events for the prune, want 1", n)
	}
	// Not recreated (it is in the past), and a second run changes nothing.
	f.sweepTimetable(t)
	if exists(mon16) || f.count(t, `SELECT count(*) FROM attendance_sessions WHERE class_id = $1 AND occurs_on = '2026-11-16'`, class) != 0 {
		t.Error("the pruned occurrence came back")
	}
	if n := f.events(t, class) - events; n != 1 {
		t.Errorf("%d events after a run that changed nothing, want 1", n)
	}
	if n := f.audits(t, "attendance.session_deleted"); n != 0 {
		t.Errorf("the prune was audited %d times", n)
	}
	if l := listed(); l[mon16] || !l[wed18] || !l[hand.ID] {
		t.Errorf("current list after the sweep: %v", l)
	}
	// The hand-planned past session can still be opened late.
	if rec := f.do("POST", sessionsPath(class)+"/"+hand.ID.String()+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("open a past hand-planned session: %d %s", rec.Code, rec.Body)
	}
}

// TestTimetableSweeperRecheck (review): a class archived between the
// sweeper's batch and its transaction gets nothing.
func TestTimetableSweeperRecheck(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	class, _, _ := f.class(t, 0, 0)
	f.clock.set(time.Date(2026, 11, 16, 7, 0, 0, 0, time.UTC))
	f.createSlot(t, class, `{"weekday":2,"starts_local":"08:00"}`)
	if _, err := f.owner.Exec(ctx, `DELETE FROM attendance_sessions WHERE class_id = $1`, class); err != nil {
		t.Fatal(err)
	}
	seen := false
	f.svc.SetBeforeTimetableClass(func(c uuid.UUID) {
		if c == class {
			seen = true
			if _, err := f.owner.Exec(ctx, `UPDATE classes SET archived_at = now() WHERE id = $1`, class); err != nil {
				t.Error(err)
			}
		}
	})
	defer f.svc.SetBeforeTimetableClass(nil)
	f.sweepTimetable(t)
	if !seen {
		t.Fatal("the class was not in the sweeper's batch")
	}
	if n := len(f.generated(t, class)); n != 0 {
		t.Errorf("%d sessions generated for a class archived after the batch", n)
	}
}

// TestTimetableGroupDelete (review): a group with timetable slots is not
// deleted (409 group_has_slots); once its slot is deleted it is.
func TestTimetableGroupDelete(t *testing.T) {
	f := newFixture(t)
	class, td1, _ := f.class(t, 0, 0)
	f.clock.set(time.Date(2026, 11, 16, 7, 0, 0, 0, time.UTC))
	x := f.createSlot(t, class, fmt.Sprintf(`{"group_id":%q,"weekday":1,"starts_local":"08:30"}`, td1))
	group := "/app/classes/" + class.String() + "/groups/" + td1.String()
	if rec := f.do("DELETE", group, "", f.world.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "group_has_slots" {
		t.Errorf("delete a group with a slot: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", slotsPath(class)+"/"+x.Slot.ID.String(), "", f.world.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete the slot: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", group, "", f.world.ProfA); rec.Code != http.StatusNoContent {
		t.Errorf("delete the group once its slot is gone: %d %s", rec.Code, rec.Body)
	}
}
