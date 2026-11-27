package classes

// The professor's switches for the notification emails to the class's
// students (owner, 2026-11-15; M7-T01d4; ROADMAP §2.9 rule 12): one per
// student category, all off by default. A student is emailed about a class
// event only when the class's switch and the student's own are on (grades:
// and the org's grade_email_enabled). The bell is unchanged.
// Spec: docs/specs/notifications.md (Email).

import (
	"encoding/json"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/absence"
	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
)

// EmailSettings are a class's switches, named as the student categories
// (notify.ClassCategories).
type EmailSettings struct {
	Announcements bool `json:"announcements"`
	Grades        bool `json:"grades"`
	Absence       bool `json:"absence"`
	Activity      bool `json:"activity"`
	JoinDecisions bool `json:"join_decisions"`
}

func emailOf(c dbq.Class) EmailSettings {
	return EmailSettings{
		Announcements: notify.ClassEmail(c, notify.CatAnnouncements),
		Grades:        notify.ClassEmail(c, notify.CatGrades),
		Absence:       notify.ClassEmail(c, notify.CatAbsence),
		Activity:      notify.ClassEmail(c, notify.CatActivity),
		JoinDecisions: notify.ClassEmail(c, notify.CatJoinDecisions),
	}
}

// byCategory is e keyed by category, for the audit's meta.
func (e EmailSettings) byCategory() map[string]bool {
	return map[string]bool{
		notify.CatAnnouncements: e.Announcements,
		notify.CatGrades:        e.Grades,
		notify.CatAbsence:       e.Absence,
		notify.CatActivity:      e.Activity,
		notify.CatJoinDecisions: e.JoinDecisions,
	}
}

// setEmail answers PUT /app/classes/{id}/email-settings {announcements,
// grades, absence, activity, join_decisions, absence_limit} (any of them;
// the others keep their value): {class}. The owner's class only (another's
// 404), refused on a read-only class (409 class_read_only) and under
// impersonation (403, authz). A save that changes nothing writes nothing; a
// change of a switch is audited class.email_settings_changed with the
// changed categories and their new on/off only.
//
// absence_limit (M7-T07a) is the class's absence alert limit: an integer
// from 1 to 50, or null for off (the default); else 400
// invalid_absence_limit. A change is audited class.absence_limit_set
// {from, to} and re-evaluates the whole class's alerts in this transaction
// (internal/absence); off deletes them.
func (s *Service) setEmail(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := classID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := locked(ctx, q, a, id)
	if err != nil {
		return err
	}
	before := emailOf(c)
	in := struct {
		EmailSettings
		AbsenceLimit json.RawMessage `json:"absence_limit"`
	}{EmailSettings: before}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	limit, setLimit, err := absenceLimit(in.AbsenceLimit)
	if err != nil {
		return err
	}
	changes := map[string]bool{}
	was := before.byCategory()
	for cat, on := range in.byCategory() {
		if was[cat] != on {
			changes[cat] = on
		}
	}
	if len(changes) > 0 {
		e := in.EmailSettings
		if c, err = q.SetClassEmail(ctx, dbq.SetClassEmailParams{
			ID: id, OrgID: a.ActiveOrgID, OwnerID: a.AccountID,
			EmailAnnouncements: e.Announcements, EmailGrades: e.Grades, EmailAbsence: e.Absence,
			EmailActivity: e.Activity, EmailJoinDecisions: e.JoinDecisions,
		}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, a.ActiveOrgID, "class.email_settings_changed", "class", id, map[string]any{"email": changes}); err != nil {
			return err
		}
	}
	var told absence.Told
	if setLimit && !sameLimit(c.AbsenceLimit, limit) {
		from := c.AbsenceLimit
		if c, err = q.SetClassAbsenceLimit(ctx, dbq.SetClassAbsenceLimitParams{AbsenceLimit: limit, ID: id, OrgID: a.ActiveOrgID, OwnerID: a.AccountID}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, a.ActiveOrgID, "class.absence_limit_set", "class", id, map[string]any{"from": from, "to": limit}); err != nil {
			return err
		}
		if limit == nil {
			err = absence.Off(ctx, q, c)
		} else {
			told, err = absence.Evaluate(ctx, q, c, nil)
		}
		if err != nil {
			return err
		}
	}
	course, semester, err := names(ctx, q, a, c)
	if err != nil {
		return err
	}
	// Last: the bells of the alerts the new limit fired.
	if err := told.Tell(ctx, q); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]View{"class": s.view(c, course, semester)})
}

// absenceLimit reads the body's absence_limit: set reports whether it was
// given; a nil limit is off.
func absenceLimit(raw json.RawMessage) (limit *int16, set bool, err error) {
	if len(raw) == 0 {
		return nil, false, nil
	}
	if string(raw) == "null" {
		return nil, true, nil
	}
	var n int
	if err := json.Unmarshal(raw, &n); err != nil || n < absence.MinLimit || n > absence.MaxLimit {
		return nil, false, httpx.BadRequest("invalid_absence_limit", "absence_limit is an integer from 1 to 50, or null")
	}
	v := int16(n)
	return &v, true, nil
}

func sameLimit(a, b *int16) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}
