package engagement

// Badges (M11-T02a): a fixed catalogue, each earned from the class's records
// by a pure evaluator over loaded rows (Evaluate), awarded once by the sweep
// (sweep.go) and kept. Spec: docs/specs/engagement.md ("Badges").

import (
	"slices"
	"time"

	"github.com/google/uuid"
)

// The catalogue (M11 decision 5), in the order the screens show it. The
// table's CHECK (migration 00117) lists the same names; a test keeps them
// equal.
const (
	BadgeFirstCheckin = "first_checkin"
	BadgeSteady5      = "steady_5"
	BadgeQuizAce      = "quiz_ace"
	BadgeOnTime3      = "on_time_3"
	BadgeReader       = "reader"
	BadgeParticipant  = "participant"
)

// Badges are the catalogue in display order.
var Badges = []string{BadgeFirstCheckin, BadgeSteady5, BadgeQuizAce, BadgeOnTime3, BadgeReader, BadgeParticipant}

// The thresholds of the catalogue.
const (
	SteadyRun        = 5  // steady_5: sessions attended in a row
	AcePercent       = 90 // quiz_ace: percent of the attempt's own total
	OnTimeRun        = 3  // on_time_3: deadlines met in a row
	ParticipantMarks = 5  // participant: +1 marks
)

// IsBadge reports whether b is in the catalogue.
func IsBadge(b string) bool { return slices.Contains(Badges, b) }

// BadgeMember is a member the sweep may award: an active membership of an
// active account (a pending, removed or "former" member is never loaded).
// JoinedAt is the membership's date: a deadline before it is not theirs.
type BadgeMember struct {
	ID       uuid.UUID
	JoinedAt time.Time
}

// SessionRecord is a member's attendance record with its session's time
// (At: when it opened, else its end) and whether the session is closed.
type SessionRecord struct {
	MemberID  uuid.UUID
	SessionID uuid.UUID
	At        time.Time
	Closed    bool
	Status    string // present, late, absent, excused
}

// Deadline is one of the class's works with a due date (a normal lab or an
// assignment) for one member: Due the work's deadline, Until the member's
// reopen or extension (nil: none), FirstAt the member's first save (nil:
// none).
type Deadline struct {
	MemberID uuid.UUID
	WorkID   uuid.UUID
	Due      time.Time
	Until    *time.Time
	FirstAt  *time.Time
}

// SectionProgress is a section (or chapter) visible to a member: the items
// directly in it and how many of them the member marked done.
type SectionProgress struct {
	MemberID  uuid.UUID
	SectionID uuid.UUID
	Items     int
	Done      int
}

// BadgeFacts are what the evaluators read for one class.
type BadgeFacts struct {
	Members   []BadgeMember
	Sessions  []SessionRecord
	Attempts  []Attempt // a scored attempt carries Score and Total
	Deadlines []Deadline
	Sections  []SectionProgress
	Marks     []Mark
}

// Aced reports whether a scored attempt reaches AcePercent of its own total
// (exactly at it counts). An attempt worth 0 points never does.
func Aced(score, total float64) bool {
	return total > 0 && score*100 >= AcePercent*total-1e-9
}

// attended is a record that counts toward a run of sessions.
func attended(status string) bool { return status == "present" || status == "late" }

// Evaluate returns each member's badges earned now under the catalogue's
// rules, each list in catalogue order (a member with none is absent). Only
// the members of f.Members are evaluated; rows of anyone else count for
// nobody. now is the sweep's time (a deadline not yet passed and not yet met
// is pending: it neither counts nor breaks a run).
//
//   - first_checkin: a record present or late, in any session.
//   - steady_5: SteadyRun closed sessions in a row, in session order, each
//     present or late; an absence breaks the run; an excused session neither
//     counts nor breaks it; a session without a record of the member (before
//     they joined, another group's) is not theirs and is skipped.
//   - quiz_ace: a scored attempt at AcePercent of its own total or more, in a
//     quiz whose grades are published.
//   - on_time_3: OnTimeRun deadlines met in a row, in deadline order (the
//     later of the due date and the member's own extension; ties by work):
//     met is a first save at or before it (OnTime); a deadline passed without
//     that breaks the run; one not passed and not met is pending and skipped,
//     as is a deadline before the member joined.
//   - reader: every item of at least one visible section done; a section with
//     no item never counts.
//   - participant: ParticipantMarks +1 marks.
func Evaluate(f BadgeFacts, now time.Time) map[uuid.UUID][]string {
	members := map[uuid.UUID]BadgeMember{}
	for _, m := range f.Members {
		members[m.ID] = m
	}
	earned := map[uuid.UUID]map[string]bool{}
	give := func(id uuid.UUID, b string) {
		if _, ok := members[id]; !ok {
			return
		}
		if earned[id] == nil {
			earned[id] = map[string]bool{}
		}
		earned[id][b] = true
	}

	// Attendance: first_checkin over every record; steady_5 over the closed
	// sessions in order.
	byMember := map[uuid.UUID][]SessionRecord{}
	for _, r := range f.Sessions {
		if attended(r.Status) {
			give(r.MemberID, BadgeFirstCheckin)
		}
		if r.Closed {
			byMember[r.MemberID] = append(byMember[r.MemberID], r)
		}
	}
	for id, rs := range byMember {
		slices.SortFunc(rs, func(a, b SessionRecord) int {
			if c := a.At.Compare(b.At); c != 0 {
				return c
			}
			return compareID(a.SessionID, b.SessionID)
		})
		run := 0
		for _, r := range rs {
			switch {
			case attended(r.Status):
				run++
			case r.Status == "absent":
				run = 0
			}
			if run >= SteadyRun {
				give(id, BadgeSteady5)
				break
			}
		}
	}

	for _, t := range f.Attempts {
		if t.State == "scored" && t.Published && Aced(t.Score, t.Total) {
			give(t.MemberID, BadgeQuizAce)
		}
	}

	// Deadlines, per member in order.
	type due struct {
		at   time.Time
		work uuid.UUID
		met  bool
	}
	works := map[uuid.UUID][]due{}
	for _, d := range f.Deadlines {
		m, ok := members[d.MemberID]
		if !ok || d.Due.Before(m.JoinedAt) {
			continue
		}
		at := d.Due
		if d.Until != nil && d.Until.After(at) {
			at = *d.Until
		}
		met := d.FirstAt != nil && OnTime(*d.FirstAt, &d.Due, d.Until)
		if !met && at.After(now) {
			continue // pending
		}
		works[d.MemberID] = append(works[d.MemberID], due{at, d.WorkID, met})
	}
	for id, ds := range works {
		slices.SortFunc(ds, func(a, b due) int {
			if c := a.at.Compare(b.at); c != 0 {
				return c
			}
			return compareID(a.work, b.work)
		})
		run := 0
		for _, d := range ds {
			if !d.met {
				run = 0
				continue
			}
			if run++; run >= OnTimeRun {
				give(id, BadgeOnTime3)
				break
			}
		}
	}

	for _, s := range f.Sections {
		if s.Items > 0 && s.Done >= s.Items {
			give(s.MemberID, BadgeReader)
		}
	}

	plus := map[uuid.UUID]int{}
	for _, m := range f.Marks {
		if m.Value == 1 {
			plus[m.MemberID]++
		}
	}
	for id, n := range plus {
		if n >= ParticipantMarks {
			give(id, BadgeParticipant)
		}
	}

	out := make(map[uuid.UUID][]string, len(earned))
	for id, set := range earned {
		for _, b := range Badges {
			if set[b] {
				out[id] = append(out[id], b)
			}
		}
	}
	return out
}

func compareID(a, b uuid.UUID) int {
	for i := range a {
		if a[i] != b[i] {
			return int(a[i]) - int(b[i])
		}
	}
	return 0
}
