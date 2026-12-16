package mcp

import (
	"context"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

const (
	rWrittenExams      = "GET /app/classes/{id}/written-exams"
	rWrittenExam       = "GET /app/classes/{id}/written-exams/{aid}"
	rWrittenExamCreate = "POST /app/classes/{id}/written-exams"
	rWrittenExamCopy   = "POST /app/classes/{id}/written-exams/{aid}/copies/inline"
)

var writtenExamArg = id("The written exam's id (from written_exams_list); it is also its gradebook column's id.")

// examTools are the written exams: a gradebook column of its own kind, with
// the scans of the students' copies. Marks go through grade_set,
// grades_finalize and grades_release, as for any column.
func examTools() []*Tool {
	return []*Tool{
		read("written_exams_list", "List written exams",
			"A class's written exams (exams on paper) with their date, points, how many students are marked and how many have a scanned copy. Their marks are gradebook columns: set them with grade_set, count them in the averages with grades_finalize, release them to students with grades_release.",
			input(Schema{"class_id": classArg, "limit": limitArg, "cursor": cursorArg}, "class_id"),
			output(Schema{"exams": objects("The written exams."), "next_cursor": nextOut}, "exams", "next_cursor"), []string{rWrittenExams},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				m, err := c.get(ctx, rWrittenExams, class(args), nil)
				if err != nil {
					return nil, "", err
				}
				out, err := pageKey(m, "exams", args)
				if err != nil {
					return nil, "", err
				}
				return out, count(len(list(out, "exams")), "written exam", "written exams"), nil
			}),
		read("written_exam_get", "Get a written exam",
			"A written exam with the list of scanned copy pages (student, file name, size). The scans themselves are not returned.",
			input(Schema{"class_id": classArg, "exam_id": writtenExamArg}, "class_id", "exam_id"),
			output(Schema{"exam": object("The written exam and its copies.")}, "exam"), []string{rWrittenExam},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				m, err := c.get(ctx, rWrittenExam, ids2(args, "id", "class_id", "aid", "exam_id"), nil)
				if err != nil {
					return nil, "", err
				}
				return stripCopyURLs(keep(m, "exam")), "", nil
			}),
		write("written_exam_create", "Create a written exam",
			"Add a written exam (an exam on paper) to a class. Its gradebook column is created with it, provisional (not counted until grades_finalize) and hidden from students until its marks are released with grades_release. Scans of the copies are added in the web app.",
			input(Schema{"class_id": classArg, "title": titleArg("The exam's title."),
				"max_points":  Schema{"type": "number", "exclusiveMinimum": 0, "maximum": 1000, "description": "Points the exam is marked on (default 20)."},
				"category_id": nullableID("The gradebook category (from gradebook_get), or null."),
				"date":        Schema{"type": "string", "pattern": `^\d{4}-\d{2}-\d{2}$`, "description": "The day the exam was sat, in the institution's calendar (YYYY-MM-DD)."}},
				"class_id", "title"),
			output(Schema{"exam": object("The written exam.")}, "exam"), []string{rMe, rWrittenExamCreate}, []string{rWrittenExamCreate},
			Annotations{},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				body := map[string]any{"title": args["title"], "category_id": args["category_id"]}
				if v, ok := args["max_points"]; ok {
					body["max_points"] = v
				}
				if d := argStr(args, "date"); d != "" {
					loc, err := zoneOf(ctx, c)
					if err != nil {
						return nil, "", err
					}
					t, err := time.ParseInLocation(dayLayout, d, loc)
					if err != nil {
						return nil, "", httpx.BadRequest("invalid_date", "date must be YYYY-MM-DD")
					}
					body["date"] = t.Format(time.RFC3339)
				}
				m, err := c.send(ctx, rWrittenExamCreate, class(args), body)
				if err != nil {
					return nil, "", err
				}
				return keep(m, "exam"), "Examen écrit « " + argStr(args, "title") + " » créé : ses notes restent en brouillon jusqu'à leur publication.", nil
			}),
		write("written_exam_copy_add", "Attach a scan of a student's copy",
			"Attach one page of a student's written exam copy (a photo or scan: pdf, png, jpg or webp, at most 5 MB), sent in the call as base64. The student sees the scans once the exam's marks are released; nobody else but the professor does. At most 30 pages per student.",
			input(Schema{"class_id": classArg, "exam_id": writtenExamArg,
				"member_id": id("The student's member id (from gradebook_get or students_list)."),
				"file_name": textArg("The file's name with its extension (it sets the type), e.g. copie-p1.jpg.", 200),
				"content_base64": Schema{"type": "string", "maxLength": 5<<20*4/3 + 4,
					"description": "The page's bytes in standard base64, at most 5 MB decoded."}},
				"class_id", "exam_id", "member_id", "file_name", "content_base64"),
			output(Schema{"exam": object("The written exam and its copies.")}, "exam"), []string{rWrittenExamCopy}, []string{rWrittenExamCopy},
			Annotations{},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				body := map[string]any{"member_id": args["member_id"], "name": args["file_name"], "content_base64": args["content_base64"]}
				m, err := c.send(ctx, rWrittenExamCopy, ids2(args, "id", "class_id", "aid", "exam_id"), body)
				if err != nil {
					return nil, "", err
				}
				return stripCopyURLs(keep(m, "exam")), "Page de copie ajoutée.", nil
			}),
	}
}

// stripCopyURLs drops the scans' download routes: they answer the web
// app's session, not a tool's call.
func stripCopyURLs(m map[string]any) map[string]any {
	e, _ := m["exam"].(map[string]any)
	cs, _ := e["copies"].([]any)
	for _, x := range cs {
		if cp, ok := x.(map[string]any); ok {
			delete(cp, "url")
		}
	}
	return m
}
