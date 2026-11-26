package projects

// List attention and search (PX-T05s): what each listed project asks of the
// caller, read in one batch per page, and the professor list's search.
// Spec: docs/specs/projects.md "List attention and search (PX-T05s)".

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// ProfessorAttention is a professor list item's attention: the to-do of the
// professor overview, the next dates and the unread discussion messages.
type ProfessorAttention struct {
	OverdueMilestones      int        `json:"overdue_milestones"`
	ReportAwaitingFeedback bool       `json:"report_awaiting_feedback"`
	PastScheduledMeetings  int        `json:"past_scheduled_meetings"`
	NeedsAction            bool       `json:"needs_action"`
	NextDueAt              *time.Time `json:"next_due_at"`
	NextMeetingAt          *time.Time `json:"next_meeting_at"`
	Unread                 int        `json:"unread"`
}

// StudentAttention is a student list item's attention: the to-do of the
// student overview, the next dates and the unread discussion messages.
type StudentAttention struct {
	OverdueMilestones int        `json:"overdue_milestones"`
	RevisionRequested bool       `json:"revision_requested"`
	NoReport          bool       `json:"no_report"`
	NeedsAction       bool       `json:"needs_action"`
	NextDueAt         *time.Time `json:"next_due_at"`
	NextMeetingAt     *time.Time `json:"next_meeting_at"`
	Unread            int        `json:"unread"`
}

// ProfessorListItem is one project of GET /app/projects.
type ProfessorListItem struct {
	View
	Attention ProfessorAttention `json:"attention"`
}

// StudentListItem is one project of GET /app/me/projects.
type StudentListItem struct {
	View
	Attention StudentAttention `json:"attention"`
}

// searchPattern validates a search text (2–100 characters after trimming,
// empty means none) and returns its lowercased LIKE pattern with the
// wildcards escaped, or nil.
func searchPattern(raw string) (*string, error) {
	if !utf8.ValidString(raw) || strings.ContainsFunc(raw, unicode.IsControl) {
		return nil, httpx.BadRequest("invalid_query", "q is not valid text")
	}
	text := strings.TrimSpace(raw)
	if text == "" {
		return nil, nil
	}
	if n := utf8.RuneCountInString(text); n < minQuery || n > maxQuery {
		return nil, httpx.BadRequest("invalid_query", "q: 2 to 100 characters when provided")
	}
	p := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(text)) + "%"
	return &p, nil
}

// loadAttention reads the attention rows of a page's projects for the caller
// in one query. The ids come from the caller's scoped list.
func loadAttention(ctx context.Context, q *dbq.Queries, orgID, accountID uuid.UUID, ids []uuid.UUID, now time.Time) (map[uuid.UUID]dbq.ListProjectAttentionBatchRow, error) {
	out := make(map[uuid.UUID]dbq.ListProjectAttentionBatchRow, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.ListProjectAttentionBatch(ctx, dbq.ListProjectAttentionBatchParams{
		OrgID:      orgID,
		Now:        now,
		AccountID:  &accountID,
		ProjectIds: ids,
	})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.ProjectID] = r
	}
	return out, nil
}

// professorAttention applies the professor overview's rules; a read-only
// project has no to-do (its overview hides the list).
func professorAttention(v View, r dbq.ListProjectAttentionBatchRow) ProfessorAttention {
	a := ProfessorAttention{NextDueAt: utcPtr(r.NextDueAt), NextMeetingAt: timeOf(r.NextMeetingAt), Unread: int(r.Unread)}
	if v.ReadOnly {
		return a
	}
	a.OverdueMilestones = int(r.OverdueMilestones)
	a.ReportAwaitingFeedback = r.HasReport && !r.LatestHasFeedback
	a.PastScheduledMeetings = int(r.PastScheduledMeetings)
	a.NeedsAction = a.OverdueMilestones > 0 || a.ReportAwaitingFeedback || a.PastScheduledMeetings > 0
	return a
}

// studentAttention applies the student overview's rules; a read-only
// project has no to-do (its overview hides the list).
func studentAttention(v View, r dbq.ListProjectAttentionBatchRow) StudentAttention {
	a := StudentAttention{NextDueAt: utcPtr(r.NextDueAt), NextMeetingAt: timeOf(r.NextMeetingAt), Unread: int(r.Unread)}
	if v.ReadOnly {
		return a
	}
	a.OverdueMilestones = int(r.OverdueMilestones)
	a.RevisionRequested = r.RevisionRequested
	a.NoReport = !r.HasReport && v.State == "active"
	a.NeedsAction = a.OverdueMilestones > 0 || a.RevisionRequested || a.NoReport
	return a
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

// timeOf reads a nullable timestamptz that sqlc types as any (an aggregate).
func timeOf(v any) *time.Time {
	t, ok := v.(time.Time)
	if !ok {
		return nil
	}
	return utcPtr(&t)
}
