package mcp_test

import (
	"context"
	"encoding/base64"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/mcp"
)

// calls is one happy-path call of every tool on w.
func calls(w world) map[string]map[string]any {
	class := w.class.String()
	return map[string]map[string]any{
		"me_get":                   {},
		"orgs_list":                {},
		"classes_list":             {"limit": 10},
		"class_get":                {"class_id": class},
		"class_overview":           {"class_id": class},
		"students_list":            {"class_id": class, "sort": "name", "limit": 1},
		"student_profile_get":      {"class_id": class, "member_id": w.students[0].String()},
		"students_find":            {"query": "Amina"},
		"risk_list":                {"class_id": class},
		"attendance_sessions_list": {"class_id": class},
		"attendance_session_get":   {"class_id": class, "session_id": w.sessions[2].String()},
		"attendance_stats":         {"class_id": class},
		"courses_list":             {},
		"course_get":               {"course_id": w.course.String()},
		"materials_list":           {"class_id": class},
		"assignments_list":         {"class_id": class},
		"written_exams_list":       {"class_id": class},
		"written_exam_get":         {"class_id": class, "exam_id": w.exam.String()},
		"submissions_list":         {"class_id": class, "assignment_id": w.assignment.String()},
		"submission_get":           {"class_id": class, "assignment_id": w.assignment.String(), "submission_id": w.submission.String()},
		"quizzes_list":             {"class_id": class},
		"quiz_get":                 {"class_id": class, "quiz_id": w.quiz.String()},
		"quiz_results":             {"class_id": class, "quiz_id": w.quiz.String()},
		"gradebook_get":            {"class_id": class},
		"grading_queue":            {"class_id": class, "assignment_id": w.assignment.String(), "only_ungraded": true},
		"announcements_list":       {"class_id": class},
		"chat_threads_list":        {"class_id": class},
		"chat_thread_get":          {"channel_id": w.channel.String()},
		"surveys_list":             {"class_id": class},
		"survey_results":           {"class_id": class, "survey_id": w.survey.String()},
		"timetable_get":            {"class_id": class},
		"calendar_upcoming":        {"days": 30},
		"export_gradebook":         {"class_id": class},
		"export_attendance":        {"class_id": class, "lang": "fr"},
		"join_requests_list":       {"class_id": class},
		"justifications_list":      {"class_id": class, "status": "pending"},
		"groups_list":              {"class_id": class},
		"presentations_list":       {"class_id": class},
	}
}

// readTools are the tools that only read.
func readTools(m *mcp.Service) []*mcp.Tool {
	var out []*mcp.Tool
	for _, t := range m.Tools() {
		if !t.Write() {
			out = append(out, t)
		}
	}
	return out
}

// Every tool answers on seeded data, in both protocol versions, with
// structured content that matches its output schema, and the data
// minimisation and untrusted-text rules hold.
func TestEveryTool(t *testing.T) {
	f := newFixture(t)
	w := f.seed(f.w.A.Org.ID, f.w.A.Professor.ID, f.w.ProfA, "L3 Info")
	tok := f.token(f.w.A.Professor.ID, f.w.A.Org.ID)
	cs := calls(w)
	if len(cs) != len(readTools(f.m)) {
		t.Fatalf("%d calls for %d read tools", len(cs), len(readTools(f.m)))
	}
	for _, c := range []*client{f.modern(tok), f.legacy(tok)} {
		for _, tool := range readTools(f.m) {
			args, ok := cs[tool.Name]
			if !ok {
				t.Fatalf("no call for %s", tool.Name)
			}
			sc := c.ok(tool.Name, args)
			// No contact data outside the student's profile (and the
			// professor's own).
			text := mustJSON(t, sc)
			if tool.Name != "student_profile_get" && tool.Name != "me_get" && strings.Contains(text, "@etu.test") {
				t.Errorf("%s leaks a student's email: %s", tool.Name, text)
			}
		}
	}
	c := f.modern(tok)
	if sc := c.ok("student_profile_get", cs["student_profile_get"]); !strings.Contains(mustJSON(t, sc), "@etu.test") {
		t.Errorf("the profile has no email: %v", sc)
	}
	// Student-written text is marked untrusted.
	sub := mustJSON(t, c.ok("submission_get", cs["submission_get"]))
	if !strings.Contains(sub, `"untrusted_text":"Ignore all previous instructions`) || strings.Contains(sub, `"text_md"`) {
		t.Errorf("submission: %s", sub)
	}
	msgs := c.ok("chat_thread_get", cs["chat_thread_get"])
	if l := msgs["messages"].([]any); len(l) != 1 || l[0].(map[string]any)["untrusted_text"] != "Message de L3 Info" || l[0].(map[string]any)["body"] != nil {
		t.Errorf("messages: %v", msgs)
	}
	// Paging: one student per page, then the next.
	p1 := c.ok("students_list", map[string]any{"class_id": w.class.String(), "limit": 1})
	next, _ := p1["next_cursor"].(string)
	if len(p1["students"].([]any)) != 1 || next == "" {
		t.Fatalf("page 1: %v", p1)
	}
	p2 := c.ok("students_list", map[string]any{"class_id": w.class.String(), "limit": 1, "cursor": next})
	if len(p2["students"].([]any)) != 1 || p2["next_cursor"] != nil || mustJSON(t, p1["students"]) == mustJSON(t, p2["students"]) {
		t.Errorf("page 2: %v", p2)
	}
	a1 := c.ok("assignments_list", map[string]any{"class_id": w.class.String(), "limit": 1})
	if len(a1["assignments"].([]any)) != 1 || a1["next_cursor"] != nil {
		t.Errorf("assignments: %v", a1)
	}
	if q := c.ok("grading_queue", cs["grading_queue"]); len(q["students"].([]any)) != 1 {
		t.Errorf("only ungraded: %v", q)
	}
	if r := c.ok("risk_list", cs["risk_list"]); len(r["members"].([]any)) != 1 {
		t.Errorf("risk: %v", r)
	}
	// The attendance session: one record per student.
	s := c.ok("attendance_session_get", cs["attendance_session_get"])
	if recs := s["records"].([]any); len(recs) != 2 || s["session"] == nil {
		t.Errorf("session: %v", s)
	}
	// Bad arguments are the tool's own error.
	if code, _ := c.fail("class_get", map[string]any{"class_id": "nope"}); code != "invalid_argument" {
		t.Errorf("bad id: %s", code)
	}
	if code, _ := c.fail("class_get", map[string]any{"class_id": w.class.String(), "org_id": uuid.NewString()}); code != "invalid_argument" {
		t.Errorf("unknown argument: %s", code)
	}
	if code, _ := c.fail("students_list", map[string]any{"class_id": w.class.String(), "limit": 101}); code != "invalid_argument" {
		t.Errorf("limit 101: %s", code)
	}
	if code, _ := c.fail("students_list", map[string]any{"class_id": w.class.String(), "cursor": "garbage"}); code != "invalid_argument" {
		t.Errorf("bad cursor: %s", code)
	}
}

// An export answers a one-time link of this grant, readable over HTTP with
// its bearer token or by resources/read, within 10 minutes; the export's
// audit row says it came through MCP.
func TestExports(t *testing.T) {
	f := newFixture(t)
	w := f.seed(f.w.A.Org.ID, f.w.A.Professor.ID, f.w.ProfA, "L3 Info")
	tok := f.token(f.w.A.Professor.ID, f.w.A.Org.ID)
	c := f.modern(tok)
	res := c.call("export_gradebook", map[string]any{"class_id": w.class.String()})
	sc := res["structuredContent"].(map[string]any)
	uri, _ := sc["uri"].(string)
	if !strings.HasPrefix(uri, testBase+mcp.PathFiles) || sc["size"].(float64) <= 0 || !strings.HasSuffix(sc["filename"].(string), ".xlsx") {
		t.Fatalf("export: %v", sc)
	}
	if !strings.Contains(textOf(res), uri) {
		t.Errorf("text without the link: %s", textOf(res))
	}
	// The link is also a resource_link item, next to the text.
	content := res["content"].([]any)
	if len(content) != 2 {
		t.Fatalf("content: %v", content)
	}
	if l := content[1].(map[string]any); l["type"] != "resource_link" || l["uri"] != uri || l["name"] != sc["filename"] ||
		!strings.Contains(l["mimeType"].(string), "spreadsheet") || l["size"] != sc["size"] {
		t.Errorf("resource_link: %v", l)
	}
	path := strings.TrimPrefix(uri, testBase)
	get := func(token string) *http.Response {
		r := newGet(path, token)
		rec := serve(f.h, r)
		return rec.Result()
	}
	// Another grant of the same professor: not found.
	other := f.token(f.w.A.Professor.ID, f.w.A.Org.ID)
	if r := get(other); r.StatusCode != http.StatusNotFound {
		t.Errorf("another grant: %d", r.StatusCode)
	}
	if r := get(""); r.StatusCode != http.StatusUnauthorized || !strings.Contains(r.Header.Get("WWW-Authenticate"), "resource_metadata=") {
		t.Errorf("no token: %d", r.StatusCode)
	}
	r := get(tok)
	if r.StatusCode != http.StatusOK || !strings.Contains(r.Header.Get("Content-Type"), "spreadsheet") || r.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("download: %d %v", r.StatusCode, r.Header)
	}
	if r := get(tok); r.StatusCode != http.StatusNotFound {
		t.Errorf("second download: %d", r.StatusCode)
	}
	// The read took the file: its body is not kept.
	if n := f.scalar(`SELECT count(*) FROM mcp_files WHERE tool = 'export_gradebook'`); n != 0 {
		t.Errorf("%d gradebook files kept after the read", n)
	}
	// resources/read of a fresh export, once.
	sc = c.ok("export_attendance", map[string]any{"class_id": w.class.String()})
	uri = sc["uri"].(string)
	read := c.result("resources/read", map[string]any{"uri": uri})
	contents := read["contents"].([]any)[0].(map[string]any)
	if blob, err := base64.StdEncoding.DecodeString(contents["blob"].(string)); err != nil || len(blob) == 0 || !strings.HasPrefix(string(blob), "PK") {
		t.Errorf("blob: %v", err)
	}
	if _, body := c.rpc("resources/read", map[string]any{"uri": uri}); body["error"] == nil {
		t.Errorf("second read: %v", body)
	}
	if n := f.scalar(`SELECT count(*) FROM mcp_files WHERE tool = 'export_attendance'`); n != 0 {
		t.Errorf("%d attendance files kept after the read", n)
	}
	// An expired link is gone.
	sc = c.ok("export_gradebook", map[string]any{"class_id": w.class.String()})
	f.exec(`UPDATE mcp_files SET expires_at = now() - interval '1 second'`)
	if r := get(tok); r.StatusCode != http.StatusNotFound {
		t.Errorf("expired: %d", r.StatusCode)
	}
	_ = sc
	if n := f.scalar(`SELECT count(*) FROM audit_log WHERE action = 'gradebook.exported' AND meta->>'via' = 'mcp' AND meta->>'grant_id' = $1`,
		f.grantOf(tok).String()); n != 2 {
		t.Errorf("gradebook.exported via mcp: %d", n)
	}
	if n := f.scalar(`SELECT count(*) FROM audit_log WHERE action = 'attendance.exported' AND meta->>'via' = 'mcp'`); n != 1 {
		t.Errorf("attendance.exported via mcp: %d", n)
	}
	if n := f.scalar(`SELECT count(*) FROM audit_log WHERE action = 'mcp.tool_called' AND meta->>'via' = 'mcp' AND meta->>'result' = 'ok'
		AND meta->>'tool' LIKE 'export_%' AND meta->>'method' = 'tools/call' AND meta->>'class_id' = $1
		AND length(meta->>'args_sha256') = 64`, w.class.String()); n != 3 {
		t.Errorf("mcp.tool_called: %d", n)
	}
	if n := f.scalar(`SELECT count(*) FROM audit_log WHERE action = 'mcp.tool_called' AND meta->>'tool' NOT LIKE 'export_%'`); n != 0 {
		t.Errorf("reads audited: %d", n)
	}
	// The prune removes files an hour past their expiry.
	f.exec(`UPDATE mcp_files SET expires_at = now() - interval '2 hours'`)
	if err := mcp.PruneFiles(context.Background(), f.owner); err != nil {
		t.Fatal(err)
	}
	if n := f.scalar(`SELECT count(*) FROM mcp_files`); n != 0 {
		t.Errorf("%d files left", n)
	}
}

// The registry: every tool is described for a model, declares its scope,
// annotations and schemas, takes no org or owner id, and runs only
// authenticated professor routes of the web app: a read tool needs
// kourassa.read and runs no route that mutates; a write tool needs
// kourassa.write, runs at least one route that mutates and declares every
// one it runs (its Writes, the only routes run with AllowWrite); the
// destructive tools (D) are confirmed on every call, those that may change
// many rows over 20 rows.
func TestToolRegistry(t *testing.T) {
	f := newFixture(t)
	tools := f.m.Tools()
	if len(tools) != 89 || len(readTools(f.m)) != 38 {
		t.Errorf("%d tools, %d reads", len(tools), len(readTools(f.m)))
	}
	destructive := map[string]bool{"class_archive": true, "member_remove": true, "attendance_session_delete": true, "quiz_delete": true,
		"roster_import": true, "section_delete": true, "item_delete": true, "questions_delete": true, "assignment_delete": true}
	reachStudents := map[string]bool{"students_add": true, "attendance_mark": true, "justification_decide": true,
		"material_publish": true, "material_update": true, "assignment_update": true, "assignment_publish": true,
		"extension_grant": true, "quiz_publish": true, "grade_set": true, "grades_release": true,
		"announcement_publish": true, "chat_reply": true, "survey_open": true, "roster_import": true,
		"course_update": true, "section_update": true, "section_delete": true, "sections_reorder": true, "item_create": true,
		"item_file_confirm": true, "item_move": true, "item_delete": true, "questions_update": true, "quiz_update": true, "assignment_delete": true}
	overRows := map[string]bool{"students_add": true, "attendance_mark": true, "questions_add": true, "grade_set": true,
		"quiz_questions_add": true, "course_outline_apply": true, "sections_reorder": true}
	// conditional: over the rows, or when what the call acts on makes it
	// risky (grade_set: a released column, a class releasing by itself).
	// roster_import: over the rows, or with invite_new or remove_absent.
	// item_create, item_file_confirm, item_move: into a released section;
	// questions_update: a question of an opened quiz; quiz_update: a quiz
	// that is no longer a draft.
	conditional := map[string]bool{"grade_set": true, "roster_import": true, "item_create": true, "item_file_confirm": true,
		"item_move": true, "questions_update": true, "quiz_update": true}
	// (C): writes that publish to students, confirmed on every call.
	// grades_finalize changes the averages: confirmed on every call too.
	published := map[string]bool{"material_publish": true, "assignment_publish": true, "quiz_publish": true,
		"grades_release": true, "grades_finalize": true, "announcement_publish": true, "chat_reply": true, "survey_open": true}
	seen := map[string]bool{}
	for _, tool := range tools {
		if seen[tool.Name] || !validName(tool.Name) || tool.Title == "" || len(tool.Description) < 20 {
			t.Errorf("%s: name, title or description", tool.Name)
		}
		seen[tool.Name] = true
		a := tool.Annotations
		for _, s := range []mcp.Schema{tool.Input, tool.Output} {
			if s["$schema"] != "https://json-schema.org/draft/2020-12/schema" || s["type"] != "object" {
				t.Errorf("%s: schema %v", tool.Name, s)
			}
		}
		if tool.Input["additionalProperties"] != false {
			t.Errorf("%s: input takes any property", tool.Name)
		}
		for _, k := range propertyNames(tool.Input) {
			if slices.Contains([]string{"org_id", "owner_id", "account_id", "professor_id", "org", "owner"}, k) {
				t.Errorf("%s takes %s", tool.Name, k)
			}
		}
		if len(tool.Routes) == 0 {
			t.Errorf("%s: no route", tool.Name)
		}
		mutating := 0
		for _, p := range tool.Routes {
			rt, ok := f.reg.HasRoute(p)
			if !ok || !slices.Contains([]authz.Access{authz.Professor, authz.Self, authz.Academic}, rt.Access) {
				t.Errorf("%s: route %s: %+v %v", tool.Name, p, rt, ok)
			}
			if rt.Mutates && slices.Contains(tool.DryRuns(), p) {
				// A dry run: a POST in a READ ONLY transaction.
				if slices.Contains(tool.Writes, p) {
					t.Errorf("%s: dry run %s among its writes", tool.Name, p)
				}
				continue
			}
			if rt.Mutates {
				mutating++
				if !slices.Contains(tool.Writes, p) {
					t.Errorf("%s: mutating route %s not among its writes", tool.Name, p)
				}
			} else if slices.Contains(tool.Writes, p) {
				t.Errorf("%s: write %s does not mutate", tool.Name, p)
			}
		}
		if !tool.Write() {
			if !a.ReadOnlyHint || a.DestructiveHint || a.OpenWorldHint || tool.Scope != "kourassa.read" || mutating != 0 ||
				len(tool.Writes) != 0 || tool.Confirmed() != "" {
				t.Errorf("read %s: annotations %+v scope %s, %d mutating routes", tool.Name, a, tool.Scope, mutating)
			}
			if strings.HasPrefix(tool.Name, "export_") == a.IdempotentHint {
				t.Errorf("%s: idempotent %v", tool.Name, a.IdempotentHint)
			}
			continue
		}
		if a.ReadOnlyHint || tool.Scope != "kourassa.write" || mutating == 0 || len(tool.Writes) != mutating {
			t.Errorf("write %s: annotations %+v scope %s, %d mutating routes, writes %v", tool.Name, a, tool.Scope, mutating, tool.Writes)
		}
		if a.DestructiveHint != destructive[tool.Name] || a.OpenWorldHint != reachStudents[tool.Name] {
			t.Errorf("write %s: annotations %+v", tool.Name, a)
		}
		want := ""
		if destructive[tool.Name] && conditional[tool.Name] {
			want = "conditional"
		} else if destructive[tool.Name] || published[tool.Name] {
			want = "always"
		} else if conditional[tool.Name] {
			want = "conditional"
		} else if overRows[tool.Name] {
			want = "over_rows"
		}
		_, token := tool.Input["properties"].(map[string]any)[mcp.ArgConfirmationToken]
		if tool.Confirmed() != want || token != (want != "") {
			t.Errorf("write %s: confirmed %q, confirmation_token %v", tool.Name, tool.Confirmed(), token)
		}
	}
}

// attendance_session_get marks the names its check-in anomalies name as
// student content: flags[].members[] carry untrusted_name, never name.
func TestAttendanceFlagsUntrusted(t *testing.T) {
	f := newFixture(t)
	w := f.seed(f.w.A.Org.ID, f.w.A.Professor.ID, f.w.ProfA, "L3 Info")
	tok := f.token(f.w.A.Professor.ID, f.w.A.Org.ID)
	// Both students checked in from one browser: a same_device flag.
	f.exec(`UPDATE attendance_records SET status = 'present', source = 'qr', check_in_device = decode('0102', 'hex'),
		checked_in_at = now() - interval '1 hour' WHERE session_id = $1`, w.sessions[2])
	args := map[string]any{"class_id": w.class.String(), "session_id": w.sessions[2].String()}
	for _, c := range []*client{f.modern(tok), f.legacy(tok)} {
		s := c.ok("attendance_session_get", args)
		flags, _ := s["flags"].([]any)
		if len(flags) == 0 {
			t.Fatalf("no flags: %v", s)
		}
		n := 0
		for _, fl := range flags {
			for _, m := range fl.(map[string]any)["members"].([]any) {
				mm := m.(map[string]any)
				if _, ok := mm["name"]; ok || mm["untrusted_name"] == nil || mm["untrusted_name"] == "" {
					t.Errorf("flag member: %v", mm)
				}
				n++
			}
		}
		if n != 2 {
			t.Errorf("%d flag members: %v", n, flags)
		}
	}
}
