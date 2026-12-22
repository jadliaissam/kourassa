package courses

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Bounds of one outline (MCP-T09).
const (
	// MaxOutlineItems bounds the items of one outline, all nodes together.
	MaxOutlineItems = 1000
	// outlineLimit bounds the request body: 1,000 pages cannot all be long,
	// the whole outline is at most 8 MiB.
	outlineLimit = 8 << 20
)

// OutlineItem is one item of an outline: a page, a link or a video (a
// file goes through its upload). ID is set once created.
type OutlineItem struct {
	ID     *uuid.UUID `json:"id,omitempty"`
	Kind   string     `json:"kind"`
	Title  string     `json:"title"`
	BodyMD *string    `json:"body_md,omitempty"`
	URL    string     `json:"url,omitempty"`
}

// OutlineNode is a section (with its chapters) or a chapter of an outline,
// with its items in order. ID is set once created.
type OutlineNode struct {
	ID       *uuid.UUID     `json:"id,omitempty"`
	Title    string         `json:"title"`
	Items    []OutlineItem  `json:"items"`
	Chapters *[]OutlineNode `json:"chapters,omitempty"`
}

// OutlineCounts counts what an outline creates.
type OutlineCounts struct {
	Sections int `json:"sections"`
	Chapters int `json:"chapters"`
	Items    int `json:"items"`
}

// outlineHook, set by tests only, runs before each row the outline writes
// (its 0-based index): an error it returns fails the request there.
var outlineHook func(row int) error

// applyOutline answers POST /app/courses/{id}/outline {sections,
// parent_id?} (MCP-T09: course_outline_apply): the sections (or,
// with parent_id, chapters of that section), their chapters and their
// items, appended last among their siblings in the given order, in one
// transaction under the course lock: all or nothing. Every node and item is
// checked before anything is written (400 invalid_outline with the path of
// the first fault, or the item's own code). New sections and chapters are
// released to no class: students see none of it until material_publish.
// 201 {sections (with their ids), counts}. With dry (POST
// /app/courses/{id}/outline/check): the same checks, no lock and no write,
// 200 {sections, counts}. The audit row holds the counts, never the text.
func (s *Service) applyOutline(dry bool) courseHandler {
	return func(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
		return s.outline(w, r, a, ca, q, dry)
	}
}

func (s *Service) outline(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries, dry bool) error {
	if r.ContentLength > outlineLimit {
		return &httpx.Error{Status: http.StatusRequestEntityTooLarge, Code: "too_long", Message: "the outline has at most 8 MiB"}
	}
	var in struct {
		Sections []OutlineNode `json:"sections"`
		ParentID *uuid.UUID    `json:"parent_id"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, outlineLimit); err != nil {
		return err
	}
	chapters := in.ParentID != nil
	counts, err := s.checkOutline(in.Sections, chapters)
	if err != nil {
		return err
	}
	ctx := r.Context()
	// A dry run takes no lock: the MCP preview runs it in a READ ONLY
	// transaction, where FOR UPDATE is refused.
	var c dbq.Course
	if dry {
		c, err = q.GetCourse(ctx, dbq.GetCourseParams{ID: ca.CourseID, OwnerID: ca.Owner})
		err = notFoundIfNoRows(err)
	} else {
		c, err = lockedCourse(r, ca, q)
	}
	if err != nil {
		return err
	}
	if chapters {
		var p dbq.CourseSection
		if dry {
			p, err = q.GetSection(ctx, dbq.GetSectionParams{ID: *in.ParentID, CourseID: c.ID, OwnerID: ca.Owner})
		} else {
			p, err = q.GetSectionForUpdate(ctx, dbq.GetSectionForUpdateParams{ID: *in.ParentID, CourseID: c.ID, OwnerID: ca.Owner})
		}
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && p.ParentID != nil) {
			return httpx.BadRequest("invalid_parent", "chapters are added to a section of this course (one level)")
		} else if err != nil {
			return err
		}
	}
	n, err := q.CountSiblings(ctx, dbq.CountSiblingsParams{CourseID: c.ID, OwnerID: ca.Owner, ParentID: in.ParentID})
	if err != nil {
		return err
	}
	limit := MaxSections
	if chapters {
		limit = MaxChapters
	}
	if int(n)+len(in.Sections) > limit {
		return httpx.Conflict("too_many", "this course would have too many sections, or a section too many chapters")
	}
	if dry {
		return httpx.JSON(w, http.StatusOK, map[string]any{"sections": in.Sections, "counts": counts})
	}

	row := 0
	step := func() error {
		defer func() { row++ }()
		if outlineHook != nil {
			return outlineHook(row)
		}
		return nil
	}
	var write func(x *OutlineNode, parent *uuid.UUID, pos int32) error
	write = func(x *OutlineNode, parent *uuid.UUID, pos int32) error {
		if err := step(); err != nil {
			return err
		}
		sec, err := q.CreateSection(ctx, dbq.CreateSectionParams{ID: db.NewID(), CourseID: c.ID, OwnerID: ca.Owner, ParentID: parent, Title: x.Title, Position: pos})
		if err != nil {
			return err
		}
		x.ID = &sec.ID
		for i := range x.Items {
			if err := step(); err != nil {
				return err
			}
			it := &x.Items[i]
			ii := itemInput{Kind: it.Kind, Title: it.Title, BodyMD: it.BodyMD, URL: it.URL}
			u, err := ii.normalize(it.Kind, s.providers)
			if err != nil {
				return err
			}
			made, err := q.CreateItem(ctx, dbq.CreateItemParams{ID: db.NewID(), CourseID: c.ID, OwnerID: ca.Owner, SectionID: sec.ID,
				Kind: it.Kind, Title: ii.Title, BodyMd: ii.body, Url: u, Position: int32(i)})
			if err != nil {
				return err
			}
			it.ID = &made.ID
		}
		if x.Chapters != nil {
			for j := range *x.Chapters {
				if err := write(&(*x.Chapters)[j], &sec.ID, int32(j)); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for i := range in.Sections {
		if err := write(&in.Sections[i], in.ParentID, n+int32(i)); err != nil {
			return err
		}
	}
	if err := audit.Platform(ctx, q, a, "course.outline_applied", "course", c.ID, map[string]any{
		"parent": in.ParentID, "sections": counts.Sections, "chapters": counts.Chapters, "items": counts.Items}); err != nil {
		return err
	}
	if err := contentChanged(ctx, q, ca); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]any{"sections": in.Sections, "counts": counts})
}

// checkOutline checks every node and item of an outline before anything
// is written and counts them. top are sections (chapters false: each may
// hold chapters) or chapters (true).
func (s *Service) checkOutline(top []OutlineNode, chapters bool) (OutlineCounts, error) {
	var c OutlineCounts
	if len(top) == 0 {
		return c, httpx.BadRequest("invalid_outline", "the outline has at least one section")
	}
	bad := func(path, msg string) error {
		return httpx.BadRequest("invalid_outline", path+": "+msg)
	}
	var node func(x *OutlineNode, path string, chapter bool) error
	node = func(x *OutlineNode, path string, chapter bool) error {
		t, err := sectionTitle(x.Title)
		if err != nil {
			return bad(path, "a title of 1 to 200 characters is required")
		}
		x.Title = t
		if chapter {
			c.Chapters++
			if x.Chapters != nil && len(*x.Chapters) > 0 {
				return bad(path, "a chapter has no chapters (one level)")
			}
			x.Chapters = nil
		} else {
			c.Sections++
		}
		if len(x.Items) > MaxItems {
			return bad(path, "at most 200 items")
		}
		for i := range x.Items {
			it := &x.Items[i]
			p := path + ".items[" + strconv.Itoa(i) + "]"
			switch it.Kind {
			case "page", "link", "video":
			default:
				return bad(p, "kind is page, link or video (a file is uploaded with its own tool)")
			}
			ii := itemInput{Kind: it.Kind, Title: it.Title, BodyMD: it.BodyMD, URL: it.URL}
			if _, err := ii.normalize(it.Kind, s.providers); err != nil {
				var he *httpx.Error
				if errors.As(err, &he) {
					return bad(p, he.Code+", "+he.Message)
				}
				return err
			}
			c.Items++
		}
		if x.Chapters != nil {
			if len(*x.Chapters) > MaxChapters {
				return bad(path, "at most 50 chapters")
			}
			for j := range *x.Chapters {
				if err := node(&(*x.Chapters)[j], path+".chapters["+strconv.Itoa(j)+"]", true); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for i := range top {
		if err := node(&top[i], "sections["+strconv.Itoa(i)+"]", chapters); err != nil {
			return c, err
		}
	}
	if c.Items > MaxOutlineItems {
		return c, bad("sections", "at most 1000 items in one outline")
	}
	return c, nil
}
