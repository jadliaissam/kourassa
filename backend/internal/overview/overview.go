// Package overview is the professor's class overview (UX2-T01s, spec
// docs/specs/class-overview.md): one read that gathers what the class home
// shows beside the settings: tab counts, the next session, four figures,
// the attendance of the last sessions, the things to deal with and the join
// code's age and use. Every figure follows the definition of the screen it
// summarises (the gradebook's cells, the attendance rate, the at-risk
// rule's rate, the chat's unread), so the numbers agree across screens.
package overview

import (
	"context"
	"math"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/risk"
)

// The figures' limits.
const (
	// Sessions is how many closed sessions the attendance part holds.
	Sessions = 8
	// UnderRate is the present rate, in %, under which a student counts as
	// low (the "sous 70 %" line).
	UnderRate = 70
	// MaxUnread caps the unread count (the chat's cap; the web shows 99+).
	MaxUnread = 100
	// ClosingWithin is how far ahead an assignment's close is an item to
	// deal with.
	ClosingWithin = 7 * 24 * time.Hour
	// MaxRequesters is how many pending students the join item names.
	MaxRequesters = 3
)

// Service serves the overview to the class's owner.
type Service struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

// New returns the service.
func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool, now: time.Now} }

// WithClock sets the service's clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

// Routes registers the professor's route (the class's owner, active org).
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("GET /app/classes/{id}/overview", authz.Professor, s.get)
	// The Classes list's KPIs and card figures (UX12-T03s, summary.go).
	reg.Handle("GET /app/classes/summary", authz.Professor, s.summary)
}

// Counts are the class tabs' figures.
type Counts struct {
	// Unread: the owner's unread chat messages in the class, up to 100.
	Unread int `json:"unread"`
	// Students: active members.
	Students int `json:"students"`
	// PendingRequests: members waiting for a decision.
	PendingRequests int `json:"pending_requests"`
	// ToGrade: copies waiting for a grade (the gradebook's cells).
	ToGrade     int `json:"to_grade"`
	Materials   int `json:"materials"`
	Quizzes     int `json:"quizzes"`
	Assignments int `json:"assignments"`
	Labs        int `json:"labs"`
	// Drafts: quizzes, assignments and labs not published yet.
	Drafts int `json:"drafts"`
}

// Group is the group a session is for.
type Group struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Kind string    `json:"kind"`
}

// NextSession is the session the class holds next (or holds now).
type NextSession struct {
	ID uuid.UUID `json:"id"`
	// Status: open (running now) or planned.
	Status string `json:"status"`
	// Number is its place among the class's held sessions (S1, S2, …).
	Number   int       `json:"number"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
	Minutes  int       `json:"minutes"`
	// Room: the timetable slot's, null without one.
	Room  *string `json:"room"`
	Group *Group  `json:"group"`
	// QRStepSeconds: how often the check-in code rotates.
	QRStepSeconds int `json:"qr_step_seconds"`
	// Materials: the materials linked to the session. No session-to-material
	// link exists yet (UX6): always 0.
	Materials int `json:"materials"`
}

// ToGradeKPI is the copies waiting for a grade, with where most of them are.
type ToGradeKPI struct {
	Count int `json:"count"`
	// Assessment: the assignment or quiz with the most copies to grade.
	Assessment *ToGradeAssessment `json:"assessment"`
}

// ToGradeAssessment is one column with copies to grade.
type ToGradeAssessment struct {
	ID    uuid.UUID `json:"id"`
	Title string    `json:"title"`
	// Kind: assignment or quiz.
	Kind  string `json:"kind"`
	Count int    `json:"count"`
}

// LastQuiz is the latest closed quiz.
type LastQuiz struct {
	ID    uuid.UUID `json:"id"`
	Title string    `json:"title"`
	// Mean on 20 over the graded students (the gradebook column's); null
	// without a graded student.
	Mean *float64 `json:"mean"`
	// Submitted: students who handed in; Enrolled: active members.
	Submitted int       `json:"submitted"`
	Enrolled  int       `json:"enrolled"`
	ClosesAt  time.Time `json:"closes_at"`
}

// AttendanceKPI is the mean present rate of the attendance part's sessions.
type AttendanceKPI struct {
	// Rate in %, one decimal; null without a counted record.
	Rate *float64 `json:"rate"`
	// Sessions: how many sessions it covers (at most 8).
	Sessions int `json:"sessions"`
}

// KPIs are the three figures besides the enrolled card (which reads
// Counts.Students and Counts.PendingRequests).
type KPIs struct {
	Attendance AttendanceKPI `json:"attendance"`
	ToGrade    ToGradeKPI    `json:"to_grade"`
	LastQuiz   *LastQuiz     `json:"last_quiz"`
}

// Session is one closed session of the attendance chart.
type Session struct {
	ID     uuid.UUID `json:"id"`
	Number int       `json:"number"`
	At     time.Time `json:"at"`
	// Rate in %, one decimal; null when no record counts.
	Rate    *float64 `json:"rate"`
	Present int      `json:"present"`
	Late    int      `json:"late"`
	Absent  int      `json:"absent"`
	Excused int      `json:"excused"`
}

// Attendance is the attendance per session.
type Attendance struct {
	// Sessions: the last closed sessions, oldest first.
	Sessions []Session `json:"sessions"`
	// LateLast: late records of the latest of them.
	LateLast int `json:"late_last"`
	// UnderRate: students under Threshold % over all the closed sessions.
	UnderRate int `json:"under_rate"`
	Threshold int `json:"threshold"`
}

// Requester is a student who asks to join.
type Requester struct {
	MemberID uuid.UUID `json:"member_id"`
	Name     string    `json:"name"`
}

// Item types of the to-do list.
const (
	ItemJoinRequests    = "join_requests"
	ItemAssignmentClose = "assignment_closing"
	ItemDiscussion      = "discussion"
	ItemDraftLab        = "draft_lab"
)

// Item is one thing to deal with. Its fields depend on Type; the others are
// absent.
type Item struct {
	Type string `json:"type"`
	// ID: the assignment or the lab (absent for the others).
	ID    *uuid.UUID `json:"id,omitempty"`
	Title *string    `json:"title,omitempty"`
	// Count: pending requests (join_requests) or unread messages (discussion).
	Count *int `json:"count,omitempty"`
	// Requesters and Code: join_requests only.
	Requesters []Requester `json:"requesters,omitempty"`
	Code       *string     `json:"code,omitempty"`
	// ClosesAt, Submitted and Enrolled: assignment_closing only.
	ClosesAt  *time.Time `json:"closes_at,omitempty"`
	Submitted *int       `json:"submitted,omitempty"`
	Enrolled  *int       `json:"enrolled,omitempty"`
	// UpdatedAt: draft_lab only.
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

// Join is the join card's state.
type Join struct {
	Code        string    `json:"code"`
	Enabled     bool      `json:"enabled"`
	AutoApprove bool      `json:"auto_approve"`
	CreatedAt   time.Time `json:"created_at"`
	Uses        int       `json:"uses"`
}

// Overview is the body of the read.
type Overview struct {
	ServerTime time.Time `json:"server_time"`
	// ReadOnly: "" or what makes the class read-only (class_archived or
	// org_archived; the caller is the owner, so never owner_inactive).
	ReadOnly string `json:"read_only"`
	// Room: the class's usual room (its timetable's), null without one.
	Room        *string      `json:"room"`
	Counts      Counts       `json:"counts"`
	NextSession *NextSession `json:"next_session"`
	KPIs        KPIs         `json:"kpis"`
	Attendance  Attendance   `json:"attendance"`
	Todo        []Item       `json:"todo"`
	Join        Join         `json:"join"`
	// Hours: the teaching time per activity type against the allocation
	// (H-T02s), cours then td then tp; a td or tp line only when it has an
	// allocation, a group or a session.
	Hours []Hours `json:"hours"`
}

// Hours is one activity type's teaching time (class-overview.md "hours").
type Hours struct {
	// Type: cours, td or tp (a session's group's kind; whole-class is cours).
	Type string `json:"type"`
	// AllocatedMinutes: the class's allocation, null without one; then
	// RemainingMinutes and OverMinutes are null too.
	AllocatedMinutes *int `json:"allocated_minutes"`
	// DoneMinutes: the counted sessions' time, each capped at its planned
	// length, summed in seconds and rounded to the minute.
	DoneMinutes      int  `json:"done_minutes"`
	RemainingMinutes *int `json:"remaining_minutes"`
	OverMinutes      *int `json:"over_minutes"`
	// Sessions: the closed sessions counted.
	Sessions int `json:"sessions"`
	// ToVerify: closed sessions to verify and not confirmed, and their
	// minutes; not counted until confirmed.
	ToVerify        int `json:"to_verify"`
	ToVerifyMinutes int `json:"to_verify_minutes"`
	// Cancelled: the cancelled sessions; they count nowhere.
	Cancelled int `json:"cancelled"`
}

// get answers GET /app/classes/{id}/overview: an Overview. The class's owner
// only (another professor's, another org's or an unknown class: 404; the
// admin and students: 403; read under impersonation). Archived classes are
// read (ReadOnly says so). Nothing is written or audited.
func (s *Service) get(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Read); err != nil {
		return err
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	scope := a.Scope()
	scope.ReadOnly = true
	var out Overview
	err = db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error {
		out, err = s.load(r.Context(), dbq.New(tx), a, id)
		return err
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

// load builds the overview: the class, its org, then one query per part (the
// gradebook's fixed set for the grading figures), whatever the data's size.
func (s *Service) load(ctx context.Context, q *dbq.Queries, a auth.Actor, id uuid.UUID) (Overview, error) {
	c, err := classes.Owned(ctx, q, a, id)
	if err != nil {
		return Overview{}, err
	}
	org, err := q.GetOrg(ctx, c.OrgID)
	if err != nil {
		return Overview{}, err
	}
	now := s.now().UTC()
	loc, err := time.LoadLocation(org.Timezone)
	if err != nil {
		loc = time.UTC
	}
	cid, oid := c.ID, c.OrgID

	ov := Overview{
		ServerTime: now,
		ReadOnly:   classes.ReadOnlyReason(c, org, "active"),
		Todo:       []Item{},
		Hours:      []Hours{},
		Join:       Join{Code: c.JoinCode, Enabled: c.JoinEnabled, AutoApprove: c.JoinAutoApprove, CreatedAt: c.JoinCodeCreatedAt, Uses: int(c.JoinCodeUses)},
	}

	n, err := q.OverviewCounts(ctx, dbq.OverviewCountsParams{ClassID: cid, OrgID: oid, CourseID: c.CourseID, OwnerID: c.OwnerID})
	if err != nil {
		return ov, err
	}
	unread, err := q.OverviewUnread(ctx, dbq.OverviewUnreadParams{ClassID: &cid, OrgID: oid, AccountID: a.AccountID})
	if err != nil {
		return ov, err
	}
	ov.Counts = Counts{Unread: min(int(unread), MaxUnread), Students: int(n.Students), PendingRequests: int(n.PendingRequests),
		Materials: int(n.Materials), Quizzes: int(n.Quizzes), Assignments: int(n.Assignments), Labs: int(n.Labs), Drafts: int(n.Drafts)}

	// The next session and the room.
	next, err := q.OverviewNextSession(ctx, dbq.OverviewNextSessionParams{ClassID: cid, OrgID: oid, Now: now})
	switch {
	case err == nil:
		ns := &NextSession{ID: next.ID, Status: next.Status, Number: int(next.Number), StartsAt: next.StartsAt.UTC(), EndsAt: next.EndsAt.UTC(),
			Minutes: int(math.Round(next.EndsAt.Sub(next.StartsAt).Minutes())), QRStepSeconds: int(c.QrStepSeconds)}
		if next.Room != "" {
			ns.Room = &next.Room
		}
		if next.GroupID != nil {
			ns.Group = &Group{ID: *next.GroupID, Name: next.GroupName, Kind: next.GroupKind}
		}
		ov.NextSession = ns
	case err != pgx.ErrNoRows:
		return ov, err
	}
	room, err := q.OverviewRoom(ctx, dbq.OverviewRoomParams{ClassID: cid, OrgID: oid, Today: time.Date(now.In(loc).Year(), now.In(loc).Month(), now.In(loc).Day(), 0, 0, 0, 0, time.UTC)})
	if err != nil {
		return ov, err
	}
	if room != "" {
		ov.Room = &room
	}

	// Attendance: the last closed sessions, and who is under the rate.
	rows, err := q.OverviewAttendance(ctx, dbq.OverviewAttendanceParams{ClassID: cid, OrgID: oid})
	if err != nil {
		return ov, err
	}
	under, err := q.OverviewUnderRate(ctx, dbq.OverviewUnderRateParams{ClassID: cid, OrgID: oid, MinSessions: risk.MinRateSessions, Threshold: UnderRate})
	if err != nil {
		return ov, err
	}
	ov.Attendance = attendanceOf(rows, int(under))
	ov.KPIs.Attendance = meanOf(rows)

	// The grading figures, from the gradebook itself.
	book, err := grading.LoadBook(ctx, q, c, now)
	if err != nil {
		return ov, err
	}
	toGrade, top, quiz := gradingOf(book)
	ov.Counts.ToGrade = toGrade
	ov.KPIs.ToGrade = ToGradeKPI{Count: toGrade, Assessment: top}
	var quizID *uuid.UUID
	if quiz != nil {
		quizID = &quiz.ID
	}
	handed, err := q.OverviewQuizSubmitted(ctx, dbq.OverviewQuizSubmittedParams{AssessmentID: quizID, ClassID: cid, OrgID: oid})
	if err != nil {
		return ov, err
	}
	if quiz != nil {
		quiz.Submitted, quiz.Enrolled = int(handed), ov.Counts.Students
		ov.KPIs.LastQuiz = quiz
	}

	// The to-do list.
	requesters, err := q.OverviewRequesters(ctx, dbq.OverviewRequestersParams{ClassID: cid, OrgID: oid})
	if err != nil {
		return ov, err
	}
	closing, err := q.OverviewClosing(ctx, dbq.OverviewClosingParams{ClassID: cid, OrgID: oid, Now: now, Until: now.Add(ClosingWithin)})
	if err != nil {
		return ov, err
	}
	drafts, err := q.OverviewDraftLabs(ctx, dbq.OverviewDraftLabsParams{ClassID: cid, OrgID: oid})
	if err != nil {
		return ov, err
	}
	ov.Todo = todoOf(ov.Counts, c.JoinCode, requesters, closing, drafts)

	// The teaching hours per type.
	hours, err := q.OverviewHours(ctx, dbq.OverviewHoursParams{ClassID: cid, OrgID: oid})
	if err != nil {
		return ov, err
	}
	ov.Hours = hoursOf(c, hours)
	return ov, nil
}

// hoursOf lists the types to show, cours always, td and tp when they have an
// allocation, a group or a closed or cancelled session, with the remaining or
// over time against the allocation.
func hoursOf(c dbq.Class, rows []dbq.OverviewHoursRow) []Hours {
	allocated := map[string]*int32{"cours": c.AllocatedCoursMinutes, "td": c.AllocatedTdMinutes, "tp": c.AllocatedTpMinutes}
	out := []Hours{}
	for _, x := range rows {
		a := allocated[x.Kind]
		if x.Kind != "cours" && a == nil && !x.HasGroup && x.Sessions+x.ToVerify+x.Cancelled == 0 {
			continue
		}
		h := Hours{Type: x.Kind, DoneMinutes: int(x.DoneMinutes), Sessions: int(x.Sessions), ToVerify: int(x.ToVerify),
			ToVerifyMinutes: int(x.ToVerifyMinutes), Cancelled: int(x.Cancelled)}
		if a != nil {
			alloc, left, over := int(*a), max(0, int(*a)-h.DoneMinutes), max(0, h.DoneMinutes-int(*a))
			h.AllocatedMinutes, h.RemainingMinutes, h.OverMinutes = &alloc, &left, &over
		}
		out = append(out, h)
	}
	return out
}

// round1 rounds to one decimal.
func round1(v float64) float64 { return math.Round(v*10) / 10 }

// rate is present and late over present, late and absent, in % to one
// decimal (the attendance rate; excused out); nil when nothing counts.
func rate(present, late, absent int) *float64 {
	counted := present + late + absent
	if counted == 0 {
		return nil
	}
	v := round1(float64(present+late) * 100 / float64(counted))
	return &v
}

func attendanceOf(rows []dbq.OverviewAttendanceRow, under int) Attendance {
	out := Attendance{Sessions: make([]Session, 0, len(rows)), UnderRate: under, Threshold: UnderRate}
	for _, x := range rows {
		out.Sessions = append(out.Sessions, Session{ID: x.ID, Number: int(x.Number), At: x.At.UTC(), Rate: rate(int(x.Present), int(x.Late), int(x.Absent)),
			Present: int(x.Present), Late: int(x.Late), Absent: int(x.Absent), Excused: int(x.Excused)})
	}
	if n := len(out.Sessions); n > 0 {
		out.LateLast = out.Sessions[n-1].Late
	}
	return out
}

// meanOf pools the sessions' records (not the mean of their rates), as the
// attendance statistics' class rate does.
func meanOf(rows []dbq.OverviewAttendanceRow) AttendanceKPI {
	var present, late, absent int
	for _, x := range rows {
		present, late, absent = present+int(x.Present), late+int(x.Late), absent+int(x.Absent)
	}
	return AttendanceKPI{Rate: rate(present, late, absent), Sessions: len(rows)}
}

// gradingOf reads the gradebook's columns: the copies to grade in all, the
// column with the most of them, and the latest closed quiz with its mean.
// Ties go to the earlier column in the book.
func gradingOf(book grading.Book) (total int, top *ToGradeAssessment, quiz *LastQuiz) {
	var last *grading.BookColumnView
	for i := range book.Columns {
		c := &book.Columns[i]
		total += c.ToGrade
		if c.ToGrade > 0 && (top == nil || c.ToGrade > top.Count) {
			kind := "assignment"
			if c.Kind == grading.KindQuiz {
				kind = "quiz"
			}
			top = &ToGradeAssessment{ID: c.ID, Title: c.Title, Kind: kind, Count: c.ToGrade}
		}
		if c.Kind == grading.KindQuiz && c.State == "closed" && c.ClosesAt != nil &&
			(last == nil || !c.ClosesAt.Before(*last.ClosesAt)) {
			last = c
		}
	}
	if last != nil {
		quiz = &LastQuiz{ID: last.ID, Title: last.Title, Mean: last.Mean, ClosesAt: last.ClosesAt.UTC()}
	}
	return total, top, quiz
}

// todoOf lists what needs the professor, in a fixed order: the pending join
// requests, the assignments about to close (soonest first), the unread
// discussion, the draft labs (latest first). At most 6 items.
func todoOf(counts Counts, code string, requesters []dbq.OverviewRequestersRow, closing []dbq.OverviewClosingRow, drafts []dbq.OverviewDraftLabsRow) []Item {
	items := []Item{}
	if counts.PendingRequests > 0 {
		reqs := make([]Requester, 0, MaxRequesters)
		for _, x := range requesters[:min(len(requesters), MaxRequesters)] {
			reqs = append(reqs, Requester{MemberID: x.ID, Name: x.DisplayName})
		}
		n := counts.PendingRequests
		items = append(items, Item{Type: ItemJoinRequests, Count: &n, Requesters: reqs, Code: &code})
	}
	for _, x := range closing {
		id, title, at, sub, enr := x.ID, x.Title, x.ClosesAt.UTC(), int(x.Submitted), counts.Students
		items = append(items, Item{Type: ItemAssignmentClose, ID: &id, Title: &title, ClosesAt: &at, Submitted: &sub, Enrolled: &enr})
	}
	if counts.Unread > 0 {
		n := counts.Unread
		// Title: the thread's, once discussion has threads (UX3); absent now.
		items = append(items, Item{Type: ItemDiscussion, Count: &n})
	}
	for _, x := range drafts {
		id, title, at := x.ID, x.Title, x.UpdatedAt.UTC()
		items = append(items, Item{Type: ItemDraftLab, ID: &id, Title: &title, UpdatedAt: &at})
	}
	return items
}
