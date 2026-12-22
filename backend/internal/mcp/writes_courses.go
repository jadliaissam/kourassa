package mcp

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// The web app's routes the course-building tools of MCP-T09 run.
const (
	rCourseCreate     = "POST /app/courses"
	rCourseUpdate     = "PUT /app/courses/{id}"
	rSyllabus         = "PUT /app/courses/{id}/syllabus"
	rSections         = "GET /app/courses/{id}/sections"
	rSectionCreate    = "POST /app/courses/{id}/sections"
	rSectionUpdate    = "PUT /app/courses/{id}/sections/{sid}"
	rSectionDelete    = "DELETE /app/courses/{id}/sections/{sid}"
	rSectionsOrder    = "PUT /app/courses/{id}/sections/order"
	rSectionReleases  = "GET /app/courses/{id}/sections/{sid}/releases"
	rItemCreate       = "POST /app/courses/{id}/sections/{sid}/items"
	rItemDelete       = "DELETE /app/courses/{id}/items/{iid}"
	rItemMove         = "POST /app/courses/{id}/items/{iid}/move"
	rFileSign         = "POST /app/courses/{id}/files"
	rFileConfirm      = "POST /app/courses/{id}/files/{fid}/confirm"
	rFileInline       = "POST /app/courses/{id}/files/inline"
	rFileFetch        = "POST /app/courses/{id}/files/fetch"
	rQuestion         = "GET /app/courses/{id}/questions/{qid}"
	rQuestionUpdate   = "PUT /app/courses/{id}/questions/{qid}"
	rQuestionDelete   = "DELETE /app/courses/{id}/questions/{qid}"
	rQuestionUses     = "GET /app/courses/{id}/questions/{qid}/uses"
	rAssignmentDelete = "DELETE /app/classes/{id}/assignments/{aid}"
	rOutline          = "POST /app/courses/{id}/outline"
	rOutlineCheck     = "POST /app/courses/{id}/outline/check"
	// maxDeleteQuestions bounds questions_delete, maxQuizQuestions
	// quiz_questions_add.
	maxDeleteQuestions = 50
	maxQuizQuestions   = 50
	// maxInlineFile is a file sent in the call (the route's bound).
	maxInlineFile = 5 << 20
)

var (
	courseLanguage = enum("The course's language.", "fr", "ar", "en")
	positionArg    = integer("Its place among its siblings, 0 first (default: last).", 0, 1000)
	questionArg    = id("The bank question's id (from a quiz_get or questions_add answer).")
	// questionKeys are the fields a bank question is saved with, as its
	// route reads them (every kind's).
	questionKeys = []string{"prompt_md", "points", "tags", "choices", "partial_credit", "value", "number", "tolerance", "accepted",
		"distractors", "max_words", "language", "guidance", "pairs", "items"}
)

func course(args map[string]any) map[string]string {
	return map[string]string{"id": argStr(args, "course_id")}
}

// courseTitle reads the course's title (a read the caller may make).
func courseTitle(ctx context.Context, c *Call, courseID string) (string, error) {
	m, err := c.get(ctx, rCourse, map[string]string{"id": courseID}, nil)
	if err != nil {
		return "", err
	}
	cm, _ := m["course"].(map[string]any)
	return argStr(cm, "title"), nil
}

// sectionNode is the course's section or chapter sid, from its outline.
func sectionNode(ctx context.Context, c *Call, courseID, sid string) (map[string]any, error) {
	m, err := c.get(ctx, rSections, map[string]string{"id": courseID}, nil)
	if err != nil {
		return nil, err
	}
	if n := findNode(list(m, "sections"), sid); n != nil {
		return n, nil
	}
	return nil, httpx.NotFound("not_found")
}

// releases is how many classes released the section or chapter sid (or,
// for a section, one of its chapters): -1 when the caller may not tell (a
// collaborator: only the owner reads releases), which counts as released.
func releases(ctx context.Context, c *Call, courseID, sid string) (int, error) {
	m, err := c.get(ctx, rSectionReleases, map[string]string{"id": courseID, "sid": sid}, nil)
	var he *httpx.Error
	if errors.As(err, &he) && he.Status == http.StatusForbidden {
		return -1, nil
	}
	if err != nil {
		return 0, err
	}
	return len(list(m, "classes")), nil
}

// releasedFR says, in French, who sees what is added to a section released
// n times (n < 0: unknown).
func releasedFR(n int) string {
	if n < 0 {
		return " Cette section est peut-être déjà publiée dans des classes du propriétaire du cours : ses étudiants verraient l'élément immédiatement."
	}
	return " Cette section est publiée dans " + plural(n, "classe", "classes") + " : les étudiants le verront immédiatement."
}

// intoReleased makes a tool confirmed when it puts an item in a section
// students already see: the target section (target(args)) has a release.
func intoReleased(t *Tool, target func(ctx context.Context, c *Call, args map[string]any) (string, error)) *Tool {
	t.riskyIf = func(ctx context.Context, c *Call, args map[string]any) (bool, error) {
		sid, err := target(ctx, c, args)
		if err != nil || sid == "" {
			return false, err
		}
		n, err := releases(ctx, c, argStr(args, "course_id"), sid)
		return n != 0, err
	}
	t.Input["properties"].(Schema)[ArgConfirmationToken] = confirmationArg
	return t
}

// itemPreview says what adding (or moving) an item into a section does.
func itemPreview(verb string) func(ctx context.Context, c *Call, args map[string]any) (*Preview, error) {
	return func(ctx context.Context, c *Call, args map[string]any) (*Preview, error) {
		cid, sid := argStr(args, "course_id"), argStr(args, "section_id")
		n, err := sectionNode(ctx, c, cid, sid)
		if err != nil {
			return nil, err
		}
		what := "l'élément"
		if t := argStr(args, "title"); t != "" {
			what = "l'élément « " + t + " »"
		} else if iid := argStr(args, "item_id"); iid != "" {
			if m, err := c.get(ctx, rCourseItem, map[string]string{"id": cid, "iid": iid}, nil); err == nil {
				im, _ := m["item"].(map[string]any)
				what = "l'élément « " + argStr(im, "title") + " »"
			}
		}
		k, err := releases(ctx, c, cid, sid)
		if err != nil {
			return nil, err
		}
		return &Preview{Message: verb + " " + what + " dans « " + argStr(n, "title") + " »." + releasedFR(k),
			Details: map[string]any{"course_id": cid, "section_id": sid, "classes": k}}, nil
	}
}

func itemProps() Schema {
	return Schema{
		"course_id":  courseIDArg,
		"section_id": sectionArg,
		"kind":       enum("page (body_md), link or video (url), or file (one of the file arguments).", "page", "link", "video", "file"),
		"title":      titleArg("The item's title."),
		"body_md":    textArg("A page's text (Markdown, at most 100,000 characters).", 100000),
		"url":        textArg("A link's or video's address (http or https; a video from an allowed provider).", 2000),
		"position":   positionArg,
		"file_name":  textArg("A file's name with its extension (it sets the type), for content_base64, content_text or file_size; optional with source_url.", 200),
		"content_base64": Schema{"type": "string", "maxLength": maxInlineFile*4/3 + 4,
			"description": "The main way to attach a file: its bytes in standard base64, at most 5 MB decoded. Kourassa stores it."},
		"content_text": Schema{"type": "string", "maxLength": maxInlineFile,
			"description": "A text file's content (UTF-8, at most 5 MB), in place of content_base64."},
		"source_url": textArg("For a file too large to send in the call (a video): a public https address (port 443) Kourassa downloads and stores: public hosts only, at most 100 MB (or the institution's lower limit) within 20 seconds; larger or slower: a signed upload.", 2000),
		"file_size":  integer("With file_name alone: the file's size in bytes, for a signed upload (upload_required): PUT the bytes to the upload, then call item_file_confirm.", 1, 1<<31-1),
		"file_id":    id("A file already uploaded and confirmed for this course."),
	}
}

var fileModes = []string{"content_base64", "content_text", "source_url", "file_size", "file_id"}

// itemFile stores the call's file and answers its id, or the signed upload
// when the call asks for one (upload_required).
func itemFile(ctx context.Context, c *Call, args map[string]any) (string, map[string]any, error) {
	given := pick(args, fileModes...)
	if len(given) != 1 {
		return "", nil, toolErr("invalid_argument", "a file item takes exactly one of content_base64, content_text, source_url, file_size (with file_name) or file_id")
	}
	path, name := course(args), argStr(args, "file_name")
	var m map[string]any
	var err error
	switch {
	case given["file_id"] != nil:
		return argStr(args, "file_id"), nil, nil
	case given["source_url"] != nil:
		m, err = c.send(ctx, rFileFetch, path, map[string]any{"url": args["source_url"], "name": name})
	case given["file_size"] != nil:
		if name == "" {
			return "", nil, toolErr("invalid_argument", "file_size needs file_name")
		}
		signed, err := c.send(ctx, rFileSign, path, map[string]any{"name": name, "size": args["file_size"]})
		if err != nil {
			return "", nil, err
		}
		fm, _ := signed["file"].(map[string]any)
		return argStr(fm, "id"), signed, nil
	default:
		if name == "" {
			return "", nil, toolErr("invalid_argument", "content_base64 and content_text need file_name")
		}
		m, err = c.send(ctx, rFileInline, path, merge(map[string]any{"name": name}, pick(args, "content_base64", "content_text")))
	}
	if err != nil {
		return "", nil, err
	}
	fm, _ := m["file"].(map[string]any)
	return argStr(fm, "id"), nil, nil
}

// itemCreate adds an item to a section; a file item stores its file first.
func itemCreate(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
	body := pick(args, "kind", "title", "body_md", "url", "position")
	fileID := ""
	if argStr(args, "kind") == "file" {
		id, signed, err := itemFile(ctx, c, args)
		if err != nil {
			return nil, "", err
		}
		if signed != nil {
			return map[string]any{"status": "upload_required", "file_id": id, "upload": signed["upload"]},
				"Fichier réservé : envoyez son contenu à l'adresse d'envoi (upload), puis appelez item_file_confirm.", nil
		}
		fileID, body["file_id"] = id, id
	} else if len(pick(args, append([]string{"file_name"}, fileModes...)...)) > 0 {
		return nil, "", toolErr("invalid_argument", "file arguments go with kind file only")
	}
	m, err := c.send(ctx, rItemCreate, map[string]string{"id": argStr(args, "course_id"), "sid": argStr(args, "section_id")}, body)
	if err != nil {
		if fileID != "" && argStr(args, "file_id") == "" {
			// The file is stored and linked to the course: say so.
			return nil, "", withDetail(ctx, c.tool, partial(ctx, c.tool, err, []string{"file stored in the course (file_id), item not created"}), "file_id", fileID)
		}
		return nil, "", err
	}
	return itemOut(m, fileID), "Élément « " + argStr(args, "title") + " » ajouté, masqué aux étudiants tant que sa section n'est pas publiée.", nil
}

func itemOut(m map[string]any, fileID string) map[string]any {
	out := keep(m, "item")
	it, _ := out["item"].(map[string]any)
	out["status"], out["item_id"] = "created", it["id"]
	if fileID != "" {
		out["file_id"] = fileID
	}
	return out
}

var itemCreateOut = output(Schema{
	"status":  enum("created, or upload_required (a signed upload: send the file, then item_file_confirm).", "created", "upload_required"),
	"item":    object("The item."),
	"item_id": str("The new item's id."),
	"file_id": str("A file item's file id."),
	"upload":  object("With upload_required: the signed upload (method, url, headers, expires_at)."),
}, "status")

// targetSection: the section a call adds to or moves into (none when an
// item moves within its own section).
func addTarget(_ context.Context, _ *Call, args map[string]any) (string, error) {
	return argStr(args, "section_id"), nil
}

// moveSides reads a move: the item, and how many classes released the
// section it leaves and the one it goes to (0 and 0 within its own section,
// where students lose and gain nothing; -1 when the caller cannot see).
func moveSides(ctx context.Context, c *Call, args map[string]any) (map[string]any, int, int, error) {
	cid := argStr(args, "course_id")
	m, err := c.get(ctx, rCourseItem, map[string]string{"id": cid, "iid": argStr(args, "item_id")}, nil)
	if err != nil {
		return nil, 0, 0, err
	}
	it, _ := m["item"].(map[string]any)
	from, to := argStr(it, "section_id"), argStr(args, "section_id")
	if from == to {
		return it, 0, 0, nil
	}
	nf, err := releases(ctx, c, cid, from)
	if err != nil {
		return nil, 0, 0, err
	}
	nt, err := releases(ctx, c, cid, to)
	if err != nil {
		return nil, 0, 0, err
	}
	return it, nf, nt, nil
}

// moveRisky: a move between sections is confirmed when either is released
// (students lose the item, or see it at once).
func moveRisky(ctx context.Context, c *Call, args map[string]any) (bool, error) {
	_, nf, nt, err := moveSides(ctx, c, args)
	return nf != 0 || nt != 0, err
}

// movePreview says where the item goes and who loses or gains it.
func movePreview(ctx context.Context, c *Call, args map[string]any) (*Preview, error) {
	cid := argStr(args, "course_id")
	it, nf, nt, err := moveSides(ctx, c, args)
	if err != nil {
		return nil, err
	}
	from, err := sectionNode(ctx, c, cid, argStr(it, "section_id"))
	if err != nil {
		return nil, err
	}
	to, err := sectionNode(ctx, c, cid, argStr(args, "section_id"))
	if err != nil {
		return nil, err
	}
	msg := "Déplacer l'élément « " + argStr(it, "title") + " » de « " + argStr(from, "title") + " » vers « " + argStr(to, "title") + " »."
	switch {
	case nf < 0:
		msg += " Sa section est peut-être publiée dans des classes du propriétaire du cours : leurs étudiants ne l'y verraient plus."
	case nf > 0:
		msg += " Sa section est publiée dans " + plural(nf, "classe", "classes") + " : leurs étudiants ne l'y verront plus."
	}
	if nf != 0 {
		msg += " Une section publiée après cet élément (« après un élément ») peut aussi leur être masquée."
	}
	switch {
	case nt < 0:
		msg += " « " + argStr(to, "title") + " » est peut-être publiée dans des classes du propriétaire du cours : leurs étudiants le verraient immédiatement."
	case nt > 0:
		msg += " « " + argStr(to, "title") + " » est publiée dans " + plural(nt, "classe", "classes") + " : leurs étudiants le verront immédiatement."
	}
	return &Preview{Message: msg, Details: map[string]any{"course_id": cid, "item_id": argStr(args, "item_id"),
		"from_section_id": argStr(it, "section_id"), "section_id": argStr(args, "section_id"), "from_classes": nf, "classes": nt}}, nil
}

// outlineNode is course_outline_apply's section (chapters: true) or
// chapter.
func outlineNode(chapters bool) Schema {
	item := Schema{"type": "object", "additionalProperties": false, "required": []string{"kind", "title"},
		"properties": Schema{
			"kind":    enum("page (body_md), link or video (url).", "page", "link", "video"),
			"title":   titleArg("The item's title."),
			"body_md": textArg("A page's text (Markdown).", 100000),
			"url":     textArg("A link's or video's address.", 2000)}}
	props := Schema{"title": titleArg("Its title."),
		"items": Schema{"type": "array", "maxItems": 200, "items": item, "description": "Its items, in order (at most 200)."}}
	if chapters {
		props["chapters"] = Schema{"type": "array", "maxItems": 50, "items": outlineNode(false), "description": "Its chapters, in order (at most 50)."}
	}
	return Schema{"type": "object", "additionalProperties": false, "required": []string{"title"}, "properties": props}
}

// outlineRows counts the rows an outline writes: its sections, chapters
// and items.
func outlineRows(args map[string]any) int {
	var count func(nodes []any) int
	count = func(nodes []any) int {
		n := 0
		for _, x := range nodes {
			xm, _ := x.(map[string]any)
			n += 1 + length(xm, "items") + count(list(xm, "chapters"))
		}
		return n
	}
	return count(list(args, "sections"))
}

func outlineBody(args map[string]any) map[string]any {
	body := pick(args, "sections")
	if p := argStr(args, "parent_id"); p != "" {
		body["parent_id"] = p
	}
	return body
}

func countsFR(m map[string]any) string {
	cm, _ := m["counts"].(map[string]any)
	n := func(k string) int { v, _ := cm[k].(float64); return int(v) }
	parts := []string{plural(n("sections"), "section", "sections")}
	if k := n("chapters"); k > 0 {
		parts = append(parts, plural(k, "chapitre", "chapitres"))
	}
	if k := n("items"); k > 0 {
		parts = append(parts, plural(k, "élément", "éléments"))
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " et " + parts[len(parts)-1]
}

// questionMerge is the call's question over the bank's current one: the
// update route takes the whole question.
func questionMerge(cur, args map[string]any) map[string]any {
	body := map[string]any{}
	for _, k := range questionKeys {
		if v, ok := cur[k]; ok && v != nil {
			body[k] = v
		}
	}
	// A choice keeps its id (and its place in answers) when the call does
	// not give the choices again.
	for k, v := range pick(args, questionKeys...) {
		body[k] = v
	}
	return body
}

func promptStart(q map[string]any) string {
	p := strings.Join(strings.Fields(argStr(q, "prompt_md")), " ")
	if utf8.RuneCountInString(p) > 80 {
		p = string([]rune(p)[:80]) + "…"
	}
	return "« " + p + " »"
}

// questionOpened reports whether a quiz that students already opened uses
// the question (a collaborator, who may not read its uses, counts as yes).
func questionOpened(ctx context.Context, c *Call, args map[string]any) (bool, int, error) {
	m, err := c.get(ctx, rQuestionUses, ids2(args, "id", "course_id", "qid", "question_id"), nil)
	var he *httpx.Error
	if errors.As(err, &he) && he.Status == http.StatusForbidden {
		return true, -1, nil
	}
	if err != nil {
		return false, 0, err
	}
	n := 0
	for _, u := range list(m, "uses") {
		if um, _ := u.(map[string]any); um["opened"] == true {
			n++
		}
	}
	return n > 0, n, nil
}

// quizLayout is the quiz's layout as its route takes it, in its order:
// questions and draws.
func quizLayout(q map[string]any) []any {
	type entry struct {
		pos  float64
		body map[string]any
	}
	var layout []entry
	for _, it := range list(q, "items") {
		im := it.(map[string]any)
		p, _ := im["position"].(float64)
		layout = append(layout, entry{p, map[string]any{"question_id": im["question_id"], "points": im["points"]}})
	}
	for _, pl := range list(q, "pools") {
		pm := pl.(map[string]any)
		p, _ := pm["position"].(float64)
		var qids []any
		for _, x := range list(pm, "questions") {
			qids = append(qids, x.(map[string]any)["question_id"])
		}
		layout = append(layout, entry{p, map[string]any{"pool": map[string]any{"title": pm["title"], "pick_count": pm["pick_count"],
			"points": pm["points"], "question_ids": qids}}})
	}
	for i := 1; i < len(layout); i++ {
		for j := i; j > 0 && layout[j].pos < layout[j-1].pos; j-- {
			layout[j], layout[j-1] = layout[j-1], layout[j]
		}
	}
	out := make([]any, 0, len(layout))
	for _, e := range layout {
		out = append(out, e.body)
	}
	return out
}

// saveLayout writes the quiz's layout unless the quiz changed since q was
// read (the route checks no version: this narrows the window, it does not
// close it).
func saveLayout(ctx context.Context, c *Call, args, q map[string]any, items []any) (map[string]any, error) {
	path := ids2(args, "id", "class_id", "qid", "quiz_id")
	again, err := c.get(ctx, rQuiz, path, nil)
	if err != nil {
		return nil, err
	}
	now, _ := again["quiz"].(map[string]any)
	if fingerprint(now) != fingerprint(q) {
		return nil, httpx.Conflict("quiz_changed", "the quiz was edited meanwhile: read it again with quiz_get")
	}
	return c.send(ctx, rQuizItems, path, map[string]any{"items": items})
}

func courseWrites() []*Tool {
	return []*Tool{
		write("course_create", "Create a course",
			"Create a course owned by the professor, with an optional syllabus. A course is seen by no student until a class uses it and its sections are released (material_publish). Returns the course and its id.",
			input(Schema{"title": titleArg("The course's title."), "description": textArg("Its description (at most 2,000 characters).", 2000),
				"language": courseLanguage, "syllabus_md": textArg("Its syllabus (Markdown, at most 50,000 characters).", 50000)}, "title", "language"),
			output(Schema{"course": object("The course."), "course_id": str("The new course's id.")}, "course", "course_id"),
			[]string{rCourseCreate, rSyllabus}, []string{rCourseCreate, rSyllabus}, Annotations{},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				m, err := c.send(ctx, rCourseCreate, nil, map[string]any{"title": args["title"], "description": argStr(args, "description"), "language": args["language"]})
				if err != nil {
					return nil, "", err
				}
				cm, _ := m["course"].(map[string]any)
				cid := argStr(cm, "id")
				if s, ok := args["syllabus_md"]; ok {
					if m, err = c.send(ctx, rSyllabus, map[string]string{"id": cid}, map[string]any{"syllabus_md": s}); err != nil {
						return nil, "", withDetail(ctx, c.tool, partial(ctx, c.tool, err, []string{"course created (course_id), syllabus not saved"}), "course_id", cid)
					}
				}
				out := keep(m, "course")
				out["course_id"] = cid
				return out, "Cours « " + argStr(args, "title") + " » créé.", nil
			}),
		write("course_update", "Update a course",
			"Change a course's title, description, language (the owner only) or syllabus (the owner or a collaborator with the edit role). Only the fields given change. Classes that use the course show the change at once.",
			input(Schema{"course_id": courseIDArg, "title": titleArg("The new title."), "description": textArg("The new description.", 2000),
				"language": courseLanguage, "syllabus_md": textArg("The new syllabus (Markdown, at most 50,000 characters).", 50000)}, "course_id"),
			output(Schema{"course": object("The course.")}, "course"),
			[]string{rCourse, rCourseUpdate, rSyllabus}, []string{rCourseUpdate, rSyllabus}, Annotations{IdempotentHint: true, OpenWorldHint: true},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				change := pick(args, "title", "description", "language")
				_, syl := args["syllabus_md"]
				if len(change) == 0 && !syl {
					return nil, "", toolErr("invalid_argument", "give at least one field to change")
				}
				var m map[string]any
				var applied []string
				if len(change) > 0 {
					cur, err := c.get(ctx, rCourse, course(args), nil)
					if err != nil {
						return nil, "", err
					}
					cm, _ := cur["course"].(map[string]any)
					body := map[string]any{"title": cm["title"], "description": cm["description"], "language": cm["language"]}
					for k, v := range change {
						body[k] = v
					}
					if m, err = c.send(ctx, rCourseUpdate, course(args), body); err != nil {
						return nil, "", err
					}
					applied = []string{"title, description, language"}
				}
				if syl {
					var err error
					if m, err = c.send(ctx, rSyllabus, course(args), pick(args, "syllabus_md")); err != nil {
						return nil, "", partial(ctx, c.tool, err, applied)
					}
				}
				return keep(m, "course"), "Cours mis à jour.", nil
			}),
		write("section_create", "Create a section or chapter",
			"Add a section to a course, or with parent_id a chapter of one of its sections (one level), at position (default: last). It is hidden from students in every class until material_publish releases it. Returns its id.",
			input(Schema{"course_id": courseIDArg, "title": titleArg("Its title."), "parent_id": id("The section it is a chapter of (from materials_list or course_get)."),
				"position": positionArg}, "course_id", "title"),
			output(Schema{"section": object("The section or chapter."), "section_id": str("Its id.")}, "section", "section_id"),
			[]string{rSectionCreate}, []string{rSectionCreate}, Annotations{},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				m, err := c.send(ctx, rSectionCreate, course(args), pick(args, "title", "parent_id", "position"))
				if err != nil {
					return nil, "", err
				}
				out := keep(m, "section")
				sm, _ := out["section"].(map[string]any)
				out["section_id"] = sm["id"]
				what := "Section"
				if argStr(args, "parent_id") != "" {
					what = "Chapitre"
				}
				return out, what + " « " + argStr(args, "title") + " » créé(e), masqué(e) aux étudiants jusqu'à sa publication.", nil
			}),
		write("section_update", "Rename a section or chapter",
			"Rename a section or chapter of a course. Classes that released it show the new title at once.",
			input(Schema{"course_id": courseIDArg, "section_id": sectionArg, "title": titleArg("The new title.")}, "course_id", "section_id", "title"),
			output(Schema{"section": object("The section or chapter.")}, "section"),
			[]string{rSectionUpdate}, []string{rSectionUpdate}, Annotations{IdempotentHint: true, OpenWorldHint: true},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				m, err := c.send(ctx, rSectionUpdate, ids2(args, "id", "course_id", "sid", "section_id"), pick(args, "title"))
				if err != nil {
					return nil, "", err
				}
				return keep(m, "section"), "Section renommée.", nil
			}),
		confirmed(write("section_delete", "Delete a section or chapter",
			"Delete a section (with its chapters) or a chapter of a course, and their items. Classes that released it lose it. Always confirmed by the professor first.",
			input(Schema{"course_id": courseIDArg, "section_id": sectionArg}, "course_id", "section_id"),
			output(Schema{"section_id": str("The deleted section's id."), "status": str("deleted")}, "section_id", "status"),
			[]string{rCourse, rSections, rSectionReleases, rSectionDelete}, []string{rSectionDelete}, Annotations{DestructiveHint: true, OpenWorldHint: true},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				if _, err := c.send(ctx, rSectionDelete, ids2(args, "id", "course_id", "sid", "section_id"), nil); err != nil {
					return nil, "", err
				}
				return map[string]any{"section_id": argStr(args, "section_id"), "status": "deleted"}, "Section supprimée.", nil
			}),
			func(ctx context.Context, c *Call, args map[string]any) (*Preview, error) {
				cid, sid := argStr(args, "course_id"), argStr(args, "section_id")
				title, err := courseTitle(ctx, c, cid)
				if err != nil {
					return nil, err
				}
				n, err := sectionNode(ctx, c, cid, sid)
				if err != nil {
					return nil, err
				}
				items, _ := n["items"].(float64)
				chapters := list(n, "chapters")
				for _, ch := range chapters {
					k, _ := ch.(map[string]any)["items"].(float64)
					items += k
				}
				k, err := releases(ctx, c, cid, sid)
				if err != nil {
					return nil, err
				}
				msg := "Supprimer « " + argStr(n, "title") + " » du cours « " + title + " »"
				if len(chapters) > 0 {
					msg += ", avec " + plural(len(chapters), "chapitre", "chapitres")
				}
				msg += " (" + plural(int(items), "élément", "éléments") + " en tout). Cette suppression est définitive."
				switch {
				case k < 0:
					msg += " Les classes du propriétaire du cours qui l'ont publiée la perdraient."
				case k > 0:
					msg += " Elle est publiée dans " + plural(k, "classe", "classes") + " : leurs étudiants ne la verront plus."
				}
				return &Preview{Message: msg, Details: map[string]any{"course_id": cid, "section_id": sid, "chapters": len(chapters), "items": int(items), "classes": k}}, nil
			}),
		bulky(write("sections_reorder", "Reorder sections or chapters",
			"Put a course's sections (parent_id left out) or one section's chapters (parent_id) in a new order. section_ids must list exactly those sections or chapters, each once; a list read before another change is refused (invalid_order). More than 20 is confirmed by the professor first.",
			input(Schema{"course_id": courseIDArg, "parent_id": id("The section whose chapters are reordered; left out: the course's sections."),
				"section_ids": Schema{"type": "array", "minItems": 1, "maxItems": 100, "items": sectionArg, "description": "The ids in their new order."}},
				"course_id", "section_ids"),
			output(Schema{"sections": objects("The course's outline, in its new order.")}, "sections"),
			[]string{rCourse, rSectionsOrder}, []string{rSectionsOrder}, Annotations{IdempotentHint: true, OpenWorldHint: true},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				body := map[string]any{"ids": args["section_ids"], "parent_id": nil}
				if p := argStr(args, "parent_id"); p != "" {
					body["parent_id"] = p
				}
				m, err := c.send(ctx, rSectionsOrder, course(args), body)
				if err != nil {
					return nil, "", err
				}
				return keep(m, "sections"), "Ordre enregistré.", nil
			}),
			func(args map[string]any) int { return length(args, "section_ids") },
			func(ctx context.Context, c *Call, args map[string]any) (*Preview, error) {
				title, err := courseTitle(ctx, c, argStr(args, "course_id"))
				if err != nil {
					return nil, err
				}
				what := plural(length(args, "section_ids"), "section", "sections")
				if argStr(args, "parent_id") != "" {
					what = plural(length(args, "section_ids"), "chapitre", "chapitres")
				}
				return &Preview{Message: "Réordonner " + what + " du cours « " + title + " ». Les étudiants des classes qui suivent ce cours verront le nouvel ordre.",
					Details: map[string]any{"course_id": argStr(args, "course_id"), "sections": length(args, "section_ids")}}, nil
			}),
		intoReleased(withPreview(write("item_create", "Add an item to a section",
			"Add an item to a section or chapter of a course, at position (default: last): a page (body_md, Markdown), a link or a video (url), or a file. A file goes, in order of preference: in the call (content_base64 or content_text, with file_name; at most 5 MB); by a public https address Kourassa downloads (source_url, for a large file such as a video); or by a signed upload (file_name and file_size: the answer is upload_required with the upload; PUT the bytes, then call item_file_confirm). File items are the course owner's. An item added to a section a class released is seen by its students at once: that call is confirmed by the professor first. Returns the item's id (and the file's).",
			input(itemProps(), "course_id", "section_id", "kind", "title"), itemCreateOut,
			[]string{rSections, rSectionReleases, rCourseItem, rItemCreate, rFileInline, rFileFetch, rFileSign},
			[]string{rItemCreate, rFileInline, rFileFetch, rFileSign}, Annotations{OpenWorldHint: true}, itemCreate), itemPreview("Ajouter")),
			addTarget),
		intoReleased(withPreview(write("item_file_confirm", "Confirm an uploaded file and add it",
			"After item_create answered upload_required and the file was PUT to its upload: check the upload and add the file item to the section, at position (default: last). Confirmed by the professor first when the section is released to a class.",
			input(Schema{"course_id": courseIDArg, "section_id": sectionArg, "file_id": id("The file id item_create answered."),
				"title": titleArg("The item's title."), "position": positionArg}, "course_id", "section_id", "file_id", "title"),
			itemCreateOut, []string{rSections, rSectionReleases, rCourseItem, rFileConfirm, rItemCreate}, []string{rFileConfirm, rItemCreate},
			Annotations{OpenWorldHint: true},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				if _, err := c.send(ctx, rFileConfirm, ids2(args, "id", "course_id", "fid", "file_id"), nil); err != nil {
					return nil, "", err
				}
				m, err := c.send(ctx, rItemCreate, ids2(args, "id", "course_id", "sid", "section_id"),
					map[string]any{"kind": "file", "title": args["title"], "file_id": args["file_id"], "position": args["position"]})
				if err != nil {
					return nil, "", partial(ctx, c.tool, err, []string{"file confirmed in the course (file_id), item not created"})
				}
				return itemOut(m, argStr(args, "file_id")), "Fichier ajouté au cours.", nil
			}), itemPreview("Ajouter")), addTarget),
		withRisk(withPreview(write("item_move", "Move an item",
			"Move a course item to another section or chapter of the same course, or to another position in its own (position, default: last). Moving it out of or into a section a class released is confirmed by the professor first: its students lose it, or see it at once.",
			input(Schema{"course_id": courseIDArg, "item_id": itemArg, "section_id": id("The section or chapter it goes to (its own to reorder it)."),
				"position": positionArg}, "course_id", "item_id", "section_id"),
			output(Schema{"item": object("The item where it now is.")}, "item"),
			[]string{rSections, rSectionReleases, rCourseItem, rItemMove}, []string{rItemMove}, Annotations{IdempotentHint: true, OpenWorldHint: true},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				m, err := c.send(ctx, rItemMove, ids2(args, "id", "course_id", "iid", "item_id"), pick(args, "section_id", "position"))
				if err != nil {
					return nil, "", err
				}
				return keep(m, "item"), "Élément déplacé.", nil
			}), movePreview), moveRisky),
		confirmed(write("item_delete", "Delete a course item",
			"Delete an item of a course (a file item's file is released). Classes that released its section lose it. Always confirmed by the professor first.",
			input(Schema{"course_id": courseIDArg, "item_id": itemArg}, "course_id", "item_id"),
			output(Schema{"item_id": str("The deleted item's id."), "status": str("deleted")}, "item_id", "status"),
			[]string{rSections, rSectionReleases, rCourseItem, rItemDelete}, []string{rItemDelete}, Annotations{DestructiveHint: true, OpenWorldHint: true},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				if _, err := c.send(ctx, rItemDelete, ids2(args, "id", "course_id", "iid", "item_id"), nil); err != nil {
					return nil, "", err
				}
				return map[string]any{"item_id": argStr(args, "item_id"), "status": "deleted"}, "Élément supprimé.", nil
			}),
			func(ctx context.Context, c *Call, args map[string]any) (*Preview, error) {
				cid := argStr(args, "course_id")
				m, err := c.get(ctx, rCourseItem, ids2(args, "id", "course_id", "iid", "item_id"), nil)
				if err != nil {
					return nil, err
				}
				it, _ := m["item"].(map[string]any)
				n, err := sectionNode(ctx, c, cid, argStr(it, "section_id"))
				if err != nil {
					return nil, err
				}
				k, err := releases(ctx, c, cid, argStr(it, "section_id"))
				if err != nil {
					return nil, err
				}
				msg := "Supprimer définitivement l'élément « " + argStr(it, "title") + " » de « " + argStr(n, "title") + " »."
				switch {
				case k < 0:
					msg += " Les classes du propriétaire du cours qui ont publié cette section le perdraient."
				case k > 0:
					msg += " La section est publiée dans " + plural(k, "classe", "classes") + " : leurs étudiants ne le verront plus."
				}
				return &Preview{Message: msg, Details: map[string]any{"course_id": cid, "item_id": argStr(args, "item_id"), "kind": it["kind"], "classes": k}}, nil
			}),
		withRisk(withPreview(write("questions_update", "Edit a bank question",
			"Change a question of a course's bank: only the fields given change (its kind does not). Giving choices replaces them all. Quizzes that use the question show the change; when a quiz students already opened uses it, the call is confirmed by the professor first.",
			input(merge(Schema{"course_id": courseIDArg, "question_id": questionArg}, questionFields()), "course_id", "question_id"),
			output(Schema{"question": object("The question.")}, "question"),
			[]string{rQuestion, rQuestionUses, rQuestionUpdate}, []string{rQuestionUpdate}, Annotations{IdempotentHint: true, OpenWorldHint: true},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				if len(pick(args, questionKeys...)) == 0 {
					return nil, "", toolErr("invalid_argument", "give at least one field to change")
				}
				path := ids2(args, "id", "course_id", "qid", "question_id")
				cur, err := c.get(ctx, rQuestion, path, nil)
				if err != nil {
					return nil, "", err
				}
				qm, _ := cur["question"].(map[string]any)
				m, err := c.send(ctx, rQuestionUpdate, path, questionMerge(qm, args))
				if err != nil {
					return nil, "", err
				}
				return keep(m, "question"), "Question mise à jour.", nil
			}),
			func(ctx context.Context, c *Call, args map[string]any) (*Preview, error) {
				m, err := c.get(ctx, rQuestion, ids2(args, "id", "course_id", "qid", "question_id"), nil)
				if err != nil {
					return nil, err
				}
				qm, _ := m["question"].(map[string]any)
				_, n, err := questionOpened(ctx, c, args)
				if err != nil {
					return nil, err
				}
				msg := "Modifier la question " + promptStart(qm) + "."
				if n < 0 {
					msg += " Elle est peut-être utilisée par des quiz déjà ouverts aux étudiants : ils verraient la modification."
				} else {
					msg += " Elle est utilisée par " + plural(n, "quiz déjà ouvert", "quiz déjà ouverts") + " aux étudiants : ils verront la modification."
				}
				return &Preview{Message: msg, Details: map[string]any{"course_id": argStr(args, "course_id"), "question_id": argStr(args, "question_id"), "opened_quizzes": n}}, nil
			}),
			func(ctx context.Context, c *Call, args map[string]any) (bool, error) {
				risky, _, err := questionOpened(ctx, c, args)
				return risky, err
			}),
		confirmed(write("questions_delete", "Delete bank questions",
			"Delete questions from a course's bank. A question a quiz uses is refused (question_in_use) and listed in errors; the others are deleted. Always confirmed by the professor first.",
			input(Schema{"course_id": courseIDArg,
				"question_ids": Schema{"type": "array", "minItems": 1, "maxItems": maxDeleteQuestions, "items": questionArg, "description": "The questions (1 to 50)."}},
				"course_id", "question_ids"),
			output(Schema{"deleted": Schema{"type": "array", "items": Schema{"type": "string"}, "description": "The deleted questions' ids."},
				"errors": objects("The questions refused (question_id, code).")}, "deleted", "errors"),
			[]string{rCourse, rQuestion, rQuestionDelete}, []string{rQuestionDelete}, Annotations{DestructiveHint: true},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				deleted, refused := []any{}, []any{}
				for _, x := range list(args, "question_ids") {
					qid, _ := x.(string)
					if _, err := c.send(ctx, rQuestionDelete, map[string]string{"id": argStr(args, "course_id"), "qid": qid}, nil); err != nil {
						te := asToolError(ctx, c.tool, err)
						code := te.APICode
						if code == "" {
							code = te.Code
						}
						refused = append(refused, map[string]any{"question_id": qid, "code": code})
						continue
					}
					deleted = append(deleted, qid)
				}
				return map[string]any{"deleted": deleted, "errors": refused}, plural(len(deleted), "question supprimée", "questions supprimées") + ", " + plural(len(refused), "refusée.", "refusées."), nil
			}),
			func(ctx context.Context, c *Call, args map[string]any) (*Preview, error) {
				title, err := courseTitle(ctx, c, argStr(args, "course_id"))
				if err != nil {
					return nil, err
				}
				var starts []string
				for _, x := range list(args, "question_ids") {
					qid, _ := x.(string)
					m, err := c.get(ctx, rQuestion, map[string]string{"id": argStr(args, "course_id"), "qid": qid}, nil)
					if err != nil {
						return nil, err
					}
					if len(starts) < 5 {
						qm, _ := m["question"].(map[string]any)
						starts = append(starts, promptStart(qm))
					}
				}
				n := length(args, "question_ids")
				msg := "Supprimer définitivement " + plural(n, "question", "questions") + " de la banque du cours « " + title + " » : " + strings.Join(starts, ", ")
				if n > len(starts) {
					msg += "…"
				}
				return &Preview{Message: msg + ". Une question utilisée par un quiz ne sera pas supprimée.",
					Details: map[string]any{"course_id": argStr(args, "course_id"), "questions": n}}, nil
			}),
		withRisk(withPreview(write("quiz_update", "Update a quiz's settings",
			"Change a quiz's title and settings (dates, time limit, attempts, scoring, navigation, shuffling, category). Only the settings given change. When the quiz is no longer a draft its students may see the change: the call is confirmed by the professor first.",
			input(merge(Schema{"class_id": classArg, "quiz_id": quizArg, "title": titleArg("The new title.")}, quizSettingProps()), "class_id", "quiz_id"),
			output(Schema{"quiz": object("The quiz.")}, "quiz"),
			[]string{rMe, rClass, rOverview, rQuiz, rQuizUpdate}, []string{rQuizUpdate}, Annotations{IdempotentHint: true, OpenWorldHint: true},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				if len(pick(args, append([]string{"title"}, quizSettingKeys...)...)) == 0 {
					return nil, "", toolErr("invalid_argument", "give at least one setting to change")
				}
				cur, err := c.get(ctx, rQuiz, ids2(args, "id", "class_id", "qid", "quiz_id"), nil)
				if err != nil {
					return nil, "", err
				}
				q, _ := cur["quiz"].(map[string]any)
				if t, ok := args["title"]; ok {
					q["title"] = t
				}
				m, err := quizSettings(ctx, c, args, q)
				if err != nil {
					return nil, "", err
				}
				return quizOut(m), "Quiz mis à jour.", nil
			}),
			func(ctx context.Context, c *Call, args map[string]any) (*Preview, error) {
				title, ov, err := classPreview(ctx, c, argStr(args, "class_id"))
				if err != nil {
					return nil, err
				}
				m, err := c.get(ctx, rQuiz, ids2(args, "id", "class_id", "qid", "quiz_id"), nil)
				if err != nil {
					return nil, err
				}
				q, _ := m["quiz"].(map[string]any)
				state := map[string]string{"scheduled": "programmé", "open": "ouvert", "closed": "fermé"}[argStr(q, "state")]
				if state == "" {
					state = argStr(q, "state")
				}
				return &Preview{Message: "Modifier les réglages du quiz « " + argStr(q, "title") + " » (" + state + ") de la classe « " + title + " » : les " +
					plural(countOf(ov, "students"), "étudiant", "étudiants") + " peuvent voir le changement.",
					Details: map[string]any{"class_id": argStr(args, "class_id"), "quiz_id": argStr(args, "quiz_id"), "state": q["state"]}}, nil
			}),
			func(ctx context.Context, c *Call, args map[string]any) (bool, error) {
				m, err := c.get(ctx, rQuiz, ids2(args, "id", "class_id", "qid", "quiz_id"), nil)
				if err != nil {
					return false, err
				}
				q, _ := m["quiz"].(map[string]any)
				return q["state"] != "draft", nil
			}),
		bulky(write("quiz_questions_add", "Add bank questions to a quiz",
			"Add questions already in the class's course bank to the end of a draft or scheduled quiz, each with its points (default: the question's own). More than 20 at once is confirmed by the professor first.",
			input(Schema{"class_id": classArg, "quiz_id": quizArg,
				"questions": Schema{"type": "array", "minItems": 1, "maxItems": maxQuizQuestions, "description": "The questions (1 to 50).",
					"items": Schema{"type": "object", "additionalProperties": false, "required": []string{"question_id"},
						"properties": Schema{"question_id": questionArg,
							"points": Schema{"type": "number", "exclusiveMinimum": 0, "maximum": 100, "description": "Its points in the quiz."}}}}},
				"class_id", "quiz_id", "questions"),
			output(Schema{"quiz": object("The quiz with its questions.")}, "quiz"),
			[]string{rClass, rOverview, rQuiz, rQuestion, rQuizItems}, []string{rQuizItems}, Annotations{},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				cl, err := c.get(ctx, rClass, class(args), nil)
				if err != nil {
					return nil, "", err
				}
				cm, _ := cl["class"].(map[string]any)
				q, err := editableQuiz(ctx, c, args)
				if err != nil {
					return nil, "", err
				}
				items := quizLayout(q)
				for _, x := range list(args, "questions") {
					xm := x.(map[string]any)
					pts := xm["points"]
					if pts == nil {
						// The question's own points; read in the class's
						// course, so another course's question is refused.
						m, err := c.get(ctx, rQuestion, map[string]string{"id": argStr(cm, "course_id"), "qid": argStr(xm, "question_id")}, nil)
						if err != nil {
							return nil, "", withDetail(ctx, c.tool, err, "question_id", xm["question_id"])
						}
						qm, _ := m["question"].(map[string]any)
						pts = qm["points"]
					}
					items = append(items, map[string]any{"question_id": xm["question_id"], "points": pts})
				}
				m, err := saveLayout(ctx, c, args, q, items)
				if err != nil {
					return nil, "", err
				}
				return quizOut(m), plural(length(args, "questions"), "question ajoutée au quiz.", "questions ajoutées au quiz."), nil
			}),
			func(args map[string]any) int { return length(args, "questions") },
			func(ctx context.Context, c *Call, args map[string]any) (*Preview, error) {
				title, _, err := classPreview(ctx, c, argStr(args, "class_id"))
				if err != nil {
					return nil, err
				}
				q, err := editableQuiz(ctx, c, args)
				if err != nil {
					return nil, err
				}
				return &Preview{Message: "Ajouter " + plural(length(args, "questions"), "question de la banque", "questions de la banque") + " au quiz « " +
					argStr(q, "title") + " » de la classe « " + title + " ».",
					Details: map[string]any{"class_id": argStr(args, "class_id"), "quiz_id": argStr(args, "quiz_id"), "questions": length(args, "questions")}}, nil
			}),
		confirmed(write("assignment_delete", "Delete an assignment",
			"Delete an assignment of a class, with its gradebook column. An assignment with submissions is refused (has_submissions). Always confirmed by the professor first.",
			input(Schema{"class_id": classArg, "assignment_id": assignmentArg}, "class_id", "assignment_id"),
			output(Schema{"assignment_id": str("The deleted assignment's id."), "status": str("deleted")}, "assignment_id", "status"),
			[]string{rClass, rOverview, rAssignment, rAssignmentDelete}, []string{rAssignmentDelete}, Annotations{DestructiveHint: true, OpenWorldHint: true},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				if _, err := c.send(ctx, rAssignmentDelete, ids2(args, "id", "class_id", "aid", "assignment_id"), nil); err != nil {
					return nil, "", err
				}
				return map[string]any{"assignment_id": argStr(args, "assignment_id"), "status": "deleted"}, "Devoir supprimé.", nil
			}),
			func(ctx context.Context, c *Call, args map[string]any) (*Preview, error) {
				title, ov, err := classPreview(ctx, c, argStr(args, "class_id"))
				if err != nil {
					return nil, err
				}
				m, err := c.get(ctx, rAssignment, ids2(args, "id", "class_id", "aid", "assignment_id"), nil)
				if err != nil {
					return nil, err
				}
				a, _ := m["assignment"].(map[string]any)
				msg := "Supprimer définitivement le devoir « " + argStr(a, "title") + " » de la classe « " + title + " », avec sa colonne du carnet de notes."
				if st := argStr(a, "state"); st != "" && st != "draft" {
					msg += " Il est publié : les " + plural(countOf(ov, "students"), "étudiant", "étudiants") + " ne le verront plus."
				}
				return &Preview{Message: msg, Details: map[string]any{"class_id": argStr(args, "class_id"), "assignment_id": argStr(args, "assignment_id")}}, nil
			}),
		bulky(withDryRun(write("course_outline_apply", "Build a course outline",
			"Create a whole outline in a course in one call, all or nothing: sections, their chapters and their items (pages with Markdown, links, videos), in order, after the existing sections (or, with parent_id, as chapters of that section). Everything is checked before anything is written; one fault creates nothing (invalid_outline names it). Everything created is hidden from students until material_publish. More than 20 rows (sections, chapters and items together) is confirmed by the professor first. Returns the outline with every id.",
			input(Schema{"course_id": courseIDArg, "parent_id": id("Add the sections as chapters of this section (they then take no chapters)."),
				"sections": Schema{"type": "array", "minItems": 1, "maxItems": 100, "items": outlineNode(true), "description": "The sections (or chapters), in order."}},
				"course_id", "sections"),
			output(Schema{"sections": objects("The outline created, each section, chapter and item with its id."),
				"counts": object("How many sections, chapters and items were created.")}, "sections", "counts"),
			[]string{rCourse, rOutlineCheck, rOutline}, []string{rOutline}, Annotations{},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				m, err := c.send(ctx, rOutline, course(args), outlineBody(args))
				if err != nil {
					return nil, "", err
				}
				return keep(m, "sections", "counts"), "Plan créé : " + countsFR(m) + ", masqués aux étudiants jusqu'à leur publication.", nil
			}), rOutlineCheck),
			outlineRows,
			func(ctx context.Context, c *Call, args map[string]any) (*Preview, error) {
				title, err := courseTitle(ctx, c, argStr(args, "course_id"))
				if err != nil {
					return nil, err
				}
				m, err := c.dryRun(ctx, rOutlineCheck, course(args), outlineBody(args))
				if err != nil {
					return nil, err
				}
				return &Preview{Message: "Créer dans le cours « " + title + " » " + countsFR(m) + ". Tout reste masqué aux étudiants jusqu'à sa publication (material_publish).",
					Details: map[string]any{"course_id": argStr(args, "course_id"), "counts": m["counts"]}}, nil
			}),
	}
}

// questionFields are the fields questions_update takes: questions_add's,
// its kind aside.
func questionFields() Schema {
	props := Schema{}
	for k, v := range questionSchema()["properties"].(Schema) {
		if k != "kind" {
			props[k] = v
		}
	}
	return props
}

// withPreview gives a tool its preview (a riskyIf tool's, set with it).
func withPreview(t *Tool, pv func(context.Context, *Call, map[string]any) (*Preview, error)) *Tool {
	t.preview = pv
	return t
}

// withRisk makes a tool confirmed when risky says so, with its preview.
func withRisk(t *Tool, risky func(context.Context, *Call, map[string]any) (bool, error)) *Tool {
	t.riskyIf = risky
	t.Input["properties"].(Schema)[ArgConfirmationToken] = confirmationArg
	return t
}

// withDryRun declares the routes a tool's preview may dry-run.
func withDryRun(t *Tool, routes ...string) *Tool {
	t.dryRuns = append(t.dryRuns, routes...)
	return t
}
