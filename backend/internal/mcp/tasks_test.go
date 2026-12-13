package mcp_test

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/ai"
	"github.com/jadliaissam/kourassa/backend/internal/ai/aifake"
	"github.com/jadliaissam/kourassa/backend/internal/ai/netguard"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
	"github.com/jadliaissam/kourassa/backend/internal/mcp"
)

var tasksCaps = map[string]any{"extensions": map[string]any{mcp.ExtTasks: map[string]any{}}}

// tasker is a 2026-07-28 client that declares the tasks extension (and
// form elicitation).
func (f *fixture) tasker(token string) *client {
	return &client{f: f, token: token, modern: true, caps: map[string]any{
		"extensions": tasksCaps["extensions"], "elicitation": map[string]any{"form": map[string]any{}}}}
}

// runTasks runs the queued task jobs, as the mcp.task worker would, and
// returns how many ran.
func (f *fixture) runTasks() int {
	f.t.Helper()
	ctx := context.Background()
	rows, err := f.owner.Query(ctx, `DELETE FROM jobs WHERE kind = $1 RETURNING id, payload`, mcp.KindTask)
	if err != nil {
		f.t.Fatal(err)
	}
	var js []jobs.Job
	for rows.Next() {
		var j jobs.Job
		if err := rows.Scan(&j.ID, &j.Payload); err != nil {
			f.t.Fatal(err)
		}
		j.Kind, j.Attempt = mcp.KindTask, 1
		js = append(js, j)
	}
	rows.Close()
	for _, j := range js {
		if err := f.m.TaskHandler()(ctx, j); err != nil {
			f.t.Fatalf("task job: %v", err)
		}
	}
	return len(js)
}

// runAIJobs runs the queued AI requests, as the AI worker would.
func (f *fixture) runAIJobs() int {
	f.t.Helper()
	ctx := context.Background()
	rows, err := f.owner.Query(ctx, `DELETE FROM jobs WHERE kind = $1 RETURNING id, payload`, ai.KindRequest)
	if err != nil {
		f.t.Fatal(err)
	}
	var js []jobs.Job
	for rows.Next() {
		var j jobs.Job
		if err := rows.Scan(&j.ID, &j.Payload); err != nil {
			f.t.Fatal(err)
		}
		j.Kind, j.Attempt = ai.KindRequest, 1
		js = append(js, j)
	}
	rows.Close()
	for _, j := range js {
		if err := f.ai.RequestHandler()(ctx, j); err != nil {
			f.t.Fatalf("ai job: %v", err)
		}
	}
	return len(js)
}

// task reads tasks/get's answer.
func (c *client) task(id string) map[string]any {
	c.f.t.Helper()
	return c.result("tasks/get", map[string]any{"taskId": id})
}

// The 2026-07-28 tasks extension: a declaring client's export runs as a
// task (CreateTaskResult), polled with tasks/get until completed with the
// tool's result inline; tasks/update and tasks/cancel acknowledge; the
// extension is advertised, and needed to call tasks/*; Mcp-Name must be the
// task's id; an expired task is not found.
func TestTasksModernLifecycle(t *testing.T) {
	f := newFixture(t)
	w := f.seed(f.w.A.Org.ID, f.w.A.Professor.ID, f.w.ProfA, "Tâches")
	tok := f.token(f.w.A.Professor.ID, f.w.A.Org.ID)
	c := f.tasker(tok)
	disc := c.result("server/discover", nil)
	if ext, _ := disc["capabilities"].(map[string]any)["extensions"].(map[string]any); ext[mcp.ExtTasks] == nil {
		t.Errorf("discover: %v", disc["capabilities"])
	}
	res := c.call("export_gradebook", map[string]any{"class_id": w.class.String()})
	id, _ := res["taskId"].(string)
	if res["resultType"] != "task" || res["status"] != "working" || id == "" || res["ttlMs"] != float64(time.Hour.Milliseconds()) ||
		res["pollIntervalMs"] == nil || res["createdAt"] == nil || res["content"] != nil {
		t.Fatalf("create: %v", res)
	}
	if n := f.scalar(`SELECT count(*) FROM mcp_files`); n != 0 {
		t.Fatalf("the export ran in the request: %d files", n)
	}
	// Creating the task counted one call; polling counts only against
	// the protocol ceiling.
	day := func() int {
		return f.scalar(`SELECT coalesce(sum(count), 0)::int FROM mcp_usage WHERE account_id = $1 AND bucket = 'day'`, f.w.A.Professor.ID)
	}
	calls := day()
	for range 5 {
		if got := c.task(id); got["status"] != "working" || got["result"] != nil {
			t.Errorf("working: %v", got)
		}
	}
	if day() != calls || calls != 1 {
		t.Errorf("polls counted: %d then %d", calls, day())
	}
	// Without the extension declared: -32021.
	plain := f.modern(tok)
	if rec, body := plain.rpc("tasks/get", map[string]any{"taskId": id}); rec.Code != http.StatusBadRequest || rpcCode(body) != -32021 {
		t.Errorf("undeclared: %d %s", rec.Code, rec.Body)
	}
	// Mcp-Name must be the task's id.
	c.headers = map[string]string{"Mcp-Name": uuid.NewString()}
	if _, body := c.rpc("tasks/get", map[string]any{"taskId": id}); rpcCode(body) != -32020 {
		t.Errorf("Mcp-Name: %v", body)
	}
	c.headers = nil
	// 2025-11-25's methods are not 2026-07-28's.
	if rec, body := c.rpc("tasks/list", nil); rec.Code != http.StatusNotFound || rpcCode(body) != -32601 {
		t.Errorf("tasks/list: %d %s", rec.Code, rec.Body)
	}
	if n := f.runTasks(); n != 1 {
		t.Fatalf("%d task jobs", n)
	}
	got := c.task(id)
	result, _ := got["result"].(map[string]any)
	sc, _ := result["structuredContent"].(map[string]any)
	uri, _ := sc["uri"].(string)
	if got["status"] != "completed" || got["resultType"] != "complete" || result["isError"] != false || !strings.HasPrefix(uri, testBase+mcp.PathFiles) {
		t.Fatalf("completed: %v", got)
	}
	content, _ := result["content"].([]any)
	if len(content) != 2 || content[1].(map[string]any)["type"] != "resource_link" {
		t.Errorf("resource_link: %v", content)
	}
	// The file is the grant's, once.
	if rec := serve(f.h, newGet(strings.TrimPrefix(uri, testBase), tok)); rec.Code != http.StatusOK {
		t.Errorf("download: %d", rec.Code)
	}
	// The run is audited (method task); its arguments leave the row.
	if n := f.scalar(`SELECT count(*) FROM audit_log WHERE action = 'mcp.tool_called' AND meta->>'tool' = 'export_gradebook' AND meta->>'method' = 'task'
		AND meta->>'result' = 'ok' AND meta->>'via' = 'mcp' AND meta->>'grant_id' = $1`, f.grantOf(tok).String()); n != 1 {
		t.Errorf("audit: %d", n)
	}
	if n := f.scalar(`SELECT count(*) FROM mcp_tasks WHERE args <> '{}'`); n != 0 {
		t.Errorf("arguments kept: %d", n)
	}
	if r := c.result("tasks/update", map[string]any{"taskId": id, "inputResponses": map[string]any{}}); len(r) != 2 { // resultType, _meta
		t.Errorf("update: %v", r)
	}
	if r := c.result("tasks/cancel", map[string]any{"taskId": id}); r["status"] != nil {
		t.Errorf("cancel acknowledged: %v", r)
	}
	if got := c.task(id); got["status"] != "completed" {
		t.Errorf("a completed task stays completed: %v", got)
	}
	// Unknown and expired tasks: -32602.
	if _, body := c.rpc("tasks/get", map[string]any{"taskId": uuid.NewString()}); rpcCode(body) != -32602 {
		t.Errorf("unknown: %v", body)
	}
	f.exec(`UPDATE mcp_tasks SET expires_at = now() - interval '1 second' WHERE id = $1`, id)
	if _, body := c.rpc("tasks/get", map[string]any{"taskId": id}); rpcCode(body) != -32602 {
		t.Errorf("expired: %v", body)
	}
	// Cancelling a working task: it ends cancelled and never runs.
	res = c.call("export_attendance", map[string]any{"class_id": w.class.String()})
	id2, _ := res["taskId"].(string)
	c.result("tasks/cancel", map[string]any{"taskId": id2})
	f.runTasks()
	if got := c.task(id2); got["status"] != "cancelled" || got["result"] != nil {
		t.Errorf("cancelled: %v", got)
	}
	if n := f.scalar(`SELECT count(*) FROM mcp_files`); n != 0 { // the first was read, and went
		t.Errorf("a cancelled export ran: %d files", n)
	}
}

// 2025-11-25 tasks: the capability, execution.taskSupport, params.task with
// its ttl clamped, tasks/get, tasks/list, tasks/result (waiting, then the
// tool's result with related-task), tasks/cancel of a working task (the
// task) and of a terminal one (-32602); a tool that is not task-capable
// refuses a task (-32601); 2025-06-18 ignores params.task.
func TestTasksLegacy(t *testing.T) {
	f := newFixture(t)
	f.m.SetTimings(25*time.Second, 10*time.Millisecond, 10*time.Millisecond)
	w := f.seed(f.w.A.Org.ID, f.w.A.Professor.ID, f.w.ProfA, "Héritage")
	tok := f.token(f.w.A.Professor.ID, f.w.A.Org.ID)
	c := &client{f: f, token: tok}
	_, body := c.rpc("initialize", map[string]any{"protocolVersion": mcp.VersionLegacy, "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "t", "version": "1"}})
	caps, _ := body["result"].(map[string]any)["capabilities"].(map[string]any)
	tc, _ := caps["tasks"].(map[string]any)
	req, _ := tc["requests"].(map[string]any)
	if tc["list"] == nil || tc["cancel"] == nil || req["tools"].(map[string]any)["call"] == nil {
		t.Errorf("capabilities: %v", caps)
	}
	c = f.legacy(tok)
	for _, d := range c.result("tools/list", nil)["tools"].([]any) {
		tool := d.(map[string]any)
		ex, _ := tool["execution"].(map[string]any)
		want := map[string]bool{"export_gradebook": true, "export_attendance": true}[tool["name"].(string)]
		if (ex["taskSupport"] == "optional") != want {
			t.Errorf("%s: execution %v", tool["name"], ex)
		}
	}
	args := map[string]any{"class_id": w.class.String()}
	res := c.result("tools/call", map[string]any{"name": "export_gradebook", "arguments": args, "task": map[string]any{"ttl": 1000}})
	tk, _ := res["task"].(map[string]any)
	id, _ := tk["taskId"].(string)
	if tk["status"] != "working" || tk["ttl"] != float64(5*time.Minute.Milliseconds()) || tk["pollInterval"] == nil || res["content"] != nil {
		t.Fatalf("create: %v", res)
	}
	if got := c.result("tasks/get", map[string]any{"taskId": id}); got["status"] != "working" || got["taskId"] != id {
		t.Errorf("get: %v", got)
	}
	list := c.result("tasks/list", nil)
	if ts, _ := list["tasks"].([]any); len(ts) != 1 || ts[0].(map[string]any)["taskId"] != id {
		t.Errorf("list: %v", list)
	}
	f.m.SetTimings(50*time.Millisecond, 10*time.Millisecond, 10*time.Millisecond)
	if _, body := c.rpc("tasks/result", map[string]any{"taskId": id}); rpcCode(body) != -32030 {
		t.Errorf("result while working: %v", body)
	}
	f.m.SetTimings(25*time.Second, 10*time.Millisecond, 10*time.Millisecond)
	f.runTasks()
	r := c.result("tasks/result", map[string]any{"taskId": id})
	meta, _ := r["_meta"].(map[string]any)
	if r["isError"] != false || r["structuredContent"] == nil || meta["io.modelcontextprotocol/related-task"].(map[string]any)["taskId"] != id {
		t.Errorf("result: %v", r)
	}
	if _, body := c.rpc("tasks/cancel", map[string]any{"taskId": id}); rpcCode(body) != -32602 ||
		!strings.Contains(fmt.Sprint(body["error"]), "terminal status 'completed'") {
		t.Errorf("cancel completed: %v", body)
	}
	// A failed run (a tool error) is a failed task here; its result is the tool's.
	res = c.result("tools/call", map[string]any{"name": "export_gradebook", "arguments": map[string]any{"class_id": uuid.NewString()}, "task": map[string]any{}})
	bad := res["task"].(map[string]any)["taskId"].(string)
	f.runTasks()
	if got := c.result("tasks/get", map[string]any{"taskId": bad}); got["status"] != "failed" {
		t.Errorf("tool error: %v", got)
	}
	if r := c.result("tasks/result", map[string]any{"taskId": bad}); r["isError"] != true {
		t.Errorf("tool error's result: %v", r)
	}
	// Cancelling a working task answers it, cancelled.
	res = c.result("tools/call", map[string]any{"name": "export_attendance", "arguments": args, "task": map[string]any{}})
	id3 := res["task"].(map[string]any)["taskId"].(string)
	if got := c.result("tasks/cancel", map[string]any{"taskId": id3}); got["status"] != "cancelled" {
		t.Errorf("cancel: %v", got)
	}
	f.runTasks()
	if _, body := c.rpc("tasks/result", map[string]any{"taskId": id3}); rpcCode(body) != -32602 {
		t.Errorf("result of a cancelled task: %v", body)
	}
	// Not task-capable: -32601.
	if _, body := c.rpc("tools/call", map[string]any{"name": "classes_list", "arguments": map[string]any{}, "task": map[string]any{}}); rpcCode(body) != -32601 {
		t.Errorf("classes_list as a task: %v", body)
	}
	// 2025-06-18: no tasks capability; params.task is ignored (synchronous).
	old := &client{f: f, token: tok}
	rec, body := old.rpc("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "t", "version": "1"}})
	old.session = rec.Header().Get("Mcp-Session-Id")
	if body["result"].(map[string]any)["capabilities"].(map[string]any)["tasks"] != nil {
		t.Errorf("2025-06-18 capabilities: %v", body)
	}
	old.headers = map[string]string{"MCP-Protocol-Version": "2025-06-18"}
	if r := old.result("tools/call", map[string]any{"name": "export_gradebook", "arguments": args, "task": map[string]any{}}); r["isError"] != false || r["task"] != nil {
		t.Errorf("2025-06-18: %v", r)
	}
	if _, body := old.rpc("tasks/list", nil); rpcCode(body) != -32601 {
		t.Errorf("2025-06-18 tasks/list: %v", body)
	}
}

// A task is its grant's: another grant of the same professor, a colleague
// and another org's professor get not found for its id (get, result,
// cancel), and tasks/list shows each grant its own only.
func TestTasksIDOR(t *testing.T) {
	f := newFixture(t)
	w := f.seed(f.w.A.Org.ID, f.w.A.Professor.ID, f.w.ProfA, "Mienne")
	mine := f.tasker(f.token(f.w.A.Professor.ID, f.w.A.Org.ID))
	id, _ := mine.call("export_gradebook", map[string]any{"class_id": w.class.String()})["taskId"].(string)
	colleague, _ := f.professor(f.w.A.Org.ID, "Collègue")
	for name, tok := range map[string]string{
		"another grant": f.token(f.w.A.Professor.ID, f.w.A.Org.ID),
		"colleague":     f.token(colleague.ID, f.w.A.Org.ID),
		"other org":     f.token(f.w.B.Professor.ID, f.w.B.Org.ID),
	} {
		other := f.tasker(tok)
		for _, m := range []string{"tasks/get", "tasks/cancel", "tasks/update"} {
			if _, body := other.rpc(m, map[string]any{"taskId": id}); rpcCode(body) != -32602 {
				t.Errorf("%s %s: %v", name, m, body)
			}
		}
		legacy := f.legacy(tok)
		for _, m := range []string{"tasks/get", "tasks/result", "tasks/cancel"} {
			if _, body := legacy.rpc(m, map[string]any{"taskId": id}); rpcCode(body) != -32602 {
				t.Errorf("%s legacy %s: %v", name, m, body)
			}
		}
		if ts := legacy.result("tasks/list", nil)["tasks"].([]any); len(ts) != 0 {
			t.Errorf("%s lists %v", name, ts)
		}
	}
	if got := mine.task(id); got["status"] != "working" {
		t.Errorf("the task changed: %v", got)
	}
}

// Scopes: a read-only connection runs the exports as tasks but not the
// task write tools (403 step-up, no task); a task whose grant is revoked
// before it runs fails, and runs nothing.
func TestTasksScope(t *testing.T) {
	f := newFixture(t)
	w := f.seed(f.w.A.Org.ID, f.w.A.Professor.ID, f.w.ProfA, "Portée")
	ro := f.token(f.w.A.Professor.ID, f.w.A.Org.ID)
	c := f.tasker(ro)
	for tool, args := range map[string]map[string]any{
		"roster_import":      {"class_id": w.class.String(), "rows": []any{map[string]any{"name": "X", "email": "x@etu.test"}}},
		"questions_generate": {"course_id": w.course.String(), "provider": "openai", "topic": "x", "kinds": []any{"single"}, "count": 1},
	} {
		if rec, body := c.rpc("tools/call", map[string]any{"name": tool, "arguments": args}); rec.Code != http.StatusForbidden || rpcCode(body) != -32600 {
			t.Errorf("%s read-only: %d %s", tool, rec.Code, rec.Body)
		}
	}
	if n := f.scalar(`SELECT count(*) FROM mcp_tasks`); n != 0 {
		t.Errorf("%d tasks", n)
	}
	id, _ := c.call("export_gradebook", map[string]any{"class_id": w.class.String()})["taskId"].(string)
	if id == "" {
		t.Fatal("read-only export: no task")
	}
	f.exec(`UPDATE mcp_grants SET revoked_at = now(), revoked_reason = 'professor' WHERE id = $1`, f.grantOf(ro))
	f.runTasks()
	var status, msg string
	if err := f.owner.QueryRow(context.Background(), `SELECT status, error->>'message' FROM mcp_tasks WHERE id = $1`, id).Scan(&status, &msg); err != nil ||
		status != "failed" || !strings.Contains(msg, "revoked") {
		t.Errorf("revoked grant: %s %q %v", status, msg, err)
	}
	if n := f.scalar(`SELECT count(*) FROM mcp_files`); n != 0 {
		t.Errorf("a revoked grant's task ran")
	}
}

// Without a task (no extension declared, no params.task) the task-capable
// tools answer as before, synchronously.
func TestTasksSyncFallback(t *testing.T) {
	f := newFixture(t)
	w := f.seed(f.w.A.Org.ID, f.w.A.Professor.ID, f.w.ProfA, "Synchrone")
	tok := f.rw(f.w.A.Professor.ID, f.w.A.Org.ID)
	for name, c := range map[string]*client{"modern": f.modern(tok), "legacy": f.legacy(tok)} {
		sc := c.ok("export_gradebook", map[string]any{"class_id": w.class.String()})
		if sc["uri"] == nil {
			t.Errorf("%s export: %v", name, sc)
		}
		sc = c.ok("roster_import", map[string]any{"class_id": w.class.String(), "dry_run": true,
			"rows": []any{map[string]any{"institutional_id": "S" + name, "name": "Sync " + name}}})
		if sc["dry_run"] != true || numIn(sc, "counts", "new") != 1 {
			t.Errorf("%s roster dry run: %v", name, sc)
		}
	}
	if n := f.scalar(`SELECT count(*) FROM mcp_tasks`); n != 0 {
		t.Errorf("%d tasks", n)
	}
}

func numIn(m map[string]any, k, n string) int {
	x, _ := m[k].(map[string]any)
	v, _ := x[n].(float64)
	return int(v)
}

// rosterRows makes n rows of new students.
func rosterRows(prefix string, n int) []any {
	out := make([]any, n)
	for i := range n {
		out[i] = map[string]any{"institutional_id": fmt.Sprintf("%s%03d", prefix, i), "name": fmt.Sprintf("Étudiant %s %d", prefix, i), "td": "TD1"}
	}
	return out
}

// roster_import: the web app's import (entries, groups, audit via MCP);
// a dry run changes nothing; a foreign class is not found (dry run or
// not, nothing written); csv and rows exclude each other; over 20 rows,
// invite_new and remove_absent are confirmed (form or token) with the
// counts; as a task it is confirmed first, then runs on the queue.
func TestRosterImportTool(t *testing.T) {
	f := newFixture(t)
	w := f.seed(f.w.A.Org.ID, f.w.A.Professor.ID, f.w.ProfA, "Liste")
	colleague, cookie := f.professor(f.w.A.Org.ID, "Collègue")
	foreign := f.seed(f.w.A.Org.ID, colleague.ID, cookie, "Autre")
	other := f.seed(f.w.B.Org.ID, f.w.B.Professor.ID, f.w.ProfB, "Ailleurs")
	tok := f.rw(f.w.A.Professor.ID, f.w.A.Org.ID)
	c := f.elicit(tok)
	entries := func(class uuid.UUID) int {
		return f.scalar(`SELECT count(*) FROM roster_entries WHERE class_id = $1 AND state = 'active'`, class)
	}
	// IDOR: another professor's class, another org's.
	for _, v := range []world{foreign, other} {
		for _, args := range []map[string]any{
			{"class_id": v.class.String(), "rows": rosterRows("X", 2), "dry_run": true},
			{"class_id": v.class.String(), "rows": rosterRows("X", 2)},
			{"class_id": v.class.String(), "rows": rosterRows("X", 25)},
			{"class_id": v.class.String(), "csv": "id;nom\nX1;Y", "invite_new": true},
		} {
			if code, text := c.fail("roster_import", args); code != "not_found" || strings.Contains(text, v.title) {
				t.Errorf("foreign class %v: %s %s", args["class_id"], code, text)
			}
		}
		if n := entries(v.class) + f.scalar(`SELECT count(*) FROM roster_imports WHERE class_id = $1`, v.class); n != 0 {
			t.Errorf("foreign class written: %d", n)
		}
	}
	if code, _ := c.fail("roster_import", map[string]any{"class_id": w.class.String(), "csv": "a,b\n1,2", "rows": rosterRows("Z", 1)}); code != "invalid_argument" {
		t.Errorf("csv and rows: %s", code)
	}
	// A dry run: the counts, nothing written.
	sc := c.ok("roster_import", map[string]any{"class_id": w.class.String(), "rows": rosterRows("D", 30), "dry_run": true})
	if numIn(sc, "counts", "new") != 30 || sc["import_id"] != nil || entries(w.class) != 0 || f.scalar(`SELECT count(*) FROM roster_imports`) != 0 {
		t.Errorf("dry run: %v", sc)
	}
	// 3 rows by CSV: unconfirmed, the web app's import.
	sc = c.ok("roster_import", map[string]any{"class_id": w.class.String(), "create_groups": true,
		"csv": "Matricule;Nom;TD\nA001;Alaoui Sara;TD1\nA002;Bennani Omar;TD1\nA003;Chraibi Lina;TD2"})
	if numIn(sc, "summary", "created") != 3 || numIn(sc, "summary", "groups_created") != 2 || entries(w.class) != 3 {
		t.Fatalf("import: %v", sc)
	}
	grant := f.grantOf(tok).String()
	if n := f.scalar(`SELECT count(*) FROM audit_log WHERE action = 'class.roster_imported' AND meta->>'via' = 'mcp' AND meta->>'grant_id' = $1`, grant); n != 1 {
		t.Errorf("domain audit: %d", n)
	}
	if n := f.scalar(`SELECT count(*) FROM audit_log WHERE action = 'mcp.tool_called' AND meta->>'tool' = 'roster_import' AND meta->>'grant_id' = $1
		AND meta->>'result' = 'ok'`, grant); n != 2 {
		t.Errorf("mcp.tool_called: %d", n)
	}
	// 25 rows: confirmed, with the counts.
	args := map[string]any{"class_id": w.class.String(), "rows": rosterRows("C", 25), "create_groups": true}
	res, state := ask(t, c, "roster_import", args)
	form := fmt.Sprint(res["inputRequests"])
	if !strings.Contains(form, "25 lignes") || !strings.Contains(form, "25 nouvelles entrées") || entries(w.class) != 3 {
		t.Errorf("preview: %s", form)
	}
	if r := confirm(t, c, "roster_import", args, state, "accept"); r["isError"] != false || entries(w.class) != 28 {
		t.Errorf("confirmed: %v", textOf(r))
	}
	// remove_absent (3 rows, still confirmed): the absent are named untrusted_ in the details.
	lc := f.legacy(tok)
	rm := map[string]any{"class_id": w.class.String(), "rows": rosterRows("C", 3), "remove_absent": true, "create_groups": true}
	tk, pv := legacyToken(t, lc, "roster_import", rm)
	// 25 entries and the class's 2 seeded members the list leaves out.
	if !strings.Contains(pv, "27 étudiants absents de la liste seront retirés") || entries(w.class) != 28 {
		t.Errorf("remove_absent preview: %s", pv)
	}
	e := errorOf(lc.call("roster_import", rm))
	if !strings.Contains(fmt.Sprint(e["details"]), "untrusted_name") {
		t.Errorf("absent details: %v", e["details"])
	}
	if r := lc.call("roster_import", with(rm, mcp.ArgConfirmationToken, tk)); r["isError"] != false || entries(w.class) != 3 {
		t.Errorf("remove_absent: %s (%d entries)", textOf(r), entries(w.class))
	}
	// As a task: confirmed synchronously, then queued, then run.
	tc := f.tasker(tok)
	big := map[string]any{"class_id": w.class.String(), "rows": rosterRows("T", 22), "create_groups": true}
	_, state = ask(t, tc, "roster_import", big)
	created := confirm(t, tc, "roster_import", big, state, "accept")
	id, _ := created["taskId"].(string)
	if created["resultType"] != "task" || id == "" || entries(w.class) != 3 {
		t.Fatalf("task: %v", created)
	}
	f.runTasks()
	got := tc.task(id)
	if got["status"] != "completed" || entries(w.class) != 25 {
		t.Errorf("task run: %v (%d entries)", got, entries(w.class))
	}
	if n := f.scalar(`SELECT count(*) FROM audit_log WHERE action = 'mcp.tool_called' AND meta->>'tool' = 'roster_import' AND meta->>'method' = 'task' AND meta->>'result' = 'ok'`); n != 1 {
		t.Errorf("task audit: %d", n)
	}
	if n := f.scalar(`SELECT count(*) FROM mcp_tasks WHERE id = $1 AND NOT cancellable`, id); n != 1 {
		t.Errorf("the run was not sealed before its commit")
	}
}

// fakeAI serves the fake provider and saves the professor's key.
func fakeAI(t *testing.T, f *fixture, fake http.Handler) {
	t.Helper()
	srv := httptest.NewTLSServer(fake)
	t.Cleanup(srv.Close)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	tlsCfg := srv.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	tlsCfg.RootCAs = roots
	f.ai.WithClient(netguard.New(netguard.Options{AllowInsecureLocal: true, TLSConfig: tlsCfg, Timeout: 10 * time.Second}))
	body := `{"key":"sk-test-MCPsecret-1234","model":"gpt-test","base_url":"` + srv.URL + `/v1"}`
	if rec := f.do("PUT", "/app/ai/keys/openai", body, f.w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("save key: %d %s", rec.Code, rec.Body)
	}
}

const genAnswer = `{"questions":[` +
	`{"kind":"single","prompt":"Quelle structure est FIFO ?","choices":[{"text":"File","correct":true},{"text":"Pile","correct":false}],"value":null,"number":null,"tolerance":null,"accepted":[]},` +
	`{"kind":"true_false","prompt":"Une pile est LIFO.","choices":[],"value":true,"number":null,"tolerance":null,"accepted":[]}` +
	`]}`

// questions_generate: the web app's generation with the AI faked; as a
// task it waits for the AI request and answers the drafts (in no bank);
// synchronously a generation still running is answered as running; the
// AI's caps refuse with a tool error; a cancelled task cancels its
// generation; a foreign course is not found.
func TestQuestionsGenerateTool(t *testing.T) {
	f := newFixture(t)
	f.m.SetTimings(25*time.Second, 10*time.Millisecond, 5*time.Millisecond)
	w := f.seed(f.w.A.Org.ID, f.w.A.Professor.ID, f.w.ProfA, "IA")
	other := f.seed(f.w.B.Org.ID, f.w.B.Professor.ID, f.w.ProfB, "Autre IA")
	fake := aifake.New()
	fake.SetDefault(aifake.Reply{Content: genAnswer, TokensIn: 100, TokensOut: 50})
	fakeAI(t, f, fake)
	tok := f.rw(f.w.A.Professor.ID, f.w.A.Org.ID)
	args := map[string]any{"course_id": w.course.String(), "provider": "openai", "topic": "Files et piles",
		"kinds": []any{"single", "true_false"}, "count": 2}
	tc := f.tasker(tok)
	if code, _ := f.modern(tok).fail("questions_generate", with(args, "course_id", other.course.String())); code != "not_found" {
		t.Errorf("foreign course: %s", code)
	}
	// As a task, the run is refused the same (a tool error).
	foreign, _ := tc.call("questions_generate", with(args, "course_id", other.course.String()))["taskId"].(string)
	f.runTasks()
	if r, _ := tc.task(foreign)["result"].(map[string]any); r["isError"] != true || !strings.Contains(textOf(r), "not_found") {
		t.Errorf("foreign course as a task: %v", r)
	}
	created := tc.call("questions_generate", args)
	id, _ := created["taskId"].(string)
	if id == "" {
		t.Fatalf("no task: %v", created)
	}
	// The task's run waits for the AI request, which the AI worker runs.
	var wg sync.WaitGroup
	wg.Go(func() { f.runTasks() })
	deadline := time.Now().Add(10 * time.Second)
	for f.runAIJobs() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	wg.Wait()
	got := tc.task(id)
	sc, _ := got["result"].(map[string]any)["structuredContent"].(map[string]any)
	drafts, _ := sc["drafts"].([]any)
	if got["status"] != "completed" || sc["status"] != "done" || len(drafts) != 2 {
		t.Fatalf("generated: %v", got)
	}
	if err := mcp.Validate(toolNamed(f, "questions_generate").Output, sc); err != nil {
		t.Errorf("output: %v", err)
	}
	if n := f.scalar(`SELECT count(*) FROM questions WHERE course_id = $1`, w.course); n != 0 {
		t.Errorf("%d questions in the bank", n)
	}
	if n := f.scalar(`SELECT count(*) FROM ai_question_drafts WHERE course_id = $1`, w.course); n != 2 {
		t.Errorf("%d drafts", n)
	}
	// Synchronously, a generation still running is answered as running.
	// (The call keeps about 3 s for its answer: 3.5 s leaves it 0.5 s to wait.)
	f.m.SetTimings(3500*time.Millisecond, 10*time.Millisecond, 5*time.Millisecond)
	syncRes := f.modern(tok).ok("questions_generate", args)
	if syncRes["status"] != "running" || syncRes["generation_id"] == nil {
		t.Errorf("sync: %v", syncRes)
	}
	// The AI's caps: three open generations (ai_busy), a tool error.
	f.modern(tok).ok("questions_generate", args)
	f.modern(tok).ok("questions_generate", args)
	e := errorOf(f.modern(tok).call("questions_generate", args))
	if e["code"] != "rate_limited" || e["api_code"] != "ai_busy" {
		t.Errorf("AI cap: %v", e)
	}
	f.runAIJobs()
	// A cancelled task cancels its generation.
	f.m.SetTimings(25*time.Second, 10*time.Millisecond, 5*time.Millisecond)
	id, _ = tc.call("questions_generate", args)["taskId"].(string)
	wg.Go(func() { f.runTasks() })
	until := time.Now().Add(10 * time.Second)
	for f.scalar(`SELECT count(*) FROM mcp_tasks WHERE id = $1 AND (progress ? 'generation_id' OR status <> 'working')`, id) == 0 && time.Now().Before(until) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := tc.task(id); got["status"] != "working" {
		t.Fatalf("the generation did not start: %v", got)
	}
	tc.result("tasks/cancel", map[string]any{"taskId": id})
	wg.Wait()
	var gid string
	if err := f.owner.QueryRow(context.Background(), `SELECT progress->>'generation_id' FROM mcp_tasks WHERE id = $1`, id).Scan(&gid); err != nil {
		t.Fatal(err)
	}
	var st string
	if err := f.owner.QueryRow(context.Background(), `SELECT status FROM ai_requests WHERE id = $1`, gid).Scan(&st); err != nil {
		t.Fatal(err)
	}
	if got := tc.task(id); got["status"] != "cancelled" || st != "canceled" {
		t.Errorf("cancelled: %v, generation %s", got, st)
	}
}

func toolNamed(f *fixture, name string) *mcp.Tool {
	for _, t := range f.m.Tools() {
		if t.Name == name {
			return t
		}
	}
	f.t.Fatalf("no tool %s", name)
	return nil
}

// Without an AI key: the web app's refusal (409 ai_no_key), a tool error.
func TestQuestionsGenerateNoKey(t *testing.T) {
	f := newFixture(t)
	w := f.seed(f.w.A.Org.ID, f.w.A.Professor.ID, f.w.ProfA, "Sans IA")
	c := f.modern(f.rw(f.w.A.Professor.ID, f.w.A.Org.ID))
	e := errorOf(c.call("questions_generate", map[string]any{"course_id": w.course.String(), "provider": "openai", "topic": "x", "kinds": []any{"single"}, "count": 1}))
	if e["code"] != "conflict" || e["api_code"] != "ai_no_key" {
		t.Errorf("no key: %v", e)
	}
}

// At most 3 tasks work at once per professor, every grant together: the
// fourth is the tool error too_many_tasks (no task); once one ends,
// another may start.
func TestTasksConcurrencyCap(t *testing.T) {
	f := newFixture(t)
	w := f.seed(f.w.A.Org.ID, f.w.A.Professor.ID, f.w.ProfA, "Plafond")
	a := f.tasker(f.token(f.w.A.Professor.ID, f.w.A.Org.ID))
	b := f.tasker(f.token(f.w.A.Professor.ID, f.w.A.Org.ID))
	args := map[string]any{"class_id": w.class.String()}
	for _, c := range []*client{a, a, b} {
		if r := c.call("export_gradebook", args); r["resultType"] != "task" {
			t.Fatalf("task: %v", r)
		}
	}
	for _, c := range []*client{a, b} {
		e := errorOf(c.call("export_attendance", args))
		if e["code"] != "too_many_tasks" || e["limit"] != float64(mcp.MaxRunningTasks) {
			t.Errorf("fourth: %v", e)
		}
	}
	if n := f.scalar(`SELECT count(*) FROM mcp_tasks`); n != 3 {
		t.Errorf("%d tasks", n)
	}
	// Another professor is not bound by this one's tasks.
	colleague, cookie := f.professor(f.w.A.Org.ID, "Collègue")
	cw := f.seed(f.w.A.Org.ID, colleague.ID, cookie, "Sienne")
	if r := f.tasker(f.token(colleague.ID, f.w.A.Org.ID)).call("export_gradebook", map[string]any{"class_id": cw.class.String()}); r["resultType"] != "task" {
		t.Errorf("colleague: %v", r)
	}
	f.runTasks()
	if r := a.call("export_attendance", args); r["resultType"] != "task" {
		t.Errorf("after the runs: %v", r)
	}
}

// The sweeper's prune: a task past its ttl goes; a started task still
// working long after its last update (its run lost) fails as interrupted;
// a task never started fails "not started" an hour after its creation,
// not before; others stay. A second run of a task that began its write
// fails as interrupted.
func TestTasksPrune(t *testing.T) {
	f := newFixture(t)
	w := f.seed(f.w.A.Org.ID, f.w.A.Professor.ID, f.w.ProfA, "Ménage")
	c := f.tasker(f.token(f.w.A.Professor.ID, f.w.A.Org.ID))
	args := map[string]any{"class_id": w.class.String()}
	ids := make([]string, 3)
	for i := range ids {
		ids[i], _ = c.call("export_gradebook", args)["taskId"].(string)
	}
	f.exec(`DELETE FROM jobs WHERE kind = $1`, mcp.KindTask)
	f.exec(`UPDATE mcp_tasks SET expires_at = now() - interval '1 second' WHERE id = $1`, ids[0])
	// Started (a run), silent 16 minutes: its run was lost.
	f.exec(`UPDATE mcp_tasks SET runs = 1, updated_at = now() - interval '16 minutes' WHERE id = $1`, ids[1])
	// Never started, silent as long: it only waits, and stays.
	f.exec(`UPDATE mcp_tasks SET updated_at = now() - interval '16 minutes' WHERE id = $1`, ids[2])
	prune := func() {
		if err := mcp.PruneTasks(context.Background(), f.api); err != nil {
			t.Fatal(err)
		}
	}
	prune()
	if n := f.scalar(`SELECT count(*) FROM mcp_tasks WHERE id = $1`, ids[0]); n != 0 {
		t.Errorf("expired task kept")
	}
	if got := c.task(ids[1]); got["status"] != "failed" || got["error"].(map[string]any)["code"] != float64(-32603) ||
		!strings.Contains(fmt.Sprint(got["error"]), "interrupted") {
		t.Errorf("stale task: %v", got)
	}
	if got := c.task(ids[2]); got["status"] != "working" {
		t.Errorf("waiting task: %v", got)
	}
	// Never started an hour after its creation: failed, "not started".
	f.exec(`UPDATE mcp_tasks SET created_at = now() - interval '61 minutes' WHERE id = $1`, ids[2])
	prune()
	if got := c.task(ids[2]); got["status"] != "failed" || !strings.Contains(fmt.Sprint(got["error"]), "not started") {
		t.Errorf("never started: %v", got)
	}
	// A rerun after the seal: interrupted.
	id, _ := c.call("export_gradebook", args)["taskId"].(string)
	f.exec(`UPDATE mcp_tasks SET cancellable = false, runs = 1 WHERE id = $1`, id)
	f.exec(`DELETE FROM jobs WHERE kind = $1`, mcp.KindTask)
	raw, _ := json.Marshal(map[string]any{"task_id": id, "account_id": f.w.A.Professor.ID, "org_id": f.w.A.Org.ID})
	if err := f.m.TaskHandler()(context.Background(), jobs.Job{Kind: mcp.KindTask, Payload: raw, Attempt: 1}); err != nil {
		t.Fatal(err)
	}
	if got := c.task(id); got["status"] != "failed" || !strings.Contains(fmt.Sprint(got["error"]), "interrupted") {
		t.Errorf("interrupted: %v", got)
	}
}
