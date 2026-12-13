package courses

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/url"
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

// Bounds of a section's content (M2-T03).
const (
	MaxItems   = 200    // items per section or chapter
	MaxPageMD  = 100000 // characters of a page
	MaxURLLen  = 2000
	itemsLimit = 512 << 10 // body bytes: 100,000 Arabic characters are ~200 KB
)

// ItemKinds are the kinds of course items.
var ItemKinds = []string{"page", "link", "file", "video"}

// itemRoutes registers the item routes (M2-T03).
func (s *Service) itemRoutes(reg *authz.Registry) {
	reg.Handle("GET /app/courses/{id}/sections/{sid}/items", authz.Professor, s.course(needRead, authz.Read, s.listItems))
	reg.Handle("POST /app/courses/{id}/sections/{sid}/items", authz.Professor, s.course(needEdit, authz.Create, s.createItem))
	reg.Handle("PUT /app/courses/{id}/sections/{sid}/items/order", authz.Professor, s.course(needEdit, authz.Update, s.reorderItems))
	reg.Handle("GET /app/courses/{id}/items/{iid}", authz.Professor, s.course(needRead, authz.Read, s.getItem))
	reg.Handle("PUT /app/courses/{id}/items/{iid}", authz.Professor, s.course(needEdit, authz.Update, s.updateItem))
	reg.Handle("DELETE /app/courses/{id}/items/{iid}", authz.Professor, s.course(needEdit, authz.Delete, s.deleteItem))
	reg.Handle("POST /app/courses/{id}/items/{iid}/move", authz.Professor, s.course(needEdit, authz.Update, s.moveItem))
}

// Item is a course item as the API returns it. BodyMD is on one item's
// answers only (the list leaves the page bodies out).
type Item struct {
	ID        uuid.UUID `json:"id"`
	SectionID uuid.UUID `json:"section_id"`
	Kind      string    `json:"kind"`
	Title     string    `json:"title"`
	URL       *string   `json:"url"`
	Position  int32     `json:"position"`
	UpdatedAt time.Time `json:"updated_at"`
	BodyMD    *string   `json:"body_md,omitempty"`
	// File is a file item's file (M2-T04).
	File *ItemFile `json:"file,omitempty"`
}

// ItemFile is a file item's file: URL is the download route.
type ItemFile struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Mime string    `json:"mime"`
	Size int64     `json:"size"`
	URL  string    `json:"url"`
}

func itemFile(id *uuid.UUID, name, mime *string, size *int64) *ItemFile {
	if id == nil || name == nil || mime == nil || size == nil {
		return nil
	}
	return &ItemFile{ID: *id, Name: *name, Mime: *mime, Size: *size, URL: "/app/files/" + id.String()}
}

func itemView(x dbq.CourseItem) Item {
	v := Item{ID: x.ID, SectionID: x.SectionID, Kind: x.Kind, Title: x.Title, URL: x.Url, Position: x.Position, UpdatedAt: x.UpdatedAt}
	if x.Kind == "page" {
		v.BodyMD = &x.BodyMd
	}
	return v
}

// itemInput is the body of a create or an update: kind on create only.
type itemInput struct {
	Kind  string `json:"kind"`
	Title string `json:"title"`
	// BodyMD nil: on an update, the page keeps its body.
	BodyMD *string `json:"body_md"`
	URL    string  `json:"url"`
	// FileID is a file item's file (create only): one of the course's
	// files, uploaded and confirmed.
	FileID *uuid.UUID `json:"file_id"`
	// Position places a new item among the section's (0 first); absent or
	// past the end: last (MCP-T09).
	Position *int32 `json:"position"`
	body     string // the normalized body
}

// normalize checks the fields for kind and returns the URL to store (nil for
// a page or a file; a video's embed URL, among providers).
func (in *itemInput) normalize(kind string, providers []string) (*string, error) {
	t, err := sectionTitle(in.Title)
	if err != nil {
		return nil, err
	}
	in.Title = t
	switch kind {
	case "page":
		raw := ""
		if in.BodyMD != nil {
			raw = *in.BodyMD
		}
		md := strings.TrimRight(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(raw), " \t\n")
		if !utf8.ValidString(md) || utf8.RuneCountInString(md) > MaxPageMD ||
			strings.ContainsFunc(md, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) {
			return nil, httpx.BadRequest("invalid_body", "a page has at most 100000 characters")
		}
		in.body = md
		return nil, nil
	case "link":
		in.body = ""
		u := strings.TrimSpace(in.URL)
		p, err := url.Parse(u)
		if err != nil || len(u) > MaxURLLen || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" || p.User != nil ||
			strings.ContainsFunc(u, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) }) {
			return nil, httpx.BadRequest("invalid_url", "an http(s) address of at most 2000 characters is required")
		}
		// The scheme as stored is lower case ("HTTPS://" from a phone keyboard).
		u = p.Scheme + u[len(p.Scheme):]
		return &u, nil
	case "file":
		in.body = ""
		return nil, nil
	case "video":
		in.body = ""
		embed, ok := EmbedURL(in.URL, providers)
		if !ok {
			return nil, httpx.BadRequest("invalid_video", "a YouTube, Vimeo or Google Drive video address is required")
		}
		return &embed, nil
	}
	return nil, httpx.BadRequest("invalid_kind", "kind is page, link, file or video")
}

// sectionOf loads one of the course's sections or chapters (404 otherwise).
func sectionOf(r *http.Request, ca Access, q *dbq.Queries, course uuid.UUID) (dbq.CourseSection, error) {
	sid, err := pathUUID(r, "sid")
	if err != nil {
		return dbq.CourseSection{}, err
	}
	x, err := q.GetSectionForUpdate(r.Context(), dbq.GetSectionForUpdateParams{ID: sid, CourseID: course, OwnerID: ca.Owner})
	return x, notFoundIfNoRows(err)
}

// listItems answers GET /app/courses/{id}/sections/{sid}/items: {items} in
// order, without the page bodies.
func (s *Service) listItems(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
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
	rows, err := q.ListItems(ctx, dbq.ListItemsParams{SectionID: sid, CourseID: id, OwnerID: ca.Owner})
	if err != nil {
		return err
	}
	out := make([]Item, 0, len(rows))
	for _, x := range rows {
		out = append(out, Item{ID: x.ID, SectionID: x.SectionID, Kind: x.Kind, Title: x.Title, URL: x.Url, Position: x.Position, UpdatedAt: x.UpdatedAt,
			File: itemFile(x.FileID, x.FileName, x.FileMime, x.FileSize)})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]Item{"items": out})
}

// createItem answers POST /app/courses/{id}/sections/{sid}/items {kind,
// title, body_md?, url?}: 201 {item}, last in its section. 409 too_many past
// MaxItems.
func (s *Service) createItem(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	var in itemInput
	if err := httpx.DecodeJSONLimit(w, r, &in, itemsLimit); err != nil {
		return err
	}
	if !slices.Contains(ItemKinds, in.Kind) {
		return httpx.BadRequest("invalid_kind", "kind is page, link, file or video")
	}
	if (in.Kind == "file") != (in.FileID != nil) {
		return httpx.BadRequest("invalid_file", "a file item names one of the course's files (file_id), and only a file item")
	}
	if in.Position != nil && *in.Position < 0 {
		return httpx.BadRequest("invalid_position", "position is 0 or more")
	}
	u, err := in.normalize(in.Kind, s.providers)
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := lockedCourse(r, ca, q)
	if err != nil {
		return err
	}
	sec, err := sectionOf(r, ca, q, c.ID)
	if err != nil {
		return err
	}
	var file *dbq.File
	if in.FileID != nil {
		f, err := q.GetCourseFile(ctx, dbq.GetCourseFileParams{CourseID: c.ID, OwnerID: ca.Owner, FileID: *in.FileID})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.BadRequest("invalid_file", "the file is not one of this course's (upload and confirm it first)")
		} else if err != nil {
			return err
		}
		file = &f
	}
	n, err := q.CountSectionItems(ctx, dbq.CountSectionItemsParams{SectionID: sec.ID, CourseID: c.ID, OwnerID: ca.Owner})
	if err != nil {
		return err
	}
	if int(n) >= MaxItems {
		return httpx.Conflict("too_many", "this section has too many items")
	}
	x, err := q.CreateItem(ctx, dbq.CreateItemParams{ID: db.NewID(), CourseID: c.ID, OwnerID: ca.Owner, SectionID: sec.ID,
		Kind: in.Kind, Title: in.Title, BodyMd: in.body, Url: u, FileID: in.FileID, Position: n})
	if err != nil {
		return err
	}
	if in.Position != nil && *in.Position < n {
		if x.Position, err = placeItem(ctx, q, ca, c.ID, sec.ID, x.ID, int(*in.Position)); err != nil {
			return err
		}
	}
	v := itemView(x)
	if file != nil {
		v.File = itemFile(&file.ID, &file.Name, &file.Mime, &file.Size)
	}
	if err := audit.Platform(ctx, q, a, "course.item_created", "course", c.ID, map[string]any{"item": x.ID, "section": sec.ID, "kind": x.Kind}); err != nil {
		return err
	}
	if err := contentChanged(ctx, q, ca); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]Item{"item": v})
}

// getItem answers GET /app/courses/{id}/items/{iid}: {item}, a page with
// its body.
func (s *Service) getItem(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	id, err := courseID(r)
	if err != nil {
		return err
	}
	iid, err := pathUUID(r, "iid")
	if err != nil {
		return err
	}
	x, err := q.GetItem(r.Context(), dbq.GetItemParams{ID: iid, CourseID: id, OwnerID: ca.Owner})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	v := itemView(x)
	if x.FileID != nil {
		if f, err := q.GetOwnFile(r.Context(), dbq.GetOwnFileParams{ID: *x.FileID, OwnerID: ca.Owner}); err == nil {
			v.File = itemFile(&f.ID, &f.Name, &f.Mime, &f.Size)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]Item{"item": v})
}

// updateItem answers PUT /app/courses/{id}/items/{iid} {title, body_md?,
// url?}: the item's kind stays; an unchanged save writes nothing.
func (s *Service) updateItem(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	iid, err := pathUUID(r, "iid")
	if err != nil {
		return err
	}
	var in itemInput
	if err := httpx.DecodeJSONLimit(w, r, &in, itemsLimit); err != nil {
		return err
	}
	ctx := r.Context()
	c, err := lockedCourse(r, ca, q)
	if err != nil {
		return err
	}
	x, err := q.GetItemForUpdate(ctx, dbq.GetItemForUpdateParams{ID: iid, CourseID: c.ID, OwnerID: ca.Owner})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if in.Kind != "" && in.Kind != x.Kind {
		return httpx.BadRequest("invalid_kind", "an item's kind does not change")
	}
	if x.Kind == "page" && in.BodyMD == nil {
		in.BodyMD = &x.BodyMd // an update without the body keeps it
	}
	u, err := in.normalize(x.Kind, s.providers)
	if err != nil {
		return err
	}
	same := in.Title == x.Title && in.body == x.BodyMd && ((u == nil && x.Url == nil) || (u != nil && x.Url != nil && *u == *x.Url))
	if !same {
		before := x.BodyMd
		if x, err = q.UpdateItem(ctx, dbq.UpdateItemParams{ID: iid, CourseID: c.ID, OwnerID: ca.Owner, Title: in.Title, BodyMd: in.body, Url: u}); err != nil {
			return err
		}
		// Images taken out of the saved page.
		if err := releaseCourseFiles(ctx, q, a, ca, removedFrom(before, x.BodyMd)); err != nil {
			return err
		}
		if err := audit.Platform(ctx, q, a, "course.item_updated", "course", c.ID, map[string]any{"item": iid}); err != nil {
			return err
		}
		if err := contentChanged(ctx, q, ca); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]Item{"item": itemView(x)})
}

// reorderItems answers PUT /app/courses/{id}/sections/{sid}/items/order
// {ids}: the section's items in that order; ids must be exactly them (400
// invalid_order). 200 {items}.
func (s *Service) reorderItems(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	var in struct {
		IDs []uuid.UUID `json:"ids"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	c, err := lockedCourse(r, ca, q)
	if err != nil {
		return err
	}
	sec, err := sectionOf(r, ca, q, c.ID)
	if err != nil {
		return err
	}
	current, err := q.SectionItemIDs(ctx, dbq.SectionItemIDsParams{SectionID: sec.ID, CourseID: c.ID, OwnerID: ca.Owner})
	if err != nil {
		return err
	}
	given, have := slices.Clone(in.IDs), slices.Clone(current)
	cmp := func(x, y uuid.UUID) int { return strings.Compare(x.String(), y.String()) }
	slices.SortFunc(given, cmp)
	slices.SortFunc(have, cmp)
	if len(given) == 0 || !slices.Equal(given, have) {
		return httpx.BadRequest("invalid_order", "ids must be exactly the section's items, each once")
	}
	n, err := q.ReorderItems(ctx, dbq.ReorderItemsParams{Ids: in.IDs, CourseID: c.ID, OwnerID: ca.Owner})
	if err != nil {
		return err
	}
	if n > 0 {
		if err := audit.Platform(ctx, q, a, "course.items_reordered", "course", c.ID, map[string]any{"section": sec.ID, "moved": n}); err != nil {
			return err
		}
		if err := contentChanged(ctx, q, ca); err != nil {
			return err
		}
	}
	return s.listItems(w, r, a, ca, q)
}

// deleteItem answers DELETE /app/courses/{id}/items/{iid}: 204; the items
// after it move up.
func (s *Service) deleteItem(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	iid, err := pathUUID(r, "iid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := lockedCourse(r, ca, q)
	if err != nil {
		return err
	}
	x, err := q.GetItemForUpdate(ctx, dbq.GetItemForUpdateParams{ID: iid, CourseID: c.ID, OwnerID: ca.Owner})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if err := notUsedByClasses(ctx, q, ca, nil, &iid); err != nil {
		return err
	}
	gone, err := q.DeleteItem(ctx, dbq.DeleteItemParams{ID: iid, CourseID: c.ID, OwnerID: ca.Owner})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	} else if err != nil {
		return err
	}
	// Its file, or its page's images, may now be unused: delete them.
	candidates := fileIDsIn(x.BodyMd)
	if x.FileID != nil {
		candidates = append(candidates, *x.FileID)
	}
	if err := releaseCourseFiles(ctx, q, a, ca, candidates); err != nil {
		return err
	}
	if err := q.CloseItemGap(ctx, dbq.CloseItemGapParams{SectionID: gone.SectionID, CourseID: c.ID, OwnerID: ca.Owner, Position: gone.Position}); err != nil {
		return err
	}
	if err := audit.Platform(ctx, q, a, "course.item_deleted", "course", c.ID, map[string]any{"item": iid}); err != nil {
		return err
	}
	if err := contentChanged(ctx, q, ca); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// placeItem puts item id at position pos among its section's items (last
// when pos is past the end) and returns where it is.
func placeItem(ctx context.Context, q *dbq.Queries, ca Access, course, section, id uuid.UUID, pos int) (int32, error) {
	ids, err := q.SectionItemIDs(ctx, dbq.SectionItemIDsParams{SectionID: section, CourseID: course, OwnerID: ca.Owner})
	if err != nil {
		return 0, err
	}
	order := placeAt(ids, id, pos)
	if _, err := q.ReorderItems(ctx, dbq.ReorderItemsParams{Ids: order, CourseID: course, OwnerID: ca.Owner}); err != nil {
		return 0, err
	}
	return int32(slices.Index(order, id)), nil
}

// moveItem answers POST /app/courses/{id}/items/{iid}/move {section_id,
// position?} (MCP-T09): the item, with its id, file and students' progress,
// goes to another section or chapter of the course (or another place in
// its own), at position (last when absent or past the end). The section it
// leaves closes its gap. 200 {item}. 400 invalid_section, 409 too_many.
func (s *Service) moveItem(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	iid, err := pathUUID(r, "iid")
	if err != nil {
		return err
	}
	var in struct {
		SectionID uuid.UUID `json:"section_id"`
		Position  *int32    `json:"position"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Position != nil && *in.Position < 0 {
		return httpx.BadRequest("invalid_position", "position is 0 or more")
	}
	ctx := r.Context()
	c, err := lockedCourse(r, ca, q)
	if err != nil {
		return err
	}
	x, err := q.GetItemForUpdate(ctx, dbq.GetItemForUpdateParams{ID: iid, CourseID: c.ID, OwnerID: ca.Owner})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	to, err := q.GetSectionForUpdate(ctx, dbq.GetSectionForUpdateParams{ID: in.SectionID, CourseID: c.ID, OwnerID: ca.Owner})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.BadRequest("invalid_section", "section_id is a section or chapter of this course")
	} else if err != nil {
		return err
	}
	pos := math.MaxInt32
	if in.Position != nil {
		pos = int(*in.Position)
	}
	from := x.SectionID
	if to.ID != from {
		n, err := q.CountSectionItems(ctx, dbq.CountSectionItemsParams{SectionID: to.ID, CourseID: c.ID, OwnerID: ca.Owner})
		if err != nil {
			return err
		}
		if int(n) >= MaxItems {
			return httpx.Conflict("too_many", "this section has too many items")
		}
		old := x.Position
		if x, err = q.MoveItem(ctx, dbq.MoveItemParams{ID: iid, CourseID: c.ID, OwnerID: ca.Owner, SectionID: to.ID, Position: n}); err != nil {
			return err
		}
		if err := q.CloseItemGap(ctx, dbq.CloseItemGapParams{SectionID: from, CourseID: c.ID, OwnerID: ca.Owner, Position: old}); err != nil {
			return err
		}
	}
	if x.Position, err = placeItem(ctx, q, ca, c.ID, to.ID, iid, pos); err != nil {
		return err
	}
	if err := audit.Platform(ctx, q, a, "course.item_moved", "course", c.ID, map[string]any{"item": iid, "from": from, "to": to.ID}); err != nil {
		return err
	}
	if err := contentChanged(ctx, q, ca); err != nil {
		return err
	}
	v := itemView(x)
	if x.FileID != nil {
		if f, err := q.GetOwnFile(ctx, dbq.GetOwnFileParams{ID: *x.FileID, OwnerID: ca.Owner}); err == nil {
			v.File = itemFile(&f.ID, &f.Name, &f.Mime, &f.Size)
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]Item{"item": v})
}
