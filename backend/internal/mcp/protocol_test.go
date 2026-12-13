package mcp_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/mcp"
	"github.com/jadliaissam/kourassa/backend/internal/oauth"
)

func rpcCode(body map[string]any) int {
	e, _ := body["error"].(map[string]any)
	n, _ := e["code"].(float64)
	return int(n)
}

// 2026-07-28: stateless, server/discover, the version and the client in
// _meta, the Mcp-Method and Mcp-Name headers checked, resultType and the
// caching hints on the results.
func TestModernProtocol(t *testing.T) {
	f := newFixture(t)
	f.seed(f.w.A.Org.ID, f.w.A.Professor.ID, f.w.ProfA, "L3 Info")
	tok := f.token(f.w.A.Professor.ID, f.w.A.Org.ID)
	c := f.modern(tok)

	d := c.result("server/discover", nil)
	if d["resultType"] != "complete" || d["ttlMs"] == nil || d["cacheScope"] != "private" || d["instructions"] == nil {
		t.Errorf("discover: %v", d)
	}
	if v := d["supportedVersions"].([]any); len(v) != 3 || v[0] != mcp.VersionModern || v[1] != mcp.VersionLegacy {
		t.Errorf("versions: %v", v)
	}
	if info := d["_meta"].(map[string]any)["io.modelcontextprotocol/serverInfo"].(map[string]any); info["name"] != "kourassa" {
		t.Errorf("serverInfo: %v", info)
	}
	list := c.result("tools/list", nil)
	tools := list["tools"].([]any)
	if len(tools) != len(readTools(f.m)) || list["nextCursor"] != nil || list["ttlMs"] == nil || list["resultType"] != "complete" {
		t.Errorf("tools/list: %d tools, %v", len(tools), list["nextCursor"])
	}
	first := tools[0].(map[string]any)
	for _, k := range []string{"name", "title", "description", "inputSchema", "outputSchema", "annotations"} {
		if first[k] == nil {
			t.Errorf("tool without %s: %v", k, first)
		}
	}
	if res := c.call("me_get", nil); res["resultType"] != "complete" || res["isError"] != false {
		t.Errorf("call: %v", res)
	}
	if p := c.result("ping", nil); p["resultType"] != "complete" {
		t.Errorf("ping: %v", p)
	}
	// An unknown method: 404 and -32601; a bad cursor: -32602.
	if rec, body := c.rpc("tasks/list", nil); rec.Code != http.StatusNotFound || rpcCode(body) != -32601 {
		t.Errorf("unknown method: %d %v", rec.Code, body)
	}
	if _, body := c.rpc("tools/list", map[string]any{"cursor": "nope"}); rpcCode(body) != -32602 {
		t.Errorf("bad cursor: %v", body)
	}
	// initialize is not part of 2026-07-28.
	if _, body := c.rpc("initialize", map[string]any{"protocolVersion": mcp.VersionModern}); rpcCode(body) != -32601 {
		t.Errorf("modern initialize: %v", body)
	}
	// An unknown tool is a protocol error.
	if _, body := c.rpc("tools/call", map[string]any{"name": "drop_tables"}); rpcCode(body) != -32602 {
		t.Errorf("unknown tool: %v", body)
	}
	// Header mismatches: 400, -32020.
	for name, h := range map[string]map[string]string{
		"method":  {"Mcp-Method": "tools/list"},
		"version": {"MCP-Protocol-Version": mcp.VersionLegacy},
		"name":    {"Mcp-Name": "class_get"},
	} {
		c.headers = h
		rec, body := c.rpc("tools/call", map[string]any{"name": "me_get", "arguments": map[string]any{}})
		if rec.Code != http.StatusBadRequest || rpcCode(body) != -32020 {
			t.Errorf("%s mismatch: %d %v", name, rec.Code, body)
		}
	}
	c.headers = nil
	// A non-ASCII name goes base64 in Mcp-Name.
	if _, body := c.rpc("prompts/get", map[string]any{"name": "résumé"}); rpcCode(body) != -32602 {
		t.Errorf("base64 name: %v", body)
	}
	// An unsupported version: 400, -32022 with the supported ones.
	raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list",
		"params": map[string]any{"_meta": map[string]any{"io.modelcontextprotocol/protocolVersion": "2099-01-01"}}})
	c2 := &client{f: f, token: tok}
	c2.headers = map[string]string{"MCP-Protocol-Version": "2099-01-01", "Mcp-Method": "tools/list"}
	rec := c2.request(raw, "tools/list", "")
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != http.StatusBadRequest || rpcCode(body) != -32022 || !strings.Contains(rec.Body.String(), mcp.VersionModern) {
		t.Errorf("unsupported version: %d %s", rec.Code, rec.Body)
	}
	// Neither _meta nor a session.
	c3 := &client{f: f, token: tok}
	if rec, body := c3.rpc("tools/list", nil); rec.Code != http.StatusBadRequest || rpcCode(body) != -32022 {
		t.Errorf("no version: %d %v", rec.Code, body)
	}
	// A batch, a parse error, an invalid request.
	for name, b := range map[string]string{
		"batch": `[{"jsonrpc":"2.0","id":1,"method":"ping"},{"jsonrpc":"2.0","id":2,"method":"ping"}]`,
		"parse": `{"jsonrpc":`, "version": `{"jsonrpc":"1.0","id":1,"method":"ping"}`, "id": `{"jsonrpc":"2.0","id":{},"method":"ping"}`,
	} {
		if rec := c.request([]byte(b), "ping", ""); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// A notification and a client's response: 202, no body.
	if rec, _ := c.notify("notifications/cancelled"); rec.Code != http.StatusAccepted || rec.Body.Len() != 0 {
		t.Errorf("notification: %d", rec.Code)
	}
	if rec := c.request([]byte(`{"jsonrpc":"2.0","id":7,"result":{}}`), "", ""); rec.Code != http.StatusAccepted {
		t.Errorf("response: %d", rec.Code)
	}
	// GET: no stream (405).
	if rec := serve(f.h, newGet(mcp.PathMCP, tok)); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET: %d", rec.Code)
	}
	// The body cap.
	big := append([]byte(`{"jsonrpc":"2.0","id":1,"method":"ping","params":{"x":"`), bytes.Repeat([]byte("a"), 8<<20)...)
	if rec := c.request(append(big, []byte(`"}}`)...), "ping", ""); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("big body: %d", rec.Code)
	}
}

// The bearer token: none or a bad one is 401 with the protected resource
// metadata; a token without the tool's scope is 403 insufficient_scope;
// cookies are ignored; the Origin is checked; the kill switch and the
// per-professor switch apply.
func TestAuthentication(t *testing.T) {
	f := newFixture(t)
	tok := f.token(f.w.A.Professor.ID, f.w.A.Org.ID)
	for name, token := range map[string]string{"none": "", "unknown": "at_nope"} {
		c := f.modern(token)
		rec, _ := c.rpc("tools/list", nil)
		if rec.Code != http.StatusUnauthorized ||
			!strings.Contains(rec.Header().Get("WWW-Authenticate"), `resource_metadata="`+testBase+`/.well-known/oauth-protected-resource/mcp"`) {
			t.Errorf("%s: %d %v", name, rec.Code, rec.Header())
		}
	}
	// A professor's cookie alone is not a credential here.
	raw := []byte(`{"jsonrpc":"2.0","id":1,"method":"ping"}`)
	r := httptest.NewRequest(http.MethodPost, mcp.PathMCP, bytes.NewReader(raw))
	r.AddCookie(f.w.ProfA)
	r.Header.Set("Origin", testBase)
	if rec := serve(f.h, r); rec.Code != http.StatusUnauthorized {
		t.Errorf("cookie: %d", rec.Code)
	}
	// Scope: a token without kourassa.read sees no tool and is stepped up.
	w := f.token(f.w.A.Professor.ID, f.w.A.Org.ID, oauth.ScopeWrite)
	cw := f.modern(w)
	if l := cw.result("tools/list", nil)["tools"].([]any); len(l) != 0 {
		t.Errorf("write-only token lists %d tools", len(l))
	}
	rec, body := cw.rpc("tools/call", map[string]any{"name": "me_get", "arguments": map[string]any{}})
	if ch := rec.Header().Get("WWW-Authenticate"); rec.Code != http.StatusForbidden || !strings.Contains(ch, `error="insufficient_scope"`) ||
		!strings.Contains(ch, `scope="kourassa.read"`) || body["error"] == nil {
		t.Errorf("insufficient scope: %d %q %v", rec.Code, ch, body)
	}
	// Origin.
	c := f.modern(tok)
	for origin, want := range map[string]int{"http://evil.example": http.StatusForbidden, "null": http.StatusForbidden,
		"https://claude.ai": http.StatusOK, "http://localhost:6274": http.StatusOK} {
		c.headers = map[string]string{"Origin": origin}
		if rec, _ := c.rpc("ping", nil); rec.Code != want {
			t.Errorf("origin %s: %d", origin, rec.Code)
		}
	}
	c.headers = nil
	// The preflight lets a browser client send the MCP headers.
	pre := httptest.NewRequest(http.MethodOptions, mcp.PathMCP, nil)
	pre.Header.Set("Origin", "https://claude.ai")
	pre.Header.Set("Access-Control-Request-Method", "POST")
	pre.Header.Set("Access-Control-Request-Headers", "authorization, mcp-protocol-version, mcp-method, mcp-name, mcp-session-id")
	if rec := serve(f.h, pre); rec.Code >= 300 || !strings.Contains(strings.ToLower(rec.Header().Get("Access-Control-Allow-Headers")), "mcp-session-id") {
		t.Errorf("preflight: %d %v", rec.Code, rec.Header())
	}
	// The professor's switch, then the kill switch.
	f.exec(`INSERT INTO mcp_limit_overrides (account_id, enabled) VALUES ($1, false)`, f.w.A.Professor.ID)
	if rec, _ := c.rpc("ping", nil); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "mcp_disabled_for_account") {
		t.Errorf("disabled professor: %d %s", rec.Code, rec.Body)
	}
	f.exec(`DELETE FROM mcp_limit_overrides`)
	f.exec(`UPDATE mcp_settings SET enabled = false`)
	if rec, _ := c.rpc("ping", nil); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("kill switch: %d", rec.Code)
	}
}

// 2025-11-25: initialize opens a session bound to the grant; the session
// carries the version; another grant's token cannot use it; DELETE ends it.
// 2025-06-18 is negotiated too.
func TestLegacyProtocol(t *testing.T) {
	f := newFixture(t)
	w := f.seed(f.w.A.Org.ID, f.w.A.Professor.ID, f.w.ProfA, "L3 Info")
	tok := f.token(f.w.A.Professor.ID, f.w.A.Org.ID)
	c := f.legacy(tok)
	if l := c.result("tools/list", nil); len(l["tools"].([]any)) != len(readTools(f.m)) || l["resultType"] != nil || l["ttlMs"] != nil {
		t.Errorf("tools/list: %v", l["nextCursor"])
	}
	if sc := c.ok("class_get", map[string]any{"class_id": w.class.String()}); sc["class"].(map[string]any)["title"] != "L3 Info" {
		t.Errorf("class_get: %v", sc)
	}
	c.result("ping", nil)
	if rec, body := c.rpc("nope/nope", nil); rec.Code != http.StatusOK || rpcCode(body) != -32601 {
		t.Errorf("unknown method: %d %v", rec.Code, body)
	}
	if rec, _ := c.rpc("server/discover", nil); rec.Code != http.StatusOK {
		t.Errorf("discover in a session: %d", rec.Code)
	}
	// The negotiated version: an older supported one is kept, an unknown
	// one gets the latest session-based one.
	for asked, want := range map[string]string{"2025-06-18": "2025-06-18", "2024-11-05": mcp.VersionLegacy} {
		cc := &client{f: f, token: tok}
		res := cc.result("initialize", map[string]any{"protocolVersion": asked, "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "x", "version": "1"}})
		if res["protocolVersion"] != want || res["capabilities"].(map[string]any)["tools"] == nil {
			t.Errorf("initialize %s: %v", asked, res)
		}
	}
	// Another grant (even the same professor's) cannot use the session.
	other := &client{f: f, token: f.token(f.w.A.Professor.ID, f.w.A.Org.ID), session: c.session}
	if rec, _ := other.rpc("tools/list", nil); rec.Code != http.StatusNotFound {
		t.Errorf("another grant's session: %d", rec.Code)
	}
	b := &client{f: f, token: f.token(f.w.B.Professor.ID, f.w.B.Org.ID), session: c.session}
	if rec, _ := b.rpc("tools/list", nil); rec.Code != http.StatusNotFound {
		t.Errorf("another professor's session: %d", rec.Code)
	}
	// A wrong version header in the session.
	c.headers = map[string]string{"MCP-Protocol-Version": "2025-06-18"}
	if rec, _ := c.rpc("ping", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("version header: %d", rec.Code)
	}
	c.headers = nil
	// DELETE: another grant cannot end it; its own can, once.
	del := func(token, session string) int {
		r := httptest.NewRequest(http.MethodDelete, mcp.PathMCP, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Mcp-Session-Id", session)
		return serve(f.h, r).Code
	}
	if code := del(other.token, c.session); code != http.StatusNotFound {
		t.Errorf("delete by another grant: %d", code)
	}
	if code := del(tok, c.session); code != http.StatusNoContent {
		t.Errorf("delete: %d", code)
	}
	if rec, _ := c.rpc("ping", nil); rec.Code != http.StatusNotFound {
		t.Errorf("ended session: %d", rec.Code)
	}
	if code := del(tok, c.session); code != http.StatusNotFound {
		t.Errorf("delete again: %d", code)
	}
	if rec := serve(f.h, newGet(mcp.PathMCP, tok)); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET: %d", rec.Code)
	}
}

// Resources and prompts read the professor's own classes, like the tools.
func TestResourcesAndPrompts(t *testing.T) {
	f := newFixture(t)
	w := f.seed(f.w.A.Org.ID, f.w.A.Professor.ID, f.w.ProfA, "L3 Info")
	v := f.seed(f.w.B.Org.ID, f.w.B.Professor.ID, f.w.ProfB, "Victime")
	tok := f.token(f.w.A.Professor.ID, f.w.A.Org.ID)
	for _, c := range []*client{f.modern(tok), f.legacy(tok)} {
		rs := c.result("resources/list", nil)["resources"].([]any)
		if len(rs) != 1 || rs[0].(map[string]any)["uri"] != "kourassa://classes/"+w.class.String() {
			t.Errorf("resources/list: %v", rs)
		}
		if ts := c.result("resources/templates/list", nil)["resourceTemplates"].([]any); len(ts) != 5 {
			t.Errorf("templates: %v", ts)
		}
		for _, uri := range []string{"kourassa://classes/" + w.class.String(), "kourassa://classes/" + w.class.String() + "/students",
			"kourassa://classes/" + w.class.String() + "/overview", "kourassa://classes/" + w.class.String() + "/gradebook", "kourassa://courses/" + w.course.String()} {
			res := c.result("resources/read", map[string]any{"uri": uri})
			ct := res["contents"].([]any)[0].(map[string]any)
			text, _ := ct["text"].(string)
			if ct["uri"] != uri || ct["mimeType"] != "application/json" || !json.Valid([]byte(text)) || strings.Contains(text, "@etu.test") {
				t.Errorf("read %s: %v", uri, ct)
			}
		}
		want := -32602
		if !c.modern {
			want = -32002
		}
		for _, uri := range []string{"kourassa://classes/" + v.class.String(), "kourassa://courses/" + v.course.String(), "kourassa://nope", "https://evil.example/x"} {
			if _, body := c.rpc("resources/read", map[string]any{"uri": uri}); rpcCode(body) != want || strings.Contains(mustJSON(t, body), "Victime") {
				t.Errorf("read %s: %v", uri, body)
			}
		}
		ps := c.result("prompts/list", nil)["prompts"].([]any)
		if len(ps) != 4 {
			t.Errorf("prompts: %v", ps)
		}
		res := c.result("prompts/get", map[string]any{"name": "weekly_class_summary", "arguments": map[string]any{"class_id": w.class.String()}})
		msg := res["messages"].([]any)[0].(map[string]any)
		if msg["role"] != "user" || !strings.Contains(msg["content"].(map[string]any)["text"].(string), "L3 Info") {
			t.Errorf("prompt: %v", res)
		}
		res = c.result("prompts/get", map[string]any{"name": "grading_queue_triage", "arguments": map[string]any{"class_id": w.class.String(), "assignment_id": w.assignment.String()}})
		if !strings.Contains(mustJSON(t, res), w.assignment.String()) {
			t.Errorf("triage prompt: %v", res)
		}
		for name, args := range map[string]map[string]any{
			"weekly_class_summary": {}, "at_risk_review": {"class_id": "x"}, "exam_prep": {"class_id": v.class.String()}, "nope": {"class_id": w.class.String()},
		} {
			if _, body := c.rpc("prompts/get", map[string]any{"name": name, "arguments": args}); rpcCode(body) != -32602 || strings.Contains(mustJSON(t, body), "Victime") {
				t.Errorf("prompt %s %v: %v", name, args, body)
			}
		}
	}
}
