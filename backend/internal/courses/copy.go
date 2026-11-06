package courses

import (
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Bounds of one copy (M2-T09): the work a request does stays small.
const (
	MaxCopySections = 100     // sections and chapters created by one copy
	MaxCopyItems    = 1000    // items created by one copy
	MaxCopyBytes    = 5 << 20 // bytes of page text copied by one copy
)

// CopyLimits bounds one copy; DefaultCopyLimits in production.
type CopyLimits struct {
	Sections, Items, Bytes int
}

// DefaultCopyLimits are the production bounds.
var DefaultCopyLimits = CopyLimits{Sections: MaxCopySections, Items: MaxCopyItems, Bytes: MaxCopyBytes}

// WithCopyLimits sets the bounds of one copy (tests lower them).
func (s *Service) WithCopyLimits(l CopyLimits) *Service {
	s.copyLimits = l
	return s
}

// Copied counts what a copy created.
type Copied struct {
	Sections int `json:"sections"`
	Chapters int `json:"chapters"`
	Items    int `json:"items"`
	// Files is how many files the target course now uses that it did not
	// (shared with the source, not duplicated).
	Files int `json:"files"`
}

// copyPlan is the sections and chapters to create: dst[k] copies src[k] at
// pos[k] under parent[k] (uuid.Nil: a section of the target).
type copyPlan struct {
	src, dst, parent []uuid.UUID
	pos              []int32
	sections         int
}

func (p *copyPlan) add(src, parent uuid.UUID, pos int32) uuid.UUID {
	id := db.NewID()
	p.src, p.dst, p.parent, p.pos = append(p.src, src), append(p.dst, id), append(p.parent, parent), append(p.pos, pos)
	if parent == uuid.Nil {
		p.sections++
	}
	return id
}

// planCopy lays out the selection in the source's order, after the target's
// next sections: a picked section comes with all its chapters; a chapter
// picked without its section becomes a section of the target.
func planCopy(rows []dbq.CourseSection, picked map[uuid.UUID]bool, next int32) copyPlan {
	var p copyPlan
	chapters := map[uuid.UUID][]dbq.CourseSection{}
	for _, x := range rows {
		if x.ParentID != nil {
			chapters[*x.ParentID] = append(chapters[*x.ParentID], x)
		}
	}
	for _, x := range rows {
		if x.ParentID != nil {
			continue
		}
		if picked[x.ID] {
			id := p.add(x.ID, uuid.Nil, next)
			next++
			for j, c := range chapters[x.ID] {
				p.add(c.ID, id, int32(j))
			}
			continue
		}
		for _, c := range chapters[x.ID] {
			if picked[c.ID] {
				p.add(c.ID, uuid.Nil, next)
				next++
			}
		}
	}
	return p
}

// copySections answers POST /app/courses/{id}/sections/copy {source_id,
// section_ids}: deep copies of those sections and chapters of the source
// (another of the professor's own courses) go to the end of this course's
// outline, with their items. A picked section takes its chapters; a chapter
// picked alone becomes a section. Files are shared: the course links each
// file its copies use (files.ref_count + 1), so deleting it in one course
// keeps the object while the other uses it. Releases and progress belong to
// classes and are not copied. One transaction, both courses locked. 200
// {sections, copied}.
//
// 400 invalid_source (not one of the professor's other courses),
// invalid_selection (empty, or not the source's), too_large (past
// MaxCopySections / MaxCopyItems / MaxCopyBytes); 409 too_many (past MaxSections).
func (s *Service) copySections(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		SourceID   uuid.UUID   `json:"source_id"`
		SectionIDs []uuid.UUID `json:"section_ids"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	target, err := courseID(r)
	if err != nil {
		return err
	}
	if in.SourceID == target {
		return httpx.BadRequest("invalid_source", "copy from another of your courses")
	}
	lim := s.copyLimits
	if len(in.SectionIDs) == 0 || len(in.SectionIDs) > lim.Sections {
		return httpx.BadRequest("invalid_selection", "pick 1 to 100 sections or chapters")
	}
	ctx := r.Context()
	// The target first: another professor's is 404, whatever the source.
	if _, err := q.GetCourse(ctx, dbq.GetCourseParams{ID: target, OwnerID: a.AccountID}); err != nil {
		return notFoundIfNoRows(err)
	}
	// Both rows locked, in a fixed order (two copies the other way round
	// cannot deadlock): the target's outline and the source's items and
	// files hold still until the commit.
	first, second := target, in.SourceID
	if strings.Compare(second.String(), first.String()) < 0 {
		first, second = second, first
	}
	for _, id := range []uuid.UUID{first, second} {
		if _, err := q.GetCourseForUpdate(ctx, dbq.GetCourseForUpdateParams{ID: id, OwnerID: a.AccountID}); err != nil {
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if id == target {
				return httpx.NotFound("not_found")
			}
			// Another professor's course (or an unknown id): owner RLS hides it.
			return httpx.BadRequest("invalid_source", "copy from another of your courses")
		}
	}
	rows, err := q.ListSections(ctx, dbq.ListSectionsParams{CourseID: in.SourceID, OwnerID: a.AccountID})
	if err != nil {
		return err
	}
	known := make(map[uuid.UUID]bool, len(rows))
	for _, x := range rows {
		known[x.ID] = true
	}
	picked := make(map[uuid.UUID]bool, len(in.SectionIDs))
	for _, id := range in.SectionIDs {
		if !known[id] {
			return httpx.BadRequest("invalid_selection", "pick sections or chapters of the source course")
		}
		picked[id] = true
	}
	next, err := q.CountSiblings(ctx, dbq.CountSiblingsParams{CourseID: target, OwnerID: a.AccountID})
	if err != nil {
		return err
	}
	plan := planCopy(rows, picked, next)
	if len(plan.src) > lim.Sections {
		return httpx.BadRequest("too_large", "copy at most 100 sections and chapters at once")
	}
	if int(next)+plan.sections > MaxSections {
		return httpx.Conflict("too_many", "this course has too many sections")
	}

	// The items, in their section's order (one more than the cap: too many).
	items, err := q.CopySourceItems(ctx, dbq.CopySourceItemsParams{CourseID: in.SourceID, OwnerID: a.AccountID, Sections: plan.src, Lim: int32(lim.Items) + 1})
	if err != nil {
		return err
	}
	if len(items) > lim.Items {
		return httpx.BadRequest("too_large", "copy at most 1000 items at once")
	}
	bytes := 0
	for _, it := range items {
		bytes += int(it.Bytes)
	}
	if bytes > lim.Bytes {
		return httpx.BadRequest("too_large", "copy at most 5 MB of page text at once")
	}
	// The files first: a file item points to one of its course's files.
	used, err := q.CopySourceFiles(ctx, dbq.CopySourceFilesParams{CourseID: in.SourceID, OwnerID: a.AccountID, Sections: plan.src})
	if err != nil {
		return err
	}
	linked := []uuid.UUID{}
	if len(used) > 0 {
		// The file rows in id order, as the release takes them.
		if _, err := q.LockProfessorFiles(ctx, dbq.LockProfessorFilesParams{Ids: used, OwnerID: a.AccountID}); err != nil {
			return err
		}
		if linked, err = q.LinkCourseFiles(ctx, dbq.LinkCourseFilesParams{CourseID: target, OwnerID: a.AccountID, Ids: used}); err != nil {
			return err
		}
		if len(linked) > 0 {
			n, err := q.AddProfessorFileRefs(ctx, dbq.AddProfessorFileRefsParams{Ids: linked, OwnerID: a.AccountID})
			if err != nil {
				return err
			}
			if int(n) != len(linked) {
				return httpx.Conflict("file_gone", "a file of the source course is no longer available")
			}
		}
	}
	n, err := q.CopySections(ctx, dbq.CopySectionsParams{Src: plan.src, Dst: plan.dst, Parent: plan.parent, Pos: plan.pos,
		TargetID: target, SourceID: in.SourceID, OwnerID: a.AccountID})
	if err != nil {
		return err
	}
	if int(n) != len(plan.src) {
		return httpx.Conflict("invalid_selection", "the source course changed")
	}
	if len(items) > 0 {
		dstOf := make(map[uuid.UUID]uuid.UUID, len(plan.src))
		for k, src := range plan.src {
			dstOf[src] = plan.dst[k]
		}
		var src, dst, section []uuid.UUID
		var pos []int32
		at := map[uuid.UUID]int32{}
		for _, it := range items {
			src, dst, section = append(src, it.ID), append(dst, db.NewID()), append(section, dstOf[it.SectionID])
			pos = append(pos, at[it.SectionID])
			at[it.SectionID]++
		}
		n, err := q.CopyItems(ctx, dbq.CopyItemsParams{Src: src, Dst: dst, Section: section, Pos: pos,
			TargetID: target, SourceID: in.SourceID, OwnerID: a.AccountID})
		if err != nil {
			return err
		}
		if int(n) != len(items) {
			return httpx.Conflict("invalid_selection", "the source course changed")
		}
	}
	copied := Copied{Sections: plan.sections, Chapters: len(plan.src) - plan.sections, Items: len(items), Files: len(linked)}
	if err := audit.Platform(ctx, q, a, "course.sections_copied", "course", target, map[string]any{
		"source": in.SourceID, "sections": copied.Sections, "chapters": copied.Chapters, "items": copied.Items, "files": copied.Files,
	}); err != nil {
		return err
	}
	if err := contentChanged(ctx, q, a.AccountID, target); err != nil {
		return err
	}
	out, err := loadOutline(r, q, target, a.AccountID)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, struct {
		Sections []Section `json:"sections"`
		Copied   Copied    `json:"copied"`
	}{out, copied})
}
