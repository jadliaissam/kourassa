package engagement

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
)

var (
	bm   = uuid.MustParse("00000000-0000-0000-0000-0000000000a1")
	bo   = uuid.MustParse("00000000-0000-0000-0000-0000000000b2") // not a member
	bt0  = time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC)
	bnow = bt0.AddDate(0, 3, 0)
)

func has(got map[uuid.UUID][]string, id uuid.UUID, b string) bool { return slices.Contains(got[id], b) }

func members() []BadgeMember { return []BadgeMember{{ID: bm, JoinedAt: bt0.AddDate(0, -1, 0)}} }

// sessions builds closed sessions a day apart with the statuses given.
func sessions(member uuid.UUID, statuses ...string) []SessionRecord {
	out := make([]SessionRecord, len(statuses))
	for i, s := range statuses {
		out[i] = SessionRecord{MemberID: member, SessionID: uuid.New(), At: bt0.AddDate(0, 0, i), Closed: true, Status: s}
	}
	return out
}

func TestFirstCheckin(t *testing.T) {
	for _, tc := range []struct {
		name string
		recs []SessionRecord
		want bool
	}{
		{"none", nil, false},
		{"absent only", sessions(bm, "absent", "absent"), false},
		{"excused only", sessions(bm, "excused"), false},
		{"present", sessions(bm, "absent", "present"), true},
		{"late", sessions(bm, "late"), true},
		{"in an open session", []SessionRecord{{MemberID: bm, At: bt0, Closed: false, Status: "present"}}, true},
		{"someone else's", sessions(bo, "present"), false},
	} {
		got := Evaluate(BadgeFacts{Members: members(), Sessions: tc.recs}, bnow)
		if has(got, bm, BadgeFirstCheckin) != tc.want {
			t.Errorf("%s: %v", tc.name, got[bm])
		}
		if len(got[bo]) > 0 {
			t.Errorf("%s: a non-member was awarded %v", tc.name, got[bo])
		}
	}
}

func TestSteady5(t *testing.T) {
	p, l, a, e := "present", "late", "absent", "excused"
	for _, tc := range []struct {
		name string
		recs []SessionRecord
		want bool
	}{
		{"4 in a row", sessions(bm, p, p, p, p), false},
		{"5 in a row", sessions(bm, p, p, p, p, p), true},
		{"late counts", sessions(bm, p, l, p, l, p), true},
		{"a gap breaks the run", sessions(bm, p, p, a, p, p, p), false},
		{"a gap then 5", sessions(bm, p, p, a, p, p, p, p, p), true},
		{"excused neither counts nor breaks", sessions(bm, p, p, e, p, p, p), true},
		{"excused do not count", sessions(bm, p, e, e, p, p), false},
		{"5 then an absence: earned", sessions(bm, p, p, p, p, p, a), true},
	} {
		got := Evaluate(BadgeFacts{Members: members(), Sessions: tc.recs}, bnow)
		if has(got, bm, BadgeSteady5) != tc.want {
			t.Errorf("%s: %v", tc.name, got[bm])
		}
	}
	// Session order, not row order: an absence dated in the middle breaks.
	recs := sessions(bm, p, p, p, p, p, p)
	recs[2].Status = a
	slices.Reverse(recs)
	if got := Evaluate(BadgeFacts{Members: members(), Sessions: recs}, bnow); has(got, bm, BadgeSteady5) {
		t.Errorf("rows out of order: %v", got[bm])
	}
	// An open session is not counted.
	recs = sessions(bm, p, p, p, p, p)
	recs[4].Closed = false
	if got := Evaluate(BadgeFacts{Members: members(), Sessions: recs}, bnow); has(got, bm, BadgeSteady5) {
		t.Errorf("open session counted: %v", got[bm])
	}
}

func TestQuizAce(t *testing.T) {
	q := uuid.New()
	for _, tc := range []struct {
		name string
		at   Attempt
		want bool
	}{
		{"89 %", Attempt{MemberID: bm, QuizID: q, State: "scored", Score: 17.8, Total: 20, Published: true}, false},
		{"90 % exactly", Attempt{MemberID: bm, QuizID: q, State: "scored", Score: 18, Total: 20, Published: true}, true},
		{"90 % of an odd total", Attempt{MemberID: bm, QuizID: q, State: "scored", Score: 9, Total: 10, Published: true}, true},
		{"89.9 %", Attempt{MemberID: bm, QuizID: q, State: "scored", Score: 8.99, Total: 10, Published: true}, false},
		{"100 % unpublished", Attempt{MemberID: bm, QuizID: q, State: "scored", Score: 20, Total: 20, Published: false}, false},
		{"not scored", Attempt{MemberID: bm, QuizID: q, State: "grading", Score: 20, Total: 20, Published: true}, false},
		{"total 0", Attempt{MemberID: bm, QuizID: q, State: "scored", Score: 0, Total: 0, Published: true}, false},
	} {
		got := Evaluate(BadgeFacts{Members: members(), Attempts: []Attempt{tc.at}}, bnow)
		if has(got, bm, BadgeQuizAce) != tc.want {
			t.Errorf("%s: %v", tc.name, got[bm])
		}
	}
}

func TestOnTime3(t *testing.T) {
	at := func(d int) *time.Time { x := bt0.AddDate(0, 0, d); return &x }
	// dl is a deadline on day due, saved on day save (-1: none), extended to
	// day until (-1: none).
	dl := func(due, save, until int) Deadline {
		d := Deadline{MemberID: bm, WorkID: uuid.New(), Due: *at(due)}
		if save >= 0 {
			d.FirstAt = at(save)
		}
		if until >= 0 {
			d.Until = at(until)
		}
		return d
	}
	for _, tc := range []struct {
		name string
		ds   []Deadline
		want bool
	}{
		{"two met", []Deadline{dl(1, 0, -1), dl(2, 1, -1)}, false},
		{"three met", []Deadline{dl(1, 0, -1), dl(2, 1, -1), dl(3, 3, -1)}, true},
		{"a miss in the middle breaks", []Deadline{dl(1, 0, -1), dl(2, -1, -1), dl(3, 3, -1), dl(4, 3, -1)}, false},
		{"a late save breaks", []Deadline{dl(1, 0, -1), dl(2, 3, -1), dl(3, 3, -1), dl(4, 3, -1)}, false},
		{"three after a miss", []Deadline{dl(1, -1, -1), dl(2, 1, -1), dl(3, 3, -1), dl(4, 3, -1)}, true},
		{"an extension makes a late save on time", []Deadline{dl(1, 0, -1), dl(2, 3, 5), dl(6, 6, -1)}, true},
		{"order by the extended deadline", []Deadline{dl(1, 0, -1), dl(2, -1, 50), dl(3, 3, -1), dl(4, 4, -1)}, true},
		{"a pending deadline neither counts nor breaks", []Deadline{dl(1, 0, -1), dl(2, 1, -1), dl(200, -1, -1), dl(3, 3, -1)}, true},
		{"one met early in the future counts", []Deadline{dl(1, 0, -1), dl(2, 1, -1), dl(200, 5, -1)}, true},
		{"before joining is skipped", []Deadline{dl(-60, -1, -1), dl(1, 0, -1), dl(2, 1, -1), dl(3, 3, -1)}, true},
	} {
		got := Evaluate(BadgeFacts{Members: members(), Deadlines: tc.ds}, bnow)
		if has(got, bm, BadgeOnTime3) != tc.want {
			t.Errorf("%s: %v", tc.name, got[bm])
		}
	}
}

func TestReader(t *testing.T) {
	sec := func(items, done int) SectionProgress {
		return SectionProgress{MemberID: bm, SectionID: uuid.New(), Items: items, Done: done}
	}
	for _, tc := range []struct {
		name string
		ss   []SectionProgress
		want bool
	}{
		{"no section", nil, false},
		{"an empty section", []SectionProgress{sec(0, 0)}, false},
		{"one item left", []SectionProgress{sec(3, 2)}, false},
		{"every item of one section", []SectionProgress{sec(3, 1), sec(2, 2)}, true},
		{"a single item", []SectionProgress{sec(1, 1)}, true},
	} {
		got := Evaluate(BadgeFacts{Members: members(), Sections: tc.ss}, bnow)
		if has(got, bm, BadgeReader) != tc.want {
			t.Errorf("%s: %v", tc.name, got[bm])
		}
	}
}

func TestParticipant(t *testing.T) {
	marks := func(plus, minus int) []Mark {
		var out []Mark
		for range plus {
			out = append(out, Mark{MemberID: bm, Value: 1})
		}
		for range minus {
			out = append(out, Mark{MemberID: bm, Value: -1})
		}
		return out
	}
	for _, tc := range []struct {
		name string
		ms   []Mark
		want bool
	}{
		{"4", marks(4, 0), false},
		{"5", marks(5, 0), true},
		{"4 and minus marks", marks(4, 3), false},
		{"5 and a minus mark", marks(5, 1), true},
	} {
		got := Evaluate(BadgeFacts{Members: members(), Marks: tc.ms}, bnow)
		if has(got, bm, BadgeParticipant) != tc.want {
			t.Errorf("%s: %v", tc.name, got[bm])
		}
	}
}

func TestEvaluateOrderAndMembers(t *testing.T) {
	f := BadgeFacts{
		Members:  members(),
		Sessions: sessions(bm, "present"),
		Marks:    []Mark{{bm, 1}, {bm, 1}, {bm, 1}, {bm, 1}, {bm, 1}, {bo, 1}, {bo, 1}, {bo, 1}, {bo, 1}, {bo, 1}},
		Sections: []SectionProgress{{MemberID: bm, Items: 1, Done: 1}},
	}
	got := Evaluate(f, bnow)
	if want := []string{BadgeFirstCheckin, BadgeReader, BadgeParticipant}; !slices.Equal(got[bm], want) {
		t.Errorf("got %v, want %v (catalogue order)", got[bm], want)
	}
	if _, ok := got[bo]; ok {
		t.Errorf("a non-member was evaluated: %v", got[bo])
	}
}

func TestRank(t *testing.T) {
	a, b, c, d := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	sorted, ranks := Rank([]Entry{{a, "Ali", 10}, {b, "Badr", 30}, {c, "Chama", 10}, {d, "Dina", 5}})
	var names []string
	for _, e := range sorted {
		names = append(names, e.Name)
	}
	if !slices.Equal(names, []string{"Badr", "Ali", "Chama", "Dina"}) || !slices.Equal(ranks, []int{1, 2, 2, 4}) {
		t.Errorf("%v %v", names, ranks)
	}
}
