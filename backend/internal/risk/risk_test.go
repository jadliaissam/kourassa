package risk

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/grading"
)

var now = time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

func days(n float64) time.Duration { return time.Duration(n * 24 * float64(time.Hour)) }

func defaultsJSON() map[string]any {
	var m map[string]any
	b, _ := json.Marshal(Defaults())
	_ = json.Unmarshal(b, &m)
	return m
}

func TestParseRules(t *testing.T) {
	ok, err := ParseRules(json.RawMessage(`{"absences":{"on":true,"count":2,"rate":60},"deadlines":{"on":false,"count":3},"grades":{"on":true,"drop":0},"silence":{"on":true,"days":180}}`))
	if err != nil {
		t.Fatal(err)
	}
	want := Defaults()
	want.Deadlines = DeadlinesRule{On: false, Count: 3}
	want.Grades.Drop = 0
	want.Silence.Days = 180
	if ok != want {
		t.Errorf("parsed %+v, want %+v", ok, want)
	}
	// The defaults round-trip.
	b, _ := json.Marshal(Defaults())
	if r, err := ParseRules(b); err != nil || r != Defaults() {
		t.Errorf("defaults: %+v %v", r, err)
	}
	set := func(rule, field string, v any) string {
		m := defaultsJSON()
		m[rule].(map[string]any)[field] = v
		b, _ := json.Marshal(m)
		return string(b)
	}
	raw := func(rule, field, v string) string {
		return strings.Replace(set(rule, field, 777), `"`+field+`":777`, `"`+field+`":`+v, 1)
	}
	bounds := []struct {
		rule, field string
		min, max    int
	}{{"absences", "count", 1, 50}, {"absences", "rate", 0, 100}, {"deadlines", "count", 1, 50}, {"grades", "drop", 0, 20}, {"silence", "days", 1, 180}}
	for _, b := range bounds {
		for _, v := range []int{b.min, b.max} {
			if _, err := ParseRules(json.RawMessage(set(b.rule, b.field, v))); err != nil {
				t.Errorf("%s.%s = %d refused: %v", b.rule, b.field, v, err)
			}
		}
		for _, v := range []int{b.min - 1, b.max + 1} {
			if _, err := ParseRules(json.RawMessage(set(b.rule, b.field, v))); err == nil {
				t.Errorf("%s.%s = %d accepted", b.rule, b.field, v)
			}
		}
	}
	bad := []string{
		raw("absences", "count", "2.0"), raw("absences", "count", "2.5"), raw("absences", "count", "2e0"), raw("absences", "count", `"2"`),
		raw("absences", "count", "null"), raw("absences", "count", "true"),
		raw("absences", "on", "1"), raw("absences", "on", "null"), raw("absences", "on", `"true"`),
		`{"absences":{"on":true,"count":2,"rate":60},"deadlines":{"on":true,"count":2},"grades":{"on":true,"drop":4}}`,
		`{"absences":{"on":true,"count":2,"rate":60},"deadlines":{"on":true,"count":2},"grades":{"on":true,"drop":4},"silence":{"on":true,"days":21},"other":{"on":true}}`,
		`{"absences":{"on":true,"count":2},"deadlines":{"on":true,"count":2},"grades":{"on":true,"drop":4},"silence":{"on":true,"days":21}}`,
		`{"absences":{"on":true,"count":2,"rate":60,"x":1},"deadlines":{"on":true,"count":2},"grades":{"on":true,"drop":4},"silence":{"on":true,"days":21}}`,
		`{"absences":{"count":2,"rate":60,"x":true},"deadlines":{"on":true,"count":2},"grades":{"on":true,"drop":4},"silence":{"on":true,"days":21}}`,
		`{"absences":[],"deadlines":{"on":true,"count":2},"grades":{"on":true,"drop":4},"silence":{"on":true,"days":21}}`,
		`[]`, `null`, `{}`, `"x"`, ``,
	}
	for _, s := range bad {
		if _, err := ParseRules(json.RawMessage(s)); err == nil {
			t.Errorf("accepted %s", s)
		} else if !strings.Contains(err.Error(), "invalid_rules") && !strings.Contains(err.Error(), "rules") {
			t.Errorf("%s: %v", s, err)
		}
	}
}

func TestStoredRules(t *testing.T) {
	if StoredRules(nil) != Defaults() {
		t.Error("nil is not the defaults")
	}
	if StoredRules([]byte(`not json`)) != Defaults() {
		t.Error("garbage is not the defaults")
	}
	// A valid rule is kept, an odd one falls back to its defaults.
	r := StoredRules([]byte(`{"absences":{"on":false,"count":5,"rate":0},"grades":{"on":true,"drop":99},"silence":"x"}`))
	want := Defaults()
	want.Absences = AbsencesRule{On: false, Count: 5, Rate: 0}
	if r != want {
		t.Errorf("stored %+v, want %+v", r, want)
	}
}

func att(status string, d int) Attendance {
	return Attendance{SessionID: uuid.New(), At: now.Add(-days(float64(d))), Status: status}
}

func TestAbsences(t *testing.T) {
	r := Defaults().Absences
	cases := []struct {
		name    string
		recs    []Attendance
		reasons []string
	}{
		{"one unexcused absence", []Attendance{att("absent", 3), att("present", 2)}, nil},
		{"two unexcused absences", []Attendance{att("absent", 10), att("absent", 3)}, []string{"count"}},
		{"excused absences ignored", []Attendance{att("absent", 10), att("excused", 3), att("excused", 2)}, nil},
		// 3 attended of 5 = 60 %: not under.
		{"rate exactly at 60 %", []Attendance{att("present", 5), att("late", 4), att("present", 3), att("absent", 2), att("excused", 1)}, nil},
		// 2 of 4 = 50 % and two absences: both parts.
		{"rate under, two absences", []Attendance{att("present", 5), att("present", 4), att("absent", 3), att("absent", 2)}, []string{"count", "rate"}},
		// 1 of 3 = 33 % but only 3 counted sessions (the excused one is out).
		{"three counted sessions", []Attendance{att("present", 5), att("excused", 4), att("absent", 3), att("late", 2)}, nil},
		// 3 late of 4 counted = 75 %, one absence.
		{"late counts as attended", []Attendance{att("late", 5), att("late", 4), att("late", 3), att("absent", 2)}, nil},
	}
	for _, c := range cases {
		f, ok := Absences(r, c.recs)
		if ok != (c.reasons != nil) || !slices.Equal(f.Reasons, c.reasons) {
			t.Errorf("%s: %v %v, want %v", c.name, ok, f.Reasons, c.reasons)
		}
	}
	// The rate alone: 2 attended of 4 counted, the count at 3.
	r3 := AbsencesRule{On: true, Count: 3, Rate: 60}
	recs := []Attendance{att("present", 9), att("absent", 7), att("present", 5), att("absent", 1)}
	f, ok := Absences(r3, recs)
	if !ok || !slices.Equal(f.Reasons, []string{"rate"}) || f.Numbers["rate"] != 50 || f.Numbers["counted"] != 4 || f.Numbers["attended"] != 2 {
		t.Errorf("rate alone: %v %+v", ok, f)
	}
	// Rate 0: the rate part off.
	if _, ok := Absences(AbsencesRule{On: true, Count: 3, Rate: 0}, recs); ok {
		t.Error("rate 0 flagged")
	}
	// The records are the absences' sessions, oldest first, with their dates.
	if len(f.Records) != 2 || f.Records[0].Kind != "session" || *f.Records[0].ID != recs[1].SessionID || !f.Records[0].At.Equal(recs[1].At) ||
		*f.Records[1].ID != recs[3].SessionID {
		t.Errorf("records: %+v", f.Records)
	}
	if f.Numbers["absent"] != 2 || f.Numbers["count"] != 3 || f.Numbers["rate_threshold"] != 60 || f.Numbers["min_sessions"] != 4 {
		t.Errorf("numbers: %v", f.Numbers)
	}
}

func TestDeadlines(t *testing.T) {
	r := Defaults().Deadlines
	joined := now.Add(-days(60))
	w := func(d float64, lab bool) Work {
		return Work{ID: uuid.New(), Lab: lab, Title: "W", Due: now.Add(-days(d))}
	}
	a, b, c := w(10, true), w(5, false), w(-2, false) // c is due in two days
	works := []Work{a, b, c}
	type tc struct {
		name   string
		saved  map[uuid.UUID]bool
		until  map[uuid.UUID]time.Time
		joined time.Time
		missed int
	}
	for _, x := range []tc{
		{"two missed", nil, nil, joined, 2},
		{"one saved", map[uuid.UUID]bool{a.ID: true}, nil, joined, 0},
		{"an extension moves a deadline past now", nil, map[uuid.UUID]time.Time{b.ID: now.Add(time.Hour)}, joined, 0},
		{"an extension that ends before the due date does not shorten it", nil, map[uuid.UUID]time.Time{c.ID: now.Add(-days(30))}, joined, 2},
		{"an extension already over", nil, map[uuid.UUID]time.Time{b.ID: now.Add(-time.Hour)}, joined, 2},
		{"joined after the first deadline", nil, nil, now.Add(-days(7)), 0},
	} {
		f, ok := Deadlines(r, works, x.saved, x.until, x.joined, now)
		got := 0
		if ok {
			got = int(f.Numbers["missed"])
		}
		if got != x.missed {
			t.Errorf("%s: %d missed, want %d (%+v)", x.name, got, x.missed, f)
		}
	}
	// Exactly at the deadline is not past.
	at := Work{ID: uuid.New(), Title: "Now", Due: now}
	if _, ok := Deadlines(DeadlinesRule{On: true, Count: 1}, []Work{at}, nil, nil, joined, now); ok {
		t.Error("a deadline at now is past")
	}
	if _, ok := Deadlines(DeadlinesRule{On: true, Count: 1}, []Work{at}, nil, nil, joined, now.Add(time.Microsecond)); !ok {
		t.Error("a deadline just past is not")
	}
	// Records: oldest deadline first, the kind, the title, the member's deadline.
	ext := now.Add(-days(1))
	f, ok := Deadlines(r, works, nil, map[uuid.UUID]time.Time{a.ID: ext}, joined, now)
	if !ok || len(f.Records) != 2 || f.Records[0].Kind != "assignment" || *f.Records[0].ID != b.ID ||
		f.Records[1].Kind != "lab" || !f.Records[1].At.Equal(ext) || f.Records[1].Title != "W" {
		t.Errorf("records: %+v", f.Records)
	}
}

// book computes a gradebook of one student over columns with the given
// grades (manual columns on 20).
type col struct {
	id        uuid.UUID
	at        time.Time
	published bool
	grade     *float64
	replaces  *uuid.UUID
	excused   bool
	cat       *uuid.UUID
}

func g(v float64) *float64 { return &v }

func bookOf(t *testing.T, cfg grading.Config, member uuid.UUID, cols []col, dropLowest int) grading.Book {
	t.Helper()
	cat := uuid.New()
	var bc []grading.BookColumn
	f := grading.Facts{Grades: map[grading.CellKey]float64{}, Overrides: map[grading.CellKey]grading.Override{}}
	for i, c := range cols {
		at := c.at
		var pub *time.Time
		if c.published {
			pub = &at
		}
		bc = append(bc, grading.BookColumn{ID: c.id, Kind: grading.KindManual, Title: "C", CategoryID: &cat, MaxPoints: 20, ClosesAt: &at,
			CreatedAt: now.Add(time.Duration(i) * time.Second), PublishedAt: pub, Replaces: c.replaces})
		k := grading.CellKey{Assessment: c.id, Member: member}
		if c.grade != nil {
			f.Grades[k] = *c.grade
		}
		if c.excused {
			f.Overrides[k] = grading.Override{Excused: true}
		}
	}
	return grading.Compute(cfg, []grading.BookCategory{{ID: cat, Name: "Exams", Weight: 1, DropLowest: dropLowest}}, bc,
		[]grading.BookStudent{{MemberID: member, Name: "A", Status: "active"}}, f, now)
}

func TestGrades(t *testing.T) {
	r := Defaults().Grades
	cfg := grading.DefaultConfig() // pass mark 10, best of two
	m := uuid.New()
	d := func(n float64) time.Time { return now.Add(-days(n)) }
	c := func(n float64, v *float64, pub bool) col {
		return col{id: uuid.New(), at: d(n), published: pub, grade: v}
	}
	cases := []struct {
		name    string
		cols    []col
		drop    int
		reasons []string
	}{
		{"both under the pass mark", []col{c(20, g(9), true), c(10, g(8), true)}, 0, []string{"under_pass"}},
		{"one at the pass mark", []col{c(20, g(10), true), c(10, g(8), true)}, 0, nil},
		{"an unpublished column is out", []col{c(30, g(11), true), c(20, g(9), false), c(10, g(8), true)}, 0, nil},
		{"a drop of exactly 4", []col{c(20, g(16), true), c(10, g(12), true)}, 0, []string{"drop"}},
		{"a drop of 3.99", []col{c(20, g(15.99), true), c(10, g(12), true)}, 0, nil},
		// 3.996 is under 4: no flag (a rounding to hundredths would say 4).
		{"a drop of 3.996", []col{c(20, g(15.996), true), c(10, g(12), true)}, 0, nil},
		{"a drop of 4 from decimals", []col{c(20, g(12.3), true), c(10, g(8.3), true)}, 0, []string{"drop"}},
		{"one grade only", []col{c(10, g(2), true)}, 0, nil},
		{"the order is by date, not the book's", []col{c(10, g(8), true), c(20, g(9), true), c(30, g(16), true)}, 0, []string{"under_pass"}},
		{"excused is out", []col{c(30, g(16), true), c(20, g(9), true), {id: uuid.New(), at: d(10), published: true, excused: true}}, 0, []string{"drop"}},
		// No grade after its date: missing, counted as 0 (as the gradebook).
		{"missing counts as 0", []col{c(20, g(14), true), c(10, nil, true)}, 0, []string{"drop"}},
		// No grade and not due yet: pending, out.
		{"pending is out", []col{c(20, g(14), true), c(10, g(13), true), c(-5, nil, true)}, 0, nil},
		// Drop-lowest leaves 6 out of the average, the warning still sees it.
		{"drop-lowest does not hide a low last grade", []col{c(30, g(15), true), c(20, g(14), true), c(10, g(6), true)}, 1, []string{"drop"}},
	}
	for _, x := range cases {
		b := bookOf(t, cfg, m, x.cols, x.drop)
		f, ok := Grades(r, cfg.PassMark, Series(b)[m])
		if ok != (x.reasons != nil) || !slices.Equal(f.Reasons, x.reasons) {
			t.Errorf("%s: %v %v, want %v (%v)", x.name, ok, f.Reasons, x.reasons, Series(b)[m])
		}
	}
	// Drop 0 turns the drop part off.
	b := bookOf(t, cfg, m, []col{c(20, g(18), true), c(10, g(11), true)}, 0)
	if _, ok := Grades(GradesRule{On: true, Drop: 0}, 10, Series(b)[m]); ok {
		t.Error("drop 0 flagged")
	}
	// A rattrapage grade: the exam counts for the better of the two (14),
	// so the drop from 16 to the exam's 9 is no longer one, and the
	// rattrapage column itself is not a grade of the series.
	exam := c(10, g(9), true)
	ratt := col{id: uuid.New(), at: d(5), published: true, grade: g(14), replaces: &exam.id}
	b = bookOf(t, cfg, m, []col{c(20, g(16), true), exam, ratt}, 0)
	s := Series(b)[m]
	if len(s) != 2 || s[1].Value != 14 || s[1].ColumnID != exam.id {
		t.Fatalf("series with a rattrapage: %+v", s)
	}
	if _, ok := Grades(r, 10, s); ok {
		t.Error("a rattrapage at 14 still flags a drop")
	}
	// Without the rattrapage it does, with the numbers and both records.
	b = bookOf(t, cfg, m, []col{c(20, g(16), true), exam}, 0)
	f, ok := Grades(r, 10, Series(b)[m])
	if !ok || f.Numbers["previous"] != 16 || f.Numbers["last"] != 9 || f.Numbers["drop"] != 7 || f.Numbers["pass_mark"] != 10 ||
		f.Numbers["drop_threshold"] != 4 || len(f.Records) != 2 || *f.Records[1].ID != exam.id || *f.Records[1].Value != 9 {
		t.Errorf("drop: %v %+v", ok, f)
	}
}

func TestSilence(t *testing.T) {
	r := Defaults().Silence // 21 days
	joined := now.Add(-days(90))
	recent := now.Add(-days(1))
	at := func(n float64) *time.Time { v := now.Add(-days(n)); return &v }
	cases := []struct {
		name      string
		last      *time.Time
		joined    time.Time
		classLast *time.Time
		want      bool
	}{
		{"20 days", at(20), joined, &recent, false},
		{"exactly 21 days", at(21), joined, &recent, true},
		{"30 days", at(30), joined, &recent, true},
		{"the class idle too", at(30), joined, at(22), false},
		{"the class's last activity exactly at the window's start", at(30), joined, at(21), false},
		{"joined 20 days ago, never active", nil, now.Add(-days(20)), &recent, false},
		{"joined 21 days ago, never active", nil, now.Add(-days(21)), &recent, true},
		{"no activity in the class at all", nil, joined, nil, false},
	}
	for _, c := range cases {
		f, ok := Silence(r, c.last, c.joined, c.classLast, now)
		if ok != c.want {
			t.Errorf("%s: %v %+v", c.name, ok, f)
		}
	}
	f, _ := Silence(r, at(30), joined, &recent, now)
	if f.Numbers["since_days"] != 30 || f.Numbers["days"] != 21 || f.Records[0].Kind != "activity" {
		t.Errorf("numbers: %+v", f)
	}
	f, _ = Silence(r, nil, now.Add(-days(25.5)), &recent, now)
	if f.Numbers["since_days"] != 25 || f.Records[0].Kind != "joined" {
		t.Errorf("never active: %+v", f)
	}
}

func TestEvaluate(t *testing.T) {
	ids := []uuid.UUID{uuid.New(), uuid.New(), uuid.New(), uuid.New()}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	joined := now.Add(-days(90))
	two := []Attendance{att("absent", 10), att("absent", 3)}
	f := Facts{
		Members: []Member{{ID: ids[3], Joined: joined, Active: true}, {ID: ids[0], Joined: joined, Active: true},
			{ID: ids[1], Joined: joined, Active: false}, {ID: ids[2], Joined: joined, Active: true}},
		Attendance: map[uuid.UUID][]Attendance{ids[0]: two, ids[1]: two, ids[2]: two, ids[3]: two},
		// ids[3] active yesterday, the others never: silence flags ids[0] and ids[2].
		LastActivity: map[uuid.UUID]time.Time{ids[3]: now.Add(-days(1))},
		Snoozes: []Snooze{
			{MemberID: ids[2], Rule: RuleAbsences, Until: now.Add(time.Hour)},
			{MemberID: ids[2], Rule: RuleSilence, Until: now}, // expired at now
		},
	}
	got := Evaluate(Defaults(), f, now)
	if len(got) != 3 || got[0].MemberID != ids[0] || got[1].MemberID != ids[2] || got[2].MemberID != ids[3] {
		t.Fatalf("members: %+v", got)
	}
	rules := func(m MemberFlags) []string {
		var out []string
		for _, fl := range m.Flags {
			out = append(out, fl.Rule)
		}
		return out
	}
	if !slices.Equal(rules(got[0]), []string{"absences", "silence"}) || len(got[0].Snoozed) != 0 {
		t.Errorf("member 0: %+v", got[0])
	}
	// The absences flag snoozed, the expired snooze of silence ignored.
	if !slices.Equal(rules(got[1]), []string{"silence"}) || len(got[1].Snoozed) != 1 || got[1].Snoozed[0].Rule != RuleAbsences {
		t.Errorf("member 2: %+v", got[1])
	}
	if !slices.Equal(rules(got[2]), []string{"absences"}) {
		t.Errorf("member 3: %+v", got[2])
	}
	// Rules switched off flag nothing; a live snooze still lists the member.
	off := Defaults()
	off.Absences.On, off.Silence.On = false, false
	got = Evaluate(off, f, now)
	if len(got) != 1 || got[0].MemberID != ids[2] || len(got[0].Flags) != 0 || got[0].Flags == nil {
		t.Errorf("off: %+v", got)
	}
	// Nothing at all: an empty list, never null.
	if got := Evaluate(Defaults(), Facts{}, now); got == nil || len(got) != 0 {
		t.Errorf("empty: %#v", got)
	}
}
