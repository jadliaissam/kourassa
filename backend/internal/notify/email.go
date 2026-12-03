package notify

// Email of the notifications (M7-T01d1). The bell always gets everything;
// email is a per-account switch per category (notification_prefs; a
// missing row is the category's default). Accounts and ClassStudents queue
// the email of the kinds this package sends (the activity kinds and the
// join request), in the same transaction, one send_email job per recipient
// who wants it, in one statement. Grades, join decisions and justification
// decisions keep their own templates and ask ClassEmail and EmailWanted.
// A student's email about a class event also needs the class's switch for
// the category (the professor's, per class; M7-T01d4). Every
// notification email is off until the person turns it on (owner,
// 2026-11-15); only the account emails (invite, reset, verification codes,
// the deletion confirmation) and the notice before an archived class is
// purged (owner, 2026-11-15) are not opt-out.
// Spec: docs/specs/notifications.md (Email).

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
)

// Email categories (the table's check, migrations 00084, 00085, 00166).
const (
	CatAnnouncements = "announcements"
	CatGrades        = "grades"
	// CatAbsence: the absence alerts (T07) and, for a student, the
	// decision on their justification.
	CatAbsence      = "absence"
	CatActivity     = "activity"
	CatJoinRequests = "join_requests"
	// CatJoinDecisions: a student's join request accepted or refused.
	CatJoinDecisions = "join_decisions"
	// CatWeeklySummary: a professor's weekly summary (UX12-T07s, weekly.go).
	CatWeeklySummary = "weekly_summary"
)

// Categories lists the categories an account of kind sets, in display
// order: a student's five, a professor's three; none for the platform
// admin. The notice before an archived class is purged always sends (owner,
// 2026-11-15): no category (00085's check still allows 'purge_notices',
// unused; dropped by a later contract step).
func Categories(kind string) []string {
	switch kind {
	case db.RoleStudent:
		return []string{CatAnnouncements, CatGrades, CatAbsence, CatActivity, CatJoinDecisions}
	case db.RoleProfessor:
		return []string{CatJoinRequests, CatAbsence, CatWeeklySummary}
	}
	return nil
}

// DefaultEmail is a category's switch when the account has no row: off for
// every category (owner, 2026-11-15). The database's app_email_default says
// the same; a test keeps them equal.
func DefaultEmail(string) bool { return false }

// Category is the email category of a notification kind; "" for a kind
// with no email.
func Category(kind string) string {
	switch kind {
	case GradesPublished:
		return CatGrades
	case JoinRequested:
		return CatJoinRequests
	case JoinApproved, JoinRejected:
		return CatJoinDecisions
	case QuizOpened, LabOpened, ContentReleased, QuizExtension, AssignmentExtension, LabExtension, LabFeedback:
		return CatActivity
	}
	if strings.HasPrefix(kind, "announcement.") {
		return CatAnnouncements
	}
	if strings.HasPrefix(kind, "absence.") {
		return CatAbsence
	}
	return ""
}

// emailTemplate is the template of the emails this package queues.
const emailTemplate = "notification"

var baseURL atomic.Value // string

// SetBaseURL sets the site's address for the emails' links
// (PUBLIC_BASE_URL); main calls it once at startup.
func SetBaseURL(u string) { baseURL.Store(strings.TrimRight(u, "/")) }

func siteURL() string {
	if u, _ := baseURL.Load().(string); u != "" {
		return u
	}
	return "http://localhost:5173"
}

// ClassEmail reports whether class c lets its students be emailed about
// the category (the professor's per-class switches, all off by default;
// M7-T01d4). Professor categories (join_requests) are not per class: false.
func ClassEmail(c dbq.Class, category string) bool {
	switch category {
	case CatAnnouncements:
		return c.EmailAnnouncements
	case CatGrades:
		return c.EmailGrades
	case CatAbsence:
		return c.EmailAbsence
	case CatActivity:
		return c.EmailActivity
	case CatJoinDecisions:
		return c.EmailJoinDecisions
	}
	return false
}

// ClassCategories are the categories a class's switches cover, in display
// order (a student's five).
func ClassCategories() []string { return Categories(db.RoleStudent) }

// toProfessor reports whether kind goes to a professor: its email follows
// the professor's own switch only, never a class's (the join request, the
// absence limit a student reached).
func toProfessor(kind string) bool { return kind == JoinRequested || kind == AbsenceLimitReached }

// sends reports whether this package queues the email of kind (grades and
// the join decisions have their own templates, sent by their producers).
func sends(kind string) bool {
	c := Category(kind)
	return c != "" && c != CatGrades && c != CatJoinDecisions
}

// Wants reports whether one account wants the category's email.
func Wants(ctx context.Context, q *dbq.Queries, account uuid.UUID, category string) (bool, error) {
	w, err := EmailWanted(ctx, q, []uuid.UUID{account}, category)
	return w[account], err
}

// EmailWanted returns which of accounts want the category's email.
func EmailWanted(ctx context.Context, q *dbq.Queries, accounts []uuid.UUID, category string) (map[uuid.UUID]bool, error) {
	ids, err := q.EmailWanted(ctx, dbq.EmailWantedParams{AccountIds: accounts, Category: category})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// mail is one notification to email: its recipient and stored payload.
type mail struct {
	to  uuid.UUID
	raw []byte
}

// email queues the notification's email for the recipients who want it,
// in one statement. raw is the stored payload (labels already cut).
func email(ctx context.Context, q *dbq.Queries, org uuid.UUID, class *uuid.UUID, kind string, raw []byte, to []uuid.UUID) error {
	ms := make([]mail, len(to))
	for i, a := range to {
		ms[i] = mail{a, raw}
	}
	return emailEach(ctx, q, org, class, kind, ms)
}

// emailEach queues the email of each notification whose recipient wants
// it, in one statement. A student kind about class needs the class's
// switch too (read in the recipients' statement, M7-T01d4); without a
// class, a student kind sends nothing (fail closed).
func emailEach(ctx context.Context, q *dbq.Queries, org uuid.UUID, class *uuid.UUID, kind string, ms []mail) error {
	if len(ms) == 0 || !sends(kind) {
		return nil
	}
	var gate *uuid.UUID
	if !toProfessor(kind) {
		if class == nil {
			return nil
		}
		gate = class
	}
	to := make([]uuid.UUID, len(ms))
	for i, m := range ms {
		to[i] = m.to
	}
	slices.SortFunc(to, func(x, y uuid.UUID) int { return strings.Compare(x.String(), y.String()) })
	to = slices.Compact(to)
	// app_email_wanted reads at most maxRecipients ids: larger fan-outs
	// (a class has no hard cap) go in chunks, so no one is skipped.
	rs := map[uuid.UUID]dbq.EmailRecipientsRow{}
	for chunk := range slices.Chunk(to, maxRecipients) {
		part, err := q.EmailRecipients(ctx, dbq.EmailRecipientsParams{AccountIds: chunk, Category: Category(kind), ClassID: gate})
		if err != nil {
			return err
		}
		for _, r := range part {
			rs[r.ID] = r
		}
	}
	if len(rs) == 0 {
		return nil
	}
	var ids []uuid.UUID
	var bodies []string
	for _, m := range ms {
		r, ok := rs[m.to]
		if !ok {
			continue
		}
		var p map[string]any
		if err := json.Unmarshal(m.raw, &p); err != nil {
			return fmt.Errorf("notify: payload: %w", err)
		}
		title := str(p["class_title"])
		if title == "" {
			title = "Kourassa"
		}
		data := map[string]string{"kind": kind, "class": title, "item": item(p), "url": siteURL() + link(kind, org, p)}
		if kind == ContentReleased {
			// A bulk release of several sections names none (UX6-T01s): the
			// templates then say "new contents (n)".
			data["sections"] = num(p["sections"])
		}
		if strings.HasPrefix(kind, "absence.") {
			// The alert's numbers.
			data["count"], data["limit"] = num(p["count"]), num(p["limit"])
		}
		msg, err := mailer.Check(mailer.Payload{Template: emailTemplate, To: r.Email, Locale: r.Locale, Data: data})
		if err != nil {
			return err
		}
		b, err := json.Marshal(msg)
		if err != nil {
			return err
		}
		ids, bodies = append(ids, db.NewID()), append(bodies, string(b))
	}
	if len(ids) == 0 {
		return nil
	}
	return q.EnqueueEmails(ctx, dbq.EnqueueEmailsParams{Ids: ids, Payloads: bodies, MaxAttempts: jobs.DefaultMaxAttempts})
}

// num prints a payload's number (an integer), "" for none.
func num(v any) string {
	if f, ok := v.(float64); ok {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return ""
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// item is the thing's title a kind's sentence names.
func item(p map[string]any) string {
	for _, k := range []string{"quiz_title", "lab_title", "section_title", "assignment_title", "announcement_title"} {
		if s := str(p[k]); s != "" {
			return s
		}
	}
	return ""
}

// link is the path an email leads to, as the bell's (web
// notification-kinds.ts): the student's class or lab, the professor's class
// in the notification's org (whatever org the professor has active).
func link(kind string, org uuid.UUID, p map[string]any) string {
	class := str(p["class"])
	if class == "" {
		return "/"
	}
	switch kind {
	case JoinRequested, AbsenceLimitReached:
		return "/workspace/" + org.String() + "/classes/" + class
	case LabOpened, LabExtension, LabFeedback:
		if lab := str(p["lab"]); lab != "" {
			return "/home/classes/" + class + "/labs/" + lab
		}
	}
	return "/home/classes/" + class
}
