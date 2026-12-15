package attendance_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/attendance"
)

// TestHeldSession: a session that already took place is recorded closed, its
// expected students absent, then corrected like any closed session; it is
// listed in the history and needs no open slot.
func TestHeldSession(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class, td1, members := f.class(t, 3, 2)
	// Org A's zone is Africa/Casablanca: +01 on 2026-03-24.
	f.clock.set(time.Date(2026, 3, 24, 12, 0, 0, 0, time.UTC))

	// TD1 has an open session now: recording a past one is not blocked by it.
	f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	x := f.start(t, class, fmt.Sprintf(`{"group_id":%q,"held_at":"2026-03-24T08:30","minutes":90}`, td1))
	if x.Status != "closed" || x.OpenedAt == nil || !x.OpenedAt.Equal(time.Date(2026, 3, 24, 7, 30, 0, 0, time.UTC)) ||
		!x.EndsAt.Equal(time.Date(2026, 3, 24, 9, 0, 0, 0, time.UTC)) || x.ClosedAt == nil || !x.ClosedAt.Equal(x.EndsAt) || x.Absent != 2 {
		t.Fatalf("held: %+v", x)
	}
	if r := f.records(t, x.ID); r["absent/auto_close"] != 2 || len(r) != 1 {
		t.Errorf("records: %v", r)
	}
	if f.audits(t, "attendance.session_recorded") != 1 {
		t.Error("no session_recorded audit")
	}
	// Corrected like any closed session.
	if rec := f.correct(class, x.ID, members[0], `{"status":"present","reason":"Feuille papier"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("correct: %d %s", rec.Code, rec.Body)
	}
	if r := f.records(t, x.ID); r["present/auto_close"] != 1 || r["absent/auto_close"] != 1 {
		t.Errorf("after correction: %v", r)
	}
	past := decode[struct{ Sessions []attendance.Session }](t, f.do("GET", "/app/classes/"+class.String()+"/attendance/past", "", w.ProfA)).Sessions
	if len(past) != 1 || past[0].ID != x.ID {
		t.Errorf("history: %+v", past)
	}

	for b, code := range map[string]string{
		`{"held_at":"2026-03-24T12:30","minutes":60}`:                     "held_not_ended", // ends 12:30Z
		`{"held_at":"2025-03-01T08:00"}`:                                  "held_too_old",
		`{"held_at":"20/03/2026"}`:                                        "invalid_held_at",
		`{"held_at":"2026-03-20T08:00","planned_for":"2026-03-30T08:00"}`: "invalid_held_at",
		`{"held_at":"2026-03-20T08:00","minutes":5}`:                      "invalid_minutes",
	} {
		if rec := f.do("POST", sessionsPath(class), b, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != code {
			t.Errorf("%s: %d %s, want %s", b, rec.Code, rec.Body, code)
		}
	}
	// Another professor cannot record one in this class.
	if rec := f.do("POST", sessionsPath(class), `{"held_at":"2026-03-20T08:00"}`, w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("other professor: %d %s", rec.Code, rec.Body)
	}
}
