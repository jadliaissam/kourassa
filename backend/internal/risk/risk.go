// Package risk computes a class's transparent at-risk flags (M11-T03a): four
// plain rules with thresholds the professor edits, evaluated over the
// class's records on every read, for the professor only. No score, no
// ranking, no model. Spec: docs/specs/early-warning.md.
package risk

import (
	"bytes"
	"cmp"
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// The rules, in display order.
const (
	RuleAbsences  = "absences"
	RuleDeadlines = "deadlines"
	RuleGrades    = "grades"
	RuleSilence   = "silence"
)

// Kinds are the rules in display order.
var Kinds = []string{RuleAbsences, RuleDeadlines, RuleGrades, RuleSilence}

// IsRule reports whether k is a rule of the catalogue.
func IsRule(k string) bool { return slices.Contains(Kinds, k) }

// MinRateSessions is how many counted closed sessions the present rate
// needs before it can flag.
const MinRateSessions = 4

// SnoozeFor is how long a snooze hides a flag.
const SnoozeFor = 14 * 24 * time.Hour

// AbsencesRule flags unexcused absences at or over Count, or a present rate
// under Rate % over at least MinRateSessions counted sessions (Rate 0: off).
type AbsencesRule struct {
	On    bool `json:"on"`
	Count int  `json:"count"`
	Rate  int  `json:"rate"`
}

// DeadlinesRule flags Count or more works past their deadline without a
// submission.
type DeadlinesRule struct {
	On    bool `json:"on"`
	Count int  `json:"count"`
}

// GradesRule flags the last two counted grades both under the pass mark, or
// a drop of at least Drop points on 20 between them (Drop 0: off).
type GradesRule struct {
	On   bool `json:"on"`
	Drop int  `json:"drop"`
}

// SilenceRule flags no activity for Days days while the class had some.
type SilenceRule struct {
	On   bool `json:"on"`
	Days int  `json:"days"`
}

// Rules are a class's four rules.
type Rules struct {
	Absences  AbsencesRule  `json:"absences"`
	Deadlines DeadlinesRule `json:"deadlines"`
	Grades    GradesRule    `json:"grades"`
	Silence   SilenceRule   `json:"silence"`
}

// Defaults are the rules of a class that has not saved its own: every rule
// on, plan decision 7's thresholds.
func Defaults() Rules {
	return Rules{
		Absences:  AbsencesRule{On: true, Count: 2, Rate: 60},
		Deadlines: DeadlinesRule{On: true, Count: 2},
		Grades:    GradesRule{On: true, Drop: 4},
		Silence:   SilenceRule{On: true, Days: 21},
	}
}

// field is one threshold of a rule: its name and range.
type field struct {
	name     string
	min, max int
}

// fields are each rule's thresholds besides its switch.
var fields = map[string][]field{
	RuleAbsences:  {{"count", 1, 50}, {"rate", 0, 100}},
	RuleDeadlines: {{"count", 1, 50}},
	RuleGrades:    {{"drop", 0, 20}},
	RuleSilence:   {{"days", 1, 180}},
}

func errInvalidRules() error {
	return httpx.BadRequest("invalid_rules", "rules: absences, deadlines, grades and silence, each with on and its thresholds as integers in range")
}

// decodeObject reads a JSON object keeping numbers as written.
func decodeObject(raw []byte) (map[string]any, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var in map[string]any
	if err := dec.Decode(&in); err != nil || in == nil || dec.More() {
		return nil, false
	}
	return in, true
}

// parseRule reads one rule's object strictly: exactly "on" and its fields,
// "on" a boolean, each field a JSON integer in range.
func parseRule(name string, v any) (on bool, vals map[string]int, ok bool) {
	obj, isObj := v.(map[string]any)
	if !isObj || len(obj) != 1+len(fields[name]) {
		return false, nil, false
	}
	on, ok = obj["on"].(bool)
	if !ok {
		return false, nil, false
	}
	vals = map[string]int{}
	for _, f := range fields[name] {
		n, isNum := obj[f.name].(json.Number)
		if !isNum {
			return false, nil, false
		}
		// Atoi refuses "1.0", "1e2" and "-0.5"; a JSON integer passes.
		p, err := strconv.Atoi(n.String())
		if err != nil || p < f.min || p > f.max {
			return false, nil, false
		}
		vals[f.name] = p
	}
	return on, vals, true
}

func build(name string, on bool, v map[string]int, r *Rules) {
	switch name {
	case RuleAbsences:
		r.Absences = AbsencesRule{On: on, Count: v["count"], Rate: v["rate"]}
	case RuleDeadlines:
		r.Deadlines = DeadlinesRule{On: on, Count: v["count"]}
	case RuleGrades:
		r.Grades = GradesRule{On: on, Drop: v["drop"]}
	case RuleSilence:
		r.Silence = SilenceRule{On: on, Days: v["days"]}
	}
}

// ParseRules validates a professor's rules: an object with the four rules
// and nothing else, each with exactly its switch and thresholds; else 400
// invalid_rules.
func ParseRules(raw json.RawMessage) (Rules, error) {
	in, ok := decodeObject(raw)
	if !ok || len(in) != len(Kinds) {
		return Rules{}, errInvalidRules()
	}
	var out Rules
	for _, k := range Kinds {
		v, present := in[k]
		if !present {
			return Rules{}, errInvalidRules()
		}
		on, vals, ok := parseRule(k, v)
		if !ok {
			return Rules{}, errInvalidRules()
		}
		build(k, on, vals, &out)
	}
	return out, nil
}

// StoredRules reads a stored rules object leniently, so an old or odd row
// never breaks a read: a rule missing or not valid takes its defaults. A nil
// (no row) is the defaults.
func StoredRules(raw []byte) Rules {
	out := Defaults()
	in, ok := decodeObject(raw)
	if !ok {
		return out
	}
	for _, k := range Kinds {
		if on, vals, ok := parseRule(k, in[k]); ok {
			build(k, on, vals, &out)
		}
	}
	return out
}

// Record is a record behind a flag: a session missed, a work missed, a
// grade, the last activity.
type Record struct {
	Kind  string     `json:"kind"`
	ID    *uuid.UUID `json:"id,omitempty"`
	Title string     `json:"title,omitempty"`
	At    *time.Time `json:"at,omitempty"`
	Value *float64   `json:"value,omitempty"`
}

// Flag is one rule matching one member: which parts matched, the numbers
// and the records behind it.
type Flag struct {
	Rule    string             `json:"rule"`
	Reasons []string           `json:"reasons"`
	Numbers map[string]float64 `json:"numbers"`
	Records []Record           `json:"records"`
}

// Attendance is a member's record in a closed session.
type Attendance struct {
	SessionID uuid.UUID
	At        time.Time
	Status    string // present, late, absent, excused
}

func ptr[T any](v T) *T { return &v }

// round1 rounds to one decimal.
func round1(v float64) float64 { return math.Round(v*10) / 10 }

// Absences evaluates the absences rule over a member's records in closed
// sessions: unexcused absences at or over the count, or a present rate
// (present and late over present, late and absent; excused out) under the
// rate over at least MinRateSessions counted sessions.
func Absences(r AbsencesRule, recs []Attendance) (Flag, bool) {
	recs = slices.Clone(recs)
	slices.SortStableFunc(recs, func(a, b Attendance) int {
		return cmp.Or(a.At.Compare(b.At), cmp.Compare(a.SessionID.String(), b.SessionID.String()))
	})
	absent, attended := 0, 0
	records := []Record{}
	for _, x := range recs {
		switch x.Status {
		case "absent":
			absent++
			records = append(records, Record{Kind: "session", ID: ptr(x.SessionID), At: ptr(x.At)})
		case "present", "late":
			attended++
		}
	}
	counted := attended + absent
	rate := 0.0
	if counted > 0 {
		rate = float64(attended) * 100 / float64(counted)
	}
	var reasons []string
	if absent >= r.Count {
		reasons = append(reasons, "count")
	}
	// attended/counted < rate/100, in integers.
	if r.Rate > 0 && counted >= MinRateSessions && attended*100 < r.Rate*counted {
		reasons = append(reasons, "rate")
	}
	if len(reasons) == 0 {
		return Flag{}, false
	}
	return Flag{Rule: RuleAbsences, Reasons: reasons, Records: records, Numbers: map[string]float64{
		"absent": float64(absent), "count": float64(r.Count), "attended": float64(attended), "counted": float64(counted),
		"rate": round1(rate), "rate_threshold": float64(r.Rate), "min_sessions": MinRateSessions,
	}}, true
}

// Work is a lab or assignment with a deadline.
type Work struct {
	ID    uuid.UUID
	Lab   bool
	Title string
	Due   time.Time
}

// Deadlines evaluates the deadlines rule for one member: the works whose
// deadline (the later of the due date and the member's own extension,
// until) is past at now with no save at all (saved holds the works the
// member saved, a late save included). A deadline before the member joined
// is not theirs.
func Deadlines(r DeadlinesRule, works []Work, saved map[uuid.UUID]bool, until map[uuid.UUID]time.Time, joined, now time.Time) (Flag, bool) {
	type miss struct {
		w   Work
		due time.Time
	}
	var missed []miss
	for _, w := range works {
		due := w.Due
		if u, ok := until[w.ID]; ok && u.After(due) {
			due = u
		}
		if saved[w.ID] || !now.After(due) || due.Before(joined) {
			continue
		}
		missed = append(missed, miss{w, due})
	}
	if len(missed) < r.Count {
		return Flag{}, false
	}
	slices.SortStableFunc(missed, func(a, b miss) int {
		return cmp.Or(a.due.Compare(b.due), cmp.Compare(a.w.ID.String(), b.w.ID.String()))
	})
	records := make([]Record, 0, len(missed))
	for _, m := range missed {
		kind := "assignment"
		if m.w.Lab {
			kind = "lab"
		}
		records = append(records, Record{Kind: kind, ID: ptr(m.w.ID), Title: m.w.Title, At: ptr(m.due)})
	}
	return Flag{Rule: RuleDeadlines, Reasons: []string{"count"}, Records: records,
		Numbers: map[string]float64{"missed": float64(len(missed)), "count": float64(r.Count)}}, true
}

// Grade is one counted grade of a member: a published column's cell, on 20.
type Grade struct {
	ColumnID uuid.UUID
	Title    string
	At       *time.Time
	Value    float64
}

// Series is each member's counted grades from the class's gradebook, in
// the order the rule reads them: the published columns that are not a
// rattrapage, the cells with a value on 20 (graded, or missing as 0;
// pending and excused out), each what it counts for (a rattrapage's rule
// applied: Cell.Counts), a cell dropped by drop-lowest included; ordered by
// the column's date (its closes_at, else its publication), then the book's
// order.
func Series(book grading.Book) map[uuid.UUID][]Grade {
	type col struct {
		j  int
		at *time.Time
	}
	var cols []col
	for j, c := range book.Columns {
		if c.PublishedAt == nil || c.ReplacesID != nil {
			continue
		}
		at := c.ClosesAt
		if at == nil {
			at = c.PublishedAt
		}
		cols = append(cols, col{j, at})
	}
	slices.SortStableFunc(cols, func(a, b col) int { return cmp.Or(a.at.Compare(*b.at), cmp.Compare(a.j, b.j)) })
	out := make(map[uuid.UUID][]Grade, len(book.Students))
	for _, s := range book.Students {
		var gs []Grade
		for _, c := range cols {
			if c.j >= len(s.Cells) {
				continue
			}
			cell := s.Cells[c.j]
			var v *float64
			switch {
			case cell.Counts != nil:
				v = cell.Counts
			case cell.Status == grading.Graded || cell.Status == grading.Missing:
				v = cell.Value
			}
			if v == nil {
				continue
			}
			gs = append(gs, Grade{ColumnID: book.Columns[c.j].ID, Title: book.Columns[c.j].Title, At: c.at, Value: *v})
		}
		out[s.MemberID] = gs
	}
	return out
}

// Grades evaluates the grades rule over a member's series: the last two
// both under the pass mark, or the last at least the drop below the one
// before (on 20).
func Grades(r GradesRule, passMark float64, series []Grade) (Flag, bool) {
	if len(series) < 2 {
		return Flag{}, false
	}
	prev, last := series[len(series)-2], series[len(series)-1]
	// To the millionth, as the gradebook's numbers (16 − 12 is exactly 4
	// whatever the float error); the flag compares this same number.
	drop := math.Round((prev.Value-last.Value)*1e6) / 1e6
	var reasons []string
	if prev.Value < passMark && last.Value < passMark {
		reasons = append(reasons, "under_pass")
	}
	if r.Drop > 0 && drop >= float64(r.Drop) {
		reasons = append(reasons, "drop")
	}
	if len(reasons) == 0 {
		return Flag{}, false
	}
	rec := func(g Grade) Record {
		return Record{Kind: "column", ID: ptr(g.ColumnID), Title: g.Title, At: g.At, Value: ptr(g.Value)}
	}
	return Flag{Rule: RuleGrades, Reasons: reasons, Records: []Record{rec(prev), rec(last)}, Numbers: map[string]float64{
		"previous": prev.Value, "last": last.Value, "pass_mark": passMark, "drop": drop, "drop_threshold": float64(r.Drop),
	}}, true
}

// Silence evaluates the silence rule for one member: no activity (last,
// nil for none) after now − days, while the class had some (classLast, the
// latest activity of any member, after now − days: necessarily another
// member's), for a member who joined at now − days or earlier.
func Silence(r SilenceRule, last *time.Time, joined time.Time, classLast *time.Time, now time.Time) (Flag, bool) {
	from := now.Add(-time.Duration(r.Days) * 24 * time.Hour)
	if joined.After(from) || classLast == nil || !classLast.After(from) {
		return Flag{}, false
	}
	if last != nil && last.After(from) {
		return Flag{}, false
	}
	rec, since := Record{Kind: "joined", At: ptr(joined)}, joined
	if last != nil {
		rec, since = Record{Kind: "activity", At: ptr(*last)}, *last
	}
	return Flag{Rule: RuleSilence, Reasons: []string{"days"}, Records: []Record{rec}, Numbers: map[string]float64{
		"days": float64(r.Days), "since_days": math.Floor(now.Sub(since).Hours() / 24),
	}}, true
}

// Member is a member the rules evaluate.
type Member struct {
	ID     uuid.UUID
	Joined time.Time
	// Active: an active membership of an active account; others are never
	// flagged.
	Active bool
}

// Snooze is a professor's snooze of a member's flag of a rule.
type Snooze struct {
	MemberID uuid.UUID `json:"-"`
	Rule     string    `json:"rule"`
	Until    time.Time `json:"until"`
	Note     *string   `json:"note"`
}

// Facts are the class's rows the rules read, keyed by member where they
// are a member's.
type Facts struct {
	Members    []Member
	Attendance map[uuid.UUID][]Attendance
	Works      []Work
	// Saved[member][work]: the member saved the work (any save, late too).
	Saved map[uuid.UUID]map[uuid.UUID]bool
	// Until[member][work]: the member's reopen or extension of the work.
	Until    map[uuid.UUID]map[uuid.UUID]time.Time
	Grades   map[uuid.UUID][]Grade
	PassMark float64
	// LastActivity: each member's latest activity (no key: none).
	LastActivity map[uuid.UUID]time.Time
	Snoozes      []Snooze
}

// MemberFlags is a member with visible flags or live snoozes.
type MemberFlags struct {
	MemberID uuid.UUID `json:"member_id"`
	Flags    []Flag    `json:"flags"`
	Snoozed  []Snooze  `json:"snoozed"`
}

// Evaluate applies the rules to every active member at now: the flags of
// the rules that are on, in rule order, without those under a live snooze;
// the members with a flag or a live snooze, by member id (never by risk).
func Evaluate(r Rules, f Facts, now time.Time) []MemberFlags {
	snoozes := map[uuid.UUID][]Snooze{}
	for _, s := range f.Snoozes {
		if s.Until.After(now) && IsRule(s.Rule) {
			snoozes[s.MemberID] = append(snoozes[s.MemberID], s)
		}
	}
	// The class's latest activity, over its active members.
	var classLast *time.Time
	for _, m := range f.Members {
		if t, ok := f.LastActivity[m.ID]; ok && m.Active && (classLast == nil || t.After(*classLast)) {
			classLast = ptr(t)
		}
	}
	members := slices.Clone(f.Members)
	slices.SortFunc(members, func(a, b Member) int { return cmp.Compare(a.ID.String(), b.ID.String()) })
	out := []MemberFlags{}
	for _, m := range members {
		if !m.Active {
			continue
		}
		hidden := map[string]bool{}
		sn := snoozes[m.ID]
		slices.SortFunc(sn, func(a, b Snooze) int { return cmp.Compare(slices.Index(Kinds, a.Rule), slices.Index(Kinds, b.Rule)) })
		for _, s := range sn {
			hidden[s.Rule] = true
		}
		var flags []Flag
		add := func(fl Flag, ok bool) {
			if ok && !hidden[fl.Rule] {
				flags = append(flags, fl)
			}
		}
		if r.Absences.On {
			add(Absences(r.Absences, f.Attendance[m.ID]))
		}
		if r.Deadlines.On {
			add(Deadlines(r.Deadlines, f.Works, f.Saved[m.ID], f.Until[m.ID], m.Joined, now))
		}
		if r.Grades.On {
			add(Grades(r.Grades, f.PassMark, f.Grades[m.ID]))
		}
		if r.Silence.On {
			var last *time.Time
			if t, ok := f.LastActivity[m.ID]; ok {
				last = ptr(t)
			}
			add(Silence(r.Silence, last, m.Joined, classLast, now))
		}
		if len(flags) == 0 && len(sn) == 0 {
			continue
		}
		if flags == nil {
			flags = []Flag{}
		}
		if sn == nil {
			sn = []Snooze{}
		}
		out = append(out, MemberFlags{MemberID: m.ID, Flags: flags, Snoozed: sn})
	}
	return out
}
