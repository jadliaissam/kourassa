package materials

import (
	"encoding/base64"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// The professor's Supports screen (UX6-T01s): the class's outline with each
// section's state and progress in a fixed number of queries, the students who
// finished nothing, the release notification switch, and show/hide all in
// one transaction. The class's owner only (classes.Owned / Locked).

func (s *Service) supportsRoutes(reg *authz.Registry) {
	reg.Handle("GET /app/classes/{id}/materials/overview", authz.Professor, s.run(authz.Read, s.overview))
	reg.Handle("GET /app/classes/{id}/materials/not-finished", authz.Professor, s.run(authz.Read, s.notFinished))
	reg.Handle("PUT /app/classes/{id}/materials/settings", authz.Professor, s.run(authz.Update, s.setSettings))
	reg.Handle("POST /app/classes/{id}/materials/release", authz.Professor, s.run(authz.Update, s.bulkRelease))
}

// StatsItem is an item with how many of the class's active students marked
// it done. DonePct is null when the class has no active student.
type StatsItem struct {
	ID         uuid.UUID  `json:"id"`
	Kind       string     `json:"kind"`
	Title      string     `json:"title"`
	Position   int32      `json:"position"`
	Done       int32      `json:"done"`
	DonePct    *int       `json:"done_pct"`
	LastDoneAt *time.Time `json:"last_done_at"`
}

// StatsNode is a section or chapter with its state, items and progress.
// State is the section's own setting now: visible (released, its date
// passed), scheduled (a date still ahead), after_item or hidden. Visible says
// whether the whole class sees it (a chapter needs its section); a chapter
// whose own state is visible under a section that is not is HeldBySection.
// DonePct is the share of its own items done over its items and the class's
// active students; CompletedStudents how many finished every item of it
// (null without items). For a section SubtreeCompletedStudents counts the
// students who finished every item of the section and its chapters.
type StatsNode struct {
	ID                       uuid.UUID    `json:"id"`
	Title                    string       `json:"title"`
	Position                 int32        `json:"position"`
	Release                  Release      `json:"release"`
	State                    string       `json:"state"`
	Visible                  bool         `json:"visible"`
	HeldBySection            bool         `json:"held_by_section"`
	Items                    []StatsItem  `json:"items"`
	DonePct                  *int         `json:"done_pct"`
	CompletedStudents        *int32       `json:"completed_students"`
	SubtreeCompletedStudents *int32       `json:"subtree_completed_students,omitempty"`
	Chapters                 *[]StatsNode `json:"chapters,omitempty"`
}

func pct(done, total int64) *int {
	if total <= 0 {
		return nil
	}
	p := int(math.Round(100 * float64(done) / float64(total)))
	// Never 100 unless every pair is done (999 of 1000 is 99, not 100).
	if p >= 100 && done < total {
		p = 99
	}
	return &p
}

func ownState(r Release, now time.Time) string {
	switch {
	case released(r, now):
		return "visible"
	case r.Mode == "scheduled":
		return "scheduled"
	case r.Mode == "after_item":
		return "after_item"
	}
	return "hidden"
}

func releaseOf(mode *string, opens, at *time.Time, pre *uuid.UUID, preTitle *string) Release {
	rel := Release{Mode: "hidden", OpensAt: opens, ReleasedAt: at, PrerequisiteItemID: pre, PrerequisiteTitle: preTitle}
	if mode != nil {
		rel.Mode = *mode
	}
	return rel
}

// visibleSections lists the sections and chapters the whole class sees now
// (released, its date passed, and a chapter's section too): the items "not
// finished" is about.
func visibleSections(outline []dbq.ClassOutlineRow, now time.Time) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	out := []uuid.UUID{}
	for _, x := range outline {
		if !released(releaseOf(x.Mode, x.OpensAt, x.ReleasedAt, x.PrerequisiteItemID, nil), now) {
			continue
		}
		if x.ParentID != nil && !seen[*x.ParentID] {
			continue
		}
		seen[x.ID] = true
		out = append(out, x.ID)
	}
	return out
}

// overview answers GET /app/classes/{id}/materials/overview: the class's
// course outline in reading order, each section and chapter with its
// release, state, items (kind, title, done count, last done) and progress,
// the state counts, the class progress over the sections the students see
// now, and how many active students marked nothing done. Six statements
// whatever the size of the course or the class.
func (s *Service) overview(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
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
	outline, err := q.ClassOutline(ctx, dbq.ClassOutlineParams{ClassID: c.ID, OrgID: c.OrgID, CourseID: c.CourseID, OwnerID: a.AccountID})
	if err != nil {
		return err
	}
	stats, err := q.ClassItemStats(ctx, dbq.ClassItemStatsParams{ClassID: c.ID, OrgID: c.OrgID, CourseID: c.CourseID, OwnerID: a.AccountID})
	if err != nil {
		return err
	}
	comp, err := q.ClassSectionCompletion(ctx, dbq.ClassSectionCompletionParams{ClassID: c.ID, OrgID: c.OrgID, CourseID: c.CourseID, OwnerID: a.AccountID})
	if err != nil {
		return err
	}
	idle, err := q.CountNotFinished(ctx, dbq.CountNotFinishedParams{ClassID: c.ID, OrgID: c.OrgID, CourseID: c.CourseID, OwnerID: a.AccountID, SectionIds: visibleSections(outline, s.now())})
	if err != nil {
		return err
	}
	now := s.now()
	type key struct {
		own bool
		id  uuid.UUID
	}
	completed := map[key]int32{}
	subtree := map[uuid.UUID]int32{}
	for _, x := range comp {
		if x.Scope == "own" {
			completed[key{true, x.SectionID}] = x.Completed
		} else {
			subtree[x.SectionID] = x.Completed
		}
	}
	bySection := map[uuid.UUID][]StatsItem{}
	var last *time.Time
	for _, x := range stats {
		it := StatsItem{ID: x.ID, Kind: x.Kind, Title: x.Title, Position: x.Position, Done: x.Done, DonePct: pct(int64(x.Done), int64(students))}
		if x.LastDoneAt.Unix() > 0 {
			t := x.LastDoneAt
			it.LastDoneAt = &t
			if last == nil || t.After(*last) {
				last = &t
			}
		}
		bySection[x.SectionID] = append(bySection[x.SectionID], it)
	}
	counts := map[string]int{"visible": 0, "scheduled": 0, "hidden": 0, "after_item": 0}
	var doneSum, possible, visibleItems int64
	out := []StatsNode{}
	index := map[uuid.UUID]int{}
	for _, x := range outline {
		rel := releaseOf(x.Mode, x.OpensAt, x.ReleasedAt, x.PrerequisiteItemID, x.PrerequisiteTitle)
		n := StatsNode{ID: x.ID, Title: x.Title, Position: x.Position, Release: rel, State: ownState(rel, now), Visible: released(rel, now), Items: bySection[x.ID]}
		if n.Items == nil {
			n.Items = []StatsItem{}
		}
		var parent *StatsNode
		if x.ParentID != nil {
			if i, ok := index[*x.ParentID]; ok {
				parent = &out[i]
			} else {
				continue
			}
			n.HeldBySection = n.Visible && !parent.Visible
			n.Visible = n.Visible && parent.Visible
		}
		var sum int64
		for _, it := range n.Items {
			sum += int64(it.Done)
		}
		n.DonePct = pct(sum, int64(len(n.Items))*int64(students))
		if len(n.Items) > 0 {
			v := completed[key{true, x.ID}]
			n.CompletedStudents = &v
		}
		if n.Visible {
			doneSum += sum
			possible += int64(len(n.Items)) * int64(students)
			visibleItems += int64(len(n.Items))
		}
		switch {
		case n.Visible:
			counts["visible"]++
		case n.State == "scheduled" || n.State == "after_item":
			counts[n.State]++
		default:
			counts["hidden"]++
		}
		if parent == nil {
			if v, ok := subtree[x.ID]; ok {
				n.SubtreeCompletedStudents = &v
			}
			n.Chapters = &[]StatsNode{}
			index[x.ID] = len(out)
			out = append(out, n)
		} else {
			*parent.Chapters = append(*parent.Chapters, n)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{
		"course_id":         c.CourseID,
		"students":          students,
		"notify_on_release": c.NotifyOnRelease,
		"counts":            counts,
		"progress": map[string]any{
			"percent": pct(doneSum, possible), "done": doneSum, "possible": possible, "visible_items": visibleItems, "last_activity_at": last,
		},
		"not_finished": map[string]any{"count": idle},
		"sections":     out,
	})
}

// NotFinishedPageSize is the default and the largest page of not-finished
// students.
const NotFinishedPageSize = 100

// NotFinishedStudent is an active student of the class with no visible item
// marked done (what the members list already shows: name and email).
type NotFinishedStudent struct {
	ID          uuid.UUID `json:"id"`
	AccountID   uuid.UUID `json:"account_id"`
	DisplayName string    `json:"display_name"`
	Email       string    `json:"email"`
}

// notFinished answers GET /app/classes/{id}/materials/not-finished?limit=&cursor=:
// {count, students, next}, the active students who marked no item done among
// the items the whole class sees now (the sections and chapters released, a
// chapter's section too; with none released, every active student), in name
// order, a page at a time. "Marked done": the app stores no "opened".
func (s *Service) notFinished(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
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
	qs := r.URL.Query()
	lim := NotFinishedPageSize
	if l := qs.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > NotFinishedPageSize {
			return httpx.BadRequest("bad_limit", "limit must be between 1 and 100")
		}
		lim = n
	}
	outline, err := q.ClassOutline(ctx, dbq.ClassOutlineParams{ClassID: c.ID, OrgID: c.OrgID, CourseID: c.CourseID, OwnerID: a.AccountID})
	if err != nil {
		return err
	}
	visible := visibleSections(outline, s.now())
	p := dbq.ListNotFinishedParams{ClassID: c.ID, OrgID: c.OrgID, CourseID: c.CourseID, OwnerID: a.AccountID, SectionIds: visible, Lim: int32(lim + 1)}
	if cur := qs.Get("cursor"); cur != "" {
		b, err := base64.RawURLEncoding.DecodeString(cur)
		if err != nil || len(b) < 36 {
			return httpx.BadRequest("bad_cursor", "invalid cursor")
		}
		id, err := uuid.Parse(string(b[:36]))
		if err != nil {
			return httpx.BadRequest("bad_cursor", "invalid cursor")
		}
		name := string(b[36:])
		p.AfterID, p.AfterName = &id, &name
	}
	count, err := q.CountNotFinished(ctx, dbq.CountNotFinishedParams{ClassID: c.ID, OrgID: c.OrgID, CourseID: c.CourseID, OwnerID: a.AccountID, SectionIds: visible})
	if err != nil {
		return err
	}
	rows, err := q.ListNotFinished(ctx, p)
	if err != nil {
		return err
	}
	out := struct {
		Count    int32                `json:"count"`
		Students []NotFinishedStudent `json:"students"`
		Next     string               `json:"next"`
	}{Count: count, Students: []NotFinishedStudent{}}
	for i, x := range rows {
		if i == lim {
			out.Next = base64.RawURLEncoding.EncodeToString([]byte(rows[i-1].ID.String() + rows[i-1].SortName))
			break
		}
		out.Students = append(out.Students, NotFinishedStudent{x.ID, x.AccountID, x.DisplayName, x.Email})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

// setSettings answers PUT /app/classes/{id}/materials/settings
// {notify_on_release}: whether releasing a section or chapter tells the
// class's students (default on, the existing behaviour). 200 {notify_on_release}. Audited
// class.material_settings. A read-only class refuses (409 class_read_only).
func (s *Service) setSettings(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in struct {
		NotifyOnRelease *bool `json:"notify_on_release"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.NotifyOnRelease == nil {
		return httpx.BadRequest("invalid_settings", "notify_on_release must be true or false")
	}
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Locked(ctx, q, a, cid)
	if err != nil {
		return err
	}
	if c.NotifyOnRelease != *in.NotifyOnRelease {
		if _, err := q.SetClassNotifyOnRelease(ctx, dbq.SetClassNotifyOnReleaseParams{ID: c.ID, OrgID: c.OrgID, OwnerID: a.AccountID, NotifyOnRelease: *in.NotifyOnRelease}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "class.material_settings", "class", c.ID, map[string]any{"notify_on_release": *in.NotifyOnRelease}); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]bool{"notify_on_release": *in.NotifyOnRelease})
}

type bulkNode struct {
	id      uuid.UUID
	parent  *uuid.UUID
	title   string
	before  Release
	after   Release
	inScope bool
	changed bool
	wasSeen bool // some students saw it (the whole class, or past a prerequisite)
}

// bulkRelease answers POST /app/classes/{id}/materials/release
// {mode, section_id?}: mode visible shows, hidden hides, every section and
// chapter of the class's course, or the one section (with its chapters) or
// chapter section_id, in one transaction. Showing overrides a date and a
// prerequisite; hiding a section that holds the prerequisite of a section
// outside the scope is refused (409 prerequisite_in_use). Idempotent: when
// nothing changes, nothing is written, audited or emitted. 200 {changed,
// sections}: the ids that changed. Audit class.material_bulk_release {mode,
// scope, sections}. Events: one content.released {sections} and one
// content.hidden {sections} on the class topic, and, unless the class's switch
// is off, one content.released bell per student for the whole action (named
// when one section is newly seen, else {class, class_title, sections: n}).
func (s *Service) bulkRelease(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in struct {
		Mode      string `json:"mode"`
		SectionID string `json:"section_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Mode != "visible" && in.Mode != "hidden" {
		return httpx.BadRequest("invalid_mode", "mode is visible or hidden")
	}
	var scopeID *uuid.UUID
	if in.SectionID != "" {
		id, err := uuid.Parse(in.SectionID)
		if err != nil {
			return httpx.NotFound("not_found")
		}
		scopeID = &id
	}
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Locked(ctx, q, a, cid)
	if err != nil {
		return err
	}
	outline, err := q.ClassOutline(ctx, dbq.ClassOutlineParams{ClassID: c.ID, OrgID: c.OrgID, CourseID: c.CourseID, OwnerID: a.AccountID})
	if err != nil {
		return err
	}
	now := s.now()
	nodes := make([]*bulkNode, 0, len(outline))
	byID := map[uuid.UUID]*bulkNode{}
	for _, x := range outline {
		rel := releaseOf(x.Mode, x.OpensAt, x.ReleasedAt, x.PrerequisiteItemID, nil)
		n := &bulkNode{id: x.ID, parent: x.ParentID, title: x.Title, before: rel, after: rel}
		n.wasSeen = released(rel, now) || gateOpen(rel, now)
		nodes = append(nodes, n)
		byID[x.ID] = n
	}
	if scopeID != nil {
		if _, ok := byID[*scopeID]; !ok {
			return httpx.NotFound("not_found")
		}
	}
	var scope []uuid.UUID
	for _, n := range nodes {
		n.inScope = scopeID == nil || n.id == *scopeID || (n.parent != nil && *n.parent == *scopeID)
		if n.inScope {
			scope = append(scope, n.id)
		}
	}
	if in.Mode == "hidden" {
		rows, err := q.ClassReleaseRows(ctx, dbq.ClassReleaseRowsParams{ClassID: c.ID, OrgID: c.OrgID, OwnerID: a.AccountID})
		if err != nil {
			return err
		}
		for _, x := range rows {
			if x.Mode != "after_item" || x.PrerequisiteSectionID == nil {
				continue
			}
			dep, held := byID[x.SectionID], byID[*x.PrerequisiteSectionID]
			if dep != nil && held != nil && !dep.inScope && held.inScope {
				return httpx.Conflict("prerequisite_in_use", "a section of this class opens after an item of a section to hide: change that section first")
			}
		}
	}
	var changedIDs []uuid.UUID
	if len(scope) > 0 {
		if in.Mode == "visible" {
			changedIDs, err = q.BulkShowSections(ctx, dbq.BulkShowSectionsParams{ClassID: c.ID, OrgID: c.OrgID, Now: now, UpdatedBy: a.AccountID, SectionIds: scope})
		} else {
			changedIDs, err = q.BulkHideSections(ctx, dbq.BulkHideSectionsParams{ClassID: c.ID, OrgID: c.OrgID, SectionIds: scope})
		}
		if err != nil {
			return err
		}
	}
	if changedIDs == nil {
		changedIDs = []uuid.UUID{}
	}
	if len(changedIDs) == 0 {
		return httpx.JSON(w, http.StatusOK, map[string]any{"changed": 0, "sections": changedIDs})
	}
	for _, id := range changedIDs {
		n := byID[id]
		n.changed = true
		if in.Mode == "visible" {
			n.after = Release{Mode: "visible"}
		} else {
			n.after = Release{Mode: "hidden"}
		}
	}
	scopeMeta := any("class")
	if scopeID != nil {
		scopeMeta = *scopeID
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "class.material_bulk_release", "class", c.ID, map[string]any{"mode": in.Mode, "scope": scopeMeta, "sections": changedIDs}); err != nil {
		return err
	}
	// Events, last: the class topic, then the bells.
	var released_, hidden []uuid.UUID
	newly := map[uuid.UUID]bool{}
	for _, n := range nodes {
		if !n.changed {
			continue
		}
		// New to the class: not released before, or released but not yet
		// sent (a due date the sweeper has not stamped), as a single release.
		if in.Mode == "visible" && (!released(n.before, now) || n.before.ReleasedAt == nil) {
			released_ = append(released_, n.id)
			newly[n.id] = true
		}
		if in.Mode == "hidden" && n.wasSeen {
			hidden = append(hidden, n.id)
		}
	}
	if len(released_) > 0 {
		if _, err := realtime.Emit(ctx, tx, classes.ClassTopic(c.ID), ContentReleased, map[string]any{"sections": released_}); err != nil {
			return err
		}
	}
	if len(hidden) > 0 {
		if _, err := realtime.Emit(ctx, tx, classes.ClassTopic(c.ID), ContentHidden, map[string]any{"sections": hidden}); err != nil {
			return err
		}
	}
	if len(released_) > 0 && c.NotifyOnRelease {
		// One bell per recipient for the whole action (a fixed number of
		// statements however many sections): named when one section is
		// newly seen, else "new content" with how many.
		var told []*bulkNode
		for _, n := range nodes {
			if !newly[n.id] {
				continue
			}
			if n.parent != nil {
				// A chapter is told apart only when its section is seen
				// already; one released with its section is not.
				if newly[*n.parent] {
					continue
				}
				if p := byID[*n.parent]; p == nil || !released(p.after, now) {
					continue
				}
			}
			told = append(told, n)
		}
		if len(told) > 0 {
			payload := map[string]any{"class": c.ID, "class_title": c.Title}
			if len(told) == 1 {
				payload["section"], payload["section_title"] = told[0].id, told[0].title
			} else {
				payload["sections"] = len(told)
			}
			to, err := notify.ClassStudents(ctx, q, c.OrgID, c.ID, nil, notify.ContentReleased, payload, a.AccountID)
			if err != nil {
				return err
			}
			if err := notify.Tell(ctx, q, to, notify.ContentReleased); err != nil {
				return err
			}
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"changed": len(changedIDs), "sections": changedIDs})
}
