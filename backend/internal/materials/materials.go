// Package materials serves the class release settings (M2-T06): for each
// section and chapter of a class's course, hidden (no row, the default),
// visible now, or opening on a date in the org's time zone. A chapter
// appears only while its section does too; app_section_visible is the one
// rule student reads go through. content.released goes out on the class
// topic at once, or from the sweeper when a date passes. M10-T06a adds
// after_item: a section opens per student once they mark a prerequisite
// item done (content.released then on that student's own topic). Spec:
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
	s.supportsRoutes(reg)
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
//
// after_item (M10-T06a) opens per student: once the student marked the
// prerequisite item done, and not before opens_at when set. Visible (the
// class-wide answer) is then false; released_at says when its date passed
// (at once without a date).
type Release struct {
	Mode               string     `json:"mode"`
	OpensAt            *time.Time `json:"opens_at"`
	ReleasedAt         *time.Time `json:"released_at"`
	PrerequisiteItemID *uuid.UUID `json:"prerequisite_item_id"`
	PrerequisiteTitle  *string    `json:"prerequisite_title,omitempty"`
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

// released says whether the whole class sees the section's own setting now
// (an after_item one never: it opens per student).
func released(r Release, now time.Time) bool {
	return r.Mode == "visible" || (r.Mode == "scheduled" && r.OpensAt != nil && !r.OpensAt.After(now))
}

// gateOpen says whether an after_item release's date (if any) has passed.
func gateOpen(r Release, now time.Time) bool {
	return r.Mode == "after_item" && (r.OpensAt == nil || !r.OpensAt.After(now))
}

// classWide says whether a release row opens the section to the whole class
// at some point (visible or scheduled): a prerequisite's section must.
func classWide(mode string) bool { return mode == "visible" || mode == "scheduled" }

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
		rel := Release{Mode: "hidden", OpensAt: x.OpensAt, ReleasedAt: x.ReleasedAt, PrerequisiteItemID: x.PrerequisiteItemID, PrerequisiteTitle: x.PrerequisiteTitle}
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

// set answers PUT /app/classes/{id}/materials/{sid} {mode, opens_at?,
// prerequisite_item_id?}: mode hidden (the row goes), visible (now),
// scheduled with opens_at a local date and time in the org's zone
// ("YYYY-MM-DDTHH:MM"; one already past releases at once), or after_item
// (M10-T06a) with prerequisite_item_id, an item of an earlier section whose
// section is released to the whole class, and an optional opens_at ("not
// before"). A release that makes the section visible now emits
// content.released on the class topic; hiding one the students saw emits
// content.hidden. An after_item release tells, on their own topics, the
// students it opens for now, and a change away from what some students saw
// emits content.hidden on the class topic (a refetch shows each the truth).
// A section holding a prerequisite cannot be hidden or put behind a
// prerequisite itself (409 prerequisite_in_use). Audited. A read-only class
// refuses (409 class_read_only). 200 {release}.
func (s *Service) set(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in struct {
		Mode         string `json:"mode"`
		OpensAt      string `json:"opens_at"`
		Prerequisite string `json:"prerequisite_item_id"`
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
		before = Release{Mode: old.Mode, OpensAt: old.OpensAt, ReleasedAt: old.ReleasedAt, PrerequisiteItemID: old.PrerequisiteItemID}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	localTime := func(v string) (*time.Time, error) {
		org, err := q.GetOrg(ctx, c.OrgID)
		if err != nil {
			return nil, err
		}
		loc, err := time.LoadLocation(org.Timezone)
		if err != nil {
			return nil, err
		}
		t, err := time.ParseInLocation(localLayout, v, loc)
		if err != nil {
			return nil, httpx.BadRequest("invalid_opens_at", "opens_at must be a local date and time, YYYY-MM-DDTHH:MM")
		}
		return &t, nil
	}
	after := Release{Mode: in.Mode}
	switch in.Mode {
	case "hidden", "visible", "scheduled", "after_item":
	default:
		return httpx.BadRequest("invalid_mode", "mode is hidden, visible, scheduled or after_item")
	}
	// A section holding a prerequisite stays released to the whole class.
	if !classWide(in.Mode) {
		deps, err := q.DependentReleases(ctx, dbq.DependentReleasesParams{ClassID: c.ID, OrgID: c.OrgID, SectionID: sid, OwnerID: a.AccountID})
		if err != nil {
			return err
		}
		if len(deps) > 0 {
			return httpx.Conflict("prerequisite_in_use", "a section of this class opens after an item of this section: change that section first")
		}
	}
	switch in.Mode {
	case "hidden":
		if _, err := q.DeleteRelease(ctx, dbq.DeleteReleaseParams{ClassID: c.ID, OrgID: c.OrgID, SectionID: sid}); err != nil {
			return err
		}
	case "visible", "scheduled":
		var opens *time.Time
		if in.Mode == "scheduled" {
			if opens, err = localTime(in.OpensAt); err != nil {
				return err
			}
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
	case "after_item":
		item, err := s.prerequisite(r, q, c, a.AccountID, sid, in.Prerequisite)
		if err != nil {
			return err
		}
		if in.OpensAt != "" {
			if after.OpensAt, err = localTime(in.OpensAt); err != nil {
				return err
			}
		}
		after.PrerequisiteItemID = &item
		// released_at: when the date passed (at once without one); the
		// sweeper stamps a later one and tells the students then.
		var at *time.Time
		if gateOpen(after, now) {
			at = &now
			if gateOpen(before, now) && before.ReleasedAt != nil {
				at = before.ReleasedAt
			}
		}
		row, err := q.UpsertRelease(ctx, dbq.UpsertReleaseParams{ClassID: c.ID, OrgID: c.OrgID, SectionID: sid, Mode: in.Mode, OpensAt: after.OpensAt, ReleasedAt: at, PrerequisiteItemID: &item, UpdatedBy: a.AccountID})
		if err != nil {
			return err
		}
		after.ReleasedAt = row.ReleasedAt
	}
	detail := map[string]any{"section": sid, "mode": in.Mode}
	if after.PrerequisiteItemID != nil {
		detail["prerequisite"] = *after.PrerequisiteItemID
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "class.material_release", "class", c.ID, detail); err != nil {
		return err
	}
	// Last: the topic stays locked until the commit (realtime.Emit).
	// A scheduled one already due but not yet sent by the sweeper counts as
	// not sent: this change sends it (it stamps released_at, so the sweeper
	// will not).
	was, is := released(before, now), released(after, now)
	// The same prerequisite, its date passed or not as before: nobody's view
	// changes.
	same := before.Mode == "after_item" && after.Mode == "after_item" && *before.PrerequisiteItemID == *after.PrerequisiteItemID &&
		gateOpen(before, now) == gateOpen(after, now)
	switch {
	case same:
	case is && (!was || before.ReleasedAt == nil):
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
	case !is:
		// Some students saw it (all of them, or those past the old
		// prerequisite): the class refetches.
		if was || gateOpen(before, now) {
			if _, err := realtime.Emit(ctx, tx, classes.ClassTopic(c.ID), ContentHidden, map[string]any{"section": sid}); err != nil {
				return err
			}
		}
		// Those who marked the prerequisite done see it now.
		if gateOpen(after, now) {
			if err := emitUnlocked(ctx, q, c.OrgID, c.ID, sid, now); err != nil {
				return err
			}
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]Release{"release": after})
}

// emitUnlocked emits content.released {class, section} on the user: topic of each
// active student of the class who sees the section now (an after_item one:
// never on the class topic, which every student reads).
func emitUnlocked(ctx context.Context, q *dbq.Queries, org, class, section uuid.UUID, now time.Time) error {
	accounts, err := q.MembersSeeing(ctx, dbq.MembersSeeingParams{ClassID: class, OrgID: org, SectionID: section, Now: now})
	if err != nil {
		return err
	}
	topics := make([]string, 0, len(accounts))
	for _, id := range accounts {
		topics = append(topics, realtime.UserTopic(id))
	}
	return realtime.EmitEach(ctx, q, topics, ContentReleased, map[string]any{"class": class, "section": section})
}

// prerequisite checks an after_item release's prerequisite_item_id: an item
// of the class's course (400 invalid_prerequisite), in a section that comes
// before the released one in reading order (400 prerequisite_not_earlier),
// whose section, and its parent for a chapter, is released to the whole
// class, visible or scheduled (409 prerequisite_hidden: hidden, or itself
// behind a prerequisite, it could never be done, or would chain).
func (s *Service) prerequisite(r *http.Request, q *dbq.Queries, c dbq.Class, owner, section uuid.UUID, raw string) (uuid.UUID, error) {
	ctx := r.Context()
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, httpx.BadRequest("invalid_prerequisite", "prerequisite_item_id must be an item of this course")
	}
	it, err := q.PrerequisiteItem(ctx, dbq.PrerequisiteItemParams{SectionID: section, ItemID: id, CourseID: c.CourseID, OwnerID: owner})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, httpx.BadRequest("invalid_prerequisite", "prerequisite_item_id must be an item of this course")
	} else if err != nil {
		return uuid.Nil, err
	}
	if !it.Earlier {
		return uuid.Nil, httpx.BadRequest("prerequisite_not_earlier", "the prerequisite must be an item of an earlier section")
	}
	for _, sec := range []*uuid.UUID{&it.SectionID, it.ParentID} {
		if sec == nil {
			continue
		}
		rel, err := q.GetRelease(ctx, dbq.GetReleaseParams{ClassID: c.ID, OrgID: c.OrgID, SectionID: *sec})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !classWide(rel.Mode)) {
			return uuid.Nil, httpx.Conflict("prerequisite_hidden", "the prerequisite's section must be released to the whole class (visible or on a date)")
		} else if err != nil {
			return uuid.Nil, err
		}
	}
	return id, nil
}

// notifyReleased writes the content.released notification of one release
// (M7-T01c): one per release action, for the section or chapter released,
// when the class's students see it now (a chapter whose section is hidden
// is not seen: its section's release tells them later, once, for the whole
// section). Every active student of the class, never by (uuid.Nil: the
// sweeper). Unless the class's notify_on_release switch is off (UX6-T01s; default on).
// It returns the recipients for notify.Tell, emitted last.
func notifyReleased(ctx context.Context, q *dbq.Queries, org, class, section uuid.UUID, now time.Time, by uuid.UUID) ([]uuid.UUID, error) {
	// The class's switch (UX6-T01s, default on: the bell always went out): a
	// release tells nobody once the professor turned it off.
	if on, err := q.ClassNotifyOnRelease(ctx, dbq.ClassNotifyOnReleaseParams{ID: class, OrgID: org}); err != nil || !on {
		return nil, err
	}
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
	if err := s.releaseDueAfterItem(ctx, now); err != nil && first == nil {
		first = err
	}
	return first
}

// releaseDueAfterItem is the sweeper's part for after_item releases whose
// "not before" date passed (M10-T06a): stamped once, audited, and each
// student who already marked the prerequisite done gets content.released on
// their own topic. No bell: the class as a whole sees nothing new.
func (s *Service) releaseDueAfterItem(ctx context.Context, now time.Time) error {
	var due []dbq.DueAfterItemReleasesRow
	if err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) (err error) {
		due, err = dbq.New(tx).DueAfterItemReleases(ctx, dbq.DueAfterItemReleasesParams{Now: now, Lim: dueBatch})
		return err
	}); err != nil {
		return err
	}
	var first error
	for _, d := range due {
		err := db.InTx(ctx, s.pool, db.Scope{OrgID: d.OrgID}, func(tx pgx.Tx) error {
			q := dbq.New(tx)
			n, err := q.MarkAfterItemReleased(ctx, dbq.MarkAfterItemReleasedParams{Now: &now, ClassID: d.ClassID, OrgID: d.OrgID, SectionID: d.SectionID})
			if err != nil || n == 0 {
				return err
			}
			if err := audit.OrgSystem(ctx, q, d.OrgID, "class.material_released", "class", d.ClassID, map[string]any{"section": d.SectionID, "mode": "after_item"}); err != nil {
				return err
			}
			return emitUnlocked(ctx, q, d.OrgID, d.ClassID, d.SectionID, now)
		})
		if err != nil {
			slog.ErrorContext(ctx, "materials: after-item release failed", "class", d.ClassID, "section", d.SectionID, "err", err)
			if first == nil {
				first = err
			}
		}
	}
	return first
}
