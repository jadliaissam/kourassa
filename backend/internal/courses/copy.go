package courses

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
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

// CopyLimits bounds one copy; DefaultCopyLimits in production. Questions
// bounds a bank copy's pick (M10-T04b), Bytes its text too.
type CopyLimits struct {
	Sections, Items, Bytes, Questions int
}

// DefaultCopyLimits are the production bounds.
var DefaultCopyLimits = CopyLimits{Sections: MaxCopySections, Items: MaxCopyItems, Bytes: MaxCopyBytes, Questions: MaxCopyQuestions}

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
// section_ids}: deep copies of those sections and chapters of the source go
// to the end of this course's outline, with their items. The source is
// another of the professor's own courses, or one shared with them at role
// copy or edit (M10-T04b). A picked section takes its chapters; a chapter
// picked alone becomes a section. Files: between the professor's own courses
// they are shared (the course links each file its copies use, files.ref_count
// + 1); from a shared course the professor gets their own files rows naming
// the same objects (copyFiles), so the copies keep working when the owner
// deletes theirs or ends the share. Releases and progress belong to classes
// and are not copied. One transaction. 200 {sections, copied}.
//
// 400 invalid_source (the same course), invalid_selection (empty, or not the
// source's), too_large (past MaxCopySections / MaxCopyItems / MaxCopyBytes);
// 403 forbidden (a source shared at role read); 404 not_found (a source that
// is neither the professor's nor shared with them); 409 too_many (past
// MaxSections), file_gone (a source file went meanwhile), invalid_selection
// (the source changed meanwhile: a section or item went, or a copied page
// shows a source file the copy did not map).
func (s *Service) copySections(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	var in struct {
		SourceID   uuid.UUID   `json:"source_id"`
		SectionIDs []uuid.UUID `json:"section_ids"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	target := ca.CourseID
	if in.SourceID == target {
		return httpx.BadRequest("invalid_source", "copy from another course")
	}
	lim := s.copyLimits
	if len(in.SectionIDs) == 0 || len(in.SectionIDs) > lim.Sections {
		return httpx.BadRequest("invalid_selection", "pick 1 to 100 sections or chapters")
	}
	ctx := r.Context()
	src, err := lockForCopy(ctx, q, a, ca, in.SourceID)
	if err != nil {
		return err
	}
	rows, err := q.ListSections(ctx, dbq.ListSectionsParams{CourseID: src.CourseID, OwnerID: src.Owner})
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
	next, err := q.CountSiblings(ctx, dbq.CountSiblingsParams{CourseID: target, OwnerID: ca.Owner})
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
	items, err := q.CopySourceItems(ctx, dbq.CopySourceItemsParams{CourseID: src.CourseID, OwnerID: src.Owner, Sections: plan.src, Lim: int32(lim.Items) + 1})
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
	used, err := q.CopySourceFiles(ctx, dbq.CopySourceFilesParams{CourseID: src.CourseID, OwnerID: src.Owner, Sections: plan.src})
	if err != nil {
		return err
	}
	fm, err := copyFiles(ctx, q, ca, src, used)
	if err != nil {
		return err
	}
	n, err := q.CopySections(ctx, dbq.CopySectionsParams{Src: plan.src, Dst: plan.dst, Parent: plan.parent, Pos: plan.pos,
		TargetID: target, SourceID: src.CourseID, OwnerID: ca.Owner, SourceOwnerID: src.Owner})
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
		var srcIDs, dst, section []uuid.UUID
		var pos []int32
		at := map[uuid.UUID]int32{}
		for _, it := range items {
			srcIDs, dst, section = append(srcIDs, it.ID), append(dst, db.NewID()), append(section, dstOf[it.SectionID])
			pos = append(pos, at[it.SectionID])
			at[it.SectionID]++
		}
		n, err := q.CopyItems(ctx, dbq.CopyItemsParams{Src: srcIDs, Dst: dst, Section: section, Pos: pos,
			TargetID: target, SourceID: src.CourseID, OwnerID: ca.Owner, SourceOwnerID: src.Owner, FileSrc: fm.from, FileDst: fm.to})
		if err != nil {
			return sourceChanged(err)
		}
		if int(n) != len(items) {
			return httpx.Conflict("invalid_selection", "the source course changed")
		}
		// A page edited since the mapping was read may show a source file
		// the copy did not map: refused, the transaction rolls back.
		k, err := q.CopiedItemsUnmappedFiles(ctx, dbq.CopiedItemsUnmappedFilesParams{Ids: dst, TargetID: target, OwnerID: ca.Owner,
			SourceID: src.CourseID, SourceOwnerID: src.Owner})
		if err != nil {
			return err
		}
		if k > 0 {
			return httpx.Conflict("invalid_selection", "the source course changed")
		}
	}
	copied := Copied{Sections: plan.sections, Chapters: len(plan.src) - plan.sections, Items: len(items), Files: fm.linked}
	if err := audit.Platform(ctx, q, a, "course.sections_copied", "course", target, map[string]any{
		"source": src.CourseID, "source_owner": src.Owner, "sections": copied.Sections, "chapters": copied.Chapters, "items": copied.Items, "files": copied.Files,
	}); err != nil {
		return err
	}
	if err := contentChanged(ctx, q, ca); err != nil {
		return err
	}
	out, err := loadOutline(r, q, target, ca.Owner)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, struct {
		Sections []Section `json:"sections"`
		Copied   Copied    `json:"copied"`
	}{out, copied})
}

// copySource resolves the source of a copy into one of a's own courses
// (M10-T04b): another of their courses, or one shared with them at role copy
// or edit. A course shared at role read is 403 forbidden; one neither theirs
// nor shared with them (or an unknown id) 404 not_found.
func copySource(ctx context.Context, q *dbq.Queries, a auth.Actor, source uuid.UUID) (Access, error) {
	row, err := q.CourseAccess(ctx, dbq.CourseAccessParams{ID: source, AccountID: a.AccountID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Access{}, httpx.NotFound("not_found")
	} else if err != nil {
		return Access{}, err
	}
	c := Access{CourseID: source, Owner: row.OwnerID, Role: row.Role}
	switch c.Role {
	case RoleOwner, RoleCopy, RoleEdit:
		return c, nil
	case RoleRead:
		return Access{}, httpx.Forbidden(authz.CodeForbidden)
	}
	return Access{}, httpx.NotFound("not_found")
}

// lockForCopy resolves the source of a copy into the target ca (copySource)
// and takes the course locks: between the professor's own courses both rows,
// in a fixed (id) order (two copies the other way round cannot deadlock), so
// the source's items and files hold still until the commit; from a shared
// course the target's only (the owner's row is not the copier's to lock: each
// statement reads the source as it stands, and the counts are checked).
func lockForCopy(ctx context.Context, q *dbq.Queries, a auth.Actor, ca Access, source uuid.UUID) (Access, error) {
	src, err := copySource(ctx, q, a, source)
	if err != nil {
		return Access{}, err
	}
	locks := []uuid.UUID{ca.CourseID}
	if src.IsOwner() {
		locks = append(locks, source)
		if strings.Compare(source.String(), ca.CourseID.String()) < 0 {
			locks[0], locks[1] = locks[1], locks[0]
		}
	}
	for _, id := range locks {
		if _, err := q.GetCourseForUpdate(ctx, dbq.GetCourseForUpdateParams{ID: id, OwnerID: ca.Owner}); err != nil {
			return Access{}, notFoundIfNoRows(err)
		}
	}
	return src, nil
}

// fileMap is what copyFiles did: from[j] (a source file) is to[j] in the
// target (both empty between the professor's own courses: the same files);
// linked counts the files the target course now uses that it did not.
type fileMap struct {
	from, to []uuid.UUID
	linked   int
}

// copyFiles links the source files ids (the source course's, in id order)
// to the target course ca, whose owner is the copier.
//
// Between the copier's own courses the files are shared: each new link adds
// one to files.ref_count.
//
// From a shared course the copier gets their own files row for each file
// (docs/specs/files.md, "Files of a copy from a shared course"): the same
// object, name, type, size, checksum; one row per object they hold (a second
// copy reuses it). Their rows count, link and clean up as their uploads do,
// and the object stays in the bucket while any row names it (the delete job
// checks, migration 00111). The objects' advisory locks come before the
// source rows are read again and the copier's added, so a concurrent delete
// of the owner's last row either leaves the object to the copier's new row or
// is seen here (409 file_gone, nothing written).
func copyFiles(ctx context.Context, q *dbq.Queries, ca, src Access, ids []uuid.UUID) (fileMap, error) {
	var fm fileMap
	if len(ids) == 0 {
		return fm, nil
	}
	gone := httpx.Conflict("file_gone", "a file of the source course is no longer available")
	own := ids
	if src.Owner != ca.Owner {
		rows, err := q.SourceFileObjects(ctx, dbq.SourceFileObjectsParams{Ids: ids, OwnerID: src.Owner})
		if err != nil {
			return fm, err
		}
		if len(rows) != len(ids) {
			return fm, gone
		}
		keys := make([]string, len(rows))
		keyOf := make(map[uuid.UUID]string, len(rows))
		dst := make([]uuid.UUID, len(rows))
		for i, x := range rows {
			keys[i], keyOf[x.ID], dst[i] = x.ObjectKey, x.ObjectKey, db.NewID()
		}
		if err := q.LockFileObjects(ctx, keys); err != nil {
			return fm, err
		}
		if err := q.AdoptSourceFiles(ctx, dbq.AdoptSourceFilesParams{Dst: dst, Src: ids, OwnerID: ca.Owner, SourceOwnerID: src.Owner}); err != nil {
			return fm, err
		}
		mine, err := q.OwnFilesByObject(ctx, dbq.OwnFilesByObjectParams{Keys: keys, OwnerID: ca.Owner})
		if err != nil {
			return fm, err
		}
		idOf := make(map[string]uuid.UUID, len(mine))
		own = make([]uuid.UUID, 0, len(mine))
		for _, x := range mine {
			idOf[x.ObjectKey] = x.ID
			own = append(own, x.ID)
		}
		for _, id := range ids {
			to, ok := idOf[keyOf[id]]
			if !ok {
				return fm, gone
			}
			fm.from, fm.to = append(fm.from, id), append(fm.to, to)
		}
	} else if _, err := q.LockProfessorFiles(ctx, dbq.LockProfessorFilesParams{Ids: ids, OwnerID: ca.Owner}); err != nil {
		// The file rows in id order, as the release takes them.
		return fm, err
	}
	linked, err := q.LinkCourseFiles(ctx, dbq.LinkCourseFilesParams{CourseID: ca.CourseID, OwnerID: ca.Owner, Ids: own})
	if err != nil {
		return fm, err
	}
	if len(linked) > 0 {
		n, err := q.AddProfessorFileRefs(ctx, dbq.AddProfessorFileRefsParams{Ids: linked, OwnerID: ca.Owner})
		if err != nil {
			return fm, err
		}
		if int(n) != len(linked) {
			return fm, gone
		}
	}
	fm.linked = len(linked)
	return fm, nil
}

// sourceChanged turns a foreign-key failure of a copy's insert (the source
// changed between two of its reads: a copy from a shared course holds no
// lock on it) into 409.
func sourceChanged(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23503" {
		return httpx.Conflict("invalid_selection", "the source course changed")
	}
	return err
}
