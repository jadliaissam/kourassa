package attendance

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// The live roster (M1-T14): a professor's screen (the laptop, or the phone
// remote: any number of connections) asks for a session's roster over the
// socket and is attached to the session's staff channel, where every new
// record (a check-in, a manual mark) is pushed. A close is the stored
// attendance.session event on the class topic: the screens ask again.
const (
	RosterMessage = "attendance.roster"
	RosterLeave   = "attendance.roster_leave"
	RosterUpdate  = "attendance.roster_update"
	rosterSlot    = "staff"
)

// StaffTopic is a session's staff channel (the live roster screens).
func StaffTopic(session uuid.UUID) string { return "session:" + session.String() + ":staff" }

// RosterRow is one expected student and their record (nil before one).
type RosterRow struct {
	SessionID   uuid.UUID  `json:"session_id,omitzero"`
	MemberID    uuid.UUID  `json:"member_id"`
	Name        string     `json:"name,omitempty"`
	Status      *string    `json:"status"`
	CheckedInAt *time.Time `json:"checked_in_at"`
	Source      *string    `json:"source"`
}

// Roster is the live roster's state.
type Roster struct {
	SessionID        uuid.UUID  `json:"session_id"`
	ClassID          uuid.UUID  `json:"class_id"`
	ClassTitle       string     `json:"class_title"`
	GroupName        string     `json:"group_name"`
	Status           string     `json:"status"`
	OpenedAt         *time.Time `json:"opened_at"`
	EndsAt           time.Time  `json:"ends_at"`
	LateAfterMinutes int32      `json:"late_after_minutes"`
	ReadOnly         string     `json:"read_only,omitempty"`
	// AutoOpened and ToVerify as on Session (UX5-T01s).
	AutoOpened bool        `json:"auto_opened"`
	ToVerify   bool        `json:"to_verify"`
	Members    []RosterRow `json:"members"`
	Now        time.Time   `json:"now"`
}

func (s *Service) rosterSocket(h *realtime.Hub) {
	h.Register(RosterMessage, realtime.Handler{Access: authz.Professor, Run: s.roster})
	h.Register(RosterLeave, realtime.Handler{Access: authz.Professor, Run: func(ctx context.Context, _ auth.Actor, _ json.RawMessage) (any, error) {
		return nil, realtime.Detach(ctx, rosterSlot)
	}})
}

// roster answers attendance.roster {session_id} (the class owner, a read):
// the expected students with their records. The connection is attached
// before the read, so no record committed meanwhile is missed (a row pushed
// and also read is the same row).
func (s *Service) roster(ctx context.Context, a auth.Actor, data json.RawMessage) (any, error) {
	var in struct {
		SessionID uuid.UUID `json:"session_id"`
	}
	if err := json.Unmarshal(data, &in); err != nil || in.SessionID == uuid.Nil {
		return nil, httpx.BadRequest("bad_message", "session_id is required")
	}
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Read); err != nil {
		return nil, err
	}
	scope := a.Scope()
	scope.ReadOnly = true
	owned := func(q *dbq.Queries) (dbq.GetProjectorSessionRow, error) {
		x, err := q.GetProjectorSession(ctx, dbq.GetProjectorSessionParams{ID: in.SessionID, OrgID: a.ActiveOrgID, OwnerID: a.AccountID})
		return x, notFound(err)
	}
	// Ownership first (another professor's session is not attached), then
	// attach, then the read.
	if err := db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) error { _, err := owned(dbq.New(tx)); return err }); err != nil {
		return nil, err
	}
	if err := realtime.Attach(ctx, rosterSlot, StaffTopic(in.SessionID)); err != nil {
		return nil, err
	}
	var out Roster
	err := db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		x, err := owned(q)
		if err != nil {
			return err
		}
		now := s.now()
		out = Roster{SessionID: x.ID, ClassID: x.ClassID, ClassTitle: x.ClassTitle, GroupName: x.GroupName, Status: x.Status,
			OpenedAt: x.OpenedAt, EndsAt: x.EndsAt, LateAfterMinutes: x.LateAfterMinutes, AutoOpened: x.AutoOpened, ToVerify: x.ToVerify,
			Members: []RosterRow{}, Now: now}
		if x.Status == "open" && !x.EndsAt.After(now) {
			out.Status = "closed" // due; the sweeper closes it within seconds
		}
		org, err := q.GetOrg(ctx, a.ActiveOrgID)
		if err != nil {
			return err
		}
		out.ReadOnly = classes.ReadOnlyReason(dbq.Class{ArchivedAt: x.ClassArchivedAt}, org, "active")
		rows, err := q.SessionRoster(ctx, dbq.SessionRosterParams{SessionID: x.ID, OrgID: a.ActiveOrgID})
		if err != nil {
			return err
		}
		for _, r := range rows {
			out.Members = append(out.Members, RosterRow{MemberID: r.MemberID, Name: r.DisplayName, Status: r.Status, CheckedInAt: r.CheckedInAt, Source: r.Source})
		}
		return nil
	})
	if err != nil {
		_ = realtime.Detach(ctx, rosterSlot)
		return nil, err
	}
	return out, nil
}

// mark answers POST .../sessions/{sessionId}/mark {member_id}: the professor
// marks an expected student present (source manual) while the session is
// open, from the laptop or the phone. A student who already has a record
// keeps it (the answer is that record). Audited; pushed to the projector and
// the staff screens after the commit.
func (s *Service) mark(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	var in struct {
		MemberID uuid.UUID `json:"member_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.MemberID == uuid.Nil {
		return httpx.BadRequest("invalid_member", "member_id is required")
	}
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Update); err != nil {
		return err
	}
	var (
		out     RosterRow
		session uuid.UUID
		push    *Tick
	)
	err := db.InTx(r.Context(), s.pool, a.Scope(), func(tx pgx.Tx) (err error) {
		out, session, push, err = s.markTx(r, a, tx, in.MemberID)
		return err
	})
	if err != nil {
		return err
	}
	if push != nil {
		s.publishCheckIn(session, *push)
	}
	return httpx.JSON(w, http.StatusOK, map[string]RosterRow{"record": out})
}

func (s *Service) markTx(r *http.Request, a auth.Actor, tx pgx.Tx, member uuid.UUID) (RosterRow, uuid.UUID, *Tick, error) {
	ctx := r.Context()
	q := dbq.New(tx)
	c, x, err := locked(ctx, q, a, r)
	if err != nil {
		return RosterRow{}, uuid.Nil, nil, err
	}
	now := s.now()
	switch {
	case x.Status == "planned":
		return RosterRow{}, uuid.Nil, nil, httpx.Conflict("session_not_open", "this session has not started")
	case x.Status == "cancelled":
		return RosterRow{}, uuid.Nil, nil, sessionCancelled()
	case x.Status == "closed" || !x.EndsAt.After(now):
		return RosterRow{}, uuid.Nil, nil, sessionClosed()
	}
	m, err := q.GetSessionMember(ctx, dbq.GetSessionMemberParams{SessionID: x.ID, OrgID: c.OrgID, MemberID: member})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (m.Status != "active" || !m.InGroup)) {
		return RosterRow{}, uuid.Nil, nil, httpx.BadRequest("invalid_member", "this student is not expected in this session")
	} else if err != nil {
		return RosterRow{}, uuid.Nil, nil, err
	}
	rec, err := q.CheckIn(ctx, dbq.CheckInParams{SessionID: x.ID, MemberID: m.ID, ClassID: c.ID, OrgID: c.OrgID,
		Status: "present", CheckedInAt: &now, Source: "manual"})
	if err != nil {
		return RosterRow{}, uuid.Nil, nil, err
	}
	var push *Tick
	if rec.Inserted {
		if err := audit.Org(ctx, q, a, c.OrgID, "attendance.marked_present", "class", c.ID, map[string]any{"session": x.ID, "member": m.ID}); err != nil {
			return RosterRow{}, uuid.Nil, nil, err
		}
		// The projector counts it but does not announce the name: the room
		// did not see this student scan.
		push = &Tick{Status: rec.Status, At: now, member: m.ID, source: rec.Source}
	}
	// The professor acted on the session: a flagged one is confirmed (UX5-T01s).
	if changed, y, err := confirm(ctx, q, x, now); err != nil {
		return RosterRow{}, uuid.Nil, nil, err
	} else if changed {
		if err := audit.Org(ctx, q, a, c.OrgID, "attendance.session_verified", "class", c.ID, map[string]any{"session": x.ID, "by": "mark"}); err != nil {
			return RosterRow{}, uuid.Nil, nil, err
		}
		if err := emit(ctx, tx, y); err != nil {
			return RosterRow{}, uuid.Nil, nil, err
		}
	}
	return RosterRow{MemberID: m.ID, Name: m.DisplayName, Status: &rec.Status, CheckedInAt: rec.CheckedInAt, Source: &rec.Source}, x.ID, push, nil
}
