package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// The web app's routes the phase 2 tools of MCP-T06 run (materials,
// assignments, quizzes, grades).
const (
	rMaterialSet      = "PUT /app/classes/{id}/materials/{sid}"
	rItemUpdate       = "PUT /app/courses/{id}/items/{iid}"
	rAssignmentCreate = "POST /app/classes/{id}/assignments"
	rAssignment       = "GET /app/classes/{id}/assignments/{aid}"
	rAssignmentUpdate = "PUT /app/classes/{id}/assignments/{aid}"
	rAssignmentOpen   = "POST /app/classes/{id}/assignments/{aid}/open"
	rExtensionSet     = "PUT /app/classes/{id}/assignments/{aid}/extensions/{memberId}"
	rExtensionDelete  = "DELETE /app/classes/{id}/assignments/{aid}/extensions/{memberId}"
	rAssignmentGrade  = "PUT /app/classes/{id}/assignments/{aid}/grades/{memberId}"
	rCellGrade        = "PUT /app/classes/{id}/gradebook/columns/{aid}/grades/{mid}"
	rGradesPublish    = "POST /app/classes/{id}/gradebook/publish"
	rGradesFinalize   = "POST /app/classes/{id}/gradebook/finalize"
	rGradesUnfinalize = "POST /app/classes/{id}/gradebook/unfinalize"
	rQuizCreate       = "POST /app/classes/{id}/quizzes"
	rQuizUpdate       = "PUT /app/classes/{id}/quizzes/{qid}"
	rQuizItems        = "PUT /app/classes/{id}/quizzes/{qid}/items"
	rQuizPublish      = "POST /app/classes/{id}/quizzes/{qid}/publish"
	rQuizDelete       = "DELETE /app/classes/{id}/quizzes/{qid}"
	rQuestionCreate   = "POST /app/courses/{id}/questions"
	// localLayout is the institution's wall clock the routes take.
	localLayout = "2006-01-02T15:04"
	// maxGrades bounds grade_set (a grade is one route call), maxNewQuestions
	// questions_add, maxReleaseColumns grades_release and grades_finalize
	// (the routes' bound).
	maxGrades         = 200
	maxNewQuestions   = 50
	maxReleaseColumns = 600
)

var (
	sectionArg  = id("The section's or chapter's id (from materials_list).")
	columnArg   = id("The gradebook column's id (from gradebook_get; an assignment's column has the assignment's id).")
	courseIDArg = id("The course's id (from courses_list).")
	itemArg     = id("The item's id (from course_get).")
	// quizSettingKeys are the settings quiz_create and quiz_publish take.
	quizSettingKeys = []string{"opens_at", "closes_at", "time_limit_minutes", "max_attempts", "scoring_policy", "navigation",
		"shuffle_questions", "shuffle_choices", "category_id"}
)

// localArg is a date and time argument in the institution's time zone.
func localArg(desc string) Schema {
	return Schema{"type": "string", "pattern": `^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$`,
		"description": desc + " Local date and time of the institution, YYYY-MM-DDTHH:MM."}
}

func titleArg(desc string) Schema {
	return Schema{"type": "string", "minLength": 1, "maxLength": 200, "description": desc}
}

func textArg(desc string, max int) Schema {
	return Schema{"type": "string", "maxLength": max, "description": desc}
}

func nullableID(desc string) Schema {
	return Schema{"type": []any{"string", "null"}, "format": "uuid", "description": desc}
}

// zoneOf is the connected institution's time zone (the professor's active
// org is the grant's).
func zoneOf(ctx context.Context, c *Call) (*time.Location, error) {
	m, err := c.get(ctx, rMe, nil, nil)
	if err != nil {
		return nil, err
	}
	acc, _ := m["account"].(map[string]any)
	tz, _ := acc["active_org_timezone"].(string)
	if tz == "" {
		return time.UTC, nil
	}
	return time.LoadLocation(tz)
}

// localOf is an RFC 3339 instant as the routes' local layout in loc ("" for
// none).
func localOf(v any, loc *time.Location) string {
	s, _ := v.(string)
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return ""
	}
	return t.In(loc).Format(localLayout)
}

// wholeMinute reports whether an RFC 3339 instant (or none) is on a whole
// minute, as the routes' local layout keeps it.
func wholeMinute(v any) bool {
	s, _ := v.(string)
	t, err := time.Parse(time.RFC3339Nano, s)
	return err != nil || t.Equal(t.Truncate(time.Minute))
}

// localFR is a local YYYY-MM-DDTHH:MM argument as a French date.
func localFR(s string) string {
	t, err := time.Parse(localLayout, s)
	if err != nil {
		return s
	}
	return t.Format("02/01/2006 à 15:04") + " (heure de l'établissement)"
}

// instantFR is an RFC 3339 instant as a French date in loc.
func instantFR(v any, loc *time.Location) string {
	if s := localOf(v, loc); s != "" {
		return localFR(s)
	}
	return "non fixée"
}

func isNotFound(err error) bool {
	var he *httpx.Error
	return errors.As(err, &he) && he.Status == http.StatusNotFound
}

// withDetail adds k: v to a refusal's details (a tool error).
func withDetail(ctx context.Context, tool string, err error, k string, v any) error {
	te := *asToolError(ctx, tool, err)
	extra := map[string]any{k: v}
	for a, b := range te.Extra {
		extra[a] = b
	}
	te.Extra = extra
	return &te
}

func ids2(args map[string]any, path ...string) map[string]string {
	out := map[string]string{}
	for i := 0; i+1 < len(path); i += 2 {
		out[path[i]] = argStr(args, path[i+1])
	}
	return out
}

// quizOut is a quiz answer for the model: a student's name in its
// extensions is what the student set (untrusted_name).
func quizOut(m map[string]any) map[string]any {
	out := keep(m, "quiz")
	if q, ok := out["quiz"].(map[string]any); ok {
		studentRows(q["extensions"])
	}
	return out
}

// findNode is a section or chapter of the class's materials by id.
func findNode(sections []any, id string) map[string]any {
	for _, s := range sections {
		sm, _ := s.(map[string]any)
		if sm["id"] == id {
			return sm
		}
		if ch, ok := sm["chapters"].([]any); ok {
			if n := findNode(ch, id); n != nil {
				return n
			}
		}
	}
	return nil
}

func teachingWrites() []*Tool {
	return []*Tool{
		confirmed(write("material_publish", "Release course content to a class",
			"Set when a section or chapter of the class's course is released to the class's students: visible now, scheduled (opens_at), per student after they mark an earlier item done (after_item, prerequisite_item_id), or hidden. Students are told when it opens. Always confirmed by the professor first.",
			input(Schema{"class_id": classArg, "section_id": sectionArg,
				"mode":                 enum("visible (now), scheduled (opens_at), after_item (prerequisite_item_id) or hidden.", "visible", "scheduled", "after_item", "hidden"),
				"opens_at":             localArg("With scheduled: when it opens."),
				"prerequisite_item_id": id("With after_item: an item of an earlier section (from course_get) the student must mark done.")},
				"class_id", "section_id", "mode"),
			output(Schema{"release": object("The section's release setting now.")}, "release"),
			[]string{rClass, rOverview, rMaterials, rCourseItem, rMaterialSet}, []string{rMaterialSet}, Annotations{IdempotentHint: true, OpenWorldHint: true},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				m, err := c.send(ctx, rMaterialSet, ids2(args, "id", "class_id", "sid", "section_id"), pick(args, "mode", "opens_at", "prerequisite_item_id"))
				if err != nil {
					return nil, "", err
				}
				msg := map[string]string{"visible": "Contenu visible des étudiants.", "scheduled": "Ouverture programmée.",
					"after_item": "Contenu ouvert à chaque étudiant après l'élément prérequis.", "hidden": "Contenu masqué aux étudiants."}[argStr(args, "mode")]
				return keep(m, "release"), msg, nil
			}),
			func(ctx context.Context, c *Call, args map[string]any) (*Preview, error) {
				title, ov, err := classPreview(ctx, c, argStr(args, "class_id"))
				if err != nil {
					return nil, err
				}
				mats, err := c.get(ctx, rMaterials, class(args), nil)
				if err != nil {
					return nil, err
				}
				n := findNode(list(mats, "sections"), argStr(args, "section_id"))
				if n == nil {
					return nil, httpx.NotFound("not_found")
				}
				if p := argStr(args, "prerequisite_item_id"); p != "" {
					// An item of the class's course, as the route checks
					// (its other rules are the route's).
					cl, err := c.get(ctx, rClass, class(args), nil)
					if err != nil {
						return nil, err
					}
					cm, _ := cl["class"].(map[string]any)
					if _, err := c.get(ctx, rCourseItem, map[string]string{"id": argStr(cm, "course_id"), "iid": p}, nil); err != nil {
						if isNotFound(err) {
							return nil, httpx.BadRequest("invalid_prerequisite", "prerequisite_item_id must be an item of this course")
						}
						return nil, err
					}
				}
				what := "« " + argStr(n, "title") + " »"
				st := plural(countOf(ov, "students"), "étudiant", "étudiants")
				var msg string
				switch argStr(args, "mode") {
				case "visible":
					msg = "Rendre " + what + " visible dès maintenant aux " + st + " de la classe « " + title + " », qui en seront informés."
				case "scheduled":
					msg = "Programmer l'ouverture de " + what + " le " + localFR(argStr(args, "opens_at")) + " pour les " + st + " de la classe « " + title + " », qui en seront informés."
				case "after_item":
					msg = "Ouvrir " + what + " à chaque étudiant de la classe « " + title + " » dès qu'il aura terminé l'élément prérequis."
				default:
					msg = "Masquer " + what + " aux étudiants de la classe « " + title + " »."
				}
				return &Preview{Message: msg, Details: map[string]any{"class_id": argStr(args, "class_id"), "section_id": argStr(args, "section_id"),
					"mode": argStr(args, "mode"), "students": countOf(ov, "students")}}, nil
			}),
		write("material_update", "Edit a course item",
			"Change a page, link or video item of one of the professor's courses, or of a course shared with them with the edit role: its title, a page's text (Markdown) or a link's address. Classes that released its section show the change at once. A file item keeps its file.",
			input(Schema{"course_id": courseIDArg, "item_id": itemArg, "title": titleArg("The item's new title."),
				"body_md": textArg("A page's new text (Markdown, at most 100,000 characters).", 100000),
				"url":     textArg("A link's or video's new address (http or https).", 2000)}, "course_id", "item_id"),
			output(Schema{"item": object("The item.")}, "item"), []string{rCourseItem, rItemUpdate}, []string{rItemUpdate},
			Annotations{IdempotentHint: true, OpenWorldHint: true},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				body := pick(args, "title", "body_md", "url")
				if len(body) == 0 {
					return nil, "", toolErr("invalid_argument", "give at least one of title, body_md, url")
				}
				path := ids2(args, "id", "course_id", "iid", "item_id")
				cur, err := c.get(ctx, rCourseItem, path, nil)
				if err != nil {
					return nil, "", err
				}
				it, _ := cur["item"].(map[string]any)
				if _, ok := body["title"]; !ok {
					body["title"] = it["title"]
				}
				if _, ok := body["url"]; !ok {
					if u, ok := it["url"].(string); ok {
						body["url"] = u
					}
				}
				m, err := c.send(ctx, rItemUpdate, path, body)
				if err != nil {
					return nil, "", err
				}
				return keep(m, "item"), "Élément du cours mis à jour.", nil
			}),
		write("assignment_create", "Create an assignment",
			"Create an assignment in a class, as a draft the students do not see until assignment_publish. Its gradebook column is created with it.",
			input(Schema{"class_id": classArg, "title": titleArg("The assignment's title."),
				"max_points":  Schema{"type": "number", "exclusiveMinimum": 0, "maximum": 1000, "description": "Points the assignment is graded on."},
				"category_id": nullableID("The gradebook category (from gradebook_get), or null."),
				"opens_at":    localArg("When students may see and submit it (default: as soon as it is published)."),
				"closes_at":   localArg("The due date."),
				"body_md":     textArg("The instructions (Markdown, at most 100,000 characters).", 100000)},
				"class_id", "title", "max_points", "closes_at"),
			output(Schema{"assignment": object("The assignment (a draft).")}, "assignment"), []string{rAssignmentCreate}, []string{rAssignmentCreate},
			Annotations{},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				body := map[string]any{"title": args["title"], "max_points": args["max_points"], "category_id": args["category_id"],
					"opens_at": argStr(args, "opens_at"), "closes_at": args["closes_at"], "body_md": argStr(args, "body_md")}
				m, err := c.send(ctx, rAssignmentCreate, class(args), body)
				if err != nil {
					return nil, "", err
				}
				return keep(m, "assignment"), "Devoir « " + argStr(args, "title") + " » créé en brouillon : les étudiants ne le voient pas avant sa publication.", nil
			}),
		write("assignment_update", "Update an assignment",
			"Change an assignment's title, points, category, opening or due date, or instructions. Only the fields given change (a due date not on a whole minute, as after a manual close, must be given again: conflict date_not_whole_minute). An open assignment's students see the change at once; a due date moved ahead reopens one closed by hand.",
			input(Schema{"class_id": classArg, "assignment_id": assignmentArg, "title": titleArg("The new title."),
				"max_points":  Schema{"type": "number", "exclusiveMinimum": 0, "maximum": 1000, "description": "Points the assignment is graded on."},
				"category_id": nullableID("The gradebook category (from gradebook_get), or null."),
				"opens_at":    Schema{"type": "string", "pattern": `^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2})?$`, "description": "When students may see it, local date and time of the institution (YYYY-MM-DDTHH:MM), or \"\" for no opening date."},
				"closes_at":   localArg("The due date."),
				"body_md":     textArg("The instructions (Markdown).", 100000)}, "class_id", "assignment_id"),
			output(Schema{"assignment": object("The assignment.")}, "assignment"), []string{rMe, rAssignment, rAssignmentUpdate}, []string{rAssignmentUpdate},
			Annotations{IdempotentHint: true, OpenWorldHint: true},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				change := pick(args, "title", "max_points", "category_id", "opens_at", "closes_at", "body_md")
				if len(change) == 0 {
					return nil, "", toolErr("invalid_argument", "give at least one field to change")
				}
				path := ids2(args, "id", "class_id", "aid", "assignment_id")
				cur, err := c.get(ctx, rAssignment, path, nil)
				if err != nil {
					return nil, "", err
				}
				loc, err := zoneOf(ctx, c)
				if err != nil {
					return nil, "", err
				}
				a, _ := cur["assignment"].(map[string]any)
				// The route takes dates to the minute: a date left as it is
				// must be on a whole minute (a manual close sets the due
				// date to its second), or the update would move it.
				for _, k := range []string{"opens_at", "closes_at"} {
					if _, given := change[k]; !given && !wholeMinute(a[k]) {
						return nil, "", &ToolError{Code: "conflict", APICode: "date_not_whole_minute",
							Message: "the assignment's " + k + " is not on a whole minute, which the update cannot keep: give " + k + " too (YYYY-MM-DDTHH:MM)"}
					}
				}
				body := map[string]any{"title": a["title"], "max_points": a["max_points"], "category_id": a["category_id"],
					"opens_at": localOf(a["opens_at"], loc), "closes_at": localOf(a["closes_at"], loc), "body_md": a["body_md"]}
				for k, v := range change {
					body[k] = v
				}
				m, err := c.send(ctx, rAssignmentUpdate, path, body)
				if err != nil {
					return nil, "", err
				}
				return keep(m, "assignment"), "Devoir mis à jour.", nil
			}),
		confirmed(write("assignment_publish", "Publish an assignment",
			"Publish a draft assignment: its students see it from its opening date and may submit until its due date. Always confirmed by the professor first.",
			input(Schema{"class_id": classArg, "assignment_id": assignmentArg}, "class_id", "assignment_id"),
			output(Schema{"assignment": object("The assignment.")}, "assignment"),
			[]string{rMe, rClass, rOverview, rAssignment, rAssignmentOpen}, []string{rAssignmentOpen}, Annotations{IdempotentHint: true, OpenWorldHint: true},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				m, err := c.send(ctx, rAssignmentOpen, ids2(args, "id", "class_id", "aid", "assignment_id"), nil)
				if err != nil {
					return nil, "", err
				}
				return keep(m, "assignment"), "Devoir publié.", nil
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
				loc, err := zoneOf(ctx, c)
				if err != nil {
					return nil, err
				}
				a, _ := m["assignment"].(map[string]any)
				from := "dès maintenant"
				if a["opens_at"] != nil {
					from = "à partir du " + instantFR(a["opens_at"], loc)
				}
				return &Preview{Message: "Publier le devoir « " + argStr(a, "title") + " » de la classe « " + title + " » : les " +
					plural(countOf(ov, "students"), "étudiant", "étudiants") + " le verront " + from + ", à rendre avant le " + instantFR(a["closes_at"], loc) + ".",
					Details: map[string]any{"class_id": argStr(args, "class_id"), "assignment_id": argStr(args, "assignment_id"), "students": countOf(ov, "students")}}, nil
			}),
		write("extension_grant", "Extend an assignment for a student",
			"Give one student of a class more time on an open assignment: until a date after its due date (within a year), or until null to remove the extension. The student is told.",
			input(Schema{"class_id": classArg, "assignment_id": assignmentArg, "member_id": memberArg,
				"until": Schema{"type": []any{"string", "null"}, "pattern": `^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$`,
					"description": "The new deadline, local date and time of the institution (YYYY-MM-DDTHH:MM), after the due date; null removes the extension."}},
				"class_id", "assignment_id", "member_id", "until"),
			output(Schema{"extension": nullableObject("The extension (member_id, until), or null when removed.")}, "extension"),
			[]string{rExtensionSet, rExtensionDelete}, []string{rExtensionSet, rExtensionDelete}, Annotations{IdempotentHint: true, OpenWorldHint: true},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				path := ids2(args, "id", "class_id", "aid", "assignment_id", "memberId", "member_id")
				if args["until"] == nil {
					m, err := c.send(ctx, rExtensionDelete, path, nil)
					if err != nil {
						return nil, "", err
					}
					return map[string]any{"extension": m["extension"]}, "Prolongation retirée.", nil
				}
				m, err := c.send(ctx, rExtensionSet, path, pick(args, "until"))
				if err != nil {
					return nil, "", err
				}
				return map[string]any{"extension": m["extension"]}, "Prolongation accordée jusqu'au " + localFR(argStr(args, "until")) + ".", nil
			}),
		write("quiz_create", "Create a quiz",
			"Create a quiz in a class, as a draft the students do not see until quiz_publish; add its questions with questions_add. Settings left out keep the defaults.",
			input(merge(Schema{"class_id": classArg, "title": titleArg("The quiz's title.")}, quizSettingProps()), "class_id", "title"),
			output(Schema{"quiz": object("The quiz (a draft).")}, "quiz"), []string{rMe, rQuizCreate, rQuizUpdate}, []string{rQuizCreate, rQuizUpdate},
			Annotations{},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				m, err := c.send(ctx, rQuizCreate, class(args), pick(args, "title"))
				if err != nil {
					return nil, "", err
				}
				q, _ := m["quiz"].(map[string]any)
				qid := argStr(q, "id")
				if len(pick(args, quizSettingKeys...)) > 0 {
					if m, err = quizSettings(ctx, c, args, q); err != nil {
						// The quiz is saved, its settings not: say so.
						return nil, "", withDetail(ctx, c.tool, partial(ctx, c.tool, err, []string{"quiz created (draft), settings not saved"}), "quiz_id", qid)
					}
				}
				return quizOut(m), "Quiz « " + argStr(args, "title") + " » créé en brouillon.", nil
			}),
		bulky(write("questions_add", "Add questions to a quiz",
			"Write new questions into the class's course question bank and add them at the end of a draft or scheduled quiz. Kinds: single, multiple (choices with correct marks), true_false (value), numeric (number, tolerance), short_text (accepted answers), essay. More than 20 at once is confirmed by the professor first.",
			input(Schema{"class_id": classArg, "quiz_id": quizArg,
				"questions": Schema{"type": "array", "minItems": 1, "maxItems": maxNewQuestions, "description": "The questions (1 to 50).", "items": questionSchema()}},
				"class_id", "quiz_id", "questions"),
			output(Schema{"quiz": object("The quiz with its questions."), "question_ids": Schema{"type": "array", "items": Schema{"type": "string"}, "description": "The new questions' ids."}},
				"quiz", "question_ids"),
			[]string{rClass, rOverview, rQuiz, rQuestionCreate, rQuizItems}, []string{rQuestionCreate, rQuizItems}, Annotations{},
			questionsAdd),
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
				return &Preview{Message: "Ajouter " + plural(length(args, "questions"), "question", "questions") + " à la banque du cours et au quiz « " +
					argStr(q, "title") + " » de la classe « " + title + " ».",
					Details: map[string]any{"class_id": argStr(args, "class_id"), "quiz_id": argStr(args, "quiz_id"), "questions": length(args, "questions")}}, nil
			}),
		confirmed(write("quiz_publish", "Publish a quiz",
			"Publish a draft quiz that has questions: it opens to the class's students at opens_at and closes at closes_at (the students are told when it opens). opens_at, closes_at and time_limit_minutes, when given, are saved first. Always confirmed by the professor first.",
			input(Schema{"class_id": classArg, "quiz_id": quizArg, "opens_at": localArg("When it opens."), "closes_at": localArg("When it closes (in the future)."),
				"time_limit_minutes": Schema{"type": []any{"integer", "null"}, "minimum": 1, "maximum": 480, "description": "Time limit of an attempt (1 to 480 minutes), or null for none."}},
				"class_id", "quiz_id"),
			output(Schema{"quiz": object("The quiz.")}, "quiz"),
			[]string{rMe, rClass, rOverview, rQuiz, rQuizUpdate, rQuizPublish}, []string{rQuizUpdate, rQuizPublish}, Annotations{OpenWorldHint: true},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				path := ids2(args, "id", "class_id", "qid", "quiz_id")
				var applied []string
				cur, err := c.get(ctx, rQuiz, path, nil)
				if err != nil {
					return nil, "", err
				}
				q, _ := cur["quiz"].(map[string]any)
				// What the publish would refuse is refused before any setting
				// is saved.
				if err := publishable(ctx, c, args, q); err != nil {
					return nil, "", err
				}
				if len(pick(args, "opens_at", "closes_at", "time_limit_minutes")) > 0 {
					if _, err := quizSettings(ctx, c, args, q); err != nil {
						return nil, "", err
					}
					applied = []string{"settings"}
				}
				m, err := c.send(ctx, rQuizPublish, path, nil)
				if err != nil {
					return nil, "", partial(ctx, c.tool, err, applied)
				}
				return quizOut(m), "Quiz publié.", nil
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
				if err := publishable(ctx, c, args, q); err != nil {
					return nil, err
				}
				loc, err := zoneOf(ctx, c)
				if err != nil {
					return nil, err
				}
				opens, closes := instantFR(q["opens_at"], loc), instantFR(q["closes_at"], loc)
				if s := argStr(args, "opens_at"); s != "" {
					opens = localFR(s)
				}
				if s := argStr(args, "closes_at"); s != "" {
					closes = localFR(s)
				}
				n, _ := q["questions"].(float64)
				return &Preview{Message: "Publier le quiz « " + argStr(q, "title") + " » (" + plural(int(n), "question", "questions") + ") de la classe « " + title +
					" » : ouvert du " + opens + " au " + closes + " ; les " + plural(countOf(ov, "students"), "étudiant", "étudiants") + " seront informés à l'ouverture.",
					Details: map[string]any{"class_id": argStr(args, "class_id"), "quiz_id": argStr(args, "quiz_id"), "students": countOf(ov, "students")}}, nil
			}),
		confirmed(write("quiz_delete", "Delete a quiz",
			"Delete a quiz that is a draft or scheduled (not yet open: no student has answered it). Always confirmed by the professor first.",
			input(Schema{"class_id": classArg, "quiz_id": quizArg}, "class_id", "quiz_id"),
			output(Schema{"quiz_id": str("The deleted quiz's id."), "status": str("deleted")}, "quiz_id", "status"),
			[]string{rClass, rOverview, rQuiz, rQuizDelete}, []string{rQuizDelete}, Annotations{DestructiveHint: true},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				if _, err := c.send(ctx, rQuizDelete, ids2(args, "id", "class_id", "qid", "quiz_id"), nil); err != nil {
					return nil, "", err
				}
				return map[string]any{"quiz_id": argStr(args, "quiz_id"), "status": "deleted"}, "Quiz supprimé.", nil
			}),
			func(ctx context.Context, c *Call, args map[string]any) (*Preview, error) {
				title, _, err := classPreview(ctx, c, argStr(args, "class_id"))
				if err != nil {
					return nil, err
				}
				m, err := c.get(ctx, rQuiz, ids2(args, "id", "class_id", "qid", "quiz_id"), nil)
				if err != nil {
					return nil, err
				}
				q, _ := m["quiz"].(map[string]any)
				state := argStr(q, "state")
				if state != "draft" && state != "scheduled" {
					return nil, httpx.Conflict("quiz_locked", "the quiz is "+state+": this can no longer change")
				}
				n, _ := q["questions"].(float64)
				return &Preview{Message: "Supprimer le quiz « " + argStr(q, "title") + " » (" + plural(int(n), "question", "questions") + ", " +
					map[string]string{"draft": "brouillon", "scheduled": "programmé"}[state] + ") de la classe « " + title + " ». Les questions restent dans la banque du cours.",
					Details: map[string]any{"class_id": argStr(args, "class_id"), "quiz_id": argStr(args, "quiz_id"), "state": state}}, nil
			}),
		gradesRisky(bulky(write("grade_set", "Enter grades",
			"Enter students' grades in a gradebook column: an assignment's (with an optional comment to the student; the class's late penalty applies as in the grading queue) or another manual column's. null empties a cell. A quiz's grades are not set here. Saving grades neither counts them in the gradebook's averages (grades_finalize) nor shows them to students (grades_release). If the column's grades are released, students see the change at once. A grade graded with a rubric keeps its rubric scores: its new points must be their total (else it is refused, rubric_graded). Confirmed by the professor first when the column is released, when the class releases grades automatically, or for more than 20 grades.",
			input(Schema{"class_id": classArg, "column_id": columnArg,
				"grades": Schema{"type": "array", "minItems": 1, "maxItems": maxGrades, "description": "The grades (1 to 200).",
					"items": Schema{"type": "object", "additionalProperties": false, "required": []string{"member_id", "value"},
						"properties": Schema{"member_id": memberArg,
							"value":   Schema{"type": []any{"number", "null"}, "minimum": 0, "description": "Points, 0 to the column's points (two decimals), or null to empty the cell."},
							"comment": textArg("An assignment's comment to the student (at most 2,000 characters); left out, the current comment stays.", 2000)}}}},
				"class_id", "column_id", "grades"),
			output(Schema{"grades": objects("The grades saved (member_id, value, late_penalty when the late rule took points off)."),
				"errors": objects("The grades refused, with their error code."), "updated": Schema{"type": "integer", "description": "How many grades were saved."}},
				"grades", "errors", "updated"),
			[]string{rClass, rOverview, rGradebook, rGradingQueue, rAssignmentGrade, rCellGrade}, []string{rAssignmentGrade, rCellGrade},
			Annotations{IdempotentHint: true, OpenWorldHint: true}, gradeSet),
			func(args map[string]any) int { return length(args, "grades") },
			func(ctx context.Context, c *Call, args map[string]any) (*Preview, error) {
				title, _, err := classPreview(ctx, c, argStr(args, "class_id"))
				if err != nil {
					return nil, err
				}
				col, gb, err := gradebookColumn(ctx, c, args)
				if err != nil {
					return nil, err
				}
				msg := "Saisir " + plural(length(args, "grades"), "note", "notes") + " dans la colonne « " + argStr(col, "title") + " » de la classe « " + title + " »."
				auto := autoReleases(gb, col)
				switch {
				case col["published_at"] != nil:
					msg += " Les notes de cette colonne sont publiées : les étudiants verront ces changements immédiatement."
				case auto:
					msg += " La classe publie les notes automatiquement : une fois la colonne complète, ces notes deviendront visibles des étudiants sans autre confirmation."
				}
				return &Preview{Message: msg, Details: map[string]any{"class_id": argStr(args, "class_id"), "column_id": argStr(args, "column_id"),
					"grades": length(args, "grades"), "released": col["published_at"] != nil, "auto_release": auto}}, nil
			})),
		confirmed(write("grades_release", "Release grades to students",
			"Release (publish) the grades of gradebook columns to the class's students: each student with something to see is notified, and e-mailed when the institution sends it (never a grade in the e-mail). Releasing does not count the grades in the averages: that is grades_finalize, a separate switch. Columns already released are left alone. A column with work still to grade is refused unless include_ungraded is true. Always confirmed by the professor first.",
			input(Schema{"class_id": classArg,
				"column_ids":       Schema{"type": "array", "minItems": 1, "maxItems": maxReleaseColumns, "items": columnArg, "description": "The columns to release (from gradebook_get)."},
				"include_ungraded": boolean("Release even columns with submitted work not graded yet (those cells stay out of the averages).")},
				"class_id", "column_ids"),
			output(Schema{"published": Schema{"type": "integer", "description": "How many columns this call released."},
				"notified": Schema{"type": "integer", "description": "Students told."}}, "published", "notified"),
			[]string{rClass, rOverview, rGradebook, rGradesPublish}, []string{rGradesPublish}, Annotations{OpenWorldHint: true},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				inc, _ := argBool(args, "include_ungraded")
				m, err := c.send(ctx, rGradesPublish, class(args), map[string]any{"assessment_ids": args["column_ids"], "confirm_ungraded": inc})
				if err != nil {
					return nil, "", err
				}
				pub, _ := m["published"].(float64)
				n, _ := m["notified"].(float64)
				return map[string]any{"published": int(pub), "notified": int(n)},
					plural(int(pub), "colonne publiée", "colonnes publiées") + ", " + plural(int(n), "étudiant informé.", "étudiants informés."), nil
			}),
			releasePreview),
		confirmed(write("grades_finalize", "Count grades in the gradebook",
			"Add the grades of gradebook columns to the gradebook as final (counted: true), so they count in the averages, or take them back out as provisional (counted: false; the grades stay). This is separate from releasing them to students (grades_release): final grades students cannot see stay hidden from them, and nobody is told. A new column starts provisional. A column with work still to grade is refused unless include_ungraded is true. Always confirmed by the professor first.",
			input(Schema{"class_id": classArg,
				"column_ids":       Schema{"type": "array", "minItems": 1, "maxItems": maxReleaseColumns, "items": columnArg, "description": "The columns (from gradebook_get; final_at null is a provisional column)."},
				"counted":          boolean("true (the default): count the columns' grades in the averages; false: take them out (provisional)."),
				"include_ungraded": boolean("Count even columns with submitted work not graded yet (those cells stay out of the averages).")},
				"class_id", "column_ids"),
			output(Schema{"changed": Schema{"type": "integer", "description": "How many columns this call changed."},
				"provisional": Schema{"type": "integer", "description": "Columns of the gradebook still provisional (not counted)."}}, "changed", "provisional"),
			[]string{rClass, rOverview, rGradebook, rGradesFinalize, rGradesUnfinalize}, []string{rGradesFinalize, rGradesUnfinalize}, Annotations{IdempotentHint: true},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				body := map[string]any{"assessment_ids": args["column_ids"]}
				route := rGradesUnfinalize
				if counted(args) {
					inc, _ := argBool(args, "include_ungraded")
					body["confirm_ungraded"], route = inc, rGradesFinalize
				}
				m, err := c.send(ctx, route, class(args), body)
				if err != nil {
					return nil, "", err
				}
				n, _ := m["changed"].(float64)
				summary, _ := m["summary"].(map[string]any)
				left, _ := summary["provisional"].(float64)
				msg := plural(int(n), "colonne ajoutée au carnet.", "colonnes ajoutées au carnet.")
				if route == rGradesUnfinalize {
					msg = plural(int(n), "colonne retirée du carnet.", "colonnes retirées du carnet.")
				}
				return map[string]any{"changed": int(n), "provisional": int(left)}, msg, nil
			}),
			finalizePreview),
	}
}

// counted is grades_finalize's direction: true unless counted is false.
func counted(args map[string]any) bool {
	v, ok := argBool(args, "counted")
	return v || !ok
}

func quizSettingProps() Schema {
	return Schema{
		"opens_at":           localArg("When it opens."),
		"closes_at":          localArg("When it closes."),
		"time_limit_minutes": Schema{"type": []any{"integer", "null"}, "minimum": 1, "maximum": 480, "description": "Time limit of an attempt (1 to 480 minutes), or null for none."},
		"max_attempts":       integer("Attempts allowed (1 to 10).", 1, 10),
		"scoring_policy":     enum("Which attempt counts.", "best", "last", "average"),
		"navigation":         enum("free (any order) or sequential.", "free", "sequential"),
		"shuffle_questions":  boolean("Shuffle the questions for each student."),
		"shuffle_choices":    boolean("Shuffle the choices for each student."),
		"category_id":        nullableID("The gradebook category (from gradebook_get), or null."),
	}
}

// quizSettings saves the quiz's settings: the route takes them all, so the
// quiz's own (q, as the route answers it) with the call's over them.
func quizSettings(ctx context.Context, c *Call, args, q map[string]any) (map[string]any, error) {
	loc, err := zoneOf(ctx, c)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"title": q["title"], "category_id": q["category_id"], "opens_at": localOf(q["opens_at"], loc),
		"closes_at": localOf(q["closes_at"], loc), "time_limit_minutes": q["time_limit_minutes"], "max_attempts": q["max_attempts"],
		"scoring_policy": q["scoring_policy"], "navigation": q["navigation"], "shuffle_questions": q["shuffle_questions"],
		"shuffle_choices": q["shuffle_choices"], "score_rounding": q["score_rounding"]}
	for k, v := range pick(args, quizSettingKeys...) {
		body[k] = v
	}
	return c.send(ctx, rQuizUpdate, map[string]string{"id": argStr(args, "class_id"), "qid": argStr(q, "id")}, body)
}

// publishable checks quiz q (as the route answers it) as its publish route
// would once the call's dates are saved: a draft (409 already_published),
// with at least one question or draw (409 no_questions), no draw with fewer
// candidates than it draws (409 pool_too_small), and both dates, in order,
// the closing in the future (400 invalid_window).
func publishable(ctx context.Context, c *Call, args, q map[string]any) error {
	if q["state"] != "draft" {
		return httpx.Conflict("already_published", "the quiz is already published")
	}
	if len(list(q, "items"))+len(list(q, "pools")) == 0 {
		return httpx.Conflict("no_questions", "a quiz needs at least one question to be published")
	}
	for _, pl := range list(q, "pools") {
		pm, _ := pl.(map[string]any)
		if n, _ := pm["pick_count"].(float64); float64(len(list(pm, "questions"))) < n {
			return httpx.Conflict("pool_too_small", "a draw has fewer questions than it draws")
		}
	}
	loc, err := zoneOf(ctx, c)
	if err != nil {
		return err
	}
	at := func(k string) *time.Time {
		if s := argStr(args, k); s != "" {
			t, err := time.ParseInLocation(localLayout, s, loc)
			if err != nil {
				return nil
			}
			return &t
		}
		s, _ := q[k].(string)
		t, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			return nil
		}
		return &t
	}
	opens, closes := at("opens_at"), at("closes_at")
	switch {
	case opens == nil || closes == nil:
		return httpx.BadRequest("invalid_window", "a published quiz has an opening and a closing date: give opens_at and closes_at")
	case !closes.After(*opens):
		return httpx.BadRequest("invalid_window", "the quiz closes after it opens")
	case !closes.After(c.s.now()):
		return httpx.BadRequest("invalid_window", "the quiz closes in the future")
	}
	return nil
}

// questionSchema is one new question of questions_add (the bank's form).
func questionSchema() Schema {
	strs := func(desc string, max int) Schema {
		return Schema{"type": "array", "maxItems": max, "items": Schema{"type": "string", "minLength": 1, "maxLength": 200}, "description": desc}
	}
	return Schema{"type": "object", "additionalProperties": false, "required": []string{"kind", "prompt_md"},
		"properties": Schema{
			"kind":      enum("The kind of question.", "single", "multiple", "true_false", "numeric", "short_text", "essay"),
			"prompt_md": Schema{"type": "string", "minLength": 1, "maxLength": 20000, "description": "The question (Markdown)."},
			"points":    Schema{"type": "number", "exclusiveMinimum": 0, "maximum": 100, "description": "Points in the quiz (default 1)."},
			"choices": Schema{"type": "array", "maxItems": 10, "description": "single and multiple: the choices (2 to 10), with correct marks.",
				"items": Schema{"type": "object", "additionalProperties": false, "required": []string{"text", "correct"},
					"properties": Schema{"text": Schema{"type": "string", "minLength": 1, "maxLength": 1000}, "correct": boolean("Whether the choice is right.")}}},
			"partial_credit": boolean("multiple: partial credit."),
			"value":          boolean("true_false: whether the statement is true."),
			"number":         Schema{"type": "number", "description": "numeric: the answer."},
			"tolerance":      Schema{"type": "number", "minimum": 0, "description": "numeric: the accepted margin."},
			"accepted":       strs("short_text: the accepted answers.", 20),
			"max_words":      integer("essay: the most words.", 1, 5000),
			"guidance":       textArg("essay: guidance for the grader.", 5000),
			"tags":           strs("Tags in the bank.", 10),
		}}
}

// editableQuiz reads the class's quiz and refuses one that can no longer
// take questions (the route's rule, checked before any is written).
func editableQuiz(ctx context.Context, c *Call, args map[string]any) (map[string]any, error) {
	m, err := c.get(ctx, rQuiz, ids2(args, "id", "class_id", "qid", "quiz_id"), nil)
	if err != nil {
		return nil, err
	}
	q, _ := m["quiz"].(map[string]any)
	if s := argStr(q, "state"); s != "draft" && s != "scheduled" {
		return nil, httpx.Conflict("quiz_locked", "the quiz is "+s+": this can no longer change")
	}
	return q, nil
}

// questionsAdd writes each question into the class's course bank (one
// transaction each, as the web app's form), then the quiz's layout with
// them at the end. A refusal after a question was written lists those
// written (question_ids), which stay in the bank.
func questionsAdd(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
	cl, err := c.get(ctx, rClass, class(args), nil)
	if err != nil {
		return nil, "", err
	}
	cm, _ := cl["class"].(map[string]any)
	course := argStr(cm, "course_id")
	q, err := editableQuiz(ctx, c, args)
	if err != nil {
		return nil, "", err
	}
	// The layout as it stands, in its order: questions and draws.
	layout := quizLayout(q)
	items := make([]any, 0, len(layout)+length(args, "questions"))
	items = append(items, layout...)
	created := []any{}
	for _, x := range list(args, "questions") {
		xm := x.(map[string]any)
		body := map[string]any{}
		for k, v := range xm {
			if k != "points" {
				body[k] = v
			}
		}
		m, err := c.send(ctx, rQuestionCreate, map[string]string{"id": course}, body)
		if err != nil {
			if len(created) == 0 {
				return nil, "", err
			}
			return nil, "", withDetail(ctx, c.tool, partial(ctx, c.tool, err, []string{plural(len(created), "question written to the bank", "questions written to the bank") + " (question_ids), not added to the quiz"}), "question_ids", created)
		}
		qm, _ := m["question"].(map[string]any)
		created = append(created, qm["id"])
		pts := xm["points"]
		if pts == nil {
			pts = 1.0
		}
		items = append(items, map[string]any{"question_id": qm["id"], "points": pts})
	}
	if beforeLayoutWrite != nil {
		beforeLayoutWrite()
	}
	// The layout route takes the whole layout and checks no version: a quiz
	// edited meanwhile (its layout or its updated_at moved) is not
	// overwritten. This narrows the window to the time between this read
	// and the write; it does not close it.
	again, err := c.get(ctx, rQuiz, ids2(args, "id", "class_id", "qid", "quiz_id"), nil)
	if err == nil {
		now, _ := again["quiz"].(map[string]any)
		if fingerprint(now) != fingerprint(q) {
			err = httpx.Conflict("quiz_changed", "the quiz was edited meanwhile: read it again with quiz_get and add the questions (question_ids are already in the bank)")
		}
	}
	var m map[string]any
	if err == nil {
		m, err = c.send(ctx, rQuizItems, ids2(args, "id", "class_id", "qid", "quiz_id"), map[string]any{"items": items})
	}
	if err != nil {
		return nil, "", withDetail(ctx, c.tool, partial(ctx, c.tool, err, []string{plural(len(created), "question written to the bank", "questions written to the bank") + " (question_ids), not added to the quiz"}), "question_ids", created)
	}
	out := quizOut(m)
	out["question_ids"] = created
	return out, plural(len(created), "question ajoutée au quiz.", "questions ajoutées au quiz."), nil
}

// beforeLayoutWrite, set by tests only, runs in questions_add between the
// questions' writes and the quiz's second read.
var beforeLayoutWrite func()

// fingerprint is what questions_add keeps of a quiz to see whether it was
// edited between its read and its layout's write.
func fingerprint(q map[string]any) string {
	b, _ := json.Marshal(map[string]any{"state": q["state"], "updated_at": q["updated_at"], "items": q["items"], "pools": q["pools"]})
	return string(b)
}

// gradebookColumn is the call's column (column_id) in the class's
// gradebook, with the gradebook: not_found when it is not one of its
// columns.
func gradebookColumn(ctx context.Context, c *Call, args map[string]any) (map[string]any, map[string]any, error) {
	gb, err := c.get(ctx, rGradebook, class(args), nil)
	if err != nil {
		return nil, nil, err
	}
	for _, x := range list(gb, "columns") {
		if xm, ok := x.(map[string]any); ok && xm["id"] == argStr(args, "column_id") {
			return xm, gb, nil
		}
	}
	return nil, nil, httpx.NotFound("not_found")
}

// autoReleases reports whether a grade written in column col may set off
// the class's automatic release (grading.ArmAutoRelease): the class
// releases its grades by itself and col is a draft manual column (an
// assignment's included) that is not a rattrapage. A withdrawn column,
// which the gradebook does not mark, counts too: it is confirmed for
// nothing rather than missed.
func autoReleases(gb, col map[string]any) bool {
	rules, _ := gb["rules"].(map[string]any)
	return rules["grade_release"] == "auto" && col["kind"] == "manual" && col["replaces_id"] == nil && col["published_at"] == nil
}

// gradesRisky makes grade_set confirmed, whatever its rows, when its
// column's grades are released (students see the change at once) or the
// write may release them (the class's automatic release).
func gradesRisky(t *Tool) *Tool {
	t.riskyIf = func(ctx context.Context, c *Call, args map[string]any) (bool, error) {
		col, gb, err := gradebookColumn(ctx, c, args)
		if err != nil {
			return false, err
		}
		return col["published_at"] != nil || autoReleases(gb, col), nil
	}
	return t
}

// gradeSet writes each grade with the route the web app uses for the
// column: an assignment's grading route (its comment and late penalty), or
// the gradebook's cell for another manual column; one transaction each, as
// the web app's grid saves one cell at a time. Every grade refused is
// listed with its code, and the others are still saved.
func gradeSet(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
	path := ids2(args, "id", "class_id", "aid", "column_id")
	queue, err := c.get(ctx, rGradingQueue, path, nil)
	assignment := err == nil
	if err != nil && !isNotFound(err) {
		return nil, "", err
	}
	// Each student's row as the queue reads it: its comment, and its
	// rubric scores, which the route's whole grade would otherwise drop.
	rows := map[string]map[string]any{}
	for _, s := range list(queue, "students") {
		if sm, ok := s.(map[string]any); ok {
			rows[argStr(sm, "member_id")] = sm
		}
	}
	grades := list(args, "grades")
	if !assignment {
		// Another column of the class's gradebook (not_found otherwise): a
		// manual one, as the cell's route takes no other.
		col, _, err := gradebookColumn(ctx, c, args)
		if err != nil {
			return nil, "", err
		}
		if col["presentation"] == true {
			return nil, "", toolErr("invalid_argument", "a presentation column's marks come from its presentations (marked in the web app): they are not set here")
		}
		switch col["kind"] {
		case "manual":
		case "quiz":
			return nil, "", toolErr("invalid_argument", "a quiz's grades are not set here (its overrides are not exposed): only an assignment's or a manual column's")
		default:
			return nil, "", toolErr("invalid_argument", "this column's grades are not set here: only an assignment's or a manual column's")
		}
		for _, g := range grades {
			if _, ok := g.(map[string]any)["comment"]; ok {
				return nil, "", toolErr("invalid_argument", "a comment goes only with an assignment's grade")
			}
		}
	}
	done, refused := []any{}, []any{}
	for _, g := range grades {
		gm := g.(map[string]any)
		mid := argStr(gm, "member_id")
		var m map[string]any
		var err error
		if assignment {
			row := rows[mid]
			comment, ok := gm["comment"]
			if !ok {
				comment = row["comment"]
			}
			if comment == nil {
				comment = ""
			}
			body := map[string]any{"points": gm["value"], "comment": comment}
			if rs := row["rubric_scores"]; rs != nil {
				// Graded with a rubric: the scores are sent again unchanged,
				// so the points must be their total (the route's rule); an
				// emptied cell would keep the total. Otherwise the row is
				// refused, its scores untouched.
				if gm["value"] == nil {
					refused = append(refused, rubricGraded(mid, row))
					continue
				}
				body["rubric_scores"] = rs
			}
			m, err = c.send(ctx, rAssignmentGrade, map[string]string{"id": path["id"], "aid": path["aid"], "memberId": mid}, body)
			if he := (*httpx.Error)(nil); errors.As(err, &he) && he.Code == "points_mismatch" {
				refused = append(refused, rubricGraded(mid, row))
				continue
			}
		} else {
			m, err = c.send(ctx, rCellGrade, map[string]string{"id": path["id"], "aid": path["aid"], "mid": mid}, map[string]any{"value": gm["value"]})
		}
		if err != nil {
			te := asToolError(ctx, c.tool, err)
			e := map[string]any{"member_id": mid, "code": te.Code}
			if te.APICode != "" {
				e["api_code"] = te.APICode
			}
			refused = append(refused, e)
			continue
		}
		row := map[string]any{"member_id": mid, "value": gm["value"]}
		if st, ok := m["student"].(map[string]any); ok && assignment {
			row["value"] = st["value"]
			if st["late_penalty"] != nil {
				row["late_penalty"] = st["late_penalty"]
			}
		}
		done = append(done, row)
	}
	return map[string]any{"grades": done, "errors": refused, "updated": len(done)},
		plural(len(done), "note enregistrée", "notes enregistrées") + "; " + plural(len(refused), "refusée.", "refusées."), nil
}

// rubricGraded is a grade_set row refused because the student's grade was
// made with a rubric whose total its points are not: the scores stay, and
// the rubric's total (before any late penalty) is given.
func rubricGraded(mid string, row map[string]any) map[string]any {
	total := row["value"]
	if row["points_before"] != nil {
		total = row["points_before"]
	}
	return map[string]any{"member_id": mid, "code": "conflict", "api_code": "rubric_graded", "rubric_total": total,
		"message": "graded with a rubric: the points must be the rubric's total; change the rubric scores in Kourassa"}
}

// releasePreview checks a release as the route would (every id a column of
// the class's gradebook, work to grade refused unless included) and says
// what it would do.
func releasePreview(ctx context.Context, c *Call, args map[string]any) (*Preview, error) {
	title, _, err := classPreview(ctx, c, argStr(args, "class_id"))
	if err != nil {
		return nil, err
	}
	gb, err := c.get(ctx, rGradebook, class(args), nil)
	if err != nil {
		return nil, err
	}
	cols := map[string]map[string]any{}
	for _, x := range list(gb, "columns") {
		if xm, ok := x.(map[string]any); ok {
			cols[argStr(xm, "id")] = xm
		}
	}
	var titles []string
	drafts, already, toGrade := 0, 0, 0
	seen := map[string]bool{}
	for _, v := range list(args, "column_ids") {
		s, _ := v.(string)
		col, ok := cols[s]
		if !ok {
			return nil, httpx.BadRequest("invalid_columns", "column_ids: columns of the class's gradebook")
		}
		if seen[s] {
			continue
		}
		seen[s] = true
		if col["published_at"] != nil {
			already++
			continue
		}
		drafts++
		titles = append(titles, "« "+argStr(col, "title")+" »")
		n, _ := col["to_grade"].(float64)
		toGrade += int(n)
	}
	if inc, _ := argBool(args, "include_ungraded"); toGrade > 0 && !inc {
		return nil, httpx.Conflict("ungraded_work", "submitted work is still to grade in these columns: grade it, or set include_ungraded")
	}
	summary, _ := gb["summary"].(map[string]any)
	st, _ := summary["students"].(float64)
	msg := "Publier aux étudiants les notes de " + plural(drafts, "colonne", "colonnes") + " (" + strings.Join(titles, ", ") + ") de la classe « " + title +
		" » : jusqu'à " + plural(int(st), "étudiant sera informé", "étudiants seront informés") + " (notification, et e-mail sans aucune note si l'établissement l'envoie)."
	if drafts == 0 {
		msg = "Aucune des colonnes choisies de la classe « " + title + " » n'est en brouillon : rien ne sera publié."
	}
	if toGrade > 0 {
		msg += " " + plural(toGrade, "travail rendu n'est pas encore noté et restera", "travaux rendus ne sont pas encore notés et resteront") + " hors des moyennes."
	}
	if already > 0 {
		msg += " " + plural(already, "colonne est déjà publiée", "colonnes sont déjà publiées") + " et reste telle quelle."
	}
	return &Preview{Message: msg, Details: map[string]any{"class_id": argStr(args, "class_id"), "columns": drafts, "already_released": already,
		"to_grade": toGrade, "students": int(st)}}, nil
}

// finalizePreview checks a grades_finalize call as the routes would (every
// id a column of the class's gradebook, work to grade refused unless
// included) and says what it would do.
func finalizePreview(ctx context.Context, c *Call, args map[string]any) (*Preview, error) {
	title, _, err := classPreview(ctx, c, argStr(args, "class_id"))
	if err != nil {
		return nil, err
	}
	gb, err := c.get(ctx, rGradebook, class(args), nil)
	if err != nil {
		return nil, err
	}
	cols := map[string]map[string]any{}
	for _, x := range list(gb, "columns") {
		if xm, ok := x.(map[string]any); ok {
			cols[argStr(xm, "id")] = xm
		}
	}
	add := counted(args)
	var titles []string
	changing, unchanged, toGrade, released := 0, 0, 0, 0
	seen := map[string]bool{}
	for _, v := range list(args, "column_ids") {
		s, _ := v.(string)
		col, ok := cols[s]
		if !ok {
			return nil, httpx.BadRequest("invalid_columns", "column_ids: columns of the class's gradebook")
		}
		if seen[s] {
			continue
		}
		seen[s] = true
		if (col["final_at"] != nil) == add {
			unchanged++
			continue
		}
		changing++
		titles = append(titles, "« "+argStr(col, "title")+" »")
		n, _ := col["to_grade"].(float64)
		toGrade += int(n)
		if col["published_at"] != nil {
			released++
		}
	}
	if inc, _ := argBool(args, "include_ungraded"); add && toGrade > 0 && !inc {
		return nil, httpx.Conflict("ungraded_work", "submitted work is still to grade in these columns: grade it, or set include_ungraded")
	}
	var msg string
	switch {
	case changing == 0 && add:
		msg = "Les colonnes choisies de la classe « " + title + " » comptent déjà dans le carnet : rien ne change."
	case changing == 0:
		msg = "Aucune des colonnes choisies de la classe « " + title + " » ne compte dans le carnet : rien ne change."
	case add:
		msg = "Ajouter au carnet les notes de " + plural(changing, "colonne", "colonnes") + " (" + strings.Join(titles, ", ") + ") de la classe « " + title +
			" » : elles compteront dans les moyennes. Personne n'est informé, et les étudiants ne voient que les notes publiées."
	default:
		msg = "Retirer du carnet les notes de " + plural(changing, "colonne", "colonnes") + " (" + strings.Join(titles, ", ") + ") de la classe « " + title +
			" » : elles ne compteront plus dans les moyennes (les notes sont conservées)."
	}
	if add && toGrade > 0 {
		msg += " " + plural(toGrade, "travail rendu n'est pas encore noté et restera", "travaux rendus ne sont pas encore notés et resteront") + " hors des moyennes."
	}
	if released > 0 {
		msg += " " + plural(released, "colonne est publiée", "colonnes sont publiées") + " : les moyennes que voient les étudiants changeront."
	}
	return &Preview{Message: msg, Details: map[string]any{"class_id": argStr(args, "class_id"), "counted": add, "columns": changing,
		"unchanged": unchanged, "to_grade": toGrade, "released": released}}, nil
}
