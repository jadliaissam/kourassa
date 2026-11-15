package classes

// The professor's switches for the notification emails to the class's
// students (owner, 2026-11-15; M7-T01d4; ROADMAP §2.9 rule 12): one per
// student category, all off by default. A student is emailed about a class
// event only when the class's switch and the student's own are on (grades:
// and the org's grade_email_enabled). The bell is unchanged.
// Spec: docs/specs/notifications.md (Email).

import (
	"net/http"

	"github.com/jackc/pgx/v5"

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
// grades, absence, activity, join_decisions} (any of them; the others keep
// their value): {class}. The owner's class only (another's 404), refused on
// a read-only class (409 class_read_only) and under impersonation (403,
// authz). A save that changes nothing writes nothing; a change is audited
// class.email_settings_changed with the changed categories and their new
// on/off only.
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
	in := before
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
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
		if c, err = q.SetClassEmail(ctx, dbq.SetClassEmailParams{
			ID: id, OrgID: a.ActiveOrgID, OwnerID: a.AccountID,
			EmailAnnouncements: in.Announcements, EmailGrades: in.Grades, EmailAbsence: in.Absence,
			EmailActivity: in.Activity, EmailJoinDecisions: in.JoinDecisions,
		}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, a.ActiveOrgID, "class.email_settings_changed", "class", id, map[string]any{"email": changes}); err != nil {
			return err
		}
	}
	course, semester, err := names(ctx, q, a, c)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]View{"class": view(c, course, semester)})
}
