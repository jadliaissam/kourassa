package assignments

// The class's late-penalty rule (UX9-T01s). A class has no rule (the
// default: late work is refused unless the student is extended) or one:
// amount points, or percent of the assignment's points, per started hour or
// day past the student's deadline (the due date, or their extension's end
// when later), at most cap (same unit). With a rule, late work is taken. A
// grade written through the assignment's grading route is the professor's
// minus the rule's deduction at that time (at least 0); the grade before and
// the deduction are kept beside it (assignment_feedback). A grade typed in
// the gradebook, an override and the publication are the gradebook's, as
// before. Spec: docs/specs/assignments.md (Stats, reminders and the late
// penalty).

import (
	"encoding/json"
	"math"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// The rule's units and periods.
const (
	UnitPoints  = "points"
	UnitPercent = "percent"
	PeriodHour  = "hour"
	PeriodDay   = "day"
	// maxPenalty bounds an amount and a cap in points (the columns' check).
	maxPenalty = 1000
)

// LatePenalty is a class's late-penalty rule.
type LatePenalty struct {
	Unit   string  `json:"unit"`
	Amount float64 `json:"amount"`
	Period string  `json:"period"`
	Cap    float64 `json:"cap"`
}

func numeric(n pgtype.Numeric) float64 {
	f, err := n.Float64Value()
	if err != nil || !f.Valid {
		return 0
	}
	return f.Float64
}

// RuleOf is class c's rule (nil: none).
func RuleOf(c dbq.Class) *LatePenalty {
	return rule(c.LatePenaltyUnit, numeric(c.LatePenaltyAmount), c.LatePenaltyPeriod, numeric(c.LatePenaltyCap))
}

func rule(unit *string, amount float64, period *string, cap float64) *LatePenalty {
	if unit == nil || period == nil {
		return nil
	}
	return &LatePenalty{Unit: *unit, Amount: amount, Period: *period, Cap: cap}
}

// Lateness is how late a submission saved at submitted is: past the due
// date, or past the student's extension when it ends later. 0: on time, or
// nothing submitted.
func Lateness(submitted, due, until *time.Time) time.Duration {
	if submitted == nil || due == nil {
		return 0
	}
	deadline := *due
	if until != nil && until.After(deadline) {
		deadline = *until
	}
	if !submitted.After(deadline) {
		return 0
	}
	return submitted.Sub(deadline)
}

// lateMinutes is a lateness in whole minutes, rounded up (a second late is a
// minute).
func lateMinutes(d time.Duration) int {
	if d <= 0 {
		return 0
	}
	return int(math.Ceil(d.Minutes()))
}

// Deduction is the points rule p takes off a grade on maxPoints for a
// lateness: amount per started period, at most cap, a percent being of the
// assignment's points; two decimals. 0: on time, or no rule.
func (p *LatePenalty) Deduction(late time.Duration, maxPoints float64) float64 {
	if p == nil || late <= 0 {
		return 0
	}
	period := time.Hour
	if p.Period == PeriodDay {
		period = 24 * time.Hour
	}
	periods := math.Ceil(float64(late) / float64(period))
	per, limit := p.Amount, p.Cap
	if p.Unit == UnitPercent {
		per, limit = p.Amount*maxPoints/100, p.Cap*maxPoints/100
	}
	return math.Round(math.Min(periods*per, limit)*100) / 100
}

// apply is a grade before the penalty minus a deduction, at least 0, at the
// cell's precision.
func apply(before, deduction float64) float64 {
	return math.Max(0, math.Round((before-deduction)*1000)/1000)
}

// twoDecimals reports whether v has two decimals at most.
func twoDecimals(v float64) bool {
	return math.Abs(v*100-math.Round(v*100)) < 1e-6
}

// check validates a rule (nil: none).
func (p *LatePenalty) check() error {
	if p == nil {
		return nil
	}
	bad := httpx.BadRequest("invalid_late_penalty", "late_penalty is null, or {unit: points|percent, amount, period: hour|day, cap}: amount > 0 and cap from amount to 100 for a percent (1000 points), two decimals")
	if (p.Unit != UnitPoints && p.Unit != UnitPercent) || (p.Period != PeriodHour && p.Period != PeriodDay) {
		return bad
	}
	top := float64(maxPenalty)
	if p.Unit == UnitPercent {
		top = 100
	}
	if !(p.Amount > 0) || !twoDecimals(p.Amount) || !twoDecimals(p.Cap) || p.Cap < p.Amount || p.Cap > top {
		return bad
	}
	return nil
}

func sameRule(a, b *LatePenalty) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

// setLatePenalty answers PUT /app/classes/{id}/late-penalty {late_penalty}
// (null: none): {late_penalty}. The class's owner (another's 404), a class
// not read only (409 class_read_only); 400 invalid_late_penalty. The same
// rule again writes nothing; a change is audited class.late_penalty_set
// {from, to}. Grades already written keep their penalty (or none): the rule
// applies to the grades written after it.
func (s *Service) setLatePenalty(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		LatePenalty json.RawMessage `json:"late_penalty"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	var p *LatePenalty
	if len(in.LatePenalty) == 0 {
		return httpx.BadRequest("invalid_late_penalty", "late_penalty is required (null: none)")
	}
	if string(in.LatePenalty) != "null" {
		var v LatePenalty
		if err := json.Unmarshal(in.LatePenalty, &v); err != nil {
			return httpx.BadRequest("invalid_late_penalty", "late_penalty is null or an object")
		}
		p = &v
	}
	if err := p.check(); err != nil {
		return err
	}
	c, err := class(r, a, q, true)
	if err != nil {
		return err
	}
	cur := RuleOf(c)
	if !sameRule(cur, p) {
		params := dbq.SetClassLatePenaltyParams{ID: c.ID, OrgID: c.OrgID, OwnerID: c.OwnerID}
		if p != nil {
			params.Unit, params.Amount, params.Period, params.Cap = &p.Unit, &p.Amount, &p.Period, &p.Cap
		}
		ctx := r.Context()
		if c, err = q.SetClassLatePenalty(ctx, params); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "class.late_penalty_set", "class", c.ID, map[string]any{"from": cur, "to": p}); err != nil {
			return err
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]*LatePenalty{"late_penalty": RuleOf(c)})
}
