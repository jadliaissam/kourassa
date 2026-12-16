package presentations

// The professor's routes: a class's presentations under
// /app/classes/{id}/presentations, the class owned by the caller in the
// active org (404 otherwise); writes lock the class (classes.Locked: 409
// class_read_only when archived, its org archived or its owner inactive),
// then the presentation.

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
)

// owned loads the caller's class of the path for a read.
func owned(r *http.Request, a auth.Actor, q *dbq.Queries) (dbq.Class, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return dbq.Class{}, err
	}
	return classes.Owned(r.Context(), q, a, id)
}

// locked loads the caller's class of the path for a write, then the
// presentation of the path, both locked until the commit.
func locked(r *http.Request, a auth.Actor, q *dbq.Queries) (dbq.Class, dbq.LockPresentationRow, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return dbq.Class{}, dbq.LockPresentationRow{}, err
	}
	c, err := classes.Locked(r.Context(), q, a, id)
	if err != nil {
		return c, dbq.LockPresentationRow{}, err
	}
	pid, err := pathID(r, "pid")
	if err != nil {
		return c, dbq.LockPresentationRow{}, err
	}
	p, err := q.LockPresentation(r.Context(), dbq.LockPresentationParams{ID: pid, ClassID: c.ID, OrgID: c.OrgID})
	return c, p, noRows(err)
}

// answer writes the professor's view of one presentation.
func answer(w http.ResponseWriter, r *http.Request, q *dbq.Queries, c dbq.Class, id uuid.UUID, status int) error {
	ctx := r.Context()
	x, err := q.ListPresentations(ctx, dbq.ListPresentationsParams{ClassID: c.ID, OrgID: c.OrgID, ID: &id})
	if err != nil {
		return err
	}
	if len(x) == 0 {
		return httpx.NotFound("not_found")
	}
	out, err := build(ctx, q, c.OrgID, c.ID, []row{fromList(x[0])}, viewer{})
	if err != nil {
		return err
	}
	return httpx.JSON(w, status, map[string]Presentation{"presentation": out[0]})
}

// list answers GET /app/classes/{id}/presentations: {presentations}, by
// date (undated last), then creation.
func (s *Service) list(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, err := owned(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	xs, err := q.ListPresentations(ctx, dbq.ListPresentationsParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	rows := make([]row, 0, len(xs))
	for _, x := range xs {
		rows = append(rows, fromList(x))
	}
	out, err := build(ctx, q, c.OrgID, c.ID, rows, viewer{})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string][]Presentation{"presentations": out})
}

// get answers GET /app/classes/{id}/presentations/{pid}: {presentation}.
func (s *Service) get(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, err := owned(r, a, q)
	if err != nil {
		return err
	}
	pid, err := pathID(r, "pid")
	if err != nil {
		return err
	}
	return answer(w, r, q, c, pid, http.StatusOK)
}

// create answers POST /app/classes/{id}/presentations: 201 {presentation},
// status in_progress, no group, no category; 409 too_many_presentations
// past MaxPresentations. Audited presentation.created.
func (s *Service) create(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in input
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := classes.Locked(ctx, q, a, cid)
	if err != nil {
		return err
	}
	f, err := in.check(ctx, q, c.OrgID)
	if err != nil {
		return err
	}
	n, err := q.CountPresentations(ctx, dbq.CountPresentationsParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if n >= MaxPresentations {
		return httpx.Conflict("too_many_presentations", "at most 200 presentations per class")
	}
	id := db.NewID()
	if err := q.CreatePresentation(ctx, dbq.CreatePresentationParams{ID: id, OrgID: c.OrgID, ClassID: c.ID, Title: f.title, Description: f.description,
		ScheduledAt: f.scheduledAt, DurationMinutes: f.duration, Room: f.room}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "presentation.created", "presentation", id, map[string]any{"class": c.ID}); err != nil {
		return err
	}
	return answer(w, r, q, c, id, http.StatusCreated)
}

// update answers PUT /app/classes/{id}/presentations/{pid} (create's body,
// every field replaced): {presentation}. Audited presentation.updated.
func (s *Service) update(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in input
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	c, p, err := locked(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	f, err := in.check(ctx, q, c.OrgID)
	if err != nil {
		return err
	}
	if err := q.UpdatePresentation(ctx, dbq.UpdatePresentationParams{Title: f.title, Description: f.description, ScheduledAt: f.scheduledAt,
		DurationMinutes: f.duration, Room: f.room, ID: p.ID, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "presentation.updated", "presentation", p.ID, map[string]any{"class": c.ID}); err != nil {
		return err
	}
	return answer(w, r, q, c, p.ID, http.StatusOK)
}

// delete answers DELETE /app/classes/{id}/presentations/{pid}: 204; the
// group, categories, marks and resources go with it (their files with the
// unreferenced-file cleanup). Its gradebook column goes too when nothing
// else feeds it, unless it holds overrides or has a rattrapage: it then
// stays as an ordinary manual column. Audited presentation.deleted.
func (s *Service) delete(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, p, err := locked(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if _, err := q.DeletePresentation(ctx, dbq.DeletePresentationParams{ID: p.ID, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
		return err
	}
	if p.AssessmentID != nil {
		if err := release(ctx, q, c, *p.AssessmentID, true); err != nil {
			return err
		}
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "presentation.deleted", "presentation", p.ID, map[string]any{"class": c.ID}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// dedupe keeps each id once, in order.
func dedupe(ids []uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// tell writes kind for the active members among members (active accounts)
// and returns the recipients.
func tell(ctx context.Context, q *dbq.Queries, a auth.Actor, c dbq.Class, members []uuid.UUID, kind string, payload map[string]any) ([]uuid.UUID, error) {
	if len(members) == 0 {
		return nil, nil
	}
	accounts, err := q.NotifiableMembers(ctx, dbq.NotifiableMembersParams{ClassID: c.ID, OrgID: c.OrgID, MemberIds: members})
	if err != nil {
		return nil, err
	}
	return notify.Accounts(ctx, q, c.OrgID, &c.ID, accounts, kind, payload, a.AccountID)
}

// setAssignees answers PUT /app/classes/{id}/presentations/{pid}/assignees
// {member_ids}: the group replaced, {presentation}. A new member must be
// an active student of the class (400 unknown_member, nothing written); a
// member already in the group stays even if no longer active; at most
// MaxAssignees (400 invalid_assignees). Unassigning drops the member's
// marks. The added and the removed active students are notified. Audited
// presentation.assignees_changed {added, removed} (member ids).
func (s *Service) setAssignees(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		MemberIDs []uuid.UUID `json:"member_ids"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	want := dedupe(in.MemberIDs)
	if len(want) > MaxAssignees {
		return httpx.BadRequest("invalid_assignees", "at most 20 students per presentation")
	}
	c, p, err := locked(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	cur, err := q.PresentationAssignees(ctx, dbq.PresentationAssigneesParams{Ids: []uuid.UUID{p.ID}, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	have := map[uuid.UUID]bool{}
	for _, x := range cur {
		have[x.MemberID] = true
	}
	var added, removed []uuid.UUID
	for _, id := range want {
		if !have[id] {
			added = append(added, id)
		}
	}
	for _, x := range cur {
		if !slices.Contains(want, x.MemberID) {
			removed = append(removed, x.MemberID)
		}
	}
	if len(added) > 0 {
		n, err := q.AddPresentationAssignees(ctx, dbq.AddPresentationAssigneesParams{PresentationID: p.ID, ClassID: c.ID, OrgID: c.OrgID, MemberIds: added})
		if err != nil {
			return err
		}
		if n != int64(len(added)) {
			return httpx.BadRequest("unknown_member", "member_ids: active students of this class")
		}
	}
	if len(removed) > 0 {
		if _, err := q.RemovePresentationAssignees(ctx, dbq.RemovePresentationAssigneesParams{PresentationID: p.ID, ClassID: c.ID, OrgID: c.OrgID, MemberIds: removed}); err != nil {
			return err
		}
	}
	if len(added)+len(removed) > 0 {
		if err := audit.Org(ctx, q, a, c.OrgID, "presentation.assignees_changed", "presentation", p.ID,
			map[string]any{"added": orEmpty(added), "removed": orEmpty(removed)}); err != nil {
			return err
		}
	}
	payload := notice(c.ID, c.Title, p.ID, p.Title)
	toAdded, err := tell(ctx, q, a, c, added, notify.PresentationAssigned, payload)
	if err != nil {
		return err
	}
	toRemoved, err := tell(ctx, q, a, c, removed, notify.PresentationUnassigned, payload)
	if err != nil {
		return err
	}
	// One realtime event per recipient, last, in one sorted pass (the
	// topics stay locked until the commit). Its kind is informational: the
	// web reads only its prefix, presentation. for both.
	if all := append(toAdded, toRemoved...); len(all) > 0 {
		kind := notify.PresentationAssigned
		if len(toAdded) == 0 {
			kind = notify.PresentationUnassigned
		}
		slices.SortFunc(all, func(x, y uuid.UUID) int { return strings.Compare(x.String(), y.String()) })
		if err := notify.Tell(ctx, q, slices.Compact(all), kind); err != nil {
			return err
		}
	}
	return answer(w, r, q, c, p.ID, http.StatusOK)
}

func orEmpty(ids []uuid.UUID) []uuid.UUID {
	if ids == nil {
		return []uuid.UUID{}
	}
	return ids
}

// categoryInput is one category of a replace: an existing one (id) or a
// new one (id null).
type categoryInput struct {
	ID        *uuid.UUID `json:"id"`
	Name      string     `json:"name"`
	MaxPoints float64    `json:"max_points"`
}

// setCategories answers PUT /app/classes/{id}/presentations/{pid}/categories
// {categories: [{id, name, max_points}]}: the list replaced in its order,
// {presentation}. A name of 1 to 100 characters on one line, unique
// (case aside); max_points above 0, at most 1,000, two decimals; at most
// MaxCategories; an id must be one of the presentation's (400
// invalid_categories). A category left out goes with its marks; a maximum
// under a mark already given is 409 marks_above_max (nothing written).
// Audited presentation.categories_changed {count}.
func (s *Service) setCategories(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		Categories []categoryInput `json:"categories"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	bad := func(msg string) error { return httpx.BadRequest("invalid_categories", msg) }
	if len(in.Categories) > MaxCategories {
		return bad("at most 20 categories")
	}
	names := map[string]bool{}
	for i := range in.Categories {
		x := &in.Categories[i]
		name, ok := oneLine(x.Name, maxCategoryName)
		if !ok {
			return bad("name: 1 to 100 characters on one line")
		}
		if key := strings.ToLower(name); names[key] {
			return bad("name: each category once")
		} else {
			names[key] = true
		}
		x.Name = name
		if !(x.MaxPoints > 0) || x.MaxPoints > maxPoints || !twoDecimals(x.MaxPoints) {
			return bad("max_points: above 0, at most 1000, two decimals")
		}
	}
	c, p, err := locked(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	cur, err := q.PresentationCategories(ctx, dbq.PresentationCategoriesParams{Ids: []uuid.UUID{p.ID}, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	known := map[uuid.UUID]bool{}
	for _, x := range cur {
		known[x.ID] = true
	}
	keep := []uuid.UUID{}
	for _, x := range in.Categories {
		if x.ID != nil {
			if !known[*x.ID] || slices.Contains(keep, *x.ID) {
				return bad("id: one of this presentation's categories, once, or null for a new one")
			}
			keep = append(keep, *x.ID)
		}
	}
	if err := q.DeletePresentationCategoriesExcept(ctx, dbq.DeletePresentationCategoriesExceptParams{PresentationID: p.ID, OrgID: c.OrgID, Keep: keep}); err != nil {
		return err
	}
	for i, x := range in.Categories {
		pos := int16(i)
		max := round2(x.MaxPoints)
		if x.ID != nil {
			if _, err := q.UpdatePresentationCategory(ctx, dbq.UpdatePresentationCategoryParams{Name: x.Name, MaxPoints: max, Position: pos, ID: *x.ID,
				PresentationID: p.ID, OrgID: c.OrgID}); err != nil {
				return err
			}
			continue
		}
		if err := q.CreatePresentationCategory(ctx, dbq.CreatePresentationCategoryParams{ID: db.NewID(), PresentationID: p.ID, OrgID: c.OrgID, ClassID: c.ID,
			Name: x.Name, MaxPoints: max, Position: pos}); err != nil {
			return err
		}
	}
	above, err := q.PresentationMarksAboveMax(ctx, dbq.PresentationMarksAboveMaxParams{PresentationID: p.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if above > 0 {
		return httpx.Conflict("marks_above_max", "a maximum is under a mark already given")
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "presentation.categories_changed", "presentation", p.ID, map[string]any{"count": len(in.Categories)}); err != nil {
		return err
	}
	return answer(w, r, q, c, p.ID, http.StatusOK)
}

// markInput is one cell of the marks grid (value null: cleared).
type markInput struct {
	MemberID   uuid.UUID `json:"member_id"`
	CategoryID uuid.UUID `json:"category_id"`
	Value      *float64  `json:"value"`
}

// setMarks answers PUT /app/classes/{id}/presentations/{pid}/marks
// {marks: [{member_id, category_id, value}]}: each cell set (or cleared
// with null), {presentation}. The member assigned to the presentation, the
// category its own, the value 0 to the category's maximum with two decimals
// (400 invalid_marks, nothing written); at most one cell per member and
// category, MaxAssignees×MaxCategories cells. Published marks change for
// the students at once (no new notification). Audited
// presentation.marks_changed {count} (never a value).
func (s *Service) setMarks(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		Marks []markInput `json:"marks"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	bad := func(msg string) error { return httpx.BadRequest("invalid_marks", msg) }
	if len(in.Marks) > MaxAssignees*MaxCategories {
		return bad("at most 400 cells")
	}
	c, p, err := locked(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	ids := []uuid.UUID{p.ID}
	cats, err := q.PresentationCategories(ctx, dbq.PresentationCategoriesParams{Ids: ids, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	maxOf := map[uuid.UUID]float64{}
	for _, x := range cats {
		maxOf[x.ID] = x.MaxPoints
	}
	as, err := q.PresentationAssignees(ctx, dbq.PresentationAssigneesParams{Ids: ids, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	assigned := map[uuid.UUID]bool{}
	for _, x := range as {
		assigned[x.MemberID] = true
	}
	seen := map[[2]uuid.UUID]bool{}
	for _, m := range in.Marks {
		max, ok := maxOf[m.CategoryID]
		switch {
		case !ok:
			return bad("category_id: one of this presentation's categories")
		case !assigned[m.MemberID]:
			return bad("member_id: a student assigned to this presentation")
		case seen[[2]uuid.UUID{m.MemberID, m.CategoryID}]:
			return bad("each member and category once")
		case m.Value != nil && (*m.Value < 0 || *m.Value > max || !twoDecimals(*m.Value)):
			return bad("value: 0 to the category's maximum, two decimals, or null")
		}
		seen[[2]uuid.UUID{m.MemberID, m.CategoryID}] = true
	}
	for _, m := range in.Marks {
		if m.Value == nil {
			if _, err := q.ClearPresentationMark(ctx, dbq.ClearPresentationMarkParams{CategoryID: m.CategoryID, MemberID: m.MemberID, PresentationID: p.ID, OrgID: c.OrgID}); err != nil {
				return err
			}
			continue
		}
		n, err := q.SetPresentationMark(ctx, dbq.SetPresentationMarkParams{Value: round2(*m.Value), MemberID: m.MemberID, CategoryID: m.CategoryID,
			PresentationID: p.ID, OrgID: c.OrgID})
		if err != nil {
			return err
		}
		if n != 1 {
			return bad("a mark could not be set")
		}
	}
	if len(in.Marks) > 0 {
		if err := audit.Org(ctx, q, a, c.OrgID, "presentation.marks_changed", "presentation", p.ID, map[string]any{"count": len(in.Marks)}); err != nil {
			return err
		}
	}
	return answer(w, r, q, c, p.ID, http.StatusOK)
}

// publish answers POST /app/classes/{id}/presentations/{pid}/marks/publish
// (the assigned students see their marks and total from now on; each
// active one is notified once per publication) and DELETE … (hidden again,
// no notification): {presentation}. Publishing what is published, or
// hiding what is hidden, changes nothing. Audited
// presentation.marks_published, presentation.marks_unpublished.
func (s *Service) publish(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, p, err := locked(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	on := r.Method == http.MethodPost
	if on == (p.MarksPublishedAt != nil) {
		return answer(w, r, q, c, p.ID, http.StatusOK)
	}
	var at = s.now()
	params := dbq.SetPresentationMarksPublishedParams{ID: p.ID, ClassID: c.ID, OrgID: c.OrgID}
	action := "presentation.marks_unpublished"
	if on {
		params.PublishedAt, action = &at, "presentation.marks_published"
	}
	if err := q.SetPresentationMarksPublished(ctx, params); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, action, "presentation", p.ID, nil); err != nil {
		return err
	}
	if on {
		as, err := q.PresentationAssignees(ctx, dbq.PresentationAssigneesParams{Ids: []uuid.UUID{p.ID}, ClassID: c.ID, OrgID: c.OrgID})
		if err != nil {
			return err
		}
		members := make([]uuid.UUID, 0, len(as))
		for _, x := range as {
			members = append(members, x.MemberID)
		}
		told, err := tell(ctx, q, a, c, members, notify.PresentationMarksPublished, notice(c.ID, c.Title, p.ID, p.Title))
		if err != nil {
			return err
		}
		if err := notify.Tell(ctx, q, told, notify.PresentationMarksPublished); err != nil {
			return err
		}
	}
	return answer(w, r, q, c, p.ID, http.StatusOK)
}

// setStatus answers PUT /app/classes/{id}/presentations/{pid}/status
// {status, motif}: the professor sets any status, or resets one to
// in_progress; {presentation}. The same status and motif change nothing.
// A change clears a reopening of the uploads. Audited
// presentation.status_changed {from, to, by: "professor"} (never the
// motif).
func (s *Service) setStatus(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in statusInput
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	status, motif, err := in.check()
	if err != nil {
		return err
	}
	c, p, err := locked(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if status != p.Status || !sameMotif(motif, p.StatusMotif) {
		if err := q.SetPresentationStatus(ctx, dbq.SetPresentationStatusParams{Status: status, Motif: motif, ID: p.ID, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "presentation.status_changed", "presentation", p.ID,
			map[string]any{"from": p.Status, "to": status, "by": "professor"}); err != nil {
			return err
		}
	}
	return answer(w, r, q, c, p.ID, http.StatusOK)
}

// setUploads answers PUT /app/classes/{id}/presentations/{pid}/uploads
// {reopened}: the professor reopens (or closes again) the students'
// uploads of a presentation whose status is done, cancelled or excused;
// {presentation}. Audited presentation.uploads_reopened {reopened}.
func (s *Service) setUploads(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		Reopened bool `json:"reopened"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	c, p, err := locked(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if in.Reopened != p.UploadsReopened {
		if err := q.SetPresentationUploadsReopened(ctx, dbq.SetPresentationUploadsReopenedParams{Reopened: in.Reopened, ID: p.ID, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "presentation.uploads_reopened", "presentation", p.ID, map[string]any{"reopened": in.Reopened}); err != nil {
			return err
		}
	}
	return answer(w, r, q, c, p.ID, http.StatusOK)
}

// addResource answers POST /app/classes/{id}/presentations/{pid}/resources
// {file_id}: the professor attaches a file they signed with purpose
// presentation_resource and sent (whatever the status); 201
// {presentation}. Audited presentation.resource_added {resource, file}.
func (s *Service) addResource(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Create); err != nil {
		return err
	}
	var in fileInput
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	ctx := r.Context()
	f, err := s.ownFile(ctx, a, in.FileID)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		c, p, err := locked(r, a, q)
		if err != nil {
			return err
		}
		id, err := attach(ctx, q, c.OrgID, c.ID, p.ID, nil, f)
		if err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "presentation.resource_added", "presentation", p.ID, map[string]any{"resource": id, "file": f.ID}); err != nil {
			return err
		}
		return answer(w, r, q, c, p.ID, http.StatusCreated)
	})
}

// download answers GET /app/classes/{id}/presentations/{pid}/resources/{rid}:
// a 302 to the file's signed URL.
func (s *Service) download(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, err := owned(r, a, q)
	if err != nil {
		return err
	}
	pid, err := pathID(r, "pid")
	if err != nil {
		return err
	}
	rid, err := pathID(r, "rid")
	if err != nil {
		return err
	}
	res, err := q.PresentationResource(r.Context(), dbq.PresentationResourceParams{ID: rid, PresentationID: pid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	return s.redirect(w, r, q, c.OrgID, res.FileID)
}

// removeResource answers DELETE
// /app/classes/{id}/presentations/{pid}/resources/{rid}: the professor
// removes any resource (whatever the status), 204; the file goes with the
// unreferenced-file cleanup. Audited presentation.resource_removed
// {resource, file}.
func (s *Service) removeResource(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, p, err := locked(r, a, q)
	if err != nil {
		return err
	}
	rid, err := pathID(r, "rid")
	if err != nil {
		return err
	}
	return remove(w, r, a, q, c.OrgID, c.ID, p.ID, rid, nil)
}

// remove deletes resource rid of presentation pid: 404 when it is not one
// of its resources; 403 not_uploader when member is set (a student) and is
// not its uploader.
func remove(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, org, class, pid, rid uuid.UUID, member *uuid.UUID) error {
	ctx := r.Context()
	res, err := q.PresentationResource(ctx, dbq.PresentationResourceParams{ID: rid, PresentationID: pid, ClassID: class, OrgID: org})
	if err != nil {
		return noRows(err)
	}
	if member != nil && (res.MemberID == nil || *res.MemberID != *member) {
		return httpx.Forbidden("not_uploader")
	}
	if _, err := q.DeletePresentationResource(ctx, dbq.DeletePresentationResourceParams{ID: rid, PresentationID: pid, OrgID: org}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, org, "presentation.resource_removed", "presentation", pid, map[string]any{"resource": rid, "file": res.FileID}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
