package mcp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/ai/aifake"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/mcp"
)

// join adds an active student to the class (a member who joins).
func (f *fixture) join(org, class uuid.UUID, name string) uuid.UUID {
	f.t.Helper()
	acct, member := db.NewID(), db.NewID()
	f.exec(`INSERT INTO accounts (id, kind, org_id, email, display_name) VALUES ($1, 'student', $2, $3, $4)`, acct, org, acct.String()+"@etu.test", name)
	f.exec(`INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, member, org, class, acct)
	return member
}

// taskError is a failed task's JSON-RPC error (tasks/get, 2026-07-28).
func taskError(t *testing.T, got map[string]any) map[string]any {
	t.Helper()
	e, _ := got["error"].(map[string]any)
	if got["status"] != "failed" || e == nil {
		t.Fatalf("not failed: %v", got)
	}
	return e
}

// remove_absent removes only the absent students the professor confirmed:
// a member who joins between the confirmation and the run (synchronous,
// count changed) and a swap of absent students (as a task, same count,
// another set) are refused absent_changed, nothing removed, the draft
// discarded.
func TestRosterImportAbsentGuard(t *testing.T) {
	f := newFixture(t)
	org := f.w.A.Org.ID
	w := f.seed(org, f.w.A.Professor.ID, f.w.ProfA, "Absents")
	tok := f.rw(f.w.A.Professor.ID, org)
	lc := f.legacy(tok)
	members := func() int {
		return f.scalar(`SELECT count(*) FROM class_members WHERE class_id = $1 AND status = 'active'`, w.class)
	}
	base := map[string]any{"class_id": w.class.String(), "rows": rosterRows("K", 3), "create_groups": true}
	lc.ok("roster_import", base)
	rm := with(base, "remove_absent", true)
	tk, pv := legacyToken(t, lc, "roster_import", rm)
	if !strings.Contains(pv, "2 étudiants absents de la liste seront retirés") {
		t.Fatalf("preview: %s", pv)
	}
	f.join(org, w.class, "Retardataire Un")
	e := errorOf(lc.call("roster_import", with(rm, mcp.ArgConfirmationToken, tk)))
	if e["code"] != "conflict" || e["api_code"] != "absent_changed" || members() != 3 {
		t.Fatalf("a member joined: %v (%d members)", e, members())
	}
	// As a task: confirmed with 3 absent, then one leaves and one joins.
	tc := f.tasker(tok)
	_, state := ask(t, tc, "roster_import", rm)
	created := confirm(t, tc, "roster_import", rm, state, "accept")
	id, _ := created["taskId"].(string)
	if id == "" {
		t.Fatalf("task: %v", created)
	}
	f.exec(`UPDATE class_members SET status = 'removed' WHERE id = $1`, w.students[0])
	f.join(org, w.class, "Retardataire Deux")
	f.runTasks()
	got := tc.task(id)
	res, _ := got["result"].(map[string]any)
	if e := errorOf(res); got["status"] != "completed" || e["api_code"] != "absent_changed" || members() != 3 {
		t.Errorf("swapped absent: %v (%d members)", got, members())
	}
	if n := f.scalar(`SELECT count(*) FROM roster_imports WHERE class_id = $1 AND state = 'draft'`, w.class); n != 0 {
		t.Errorf("%d drafts left", n)
	}
	// With the class as confirmed, the removal goes.
	_, state = ask(t, tc, "roster_import", rm)
	id, _ = confirm(t, tc, "roster_import", rm, state, "accept")["taskId"].(string)
	f.runTasks()
	if got := tc.task(id); got["status"] != "completed" || members() != 0 {
		t.Errorf("confirmed removal: %v (%d members)", got, members())
	}
}

// A task's run checks its grant as a request's token would: the kill
// switch, the provider, MCP turned off for the professor, the org
// archived, the professor no longer active, the grant revoked (leaving
// the org revokes it) each fail the task with their code, nothing run.
func TestTasksGrantChecks(t *testing.T) {
	f := newFixture(t)
	org, prof := f.w.A.Org.ID, f.w.A.Professor.ID
	w := f.seed(org, prof, f.w.ProfA, "Garde")
	args := map[string]any{"class_id": w.class.String()}
	cases := []struct{ code, set, reset string }{
		{"mcp_disabled", `UPDATE mcp_settings SET enabled = false`, `UPDATE mcp_settings SET enabled = true`},
		{"provider_disabled", `UPDATE mcp_providers SET enabled = false`, `UPDATE mcp_providers SET enabled = true`},
		{"mcp_disabled_for_account", `INSERT INTO mcp_limit_overrides (account_id, enabled) VALUES ('%[1]s', false)`, `DELETE FROM mcp_limit_overrides`},
		{"org_archived", `UPDATE orgs SET archived_at = now() WHERE id = '%[2]s'`, `UPDATE orgs SET archived_at = NULL WHERE id = '%[2]s'`},
		// Leaving the org revokes the grant (a trigger): grant_revoked.
		{"grant_revoked", `UPDATE org_memberships SET status = 'disabled' WHERE professor_id = '%[1]s' AND org_id = '%[2]s'`,
			`UPDATE org_memberships SET status = 'active' WHERE professor_id = '%[1]s' AND org_id = '%[2]s'`},
		{"account_inactive", `UPDATE accounts SET status = 'disabled' WHERE id = '%[1]s'`, `UPDATE accounts SET status = 'active' WHERE id = '%[1]s'`},
		{"grant_revoked", `UPDATE mcp_grants SET revoked_at = now(), revoked_reason = 'test' WHERE id = '%[3]s'`, ``},
	}
	sql := func(q string, tok string) string {
		if !strings.Contains(q, "%[") {
			return q
		}
		return fmt.Sprintf(q, prof, org, f.grantOf(tok))
	}
	for _, k := range cases {
		tok := f.token(prof, org)
		c := f.tasker(tok)
		id, _ := c.call("export_gradebook", args)["taskId"].(string)
		f.exec(sql(k.set, tok))
		f.runTasks()
		if k.reset != "" {
			f.exec(sql(k.reset, tok))
		}
		// Read the task through a new grant (the condition may have revoked
		// the first, as leaving the org does).
		c = f.tasker(f.token(prof, org))
		f.exec(`UPDATE mcp_tasks SET grant_id = $1 WHERE id = $2`, f.grantOf(c.token), id)
		e := taskError(t, c.task(id))
		if data, _ := e["data"].(map[string]any); data["code"] != k.code {
			t.Errorf("%s: %v", k.code, e)
		}
		if n := f.scalar(`SELECT count(*) FROM mcp_files`); n != 0 {
			t.Errorf("%s: the export ran", k.code)
		}
	}
	// Revoked between the start and the commit: checked again before the
	// seal; nothing written, the draft discarded.
	tok := f.rw(prof, org)
	tc := f.tasker(tok)
	big := map[string]any{"class_id": w.class.String(), "rows": rosterRows("G", 22), "create_groups": true}
	_, state := ask(t, tc, "roster_import", big)
	id, _ := confirm(t, tc, "roster_import", big, state, "accept")["taskId"].(string)
	f.m.SetHook(func(point string) {
		if point == "seal" {
			f.exec(`UPDATE mcp_grants SET revoked_at = now(), revoked_reason = 'test' WHERE id = $1`, f.grantOf(tok))
		}
	})
	defer f.m.SetHook(nil)
	f.runTasks()
	f.m.SetHook(nil)
	owner := f.tasker(f.rw(prof, org))
	f.exec(`UPDATE mcp_tasks SET grant_id = $1 WHERE id = $2`, f.grantOf(owner.token), id)
	e := taskError(t, owner.task(id))
	if data, _ := e["data"].(map[string]any); data["code"] != "grant_revoked" {
		t.Errorf("revoked before the seal: %v", e)
	}
	if n := f.scalar(`SELECT count(*) FROM roster_entries WHERE class_id = $1`, w.class); n != 0 {
		t.Errorf("%d entries written", n)
	}
	if n := f.scalar(`SELECT count(*) FROM roster_imports WHERE class_id = $1 AND state <> 'discarded'`, w.class); n != 0 {
		t.Errorf("draft kept: %d", n)
	}
	if n := f.scalar(`SELECT count(*) FROM mcp_tasks WHERE id = $1 AND cancellable`, id); n != 1 {
		t.Error("sealed though refused")
	}
}

// At most MaxStartedTasks of a professor's tasks run at once: another
// waits (its job queued again, the task not started) until one ends, so
// one professor cannot hold every worker slot.
func TestTasksStartedCap(t *testing.T) {
	f := newFixture(t)
	w := f.seed(f.w.A.Org.ID, f.w.A.Professor.ID, f.w.ProfA, "Créneaux")
	c := f.tasker(f.token(f.w.A.Professor.ID, f.w.A.Org.ID))
	args := map[string]any{"class_id": w.class.String()}
	ids := make([]string, 3)
	for i := range ids {
		ids[i], _ = c.call("export_gradebook", args)["taskId"].(string)
	}
	// Two run elsewhere (started, their jobs claimed).
	f.exec(`UPDATE mcp_tasks SET runs = 1 WHERE id = ANY($1::uuid[])`, ids[:2])
	f.exec(`DELETE FROM jobs WHERE kind = $1 AND payload->>'task_id' = ANY($2::text[])`, mcp.KindTask, ids[:2])
	if n := f.runTasks(); n != 1 {
		t.Fatalf("%d jobs", n)
	}
	if n := f.scalar(`SELECT count(*) FROM mcp_tasks WHERE id = $1 AND status = 'working' AND runs = 0`, ids[2]); n != 1 {
		t.Errorf("the third started")
	}
	if n := f.scalar(`SELECT count(*) FROM jobs WHERE kind = $1 AND payload->>'task_id' = $2 AND run_at > now()`, mcp.KindTask, ids[2]); n != 1 {
		t.Errorf("not queued again: %d", n)
	}
	// One ends: the third runs.
	f.exec(`UPDATE mcp_tasks SET status = 'cancelled' WHERE id = $1`, ids[0])
	f.runTasks()
	if got := c.task(ids[2]); got["status"] != "completed" {
		t.Errorf("third after one ended: %v", got)
	}
}

// A refused task creation (too_many_tasks) spends neither a write nor the
// professor's confirmation; a dry run of roster_import is not a write.
func TestTasksRefusalSpendsNothing(t *testing.T) {
	f := newFixture(t)
	org, prof := f.w.A.Org.ID, f.w.A.Professor.ID
	w := f.seed(org, prof, f.w.ProfA, "Économie")
	tok := f.rw(prof, org)
	tc := f.tasker(tok)
	f.exec(`UPDATE mcp_settings SET writes_per_hour = 1`)
	dry := map[string]any{"class_id": w.class.String(), "rows": rosterRows("S", 2), "dry_run": true}
	for range 3 {
		if r := f.elicit(tok).ok("roster_import", dry); r["dry_run"] != true {
			t.Fatalf("dry run: %v", r)
		}
	}
	ids := make([]string, mcp.MaxRunningTasks)
	for i := range ids {
		ids[i], _ = tc.call("export_gradebook", map[string]any{"class_id": w.class.String()})["taskId"].(string)
	}
	big := map[string]any{"class_id": w.class.String(), "rows": rosterRows("S", 22), "create_groups": true}
	_, state := ask(t, tc, "roster_import", big)
	if e := errorOf(confirm(t, tc, "roster_import", big, state, "accept")); e["code"] != "too_many_tasks" {
		t.Fatalf("fourth: %v", e)
	}
	if n := f.scalar(`SELECT count(*) FROM mcp_confirmations WHERE used_at IS NOT NULL`); n != 0 {
		t.Errorf("confirmation spent")
	}
	// A slot frees: the same confirmation creates the task, the one write.
	f.exec(`UPDATE mcp_tasks SET status = 'cancelled' WHERE id = $1`, ids[0])
	if r := confirm(t, tc, "roster_import", big, state, "accept"); r["resultType"] != "task" {
		t.Errorf("after a slot freed: %v", r)
	}
}

// tasks/result polls at taskWait and at most maxWaitsPerGrant calls of a
// grant wait at once: one more is answered -32030 at once.
func TestTasksResultWaitCap(t *testing.T) {
	f := newFixture(t)
	f.m.SetTimings(1500*time.Millisecond, 20*time.Millisecond, 10*time.Millisecond)
	w := f.seed(f.w.A.Org.ID, f.w.A.Professor.ID, f.w.ProfA, "Attente")
	c := f.legacy(f.token(f.w.A.Professor.ID, f.w.A.Org.ID))
	res := c.result("tools/call", map[string]any{"name": "export_gradebook", "arguments": map[string]any{"class_id": w.class.String()}, "task": map[string]any{}})
	id := res["task"].(map[string]any)["taskId"].(string)
	raw := func(n int) []byte {
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1000 + n, "method": "tasks/result", "params": map[string]any{"taskId": id}})
		return b
	}
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := range 2 {
		b := raw(i)
		wg.Go(func() {
			rec := c.request(b, "tasks/result", id)
			var body map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &body)
			codes[i] = rpcCode(body)
		})
	}
	time.Sleep(400 * time.Millisecond)
	start := time.Now()
	rec := c.request(raw(9), "tasks/result", id)
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != http.StatusOK || rpcCode(body) != -32030 || time.Since(start) > time.Second {
		t.Errorf("third wait: %d %v after %s", rec.Code, body, time.Since(start))
	}
	wg.Wait()
	if codes[0] != -32030 || codes[1] != -32030 {
		t.Errorf("waits: %v", codes)
	}
	// The waits are over: one may wait again.
	f.runTasks()
	if r := c.result("tasks/result", map[string]any{"taskId": id}); r["isError"] != false {
		t.Errorf("result: %v", r)
	}
}

// roster_import's inline drafts: at most MaxInlineDrafts open per class
// within the hour (429 too_many_drafts, the tool error rate_limited);
// mcp.prune deletes those left an hour (not a committed import), which
// frees the class again.
func TestRosterInlineDrafts(t *testing.T) {
	f := newFixture(t)
	org, prof := f.w.A.Org.ID, f.w.A.Professor.ID
	w := f.seed(org, prof, f.w.ProfA, "Brouillons")
	path := "/app/classes/" + w.class.String() + "/roster-imports/inline"
	for range 5 {
		if rec := f.do("POST", path, `{"csv":"Matricule;Nom\nA1;Alaoui Sara"}`, f.w.ProfA); rec.Code != http.StatusCreated {
			t.Fatalf("draft: %d %s", rec.Code, rec.Body)
		}
	}
	if rec := f.do("POST", path, `{"csv":"Matricule;Nom\nA1;Alaoui Sara"}`, f.w.ProfA); rec.Code != http.StatusTooManyRequests ||
		!strings.Contains(rec.Body.String(), "too_many_drafts") {
		t.Fatalf("sixth: %d %s", rec.Code, rec.Body)
	}
	c := f.elicit(f.rw(prof, org))
	args := map[string]any{"class_id": w.class.String(), "rows": rosterRows("B", 2), "create_groups": true}
	if code, text := c.fail("roster_import", args); code != "rate_limited" || !strings.Contains(text, "too_many_drafts") {
		t.Errorf("tool: %s %s", code, text)
	}
	f.exec(`INSERT INTO roster_imports (id, org_id, class_id, created_by, headers, rows, state, created_at)
		VALUES ($1, $2, $3, $4, '[]', '[]', 'committed', now() - interval '2 hours')`, db.NewID(), org, w.class, prof)
	f.exec(`UPDATE roster_imports SET created_at = now() - interval '61 minutes' WHERE class_id = $1`, w.class)
	f.exec(`UPDATE roster_imports SET state = 'discarded' WHERE id = (SELECT id FROM roster_imports WHERE class_id = $1 AND state = 'draft' LIMIT 1)`, w.class)
	if err := mcp.PruneTasks(context.Background(), f.api); err != nil {
		t.Fatal(err)
	}
	if n := f.scalar(`SELECT count(*) FROM roster_imports WHERE class_id = $1`, w.class); n != 1 {
		t.Errorf("%d imports left", n)
	}
	if r := c.ok("roster_import", args); numIn(r, "summary", "created") != 2 {
		t.Errorf("after the prune: %v", r)
	}
}

// questions_generate as a task: cancelled before its run, it starts no
// generation; cancelled while its generation starts, the generation is
// cancelled as the web app's cancel does.
func TestQuestionsGenerateCancelRace(t *testing.T) {
	f := newFixture(t)
	fake := aifake.New()
	fake.SetDefault(aifake.Reply{Content: genAnswer, TokensIn: 100, TokensOut: 50})
	fakeAI(t, f, fake)
	org, prof := f.w.A.Org.ID, f.w.A.Professor.ID
	w := f.seed(org, prof, f.w.ProfA, "Course")
	tc := f.tasker(f.rw(prof, org))
	args := map[string]any{"course_id": w.course.String(), "provider": "openai", "topic": "Files et piles", "kinds": []any{"single", "true_false"}, "count": 2}
	id, _ := tc.call("questions_generate", args)["taskId"].(string)
	tc.result("tasks/cancel", map[string]any{"taskId": id})
	f.runTasks()
	if n := f.scalar(`SELECT count(*) FROM ai_requests`); n != 0 {
		t.Errorf("a cancelled task generated: %d", n)
	}
	id, _ = tc.call("questions_generate", args)["taskId"].(string)
	f.m.SetHook(func(point string) {
		if point == "generation_started" {
			f.exec(`UPDATE mcp_tasks SET status = 'cancelled' WHERE id = $1`, id)
		}
	})
	defer f.m.SetHook(nil)
	f.runTasks()
	var st string
	if err := f.owner.QueryRow(context.Background(), `SELECT status FROM ai_requests ORDER BY created_at DESC LIMIT 1`).Scan(&st); err != nil {
		t.Fatal(err)
	}
	if got := tc.task(id); got["status"] != "cancelled" || st != "canceled" {
		t.Errorf("cancelled as it started: %v, generation %s", got, st)
	}
}
