package phd

// Timeline of a PhD record (M13-T05a): a derived, newest-first history built
// from the record, its stages, yearly reports, deliverables and comments (no
// table of its own).
// Spec: docs/specs/phd.md "Timeline (M13-T05a)".

import (
	"context"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// maxTimelineRank is the highest tie-break rank of a timeline event type
// (see ListPhdTimeline).
const maxTimelineRank = 5

// TimelineEventTypes are the timeline event types, in rank order.
var TimelineEventTypes = []string{
	"record_created", "report_submitted", "deliverable_added",
	"stage_completed", "report_reviewed", "comment_posted",
}

// TimelineEvent is one entry of a PhD record's timeline. Fields that do not
// apply to an event type are "" (target_id null).
type TimelineEvent struct {
	Type      string     `json:"type"`
	At        time.Time  `json:"at"`
	SourceID  uuid.UUID  `json:"source_id"`
	Title     string     `json:"title"`
	Kind      string     `json:"kind"`
	Status    string     `json:"status"`
	TargetID  *uuid.UUID `json:"target_id"`
	Excerpt   string     `json:"excerpt"`
	ActorName string     `json:"actor_name"`
	ActorRole string     `json:"actor_role"`
}

type timelineCursor struct {
	at   time.Time
	rank int32
	id   uuid.UUID
}

func encodeTimelineCursor(c timelineCursor) string {
	return base64.RawURLEncoding.EncodeToString([]byte(
		c.at.Format(time.RFC3339Nano) + " " + strconv.Itoa(int(c.rank)) + " " + c.id.String()))
}

func parseTimelineCursor(s string) (*timelineCursor, error) {
	bad := httpx.BadRequest("bad_cursor", "invalid cursor")
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, bad
	}
	parts := strings.Split(string(b), " ")
	if len(parts) != 3 {
		return nil, bad
	}
	at, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil {
		return nil, bad
	}
	rank, err := strconv.Atoi(parts[1])
	if err != nil || rank < 0 || rank > maxTimelineRank {
		return nil, bad
	}
	id, err := uuid.Parse(parts[2])
	if err != nil {
		return nil, bad
	}
	return &timelineCursor{at: at, rank: int32(rank), id: id}, nil
}

func parseTimelineParams(r *http.Request) (int, *timelineCursor, error) {
	qs := r.URL.Query()
	lim := PageSize
	if l := qs.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > PageSize {
			return 0, nil, httpx.BadRequest("bad_limit", "limit must be between 1 and 50")
		}
		lim = n
	}
	var cur *timelineCursor
	if c := qs.Get("cursor"); c != "" {
		var err error
		if cur, err = parseTimelineCursor(c); err != nil {
			return 0, nil, err
		}
	}
	return lim, cur, nil
}

func writeTimeline(ctx context.Context, w http.ResponseWriter, q *dbq.Queries, phdID, orgID, supervisorID uuid.UUID, lim int, cur *timelineCursor) error {
	p := dbq.ListPhdTimelineParams{
		PhdID:        phdID,
		OrgID:        orgID,
		SupervisorID: supervisorID,
		Lim:          int32(lim + 1),
	}
	if cur != nil {
		p.BeforeAt, p.BeforeRank, p.BeforeID = &cur.at, &cur.rank, &cur.id
	}
	rows, err := q.ListPhdTimeline(ctx, p)
	if err != nil {
		return err
	}
	hasMore := len(rows) > lim
	if hasMore {
		rows = rows[:lim]
	}
	events := make([]TimelineEvent, 0, len(rows))
	for _, r := range rows {
		events = append(events, TimelineEvent{
			Type:      r.EventType,
			At:        r.At,
			SourceID:  r.SourceID,
			Title:     r.Title,
			Kind:      r.Kind,
			Status:    r.Status,
			TargetID:  r.TargetID,
			Excerpt:   r.Excerpt,
			ActorName: r.ActorName,
			ActorRole: r.ActorRole,
		})
	}
	var next string
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		next = encodeTimelineCursor(timelineCursor{at: last.At, rank: last.Rank, id: last.SourceID})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"events": events, "next": next})
}

// listTimeline answers GET /app/phd/{id}/timeline (supervisor or linked
// co-supervisor).
func (s *Service) listTimeline(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	lim, cur, err := parseTimelineParams(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	member, err := q.IsActiveMember(ctx, dbq.IsActiveMemberParams{OrgID: a.ActiveOrgID, ProfessorID: a.AccountID})
	if err != nil {
		return err
	}
	if !member {
		return httpx.NotFound("not_found")
	}
	acc, err := q.GetPhdRecordAccess(ctx, dbq.GetPhdRecordAccessParams{
		ID:          id,
		OrgID:       a.ActiveOrgID,
		ProfessorID: a.AccountID,
	})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	return writeTimeline(ctx, w, q, acc.ID, acc.OrgID, acc.SupervisorID, lim, cur)
}

// listMyTimeline answers GET /app/me/phd/{id}/timeline (linked PhD student).
func (s *Service) listMyTimeline(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathUUID(r, "id")
	if err != nil {
		return err
	}
	lim, cur, err := parseTimelineParams(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	rec, err := q.GetMyPhdRecord(ctx, dbq.GetMyPhdRecordParams{
		ID:        id,
		OrgID:     a.ActiveOrgID,
		StudentID: a.AccountID,
	})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	return writeTimeline(ctx, w, q, rec.ID, rec.OrgID, rec.SupervisorID, lim, cur)
}
