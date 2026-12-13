package mcp_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/mcp"
	"github.com/jadliaissam/kourassa/backend/internal/oauth"
)

var uiCaps = map[string]any{"extensions": map[string]any{mcp.ExtUI: map[string]any{"mimeTypes": []any{mcp.UIMimeType}}}}

// legacyCaps is a 2025-11-25 client that declares caps at initialize.
func (f *fixture) legacyCaps(token string, caps map[string]any) *client {
	f.t.Helper()
	c := &client{f: f, token: token}
	rec, body := c.rpc("initialize", map[string]any{"protocolVersion": mcp.VersionLegacy, "capabilities": caps,
		"clientInfo": map[string]any{"name": "test", "version": "1"}})
	if rec.Code != http.StatusOK || body["error"] != nil {
		f.t.Fatalf("initialize: %d %s", rec.Code, rec.Body)
	}
	c.session = rec.Header().Get("Mcp-Session-Id")
	return c
}

// toolMetas maps each listed tool to its _meta (nil when none).
func toolMetas(t *testing.T, c *client) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, x := range c.result("tools/list", nil)["tools"].([]any) {
		tm := x.(map[string]any)
		m, _ := tm["_meta"].(map[string]any)
		out[tm["name"].(string)] = m
	}
	return out
}

func uiResources(t *testing.T, c *client) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, x := range c.result("resources/list", nil)["resources"].([]any) {
		r := x.(map[string]any)
		if strings.HasPrefix(r["uri"].(string), "ui://") {
			out = append(out, r)
		}
	}
	return out
}

// MCP Apps: the views and the tools' _meta only for clients that declared
// the extension (2026-07-28 per request, 2025-11-25 at initialize); the
// others' answers are unchanged.
func TestViewsNegotiation(t *testing.T) {
	f := newFixture(t)
	f.seed(f.w.A.Org.ID, f.w.A.Professor.ID, f.w.ProfA, "L3 Info")
	tok := f.token(f.w.A.Professor.ID, f.w.A.Org.ID, oauth.ScopeRead, oauth.ScopeWrite)
	want := map[string]string{"gradebook_get": "gradebook", "attendance_session_get": "attendance", "quiz_get": "quiz",
		"attendance_mark": "confirm", "class_archive": "confirm", "grade_set": "confirm", "announcement_publish": "confirm", "roster_import": "confirm"}

	plain := f.modern(tok)
	withUI := f.modern(tok)
	withUI.caps = uiCaps
	otherType := f.modern(tok)
	otherType.caps = map[string]any{"extensions": map[string]any{mcp.ExtUI: map[string]any{"mimeTypes": []any{"text/uri-list"}}}}
	noTypes := f.modern(tok)
	noTypes.caps = map[string]any{"extensions": map[string]any{mcp.ExtUI: map[string]any{}}}
	cases := []struct {
		name string
		c    *client
		ui   bool
	}{
		{"modern without", plain, false},
		{"modern with", withUI, true},
		{"modern other type", otherType, false},
		{"modern without mimeTypes", noTypes, false},
		{"legacy without", f.legacyCaps(tok, map[string]any{}), false},
		{"legacy with", f.legacyCaps(tok, uiCaps), true},
		{"legacy without mimeTypes", f.legacyCaps(tok, map[string]any{"extensions": map[string]any{mcp.ExtUI: map[string]any{}}}), false},
	}
	for _, tc := range cases {
		metas := toolMetas(t, tc.c)
		for name, m := range metas {
			v, has := want[name]
			ui, _ := m["ui"].(map[string]any)
			switch {
			case !tc.ui && m != nil:
				t.Errorf("%s: %s has _meta %v", tc.name, name, m)
			case tc.ui && has && (ui["resourceUri"] != f.m.ViewURI(name) || !strings.Contains(f.m.ViewURI(name), "/"+v+".") ||
				m["openai/outputTemplate"] != ui["resourceUri"]):
				t.Errorf("%s: %s: %v", tc.name, name, m)
			case tc.ui && !has && m != nil && f.m.ViewURI(name) == "":
				t.Errorf("%s: %s has a view: %v", tc.name, name, m)
			}
		}
		if tc.ui && metas["me_get"] != nil {
			t.Errorf("%s: me_get has a view", tc.name)
		}
		if got := len(uiResources(t, tc.c)); (got == 4) != tc.ui || (got != 0 && !tc.ui) {
			t.Errorf("%s: %d ui resources", tc.name, got)
		}
	}
	// The server advertises the extension to the clients that declared it.
	ext := func(caps map[string]any) bool {
		e, _ := caps["extensions"].(map[string]any)
		_, ok := e[mcp.ExtUI]
		return ok
	}
	if !ext(withUI.result("server/discover", nil)["capabilities"].(map[string]any)) || ext(plain.result("server/discover", nil)["capabilities"].(map[string]any)) {
		t.Error("discover: extension advertised wrongly")
	}
	lc := &client{f: f, token: tok}
	if _, body := lc.rpc("initialize", map[string]any{"protocolVersion": mcp.VersionLegacy, "capabilities": uiCaps,
		"clientInfo": map[string]any{"name": "t", "version": "1"}}); !ext(body["result"].(map[string]any)["capabilities"].(map[string]any)) {
		t.Errorf("initialize: %v", body)
	}
	// A UI client's result of a tool with a view names the tool (_meta);
	// a plain client's does not.
	class := f.seed(f.w.A.Org.ID, f.w.A.Professor.ID, f.w.ProfA, "Vue").class
	legacyUI := f.legacyCaps(tok, uiCaps)
	res := legacyUI.call("class_archive", map[string]any{"class_id": class.String()})
	if m, _ := res["_meta"].(map[string]any); res["isError"] != true || m["kourassa/tool"] != "class_archive" || !strings.Contains(textOf(res), "confirmation_token") {
		t.Errorf("ui preview: %v", res)
	}
	res = f.legacyCaps(tok, map[string]any{}).call("class_archive", map[string]any{"class_id": class.String()})
	if res["_meta"] != nil {
		t.Errorf("plain preview: %v", res)
	}
}

var (
	cspMeta  = regexp.MustCompile(`<meta http-equiv="Content-Security-Policy" content="([^"]+)">`)
	external = regexp.MustCompile(`(?i)(https?:)?//[a-z0-9.-]+\.[a-z]{2,}|\bsrc\s*=|\bhref\s*=|@import|url\(`)
	unsafeJS = regexp.MustCompile(`innerHTML|outerHTML|insertAdjacentHTML|document\.write|\beval\(|new Function|\bfetch\(|XMLHttpRequest|WebSocket|EventSource|sendBeacon|\bimport\(|localStorage|sessionStorage|document\.cookie|window\.open|\.location\b`)
)

// Every view: the MCP Apps MIME type and _meta, self-contained HTML with a
// strict CSP meta (no network), no external URL, and no markup built from
// data.
func TestViewsResources(t *testing.T) {
	f := newFixture(t)
	tok := f.token(f.w.A.Professor.ID, f.w.A.Org.ID)
	for _, c := range []*client{f.modern(tok), f.legacy(tok)} {
		for _, name := range []string{"gradebook_get", "attendance_session_get", "quiz_get", "class_archive"} {
			uri := f.m.ViewURI(name)
			if !regexp.MustCompile(`^ui://kourassa/[a-z]+\.[0-9a-f]{12}\.html$`).MatchString(uri) {
				t.Fatalf("%s: uri %q", name, uri)
			}
			res := c.result("resources/read", map[string]any{"uri": uri})
			contents := res["contents"].([]any)
			item := contents[0].(map[string]any)
			html, _ := item["text"].(string)
			ui, _ := item["_meta"].(map[string]any)["ui"].(map[string]any)
			csp, _ := ui["csp"].(map[string]any)
			if len(contents) != 1 || item["uri"] != uri || item["mimeType"] != "text/html;profile=mcp-app" || ui["prefersBorder"] != true {
				t.Errorf("%s: %v", name, item["mimeType"])
			}
			for _, k := range []string{"connectDomains", "resourceDomains", "frameDomains", "baseUriDomains"} {
				if l, ok := csp[k].([]any); !ok || len(l) != 0 {
					t.Errorf("%s: csp %s = %v", name, k, csp[k])
				}
			}
			if !strings.HasPrefix(html, "<!DOCTYPE html>") || !strings.Contains(html, `<html lang="fr"`) {
				t.Errorf("%s: not an HTML document", name)
			}
			m := cspMeta.FindStringSubmatch(html)
			if m == nil || !strings.Contains(m[1], "default-src 'none'") || !strings.Contains(m[1], "connect-src 'none'") ||
				!strings.Contains(m[1], "form-action 'none'") || !strings.Contains(m[1], "base-uri 'none'") {
				t.Errorf("%s: CSP meta %v", name, m)
			}
			if x := external.FindString(html); x != "" {
				t.Errorf("%s: external reference %q", name, x)
			}
			if x := unsafeJS.FindString(html); x != "" {
				t.Errorf("%s: unsafe construct %q", name, x)
			}
			if strings.Contains(html, "{{") {
				t.Errorf("%s: placeholder left", name)
			}
		}
		// Another version of a view answers the current one; an unknown view
		// or a malformed URI is not found.
		old := regexp.MustCompile(`\.[0-9a-f]{12}\.`).ReplaceAllString(f.m.ViewURI("quiz_get"), ".000000000000.")
		if res := c.result("resources/read", map[string]any{"uri": old}); res["contents"].([]any)[0].(map[string]any)["uri"] != old {
			t.Errorf("old version: %v", res)
		}
		for _, uri := range []string{"ui://kourassa/nope.000000000000.html", "ui://kourassa/quiz.html", "ui://other/quiz.000000000000.html"} {
			if _, body := c.rpc("resources/read", map[string]any{"uri": uri}); body["error"] == nil {
				t.Errorf("%s: %v", uri, body)
			}
		}
	}
	// Reading a view is not counted against the professor's quota.
	f.resetQuota()
	c := f.modern(tok)
	for range 3 {
		c.result("resources/read", map[string]any{"uri": f.m.ViewURI("gradebook_get")})
	}
	if n := f.scalar(`SELECT coalesce(sum(count), 0)::int FROM mcp_usage WHERE bucket <> 'protocol'`); n != 0 {
		t.Errorf("view reads counted: %d", n)
	}
}
