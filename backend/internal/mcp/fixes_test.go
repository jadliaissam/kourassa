package mcp_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/db"
)

// studentName matches a student's name under a key that does not mark it
// untrusted.
var studentName = regexp.MustCompile(`"(name|display_name|alt_name|first_name|last_name)":"(Amina|Badr) `)

// What a student sets (their name, their files' names) is marked untrusted
// in every tool, the class's join code shows nowhere, and every tool's
// output schema names its fields.
func TestOutputsMarkedAndStripped(t *testing.T) {
	f := newFixture(t)
	w := f.seed(f.w.A.Org.ID, f.w.A.Professor.ID, f.w.ProfA, "Marques")
	var code string
	if err := f.owner.QueryRow(t.Context(), `SELECT join_code FROM classes WHERE id = $1`, w.class).Scan(&code); err != nil {
		t.Fatal(err)
	}
	c := f.modern(f.token(f.w.A.Professor.ID, f.w.A.Org.ID))
	for name, args := range calls(w) {
		text := mustJSON(t, c.ok(name, args))
		if strings.Contains(text, code) || strings.Contains(text, `"join_code"`) {
			t.Errorf("%s shows the join code: %.400s", name, text)
		}
		if m := studentName.FindString(text); m != "" {
			t.Errorf("%s: a student's name not marked untrusted: %s", name, m)
		}
	}
	if !strings.Contains(mustJSON(t, c.ok("students_list", map[string]any{"class_id": w.class.String()})), `"untrusted_display_name":"Amina Marques"`) {
		t.Error("students_list: no untrusted_display_name")
	}
	if j := c.ok("class_overview", map[string]any{"class_id": w.class.String()})["join"].(map[string]any); j["code"] != nil || j["enabled"] != true {
		t.Errorf("overview's join: %v", j)
	}
	for _, tool := range f.m.Tools() {
		if props, _ := tool.Output["properties"].(map[string]any); len(props) == 0 {
			t.Errorf("%s: empty output schema", tool.Name)
		}
	}
}

// chat_threads_list pages the direct-message threads by cursor.
func TestDMThreadsPaged(t *testing.T) {
	f := newFixture(t)
	org := f.w.A.Org.ID
	w := f.seed(org, f.w.A.Professor.ID, f.w.ProfA, "DMs")
	for i, m := range w.students {
		ch := db.NewID()
		f.exec(`INSERT INTO chat_channels (id, org_id, class_id, kind, member_id) VALUES ($1, $2, $3, 'dm', $4)`, ch, org, w.class, m)
		f.exec(`INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body)
			SELECT app_uuid_v7(), $1, $2, $3::uuid, cm.account_id, 'dm-' || $3::uuid::text, 'Bonjour' FROM class_members cm WHERE cm.id = $4`,
			org, w.class, ch, m)
		f.exec(`UPDATE chat_channels SET last_message_id = (SELECT id FROM chat_messages WHERE channel_id = $1 ORDER BY id DESC LIMIT 1) WHERE id = $1`, ch)
		_ = i
	}
	c := f.modern(f.token(f.w.A.Professor.ID, org))
	p1 := c.ok("chat_threads_list", map[string]any{"class_id": w.class.String(), "limit": 1})
	next, _ := p1["next_cursor"].(string)
	if len(p1["dms"].([]any)) != 1 || next == "" || len(p1["channels"].([]any)) != 1 {
		t.Fatalf("page 1: %v", p1)
	}
	p2 := c.ok("chat_threads_list", map[string]any{"class_id": w.class.String(), "limit": 1, "cursor": next})
	if len(p2["dms"].([]any)) != 1 || p2["next_cursor"] != nil || mustJSON(t, p1["dms"]) == mustJSON(t, p2["dms"]) {
		t.Errorf("page 2: %v", p2)
	}
	if dm := p2["dms"].([]any)[0].(map[string]any); dm["untrusted_name"] == nil || dm["name"] != nil {
		t.Errorf("dm: %v", dm)
	}
}

// A grant keeps its 20 newest sessions.
func TestSessionsCappedPerGrant(t *testing.T) {
	f := newFixture(t)
	tok := f.token(f.w.A.Professor.ID, f.w.A.Org.ID)
	var last *client
	for range 22 {
		last = f.legacy(tok)
	}
	if n := f.scalar(`SELECT count(*) FROM mcp_sessions WHERE grant_id = $1`, f.grantOf(tok)); n != 20 {
		t.Errorf("%d sessions", n)
	}
	if rec, _ := last.rpc("ping", nil); rec.Code != http.StatusOK {
		t.Errorf("newest session: %d", rec.Code)
	}
}

// The bulk reads (gradebook, roster) are audited through one path, whether
// a tool or a resource ran them; other reads are not.
func TestBulkReadsAudited(t *testing.T) {
	f := newFixture(t)
	w := f.seed(f.w.A.Org.ID, f.w.A.Professor.ID, f.w.ProfA, "Audit")
	tok := f.token(f.w.A.Professor.ID, f.w.A.Org.ID)
	c := f.modern(tok)
	class := w.class.String()
	c.ok("gradebook_get", map[string]any{"class_id": class})
	c.ok("students_list", map[string]any{"class_id": class})
	c.result("resources/read", map[string]any{"uri": "kourassa://classes/" + class + "/gradebook"})
	c.result("resources/read", map[string]any{"uri": "kourassa://classes/" + class + "/students"})
	c.ok("class_get", map[string]any{"class_id": class})
	c.result("resources/read", map[string]any{"uri": "kourassa://classes/" + class})
	for _, x := range []struct{ tool, method string }{
		{"gradebook_get", "tools/call"}, {"students_list", "tools/call"}, {"gradebook_get", "resources/read"}, {"students_list", "resources/read"},
	} {
		if n := f.scalar(`SELECT count(*) FROM audit_log WHERE action = 'mcp.tool_called' AND meta->>'tool' = $1 AND meta->>'method' = $2
			AND meta->>'class_id' = $3 AND meta->>'via' = 'mcp' AND meta->>'grant_id' = $4 AND meta->>'result' = 'ok' AND org_id = $5`,
			x.tool, x.method, class, f.grantOf(tok).String(), f.w.A.Org.ID); n != 1 {
			t.Errorf("%s by %s: %d rows", x.tool, x.method, n)
		}
	}
	if n := f.scalar(`SELECT count(*) FROM audit_log WHERE action = 'mcp.tool_called'`); n != 4 {
		t.Errorf("%d mcp.tool_called rows", n)
	}
	// No student's name or text in the rows.
	if n := f.scalar(`SELECT count(*) FROM audit_log WHERE action = 'mcp.tool_called' AND meta::text LIKE '%Amina%'`); n != 0 {
		t.Errorf("a name in the audit")
	}
}
