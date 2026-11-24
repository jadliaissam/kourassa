package assignments

// "Relancer" (UX9-T01s): the class's owner reminds one student who has not
// submitted an assignment, the student profile's reminder pattern
// (UX4-T05s, internal/students): a bell notification, no text and no email,
// one per student and assignment per rolling 24 hours, inside the
// professor's daily allowance shared with the profile's reminders. Spec:
// docs/specs/assignments.md (Stats, reminders and the late penalty).

import (
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/students"
)

// Reminder is the reminder's answer: when it was sent and when the next one
// to this student about this assignment may be.
type Reminder struct {
	SentAt time.Time `json:"sent_at"`
	NextAt time.Time `json:"next_at"`
}

func timeOf(v any) *time.Time {
	if t, ok := v.(time.Time); ok {
		return &t
	}
	return nil
}

// remind answers POST /app/classes/{id}/assignments/{aid}/reminders/{memberId}
// (no body): 201 {sent_at, next_at}. The class's owner (another's 404; a
// student, the admin, an impersonation 403), a class not read only (409
// class_read_only). The assignment is open and its students see it (409
// assignment_draft; 409 assignment_not_open before its opening). The member
// is an active student of the class (404) with an active account (409
// account_disabled) who has not submitted (409 already_submitted). One per
// student and assignment per rolling 24 hours (429 reminder_too_soon,
// Retry-After), within the professor's daily allowance (429 rate_limited).
// The student's bell: student.reminder {class, class_title, assignment,
// assignment_title}. Audited assignment.reminder_sent {member}.
func (s *Service) remind(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	mid, err := pathID(r, "memberId")
	if err != nil {
		return err
	}
	// The class's lock, the column's, the assignment's row: two reminders to
	// a student of the assignment serialise here.
	c, col, state, err := locked(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if state == Draft {
		return httpx.Conflict("assignment_draft", "a draft assignment is not reminded: open it")
	}
	x, err := load(ctx, q, c, col.ID)
	if err != nil {
		return err
	}
	now := s.now().UTC()
	if x.OpensAt != nil && x.OpensAt.After(now) {
		return httpx.Conflict("assignment_not_open", "the students do not see this assignment yet")
	}
	t, err := q.AssignmentReminderTarget(ctx, dbq.AssignmentReminderTargetParams{AssessmentID: col.ID, MemberID: mid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	if t.AccountStatus != "active" {
		return httpx.Conflict("account_disabled", "this student's account is disabled")
	}
	if t.Submitted {
		return httpx.Conflict("already_submitted", "this student has submitted the assignment")
	}
	if last := timeOf(t.LastAt); last != nil && last.Add(students.ReminderEvery).After(now) {
		wait := last.Add(students.ReminderEvery).Sub(now)
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		return &httpx.Error{Status: http.StatusTooManyRequests, Code: "reminder_too_soon", Message: "a reminder about this assignment was already sent to this student in the last 24 hours"}
	}
	// The professor's allowance, shared with the profile's reminders, under
	// the same lock on the professor.
	if err := q.LockProfessorReminders(ctx, a.AccountID.String()); err != nil {
		return err
	}
	n, err := q.StudentReminderCountSince(ctx, dbq.StudentReminderCountSinceParams{SentBy: a.AccountID, OrgID: c.OrgID, Since: now.Add(-students.ReminderEvery)})
	if err != nil {
		return err
	}
	if n >= students.ReminderDailyMax {
		return httpx.TooManyRequests()
	}
	if err := q.AssignmentReminderInsert(ctx, dbq.AssignmentReminderInsertParams{ID: db.NewID(), OrgID: c.OrgID, ClassID: c.ID, MemberID: mid,
		SentBy: a.AccountID, SentAt: now, AssessmentID: &col.ID}); err != nil {
		return err
	}
	to, err := notify.Account(ctx, q, c.OrgID, &c.ID, t.AccountID, notify.StudentReminder,
		map[string]any{"class": c.ID, "class_title": c.Title, "assignment": col.ID, "assignment_title": col.Title}, uuid.Nil)
	if err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "assignment.reminder_sent", "assessment", col.ID, map[string]any{"member": mid}); err != nil {
		return err
	}
	if err := notify.Tell(ctx, q, to, notify.StudentReminder); err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusCreated, Reminder{SentAt: now, NextAt: now.Add(students.ReminderEvery)})
}
