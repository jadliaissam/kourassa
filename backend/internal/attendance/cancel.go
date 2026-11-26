package attendance

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
)

// Cancellation (H-T01s). The class's owner cancels a planned or open session
// before its end, with a reason, for good: status cancelled, no absent
// records, its records kept but counted nowhere, its open live labs closed,
// its students told (a bell, never an email, never the reason). Spec:
// docs/specs/attendance.md "Cancellation (H-T01s)".

// cancel answers POST .../sessions/{sessionId}/cancel {reason}: 200 {session}.
func (s *Service) cancel(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in struct {
		Reason *string `json:"reason"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	reason := ""
	if in.Reason != nil {
		reason = strings.TrimSpace(*in.Reason)
	}
	if reason == "" || !utf8.ValidString(reason) || strings.ContainsRune(reason, 0) || utf8.RuneCountInString(reason) > reasonMax {
		return httpx.BadRequest("invalid_reason", "a reason of 1 to 500 characters is required")
	}
	ctx := r.Context()
	q := dbq.New(tx)
	// The class FOR NO KEY UPDATE, then the session: the sweeper's close and
	// auto-open take the class FOR SHARE first, a check-in and a live lab's
	// write the session FOR SHARE, so each sees the other's committed state.
	c, x, err := locked(ctx, q, a, r)
	if err != nil {
		return err
	}
	switch x.Status {
	case "closed":
		return sessionClosed()
	case "cancelled":
		return sessionCancelled()
	}
	now := s.now()
	// Until it ends (owner decision 3): the complement of the sweeper's due
	// test (ends_at <= now), so a cancel and an auto-close never both apply.
	if !x.EndsAt.After(now) {
		return sessionEnded()
	}
	from := x.Status
	y, err := q.CancelAttendanceSession(ctx, dbq.CancelAttendanceSessionParams{Now: now, CancelledBy: a.AccountID, Reason: reason, ID: x.ID, OrgID: c.OrgID, ClassID: c.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return sessionEnded() // the guard: closed, opened or ended meanwhile
	} else if err != nil {
		return err
	}
	// A generated session's occurrence is never recreated, whatever its slot
	// does later (the row stays too).
	if err := skipOccurrence(ctx, q, y); err != nil {
		return err
	}
	// Its open live labs close; their submissions stay.
	if err := closeLabs(ctx, q, y, "session_cancelled"); err != nil {
		return err
	}
	// The reason's length only: free text stays on the session (ROADMAP 2.3).
	if err := audit.Org(ctx, q, a, c.OrgID, "attendance.session_cancelled", "class", c.ID,
		map[string]any{"session": y.ID, "from": from, "length": utf8.RuneCountInString(reason)}); err != nil {
		return err
	}
	v, err := view(ctx, q, y)
	if err != nil {
		return err
	}
	start := y.OpenedAt
	if start == nil {
		start = y.PlannedFor
	}
	// The session's students (its group's), never the actor, never the reason.
	told, err := notify.ClassStudents(ctx, q, c.OrgID, c.ID, y.GroupID, notify.SessionCancelled,
		map[string]any{"class": c.ID, "class_title": c.Title, "session": y.ID, "starts_at": start}, a.AccountID)
	if err != nil {
		return err
	}
	// The class event (status only), then the bells, last (user: topics sort
	// after the class: one).
	if err := emit(ctx, tx, y); err != nil {
		return err
	}
	if err := notify.Tell(ctx, q, told, notify.SessionCancelled); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]Session{"session": v})
}

func sessionEnded() error {
	return httpx.Conflict("session_ended", "this session has ended: it can no longer be cancelled")
}
