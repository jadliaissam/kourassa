// Package calendar serves a person's dates over a bounded window (M7-T05a)
// and the per-account iCal feed (M7-T05b, feed.go and ics.go):
// quiz windows, assignment due dates, lab windows and the attendance
// sessions planned or open, over their active classes, and the office hours
// (UX12-T02s, office_hours.go). A student reads
// theirs (their own extensions applied, their own groups' sessions); a
// professor reads those of the classes they own in the active org (the
// plain windows). Student and Professor build the items for one account
// and window, so the iCal feed (M7-T05b) reuses them. Spec:
// docs/specs/calendar.md.
package calendar

import (
	"context"
	"net/http"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// MaxWindow bounds a read's window.
const MaxWindow = 62 * 24 * time.Hour

// Item kinds.
const (
	Quiz       = "quiz"
	Assignment = "assignment"
	Lab        = "lab"
	Session    = "session"
	// OfficeHourKind is a professor's office hour (UX12-T02s): one item
	// per occurrence, with no class of its own.
	OfficeHourKind = "office_hour"
)

// Group is a session's group (null: the whole class).
type Group struct {
	ID   uuid.UUID `json:"id"`
	Kind string    `json:"kind"`
	Name string    `json:"name"`
}

// Item is one date of the calendar. Start and End are instants (UTC); End is
// null for a point (an assignment's due date, a lab with only one date).
type Item struct {
	Kind string    `json:"kind"`
	ID   uuid.UUID `json:"id"`
	// ClassID is null and ClassTitle "" for an office hour (its classes are
	// in OfficeHour).
	ClassID    *uuid.UUID `json:"class_id"`
	ClassTitle string     `json:"class_title"`
	// Title is the quiz's, assignment's or lab's; "" for a session and an
	// office hour.
	Title string     `json:"title"`
	Start time.Time  `json:"start"`
	End   *time.Time `json:"end"`
	// Group is a session's group; null for the whole class and other kinds.
	Group *Group `json:"group"`
	// Status is a session's (planned or open); "" for other kinds.
	Status string `json:"status"`
	// Extended: the student's own extension moved the end (or the due date).
	// Always false for a professor.
	Extended bool `json:"extended"`
	// TimeZone is the class's org's zone (ROADMAP 2.9 rule 13).
	TimeZone string `json:"timezone"`
	// OfficeHour is an office hour's room, repetition and classes; absent
	// for the other kinds.
	OfficeHour *OfficeHourInfo `json:"office_hour,omitempty"`
	// Presentation is a student presentation's room (PR-T01s); absent for
	// the other kinds. Its Status is the presentation's.
	Presentation *PresentationInfo `json:"presentation,omitempty"`
}

// Window is a read's [From, To).
type Window struct {
	From, To time.Time
}

// ParseWindow reads ?from=&to= (RFC 3339 instants): 400 invalid_window when
// missing, malformed or To is not after From; 400 window_too_long beyond
// MaxWindow.
func ParseWindow(r *http.Request) (Window, error) {
	bad := httpx.BadRequest("invalid_window", "from and to are RFC 3339 instants, to after from")
	from, err := time.Parse(time.RFC3339Nano, r.URL.Query().Get("from"))
	if err != nil {
		return Window{}, bad
	}
	to, err := time.Parse(time.RFC3339Nano, r.URL.Query().Get("to"))
	if err != nil || !to.After(from) {
		return Window{}, bad
	}
	if to.Sub(from) > MaxWindow {
		return Window{}, httpx.BadRequest("window_too_long", "the window is at most 62 days")
	}
	return Window{From: from.UTC(), To: to.UTC()}, nil
}

// Service serves the calendar reads on the request pool.
type Service struct {
	pool *pgxpool.Pool
	now  func() time.Time
	// The iCal feed (M7-T05b, feed.go).
	baseURL       string
	feedLimiter   *auth.Limiter // per token
	feedIPLimiter *auth.Limiter // per client IP, before the lookup
	trustProxy    bool
}

// New returns a Service (the feed with no base URL and the default limit
// until WithFeed).
func New(pool *pgxpool.Pool) *Service {
	return (&Service{pool: pool, now: time.Now}).WithFeed(FeedConfig{})
}

// WithClock sets the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

// Routes registers the student's and the professor's read, and the iCal
// feed's routes (M7-T05b).
func (s *Service) Routes(reg *authz.Registry) {
	s.feedRoutes(reg)
	s.officeHourRoutes(reg)
	reg.Handle("GET /app/me/calendar", authz.Student, s.run(func(ctx context.Context, q *dbq.Queries, a auth.Actor, w Window) ([]Item, error) {
		return Student(ctx, q, a.ActiveOrgID, a.AccountID, w, s.now())
	}))
	reg.Handle("GET /app/calendar", authz.Professor, s.run(func(ctx context.Context, q *dbq.Queries, a auth.Actor, w Window) ([]Item, error) {
		return Professor(ctx, q, a.ActiveOrgID, a.AccountID, w)
	}))
}

type build func(ctx context.Context, q *dbq.Queries, a auth.Actor, w Window) ([]Item, error)

// run answers {from, to, items}: a read in the active org's scope.
func (s *Service) run(b build) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Read); err != nil {
			return err
		}
		win, err := ParseWindow(r)
		if err != nil {
			return err
		}
		scope := a.Scope()
		scope.ReadOnly = true
		var items []Item
		if err := db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error {
			items, err = b(r.Context(), dbq.New(tx), a, win)
			return err
		}); err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "no-store")
		return httpx.JSON(w, http.StatusOK, map[string]any{"from": win.From, "to": win.To, "items": items})
	}
}

func group(id *uuid.UUID, kind, name *string) *Group {
	if id == nil || kind == nil || name == nil {
		return nil
	}
	return &Group{ID: *id, Kind: *kind, Name: *name}
}

func ptr(t time.Time) *time.Time { return &t }

func idPtr(id uuid.UUID) *uuid.UUID { return &id }

// labDates is a lab's item dates: from its opening, else a point at its
// close; close is null when it has none. ok is false when it has neither
// (the queries leave such a lab out; a guard for other callers).
func labDates(opens, close *time.Time) (start time.Time, end *time.Time, ok bool) {
	if opens != nil {
		return *opens, close, true
	}
	if close != nil {
		return *close, nil, true
	}
	return time.Time{}, nil, false
}

// labBase is a lab's close: its due date while open; once closed, its close
// or its due date if earlier (the gradebook's labDue: a lab closed early by
// hand keeps closes_at).
func labBase(state string, closes, closed *time.Time) *time.Time {
	if state != "closed" || closed == nil {
		return closes
	}
	if closes != nil && closes.Before(*closed) {
		return closes
	}
	return closed
}

// labClose is a student's close of a lab: their own reopen's end when it is
// later than the lab's close (M4-T06), else that close.
func labClose(base, until *time.Time) *time.Time {
	if until != nil && base != nil && until.After(*base) {
		return until
	}
	return base
}

// sorted orders items by start, then kind and id (a stable answer).
func sorted(items []Item) []Item {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if !a.Start.Equal(b.Start) {
			return a.Start.Before(b.Start)
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.ID.String() < b.ID.String()
	})
	return items
}

// Student builds the items of a student account in org over w: the classes
// they are an active member of (not archived, the org not archived), each
// item with the student's own extension only; assignments and labs once
// their opening has passed at now (as the class page shows them); the office
// hours shown to those classes. One query per kind.
func Student(ctx context.Context, q *dbq.Queries, org, account uuid.UUID, w Window, now time.Time) ([]Item, error) {
	items := []Item{}
	quizzes, err := q.StudentCalendarQuizzes(ctx, dbq.StudentCalendarQuizzesParams{OrgID: org, AccountID: account, FromAt: w.From, ToAt: w.To})
	if err != nil {
		return nil, err
	}
	for _, x := range quizzes {
		items = append(items, Item{Kind: Quiz, ID: x.ID, ClassID: idPtr(x.ClassID), ClassTitle: x.ClassTitle, Title: x.Title,
			Start: x.StartsAt, End: ptr(x.EndsAt), Extended: x.Extended, TimeZone: x.Timezone})
	}
	assignments, err := q.StudentCalendarAssignments(ctx, dbq.StudentCalendarAssignmentsParams{OrgID: org, AccountID: account, FromAt: w.From, ToAt: w.To, Now: now})
	if err != nil {
		return nil, err
	}
	for _, x := range assignments {
		items = append(items, Item{Kind: Assignment, ID: x.ID, ClassID: idPtr(x.ClassID), ClassTitle: x.ClassTitle, Title: x.Title,
			Start: x.DueAt, Extended: x.Extended, TimeZone: x.Timezone})
	}
	labs, err := q.StudentCalendarLabs(ctx, dbq.StudentCalendarLabsParams{OrgID: org, AccountID: account, FromAt: w.From, ToAt: w.To, Now: now})
	if err != nil {
		return nil, err
	}
	for _, x := range labs {
		base := labBase(x.State, x.ClosesAt, x.ClosedAt)
		closes := labClose(base, x.ExtensionUntil)
		start, end, ok := labDates(x.OpensAt, closes)
		if !ok {
			continue
		}
		items = append(items, Item{Kind: Lab, ID: x.ID, ClassID: idPtr(x.ClassID), ClassTitle: x.ClassTitle, Title: x.Title,
			Start: start, End: end, Extended: closes != base, TimeZone: x.Timezone})
	}
	sessions, err := q.StudentCalendarSessions(ctx, dbq.StudentCalendarSessionsParams{OrgID: org, AccountID: account, FromAt: w.From, ToAt: w.To})
	if err != nil {
		return nil, err
	}
	for _, x := range sessions {
		items = append(items, Item{Kind: Session, ID: x.ID, ClassID: idPtr(x.ClassID), ClassTitle: x.ClassTitle, Start: x.StartsAt, End: ptr(x.EndsAt),
			Group: group(x.GroupID, x.GroupKind, x.GroupName), Status: x.Status, TimeZone: x.Timezone})
	}
	hours, err := studentOfficeHours(ctx, q, org, account, w)
	if err != nil {
		return nil, err
	}
	shows, err := studentPresentations(ctx, q, org, account, w)
	if err != nil {
		return nil, err
	}
	return sorted(append(append(items, hours...), shows...)), nil
}

// Professor builds the items of the classes a professor owns in org over w
// (not archived, the org not archived): the plain windows, no student's
// extension; their own office hours in org. One query per kind.
func Professor(ctx context.Context, q *dbq.Queries, org, account uuid.UUID, w Window) ([]Item, error) {
	items := []Item{}
	quizzes, err := q.ProfessorCalendarQuizzes(ctx, dbq.ProfessorCalendarQuizzesParams{OrgID: org, AccountID: account, FromAt: w.From, ToAt: w.To})
	if err != nil {
		return nil, err
	}
	for _, x := range quizzes {
		items = append(items, Item{Kind: Quiz, ID: x.ID, ClassID: idPtr(x.ClassID), ClassTitle: x.ClassTitle, Title: x.Title,
			Start: x.StartsAt, End: ptr(x.EndsAt), TimeZone: x.Timezone})
	}
	assignments, err := q.ProfessorCalendarAssignments(ctx, dbq.ProfessorCalendarAssignmentsParams{OrgID: org, AccountID: account, FromAt: w.From, ToAt: w.To})
	if err != nil {
		return nil, err
	}
	for _, x := range assignments {
		items = append(items, Item{Kind: Assignment, ID: x.ID, ClassID: idPtr(x.ClassID), ClassTitle: x.ClassTitle, Title: x.Title,
			Start: x.DueAt, TimeZone: x.Timezone})
	}
	labs, err := q.ProfessorCalendarLabs(ctx, dbq.ProfessorCalendarLabsParams{OrgID: org, AccountID: account, FromAt: w.From, ToAt: w.To})
	if err != nil {
		return nil, err
	}
	for _, x := range labs {
		start, end, ok := labDates(x.OpensAt, labBase(x.State, x.ClosesAt, x.ClosedAt))
		if !ok {
			continue
		}
		items = append(items, Item{Kind: Lab, ID: x.ID, ClassID: idPtr(x.ClassID), ClassTitle: x.ClassTitle, Title: x.Title,
			Start: start, End: end, TimeZone: x.Timezone})
	}
	sessions, err := q.ProfessorCalendarSessions(ctx, dbq.ProfessorCalendarSessionsParams{OrgID: org, AccountID: account, FromAt: w.From, ToAt: w.To})
	if err != nil {
		return nil, err
	}
	for _, x := range sessions {
		items = append(items, Item{Kind: Session, ID: x.ID, ClassID: idPtr(x.ClassID), ClassTitle: x.ClassTitle, Start: x.StartsAt, End: ptr(x.EndsAt),
			Group: group(x.GroupID, x.GroupKind, x.GroupName), Status: x.Status, TimeZone: x.Timezone})
	}
	hours, err := professorOfficeHours(ctx, q, org, account, w)
	if err != nil {
		return nil, err
	}
	shows, err := professorPresentations(ctx, q, org, account, w)
	if err != nil {
		return nil, err
	}
	return sorted(append(append(items, hours...), shows...)), nil
}
