package notify

// Email of the notifications (M7-T01d1). The bell always gets everything;
// email is a per-account switch per category (notification_prefs; a
// missing row is the category's default). Accounts and ClassStudents queue
// the email of the kinds this package sends (the activity kinds and the
// join request), in the same transaction, one send_email job per recipient
// who wants it, in one statement. Grades keep their own email
// (grading.publish, which asks EmailWanted); join decisions and the other
// account emails are not opt-out. Spec: docs/specs/notifications.md (Email).

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
)

// Email categories (the table's check, migration 00084).
const (
	CatAnnouncements = "announcements"
	CatGrades        = "grades"
	CatAbsence       = "absence"
	CatActivity      = "activity"
	CatJoinRequests  = "join_requests"
)

// Categories lists the categories an account of kind sets, in display
// order: a student's four, a professor's two (join requests and the
// absence alerts of T07); none for the platform admin.
func Categories(kind string) []string {
	switch kind {
	case db.RoleStudent:
		return []string{CatAnnouncements, CatGrades, CatAbsence, CatActivity}
	case db.RoleProfessor:
		return []string{CatJoinRequests, CatAbsence}
	}
	return nil
}

// DefaultEmail is a category's switch when the account has no row (the
// database's app_email_default says the same; a test keeps them equal).
func DefaultEmail(category string) bool {
	return category == CatAnnouncements || category == CatGrades || category == CatAbsence
}

// Category is the email category of a notification kind; "" for the kinds
// with no opt-out email (the join decisions).
func Category(kind string) string {
	switch kind {
	case GradesPublished:
		return CatGrades
	case JoinRequested:
		return CatJoinRequests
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

// sends reports whether this package queues the email of kind (grades have
// their own; the join decisions none).
func sends(kind string) bool {
	c := Category(kind)
	return c != "" && c != CatGrades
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

// email queues the notification's email for the recipients who want it,
// in one statement. raw is the stored payload (labels already cut).
func email(ctx context.Context, q *dbq.Queries, org uuid.UUID, kind string, raw []byte, to []uuid.UUID) error {
	if len(to) == 0 || !sends(kind) {
		return nil
	}
	// app_email_wanted reads at most maxRecipients ids: larger fan-outs
	// (a class has no hard cap) go in chunks, so no one is skipped.
	var rs []dbq.EmailRecipientsRow
	for chunk := range slices.Chunk(to, maxRecipients) {
		part, err := q.EmailRecipients(ctx, dbq.EmailRecipientsParams{AccountIds: chunk, Category: Category(kind)})
		if err != nil {
			return err
		}
		rs = append(rs, part...)
	}
	if len(rs) == 0 {
		return nil
	}
	var p map[string]any
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("notify: payload: %w", err)
	}
	class := str(p["class_title"])
	if class == "" {
		class = "Kourassa"
	}
	data := map[string]string{"kind": kind, "class": class, "item": item(p), "url": siteURL() + link(kind, org, p)}
	ids, bodies := make([]uuid.UUID, len(rs)), make([]string, len(rs))
	for i, r := range rs {
		m, err := mailer.Check(mailer.Payload{Template: emailTemplate, To: r.Email, Locale: r.Locale, Data: data})
		if err != nil {
			return err
		}
		b, err := json.Marshal(m)
		if err != nil {
			return err
		}
		ids[i], bodies[i] = db.NewID(), string(b)
	}
	return q.EnqueueEmails(ctx, dbq.EnqueueEmailsParams{Ids: ids, Payloads: bodies, MaxAttempts: jobs.DefaultMaxAttempts})
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// item is the thing's title a kind's sentence names.
func item(p map[string]any) string {
	for _, k := range []string{"quiz_title", "lab_title", "section_title", "assignment_title"} {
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
	case JoinRequested:
		return "/workspace/" + org.String() + "/classes/" + class
	case LabOpened, LabExtension, LabFeedback:
		if lab := str(p["lab"]); lab != "" {
			return "/home/classes/" + class + "/labs/" + lab
		}
	}
	return "/home/classes/" + class
}
