package students_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/overview"
	"github.com/jadliaissam/kourassa/backend/internal/risk"
	"github.com/jadliaissam/kourassa/backend/internal/students"
)

// cohort is the class of the read's figures tests: eight closed sessions and
// members with hand-set records, grades, marks, groups, a mute and a claim.
type cohort struct {
	class                                          uuid.UUID
	ana, chaima, driss, elodie, farid, gina, hamid uuid.UUID
	pending, removed                               uuid.UUID
	td1, td2, tp1                                  uuid.UUID
}

func (f *fixture) cohort(t *testing.T) cohort {
	t.Helper()
	c := cohort{class: f.class(t)}
	c.ana = f.member(t, c.class, "Ana", "active")
	c.chaima = f.member(t, c.class, "Chaima", "active")
	c.driss = f.member(t, c.class, "Driss", "active")
	c.elodie = f.member(t, c.class, "Élodie", "active")
	c.farid = f.member(t, c.class, "Farid", "active")
	c.gina = f.member(t, c.class, "Gina", "active")
	c.hamid = f.member(t, c.class, "Hamid", "active")
	c.pending = f.member(t, c.class, "Pending", "pending")
	c.removed = f.member(t, c.class, "Removed", "removed")
	ss := f.sessions(t, c.class, 8)
	f.records(t, c.class, ss, c.ana, "pppppppp")     // 100 %
	f.records(t, c.class, ss, c.chaima, "pppaaaaa")  // 3 of 8: 37.5 %, under 70
	f.records(t, c.class, ss, c.driss, "pa------")   // 1 of 2: 50 %, under 4 counted sessions: not under 70
	f.records(t, c.class, ss, c.elodie, "eeeeeeee")  // all excused: no rate
	f.records(t, c.class, ss, c.gina, "aaaaaaaa")    // disabled account: never under 70, never flagged
	f.records(t, c.class, ss, c.hamid, "pplllaee")   // 5 of 6 counted
	f.records(t, c.class, ss, c.removed, "aaaaaaaa") // a removed member's records are not shown
	// An open session's absences do not count.
	open := db.NewID()
	f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, status, opened_at, ends_at, late_after_minutes, secret, created_by)
		VALUES ($1, $2, $3, 'open', $4, $5, 10, decode(repeat('ab', 32), 'hex'), $6)`, open, f.world.A.Org.ID, c.class, f.ago(1), f.now.Add(time.Hour), f.world.A.Professor.ID)
	f.exec(t, `INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, source) VALUES ($1, $2, $3, $4, 'absent', 'manual')`, open, c.ana, c.class, f.world.A.Org.ID)
	f.exec(t, `UPDATE accounts SET status = 'disabled' WHERE id = $1`, f.accountOf(t, c.gina))

	f.marks(t, c.class, c.ana, 3, 1)
	f.marks(t, c.class, c.chaima, 0, 2)
	f.marks(t, c.class, c.removed, 5, 0)

	cat := f.category(t, c.class, "Contrôles")
	c1, c2 := f.column(t, c.class, cat, "Contrôle 1"), f.column(t, c.class, cat, "Contrôle 2")
	f.grade(t, c.class, c1, c.ana, 16)
	f.grade(t, c.class, c2, c.ana, 14) // 15
	f.grade(t, c.class, c1, c.chaima, 8)
	f.grade(t, c.class, c2, c.chaima, 9) // 8.5
	f.grade(t, c.class, c1, c.driss, 10) // exactly 10: not under

	c.td1, c.td2, c.tp1 = f.group(t, c.class, "td", "TD1"), f.group(t, c.class, "td", "TD2"), f.group(t, c.class, "tp", "TP1")
	f.join(t, c.class, c.td1, c.ana, "td")
	f.join(t, c.class, c.td1, c.chaima, "td")
	f.join(t, c.class, c.td2, c.driss, "td")
	f.join(t, c.class, c.tp1, c.ana, "tp")
	f.join(t, c.class, c.td1, c.removed, "td")

	f.exec(t, `UPDATE class_members SET chat_muted_at = $2 WHERE id = $1`, c.hamid, f.ago(5))
	// An expired mute is not a mute.
	f.exec(t, `UPDATE class_members SET chat_muted_at = $2, chat_muted_until = $3 WHERE id = $1`, c.farid, f.ago(50), f.ago(10))
	return c
}

// claim adds an official-list entry claimed by the member (or unclaimed).
func (f *fixture) claim(t *testing.T, class uuid.UUID, name string, member *uuid.UUID) {
	t.Helper()
	f.exec(t, `INSERT INTO roster_entries (id, org_id, class_id, institutional_id, name, claimed_by) VALUES ($1, $2, $3, $4, $5, $6)`,
		db.NewID(), f.world.A.Org.ID, class, uuid.NewString()[:8], name, member)
}

// The figures agree with the screens they summarise.
func TestStudentsFigures(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	l := f.list(t, c.class, "?limit=100")

	if l.Total != 7 || len(l.Students) != 7 || l.From != 1 || l.Next != "" {
		t.Fatalf("total %d page %d from %d next %q", l.Total, len(l.Students), l.From, l.Next)
	}
	if byID(l, c.pending) != nil || byID(l, c.removed) != nil {
		t.Errorf("a pending or removed member is listed")
	}
	// By name without accents: Ana, Chaima, Driss, Élodie, Farid, Gina, Hamid.
	var names []string
	for _, s := range l.Students {
		names = append(names, s.DisplayName)
	}
	if want := []string{"Ana", "Chaima", "Driss", "Élodie", "Farid", "Gina", "Hamid"}; !slices.Equal(names, want) {
		t.Errorf("order %v", names)
	}

	// Attendance, by hand.
	for _, tc := range []struct {
		m        uuid.UUID
		rate     *float64
		att, cnt int
	}{
		{c.ana, ptr(100.0), 8, 8}, {c.chaima, ptr(37.5), 3, 8}, {c.driss, ptr(50.0), 1, 2}, {c.elodie, nil, 0, 0},
		{c.farid, nil, 0, 0}, {c.gina, ptr(0.0), 0, 8}, {c.hamid, ptr(83.3), 5, 6},
	} {
		a := byID(l, tc.m).Attendance
		if (tc.rate == nil) != (a.Rate == nil) || (tc.rate != nil && !near(a.Rate, *tc.rate)) || a.Attended != tc.att || a.Counted != tc.cnt {
			t.Errorf("%s attendance %+v, want %v %d/%d", byID(l, tc.m).DisplayName, a, tc.rate, tc.att, tc.cnt)
		}
	}
	// ... and against the member page's own rate (a fraction), and the gradebook.
	cl := f.classRow(t, c.class)
	book, err := grading.LoadBook(context.Background(), dbq.New(f.owner), cl, f.now)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range book.Students {
		s := byID(l, b.MemberID)
		if (b.FinalRounded == nil) != (s.Average == nil) || (b.FinalRounded != nil && !near(s.Average, *b.FinalRounded)) {
			t.Errorf("%s average %v, gradebook %v", s.DisplayName, s.Average, b.FinalRounded)
		}
	}
	if !near(byID(l, c.ana).Average, 15) || !near(byID(l, c.chaima).Average, 8.5) || !near(byID(l, c.driss).Average, 10) || byID(l, c.farid).Average != nil {
		t.Errorf("averages ana %v chaima %v driss %v farid %v", byID(l, c.ana).Average, byID(l, c.chaima).Average, byID(l, c.driss).Average, byID(l, c.farid).Average)
	}
	// Participation: the removed member's marks are not here.
	if m := byID(l, c.ana).Marks; m != (students.Participation{Plus: 3, Minus: 1, Net: 2}) {
		t.Errorf("ana marks %+v", m)
	}
	if m := byID(l, c.chaima).Marks; m != (students.Participation{Minus: 2, Net: -2}) {
		t.Errorf("chaima marks %+v", m)
	}
	if m := byID(l, c.farid).Marks; m != (students.Participation{}) {
		t.Errorf("farid marks %+v", m)
	}
	// Groups, the mute (an expired one is none), the status.
	if gs := byID(l, c.ana).Groups; len(gs) != 2 || gs[0].Name != "TD1" || gs[1].Name != "TP1" {
		t.Errorf("ana groups %+v", gs)
	}
	if h := byID(l, c.hamid); !h.Muted || h.MutedAt == nil || h.MutedUntil != nil || h.Status != "active" {
		t.Errorf("hamid %+v", h)
	}
	if fa := byID(l, c.farid); fa.Muted || fa.MutedAt != nil {
		t.Errorf("an expired mute reads as none: %+v", fa)
	}
	if g := byID(l, c.gina); g.AccountActive || len(g.Flags) != 0 {
		t.Errorf("gina %+v", g)
	}

	// The risk flags are the at-risk rules' own, one evaluation, and the member page's rate agrees.
	facts, err := risk.LoadFacts(context.Background(), dbq.New(f.owner), cl, f.now)
	if err != nil {
		t.Fatal(err)
	}
	flagged := 0
	want := map[uuid.UUID][]string{}
	for _, m := range risk.Evaluate(risk.Defaults(), facts, f.now) {
		for _, fl := range m.Flags {
			want[m.MemberID] = append(want[m.MemberID], fl.Rule)
		}
	}
	for _, s := range l.Students {
		if !slices.Equal(append([]string{}, s.Flags...), append([]string{}, want[s.ID]...)) {
			t.Errorf("%s flags %v, rules %v", s.DisplayName, s.Flags, want[s.ID])
		}
		flagged += btoi(len(s.Flags) > 0)
	}
	if !l.RiskEnabled || flagged == 0 || !slices.Contains(byID(l, c.chaima).Flags, risk.RuleAbsences) {
		t.Errorf("chaima, 5 unexcused absences, is flagged: %v (risk %v)", byID(l, c.chaima).Flags, l.RiskEnabled)
	}
	if l.Counts.Flagged != flagged {
		t.Errorf("flagged count %d, %d", l.Counts.Flagged, flagged)
	}
	f.exec(t, `INSERT INTO class_risk (class_id, org_id, enabled, rules, updated_by) VALUES ($1, $2, false, '{}', $3)`, c.class, f.world.A.Org.ID, f.world.A.Professor.ID)
	off := f.list(t, c.class, "?limit=100")
	if off.RiskEnabled || off.Counts.Flagged != 0 || len(byID(off, c.chaima).Flags) != 0 {
		t.Errorf("risk off: %v %d %v", off.RiskEnabled, off.Counts.Flagged, byID(off, c.chaima).Flags)
	}
}

// The class's own risk settings and a snooze decide the flags.
func TestStudentsRiskSettings(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	rules := risk.Defaults()
	rules.Absences = risk.AbsencesRule{On: true, Count: 5, Rate: 0}
	rules.Deadlines.On, rules.Grades.On, rules.Silence.On = false, false, false
	raw, err := json.Marshal(rules)
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO class_risk (class_id, org_id, enabled, rules, updated_by) VALUES ($1, $2, true, $3, $4)`, c.class, f.world.A.Org.ID, raw, f.world.A.Professor.ID)
	flags := func() map[uuid.UUID][]string {
		out := map[uuid.UUID][]string{}
		for _, s := range f.list(t, c.class, "?limit=100").Students {
			out[s.ID] = s.Flags
		}
		return out
	}
	// Five unexcused absences or more: Chaima (5) only; Gina's account is disabled.
	got := flags()
	if !slices.Equal(got[c.chaima], []string{risk.RuleAbsences}) {
		t.Errorf("chaima %v", got[c.chaima])
	}
	for _, m := range []uuid.UUID{c.ana, c.driss, c.elodie, c.farid, c.gina, c.hamid} {
		if len(got[m]) != 0 {
			t.Errorf("%v flagged %v", m, got[m])
		}
	}
	// The same evaluation as the rules' own.
	facts, err := risk.LoadFacts(context.Background(), dbq.New(f.owner), f.classRow(t, c.class), f.now)
	if err != nil {
		t.Fatal(err)
	}
	for _, mf := range risk.Evaluate(rules, facts, f.now) {
		if len(mf.Flags) != 1 || !slices.Equal(got[mf.MemberID], []string{mf.Flags[0].Rule}) {
			t.Errorf("rules flag %v, list %v", mf.Flags, got[mf.MemberID])
		}
	}
	if l := f.list(t, c.class, "?flagged=1"); l.Total != 1 || l.Counts.Flagged != 1 {
		t.Errorf("flagged filter %d, count %d", l.Total, l.Counts.Flagged)
	}
	// A live snooze hides the flag; an ended one does not.
	f.exec(t, `INSERT INTO member_flag_snoozes (member_id, class_id, org_id, rule, until, snoozed_by) VALUES ($1, $2, $3, 'absences', $4, $5)`,
		c.chaima, c.class, f.world.A.Org.ID, f.now.Add(24*time.Hour), f.world.A.Professor.ID)
	if got := flags(); len(got[c.chaima]) != 0 {
		t.Errorf("snoozed flag shown: %v", got[c.chaima])
	}
	if l := f.list(t, c.class, ""); l.Counts.Flagged != 0 {
		t.Errorf("snoozed flag counted: %d", l.Counts.Flagged)
	}
	f.exec(t, `UPDATE member_flag_snoozes SET until = $1 WHERE member_id = $2`, f.ago(1), c.chaima)
	if got := flags(); !slices.Equal(got[c.chaima], []string{risk.RuleAbsences}) {
		t.Errorf("ended snooze: %v", got[c.chaima])
	}
}

func ptr[T any](v T) *T { return &v }

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// The under-70 figure is the overview's, and the rate is the member page's.
func TestStudentsAgreeWithOverviewAndMemberPage(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, f.authn)
	overview.New(f.api).WithClock(func() time.Time { return f.now }).Routes(reg)
	classes.New(f.api).Routes(reg)
	l := f.list(t, c.class, "?limit=100")
	rec := authzGet(mux, fmt.Sprintf("/app/classes/%s/overview", c.class), f.world.ProfA)
	o := decode[overview.Overview](t, rec)
	if o.Attendance.UnderRate != 1 || l.Counts.LowAttendance != o.Attendance.UnderRate {
		t.Errorf("under 70: list %d, overview %d (chaima only)", l.Counts.LowAttendance, o.Attendance.UnderRate)
	}
	if got := f.list(t, c.class, "?low_attendance=1"); got.Total != 1 || got.Students[0].ID != c.chaima {
		t.Errorf("low attendance filter %+v", got.Students)
	}
	for _, m := range []uuid.UUID{c.ana, c.chaima, c.driss, c.hamid} {
		rec := authzGet(mux, fmt.Sprintf("/app/classes/%s/members/%s", c.class, m), f.world.ProfA)
		d := decode[struct {
			Attendance struct {
				Rate *float64 `json:"rate"`
			} `json:"attendance"`
			Participation struct{ Net int } `json:"participation"`
		}](t, rec)
		s := byID(l, m)
		if d.Attendance.Rate == nil || s.Attendance.Rate == nil || *s.Attendance.Rate-*d.Attendance.Rate*100 > 0.06 || *d.Attendance.Rate*100-*s.Attendance.Rate > 0.06 {
			t.Errorf("%s: list %v, member page %v", s.DisplayName, s.Attendance.Rate, d.Attendance.Rate)
		}
		if d.Participation.Net != s.Marks.Net {
			t.Errorf("%s participation %d, member page %d", s.DisplayName, s.Marks.Net, d.Participation.Net)
		}
	}
}

func authzGet(h http.Handler, path string, c *http.Cookie) *httptestRecorder {
	return request(h, "GET", path, "", c)
}

// The filters, their counts and the totals.
func TestStudentsFiltersAndCounts(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	// An official list of three entries: Ana and Chaima are matched.
	f.claim(t, c.class, "Ana", &c.ana)
	f.claim(t, c.class, "Chaima", &c.chaima)
	f.claim(t, c.class, "Inconnu", nil)

	l := f.list(t, c.class, "")
	want := students.Counts{All: 7, Pending: 1, NoGroup: students.NoGroup{Cours: 7, TD: 4, TP: 6}, LowAttendance: 1, LowAverage: 1, Muted: 1, Unmatched: 5, Flagged: l.Counts.Flagged}
	if l.Counts != want {
		t.Errorf("counts %+v, want %+v", l.Counts, want)
	}
	if !l.HasRoster || l.Total != 7 || len(l.Students) != 10 && len(l.Students) != 7 {
		t.Errorf("has_roster %v total %d", l.HasRoster, l.Total)
	}
	if m := byID(l, c.ana).Matched; m == nil || !*m {
		t.Errorf("ana matched %v", m)
	}
	if m := byID(l, c.farid).Matched; m == nil || *m {
		t.Errorf("farid matched %v", m)
	}
	if len(l.Groups) != 3 || l.Groups[0].Kind != "td" || l.Groups[0].Name != "TD1" || l.Groups[0].Members != 2 || l.Groups[1].Members != 1 || l.Groups[2].Kind != "tp" || l.Groups[2].Members != 1 {
		t.Errorf("groups %+v (the removed member is not counted)", l.Groups)
	}

	for _, tc := range []struct {
		query string
		want  []uuid.UUID
	}{
		{"?group=" + c.td1.String(), []uuid.UUID{c.ana, c.chaima}},
		{"?group=" + c.td2.String(), []uuid.UUID{c.driss}},
		{"?no_group=tp", []uuid.UUID{c.chaima, c.driss, c.elodie, c.farid, c.gina, c.hamid}},
		{"?no_group=td", []uuid.UUID{c.elodie, c.farid, c.gina, c.hamid}},
		{"?low_attendance=1", []uuid.UUID{c.chaima}},
		{"?low_average=1", []uuid.UUID{c.chaima}},
		{"?muted=1", []uuid.UUID{c.hamid}},
		{"?unmatched=1", []uuid.UUID{c.driss, c.elodie, c.farid, c.gina, c.hamid}},
		{"?q=elo", []uuid.UUID{c.elodie}},
		{"?q=%C3%89LO", []uuid.UUID{c.elodie}},
		{"?low_attendance=1&low_average=1", []uuid.UUID{c.chaima}},
		{"?group=" + c.td1.String() + "&muted=1", nil},
		{"?flagged=true&low_attendance=1", []uuid.UUID{c.chaima}},
	} {
		got := f.list(t, c.class, tc.query)
		var ids []uuid.UUID
		for _, s := range got.Students {
			ids = append(ids, s.ID)
		}
		slices.SortFunc(ids, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
		w := slices.Clone(tc.want)
		slices.SortFunc(w, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
		if !slices.Equal(ids, w) || got.Total != len(w) {
			t.Errorf("%s: %d students %v, want %d", tc.query, got.Total, ids, len(w))
		}
		// The counts do not move with the filter.
		if got.Counts != l.Counts {
			t.Errorf("%s: counts %+v", tc.query, got.Counts)
		}
	}

	// Without an official list nobody is unmatched and matched is null.
	g := newFixture(t)
	gc := g.cohort(t)
	nl := g.list(t, gc.class, "?unmatched=1")
	if nl.HasRoster || nl.Total != 0 || nl.Counts.Unmatched != 0 {
		t.Errorf("no list: %+v", nl.Counts)
	}
	if m := byID(g.list(t, gc.class, ""), gc.ana).Matched; m != nil {
		t.Errorf("matched %v without a list", m)
	}
	// An entry that was removed from the list is not an official entry.
	g.exec(t, `INSERT INTO roster_entries (id, org_id, class_id, institutional_id, name, state) VALUES ($1, $2, $3, 'X1', 'Parti', 'removed')`, db.NewID(), g.world.A.Org.ID, gc.class)
	if g.list(t, gc.class, "").HasRoster {
		t.Errorf("a removed entry makes a list")
	}
}

// Sorts, nulls last, and keyset pages walk the whole list once.
func TestStudentsSortAndPages(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	order := func(query string) []string {
		var out []string
		for _, s := range f.list(t, c.class, query).Students {
			out = append(out, s.DisplayName)
		}
		return out
	}
	// Students with the same key are in id order (random here): each expected
	// group holds the names of one key, in any order among themselves.
	sameGroups := func(got []string, want [][]string) bool {
		i := 0
		for _, g := range want {
			if i+len(g) > len(got) {
				return false
			}
			part := slices.Clone(got[i : i+len(g)])
			slices.Sort(part)
			w := slices.Clone(g)
			slices.Sort(w)
			if !slices.Equal(part, w) {
				return false
			}
			i += len(g)
		}
		return i == len(got)
	}
	for _, tc := range []struct {
		query string
		want  [][]string
	}{
		{"?sort=name", [][]string{{"Ana"}, {"Chaima"}, {"Driss"}, {"Élodie"}, {"Farid"}, {"Gina"}, {"Hamid"}}},
		{"?dir=desc", [][]string{{"Hamid"}, {"Gina"}, {"Farid"}, {"Élodie"}, {"Driss"}, {"Chaima"}, {"Ana"}}},
		{"?sort=attendance", [][]string{{"Gina"}, {"Chaima"}, {"Driss"}, {"Hamid"}, {"Ana"}, {"Élodie", "Farid"}}},
		{"?sort=attendance&dir=desc", [][]string{{"Ana"}, {"Hamid"}, {"Driss"}, {"Chaima"}, {"Gina"}, {"Élodie", "Farid"}}},
		{"?sort=average", [][]string{{"Chaima"}, {"Driss"}, {"Ana"}, {"Élodie", "Farid", "Gina", "Hamid"}}},
		{"?sort=average&dir=desc", [][]string{{"Ana"}, {"Driss"}, {"Chaima"}, {"Élodie", "Farid", "Gina", "Hamid"}}},
		{"?sort=participation", [][]string{{"Chaima"}, {"Driss", "Élodie", "Farid", "Gina", "Hamid"}, {"Ana"}}},
		{"?sort=participation&dir=desc", [][]string{{"Ana"}, {"Driss", "Élodie", "Farid", "Gina", "Hamid"}, {"Chaima"}}},
	} {
		if got := order(tc.query); !sameGroups(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.query, got, tc.want)
		}
	}
	// By join date: the members were created in order.
	f.exec(t, `UPDATE class_members SET joined_at = now() - (random() * interval '1 day') WHERE class_id = $1`, c.class)
	f.exec(t, `UPDATE class_members SET joined_at = $2 WHERE id = $1`, c.hamid, f.ago(1000))
	if got := order("?sort=joined"); got[0] != "Hamid" {
		t.Errorf("joined: %v", got)
	}

	// Keyset pages of 3 in every sort and direction: each student once.
	for _, sortBy := range []string{"name", "attendance", "average", "participation", "joined"} {
		for _, dir := range []string{"asc", "desc"} {
			seen := map[uuid.UUID]bool{}
			cursor, pages, from := "", 0, 1
			for {
				q := fmt.Sprintf("?sort=%s&dir=%s&limit=3", sortBy, dir)
				if cursor != "" {
					q += "&cursor=" + cursor
				}
				l := f.list(t, c.class, q)
				if l.Total != 7 || l.From != from {
					t.Fatalf("%s %s page %d: total %d from %d, want 7 and %d", sortBy, dir, pages, l.Total, l.From, from)
				}
				for _, s := range l.Students {
					if seen[s.ID] {
						t.Errorf("%s %s: %s twice", sortBy, dir, s.DisplayName)
					}
					seen[s.ID] = true
				}
				from += len(l.Students)
				pages++
				if l.Next == "" {
					break
				}
				cursor = l.Next
				if pages > 5 {
					t.Fatal("too many pages")
				}
			}
			if len(seen) != 7 || pages != 3 {
				t.Errorf("%s %s: %d students in %d pages", sortBy, dir, len(seen), pages)
			}
		}
	}
	// An empty page: the cursor past the end, and a filter with no match.
	if l := f.list(t, c.class, "?muted=1&group="+c.td1.String()); l.Total != 0 || l.From != 0 || l.Next != "" || l.Students == nil || len(l.Students) != 0 {
		t.Errorf("empty: %+v", l)
	}
	// Default page size.
	big := f.class(t)
	for i := range 25 {
		f.member(t, big, fmt.Sprintf("Etudiant %02d", i), "active")
	}
	if l := f.list(t, big, ""); len(l.Students) != students.DefaultLimit || l.Total != 25 || l.Next == "" {
		t.Errorf("default page: %d of %d", len(l.Students), l.Total)
	}
}

// A cursor stays valid when the data moves: the next page starts after its
// student, and carries no name or figure.
func TestStudentsCursorStable(t *testing.T) {
	f := newFixture(t)
	c := f.class(t)
	var ms []uuid.UUID
	for i := range 9 {
		ms = append(ms, f.member(t, c, fmt.Sprintf("N%d", i), "active"))
	}
	first := f.list(t, c, "?limit=3")
	if raw, err := base64.RawURLEncoding.DecodeString(first.Next); err != nil || strings.Contains(string(raw), "N2") || strings.Contains(strings.ToLower(string(raw)), "n2") {
		t.Errorf("the cursor carries a name: %q %v", raw, err)
	}
	// A member before the cursor joins and one on the next page leaves: no repeat, no skip of the others.
	f.member(t, c, "A early", "active")
	f.exec(t, `UPDATE class_members SET status = 'removed' WHERE id = $1`, ms[4])
	second := f.list(t, c, "?limit=3&cursor="+first.Next)
	var names []string
	for _, s := range second.Students {
		names = append(names, s.DisplayName)
	}
	if !slices.Equal(names, []string{"N3", "N5", "N6"}) || second.From != 5 || second.Total != 9 {
		t.Errorf("second page %v from %d total %d", names, second.From, second.Total)
	}
	// The cursor's student left: the page starts at the served count, without an error.
	f.exec(t, `UPDATE class_members SET status = 'removed' WHERE id = $1`, ms[2])
	third := f.list(t, c, "?limit=3&cursor="+first.Next)
	if len(third.Students) != 3 || third.Total != 8 {
		t.Errorf("after the cursor's student left: %d students of %d", len(third.Students), third.Total)
	}
}

func TestStudentsBadParameters(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	other := f.class(t)
	g := f.group(t, other, "td", "Ailleurs")
	for _, q := range []string{
		"?sort=name2", "?dir=up", "?limit=0", "?limit=101", "?limit=x", "?group=x", "?group=" + uuid.NewString(), "?group=" + g.String(),
		"?no_group=lab", "?no_group=td&group=" + c.td1.String(), "?muted=2", "?low_average=yes", "?cursor=!!", "?cursor=e30",
		"?q=" + strings.Repeat("a", 101),
	} {
		rec := f.get(c.class, q, f.world.ProfA)
		if rec.Code != 400 {
			t.Errorf("%s: %d %s", q, rec.Code, rec.Body.String())
		}
	}
	// A cursor of another sort or direction is refused.
	l := f.list(t, c.class, "?limit=2")
	for _, q := range []string{"&sort=attendance", "&dir=desc"} {
		if rec := f.get(c.class, "?limit=2&cursor="+l.Next+q, f.world.ProfA); rec.Code != 400 {
			t.Errorf("cursor with %s: %d", q, rec.Code)
		}
	}
	if f.get(c.class, "?limit=100&q="+strings.Repeat("a", 100), f.world.ProfA).Code != 200 {
		t.Errorf("a 100-character q is fine")
	}
}

// The statements do not grow with the class, and the read is bounded.
func TestStudentsLargeClass(t *testing.T) {
	f := newFixture(t)
	a, prof := f.world.A.Org.ID, f.world.A.Professor.ID
	c := f.cohort(t)
	statements := func() int64 {
		before := f.counter.Count()
		if rec := f.get(c.class, "?limit=50", f.world.ProfA); rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		return f.counter.Count() - before
	}
	few := statements()
	for _, sql := range []string{
		`INSERT INTO accounts (id, kind, org_id, email, display_name) SELECT gen_random_uuid(), 'student', $1, 'big' || g || '@univ.test', 'Big ' || g FROM generate_series(1, 300) g WHERE $2::uuid IS NOT NULL`,
		`INSERT INTO class_members (id, org_id, class_id, account_id, status) SELECT gen_random_uuid(), $1, $2, id, 'active' FROM accounts WHERE org_id = $1 AND display_name LIKE 'Big %'`,
		`INSERT INTO attendance_sessions (id, org_id, class_id, status, opened_at, ends_at, late_after_minutes, secret, created_by, closed_at)
		   SELECT gen_random_uuid(), $1, $2, 'closed', now() - make_interval(hours => 200 + g), now() - make_interval(hours => 198 + g), 10, decode(repeat('ab', 32), 'hex'), $3, now() - make_interval(hours => 198 + g)
		   FROM generate_series(1, 30) g`,
		`INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, source)
		   SELECT s.id, m.id, m.class_id, m.org_id, (ARRAY['present','present','present','late','absent','excused'])[1 + ((hashtext(s.id::text || m.id::text) & 2147483647) % 6)], 'manual'
		   FROM attendance_sessions s JOIN class_members m ON m.class_id = s.class_id WHERE s.class_id = $2 AND s.status = 'closed' AND $1::uuid IS NOT NULL AND m.status = 'active'
		   ON CONFLICT DO NOTHING`,
		`INSERT INTO participation_marks (id, org_id, class_id, member_id, value, created_by) SELECT gen_random_uuid(), $1, $2, m.id, 1, $3 FROM class_members m WHERE m.class_id = $2 AND m.status = 'active'`,
		`INSERT INTO member_groups (member_id, group_id, class_id, org_id, kind) SELECT m.id, g.id, m.class_id, m.org_id, g.kind FROM class_members m JOIN class_groups g ON g.class_id = m.class_id AND g.kind = 'tp' WHERE m.class_id = $2 AND $1::uuid IS NOT NULL AND $3::uuid IS NOT NULL ON CONFLICT DO NOTHING`,
	} {
		args := []any{a, c.class, prof}
		for n := 3; n > 0 && !strings.Contains(sql, fmt.Sprintf("$%d", n)); n-- {
			args = args[:n-1]
		}
		f.exec(t, sql, args...)
	}
	f.exec(t, `ANALYZE`)
	many := statements()
	if many != few {
		t.Errorf("statements: %d on a small class, %d on 300 more members", few, many)
	}
	var best time.Duration = time.Hour
	for range 5 {
		t0 := time.Now()
		l := f.list(t, c.class, "?limit=50&sort=attendance")
		if d := time.Since(t0); d < best {
			best = d
		}
		if l.Total != 307 || len(l.Students) != 50 || l.Next == "" {
			t.Fatalf("total %d page %d", l.Total, len(l.Students))
		}
	}
	t.Logf("%d statements, best of 5 at 307 members: %v", many, best)
	if best > 2*time.Second {
		t.Errorf("read took %v", best)
	}
	// A page's payload is bounded by the limit, not by the class.
	rec := f.get(c.class, "?limit=100", f.world.ProfA)
	if rec.Body.Len() > 120_000 {
		t.Errorf("a page of 100 weighs %d bytes", rec.Body.Len())
	}
	// Truncation: over the cap the first Cap by name are read, flagged.
	if testing.Short() {
		return
	}
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name) SELECT gen_random_uuid(), 'student', $1, 'cap' || g || '@univ.test', 'Cap ' || g FROM generate_series(1, 1750) g WHERE $2::uuid IS NOT NULL`, a, c.class)
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) SELECT gen_random_uuid(), $1, $2, id, 'active' FROM accounts WHERE org_id = $1 AND display_name LIKE 'Cap %'`, a, c.class)
	// A student who sorts first by name but last by id, with 8 absences: the
	// list's cap and the at-risk rules' read the same students, so the flag shows.
	late := uuid.MustParse("ffffffff-ffff-4fff-8fff-ffffffffffff")
	acct := db.NewID()
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name) VALUES ($1, 'student', $2, 'aaa@univ.test', '0 Absent')`, acct, a)
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, late, a, c.class, acct)
	f.exec(t, `INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, source)
		SELECT id, $1, class_id, org_id, 'absent', 'manual' FROM attendance_sessions WHERE class_id = $2 AND status = 'closed' ON CONFLICT DO NOTHING`, late, c.class)
	l := f.list(t, c.class, "?limit=100")
	if !l.Capped || l.Total != students.Cap {
		t.Errorf("capped %v total %d", l.Capped, l.Total)
	}
	if first := l.Students[0]; first.ID != late || !slices.Contains(first.Flags, risk.RuleAbsences) {
		t.Errorf("the first student by name (last by id) is %s with flags %v", first.DisplayName, first.Flags)
	}
}
