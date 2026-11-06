package materials

import (
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Progress for the professor (M2-T08): how many of the class's current
// students marked each item done, and one student's done items among the
// released ones. Read from item_progress (M2-T07) in a fixed number of
// queries, whatever the size of the course or the class. The class's owner
// only (classes.Owned: another professor or org gets 404).

func (s *Service) progressRoutes(reg *authz.Registry) {
	reg.Handle("GET /app/classes/{id}/progress", authz.Professor, s.run(authz.Read, s.classProgress))
	reg.Handle("GET /app/classes/{id}/members/{memberId}/progress", authz.Professor, s.run(authz.Read, s.memberProgress))
}

// ItemCount is one item of the class's course with how many of the class's
// active students marked it done.
type ItemCount struct {
	ID        uuid.UUID `json:"id"`
	SectionID uuid.UUID `json:"section_id"`
	Kind      string    `json:"kind"`
	Title     string    `json:"title"`
	Done      int32     `json:"done"`
}

// classProgress answers GET /app/classes/{id}/progress: {students, items},
// the class's active students and every item of its course (hidden ones
// too) with its done count among them.
func (s *Service) classProgress(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Owned(ctx, q, a, cid)
	if err != nil {
		return err
	}
	students, err := q.ClassActiveStudents(ctx, dbq.ClassActiveStudentsParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	rows, err := q.ClassItemProgress(ctx, dbq.ClassItemProgressParams{ClassID: c.ID, OrgID: c.OrgID, CourseID: c.CourseID, OwnerID: a.AccountID})
	if err != nil {
		return err
	}
	items := make([]ItemCount, 0, len(rows))
	for _, x := range rows {
		items = append(items, ItemCount{x.ID, x.SectionID, x.Kind, x.Title, x.Done})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"students": students, "items": items})
}

// MemberItem is a released item with when the student marked it done.
type MemberItem struct {
	ID           uuid.UUID  `json:"id"`
	SectionID    uuid.UUID  `json:"section_id"`
	SectionTitle string     `json:"section_title"`
	Kind         string     `json:"kind"`
	Title        string     `json:"title"`
	DoneAt       *time.Time `json:"done_at"`
}

// memberProgress answers GET /app/classes/{id}/members/{memberId}/progress:
// {released, done, items}, the items the students see now (the release
// rule, app_section_visible) in reading order, each with done_at, and the
// counts. Any member of the class (a removed one keeps their history).
func (s *Service) memberProgress(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	mid, err := pathID(r, "memberId")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Owned(ctx, q, a, cid)
	if err != nil {
		return err
	}
	if _, err := q.ClassMemberID(ctx, dbq.ClassMemberIDParams{MemberID: mid, ClassID: c.ID, OrgID: c.OrgID}); errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	} else if err != nil {
		return err
	}
	rows, err := q.MemberItemProgress(ctx, dbq.MemberItemProgressParams{MemberID: mid, ClassID: c.ID, OrgID: c.OrgID, CourseID: c.CourseID, OwnerID: a.AccountID, Now: s.now()})
	if err != nil {
		return err
	}
	items := make([]MemberItem, 0, len(rows))
	done := 0
	for _, x := range rows {
		if x.DoneAt != nil {
			done++
		}
		items = append(items, MemberItem{x.ID, x.SectionID, x.SectionTitle, x.Kind, x.Title, x.DoneAt})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"released": len(items), "done": done, "items": items})
}
