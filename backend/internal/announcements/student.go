package announcements

import (
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Mine is an announcement as a student reads it.
type Mine struct {
	ID     uuid.UUID `json:"id"`
	Group  *Group    `json:"group"`
	Title  string    `json:"title"`
	BodyMD string    `json:"body_md"`
	// PublishedAt is the announcement's date (its publish_at).
	PublishedAt time.Time  `json:"published_at"`
	EditedAt    *time.Time `json:"edited_at"`
}

// mine answers GET /app/me/classes/{id}/announcements?before=&limit=:
// {announcements, next}, the class's published announcements to the whole
// class or one of the student's groups, newest first. Not an active member
// of the class: 404.
func (s *Service) mine(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	member, err := q.MyActiveMember(ctx, dbq.MyActiveMemberParams{ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	} else if err != nil {
		return err
	}
	lim, at, id, err := page(r)
	if err != nil {
		return err
	}
	rows, err := q.MyAnnouncements(ctx, dbq.MyAnnouncementsParams{ClassID: cid, OrgID: a.ActiveOrgID, MemberID: member, Now: s.now(),
		BeforeAt: at, BeforeID: id, Lim: int32(lim + 1)})
	if err != nil {
		return err
	}
	next := ""
	if len(rows) > lim {
		rows = rows[:lim]
		last := rows[lim-1]
		next = cursor(last.PublishAt, last.ID)
	}
	out := make([]Mine, 0, len(rows))
	for _, x := range rows {
		out = append(out, Mine{x.ID, group(x.GroupID, x.GroupKind, x.GroupName), x.Title, x.BodyMd, x.PublishAt, x.EditedAt})
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"announcements": out, "next": next})
}
