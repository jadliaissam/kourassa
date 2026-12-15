// Package attendance serves a class's attendance sessions (M1-T10): start
// one now for a group, plan one for a date and time and open it later,
// change its end or late window, close it by hand, and the sweeper's
// auto-close at its end. Closing writes an absent record for every active
// member of the group who has none. Students check in (M1-T11, checkin.go)
// with the projector's rotating token or code. Spec:
// docs/specs/attendance.md.
package attendance

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"
	// The Ramadan shifts are the build's, in tests too (cmd/kourassa embeds it as well).
	_ "time/tzdata"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/absence"
	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/labs"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

const (
	// SessionChanged is the stored event on the class: topic when one of its
	// sessions starts, is planned, changes, opens, closes, is cancelled or is
	// deleted.
	SessionChanged = "attendance.session"
	// plannedLayout is a planned session's start as the professor picks it:
	// a wall-clock date and time in the org's time zone.
	plannedLayout = "2006-01-02T15:04"
	// dueBatch bounds one auto-close run; the sweeper runs every closeEvery.
	dueBatch = 200
	// CloseEvery is the auto-close task's interval: a session closes at most
	// this long after its end (ROADMAP: ≤ 1 min).
	CloseEvery = 15 * time.Second
	secretLen  = 32
)

// Config is what check-in needs from the server's configuration.
type Config struct {
	// BaseURL is the site's address (PUBLIC_BASE_URL), for the QR deep link.
	BaseURL string
	// TrustProxyHeaders: take the client IP from X-Real-IP (see auth.ClientIP).
	TrustProxyHeaders bool
	// WrongCodePerMin bounds a student's refused check-ins per minute
	// (CHECKIN_WRONG_RATE_PER_MIN; 0 is the default, 5).
	WrongCodePerMin int
}

// Service serves the session and check-in routes on the request pool.
type Service struct {
	pool *pgxpool.Pool
	cfg  Config
	now  func() time.Time
	// wrong counts a student's refused check-ins (wrong or expired code,
	// token or ticket); ticketFails the anonymous ticket failures per IP.
	wrong, ticketFails *auth.Limiter
	// pub pushes check-ins to the projectors (Socket); nil without a hub.
	pub Publisher
	// files confirms a justification's upload (M1-T21); nil: none accepted.
	files *files.Service
	// beforeTimetableClass runs before each class's timetable transaction
	// (tests: a change between the batch's read and the class's lock).
	beforeTimetableClass func(class uuid.UUID)
	// beforeAutoOpen runs before each session's auto-open transaction (tests:
	// a manual open or delete between the sweeper's batch and the session).
	beforeAutoOpen func(session uuid.UUID)
}

// WithFiles lets students attach a file to a justification (M1-T21).
func (s *Service) WithFiles(f *files.Service) *Service { s.files = f; return s }

// New returns a Service on pool, the request pool.
func New(pool *pgxpool.Pool, cfg Config) *Service {
	if cfg.WrongCodePerMin <= 0 {
		cfg.WrongCodePerMin = 5
	}
	return &Service{pool: pool, cfg: cfg, now: time.Now, wrong: auth.NewLimiter(cfg.WrongCodePerMin, time.Minute),
		ticketFails: auth.NewLimiter(ticketFailuresPerMin, time.Minute)}
}

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// Routes registers the professor's session routes under a class and the
// check-in routes.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("GET /app/classes/{id}/attendance/sessions", authz.Professor, s.run(authz.Read, s.list))
	reg.Handle("POST /app/classes/{id}/attendance/sessions", authz.Professor, s.run(authz.Create, s.create))
	reg.Handle("PUT /app/classes/{id}/attendance/sessions/{sessionId}", authz.Professor, s.run(authz.Update, s.update))
	reg.Handle("POST /app/classes/{id}/attendance/sessions/{sessionId}/open", authz.Professor, s.run(authz.Update, s.open))
	reg.Handle("POST /app/classes/{id}/attendance/sessions/{sessionId}/close", authz.Professor, s.run(authz.Update, s.close))
	reg.Handle("DELETE /app/classes/{id}/attendance/sessions/{sessionId}", authz.Professor, s.run(authz.Delete, s.delete))
	reg.Handle("POST /app/classes/{id}/attendance/sessions/{sessionId}/cancel", authz.Professor, s.run(authz.Update, s.cancel))
	reg.Handle("POST /app/classes/{id}/attendance/sessions/{sessionId}/mark", authz.Professor, s.mark)
	reg.Handle("GET /app/me/classes/{id}/attendance", authz.Student, s.run(authz.Read, s.mine))
	s.checkInRoutes(reg)
	s.correctionRoutes(reg)
	s.historyRoutes(reg)
	s.statsRoutes(reg)
	s.justificationRoutes(reg)
	s.timetableRoutes(reg)
	s.automationRoutes(reg)
}

type handler func(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error

// run authorizes act on the active org's data and runs h in one transaction.
func (s *Service) run(act authz.Action, h handler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, act); err != nil {
			return err
		}
		scope := a.Scope()
		scope.ReadOnly = !act.IsWrite()
		return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return h(w, r, a, tx) })
	}
}

// Counts are a session's records by status.
type Counts struct {
	Present int64 `json:"present"`
	Late    int64 `json:"late"`
	Absent  int64 `json:"absent"`
	Excused int64 `json:"excused"`
}

// Session is a session as the API returns it (never its secret).
type Session struct {
	ID               uuid.UUID  `json:"id"`
	GroupID          *uuid.UUID `json:"group_id"`
	GroupName        string     `json:"group_name"`
	GroupKind        string     `json:"group_kind"`
	Status           string     `json:"status"`
	PlannedFor       *time.Time `json:"planned_for"`
	OpenedAt         *time.Time `json:"opened_at"`
	EndsAt           time.Time  `json:"ends_at"`
	LateAfterMinutes int32      `json:"late_after_minutes"`
	ClosedAt         *time.Time `json:"closed_at"`
	// SlotID is the timetable slot that generated it (M7-T06a), and Room
	// that slot's room ('' without one); null for a session created by hand
	// or whose slot was deleted.
	SlotID *uuid.UUID `json:"slot_id"`
	Room   string     `json:"room"`
	// AutoOpened: the sweeper opened it (UX5-T01s, information only).
	// ToVerify: the sweeper closed it with nobody checked in and the
	// professor has not confirmed it yet.
	AutoOpened bool `json:"auto_opened"`
	ToVerify   bool `json:"to_verify"`
	// CancelledAt and CancelReason: a cancelled session's (H-T01s), null
	// otherwise. The reason is the owner's only: no student read carries it.
	CancelledAt  *time.Time `json:"cancelled_at"`
	CancelReason *string    `json:"cancel_reason"`
	Counts
}

// toVerify is the "à vérifier" flag of a session row (UX5-T01s).
func toVerify(x dbq.AttendanceSession) bool { return x.ToVerifyAt != nil && x.VerifiedAt == nil }

func pathID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		return uuid.Nil, httpx.NotFound("not_found")
	}
	return id, nil
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	}
	return err
}

// view loads what a session's view adds to its row: its group and counts.
func view(ctx context.Context, q *dbq.Queries, x dbq.AttendanceSession) (Session, error) {
	v := Session{ID: x.ID, GroupID: x.GroupID, Status: x.Status, PlannedFor: x.PlannedFor, OpenedAt: x.OpenedAt, EndsAt: x.EndsAt,
		LateAfterMinutes: x.LateAfterMinutes, ClosedAt: x.ClosedAt, SlotID: x.SlotID,
		AutoOpened: x.AutoOpenedAt != nil, ToVerify: toVerify(x), CancelledAt: x.CancelledAt, CancelReason: x.CancelReason}
	if x.SlotID != nil {
		room, err := q.GetTimetableSlotRoom(ctx, dbq.GetTimetableSlotRoomParams{ID: *x.SlotID, OrgID: x.OrgID, ClassID: x.ClassID})
		if err != nil {
			return v, err
		}
		v.Room = room
	}
	if x.GroupID != nil {
		g, err := q.GetClassGroup(ctx, dbq.GetClassGroupParams{ID: *x.GroupID, OrgID: x.OrgID, ClassID: x.ClassID})
		if err != nil {
			return v, err
		}
		v.GroupName, v.GroupKind = g.Name, g.Kind
	}
	counts, err := q.CountAttendanceRecords(ctx, dbq.CountAttendanceRecordsParams{OrgID: x.OrgID, SessionID: x.ID})
	if err != nil {
		return v, err
	}
	for _, c := range counts {
		switch c.Status {
		case "present":
			v.Present = c.Count
		case "late":
			v.Late = c.Count
		case "absent":
			v.Absent = c.Count
		case "excused":
			v.Excused = c.Count
		}
	}
	return v, nil
}

// list answers GET .../attendance/sessions: the class's open sessions, then
// its planned and cancelled ones by date (a generated or cancelled one ended
// over StaleAfter ago left). Closed sessions are listed by the Attendance tab
// (M1-T18).
func (s *Service) list(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Owned(ctx, q, a, cid)
	if err != nil {
		return err
	}
	rows, err := q.ListCurrentAttendanceSessions(ctx, dbq.ListCurrentAttendanceSessionsParams{OrgID: c.OrgID, ClassID: c.ID, StaleBefore: s.now().Add(-StaleAfter)})
	if err != nil {
		return err
	}
	out := make([]Session, 0, len(rows))
	for _, x := range rows {
		out = append(out, Session{x.ID, x.GroupID, x.GroupName, x.GroupKind, x.Status, x.PlannedFor, x.OpenedAt, x.EndsAt,
			x.LateAfterMinutes, x.ClosedAt, x.SlotID, x.Room, x.AutoOpened, x.ToVerify, x.CancelledAt, x.CancelReason, Counts{x.Present, x.Late, x.Absent, x.Excused}})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]Session{"sessions": out})
}

// body is a session's create or update body. On an update an absent field
// keeps its value; group_id null is the whole class.
type body struct {
	GroupID          json.RawMessage `json:"group_id"`
	Minutes          *int32          `json:"minutes"`
	LateAfterMinutes *int32          `json:"late_after_minutes"`
	PlannedFor       *string         `json:"planned_for"`
	// HeldAt (create only): the local start of a session that already took
	// place; it is recorded closed, its expected students absent.
	HeldAt *string `json:"held_at"`
}

// heldWindow bounds how far back a past session is recorded.
const heldWindow = 366 * 24 * time.Hour

func validMinutes(m int32) error {
	if m < 10 || m > 480 {
		return httpx.BadRequest("invalid_minutes", "minutes must be 10 to 480")
	}
	return nil
}

func validLate(m int32) error {
	if m < 0 || m > 120 {
		return httpx.BadRequest("invalid_late_after_minutes", "late_after_minutes must be 0 to 120")
	}
	return nil
}

// group reads group_id: absent or null (the whole class; an update checks
// presence itself) or a group of the class, which it returns.
func group(ctx context.Context, q *dbq.Queries, c dbq.Class, raw json.RawMessage) (id *uuid.UUID, g dbq.ClassGroup, err error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, g, nil
	}
	bad := httpx.BadRequest("invalid_group", "group_id is not a group of this class")
	var gid uuid.UUID
	if err := json.Unmarshal(raw, &gid); err != nil {
		return nil, g, bad
	}
	g, err = q.GetClassGroup(ctx, dbq.GetClassGroupParams{ID: gid, OrgID: c.OrgID, ClassID: c.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, g, bad
	} else if err != nil {
		return nil, g, err
	}
	return &gid, g, nil
}

// plannedStart reads a wall-clock start in the org's time zone (the
// embedded tzdata, so the Ramadan shifts are the build's) and wants it in
// the future.
// keep is a start already stored, accepted even in the past.
func plannedStart(ctx context.Context, q *dbq.Queries, c dbq.Class, local string, now time.Time, keep time.Time) (time.Time, error) {
	t, err := localTime(ctx, q, c, local)
	if err != nil {
		return time.Time{}, err
	} else if t.IsZero() {
		return time.Time{}, httpx.BadRequest("invalid_planned_for", "planned_for must be a local date and time, YYYY-MM-DDTHH:MM")
	}
	if !t.After(now) && !t.Equal(keep) {
		return time.Time{}, httpx.BadRequest("planned_in_past", "planned_for must be in the future")
	}
	return t, nil
}

// localTime reads a wall-clock date and time in the org's time zone; the
// zero time when it does not parse.
func localTime(ctx context.Context, q *dbq.Queries, c dbq.Class, local string) (time.Time, error) {
	org, err := q.GetOrg(ctx, c.OrgID)
	if err != nil {
		return time.Time{}, err
	}
	loc, err := time.LoadLocation(org.Timezone)
	if err != nil {
		return time.Time{}, err
	}
	t, err := time.ParseInLocation(plannedLayout, local, loc)
	if err != nil {
		return time.Time{}, nil
	}
	return t, nil
}

// heldSession reads a past session's start and end: it ended by now and
// started within heldWindow.
func heldSession(ctx context.Context, q *dbq.Queries, c dbq.Class, local string, minutes int32, now time.Time) (time.Time, time.Time, error) {
	start, err := localTime(ctx, q, c, local)
	if err != nil {
		return start, start, err
	} else if start.IsZero() {
		return start, start, httpx.BadRequest("invalid_held_at", "held_at must be a local date and time, YYYY-MM-DDTHH:MM")
	}
	end := start.Add(time.Duration(minutes) * time.Minute)
	if end.After(now) {
		return start, end, httpx.BadRequest("held_not_ended", "a past session must have ended: start it now instead")
	}
	if start.Before(now.Add(-heldWindow)) {
		return start, end, httpx.BadRequest("held_too_old", "a past session is at most a year old")
	}
	return start, end, nil
}

func newSecret() ([]byte, error) {
	b := make([]byte, secretLen)
	_, err := rand.Read(b)
	return b, err
}

// alreadyOpen turns the one-open-session index's violation into a 409.
func alreadyOpen(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" && pe.ConstraintName == "attendance_sessions_one_open" {
		return httpx.Conflict("session_open", "this group already has an open session")
	}
	return err
}

// emit tells the class's connections that a session changed; last in the
// transaction (realtime.Emit).
func emit(ctx context.Context, tx pgx.Tx, x dbq.AttendanceSession) error {
	_, err := realtime.Emit(ctx, tx, classes.ClassTopic(x.ClassID), SessionChanged, map[string]any{"session": x.ID, "status": x.Status})
	return err
}

// create answers POST .../attendance/sessions: without planned_for the
// session opens now and ends after minutes (the class default); with it, it
// is planned for that local date and time.
func (s *Service) create(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in body
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Locked(ctx, q, a, cid)
	if err != nil {
		return err
	}
	minutes, late := c.DefaultSessionMinutes, c.DefaultLateAfterMinutes
	if in.Minutes != nil {
		minutes = *in.Minutes
	}
	if in.LateAfterMinutes != nil {
		late = *in.LateAfterMinutes
	}
	if err := validMinutes(minutes); err != nil {
		return err
	}
	if err := validLate(late); err != nil {
		return err
	}
	gid, g, err := group(ctx, q, c, in.GroupID)
	if err != nil {
		return err
	}
	secret, err := newSecret()
	if err != nil {
		return err
	}
	now := s.now()
	if in.HeldAt != nil {
		if in.PlannedFor != nil {
			return httpx.BadRequest("invalid_held_at", "held_at and planned_for cannot both be set")
		}
		return s.createHeld(w, r, a, tx, c, g, gid, *in.HeldAt, minutes, late, secret, now)
	}
	p := dbq.CreateAttendanceSessionParams{ID: db.NewID(), OrgID: c.OrgID, ClassID: c.ID, GroupID: gid, LateAfterMinutes: late,
		Secret: secret, CreatedBy: a.AccountID}
	action := "attendance.session_started"
	if in.PlannedFor != nil {
		start, err := plannedStart(ctx, q, c, *in.PlannedFor, now, time.Time{})
		if err != nil {
			return err
		}
		p.Status, p.PlannedFor, p.EndsAt = "planned", &start, start.Add(time.Duration(minutes)*time.Minute)
		action = "attendance.session_planned"
	} else {
		p.Status, p.OpenedAt, p.EndsAt = "open", &now, now.Add(time.Duration(minutes)*time.Minute)
	}
	x, err := q.CreateAttendanceSession(ctx, p)
	if err != nil {
		return alreadyOpen(err)
	}
	if err := audit.Org(ctx, q, a, c.OrgID, action, "class", c.ID, map[string]any{"session": x.ID, "group": x.GroupID}); err != nil {
		return err
	}
	// A new session: its group is known and it has no records.
	v := Session{ID: x.ID, GroupID: x.GroupID, GroupName: g.Name, GroupKind: g.Kind, Status: x.Status, PlannedFor: x.PlannedFor,
		OpenedAt: x.OpenedAt, EndsAt: x.EndsAt, LateAfterMinutes: x.LateAfterMinutes}
	if err := emit(ctx, tx, x); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]Session{"session": v})
}

// createHeld records a session that already took place (held_at): created
// closed at its end, its expected students absent (as at a close), then
// corrected like any closed session. Their absence alerts are evaluated as
// at a close; it emits, then the bells.
func (s *Service) createHeld(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx, c dbq.Class, g dbq.ClassGroup, gid *uuid.UUID,
	local string, minutes, late int32, secret []byte, now time.Time) error {
	ctx := r.Context()
	q := dbq.New(tx)
	start, end, err := heldSession(ctx, q, c, local, minutes, now)
	if err != nil {
		return err
	}
	x, err := q.CreatePastAttendanceSession(ctx, dbq.CreatePastAttendanceSessionParams{ID: db.NewID(), OrgID: c.OrgID, ClassID: c.ID, GroupID: gid,
		OpenedAt: start, EndsAt: end, LateAfterMinutes: late, Secret: secret, CreatedBy: a.AccountID})
	if err != nil {
		return err
	}
	n, err := q.WriteAbsentRecords(ctx, dbq.WriteAbsentRecordsParams{SessionID: x.ID, OrgID: x.OrgID, ClassID: x.ClassID, GroupID: x.GroupID})
	if err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "attendance.session_recorded", "class", c.ID, map[string]any{"session": x.ID, "group": x.GroupID, "absent": n}); err != nil {
		return err
	}
	var told absence.Told
	if c.AbsenceLimit != nil {
		members, err := q.SessionRecordMembers(ctx, dbq.SessionRecordMembersParams{SessionID: x.ID, OrgID: x.OrgID})
		if err != nil {
			return err
		}
		if told, err = absence.Evaluate(ctx, q, c, members); err != nil {
			return err
		}
	}
	v := Session{ID: x.ID, GroupID: x.GroupID, GroupName: g.Name, GroupKind: g.Kind, Status: x.Status, OpenedAt: x.OpenedAt, EndsAt: x.EndsAt,
		LateAfterMinutes: x.LateAfterMinutes, ClosedAt: x.ClosedAt, Counts: Counts{Absent: n}}
	if err := emit(ctx, tx, x); err != nil {
		return err
	}
	if err := told.Tell(ctx, q); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]Session{"session": v})
}

// locked loads the actor's class (refusing a read-only one) and one of its
// sessions, both locked until the commit.
func locked(ctx context.Context, q *dbq.Queries, a auth.Actor, r *http.Request) (dbq.Class, dbq.AttendanceSession, error) {
	cid, err := pathID(r, "id")
	if err != nil {
		return dbq.Class{}, dbq.AttendanceSession{}, err
	}
	sid, err := pathID(r, "sessionId")
	if err != nil {
		return dbq.Class{}, dbq.AttendanceSession{}, err
	}
	c, err := classes.Locked(ctx, q, a, cid)
	if err != nil {
		return c, dbq.AttendanceSession{}, err
	}
	x, err := q.GetAttendanceSessionForUpdate(ctx, dbq.GetAttendanceSessionForUpdateParams{ID: sid, OrgID: c.OrgID, ClassID: c.ID})
	return c, x, notFound(err)
}

func sessionClosed() error { return httpx.Conflict("session_closed", "this session is closed") }

// sessionCancelled refuses any change to a cancelled session (H-T01s): it is
// final.
func sessionCancelled() error {
	return httpx.Conflict("session_cancelled", "this session is cancelled")
}

// update answers PUT .../sessions/{sessionId}: minutes (the length from the
// start, so the end) and late_after_minutes before or during the session;
// planned_for and group_id while it is planned. An unchanged save writes
// nothing; a change to a generated session records its occurrence's skip
// (M7-T06a): a slot change no longer moves it.
func (s *Service) update(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in body
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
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
	planned := x.Status == "planned"
	if !planned && (in.PlannedFor != nil || len(in.GroupID) > 0) {
		return httpx.Conflict("session_not_planned", "only a planned session changes its group or start")
	}
	now := s.now()
	start := x.PlannedFor
	if !planned {
		start = x.OpenedAt
	}
	p := dbq.UpdateAttendanceSessionParams{ID: x.ID, OrgID: c.OrgID, ClassID: c.ID, GroupID: x.GroupID, PlannedFor: x.PlannedFor,
		LateAfterMinutes: x.LateAfterMinutes}
	length := x.EndsAt.Sub(*start)
	var fields []string
	if in.Minutes != nil {
		if err := validMinutes(*in.Minutes); err != nil {
			return err
		}
		length = time.Duration(*in.Minutes) * time.Minute
	}
	if in.LateAfterMinutes != nil {
		if err := validLate(*in.LateAfterMinutes); err != nil {
			return err
		}
		p.LateAfterMinutes = *in.LateAfterMinutes
	}
	if len(in.GroupID) > 0 {
		gid, _, err := group(ctx, q, c, in.GroupID)
		if err != nil {
			return err
		}
		p.GroupID = gid
	}
	if in.PlannedFor != nil {
		// An unchanged start is kept even once it has passed.
		t, err := plannedStart(ctx, q, c, *in.PlannedFor, now, *x.PlannedFor)
		if err != nil {
			return err
		}
		p.PlannedFor, start = &t, &t
	}
	p.EndsAt = start.Add(length)
	// 3: only a new end must be in the future (the sweeper may not have closed a due session yet).
	if !planned && !p.EndsAt.Equal(x.EndsAt) && !p.EndsAt.After(now) {
		return httpx.BadRequest("ends_in_past", "an open session must end after now: close it instead")
	}
	add := func(diff bool, name string) {
		if diff {
			fields = append(fields, name)
		}
	}
	add(!p.EndsAt.Equal(x.EndsAt), "ends_at")
	add(p.LateAfterMinutes != x.LateAfterMinutes, "late_after_minutes")
	add(!sameID(p.GroupID, x.GroupID), "group_id")
	add(planned && !p.PlannedFor.Equal(*x.PlannedFor), "planned_for")
	if len(fields) > 0 {
		if x, err = q.UpdateAttendanceSession(ctx, p); err != nil {
			return err
		}
		if err := skipOccurrence(ctx, q, x); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "attendance.session_updated", "class", c.ID, map[string]any{"session": x.ID, "fields": fields}); err != nil {
			return err
		}
	}
	v, err := view(ctx, q, x)
	if err != nil {
		return err
	}
	if len(fields) > 0 {
		if err := emit(ctx, tx, x); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]Session{"session": v})
}

func sameID(a, b *uuid.UUID) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

// open answers POST .../open: a planned session opens now and keeps its
// length.
func (s *Service) open(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	ctx := r.Context()
	q := dbq.New(tx)
	c, x, err := locked(ctx, q, a, r)
	if err != nil {
		return err
	}
	if x.Status == "cancelled" {
		return sessionCancelled()
	}
	if x.Status != "planned" {
		return httpx.Conflict("session_not_planned", "this session is already open or closed")
	}
	if x, err = q.OpenAttendanceSession(ctx, dbq.OpenAttendanceSessionParams{Now: s.now(), ID: x.ID, OrgID: c.OrgID, ClassID: c.ID}); err != nil {
		return alreadyOpen(err)
	}
	return s.afterOpen(ctx, tx, w, x, func(q *dbq.Queries) error {
		return audit.Org(ctx, q, a, c.OrgID, "attendance.session_opened", "class", c.ID, map[string]any{"session": x.ID})
	}, a.AccountID, true)
}

// afterOpen is what an opened session writes, the same whoever opened it (the
// professor's route, the sweeper's auto-open): the audit (written by audit),
// its open live labs' notifications (M7-T01c; told excludes by, uuid.Nil for
// the system), the class event and the bells, last. With respond it answers
// 200 {session} on w; the sweeper passes false and w nil.
func (s *Service) afterOpen(ctx context.Context, tx pgx.Tx, w http.ResponseWriter, x dbq.AttendanceSession, audited func(q *dbq.Queries) error, by uuid.UUID, respond bool) error {
	q := dbq.New(tx)
	if err := audited(q); err != nil {
		return err
	}
	// Its open live labs show now: their students (the session's group) are
	// told, once each (M7-T01c).
	told, err := s.tellLabs(ctx, q, x, by)
	if err != nil {
		return err
	}
	var v Session
	if respond {
		if v, err = view(ctx, q, x); err != nil {
			return err
		}
	}
	if err := emit(ctx, tx, x); err != nil {
		return err
	}
	// Last: the bells, after the class: topic; one Tell over every lab's
	// students, so the user: topics are taken once, in sorted order.
	if err := notify.Tell(ctx, q, told, notify.LabOpened); err != nil {
		return err
	}
	if !respond {
		return nil
	}
	return httpx.JSON(w, http.StatusOK, map[string]Session{"session": v})
}

// tellLabs writes the lab.opened notifications of the session's open live
// labs not told yet (labs.NotifyOpened) and returns every recipient once,
// sorted, for one notify.Tell.
func (s *Service) tellLabs(ctx context.Context, q *dbq.Queries, x dbq.AttendanceSession, by uuid.UUID) ([]uuid.UUID, error) {
	ids, err := q.SessionLabsToTell(ctx, dbq.SessionLabsToTellParams{SessionID: &x.ID, OrgID: x.OrgID})
	if err != nil {
		return nil, err
	}
	var all []uuid.UUID
	for _, id := range ids {
		told, err := labs.NotifyOpened(ctx, q, x.OrgID, id, s.now(), by)
		if err != nil {
			return nil, err
		}
		all = append(all, told...)
	}
	slices.SortFunc(all, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	return slices.Compact(all), nil
}

// closeSession closes an open session, writes the absent records and
// closes the session's open live labs (M4-T03), once:
// it reports false when the session was not open (or, dueOnly, not yet due).
// In the same transaction it evaluates the absence alerts of the session's
// students (M7-T07a), the class locked first (as the professor's close
// does) so a change of the limit is ordered with it. It emits, so it is
// the transaction's last write.
func closeSession(ctx context.Context, tx pgx.Tx, id, org uuid.UUID, by *uuid.UUID, now time.Time, dueOnly bool,
	before func(dbq.AttendanceSession, int64) error) (dbq.AttendanceSession, bool, error) {
	q := dbq.New(tx)
	// FOR SHARE orders a close with a limit change and with the
	// professor's actions (FOR NO KEY UPDATE), not with another close of the
	// same class: two closes at once would each count without the other's
	// absences and could both miss a level. The professor's closes take the
	// class FOR NO KEY UPDATE first (classes.Locked), and the sweeper's closes
	// run one at a time, each in its own transaction, in the single runner
	// the sweeper's PGLocker elects (one replica at a time).
	c, err := q.LockSessionClass(ctx, dbq.LockSessionClassParams{SessionID: id, OrgID: org})
	if errors.Is(err, pgx.ErrNoRows) {
		return dbq.AttendanceSession{}, false, nil
	} else if err != nil {
		return dbq.AttendanceSession{}, false, err
	}
	x, err := q.CloseAttendanceSession(ctx, dbq.CloseAttendanceSessionParams{Now: now, ClosedBy: by, ID: id, OrgID: org, DueOnly: dueOnly})
	if errors.Is(err, pgx.ErrNoRows) {
		return x, false, nil
	} else if err != nil {
		return x, false, err
	}
	n, err := q.WriteAbsentRecords(ctx, dbq.WriteAbsentRecordsParams{SessionID: x.ID, OrgID: x.OrgID, ClassID: x.ClassID, GroupID: x.GroupID})
	if err != nil {
		return x, false, err
	}
	// The sweeper's close of a writable class where nobody checked in is
	// flagged "to verify" (UX5-T01s): the professor may have forgotten the call.
	if by == nil {
		if _, err := q.FlagSessionToVerify(ctx, dbq.FlagSessionToVerifyParams{Now: now, ID: x.ID, OrgID: x.OrgID}); err != nil {
			return x, false, err
		}
	}
	// Its open live labs close with it (M4-T03), in this transaction: no
	// answer is taken after the session's close.
	if err := closeLabs(ctx, q, x, "session"); err != nil {
		return x, false, err
	}
	// The absence alerts (M7-T07a) of the students with a record here (the
	// only counts the close changes).
	var told absence.Told
	if c.AbsenceLimit != nil {
		members, err := q.SessionRecordMembers(ctx, dbq.SessionRecordMembersParams{SessionID: x.ID, OrgID: x.OrgID})
		if err != nil {
			return x, false, err
		}
		if told, err = absence.Evaluate(ctx, q, c, members); err != nil {
			return x, false, err
		}
	}
	if before != nil {
		if err := before(x, n); err != nil {
			return x, false, err
		}
	}
	if err := emit(ctx, tx, x); err != nil {
		return x, false, err
	}
	// Last: the bells (user: topics sort after the class: one).
	return x, true, told.Tell(ctx, q)
}

// closeLabs closes the session's open live labs, audited by the system with
// reason (M4-T03: "session" at its close; H-T01s: "session_cancelled"), and
// their pending help requests (UX10-T02s), in the caller's transaction.
func closeLabs(ctx context.Context, q *dbq.Queries, x dbq.AttendanceSession, reason string) error {
	labs, err := q.CloseSessionLabs(ctx, dbq.CloseSessionLabsParams{SessionID: &x.ID, OrgID: x.OrgID})
	if err != nil {
		return err
	}
	for _, id := range labs {
		if err := audit.OrgSystem(ctx, q, x.OrgID, "lab.closed", "lab", id, map[string]any{"reason": reason, "session": x.ID}); err != nil {
			return err
		}
	}
	if len(labs) > 0 {
		if _, err := q.CloseLabsHelp(ctx, dbq.CloseLabsHelpParams{LabIds: labs, OrgID: x.OrgID}); err != nil {
			return err
		}
	}
	return nil
}

// close answers POST .../close: the professor ends an open session before
// its end; absentees get their records as at the auto-close.
func (s *Service) close(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	ctx := r.Context()
	q := dbq.New(tx)
	c, x, err := locked(ctx, q, a, r)
	if err != nil {
		return err
	}
	switch x.Status {
	case "planned":
		return httpx.Conflict("session_not_open", "a planned session is deleted, not closed")
	case "closed":
		return sessionClosed()
	case "cancelled":
		return sessionCancelled()
	}
	var v Session
	x, _, err = closeSession(ctx, tx, x.ID, c.OrgID, &a.AccountID, s.now(), false, func(x dbq.AttendanceSession, absent int64) (err error) {
		if err := audit.Org(ctx, q, a, c.OrgID, "attendance.session_closed", "class", c.ID, map[string]any{"session": x.ID, "absent": absent}); err != nil {
			return err
		}
		v, err = view(ctx, q, x)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]Session{"session": v})
}

// delete answers DELETE .../sessions/{sessionId}: only a planned session. A
// generated one records its occurrence's skip (M7-T06a): it is not
// generated again.
func (s *Service) delete(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	ctx := r.Context()
	q := dbq.New(tx)
	c, x, err := locked(ctx, q, a, r)
	if err != nil {
		return err
	}
	if x.Status == "cancelled" {
		return sessionCancelled()
	}
	if x.Status != "planned" {
		return httpx.Conflict("session_not_planned", "only a planned session can be deleted")
	}
	// A live lab belongs to it (M4-T01a): the professor moves or deletes the
	// lab first (labs lock the class too, so no lab appears meanwhile).
	if has, err := q.AttendanceSessionHasLabs(ctx, dbq.AttendanceSessionHasLabsParams{ID: &x.ID, OrgID: c.OrgID}); err != nil {
		return err
	} else if has {
		return httpx.Conflict("session_has_labs", "a lab belongs to this session")
	}
	if _, err := q.DeletePlannedAttendanceSession(ctx, dbq.DeletePlannedAttendanceSessionParams{ID: x.ID, OrgID: c.OrgID, ClassID: c.ID}); err != nil {
		return err
	}
	if err := skipOccurrence(ctx, q, x); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "attendance.session_deleted", "class", c.ID, map[string]any{"session": x.ID}); err != nil {
		return err
	}
	x.Status = "deleted"
	if err := emit(ctx, tx, x); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// CloseDue is the sweeper's auto-close: every open session past its end
// closes, and every open session of a read-only class (archived, its org
// archived, its owner deactivated; M1-T22) closes at once; each in its own
// transaction in its org's scope, with absent records for its absentees.
// It is idempotent: a session closes once, whether two replicas, a retry or
// the professor race it. It returns the first error after trying every
// session.
func (s *Service) CloseDue(ctx context.Context) error {
	now := s.now()
	type item struct {
		id, org uuid.UUID
		dueOnly bool
	}
	var batch []item
	if err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		due, err := q.DueAttendanceSessions(ctx, dbq.DueAttendanceSessionsParams{Now: now, Lim: dueBatch})
		if err != nil {
			return err
		}
		for _, d := range due {
			batch = append(batch, item{d.ID, d.OrgID, true})
		}
		ro, err := q.ReadOnlyOpenSessions(ctx, dueBatch)
		if err != nil {
			return err
		}
		for _, d := range ro {
			batch = append(batch, item{d.ID, d.OrgID, false})
		}
		return nil
	}); err != nil {
		return err
	}
	var first error
	closed := 0
	for _, d := range batch {
		err := db.InTx(ctx, s.pool, db.Scope{OrgID: d.org}, func(tx pgx.Tx) error {
			if !d.dueOnly {
				ro, err := dbq.New(tx).SessionClassReadOnly(ctx, dbq.SessionClassReadOnlyParams{ID: d.id, OrgID: d.org})
				if errors.Is(err, pgx.ErrNoRows) || (err == nil && !ro) {
					return nil // gone, or writable again since the batch was read
				} else if err != nil {
					return err
				}
			}
			_, ok, err := closeSession(ctx, tx, d.id, d.org, nil, now, d.dueOnly, nil)
			if ok {
				closed++
			}
			return err
		})
		if err != nil {
			slog.ErrorContext(ctx, "attendance: auto-close failed", "session", d.id, "err", err)
			if first == nil {
				first = err
			}
		}
	}
	if closed > 0 {
		slog.InfoContext(ctx, "attendance: auto-closed sessions", "count", closed)
	}
	return first
}
