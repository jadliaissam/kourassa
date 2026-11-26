package attendance

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Attendance automation (UX5-T01s): the sweeper opens the planned sessions of
// classes whose owner switched attendance_auto_open on, and the sessions the
// system opened or closed are flagged "to verify" until the professor
// confirms them. Spec: docs/specs/attendance.md ("Automation (UX5-T01s)").

// AutoOpenEvery is the auto-open task's interval: a session opens at most this
// long after its planned start.
const AutoOpenEvery = 15 * time.Second

func (s *Service) automationRoutes(reg *authz.Registry) {
	reg.Handle("POST /app/classes/{id}/attendance/sessions/{sessionId}/verify", authz.Professor, s.run(authz.Update, s.verify))
}

// verify answers POST .../sessions/{sessionId}/verify: the professor confirms
// a session the system opened or closed; 200 {session}. Idempotent: a session
// that is not flagged (or already confirmed) is returned unchanged, with no
// audit and no event. A planned session has nothing to confirm (409
// session_not_open). The owner's class only; a read-only class is 409.
func (s *Service) verify(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	ctx := r.Context()
	q := dbq.New(tx)
	c, x, err := locked(ctx, q, a, r)
	if err != nil {
		return err
	}
	if x.Status == "planned" {
		return httpx.Conflict("session_not_open", "a planned session has nothing to verify")
	}
	if x.Status == "cancelled" {
		return sessionCancelled()
	}
	changed, y, err := confirm(ctx, q, x, s.now())
	if err != nil {
		return err
	}
	if changed {
		x = y
		if err := audit.Org(ctx, q, a, c.OrgID, "attendance.session_verified", "class", c.ID, map[string]any{"session": x.ID}); err != nil {
			return err
		}
	}
	v, err := view(ctx, q, x)
	if err != nil {
		return err
	}
	if changed {
		if err := emit(ctx, tx, x); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]Session{"session": v})
}

// confirm marks a flagged session verified by the professor, once: changed is
// false when it was not flagged or already confirmed (x is returned as is).
func confirm(ctx context.Context, q *dbq.Queries, x dbq.AttendanceSession, now time.Time) (changed bool, out dbq.AttendanceSession, err error) {
	y, err := q.VerifyAttendanceSession(ctx, dbq.VerifyAttendanceSessionParams{Now: now, ID: x.ID, OrgID: x.OrgID, ClassID: x.ClassID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, x, nil
	} else if err != nil {
		return false, x, err
	}
	return true, y, nil
}

// errSkip rolls an auto-open's transaction back without being an error.
var errSkip = errors.New("attendance: auto-open skipped")

// AutoOpenDue is the sweeper's auto-open: every planned session of a class
// with attendance_auto_open whose start has come and whose end has not opens,
// each in its own transaction in its org's scope, with the side effects of the
// professor's open (event, lab notifications), audited
// attendance.session_opened by the system with auto: true. It opens only in a
// writable class (not archived, org not archived, owner and membership
// active), re-checks the switch under the class lock, and never opens a
// session that ended, was opened or deleted meanwhile (status = 'planned'
// guard), nor one whose group already has an open session (the one-open index; the
// batch leaves such sessions out). It is idempotent
// across replicas, retries and races. A failure is logged with the session's
// id and retried on the next run; it returns the first error after trying
// every session.
func (s *Service) AutoOpenDue(ctx context.Context) error {
	now := s.now()
	type item struct{ id, org uuid.UUID }
	var batch []item
	if err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) error {
		due, err := dbq.New(tx).DueAutoOpenSessions(ctx, dbq.DueAutoOpenSessionsParams{Now: now, Lim: dueBatch})
		if err != nil {
			return err
		}
		for _, d := range due {
			batch = append(batch, item{d.ID, d.OrgID})
		}
		return nil
	}); err != nil {
		return err
	}
	var first error
	opened := 0
	for _, d := range batch {
		if s.beforeAutoOpen != nil {
			s.beforeAutoOpen(d.id)
		}
		err := db.InTx(ctx, s.pool, db.Scope{OrgID: d.org}, func(tx pgx.Tx) error {
			q := dbq.New(tx)
			// The class first (FOR SHARE: a manual open, the switch and an
			// archive wait or are seen), then the session, as the professor's.
			st, err := q.AutoOpenClassState(ctx, dbq.AutoOpenClassStateParams{ID: d.id, OrgID: d.org})
			if errors.Is(err, pgx.ErrNoRows) {
				return errSkip // deleted since the batch was read
			} else if err != nil {
				return err
			}
			if !st.AutoOpen || st.ReadOnly {
				return errSkip
			}
			x, err := q.AutoOpenAttendanceSession(ctx, dbq.AutoOpenAttendanceSessionParams{Now: now, ID: d.id, OrgID: d.org})
			if errors.Is(err, pgx.ErrNoRows) {
				return errSkip // opened, deleted, moved or ended meanwhile
			} else if err != nil {
				return alreadyOpen(err)
			}
			return s.afterOpen(ctx, tx, nil, x, func(q *dbq.Queries) error {
				return audit.OrgSystem(ctx, q, x.OrgID, "attendance.session_opened", "class", x.ClassID, map[string]any{"session": x.ID, "auto": true})
			}, uuid.Nil, false)
		})
		switch {
		case err == nil:
			opened++
		case errors.Is(err, errSkip):
		default:
			var conflict *httpx.Error
			if errors.As(err, &conflict) && conflict.Code == "session_open" {
				// The group already has an open session (the professor's):
				// nothing to open; the planned one stays until it ends.
				slog.DebugContext(ctx, "attendance: auto-open skipped, the group has an open session", "session", d.id)
				continue
			}
			slog.ErrorContext(ctx, "attendance: auto-open failed", "session", d.id, "err", err)
			if first == nil {
				first = err
			}
		}
	}
	if opened > 0 {
		slog.InfoContext(ctx, "attendance: auto-opened sessions", "count", opened)
	}
	return first
}
