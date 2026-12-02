package attendance

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// The projector (M1-T12) is a professor's socket asking for its session
// every step: the answer (an ack, to that connection only) carries the
// token, code and counts, and the request attaches the connection to the
// session's projector channel, where each new check-in is pushed (count and,
// unless the class hides them, the name). The token is never published, so
// it reaches no other connection and is never stored.
const (
	// ProjectorMessage is the client message and ProjectorCheckedIn the
	// channel's push.
	ProjectorMessage   = "attendance.projector"
	ProjectorLeave     = "attendance.projector_leave"
	ProjectorCheckedIn = "attendance.checked_in"
	tickerLen          = 30
)

// Publisher sends ephemeral messages (the realtime hub).
type Publisher interface {
	Publish(topic, typ string, data any) int
}

// ProjectorTopic is a session's projector channel.
func ProjectorTopic(session uuid.UUID) string { return "session:" + session.String() + ":projector" }

// Socket registers the projector message on the hub and publishes check-ins
// there.
func (s *Service) Socket(h *realtime.Hub) {
	s.pub = h
	h.Register(ProjectorMessage, realtime.Handler{Access: authz.Professor, Run: s.projector})
	// The student's check-in (M1-T13): idempotent on the record's key, so no
	// dedupe is needed for a resend.
	h.Register(CheckInMessage, realtime.Handler{Access: authz.Student, Write: true, Run: s.socketCheckIn})
	// Leaving the projector page detaches its channel.
	s.rosterSocket(h)
	h.Register(ProjectorLeave, realtime.Handler{Access: authz.Professor, Run: func(ctx context.Context, _ auth.Actor, _ json.RawMessage) (any, error) {
		return nil, realtime.Detach(ctx, "projector")
	}})
}

// TickerName is how the projector shows a student: the first name and the
// last name's initial ("Amina B."), so the room never reads a full name. The
// initial skips an article ("El Idrissi" → "I.", "العلوي" → "ع."), or every
// such name would look the same.
func TickerName(display string) string {
	f := strings.Fields(display)
	switch len(f) {
	case 0:
		return ""
	case 1:
		return f[0]
	}
	last := f[len(f)-1]
	if rest, ok := strings.CutPrefix(last, "ال"); ok && rest != "" {
		last = rest
	}
	for _, art := range []string{"El-", "Al-", "el-", "al-"} {
		if rest, ok := strings.CutPrefix(last, art); ok && rest != "" {
			last = rest
		}
	}
	r, _ := utf8.DecodeRuneInString(last)
	return f[0] + " " + string(r) + "."
}

// tickerNames is TickerName of each version of a name: the Latin one, and
// the Arabic one or nil.
func tickerNames(latin string, arabic *string) (string, *string) {
	if arabic == nil || *arabic == "" {
		return TickerName(latin), nil
	}
	ar := TickerName(*arabic)
	return TickerName(latin), &ar
}

// Tick is one check-in on the projector.
type Tick struct {
	Status string    `json:"status"`
	At     time.Time `json:"at"`
	Name   string    `json:"name,omitempty"`
	// NameAr is TickerName of the Arabic name, null without one or when
	// names are hidden: the room's screen picks (docs/plans/NAMES.md
	// decision 7).
	NameAr *string `json:"name_ar"`
	// For the staff channel (M1-T14), not in the projector's push.
	member uuid.UUID
	source string
}

// Projector is the projector's state; Code and URL only while it is open.
type Projector struct {
	SessionID        uuid.UUID  `json:"session_id"`
	ClassID          uuid.UUID  `json:"class_id"`
	ClassTitle       string     `json:"class_title"`
	GroupName        string     `json:"group_name"`
	Status           string     `json:"status"`
	OpenedAt         *time.Time `json:"opened_at"`
	EndsAt           time.Time  `json:"ends_at"`
	LateAfterMinutes int32      `json:"late_after_minutes"`
	ShowNames        bool       `json:"show_names"`
	// ReadOnly is why the class refuses check-ins (archived, owner
	// inactive), or empty; no code is shown then.
	ReadOnly string `json:"read_only,omitempty"`
	Present  int64  `json:"present"`
	Late     int64  `json:"late"`
	// Ticker is the latest check-ins, newest first (names only when shown).
	Ticker []Tick `json:"ticker"`
	Code   *Code  `json:"code,omitempty"`
	URL    string `json:"url,omitempty"`
	// Now is the server's clock, for the late countdown.
	Now time.Time `json:"now"`
}

func (s *Service) projector(ctx context.Context, a auth.Actor, data json.RawMessage) (any, error) {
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
	var out Projector
	err := db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		x, err := q.GetProjectorSession(ctx, dbq.GetProjectorSessionParams{ID: in.SessionID, OrgID: a.ActiveOrgID, OwnerID: a.AccountID})
		if err != nil {
			return notFound(err)
		}
		now := s.now()
		out = Projector{SessionID: x.ID, ClassID: x.ClassID, ClassTitle: x.ClassTitle, GroupName: x.GroupName, Status: x.Status,
			OpenedAt: x.OpenedAt, EndsAt: x.EndsAt, LateAfterMinutes: x.LateAfterMinutes, ShowNames: x.ProjectorShowNames,
			Ticker: []Tick{}, Now: now}
		if x.Status == "open" && !x.EndsAt.After(now) {
			out.Status = "closed" // due; the sweeper closes it within seconds
		}
		counts, err := q.CountAttendanceRecords(ctx, dbq.CountAttendanceRecordsParams{OrgID: a.ActiveOrgID, SessionID: x.ID})
		if err != nil {
			return err
		}
		for _, c := range counts {
			switch c.Status {
			case "present":
				out.Present = c.Count
			case "late":
				out.Late = c.Count
			}
		}
		rows, err := q.ProjectorCheckIns(ctx, dbq.ProjectorCheckInsParams{OrgID: a.ActiveOrgID, SessionID: x.ID})
		if err != nil {
			return err
		}
		for _, r := range rows {
			t := Tick{Status: r.Status, At: *r.CheckedInAt}
			if x.ProjectorShowNames {
				t.Name, t.NameAr = tickerNames(r.DisplayName, r.DisplayNameAr)
			}
			out.Ticker = append(out.Ticker, t)
		}
		org, err := q.GetOrg(ctx, a.ActiveOrgID)
		if err != nil {
			return err
		}
		// The owner is the actor, active by construction of the session.
		out.ReadOnly = classes.ReadOnlyReason(dbq.Class{ArchivedAt: x.ClassArchivedAt}, org, "active")
		if out.Status == "open" && out.ReadOnly == "" {
			c := CurrentCode(x.Secret, x.ID, x.QrStepSeconds, now)
			out.Code, out.URL = &c, s.deepLink(x.ID, c.Token)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Attached after the read: a check-in committed between the two can be
	// counted twice, or missed, on the projector until its next request (one
	// step).
	if err := realtime.Attach(ctx, "projector", ProjectorTopic(out.SessionID)); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) deepLink(session uuid.UUID, token string) string {
	return s.cfg.BaseURL + "/c/" + session.String() + "#t=" + token
}

// publishCheckIn pushes a new record to the session's projectors (the count
// and ticker) and to its staff screens (the roster row).
func (s *Service) publishCheckIn(session uuid.UUID, t Tick) {
	if s.pub == nil {
		return
	}
	at := t.At
	s.pub.Publish(ProjectorTopic(session), ProjectorCheckedIn, map[string]any{"session_id": session, "tick": Tick{Status: t.Status, At: t.At, Name: t.Name, NameAr: t.NameAr}})
	s.pub.Publish(StaffTopic(session), RosterUpdate, RosterRow{MemberID: t.member, Status: &t.Status, CheckedInAt: &at, Source: &t.source, SessionID: session})
}
