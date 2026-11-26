package students

// The professor's profile of one student (UX4-T05s, spec
// docs/specs/student-profile.md): the alert, the figures, the course
// progress, the recent activity, the discussion counts, and the "send a
// reminder" action. Nothing here is a second rule: the flags are
// risk.Evaluate's, the average is the gradebook's, the attendance rate is the
// list's, the discussion counts are the chat's moderation stats. The identity,
// the attendance history, the participation and the private note stay on
// GET /app/classes/{id}/members/{memberId} (M1-T20).

import (
	"cmp"
	"errors"
	"math"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/risk"
)

const (
	// ActivityLimit is how many events the profile's feed holds.
	ActivityLimit = 12
	// ReminderEvery is the rolling window of the once-per-student rule.
	ReminderEvery = 24 * time.Hour
	// ReminderDailyMax is how many reminders one professor sends per rolling
	// 24 hours, over all students.
	ReminderDailyMax = 200
)

func (s *Service) profileRoutes(reg *authz.Registry) {
	reg.Handle("GET /app/classes/{id}/students/{memberId}/profile", authz.Professor, s.run(authz.Read, s.profile))
	reg.Handle("POST /app/classes/{id}/students/{memberId}/reminder", authz.Professor, s.run(authz.Create, s.remind))
}

// ProfileMember is the profile's header.
type ProfileMember struct {
	ID uuid.UUID `json:"id"`
	// AccountID is the student's account: what a data request names
	// (DR-T01s, POST /app/data-requests).
	AccountID   uuid.UUID  `json:"account_id"`
	DisplayName string     `json:"display_name"`
	Email       string     `json:"email"`
	JoinedAt    time.Time  `json:"joined_at"`
	Groups      []GroupRef `json:"groups"`
	// Matched: matched with the official list; null when the class has none.
	Matched       *bool `json:"matched"`
	Muted         bool  `json:"muted"`
	AccountActive bool  `json:"account_active"`
}

// Consecutive is the student's current run of unexcused absences: the most
// recent records of closed sessions, newest first, that are absences (an
// excused record neither counts nor breaks the run; a present or late one
// ends it). Since is the first session of the run.
type Consecutive struct {
	Count int        `json:"count"`
	Since *time.Time `json:"since"`
}

// Alert is what the profile's banner is made of: the at-risk flags that fire
// now for the class's own settings (snoozed ones hidden), the snoozes, and the
// figures the sentence quotes. Flags are empty when the class's risk feature
// is off.
type Alert struct {
	RiskEnabled bool          `json:"risk_enabled"`
	Flags       []risk.Flag   `json:"flags"`
	Snoozed     []risk.Snooze `json:"snoozed"`
	Consecutive Consecutive   `json:"consecutive_absences"`
	// RateThreshold is the class's attendance-rate line (the absences rule's
	// Rate, 0: none).
	RateThreshold int      `json:"rate_threshold"`
	Rate          *float64 `json:"rate"`
	Average       *float64 `json:"average"`
	PassMark      float64  `json:"pass_mark"`
}

// GroupRate is the student's rate at one of her groups' closed sessions and
// the whole class's, in % to one decimal; null with none counted.
type GroupRate struct {
	GroupID uuid.UUID `json:"group_id"`
	Kind    string    `json:"kind"`
	Name    string    `json:"name"`
	Rate    *float64  `json:"rate"`
}

// ProfileAttendance is the attendance panel: the list's rate and counts, the
// per-status totals over the closed sessions the student has a record for,
// and her groups' rates.
type ProfileAttendance struct {
	Rate     *float64 `json:"rate"`
	Attended int      `json:"attended"`
	Counted  int      `json:"counted"`
	Sessions int      `json:"sessions"`
	Present  int      `json:"present"`
	Late     int      `json:"late"`
	Absent   int      `json:"absent"`
	Excused  int      `json:"excused"`
	// Groups: the rates at each of the student's groups (the group's closed
	// sessions plus the whole class's; a group with no session of its own has
	// the whole-class rate, null only when nothing is counted).
	Groups []GroupRate `json:"groups"`
}

// GradeColumn is a gradebook column with the student's cell.
type GradeColumn struct {
	ID          uuid.UUID     `json:"id"`
	Kind        string        `json:"kind"`
	Title       string        `json:"title"`
	CategoryID  *uuid.UUID    `json:"category_id"`
	State       string        `json:"state"`
	PublishedAt *time.Time    `json:"published_at"`
	Cell        *grading.Cell `json:"cell"`
}

// GradeCategory is a category with the student's average in it.
type GradeCategory struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	Weight  float64   `json:"weight"`
	Average *float64  `json:"average"`
}

// ProfileGrades is the student's line of the gradebook (provisional: draft
// columns count here as they do in the professor's grid).
type ProfileGrades struct {
	Final        *float64        `json:"final"`
	FinalRounded *float64        `json:"final_rounded"`
	Passed       *bool           `json:"passed"`
	Categories   []GradeCategory `json:"categories"`
	Columns      []GradeColumn   `json:"columns"`
}

// Count is done out of total.
type Count struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

// Progress is the course progress: the released materials marked done, the
// open assignments and the normal labs handed in, the quizzes taken (not
// drafts). Percent is done over total of the four, whole percent; null when
// nothing exists.
type Progress struct {
	Materials   Count `json:"materials"`
	Assignments Count `json:"assignments"`
	Labs        Count `json:"labs"`
	Quizzes     Count `json:"quizzes"`
	Percent     *int  `json:"percent"`
}

// Event is one line of the activity feed. Kind: attendance (Detail the record's
// status), material, lab, assignment, quiz (Detail the attempt's state) or
// message. Title is the item's title (empty for attendance and message).
type Event struct {
	Kind   string    `json:"kind"`
	Title  string    `json:"title"`
	At     time.Time `json:"at"`
	Detail string    `json:"detail"`
	RefID  uuid.UUID `json:"ref_id"`
}

// Discussion is the student's counts in the class chat's channel for the
// class's semester (as the moderation review's stats: messages up to 10 000,
// reports received up to the latest 1 000).
type Discussion struct {
	Semester      string     `json:"semester"`
	Messages      int32      `json:"messages"`
	Reports       int32      `json:"reports"`
	LastMessageAt *time.Time `json:"last_message_at"`
	Muted         bool       `json:"muted"`
}

// ReminderState says when the last reminder went and when the next may.
type ReminderState struct {
	LastSentAt *time.Time `json:"last_sent_at"`
	// NextAt is when a reminder may be sent again (null: now).
	NextAt *time.Time `json:"next_at"`
	// CanSend: the class is not read-only, the student is reachable and the
	// once-a-day rule allows it now.
	CanSend bool `json:"can_send"`
}

// Profile is the read's answer.
type Profile struct {
	Member     ProfileMember     `json:"member"`
	Alert      Alert             `json:"alert"`
	Attendance ProfileAttendance `json:"attendance"`
	Grades     ProfileGrades     `json:"grades"`
	Progress   Progress          `json:"progress"`
	Activity   []Event           `json:"activity"`
	// LastActivityAt: the student's latest activity in the class (a present or
	// late record, a material marked done, a lab or assignment save, a quiz
	// attempt, a message in the class channel); null when none.
	LastActivityAt *time.Time    `json:"last_activity_at"`
	Discussion     Discussion    `json:"discussion"`
	Reminder       ReminderState `json:"reminder"`
	ServerTime     time.Time     `json:"server_time"`
}

// ConsecutiveAbsences is the student's current run of unexcused absences over
// recs (records of closed sessions, any order).
func ConsecutiveAbsences(recs []risk.Attendance) Consecutive {
	recs = slices.Clone(recs)
	slices.SortStableFunc(recs, func(a, b risk.Attendance) int {
		return cmp.Or(b.At.Compare(a.At), cmp.Compare(b.SessionID.String(), a.SessionID.String()))
	})
	var out Consecutive
	for _, r := range recs {
		if r.Status == "excused" {
			continue
		}
		if r.Status != "absent" {
			break
		}
		out.Count++
		at := r.At
		out.Since = &at
	}
	return out
}

// timeOf reads a nullable timestamp column.
func timeOf(v any) *time.Time {
	if t, ok := v.(time.Time); ok {
		return &t
	}
	return nil
}

func memberID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue("memberId"))
	if err != nil {
		return uuid.Nil, httpx.NotFound("not_found")
	}
	return id, nil
}

// with fills the state from the last reminder, at now; usable: the class and
// the student's account allow a reminder at all.
func (st ReminderState) with(last *time.Time, now time.Time, usable bool) ReminderState {
	st.LastSentAt = last
	if last != nil && last.Add(ReminderEvery).After(now) {
		next := last.Add(ReminderEvery)
		st.NextAt = &next
	}
	st.CanSend = usable && st.NextAt == nil
	return st
}

// profile answers GET /app/classes/{id}/students/{memberId}/profile.
// The class's owner only (another professor or org: 404; student and admin:
// 403; an impersonation reads); an active member of the class, else 404 (a
// pending, rejected or removed one, a member of another class, an unknown id).
// An archived class reads.
func (s *Service) profile(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	cid, err := classID(r)
	if err != nil {
		return err
	}
	mid, err := memberID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Owned(ctx, q, a, cid)
	if err != nil {
		return err
	}
	now := s.now().UTC()
	m, err := q.StudentProfileMember(ctx, dbq.StudentProfileMemberParams{Now: now, MemberID: mid, ClassID: c.ID, OrgID: c.OrgID})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	} else if err != nil {
		return err
	}
	out := Profile{ServerTime: now, Activity: []Event{}}
	out.Member = ProfileMember{ID: m.ID, AccountID: m.AccountID, DisplayName: m.DisplayName, Email: m.Email, JoinedAt: m.JoinedAt, Groups: []GroupRef{},
		Muted: timeOf(m.MutedAt) != nil, AccountActive: m.AccountStatus == "active"}
	if m.HasRoster {
		out.Member.Matched = &m.RosterMatched
	}
	groups, err := q.MemberGroupsOf(ctx, dbq.MemberGroupsOfParams{MemberID: m.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	for _, g := range groups {
		out.Member.Groups = append(out.Member.Groups, GroupRef{ID: g.ID, Kind: g.Kind, Name: g.Name})
	}

	// The alert and the attendance: the gradebook and the at-risk facts, as the list reads them.
	book, err := grading.LoadBook(ctx, q, c, now)
	if err != nil {
		return err
	}
	st, err := risk.LoadSettings(ctx, q, c)
	if err != nil {
		return err
	}
	facts, err := risk.LoadFactsWithBook(ctx, q, c, now, book)
	if err != nil {
		return err
	}
	recs := facts.Attendance[mid]
	for _, x := range recs {
		out.Attendance.Sessions++
		switch x.Status {
		case "present":
			out.Attendance.Present++
		case "late":
			out.Attendance.Late++
		case "absent":
			out.Attendance.Absent++
		case "excused":
			out.Attendance.Excused++
		}
	}
	out.Attendance.Attended = out.Attendance.Present + out.Attendance.Late
	out.Attendance.Counted = out.Attendance.Attended + out.Attendance.Absent
	if out.Attendance.Counted > 0 {
		rate := round1(float64(out.Attendance.Attended) / float64(out.Attendance.Counted) * 100)
		out.Attendance.Rate = &rate
	}
	rates, err := classes.GroupRates(ctx, q, c, mid)
	if err != nil {
		return err
	}
	out.Attendance.Groups = []GroupRate{}
	for _, g := range groups {
		gr := GroupRate{GroupID: g.ID, Kind: g.Kind, Name: g.Name}
		gr.Rate = out.Attendance.Rate
		if v, ok := rates[g.ID]; ok {
			gr.Rate = nil
			if v != nil {
				p := round1(*v * 100)
				gr.Rate = &p
			}
		}
		out.Attendance.Groups = append(out.Attendance.Groups, gr)
	}

	// Grades: the student's row of the book.
	out.Grades = ProfileGrades{Categories: []GradeCategory{}, Columns: []GradeColumn{}}
	var row *grading.BookRow
	for i := range book.Students {
		if book.Students[i].MemberID == mid {
			row = &book.Students[i]
		}
	}
	if row != nil {
		out.Grades.Final, out.Grades.FinalRounded, out.Grades.Passed = row.Final, row.FinalRounded, row.Passed
		out.Alert.Average = row.FinalRounded
		for i, cat := range book.Categories {
			gc := GradeCategory{ID: cat.ID, Name: cat.Name, Weight: cat.Weight}
			if i < len(row.Averages) {
				gc.Average = row.Averages[i]
			}
			out.Grades.Categories = append(out.Grades.Categories, gc)
		}
		for i, col := range book.Columns {
			gcol := GradeColumn{ID: col.ID, Kind: col.Kind, Title: col.Title, CategoryID: col.CategoryID, State: col.State, PublishedAt: col.PublishedAt}
			if i < len(row.Cells) {
				cell := row.Cells[i]
				gcol.Cell = &cell
			}
			out.Grades.Columns = append(out.Grades.Columns, gcol)
		}
	}

	out.Alert.RiskEnabled = st.Enabled
	out.Alert.Flags, out.Alert.Snoozed = []risk.Flag{}, []risk.Snooze{}
	out.Alert.Consecutive = ConsecutiveAbsences(recs)
	out.Alert.RateThreshold = st.Rules.Absences.Rate
	out.Alert.Rate = out.Attendance.Rate
	out.Alert.PassMark = grading.ParseConfig(c.GradingConfig).PassMark
	if st.Enabled && out.Member.AccountActive {
		for _, mf := range risk.Evaluate(st.Rules, facts, now) {
			if mf.MemberID == mid {
				out.Alert.Flags = append(out.Alert.Flags, mf.Flags...)
				out.Alert.Snoozed = append(out.Alert.Snoozed, mf.Snoozed...)
			}
		}
	}

	// Course progress.
	items, err := q.MemberItemProgress(ctx, dbq.MemberItemProgressParams{MemberID: mid, ClassID: c.ID, OrgID: c.OrgID, CourseID: c.CourseID, OwnerID: a.AccountID, Now: now})
	if err != nil {
		return err
	}
	out.Progress.Materials.Total = len(items)
	for _, it := range items {
		if it.DoneAt != nil {
			out.Progress.Materials.Done++
		}
	}
	pr, err := q.StudentProfileProgress(ctx, dbq.StudentProfileProgressParams{ClassID: c.ID, OrgID: c.OrgID, MemberID: mid})
	if err != nil {
		return err
	}
	out.Progress.Assignments = Count{int(pr.AssignmentsDone), int(pr.AssignmentsTotal)}
	out.Progress.Labs = Count{int(pr.LabsDone), int(pr.LabsTotal)}
	out.Progress.Quizzes = Count{int(pr.QuizzesDone), int(pr.QuizzesTotal)}
	done := out.Progress.Materials.Done + out.Progress.Assignments.Done + out.Progress.Labs.Done + out.Progress.Quizzes.Done
	total := out.Progress.Materials.Total + out.Progress.Assignments.Total + out.Progress.Labs.Total + out.Progress.Quizzes.Total
	if total > 0 {
		p := int(math.Round(float64(done) * 100 / float64(total)))
		out.Progress.Percent = &p
	}

	// Activity: the feed, and the last activity (absences are not activity).
	feed, err := q.StudentProfileActivity(ctx, dbq.StudentProfileActivityParams{MemberID: mid, AccountID: &m.AccountID, ClassID: c.ID, OrgID: c.OrgID, OwnerID: a.AccountID, OnlyActive: false, Lim: ActivityLimit})
	if err != nil {
		return err
	}
	for _, e := range feed {
		out.Activity = append(out.Activity, Event{Kind: e.Kind, Title: e.Title, At: e.At, Detail: e.Detail, RefID: e.RefID})
	}
	last, err := q.StudentProfileActivity(ctx, dbq.StudentProfileActivityParams{MemberID: mid, AccountID: &m.AccountID, ClassID: c.ID, OrgID: c.OrgID, OwnerID: a.AccountID, OnlyActive: true, Lim: 1})
	if err != nil {
		return err
	}
	if len(last) > 0 {
		out.LastActivityAt = &last[0].At
	}

	// Discussion.
	out.Discussion = Discussion{Muted: out.Member.Muted}
	win, err := q.ChatSemesterWindow(ctx, dbq.ChatSemesterWindowParams{ID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	out.Discussion.Semester = win.Label
	ch, err := q.StudentProfileClassChannel(ctx, dbq.StudentProfileClassChannelParams{ClassID: &c.ID, OrgID: c.OrgID})
	if err == nil {
		stats, err := q.ChatAuthorStats(ctx, dbq.ChatAuthorStatsParams{AuthorID: &m.AccountID, ChannelID: ch, ClassID: c.ID, OrgID: c.OrgID, Since: win.Since, Until: win.Until})
		if err != nil {
			return err
		}
		out.Discussion.Messages, out.Discussion.Reports = stats.Messages, stats.Reports
		lm, err := q.StudentProfileLastMessage(ctx, dbq.StudentProfileLastMessageParams{AccountID: &m.AccountID, ChannelID: ch, OrgID: c.OrgID})
		if err != nil {
			return err
		}
		out.Discussion.LastMessageAt = timeOf(lm)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	// The reminder.
	lastRem, err := q.StudentReminderLast(ctx, dbq.StudentReminderLastParams{MemberID: mid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	org, err := q.GetOrg(ctx, c.OrgID)
	if err != nil {
		return err
	}
	out.Reminder = ReminderState{}.with(timeOf(lastRem), now, out.Member.AccountActive && classes.ReadOnlyReason(c, org, "active") == "")

	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

// Reminder is the action's answer.
type Reminder struct {
	SentAt time.Time `json:"sent_at"`
	NextAt time.Time `json:"next_at"`
}

// remind answers POST /app/classes/{id}/students/{memberId}/reminder (no
// body): 201 {sent_at, next_at}. The student gets a bell notification
// (student.reminder: the class's id and title, no text, no email). The class's
// owner only, writes refused to an impersonation (403) and to an archived or
// otherwise read-only class (409 class_read_only). The student must be an active
// member (else 404) of an active account (409 account_disabled). One reminder
// per student per rolling 24 hours (429 reminder_too_soon, Retry-After and
// next_at), and at most 200 per professor per rolling 24 hours (429
// rate_limited). One audit row (student.reminder_sent, the class member id).
func (s *Service) remind(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	cid, err := classID(r)
	if err != nil {
		return err
	}
	mid, err := memberID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Locked(ctx, q, a, cid)
	if err != nil {
		return err
	}
	// The member, locked: two reminders to one student serialise here.
	ts, err := q.StudentsBulkTargets(ctx, dbq.StudentsBulkTargetsParams{OrgID: c.OrgID, ClassID: c.ID, Ids: []uuid.UUID{mid}})
	if err != nil {
		return err
	}
	if len(ts) != 1 || ts[0].Status != "active" {
		return httpx.NotFound("not_found")
	}
	if ts[0].AccountStatus != "active" {
		return httpx.Conflict("account_disabled", "this student's account is disabled")
	}
	now := s.now().UTC()
	lastRem, err := q.StudentReminderLast(ctx, dbq.StudentReminderLastParams{MemberID: mid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if last := timeOf(lastRem); last != nil && last.Add(ReminderEvery).After(now) {
		wait := last.Add(ReminderEvery).Sub(now)
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		return &httpx.Error{Status: http.StatusTooManyRequests, Code: "reminder_too_soon", Message: "a reminder was already sent to this student in the last 24 hours"}
	}
	// The professor's allowance is read under a lock on the professor, so
	// reminders to students of different classes cannot both pass at 199.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('student_reminders:' || $1::text, 0))`, a.AccountID); err != nil {
		return err
	}
	n, err := q.StudentReminderCountSince(ctx, dbq.StudentReminderCountSinceParams{SentBy: a.AccountID, OrgID: c.OrgID, Since: now.Add(-ReminderEvery)})
	if err != nil {
		return err
	}
	if n >= ReminderDailyMax {
		return httpx.TooManyRequests()
	}
	if err := q.StudentReminderInsert(ctx, dbq.StudentReminderInsertParams{ID: db.NewID(), OrgID: c.OrgID, ClassID: c.ID, MemberID: mid, SentBy: a.AccountID, SentAt: now}); err != nil {
		return err
	}
	to, err := notify.Account(ctx, q, c.OrgID, &c.ID, ts[0].AccountID, notify.StudentReminder, map[string]any{"class": c.ID, "class_title": c.Title}, uuid.Nil)
	if err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "student.reminder_sent", "class", c.ID, map[string]any{"member": mid}); err != nil {
		return err
	}
	if err := notify.Tell(ctx, q, to, notify.StudentReminder); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, Reminder{SentAt: now, NextAt: now.Add(ReminderEvery)})
}
