// Package notify is the notification center (M7-T01a): durable per-person
// notifications written in the transaction of the action that causes them,
// the bell's routes (list, unread count, mark read, mark all read) and the
// 90-day prune. Spec: docs/specs/notifications.md.
//
// A producer writes in two steps, both in its own transaction:
//
//  1. Accounts or ClassStudents inserts the rows (one statement, however
//     many recipients) and returns the recipients;
//     Both also queue the email of the recipients whose category is on
//     (email.go, M7-T01d1);
//  2. Tell emits notification.created on each recipient's user: topic. It
//     locks those topics until the commit: call it last, with the
//     transaction's other events (realtime.Emit's rule).
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// Kinds of notification (v1.4). The web builds the sentence from the kind
// and the payload. Payloads hold ids and short labels taken at write time:
// never a grade, a score or free text.
const (
	// GradesPublished: grades of a class were published to the student (one
	// per publication action). {class, class_title, columns}.
	GradesPublished = "grades.published"
	// JoinRequested: a student asks to join the professor's class (one per
	// request). {class, class_title, member}.
	JoinRequested = "join.requested"
	// JoinApproved, JoinRejected: the professor's decision on the student's
	// request. {class, class_title}.
	JoinApproved = "join.approved"
	JoinRejected = "join.rejected"

	// The student activity kinds (M7-T01c). Each goes to the active students
	// (active accounts) who see the thing, never the actor.
	//
	// QuizOpened: a quiz's window opened (once per publication).
	// {class, class_title, quiz, quiz_title}.
	QuizOpened = "quiz.opened"
	// LabOpened: a lab became visible to the class (a live lab's group
	// only), once. {class, class_title, lab, lab_title}.
	LabOpened = "lab.opened"
	// ContentReleased: a section or chapter became visible (one per release
	// action). {class, class_title, section, section_title}.
	ContentReleased = "content.released"
	// QuizExtension: the student's extra time on a quiz was set or changed.
	// {class, class_title, quiz, quiz_title, minutes}.
	QuizExtension = "quiz.extension"
	// AssignmentExtension: the student's extension of an assignment was
	// granted or moved. {class, class_title, assignment, assignment_title,
	// until}.
	AssignmentExtension = "assignment.extension"
	// LabExtension: a lab was reopened for the student, or the reopen moved.
	// {class, class_title, lab, lab_title, until}.
	LabExtension = "lab.extension"
	// LabFeedback: the professor marked the student's answer (never the
	// comment nor the mark). {class, class_title, lab, lab_title, exercise,
	// exercise_title}.
	LabFeedback = "lab.feedback"

	// AnnouncementPublished: an announcement of the class (or of the
	// student's group) was published (M7-T02a), once; never the author.
	// {class, class_title, announcement, announcement_title}; never the text.
	AnnouncementPublished = "announcement.published"

	// The absence alerts (M7-T07a), each once per student and class until
	// re-armed (internal/absence). Counts are of unexcused absences.
	//
	// AbsenceWarning: the student is one absence from the class's limit.
	// {class, class_title, count, limit}.
	AbsenceWarning = "absence.warning"
	// AbsenceLimit: the student reached the class's limit.
	// {class, class_title, count, limit}.
	AbsenceLimit = "absence.limit"
	// AbsenceLimitReached: to the class's owner, one per student who
	// reached the limit. {class, class_title, member, count, limit}: the
	// student by member id only (no name stored, as JoinRequested).
	AbsenceLimitReached = "absence.limit_reached"

	// BadgeEarned: the student earned a badge of the class's engagement
	// (M11-T02a, the badge sweep), once per badge. {class, class_title,
	// badge}: the catalogue key only. The bell only: no email category
	// (Category is ""), so it never emails.
	BadgeEarned = "badge.earned"

	// StudentReminder: the class's professor sent the student a reminder from
	// the student's profile (UX4-T05s, at most one per student per rolling
	// 24 hours). {class, class_title}: never a text. The bell only: no email
	// category (Category is ""), so it never emails.
	StudentReminder = "student.reminder"

	// SessionCancelled: the class's owner cancelled one of the student's
	// sessions (H-T01s), planned or open. {class, class_title, session,
	// starts_at}: never the reason (the professor's only). The bell only: no
	// email category (Category is ""), so it never emails.
	SessionCancelled = "attendance.session_cancelled"

	// ProjectMilestoneCreated: the project's supervisor added a milestone
	// (M12-T02a). {project, project_title, milestone, milestone_title} (plus
	// due_at when set). Bell only: no email category.
	ProjectMilestoneCreated = "project.milestone_created"
	// ProjectMilestoneDue: the project's supervisor set, moved, or cleared a
	// milestone's due date (M12-T02a). {project, project_title, milestone,
	// milestone_title, due_at}. Bell only: no email category.
	ProjectMilestoneDue = "project.milestone_due"

	// ProjectMeetingScheduled: the project's supervisor scheduled a meeting
	// (M12-T03a). {project, project_title, meeting, meeting_title,
	// scheduled_at}. Bell only: no email category.
	ProjectMeetingScheduled = "project.meeting_scheduled"
	// ProjectMeetingUpdated: the project's supervisor rescheduled, cancelled,
	// or reopened a meeting (M12-T03a). {project, project_title, meeting,
	// meeting_title, scheduled_at, state}. Bell only: no email category.
	ProjectMeetingUpdated = "project.meeting_updated"
	// ProjectReportSubmitted: a linked student submitted a project report
	// version (M12-T04a). {project, project_title, report, rev}. Bell only:
	// no email category.
	ProjectReportSubmitted = "project.report_submitted"
	// ProjectReportFeedback: the project's supervisor posted feedback on a
	// report version (M12-T05a). {project, project_title, report, rev,
	// status}. Bell only: no email category.
	ProjectReportFeedback = "project.report_feedback"

	// PhdComment: a supervisor, co-supervisor, or PhD student posted a comment
	// on a PhD record (M13-T01a). {phd, phd_title, comment, target_kind}. Bell
	// only: no email category.
	PhdComment = "phd.comment"
	// PhdStage: a PhD supervisor added or completed a thesis stage
	// (M13-T02a). {phd, phd_title, stage, stage_title, event}. Bell only: no
	// email category.
	PhdStage = "phd.stage"
	// PhdReport: a PhD student submitted or revised a yearly progress
	// report, or the supervisor reviewed it (M13-T03a). {phd, phd_title,
	// report, year_label, event} with event submitted | updated | reviewed.
	// Bell only: no email category.
	PhdReport = "phd.report"
	// PhdDeliverable: the supervisor or the PhD student added a publication
	// or conference entry, or changed its status (M13-T04a). {phd,
	// phd_title, deliverable, deliverable_title, kind, status, event} with
	// event created | status_changed. Bell only: no email category.
	PhdDeliverable = "phd.deliverable"

	// The student presentations (PR-T01s). Bell only: no email category.
	//
	// PresentationAssigned, PresentationUnassigned: the class's professor
	// added the student to a presentation's group, or took them out.
	// {class, class_title, presentation, presentation_title}.
	PresentationAssigned   = "presentation.assigned"
	PresentationUnassigned = "presentation.unassigned"
	// PresentationMarksPublished: the professor published a presentation's
	// marks (one per publication action), to its assigned students. {class,
	// class_title, presentation, presentation_title}: never a mark.
	PresentationMarksPublished = "presentation.marks_published"
	// PresentationStatusChanged: an assigned student changed a
	// presentation's status, to the class's owner. {class, class_title,
	// presentation, presentation_title, status, member}: the student by
	// member id only (as JoinRequested), never the motif.
	PresentationStatusChanged = "presentation.status_changed"

	// SurveyOpened: a survey opened to the student (signed-in or both, the
	// groups it targets), once (SV-T01s). {class, class_title, survey,
	// survey_title}. Bell only: no email category.
	SurveyOpened = "survey.opened"
	// SurveyReminder: a survey closes within its reminder_hours and the
	// student has not answered it, once (SV-T02s). {class, class_title,
	// survey, survey_title, closes_at}. Bell only: no email category.
	SurveyReminder = "survey.reminder"
	// SurveyClosed: the professor's survey reached its closing date and was
	// closed (SV-T02s). {class, class_title, survey, survey_title,
	// responses, class_responses, public_responses}: counts only. A global
	// survey's (SG-T02s) has class and class_title null and scope global.
	// Bell only: no email category.
	SurveyClosed = "survey.closed"
)

const (
	// Created is the stored event on user:{id} when a notification is
	// written for that account ({kind}): the bell refetches.
	Created = "notification.created"
	// Read is the stored event on user:{id} when the account marks one or
	// all of its notifications read ({id} or {all: true}): the account's
	// other tabs refetch the count.
	Read = "notification.read"
	// Retention is how long a notification is kept (sweeper task
	// notifications.prune).
	Retention = 90 * 24 * time.Hour
	// PruneEvery is the prune's interval; pruneBatch bounds one statement,
	// pruneRounds one run.
	PruneEvery  = time.Hour
	pruneBatch  = 5000
	pruneRounds = 20
	// maxPayload bounds a payload as Go encodes it. The table checks 2048
	// bytes of jsonb's text, which adds a space after each ':' and ',' (Go
	// never writes fewer bytes for the rest: no HTML escaping, UTF-8 as is):
	// the margin keeps an encoded payload from ever failing that check and
	// aborting the action that notifies.
	maxPayload = 1536
	// MaxLabel bounds each string of a payload (a class or item title):
	// longer ones are cut, so a long title never makes a payload too big.
	MaxLabel = 120
	// maxRecipients bounds Accounts (a class is ≤ ~300 students; a
	// publication's recipients are capped at 2000 by its query).
	maxRecipients = 2000
)

// encode turns payload into the stored JSON object: every string in it (a
// label) cut to MaxLabel runes, no HTML escaping, at most maxPayload bytes.
func encode(payload any) ([]byte, error) {
	if payload == nil {
		payload = struct{}{}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("notify: payload: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("notify: payload: %w", err)
	}
	if _, ok := v.(map[string]any); !ok {
		return nil, fmt.Errorf("notify: the payload is not an object")
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(cut(v)); err != nil {
		return nil, fmt.Errorf("notify: payload: %w", err)
	}
	out := bytes.TrimRight(buf.Bytes(), "\n")
	if len(out) > maxPayload {
		return nil, fmt.Errorf("notify: payload of %d bytes, at most %d", len(out), maxPayload)
	}
	return out, nil
}

// Label cuts s to MaxLabel runes (what encode does to every string).
func Label(s string) string {
	if utf8.RuneCountInString(s) <= MaxLabel {
		return s
	}
	return string([]rune(s)[:MaxLabel])
}

func cut(v any) any {
	switch x := v.(type) {
	case string:
		return Label(x)
	case map[string]any:
		for k, e := range x {
			x[k] = cut(e)
		}
	case []any:
		for i, e := range x {
			x[i] = cut(e)
		}
	}
	return v
}

// Accounts writes one notification of kind with payload for each of
// accounts (duplicates and except dropped; uuid.Nil: no exception) in org,
// about class (nil: none), in one statement through q, bound to the action's
// transaction. It returns the recipients, sorted, for Tell.
func Accounts(ctx context.Context, q *dbq.Queries, org uuid.UUID, class *uuid.UUID, accounts []uuid.UUID, kind string, payload any, except uuid.UUID) ([]uuid.UUID, error) {
	to := make([]uuid.UUID, 0, len(accounts))
	for _, a := range accounts {
		if a != uuid.Nil && a != except {
			to = append(to, a)
		}
	}
	slices.SortFunc(to, func(x, y uuid.UUID) int { return bytes.Compare(x[:], y[:]) })
	to = slices.Compact(to)
	if len(to) == 0 {
		return nil, nil
	}
	if len(to) > maxRecipients {
		return nil, fmt.Errorf("notify: %d recipients, at most %d", len(to), maxRecipients)
	}
	raw, err := encode(payload)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(to))
	for i := range ids {
		ids[i] = db.NewID()
	}
	if err := q.InsertNotifications(ctx, dbq.InsertNotificationsParams{Ids: ids, AccountIds: to, OrgID: org, ClassID: class, Kind: kind, Payload: raw}); err != nil {
		return nil, err
	}
	// The email, for the recipients whose category is on (M7-T01d1).
	if err := email(ctx, q, org, class, kind, raw, to); err != nil {
		return nil, err
	}
	return to, nil
}

// Notice is one notification of Each: its recipient and its own payload.
type Notice struct {
	Account uuid.UUID
	Payload any
}

// eachChunk bounds one statement of Each (and its emails' recipients):
// larger batches (a limit change on a big class) go in chunks, all in the
// caller's transaction. A variable for the tests.
var eachChunk = maxRecipients

// Each writes one notification of kind per item, each with its own
// payload, in org about class (nil: none), through q, bound to the
// action's transaction: one statement per eachChunk items (one for a
// class), however many; an account may get several (the professor told
// about several students). It queues their emails as Accounts does. It
// returns the recipients, sorted and each once, for Tell.
func Each(ctx context.Context, q *dbq.Queries, org uuid.UUID, class *uuid.UUID, kind string, items []Notice) ([]uuid.UUID, error) {
	var all []uuid.UUID
	for chunk := range slices.Chunk(items, max(eachChunk, 1)) {
		to, err := each(ctx, q, org, class, kind, chunk)
		if err != nil {
			return nil, err
		}
		all = append(all, to...)
	}
	slices.SortFunc(all, func(x, y uuid.UUID) int { return bytes.Compare(x[:], y[:]) })
	return slices.Compact(all), nil
}

// each is one chunk of Each: one insert, its emails in one statement.
func each(ctx context.Context, q *dbq.Queries, org uuid.UUID, class *uuid.UUID, kind string, items []Notice) ([]uuid.UUID, error) {
	ids, to, payloads := make([]uuid.UUID, len(items)), make([]uuid.UUID, len(items)), make([]string, len(items))
	queued := make([]mail, len(items))
	for i, it := range items {
		if it.Account == uuid.Nil {
			return nil, fmt.Errorf("notify: an item without an account")
		}
		raw, err := encode(it.Payload)
		if err != nil {
			return nil, err
		}
		ids[i], to[i], payloads[i] = db.NewID(), it.Account, string(raw)
		queued[i] = mail{it.Account, raw}
	}
	if err := q.InsertNotificationsEach(ctx, dbq.InsertNotificationsEachParams{Ids: ids, AccountIds: to, OrgID: org, ClassID: class, Kind: kind, Payloads: payloads}); err != nil {
		return nil, err
	}
	if err := emailEach(ctx, q, org, class, kind, queued); err != nil {
		return nil, err
	}
	return to, nil
}

// Account writes one notification for account (see Accounts).
func Account(ctx context.Context, q *dbq.Queries, org uuid.UUID, class *uuid.UUID, account uuid.UUID, kind string, payload any, except uuid.UUID) ([]uuid.UUID, error) {
	return Accounts(ctx, q, org, class, []uuid.UUID{account}, kind, payload, except)
}

// ClassStudents writes one notification of kind with payload for each
// active student of class (in group, when not nil) whose account is active,
// except the account that acted (uuid.Nil: none, the sweeper), in one
// INSERT … SELECT through q. Pending, rejected and removed members are told
// nothing. It returns the recipients, sorted, for Tell.
func ClassStudents(ctx context.Context, q *dbq.Queries, org, class uuid.UUID, group *uuid.UUID, kind string, payload any, except uuid.UUID) ([]uuid.UUID, error) {
	raw, err := encode(payload)
	if err != nil {
		return nil, err
	}
	to, err := q.NotifyClassStudents(ctx, dbq.NotifyClassStudentsParams{ClassID: class, OrgID: org, ExceptAccount: except, GroupID: group, Kind: kind, Payload: raw})
	if err != nil {
		return nil, err
	}
	// The email, for the recipients whose category is on (M7-T01d1).
	if err := email(ctx, q, org, &class, kind, raw, to); err != nil {
		return nil, err
	}
	return to, nil
}

// Topics are the recipients' user: topics.
func Topics(recipients []uuid.UUID) []string {
	out := make([]string, len(recipients))
	for i, a := range recipients {
		out[i] = realtime.UserTopic(a)
	}
	return out
}

// Tell emits notification.created ({kind}) on each recipient's user: topic,
// in a fixed number of statements (realtime.EmitEach, topics sorted). Call
// it last in the transaction: it locks the topics until the commit. When
// the transaction also emits other events on the same topics, emit them all
// in sorted topic order, or call Tell right after an EmitEach over the same
// recipients (the topics are then already held, in the same order).
//
// It also queues one push.notify job for the recipients that have the
// Android app (internal/push); none when no recipient has a device.
func Tell(ctx context.Context, q *dbq.Queries, recipients []uuid.UUID, kind string) error {
	if err := realtime.EmitEach(ctx, q, Topics(recipients), Created, map[string]string{"kind": kind}); err != nil {
		return err
	}
	if len(recipients) == 0 {
		return nil
	}
	return q.EnqueuePush(ctx, dbq.EnqueuePushParams{Kind: kind, Accounts: recipients})
}
