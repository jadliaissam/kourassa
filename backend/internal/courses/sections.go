package courses

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Bounds of a course's outline (M2-T02).
const (
	MaxSections = 100 // sections per course
	MaxChapters = 50  // chapters per section
)

// sectionRoutes registers the outline routes (M2-T02).
func (s *Service) sectionRoutes(reg *authz.Registry) {
	reg.Handle("GET /app/courses/{id}/sections", authz.Professor, s.course(needRead, authz.Read, s.listSections))
	reg.Handle("POST /app/courses/{id}/sections", authz.Professor, s.course(needEdit, authz.Create, s.createSection))
	reg.Handle("POST /app/courses/{id}/sections/copy", authz.Professor, s.course(needOwner, authz.Create, s.copySections))
	reg.Handle("POST /app/courses/{id}/sections/import", authz.Professor, s.course(needOwner, authz.Create, s.importSections))
	reg.Handle("POST /app/courses/{id}/outline", authz.Professor, s.course(needEdit, authz.Create, s.applyOutline(false)))
	// The same checks, writing nothing (the MCP preview runs it read-only).
	reg.Handle("POST /app/courses/{id}/outline/check", authz.Professor, s.course(needEdit, authz.Read, s.applyOutline(true)))
	reg.Handle("PUT /app/courses/{id}/sections/order", authz.Professor, s.course(needEdit, authz.Update, s.reorderSections))
	reg.Handle("PUT /app/courses/{id}/sections/{sid}", authz.Professor, s.course(needEdit, authz.Update, s.renameSection))
	reg.Handle("DELETE /app/courses/{id}/sections/{sid}", authz.Professor, s.course(needEdit, authz.Delete, s.deleteSection))
	reg.Handle("GET /app/courses/{id}/sections/{sid}/releases", authz.Professor, s.course(needOwner, authz.Read, s.sectionReleases))
}

// Section is a section or a chapter as the API returns it; a section lists
// its chapters in order (a chapter's Chapters is absent).
type Section struct {
	ID        uuid.UUID  `json:"id"`
	ParentID  *uuid.UUID `json:"parent_id"`
	Title     string     `json:"title"`
	Position  int32      `json:"position"`
	UpdatedAt time.Time  `json:"updated_at"`
	// Items is how many items it holds (M2-T03).
	Items int32 `json:"items"`
	// Chapters: always on a section (possibly empty), never on a chapter.
	Chapters *[]Section `json:"chapters,omitempty"`
}

func sectionView(x dbq.CourseSection) Section {
	return Section{ID: x.ID, ParentID: x.ParentID, Title: x.Title, Position: x.Position, UpdatedAt: x.UpdatedAt}
}

// outline groups the rows (sections, then chapters, each in order), with
// their item counts.
func outline(rows []dbq.CourseSection, counts map[uuid.UUID]int32) []Section {
	out := []Section{}
	index := map[uuid.UUID]int{}
	for _, x := range rows {
		if x.ParentID == nil {
			v := sectionView(x)
			v.Items = counts[x.ID]
			v.Chapters = &[]Section{}
			index[x.ID] = len(out)
			out = append(out, v)
		} else if i, ok := index[*x.ParentID]; ok {
			v := sectionView(x)
			v.Items = counts[x.ID]
			*out[i].Chapters = append(*out[i].Chapters, v)
		}
	}
	return out
}

func sectionTitle(t string) (string, error) {
	t = strings.TrimSpace(t)
	if t == "" || utf8.RuneCountInString(t) > maxTitleLen ||
		strings.ContainsFunc(t, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) {
		return "", httpx.BadRequest("invalid_title", "a title of 1 to 200 characters is required")
	}
	return t, nil
}

func pathUUID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		return uuid.Nil, httpx.NotFound("not_found")
	}
	return id, nil
}

// lockedCourse loads the course for a change to its outline, items or bank:
// the course row lock orders concurrent creates and reorders (an edit
// collaborator takes it too, M10-T04a).
func lockedCourse(r *http.Request, ca Access, q *dbq.Queries) (dbq.Course, error) {
	c, err := q.GetCourseForUpdate(r.Context(), dbq.GetCourseForUpdateParams{ID: ca.CourseID, OwnerID: ca.Owner})
	return c, notFoundIfNoRows(err)
}

// listSections answers GET /app/courses/{id}/sections: {sections}, each with
// its chapters, in order.
func (s *Service) listSections(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	id, err := courseID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if _, err := q.GetCourse(ctx, dbq.GetCourseParams{ID: id, OwnerID: ca.Owner}); err != nil {
		return notFoundIfNoRows(err)
	}
	out, err := loadOutline(r, q, id, ca.Owner)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]Section{"sections": out})
}

// createSection answers POST /app/courses/{id}/sections {title, parent_id?}:
// 201 {section}, last among its siblings. With parent_id, a chapter of that
// section: a chapter's id is 400 invalid_parent (one nesting level), as is
// another course's section. 409 too_many past MaxSections / MaxChapters.
func (s *Service) createSection(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	var in struct {
		Title    string     `json:"title"`
		ParentID *uuid.UUID `json:"parent_id"`
		// Position places it among its siblings (0 first); absent or past
		// the end: last (MCP-T09).
		Position *int32 `json:"position"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Position != nil && *in.Position < 0 {
		return httpx.BadRequest("invalid_position", "position is 0 or more")
	}
	title, err := sectionTitle(in.Title)
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := lockedCourse(r, ca, q)
	if err != nil {
		return err
	}
	limit := MaxSections
	if in.ParentID != nil {
		p, err := q.GetSectionForUpdate(ctx, dbq.GetSectionForUpdateParams{ID: *in.ParentID, CourseID: c.ID, OwnerID: ca.Owner})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && p.ParentID != nil) {
			return httpx.BadRequest("invalid_parent", "a chapter belongs to a section of this course (one level)")
		} else if err != nil {
			return err
		}
		limit = MaxChapters
	}
	n, err := q.CountSiblings(ctx, dbq.CountSiblingsParams{CourseID: c.ID, OwnerID: ca.Owner, ParentID: in.ParentID})
	if err != nil {
		return err
	}
	if int(n) >= limit {
		return httpx.Conflict("too_many", "this course has too many sections, or this section too many chapters")
	}
	x, err := q.CreateSection(ctx, dbq.CreateSectionParams{ID: db.NewID(), CourseID: c.ID, OwnerID: ca.Owner, ParentID: in.ParentID, Title: title, Position: n})
	if err != nil {
		return err
	}
	if in.Position != nil && *in.Position < n {
		ids, err := q.SiblingIDs(ctx, dbq.SiblingIDsParams{CourseID: c.ID, OwnerID: ca.Owner, ParentID: in.ParentID})
		if err != nil {
			return err
		}
		if _, err := q.ReorderSections(ctx, dbq.ReorderSectionsParams{Ids: placeAt(ids, x.ID, int(*in.Position)), CourseID: c.ID, OwnerID: ca.Owner}); err != nil {
			return err
		}
		x.Position = *in.Position
	}
	if err := audit.Platform(ctx, q, a, "course.section_created", "course", c.ID, map[string]any{"section": x.ID, "chapter": in.ParentID != nil}); err != nil {
		return err
	}
	if err := contentChanged(ctx, q, ca); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]Section{"section": sectionView(x)})
}

// renameSection answers PUT /app/courses/{id}/sections/{sid} {title}.
func (s *Service) renameSection(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	sid, err := pathUUID(r, "sid")
	if err != nil {
		return err
	}
	var in struct {
		Title string `json:"title"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	title, err := sectionTitle(in.Title)
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := lockedCourse(r, ca, q)
	if err != nil {
		return err
	}
	x, err := q.GetSectionForUpdate(ctx, dbq.GetSectionForUpdateParams{ID: sid, CourseID: c.ID, OwnerID: ca.Owner})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if x.Title != title {
		if x, err = q.RenameSection(ctx, dbq.RenameSectionParams{ID: sid, CourseID: c.ID, OwnerID: ca.Owner, Title: title}); err != nil {
			return err
		}
		if err := audit.Platform(ctx, q, a, "course.section_renamed", "course", c.ID, map[string]any{"section": sid}); err != nil {
			return err
		}
		if err := contentChanged(ctx, q, ca); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]Section{"section": sectionView(x)})
}

// reorderSections answers PUT /app/courses/{id}/sections/order {parent_id,
// ids}: the sections (parent_id null) or one section's chapters in that
// order. ids must be exactly those siblings (400 invalid_order): a list
// read before another change is refused, never half-applied. 200
// {sections}, the outline.
func (s *Service) reorderSections(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	var in struct {
		ParentID *uuid.UUID  `json:"parent_id"`
		IDs      []uuid.UUID `json:"ids"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	c, err := lockedCourse(r, ca, q)
	if err != nil {
		return err
	}
	current, err := q.SiblingIDs(ctx, dbq.SiblingIDsParams{CourseID: c.ID, OwnerID: ca.Owner, ParentID: in.ParentID})
	if err != nil {
		return err
	}
	given := slices.Clone(in.IDs)
	slices.SortFunc(given, func(x, y uuid.UUID) int { return strings.Compare(x.String(), y.String()) })
	have := slices.Clone(current)
	slices.SortFunc(have, func(x, y uuid.UUID) int { return strings.Compare(x.String(), y.String()) })
	if len(given) == 0 || !slices.Equal(given, have) {
		return httpx.BadRequest("invalid_order", "ids must be exactly the sections (or the section's chapters), each once")
	}
	n, err := q.ReorderSections(ctx, dbq.ReorderSectionsParams{Ids: in.IDs, CourseID: c.ID, OwnerID: ca.Owner})
	if err != nil {
		return err
	}
	if n > 0 {
		if err := audit.Platform(ctx, q, a, "course.sections_reordered", "course", c.ID, map[string]any{"parent": in.ParentID, "moved": n}); err != nil {
			return err
		}
		if err := contentChanged(ctx, q, ca); err != nil {
			return err
		}
	}
	out, err := loadOutline(r, q, c.ID, ca.Owner)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string][]Section{"sections": out})
}

// deleteSection answers DELETE /app/courses/{id}/sections/{sid}: the section
// and its chapters go; the siblings after it move up. 204. The web app asks
// first; from M2-T06 the confirmation names the classes that released it.
func (s *Service) deleteSection(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	sid, err := pathUUID(r, "sid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := lockedCourse(r, ca, q)
	if err != nil {
		return err
	}
	if err := notUsedByClasses(ctx, q, ca, &sid, nil); err != nil {
		return err
	}
	// The files its items use (and its chapters'), before the cascade.
	used, err := q.SectionItemsFiles(ctx, dbq.SectionItemsFilesParams{CourseID: c.ID, OwnerID: ca.Owner, SectionID: sid})
	if err != nil {
		return err
	}
	var candidates []uuid.UUID
	for _, u := range used {
		if u.FileID != nil {
			candidates = append(candidates, *u.FileID)
		}
		candidates = append(candidates, fileIDsIn(u.BodyMd)...)
	}
	gone, err := q.DeleteSection(ctx, dbq.DeleteSectionParams{ID: sid, CourseID: c.ID, OwnerID: ca.Owner})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if err := releaseCourseFiles(ctx, q, a, ca, candidates); err != nil {
		return err
	}
	if err := q.CloseSectionGap(ctx, dbq.CloseSectionGapParams{CourseID: c.ID, OwnerID: ca.Owner, ParentID: gone.ParentID, Position: gone.Position}); err != nil {
		return err
	}
	if err := audit.Platform(ctx, q, a, "course.section_deleted", "course", c.ID, map[string]any{"section": sid, "chapter": gone.ParentID != nil}); err != nil {
		return err
	}
	if err := contentChanged(ctx, q, ca); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// loadOutline reads the course's outline with each section's item count.
func loadOutline(r *http.Request, q *dbq.Queries, course, owner uuid.UUID) ([]Section, error) {
	ctx := r.Context()
	rows, err := q.ListSections(ctx, dbq.ListSectionsParams{CourseID: course, OwnerID: owner})
	if err != nil {
		return nil, err
	}
	counts, err := q.CountItemsBySection(ctx, dbq.CountItemsBySectionParams{CourseID: course, OwnerID: owner})
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]int32, len(counts))
	for _, c := range counts {
		byID[c.SectionID] = c.Items
	}
	return outline(rows, byID), nil
}

// ReleasingClass is a class that released a section (or one of its
// chapters), in any of the owner's orgs.
type ReleasingClass struct {
	ClassID uuid.UUID `json:"class_id"`
	Title   string    `json:"title"`
	OrgName string    `json:"org_name"`
}

// sectionReleases answers GET /app/courses/{id}/sections/{sid}/releases:
// {classes}, those whose students see (or will see) it; the delete
// confirmation lists them (M2-T02, with M2-T06's releases).
func (s *Service) sectionReleases(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	id, err := courseID(r)
	if err != nil {
		return err
	}
	sid, err := pathUUID(r, "sid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	if _, err := q.GetSection(ctx, dbq.GetSectionParams{ID: sid, CourseID: id, OwnerID: ca.Owner}); err != nil {
		return notFoundIfNoRows(err)
	}
	rows, err := q.SectionReleaseClasses(ctx, dbq.SectionReleaseClassesParams{SectionID: sid, OwnerID: ca.Owner})
	if err != nil {
		return err
	}
	out := make([]ReleasingClass, 0, len(rows))
	for _, x := range rows {
		out = append(out, ReleasingClass{x.ClassID, x.ClassTitle, x.OrgName})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]ReleasingClass{"classes": out})
}

// placeAt is ids with id (taken out of them if there) at position pos,
// or last when pos is past the end.
func placeAt(ids []uuid.UUID, id uuid.UUID, pos int) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ids)+1)
	for _, x := range ids {
		if x != id {
			out = append(out, x)
		}
	}
	pos = max(0, min(pos, len(out)))
	return slices.Insert(out, pos, id)
}
