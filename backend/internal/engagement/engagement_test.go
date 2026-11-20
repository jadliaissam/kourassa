package engagement

import (
	"errors"
	"maps"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

func TestParseRules(t *testing.T) {
	full := `"attendance_present":2,"attendance_late":1,"quiz_submitted":3,"quiz_pass":2,"lab_on_time":3,"assignment_on_time":3,"material_done":1,"participation_plus":1`
	for _, tc := range []struct {
		name, body string
		ok         bool
	}{
		{"the preset", `{` + full + `,"participation_minus":0}`, true},
		{"bounds 0 and 100", `{"attendance_present":0,"attendance_late":100,"quiz_submitted":0,"quiz_pass":0,"lab_on_time":0,"assignment_on_time":0,"material_done":0,"participation_plus":0,"participation_minus":100}`, true},
		{"101", `{` + full + `,"participation_minus":101}`, false},
		{"negative", `{` + full + `,"participation_minus":-1}`, false},
		{"fraction", `{` + full + `,"participation_minus":1.5}`, false},
		{"1.0", `{` + full + `,"participation_minus":1.0}`, false},
		{"exponent", `{` + full + `,"participation_minus":1e1}`, false},
		{"string", `{` + full + `,"participation_minus":"1"}`, false},
		{"null", `{` + full + `,"participation_minus":null}`, false},
		{"boolean", `{` + full + `,"participation_minus":true}`, false},
		{"unknown key", `{` + full + `,"participation_minus":0,"login":5}`, false},
		{"missing key", `{` + full + `}`, false},
		{"duplicate key overriding", `{` + full + `,"participation_minus":0,"participation_minus":200}`, false},
		{"array", `[1,2]`, false},
		{"null body", `null`, false},
		{"huge", `{` + full + `,"participation_minus":99999999999999999999}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := ParseRules([]byte(tc.body))
			if tc.ok {
				if err != nil || len(r) != len(Kinds) {
					t.Fatalf("got %v %v, want valid", r, err)
				}
				return
			}
			var he *httpx.Error
			if err == nil || !errors.As(err, &he) || he.Status != http.StatusBadRequest || he.Code != "invalid_rules" {
				t.Fatalf("got %v %v, want 400 invalid_rules", r, err)
			}
		})
	}
	if r, err := ParseRules([]byte(`{` + full + `,"participation_minus":0}`)); err != nil || !maps.Equal(r, Preset()) {
		t.Fatalf("the preset's body is not the preset: %v", r)
	}
}

func TestStoredRules(t *testing.T) {
	if !maps.Equal(StoredRules(nil), Preset()) {
		t.Fatal("no row is not the preset")
	}
	r := StoredRules([]byte(`{"attendance_present":5,"quiz_pass":101,"material_done":"x","login":3}`))
	if len(r) != len(Kinds) || r[AttendancePresent] != 5 || r[QuizPass] != 0 || r[MaterialDone] != 0 || r[AttendanceLate] != 0 {
		t.Fatalf("lenient read: %v", r)
	}
}

func ptr(t time.Time) *time.Time { return &t }

// TestCompute: each event of the catalogue on tables.
func TestCompute(t *testing.T) {
	a, b, gone, pending := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	q1, q2, q3, lab, lab2, asg, asg2 := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	members := []Member{{a, "active"}, {b, "active"}, {gone, "removed"}, {pending, "pending"}}
	due := time.Date(2026, 10, 12, 18, 0, 0, 0, time.UTC)
	rules := Preset()
	rules[ParticipationMinus] = 2
	for _, tc := range []struct {
		name string
		f    Facts
		want map[string]int // a's counts
	}{
		{"present, late, absent, excused", Facts{Attendance: []AttendanceRecord{{a, "present"}, {a, "present"}, {a, "late"}, {a, "absent"}, {a, "excused"}}},
			map[string]int{AttendancePresent: 2, AttendanceLate: 1}},
		{"quiz: submitted once per quiz however many attempts, in progress not", Facts{Attempts: []Attempt{
			{a, q1, "scored", 5, 20, true}, {a, q1, "scored", 6, 20, true}, {a, q2, "grading", 0, 0, false}, {a, q3, "in_progress", 0, 0, false}}},
			map[string]int{QuizSubmitted: 2}},
		{"quiz pass exactly at the pass mark (10/20: 5 of 10 points)", Facts{Attempts: []Attempt{{a, q1, "scored", 5, 10, true}}},
			map[string]int{QuizSubmitted: 1, QuizPass: 1}},
		{"quiz just under the pass mark", Facts{Attempts: []Attempt{{a, q1, "scored", 4.99, 10, true}}},
			map[string]int{QuizSubmitted: 1}},
		{"quiz pass once per quiz, any scored attempt", Facts{Attempts: []Attempt{{a, q1, "scored", 2, 10, true}, {a, q1, "scored", 9, 10, true}, {a, q1, "scored", 10, 10, true}}},
			map[string]int{QuizSubmitted: 1, QuizPass: 1}},
		{"quiz pass waits for the grades' publication", Facts{Attempts: []Attempt{{a, q1, "scored", 10, 10, false}}},
			map[string]int{QuizSubmitted: 1}},
		{"quiz worth 0 points never passes", Facts{Attempts: []Attempt{{a, q1, "scored", 0, 0, true}}},
			map[string]int{QuizSubmitted: 1}},
		{"lab on time: at the deadline, once per lab by its first save", Facts{Labs: []Submission{
			{a, lab, due, ptr(due), nil}, {a, lab, due.Add(-time.Hour), ptr(due), nil}}},
			map[string]int{LabOnTime: 1}},
		{"lab late: first save after the deadline", Facts{Labs: []Submission{{a, lab, due.Add(time.Second), ptr(due), nil}}},
			map[string]int{}},
		{"lab: the reopen moves the deadline", Facts{Labs: []Submission{{a, lab, due.Add(time.Hour), ptr(due), ptr(due.Add(2 * time.Hour))}}},
			map[string]int{LabOnTime: 1}},
		{"lab: a reopen earlier than the deadline does not shorten it", Facts{Labs: []Submission{{a, lab, due.Add(-time.Minute), ptr(due), ptr(due.Add(-time.Hour))}}},
			map[string]int{LabOnTime: 1}},
		{"lab without a deadline is on time; two labs count twice", Facts{Labs: []Submission{{a, lab, due, nil, nil}, {a, lab2, due, ptr(due), nil}}},
			map[string]int{LabOnTime: 2}},
		{"assignment on time, late, extended", Facts{Assignments: []Submission{
			{a, asg, due, ptr(due), nil}, {a, asg2, due.Add(time.Minute), ptr(due), nil}, {b, asg2, due.Add(time.Minute), ptr(due), ptr(due.Add(time.Hour))}}},
			map[string]int{AssignmentOnTime: 1}},
		{"materials once per item", Facts{Materials: []Done{{a, q1}, {a, q2}, {a, q2}}},
			map[string]int{MaterialDone: 2}},
		{"marks", Facts{Marks: []Mark{{a, 1}, {a, 1}, {a, -1}}},
			map[string]int{ParticipationPlus: 2, ParticipationMinus: 1}},
		{"a removed or pending member's records count for nobody", Facts{Attendance: []AttendanceRecord{{gone, "present"}, {pending, "present"}}, Marks: []Mark{{gone, 1}}},
			map[string]int{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.f.Members = members
			got := Count(tc.f, 10)
			if len(got) != 2 {
				t.Fatalf("members in the result: %v, want the two active ones", got)
			}
			if _, ok := got[gone]; ok {
				t.Fatal("a removed member is in the result")
			}
			for _, k := range Kinds {
				if got[a][k] != tc.want[k] {
					t.Errorf("%s: %d, want %d", k, got[a][k], tc.want[k])
				}
			}
			// Compute is Score over Count.
			if p := Compute(rules, 10, tc.f)[a]; p.Total != Score(rules, got[a]).Total {
				t.Errorf("Compute %d != Score %d", p.Total, Score(rules, got[a]).Total)
			}
		})
	}
	// b's extension made the late assignment on time.
	if c := Count(Facts{Members: members, Assignments: []Submission{{b, asg2, due.Add(time.Minute), ptr(due), ptr(due.Add(time.Hour))}}}, 10); c[b][AssignmentOnTime] != 1 {
		t.Error("the extension did not move the deadline")
	}
}

func TestScore(t *testing.T) {
	rules := Preset()
	rules[ParticipationMinus] = 3
	for _, tc := range []struct {
		name  string
		c     Counts
		total int
	}{
		{"nothing", Counts{}, 0},
		{"the preset", Counts{AttendancePresent: 2, AttendanceLate: 1, QuizSubmitted: 1, QuizPass: 1, LabOnTime: 1, AssignmentOnTime: 1, MaterialDone: 4, ParticipationPlus: 2}, 4 + 1 + 3 + 2 + 3 + 3 + 4 + 2},
		{"a −1 mark takes points away", Counts{AttendancePresent: 2, ParticipationMinus: 1}, 1},
		{"never below 0", Counts{AttendanceLate: 1, ParticipationMinus: 2}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := Score(rules, tc.c)
			if p.Total != tc.total {
				t.Fatalf("total %d, want %d (%+v)", p.Total, tc.total, p.Breakdown)
			}
			if len(p.Breakdown) != len(Kinds) {
				t.Fatalf("%d lines", len(p.Breakdown))
			}
			for i, l := range p.Breakdown {
				if l.Kind != Kinds[i] || l.Count != tc.c[l.Kind] || l.Each != rules[l.Kind] {
					t.Errorf("line %+v", l)
				}
			}
		})
	}
	// A rule at 0 counts nothing.
	zero := Preset()
	zero[AttendancePresent] = 0
	if p := Score(zero, Counts{AttendancePresent: 5}); p.Total != 0 {
		t.Errorf("a rule at 0 gave %d", p.Total)
	}
}
