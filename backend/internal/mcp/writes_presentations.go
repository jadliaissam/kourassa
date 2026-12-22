package mcp

import "context"

const (
	rPresentations         = "GET /app/classes/{id}/presentations"
	rPresentationGradebook = "PUT /app/classes/{id}/presentations/{pid}/gradebook"
	rPresentationUngrade   = "DELETE /app/classes/{id}/presentations/{pid}/gradebook"
)

// presentationTools are the student presentations (exposés) as far as the
// gradebook goes: listing them with their marks, and choosing the gradebook
// column each one feeds (PR-T05). Their marks are entered in the web app;
// the column counts with grades_finalize and is released with
// grades_release, as any column.
func presentationTools() []*Tool {
	return []*Tool{
		read("presentations_list", "List presentations",
			"A class's student presentations (exposés): title, date, status, the assigned students (their names in untrusted_name), the mark categories with their maximums, each student's marks and total, and the gradebook column each one feeds (gradebook, null: none). Presentation marks are entered in the web app.",
			input(Schema{"class_id": classArg, "limit": limitArg, "cursor": cursorArg}, "class_id"),
			output(Schema{"presentations": objects("The presentations."), "next_cursor": nextOut}, "presentations", "next_cursor"), []string{rPresentations},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				m, err := c.get(ctx, rPresentations, class(args), nil)
				if err != nil {
					return nil, "", err
				}
				// The resources' download routes answer the web app's session.
				for _, x := range list(m, "presentations") {
					presentationOut(x)
				}
				out, err := pageKey(m, "presentations", args)
				if err != nil {
					return nil, "", err
				}
				return out, count(len(list(out, "presentations")), "presentation", "presentations"), nil
			}),
		write("presentation_gradebook_set", "Put a presentation in the gradebook",
			"Make a presentation's marks a gradebook column (on 20: each assigned student's total over the maximum, once every category is marked), or take it out. Give column_id to add it to an existing presentation column (one column can gather several presentations, e.g. every group's exposé), or title and category_id for a new column. remove true takes it out (its column goes when nothing else feeds it and it holds no override). The column starts provisional (not counted until grades_finalize) and hidden from students until grades_release.",
			input(Schema{"class_id": classArg, "presentation_id": id("The presentation's id (from presentations_list)."),
				"column_id":   nullableID("An existing presentation column (from gradebook_get, presentation true), or null for a new column."),
				"title":       titleArg("A new column's title (default: the presentation's)."),
				"category_id": nullableID("A new column's gradebook category (from gradebook_get), or null."),
				"remove":      Schema{"type": "boolean", "description": "true: take the presentation out of the gradebook."}},
				"class_id", "presentation_id"),
			output(Schema{"presentation": object("The presentation, with its gradebook column.")}, "presentation"),
			[]string{rPresentationGradebook, rPresentationUngrade}, []string{rPresentationGradebook, rPresentationUngrade},
			Annotations{IdempotentHint: true},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				path := ids2(args, "id", "class_id", "pid", "presentation_id")
				if args["remove"] == true {
					m, err := c.send(ctx, rPresentationUngrade, path, nil)
					if err != nil {
						return nil, "", err
					}
					out := keep(m, "presentation")
					presentationOut(out["presentation"])
					return out, "Exposé retiré du carnet de notes.", nil
				}
				body := map[string]any{}
				if v := argStr(args, "column_id"); v != "" {
					body["column_id"] = v
				} else {
					if v := argStr(args, "title"); v != "" {
						body["title"] = v
					}
					body["category_id"] = args["category_id"]
				}
				m, err := c.send(ctx, rPresentationGradebook, path, body)
				if err != nil {
					return nil, "", err
				}
				out := keep(m, "presentation")
				presentationOut(out["presentation"])
				return out, "Exposé ajouté au carnet de notes : provisoire et en brouillon jusqu'à grades_finalize et grades_release.", nil
			}),
	}
}

// presentationOut reduces a presentation for a model: no resources (their
// download routes answer the web app's session), and the assigned
// students' names marked untrusted (the students set them).
func presentationOut(v any) {
	if p, ok := v.(map[string]any); ok {
		delete(p, "resources")
		studentRowsOf(p, "assignees")
	}
}
