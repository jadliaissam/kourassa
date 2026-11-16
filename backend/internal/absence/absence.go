// Package absence evaluates a class's absence alerts (M7-T07a). A class's
// owner sets absence_limit, a count of unexcused absences (1 to 50; NULL,
// the default, is off). A student's count is their absent records over the
// class's closed sessions (excused, late and present do not count), as the
// stats count them. Two levels: the warning at limit - 1 (only when the
// limit is 2 or more) and the limit itself.
//
// A level fires when the count reaches it and absence_alerts has no row for
// it: the row is written (INSERT ... ON CONFLICT DO NOTHING, so racing
// writes tell once) and the notifications go out. A count below a level
// deletes its row (re-armed; nothing is told). When an evaluation finds
// both levels newly reached (the limit set low, or lowered), both rows are
// written and only the limit is told.
//
// Evaluate runs in the transaction of every write that changes a count: a
// session's close (by hand and the sweeper), a correction of a closed
// session's record, a justification's approval, and a change of the limit
// (the whole class). Check-in never runs it (an open session's records do
// not count). Spec: docs/specs/attendance.md ("Absence alerts (M7-T07)").
package absence

import (
	"context"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
)

// The levels (the table's check).
const (
	LevelWarning = "warning"
	LevelLimit   = "limit"
	// MinLimit and MaxLimit bound a class's limit (the column's check).
	MinLimit = 1
	MaxLimit = 50
)

// Told is what an evaluation wrote to the bells: Tell it last in the
// transaction (notify.Tell's rule), after the transaction's other events.
type Told struct {
	recipients []uuid.UUID
	kind       string
}

// Tell emits notification.created to every account the evaluation told, in
// one notify.Tell (the user: topics taken once, in sorted order). The
// event's kind is absence.limit when a limit fired, else absence.warning
// (the bell refetches whatever the kind).
func (t Told) Tell(ctx context.Context, q *dbq.Queries) error {
	if len(t.recipients) == 0 {
		return nil
	}
	return notify.Tell(ctx, q, t.recipients, t.kind)
}

// Recipients are the accounts told (tests).
func (t Told) Recipients() []uuid.UUID { return t.recipients }

// Evaluate re-evaluates class c's alerts for its active members in members
// (nil: every active member; empty: none), through q in the caller's
// transaction, and writes the notifications of the levels newly reached. c
// is read in the caller's transaction under a lock that orders it with a
// change of the limit (classes.Locked, or LockSessionClass for a close). A
// class without a limit does nothing. A constant number of statements,
// whatever the number of students.
func Evaluate(ctx context.Context, q *dbq.Queries, c dbq.Class, members []uuid.UUID) (Told, error) {
	if c.AbsenceLimit == nil || (members != nil && len(members) == 0) {
		return Told{}, nil
	}
	lim := int32(*c.AbsenceLimit)
	counts, err := q.AbsenceCounts(ctx, dbq.AbsenceCountsParams{OrgID: c.OrgID, ClassID: c.ID, MemberIds: members})
	if err != nil {
		return Told{}, err
	}
	if len(counts) == 0 {
		return Told{}, nil
	}
	byMember := make(map[uuid.UUID]dbq.AbsenceCountsRow, len(counts))
	var drop, dropLevels, fire, fireLevels, fireAccounts = []uuid.UUID{}, []string{}, []uuid.UUID{}, []string{}, []uuid.UUID{}
	for _, x := range counts {
		byMember[x.MemberID] = x
		// The warning exists only for a limit of 2 or more.
		if lim >= 2 && x.Absent >= lim-1 {
			fire, fireLevels, fireAccounts = append(fire, x.MemberID), append(fireLevels, LevelWarning), append(fireAccounts, x.AccountID)
		} else {
			drop, dropLevels = append(drop, x.MemberID), append(dropLevels, LevelWarning)
		}
		if x.Absent >= lim {
			fire, fireLevels, fireAccounts = append(fire, x.MemberID), append(fireLevels, LevelLimit), append(fireAccounts, x.AccountID)
		} else {
			drop, dropLevels = append(drop, x.MemberID), append(dropLevels, LevelLimit)
		}
	}
	if len(drop) > 0 {
		if _, err := q.RearmAbsenceAlerts(ctx, dbq.RearmAbsenceAlertsParams{MemberIds: drop, Levels: dropLevels, OrgID: c.OrgID, ClassID: c.ID}); err != nil {
			return Told{}, err
		}
	}
	if len(fire) == 0 {
		return Told{}, nil
	}
	fired, err := q.FireAbsenceAlerts(ctx, dbq.FireAbsenceAlertsParams{MemberIds: fire, Levels: fireLevels, OrgID: c.OrgID, ClassID: c.ID, AccountIds: fireAccounts})
	if err != nil {
		return Told{}, err
	}
	// The highest level newly reached per member: a warning recorded with
	// the limit, or while the count is at the limit already (its limit row
	// kept from before), is not told.
	reached := map[uuid.UUID]string{}
	var order []uuid.UUID
	for _, f := range fired {
		if _, ok := reached[f.MemberID]; !ok {
			order = append(order, f.MemberID)
		}
		if f.Level == LevelLimit || reached[f.MemberID] == "" {
			reached[f.MemberID] = f.Level
		}
	}
	var warnings, limits, owner []notify.Notice
	for _, m := range order {
		x := byMember[m]
		// Bell and email only for an active account; the row is kept
		// either way (no alert later for an absence counted now).
		if x.AccountStatus != "active" {
			continue
		}
		p := map[string]any{"class": c.ID, "class_title": c.Title, "count": x.Absent, "limit": lim}
		switch {
		case reached[m] == LevelLimit:
			limits = append(limits, notify.Notice{Account: x.AccountID, Payload: p})
			// The student by member id only, as join.requested: no name is
			// stored in the professor's bell (a deleted student's name would
			// outlive the deletion there); the web reads it from the class.
			owner = append(owner, notify.Notice{Account: c.OwnerID, Payload: map[string]any{"class": c.ID, "class_title": c.Title,
				"member": m, "count": x.Absent, "limit": lim}})
		case x.Absent < lim:
			warnings = append(warnings, notify.Notice{Account: x.AccountID, Payload: p})
		}
	}
	var all []uuid.UUID
	for _, batch := range []struct {
		kind string
		ns   []notify.Notice
	}{{notify.AbsenceWarning, warnings}, {notify.AbsenceLimit, limits}, {notify.AbsenceLimitReached, owner}} {
		to, err := notify.Each(ctx, q, c.OrgID, &c.ID, batch.kind, batch.ns)
		if err != nil {
			return Told{}, err
		}
		all = append(all, to...)
	}
	kind := notify.AbsenceWarning
	if len(limits) > 0 || len(owner) > 0 {
		kind = notify.AbsenceLimit
	}
	return Told{recipients: all, kind: kind}, nil
}

// Off deletes class c's alerts (its limit turned off): a later limit
// starts afresh.
func Off(ctx context.Context, q *dbq.Queries, c dbq.Class) error {
	_, err := q.DeleteClassAbsenceAlerts(ctx, dbq.DeleteClassAbsenceAlertsParams{ClassID: c.ID, OrgID: c.OrgID})
	return err
}
