// Package engagement is a class's optional points (M11-T01a): the
// professor's rules over a fixed catalogue of events, and each active
// member's points derived from the class's records on every read (never
// stored, never in grades). The pure part is here: the catalogue, the
// rules' validation, the counting of events from loaded records (Count, the
// reference the SQL of EngagementCounts mirrors) and the points from counts
// (Score). Spec: docs/specs/engagement.md.
package engagement

import (
	"bytes"
	"encoding/json"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// The events of the catalogue (M11 decision 4).
const (
	AttendancePresent  = "attendance_present"
	AttendanceLate     = "attendance_late"
	QuizSubmitted      = "quiz_submitted"
	QuizPass           = "quiz_pass"
	LabOnTime          = "lab_on_time"
	AssignmentOnTime   = "assignment_on_time"
	MaterialDone       = "material_done"
	ParticipationPlus  = "participation_plus"
	ParticipationMinus = "participation_minus"
)

// Kinds are the events in the order the screens list them.
var Kinds = []string{AttendancePresent, AttendanceLate, QuizSubmitted, QuizPass, LabOnTime, AssignmentOnTime, MaterialDone, ParticipationPlus, ParticipationMinus}

// MaxPoints bounds an event's points; 0 is "not counted".
const MaxPoints = 100

// Rules are an event's points, for every event of the catalogue.
type Rules map[string]int

// Preset is what enabling offers (M11 decision 4); the professor edits it
// before saving.
func Preset() Rules {
	return Rules{AttendancePresent: 2, AttendanceLate: 1, QuizSubmitted: 3, QuizPass: 2, LabOnTime: 3, AssignmentOnTime: 3,
		MaterialDone: 1, ParticipationPlus: 1, ParticipationMinus: 0}
}

func known(k string) bool {
	for _, x := range Kinds {
		if x == k {
			return true
		}
	}
	return false
}

// errInvalidRules is the 400 of a rules object outside the catalogue.
func errInvalidRules() error {
	return httpx.BadRequest("invalid_rules", "rules hold every event of the catalogue, each an integer from 0 to 100")
}

// ParseRules validates a professor's rules: a JSON object with every event
// of the catalogue and nothing else, each an integer from 0 to 100 (no
// fraction, exponent, string, boolean or null); else 400 invalid_rules.
func ParseRules(raw json.RawMessage) (Rules, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var in map[string]any
	if err := dec.Decode(&in); err != nil || in == nil {
		return nil, errInvalidRules()
	}
	out := Rules{}
	for k, v := range in {
		n, ok := v.(json.Number)
		if !known(k) || !ok {
			return nil, errInvalidRules()
		}
		// Atoi refuses "1.0", "1e2" and "-0.5"; a JSON integer passes.
		p, err := strconv.Atoi(n.String())
		if err != nil || p < 0 || p > MaxPoints {
			return nil, errInvalidRules()
		}
		out[k] = p
	}
	if len(out) != len(Kinds) {
		return nil, errInvalidRules()
	}
	return out, nil
}

// StoredRules reads a stored rules object leniently, so an old or odd row
// never breaks a read: every event of the catalogue, anything missing or out
// of range 0. A nil (no row) is the preset.
func StoredRules(raw []byte) Rules {
	if raw == nil {
		return Preset()
	}
	var in map[string]json.RawMessage
	_ = json.Unmarshal(raw, &in)
	out := Rules{}
	for _, k := range Kinds {
		var p int
		if v, ok := in[k]; ok && json.Unmarshal(v, &p) == nil && p >= 0 && p <= MaxPoints {
			out[k] = p
		} else {
			out[k] = 0
		}
	}
	return out
}

// Counts are a member's number of each event.
type Counts map[string]int

// Line is one event of a member's points: how many times it happened, its
// rule's points each, and their product (negative for participation_minus).
type Line struct {
	Kind   string `json:"kind"`
	Count  int    `json:"count"`
	Each   int    `json:"each"`
	Points int    `json:"points"`
}

// Points are a member's total and its lines, in the catalogue's order.
type Points struct {
	Total     int    `json:"total"`
	Breakdown []Line `json:"breakdown"`
}

// Score turns a member's counts into points under rules: each event counts
// its rule's points, a −1 mark takes participation_minus's away, and the
// total never goes below 0 (M11 decision 4).
func Score(rules Rules, c Counts) Points {
	p := Points{Breakdown: make([]Line, 0, len(Kinds))}
	sum := 0
	for _, k := range Kinds {
		l := Line{Kind: k, Count: c[k], Each: rules[k]}
		l.Points = l.Count * l.Each
		if k == ParticipationMinus {
			l.Points = -l.Points
		}
		sum += l.Points
		p.Breakdown = append(p.Breakdown, l)
	}
	p.Total = max(sum, 0)
	return p
}

// The records Count reads: what the loader's SQL reads, one value per row.

// Member is a membership of the class.
type Member struct {
	ID     uuid.UUID
	Status string // pending, active, removed, rejected
}

// AttendanceRecord is a member's record in one session.
type AttendanceRecord struct {
	MemberID uuid.UUID
	Status   string // present, late, absent, excused
}

// Mark is a participation mark (+1 or −1).
type Mark struct {
	MemberID uuid.UUID
	Value    int
}

// Attempt is a member's attempt at one of the class's quizzes (not a
// draft).
type Attempt struct {
	MemberID uuid.UUID
	QuizID   uuid.UUID
	State    string  // in_progress, submitted, grading, scored
	Score    float64 // points earned (scored)
	Total    float64 // the attempt's own total of points (scored)
	// Published: the quiz's grades are published (grades_published_at).
	Published bool
}

// Submission is a member's save of a lab (one per exercise answered) or an
// assignment: WorkID is the lab or the assignment, At the first save.
// Due is the deadline (a lab: the earlier of its due date and its close;
// an assignment: its due date), nil for none; Until is the member's reopen
// or extension, nil for none.
type Submission struct {
	MemberID uuid.UUID
	WorkID   uuid.UUID
	At       time.Time
	Due      *time.Time
	Until    *time.Time
}

// Done is an item a member marked done.
type Done struct {
	MemberID uuid.UUID
	ItemID   uuid.UUID
}

// Facts are a class's records.
type Facts struct {
	Members     []Member
	Attendance  []AttendanceRecord
	Marks       []Mark
	Attempts    []Attempt
	Labs        []Submission
	Assignments []Submission
	Materials   []Done
}

// OnTime reports whether a save at at meets a deadline due (none: on time)
// moved by the member's own until when later. The deadline itself is on
// time.
func OnTime(at time.Time, due, until *time.Time) bool {
	if due == nil {
		return true
	}
	deadline := *due
	if until != nil && until.After(deadline) {
		deadline = *until
	}
	return !at.After(deadline)
}

// Passed reports whether a scored attempt's points on 20 reach the pass
// mark (exactly at it passes). An attempt worth 0 points never passes.
func Passed(score, total, passMark float64) bool {
	return total > 0 && score*20 >= passMark*total-1e-9
}

// Count counts each active member's events from the class's records (each
// once per record: a session's record, a quiz, a lab, an assignment, an
// item, a mark). A pending, removed or rejected member is not in the result
// and none of their records counts.
func Count(f Facts, passMark float64) map[uuid.UUID]Counts {
	out := map[uuid.UUID]Counts{}
	for _, m := range f.Members {
		if m.Status == "active" {
			out[m.ID] = Counts{}
		}
	}
	add := func(member uuid.UUID, kind string) {
		if c, ok := out[member]; ok {
			c[kind]++
		}
	}
	for _, r := range f.Attendance {
		switch r.Status {
		case "present":
			add(r.MemberID, AttendancePresent)
		case "late":
			add(r.MemberID, AttendanceLate)
		}
	}
	for _, m := range f.Marks {
		switch m.Value {
		case 1:
			add(m.MemberID, ParticipationPlus)
		case -1:
			add(m.MemberID, ParticipationMinus)
		}
	}
	type key struct{ member, work uuid.UUID }
	submitted, passed := map[key]bool{}, map[key]bool{}
	for _, t := range f.Attempts {
		k := key{t.MemberID, t.QuizID}
		if t.State != "in_progress" {
			submitted[k] = true
		}
		if t.State == "scored" && t.Published && Passed(t.Score, t.Total, passMark) {
			passed[k] = true
		}
	}
	for k := range submitted {
		add(k.member, QuizSubmitted)
	}
	for k := range passed {
		add(k.member, QuizPass)
	}
	// A lab counts once, by its first save.
	first := map[key]Submission{}
	for _, s := range f.Labs {
		k := key{s.MemberID, s.WorkID}
		if x, ok := first[k]; !ok || s.At.Before(x.At) {
			first[k] = s
		}
	}
	for k, s := range first {
		if OnTime(s.At, s.Due, s.Until) {
			add(k.member, LabOnTime)
		}
	}
	seen := map[key]bool{}
	for _, s := range f.Assignments {
		k := key{s.MemberID, s.WorkID}
		if !seen[k] && OnTime(s.At, s.Due, s.Until) {
			seen[k] = true
			add(k.member, AssignmentOnTime)
		}
	}
	done := map[key]bool{}
	for _, d := range f.Materials {
		k := key{d.MemberID, d.ItemID}
		if !done[k] {
			done[k] = true
			add(k.member, MaterialDone)
		}
	}
	return out
}

// Compute is each active member's points under rules from the class's
// records: Count then Score.
func Compute(rules Rules, passMark float64, f Facts) map[uuid.UUID]Points {
	out := map[uuid.UUID]Points{}
	for id, c := range Count(f, passMark) {
		out[id] = Score(rules, c)
	}
	return out
}
