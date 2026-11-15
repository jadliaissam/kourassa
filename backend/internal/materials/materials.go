// Package materials serves the class release settings (M2-T06): for each
// section and chapter of a class's course, hidden (no row, the default),
// visible now, or opening on a date in the org's time zone. A chapter
// appears only while its section does too; app_section_visible is the one
// rule student reads go through. content.released goes out on the class
// topic at once, or from the sweeper when a date passes. Spec:
// docs/specs/materials.md.
package materials

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// Events on the class topic (payload {section}): content the students may
// now read, or that they no longer may.
const (
	ContentReleased = "content.released"
	ContentHidden   = "content.hidden"
)

// ReleaseEvery is the sweeper's period for scheduled releases.
const ReleaseEvery = 30 * time.Second

const (
	localLayout = "2006-01-02T15:04"
	dueBatch    = 200
)

// Service serves the release routes on the request pool.
type Service struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

// New returns a Service.
func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool, now: time.Now} }

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

// Routes registers the professor's release routes.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("GET /app/classes/{id}/materials", authz.Professor, s.run(authz.Read, s.list))
	reg.Handle("PUT /app/classes/{id}/materials/{sid}", authz.Professor, s.run(authz.Update, s.set))
	s.studentRoutes(reg)
	s.progressRoutes(reg)
}

type handler func(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error

func (s *Service) run(act authz.Action, h handler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, act); err != nil {
			return err
		}
		scope := a.Scope()
		scope.ReadOnly = !act.IsWrite()
		return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return h(w, r, a, tx) })
	}
}

// Release is a section's setting in the class: mode hidden, visible or
// scheduled (with opens_at); Visible says whether the students see it now
// (a chapter needs its section).
type Release struct {
	Mode       string     `json:"mode"`
	OpensAt    *time.Time `json:"opens_at"`
	ReleasedAt *time.Time `json:"released_at"`
}

// Node is a section or chapter of the class's course with its release.
type Node struct {
	ID       uuid.UUID `json:"id"`
	Title    string    `json:"title"`
	Items    int32     `json:"items"`
	Release  Release   `json:"release"`
	Visible  bool      `json:"visible"`
	Chapters *[]Node   `json:"chapters,omitempty"`
}

func released(r Release, now time.Time) bool {
	return r.Mode == "visible" || (r.Mode == "scheduled" && r.OpensAt != nil && !r.OpensAt.After(now))
}

func pathID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		return uuid.Nil, httpx.NotFound("not_found")
	}
	return id, nil
}

// list answers GET /app/classes/{id}/materials: {course_id, sections}, the
// class's course outline in order, each with its release and whether the
// students see it now.
func (s *Service) list(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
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
	rows, err := q.ClassOutline(ctx, dbq.ClassOutlineParams{ClassID: c.ID, OrgID: c.OrgID, CourseID: c.CourseID, OwnerID: a.AccountID})
	if err != nil {
		return err
	}
	now := s.now()
	out := []Node{}
	index := map[uuid.UUID]int{}
	for _, x := range rows {
		rel := Release{Mode: "hidden", OpensAt: x.OpensAt, ReleasedAt: x.ReleasedAt}
		if x.Mode != nil {
			rel.Mode = *x.Mode
		}
		n := Node{ID: x.ID, Title: x.Title, Items: x.Items, Release: rel, Visible: released(rel, now)}
		if x.ParentID == nil {
			n.Chapters = &[]Node{}
			index[x.ID] = len(out)
			out = append(out, n)
		} else if i, ok := index[*x.ParentID]; ok {
			n.Visible = n.Visible && out[i].Visible
			*out[i].Chapters = append(*out[i].Chapters, n)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"course_id": c.CourseID, "sections": out})
}

// set answers PUT /app/classes/{id}/materials/{sid} {mode, opens_at?}: mode
// hidden (the row goes), visible (now), or scheduled with opens_at a local
// date and time in the org's zone ("YYYY-MM-DDTHH:MM"; one already past
// releases at once). A release that makes the section visible now emits
// content.released on the class topic; hiding one the students saw emits
// content.hidden. Audited. A read-only class refuses (409 class_read_only).
// 200 {release}.
func (s *Service) set(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in struct {
		Mode    string `json:"mode"`
		OpensAt string `json:"opens_at"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	sid, err := pathID(r, "sid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Locked(ctx, q, a, cid)
	if err != nil {
		return err
	}
	if _, err := q.GetOwnSection(ctx, dbq.GetOwnSectionParams{ID: sid, CourseID: c.CourseID, OwnerID: a.AccountID}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		}
		return err
	}
	now := s.now()
	before := Release{Mode: "hidden"}
	if old, err := q.GetRelease(ctx, dbq.GetReleaseParams{ClassID: c.ID, OrgID: c.OrgID, SectionID: sid}); err == nil {
		before = Release{Mode: old.Mode, OpensAt: old.OpensAt, ReleasedAt: old.ReleasedAt}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	after := Release{Mode: in.Mode}
	switch in.Mode {
	case "hidden":
		if _, err := q.DeleteRelease(ctx, dbq.DeleteReleaseParams{ClassID: c.ID, OrgID: c.OrgID, SectionID: sid}); err != nil {
			return err
		}
	case "visible", "scheduled":
		var opens *time.Time
		if in.Mode == "scheduled" {
			org, err := q.GetOrg(ctx, c.OrgID)
			if err != nil {
				return err
			}
			loc, err := time.LoadLocation(org.Timezone)
			if err != nil {
				return err
			}
			t, err := time.ParseInLocation(localLayout, in.OpensAt, loc)
			if err != nil {
				return httpx.BadRequest("invalid_opens_at", "opens_at must be a local date and time, YYYY-MM-DDTHH:MM")
			}
			opens = &t
		}
		after.OpensAt = opens
		// Released now: the event goes out with this change (once).
		var at *time.Time
		if released(after, now) {
			at = &now
			if released(before, now) && before.ReleasedAt != nil {
				at = before.ReleasedAt
			}
		}
		row, err := q.UpsertRelease(ctx, dbq.UpsertReleaseParams{ClassID: c.ID, OrgID: c.OrgID, SectionID: sid, Mode: in.Mode, OpensAt: opens, ReleasedAt: at, UpdatedBy: a.AccountID})
		if err != nil {
			return err
		}
		after.ReleasedAt = row.ReleasedAt
	default:
		return httpx.BadRequest("invalid_mode", "mode is hidden, visible or scheduled")
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "class.material_release", "class", c.ID, map[string]any{"section": sid, "mode": in.Mode}); err != nil {
		return err
	}
	// Last: the topic stays locked until the commit (realtime.Emit).
	// A scheduled one already due but not yet sent by the sweeper counts as
	// not sent: this change sends it (it stamps released_at, so the sweeper
	// will not).
	was, is := released(before, now), released(after, now)
	if is && (!was || before.ReleasedAt == nil) {
		told, err := notifyReleased(ctx, q, c.OrgID, c.ID, sid, now, a.AccountID)
		if err != nil {
			return err
		}
		if _, err := realtime.Emit(ctx, tx, classes.ClassTopic(c.ID), ContentReleased, map[string]any{"section": sid}); err != nil {
			return err
		}
		// The bells after the class: topic (sorted order).
		if err := notify.Tell(ctx, q, told, notify.ContentReleased); err != nil {
			return err
		}
	} else if was && !is {
		if _, err := realtime.Emit(ctx, tx, classes.ClassTopic(c.ID), ContentHidden, map[string]any{"section": sid}); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]Release{"release": after})
}

// notifyReleased writes the content.released notification of one release
// (M7-T01c): one per release action, for the section or chapter released,
// when the class's students see it now (a chapter whose section is hidden
// is not seen: its section's release tells them later, once, for the whole
// section). Every active student of the class, never by (uuid.Nil: the
// sweeper). It returns the recipients for notify.Tell, emitted last.
func notifyReleased(ctx context.Context, q *dbq.Queries, org, class, section uuid.UUID, now time.Time, by uuid.UUID) ([]uuid.UUID, error) {
	x, err := q.ReleaseNotice(ctx, dbq.ReleaseNoticeParams{ClassID: class, OrgID: org, SectionID: section, Now: now})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	} else if err != nil || !x.Visible {
		return nil, err
	}
	return notify.ClassStudents(ctx, q, org, class, nil, notify.ContentReleased,
		map[string]any{"class": class, "class_title": x.ClassTitle, "section": section, "section_title": x.SectionTitle}, by)
}

// ReleaseDue is the sweeper's task: every scheduled release whose date
// passed gets its content.released, once, each in its own transaction in
// its org's scope. It returns the first error after trying every one.
func (s *Service) ReleaseDue(ctx context.Context) error {
	now := s.now()
	var due []dbq.DueReleasesRow
	if err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) (err error) {
		due, err = dbq.New(tx).DueReleases(ctx, dbq.DueReleasesParams{Now: now, Lim: dueBatch})
		return err
	}); err != nil {
		return err
	}
	var first error
	for _, d := range due {
		err := db.InTx(ctx, s.pool, db.Scope{OrgID: d.OrgID}, func(tx pgx.Tx) error {
			n, err := dbq.New(tx).MarkReleased(ctx, dbq.MarkReleasedParams{Now: &now, ClassID: d.ClassID, OrgID: d.OrgID, SectionID: d.SectionID})
			if err != nil || n == 0 {
				return err
			}
			q := dbq.New(tx)
			// Audited when it happens (M3-T19d); the scheduling was, by the professor.
			if err := audit.OrgSystem(ctx, q, d.OrgID, "class.material_released", "class", d.ClassID, map[string]any{"section": d.SectionID}); err != nil {
				return err
			}
			told, err := notifyReleased(ctx, q, d.OrgID, d.ClassID, d.SectionID, now, uuid.Nil)
			if err != nil {
				return err
			}
			if _, err := realtime.Emit(ctx, tx, classes.ClassTopic(d.ClassID), ContentReleased, map[string]any{"section": d.SectionID}); err != nil {
				return err
			}
			return notify.Tell(ctx, q, told, notify.ContentReleased)
		})
		if err != nil {
			slog.ErrorContext(ctx, "materials: release failed", "class", d.ClassID, "section", d.SectionID, "err", err)
			if first == nil {
				first = err
			}
		}
	}
	return first
}
