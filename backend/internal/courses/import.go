package courses

import (
	"errors"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Bounds of an import from pasted text (UX6-T06s).
const (
	MaxImportChars = 200000 // characters of the pasted text
	// importLimit bounds the request body: 200,000 characters of any
	// script, JSON-escaped, fit with room to spare.
	importLimit = 2 << 20
)

// ImportNode is one heading of a pasted outline: a section (with its
// chapters) or a chapter. ID and ItemID are set once created.
type ImportNode struct {
	ID       *uuid.UUID    `json:"id,omitempty"`
	Title    string        `json:"title"`
	Line     int           `json:"line"`
	HasBody  bool          `json:"has_body"`
	ItemID   *uuid.UUID    `json:"item_id,omitempty"`
	Chapters *[]ImportNode `json:"chapters,omitempty"`
	// Body is the page body (Markdown, trimmed); empty: no page.
	Body string `json:"-"`
}

// ImportCounts counts what an import creates.
type ImportCounts struct {
	Sections int `json:"sections"`
	Chapters int `json:"chapters"`
	Items    int `json:"items"`
}

func importError(code, message string, line int) *httpx.Error {
	return &httpx.Error{Status: http.StatusBadRequest, Code: code, Message: message, Line: line}
}

// heading reports whether line is a "# Title" or "## Title" heading (at the
// line start; "###" and "#word" are text), with its level and raw title.
func heading(line string) (level int, title string, ok bool) {
	switch {
	case strings.HasPrefix(line, "###"):
		return 0, "", false
	case strings.HasPrefix(line, "##"):
		level, title = 2, line[2:]
	case strings.HasPrefix(line, "#"):
		level, title = 1, line[1:]
	default:
		return 0, "", false
	}
	if title != "" && title[0] != ' ' && title[0] != '\t' {
		return 0, "", false
	}
	return level, title, true
}

// pageBody trims a heading's body: the blank lines around it and the
// trailing white space go; the first line's indentation stays.
func pageBody(lines []string) string {
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	return strings.TrimRight(strings.Join(lines, "\n"), " \t\n")
}

// ParseOutline parses a pasted text (UX6-T06s, docs/specs/courses.md "Import
// from pasted text"). At the course level (chapters false) "# " starts a
// section and "## " a chapter of the last section; at the section level
// (chapters true) both start a chapter, returned as top-level nodes. The
// lines under a heading are its page body. Errors are 400 with the line:
// invalid_structure, invalid_title or invalid_body; too_long over
// MaxImportChars.
func ParseOutline(text string, chapters bool) ([]ImportNode, error) {
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)
	text = strings.TrimPrefix(text, "\uFEFF") // a pasted byte-order mark
	if !utf8.ValidString(text) || utf8.RuneCountInString(text) > MaxImportChars {
		return nil, httpx.BadRequest("too_long", "the text has at most 200000 characters")
	}
	out := []ImportNode{}
	var cur *ImportNode // the heading whose body is being read
	var body []string
	flush := func() error {
		if cur == nil {
			return nil
		}
		md := pageBody(body)
		if utf8.RuneCountInString(md) > MaxPageMD ||
			strings.ContainsFunc(md, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) {
			return importError("invalid_body", "a page has at most 100000 characters", cur.Line)
		}
		cur.Body, cur.HasBody = md, md != ""
		body = nil
		return nil
	}
	for i, line := range strings.Split(text, "\n") {
		n := i + 1
		level, raw, ok := heading(line)
		if !ok {
			if cur == nil {
				if strings.TrimSpace(line) != "" {
					return nil, importError("invalid_structure", "the text starts with a heading (# Title)", n)
				}
				continue
			}
			body = append(body, line)
			continue
		}
		if err := flush(); err != nil {
			return nil, err
		}
		title, err := sectionTitle(raw)
		if err != nil {
			return nil, importError("invalid_title", "a title of 1 to 200 characters is required", n)
		}
		node := ImportNode{Title: title, Line: n}
		switch {
		case chapters:
			out = append(out, node)
			cur = &out[len(out)-1]
		case level == 1:
			node.Chapters = &[]ImportNode{}
			out = append(out, node)
			cur = &out[len(out)-1]
		case len(out) == 0:
			return nil, importError("invalid_structure", "a chapter (## Title) comes under a section (# Title)", n)
		default:
			ch := out[len(out)-1].Chapters
			*ch = append(*ch, node)
			cur = &(*ch)[len(*ch)-1]
		}
	}
	if err := flush(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, importError("invalid_structure", "the text holds no heading (# Title)", 1)
	}
	return out, nil
}

// countOutline counts the sections, chapters and pages of a parsed outline.
func countOutline(nodes []ImportNode, chapters bool) ImportCounts {
	var c ImportCounts
	for _, x := range nodes {
		if chapters {
			c.Chapters++
		} else {
			c.Sections++
		}
		if x.HasBody {
			c.Items++
		}
		if x.Chapters != nil {
			for _, y := range *x.Chapters {
				c.Chapters++
				if y.HasBody {
					c.Items++
				}
			}
		}
	}
	return c
}

// importSections answers POST /app/courses/{id}/sections/import {text,
// parent_id?, dry_run?}: the text's sections and chapters (parent_id null),
// or chapters under the section parent_id, appended last among their
// siblings in the text's order, each with its page when its body is not
// empty. dry_run: 200 {sections, counts} without writing; otherwise 201 with
// the new ids. All or nothing, under the course lock. The audit row holds
// the counts, never the text.
func (s *Service) importSections(w http.ResponseWriter, r *http.Request, a auth.Actor, ca Access, q *dbq.Queries) error {
	if r.ContentLength > importLimit {
		return &httpx.Error{Status: http.StatusRequestEntityTooLarge, Code: "too_long", Message: "the text has at most 200000 characters"}
	}
	var in struct {
		Text     string     `json:"text"`
		ParentID *uuid.UUID `json:"parent_id"`
		DryRun   bool       `json:"dry_run"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, importLimit); err != nil {
		return err
	}
	chapters := in.ParentID != nil
	nodes, err := ParseOutline(in.Text, chapters)
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := lockedCourse(r, ca, q)
	if err != nil {
		return err
	}
	if chapters {
		p, err := q.GetSectionForUpdate(ctx, dbq.GetSectionForUpdateParams{ID: *in.ParentID, CourseID: c.ID, OwnerID: ca.Owner})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && p.ParentID != nil) {
			return httpx.BadRequest("invalid_parent", "chapters are imported into a section of this course (one level)")
		} else if err != nil {
			return err
		}
	}
	// Bounds against the existing rows plus the import. Every imported row
	// is new and holds one page at most, so MaxItems cannot be passed, and
	// at the course level the new sections have no existing chapters.
	n, err := q.CountSiblings(ctx, dbq.CountSiblingsParams{CourseID: c.ID, OwnerID: ca.Owner, ParentID: in.ParentID})
	if err != nil {
		return err
	}
	limit := MaxSections
	if chapters {
		limit = MaxChapters
	}
	tooMany := int(n)+len(nodes) > limit
	for _, x := range nodes {
		if x.Chapters != nil && len(*x.Chapters) > MaxChapters {
			tooMany = true
		}
	}
	if tooMany {
		return httpx.Conflict("too_many", "this course would have too many sections, or a section too many chapters")
	}
	counts := countOutline(nodes, chapters)
	if in.DryRun {
		return httpx.JSON(w, http.StatusOK, map[string]any{"sections": nodes, "counts": counts})
	}

	// The rows: the top-level nodes after the existing siblings, then each
	// section's chapters from 0; a page per node with a body.
	var sp dbq.ImportSectionsParams
	var ip dbq.ImportPagesParams
	add := func(x *ImportNode, parent uuid.UUID, pos int32) uuid.UUID {
		id := db.NewID()
		x.ID = &id
		sp.Ids, sp.ParentIds, sp.Titles, sp.Positions = append(sp.Ids, id), append(sp.ParentIds, parent), append(sp.Titles, x.Title), append(sp.Positions, pos)
		if x.HasBody {
			item := db.NewID()
			x.ItemID = &item
			ip.Ids, ip.SectionIds, ip.Titles, ip.Bodies = append(ip.Ids, item), append(ip.SectionIds, id), append(ip.Titles, x.Title), append(ip.Bodies, x.Body)
		}
		return id
	}
	top := uuid.Nil
	if chapters {
		top = *in.ParentID
	}
	for i := range nodes {
		id := add(&nodes[i], top, n+int32(i))
		if nodes[i].Chapters != nil {
			for j := range *nodes[i].Chapters {
				add(&(*nodes[i].Chapters)[j], id, int32(j))
			}
		}
	}
	sp.CourseID, sp.OwnerID = c.ID, ca.Owner
	if _, err := q.ImportSections(ctx, sp); err != nil {
		return err
	}
	if len(ip.Ids) > 0 {
		ip.CourseID, ip.OwnerID = c.ID, ca.Owner
		if _, err := q.ImportPages(ctx, ip); err != nil {
			return err
		}
	}
	if err := audit.Platform(ctx, q, a, "course.sections_imported", "course", c.ID, map[string]any{
		"parent": in.ParentID, "sections": counts.Sections, "chapters": counts.Chapters, "items": counts.Items}); err != nil {
		return err
	}
	if err := contentChanged(ctx, q, ca); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]any{"sections": nodes, "counts": counts})
}
