package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"regexp"
)

const resourceScheme = "kourassa://"

// A resource template: its URI pattern, and the tool (with its arguments)
// a read of it runs.
type template struct {
	uri, name, title, desc string
	re                     *regexp.Regexp
	tool                   string
	args                   []string
	extra                  map[string]any
}

const uuidRe = `([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})`

var templates = []template{
	{"kourassa://classes/{class_id}", "class", "A class", "One of the professor's classes (class_get).",
		regexp.MustCompile(`^kourassa://classes/` + uuidRe + `$`), "class_get", []string{"class_id"}, nil},
	{"kourassa://classes/{class_id}/overview", "class_overview", "A class's overview", "A class's key figures and to-do list (class_overview).",
		regexp.MustCompile(`^kourassa://classes/` + uuidRe + `/overview$`), "class_overview", []string{"class_id"}, nil},
	{"kourassa://classes/{class_id}/students", "class_students", "A class's students",
		"The first 100 students of a class by name, without contact data (students_list).",
		regexp.MustCompile(`^kourassa://classes/` + uuidRe + `/students$`), "students_list", []string{"class_id"}, map[string]any{"limit": float64(MaxLimit)}},
	{"kourassa://classes/{class_id}/gradebook", "class_gradebook", "A class's gradebook", "A class's gradebook (gradebook_get).",
		regexp.MustCompile(`^kourassa://classes/` + uuidRe + `/gradebook$`), "gradebook_get", []string{"class_id"}, nil},
	{"kourassa://courses/{course_id}", "course", "A course", "One course with its sections and items (course_get).",
		regexp.MustCompile(`^kourassa://courses/` + uuidRe + `$`), "course_get", []string{"course_id"}, nil},
}

// listResources answers resources/list: the professor's classes, one page
// of the classes list per page.
func (q *request) listResources(ctx context.Context) (map[string]any, error) {
	if !q.p.HasScope(q.s.byName["classes_list"].Scope) {
		return nil, q.insufficientScope(q.s.byName["classes_list"].Scope)
	}
	args := map[string]any{"limit": float64(coursesClassesMx)}
	if c, _ := q.params["cursor"].(string); c != "" {
		args["cursor"] = c
	}
	out, _, terr := q.runTool(ctx, q.s.byName["classes_list"], args, "resources/list")
	if terr != nil {
		if terr.Code == "invalid_argument" {
			return nil, newErr(codeInvalidParams, "invalid cursor")
		}
		return nil, newErr(codeInternal, terr.Message)
	}
	res := []any{}
	if q.clientUI() && args["cursor"] == nil {
		res = append(res, viewResources()...)
	}
	for _, c := range list(out, "classes") {
		cm, _ := c.(map[string]any)
		id, _ := cm["id"].(string)
		title, _ := cm["title"].(string)
		res = append(res, map[string]any{"uri": resourceScheme + "classes/" + id, "name": "class-" + id, "title": title,
			"description": "Class " + title, "mimeType": "application/json"})
	}
	m := map[string]any{"resources": res}
	if next, ok := out["next_cursor"].(string); ok && next != "" {
		m["nextCursor"] = next
	}
	return q.cacheable(m), nil
}

// listTemplates answers resources/templates/list.
func (q *request) listTemplates() (map[string]any, error) {
	all := make([]any, len(templates))
	for i, t := range templates {
		all[i] = map[string]any{"uriTemplate": t.uri, "name": t.name, "title": t.title, "description": t.desc, "mimeType": "application/json"}
	}
	return q.pageOf("resourceTemplates", all, pageSize)
}

func (q *request) notFound(uri string) *rpcError {
	code := codeInvalidParams
	if !q.modern {
		code = codeResourceNotFoundLegacy
	}
	return &rpcError{Code: code, Message: "Resource not found", Data: map[string]any{"uri": uri}}
}

// readResource answers resources/read: a template's tool run as the
// professor (counted like a tool call), or an export's link, once.
func (q *request) readResource(ctx context.Context) (map[string]any, error) {
	uri, _ := q.params["uri"].(string)
	if uri == "" {
		return nil, newErr(codeInvalidParams, "uri is required")
	}
	if !q.p.HasScope(q.s.byName["class_get"].Scope) {
		return nil, q.insufficientScope(q.s.byName["class_get"].Scope)
	}
	// A view: static HTML, no professor data; not counted.
	if v := viewOf(uri); v != nil {
		return q.readView(uri, v), nil
	}
	var tool *Tool
	args := map[string]any{}
	token := q.s.fileToken(uri)
	if token == "" {
		for _, t := range templates {
			m := t.re.FindStringSubmatch(uri)
			if m == nil {
				continue
			}
			tool = q.s.byName[t.tool]
			for i, a := range t.args {
				args[a] = m[i+1]
			}
			for k, v := range t.extra {
				args[k] = v
			}
			break
		}
		if tool == nil {
			return nil, q.notFound(uri)
		}
	}
	ref, err := q.take(ctx, false)
	if err != nil {
		return nil, err
	}
	if ref != nil {
		q.record(ctx, "resources/read", false, false, true)
		return nil, rateLimited(ref)
	}
	if token != "" {
		f, ok, err := q.s.takeFile(ctx, q.p, token)
		q.record(ctx, "resources/read", false, err != nil || !ok, false)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, q.notFound(uri)
		}
		return map[string]any{"contents": []any{map[string]any{"uri": uri, "mimeType": f.ContentType,
			"blob": base64.StdEncoding.EncodeToString(f.Body)}}}, nil
	}
	out, _, terr := q.runTool(ctx, tool, args, "resources/read")
	q.record(ctx, "resources/read", false, terr != nil, false)
	if terr != nil {
		if terr.Code == "not_found" || terr.Code == "forbidden" || terr.Code == "invalid_argument" {
			return nil, q.notFound(uri)
		}
		return nil, &rpcError{Code: codeInternal, Message: terr.Message, Data: map[string]any{"code": terr.Code}}
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	return q.cacheable(map[string]any{"contents": []any{map[string]any{"uri": uri, "mimeType": "application/json", "text": string(raw)}}}), nil
}

// rateLimited is the quota's refusal of a resources/read or prompts/get.
func rateLimited(r *Refusal) *rpcError {
	return &rpcError{Code: codeRateLimited, Message: "rate limited: the professor's " + r.Window + " limit is reached",
		Data: map[string]any{"code": "rate_limited", "window": r.Window, "limit": r.Limit, "retry_after_s": r.RetryAfter}}
}
