package attendance

import (
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// MySession is an open session a student can check in to (M1-T13), with
// their own record once they have one. Never the secret or a code.
type MySession struct {
	ID               uuid.UUID  `json:"id"`
	GroupName        string     `json:"group_name"`
	GroupKind        string     `json:"group_kind"`
	OpenedAt         *time.Time `json:"opened_at"`
	EndsAt           time.Time  `json:"ends_at"`
	LateAfterMinutes int32      `json:"late_after_minutes"`
	// CheckIn is the student's record: present or late (their check-in, or
	// the professor's mark), or excused; nil before.
	CheckIn *MyRecord `json:"check_in"`
}

// MyRecord is the student's own record in a session.
type MyRecord struct {
	Status      string     `json:"status"`
	CheckedInAt *time.Time `json:"checked_in_at"`
	Source      string     `json:"source"`
}

// MyAbsence is the student's count of unexcused absences (their absent
// records over the class's closed sessions) against the class's limit
// (M7-T07a).
type MyAbsence struct {
	Count int32 `json:"count"`
	Limit int16 `json:"limit"`
}

// mine answers GET /app/me/classes/{id}/attendance: {sessions, absence},
// the open sessions of the student's groups in the class (or of the whole
// class), and absence: {count, limit} when the class has an absence limit
// (null when it has none). Empty sessions and a null absence when the
// student is not an active member. The class page refetches it on
// attendance.session (the class: topic).
func (s *Service) mine(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	cid, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	q := dbq.New(tx)
	rows, err := q.MyOpenSessions(r.Context(), dbq.MyOpenSessionsParams{OrgID: a.ActiveOrgID, ClassID: cid, AccountID: a.AccountID, Now: s.now()})
	if err != nil {
		return err
	}
	out := make([]MySession, 0, len(rows))
	for _, x := range rows {
		m := MySession{ID: x.ID, GroupName: x.GroupName, GroupKind: x.GroupKind, OpenedAt: x.OpenedAt, EndsAt: x.EndsAt, LateAfterMinutes: x.LateAfterMinutes}
		if x.RecordStatus != nil {
			m.CheckIn = &MyRecord{Status: *x.RecordStatus, CheckedInAt: x.RecordCheckedInAt, Source: *x.RecordSource}
		}
		out = append(out, m)
	}
	var mine *MyAbsence
	c, err := q.MyAbsenceCount(r.Context(), dbq.MyAbsenceCountParams{OrgID: a.ActiveOrgID, ClassID: cid, AccountID: a.AccountID})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err == nil && c.AbsenceLimit != nil {
		mine = &MyAbsence{Count: c.Absent, Limit: *c.AbsenceLimit}
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"sessions": out, "absence": mine})
}
