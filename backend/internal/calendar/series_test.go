package calendar

import (
	"testing"
	"time"
)

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func starts(occ [][2]time.Time) []string {
	out := make([]string, len(occ))
	for i, o := range occ {
		out[i] = o[0].Format(time.RFC3339) + "/" + o[1].Format(time.RFC3339)
	}
	return out
}

func same(t *testing.T, name string, got [][2]time.Time, want ...string) {
	t.Helper()
	g := starts(got)
	if len(g) != len(want) {
		t.Fatalf("%s: %v, want %v", name, g, want)
	}
	for i := range g {
		if g[i] != want[i] {
			t.Errorf("%s[%d]: %s, want %s", name, i, g[i], want[i])
		}
	}
}

// TestOccurrences (UX12-T02s): a weekly series keeps its wall-clock time in
// the org's zone across DST changes (Paris, March and October 2026), stops
// at its last day, is expanded only over the window (a series begun in 2000
// costs nothing more), and an occurrence touching a window's edge is out
// (the [start, end) overlap rule).
func TestOccurrences(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	casa, err := time.LoadLocation("Africa/Casablanca")
	if err != nil {
		t.Fatal(err)
	}
	win := func(a, b time.Time) Window { return Window{From: a, To: b} }

	// Thursdays 10:00-12:00 in Paris, over the spring change (Sunday 29 March).
	thu := series{First: day(2026, 3, 19), Start: 600, End: 720, Weekly: true, Zone: paris}
	same(t, "spring", thu.occurrences(win(time.Date(2026, 3, 16, 0, 0, 0, 0, time.UTC), time.Date(2026, 4, 6, 0, 0, 0, 0, time.UTC))),
		"2026-03-19T09:00:00Z/2026-03-19T11:00:00Z", "2026-03-26T09:00:00Z/2026-03-26T11:00:00Z", "2026-04-02T08:00:00Z/2026-04-02T10:00:00Z")
	// And the autumn change (Sunday 25 October): back to 09:00 UTC.
	same(t, "autumn", thu.occurrences(win(time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC))),
		"2026-10-22T08:00:00Z/2026-10-22T10:00:00Z", "2026-10-29T09:00:00Z/2026-10-29T11:00:00Z")
	// Its last day stops it (the 26th included).
	until := day(2026, 3, 26)
	thu.Until = &until
	same(t, "until", thu.occurrences(win(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC))),
		"2026-03-19T09:00:00Z/2026-03-19T11:00:00Z", "2026-03-26T09:00:00Z/2026-03-26T11:00:00Z")
	// Nothing before its first day.
	thu.Until = nil
	same(t, "before", thu.occurrences(win(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 18, 0, 0, 0, 0, time.UTC))))

	// A series begun in 2000 (a Thursday) still lands on Thursdays, and only
	// the window's.
	old := series{First: day(2000, 1, 6), Start: 600, End: 720, Weekly: true, Zone: paris}
	same(t, "old", old.occurrences(win(time.Date(2026, 3, 16, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 27, 0, 0, 0, 0, time.UTC))),
		"2026-03-19T09:00:00Z/2026-03-19T11:00:00Z", "2026-03-26T09:00:00Z/2026-03-26T11:00:00Z")

	// The edges: an occurrence ending at the window's start, or starting at
	// its end, is out; one overlapping by a minute is in.
	one := series{First: day(2026, 3, 19), Start: 600, End: 720, Zone: paris}
	end := time.Date(2026, 3, 19, 11, 0, 0, 0, time.UTC)
	start := time.Date(2026, 3, 19, 9, 0, 0, 0, time.UTC)
	same(t, "ends at from", one.occurrences(win(end, end.Add(time.Hour))))
	same(t, "starts at to", one.occurrences(win(start.Add(-time.Hour), start)))
	same(t, "overlaps", one.occurrences(win(end.Add(-time.Minute), end.Add(time.Hour))), "2026-03-19T09:00:00Z/2026-03-19T11:00:00Z")
	// A one-off far from the window: nothing.
	same(t, "one-off out", one.occurrences(win(time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC))))

	// A wall time skipped by the spring change (02:30 on 29 March in Paris)
	// is where Go puts it (03:30 CEST): 02:30-03:30 shrinks to nothing, but
	// still one occurrence, never an error.
	gap := series{First: day(2026, 3, 29), Start: 150, End: 210, Zone: paris}
	same(t, "gap", gap.occurrences(win(day(2026, 3, 28), day(2026, 3, 31))), "2026-03-29T01:30:00Z/2026-03-29T01:30:00Z")

	// 02:30-03:00: the start moves to 03:30, the end stays 03:00; the end is
	// clamped to the start, never before it.
	back := series{First: day(2026, 3, 29), Start: 150, End: 180, Zone: paris}
	same(t, "gap-back", back.occurrences(win(day(2026, 3, 28), day(2026, 3, 31))), "2026-03-29T01:30:00Z/2026-03-29T01:30:00Z")

	// Casablanca (UTC+1, UTC+0 around Ramadan: from mid-February 2026): a
	// Monday 09:00 moves with it.
	mon := series{First: day(2026, 2, 9), Start: 540, End: 600, Weekly: true, Zone: casa}
	same(t, "casablanca", mon.occurrences(win(day(2026, 2, 8), day(2026, 2, 18))),
		"2026-02-09T08:00:00Z/2026-02-09T09:00:00Z", "2026-02-16T09:00:00Z/2026-02-16T10:00:00Z")

	// A window ending in the middle of a series: its occurrences only.
	if n := len(old.occurrences(win(day(2026, 1, 1), day(2026, 3, 4)))); n != 9 {
		t.Errorf("62 days: %d occurrences, want 9", n)
	}
}
