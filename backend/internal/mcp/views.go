package mcp

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"regexp"
	"strings"
)

// MCP Apps (the io.modelcontextprotocol/ui extension, 2026-01-26): four
// views, self-contained HTML served from the binary as ui:// resources,
// that a client declaring the extension renders in a sandboxed frame. A
// view reaches the server only through the host's bridge (tools/call), so
// every rule of the tools applies to it. Clients without the extension see
// no ui:// resource and no tool _meta: their answers are unchanged.
const (
	// ExtUI is the MCP Apps extension's identifier.
	ExtUI = "io.modelcontextprotocol/ui"
	// UIMimeType is the MIME type of an MCP Apps HTML view.
	UIMimeType = "text/html;profile=mcp-app"
	uiScheme   = "ui://kourassa/"
	// metaToolName is the result _meta key naming the tool that answered
	// (a UI client's results only), for the confirmation card's retry when
	// the host gives no toolInfo.
	metaToolName = "kourassa/tool"
	// sessionUIKey marks, in mcp_sessions.client_info, a session whose
	// client declared the extension at initialize.
	sessionUIKey = "kourassa_ui"
)

//go:embed views
var viewFiles embed.FS

// view is one MCP Apps view: its name, the HTML (shell, style, bridge and
// script put together once) and its versioned URI.
type view struct {
	name, title, desc string
	html, uri         string
}

// views by name, and which tools render with which.
var (
	views    = map[string]*view{}
	viewList []*view
)

func init() {
	for _, v := range []struct{ name, title, desc string }{
		{"gradebook", "Carnet de notes", "The class's gradebook as a grid (gradebook_get)."},
		{"attendance", "Feuille d'appel", "An attendance session's sheet to tick; saving calls attendance_mark (attendance_session_get)."},
		{"quiz", "Aperçu du quiz", "A quiz's settings and questions, without answer keys (quiz_get)."},
		{"confirm", "Confirmation", "The preview of a write the professor confirms, then its outcome (the confirmed write tools)."},
	} {
		html := buildView(v.name, v.title)
		sum := sha256.Sum256([]byte(html))
		vw := &view{name: v.name, title: v.title, desc: v.desc, html: html,
			uri: uiScheme + v.name + "." + hex.EncodeToString(sum[:6]) + ".html"}
		views[v.name] = vw
		viewList = append(viewList, vw)
	}
}

func mustRead(name string) string {
	b, err := viewFiles.ReadFile("views/" + name)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// buildView puts a view together: the shell with the shared style, the
// bridge and the view's own script, inline (no external fetch).
func buildView(name, title string) string {
	return strings.NewReplacer(
		"{{TITLE}}", title,
		"{{NAME}}", name,
		"{{STYLE}}", mustRead("base.css"),
		"{{BRIDGE}}", mustRead("bridge.js"),
		"{{SCRIPT}}", mustRead(name+".js"),
	).Replace(mustRead("shell.html"))
}

// viewURIRe matches a view's URI, any version: a host that cached the
// tools list across a release still gets the view (the current one).
var viewURIRe = regexp.MustCompile(`^ui://kourassa/([a-z]+)\.[0-9a-f]{12}\.html$`)

// viewOf is the view a ui:// URI names, or nil.
func viewOf(uri string) *view {
	m := viewURIRe.FindStringSubmatch(uri)
	if m == nil {
		return nil
	}
	return views[m[1]]
}

// viewMeta is a view's _meta.ui (resources/list and resources/read): no
// external origin at all (empty CSP lists: the host's restrictive
// default), no permission, a border.
func viewMeta() map[string]any {
	return map[string]any{"ui": map[string]any{
		"csp":           map[string]any{"connectDomains": []string{}, "resourceDomains": []string{}, "frameDomains": []string{}, "baseUriDomains": []string{}},
		"prefersBorder": true,
	}}
}

// viewFor is the view a tool's results render with, or nil: the three
// read views, and the confirmation card for every tool that may be
// confirmed.
func viewFor(t *Tool) *view {
	switch t.Name {
	case "gradebook_get":
		return views["gradebook"]
	case "attendance_session_get":
		return views["attendance"]
	case "quiz_get":
		return views["quiz"]
	}
	if t.confirmable() {
		return views["confirm"]
	}
	return nil
}

// ViewURI is the URI of the view a tool renders with ("" for none), for
// tests and docs.
func (s *Service) ViewURI(tool string) string {
	if t, ok := s.byName[tool]; ok {
		if v := viewFor(t); v != nil {
			return v.uri
		}
	}
	return ""
}

// clientUI reports whether the client declared the MCP Apps extension
// with HTML views: 2026-07-28 in the request's client capabilities, the
// session revisions at initialize (kept with the session). The
// declaration's mimeTypes (required) must name text/html;profile=mcp-app.
func (q *request) clientUI() bool {
	if !q.modern {
		return q.ui
	}
	meta, _ := q.params["_meta"].(map[string]any)
	caps, _ := meta[metaClientCaps].(map[string]any)
	return declaresUI(caps)
}

// declaresUI reads the extension in a client's capabilities.
func declaresUI(caps map[string]any) bool {
	ext, _ := caps["extensions"].(map[string]any)
	ui, ok := ext[ExtUI].(map[string]any)
	if !ok {
		return false
	}
	// mimeTypes is required by the extension (SEP-1865): a declaration
	// without it, or without the HTML profile, gets no views.
	l, _ := ui["mimeTypes"].([]any)
	for _, t := range l {
		if t == UIMimeType {
			return true
		}
	}
	return false
}

// withView adds a tool descriptor's MCP Apps metadata: the view's URI,
// visible to the model and callable by the view, and ChatGPT's alias.
func withView(d map[string]any, v *view) {
	d["_meta"] = map[string]any{
		"ui":                    map[string]any{"resourceUri": v.uri, "visibility": []string{"model", "app"}},
		"openai/outputTemplate": v.uri,
	}
}

// viewResources are the ui:// resources as resources/list shows them.
func viewResources() []any {
	out := make([]any, 0, len(viewList))
	for _, v := range viewList {
		out = append(out, map[string]any{"uri": v.uri, "name": "view-" + v.name, "title": v.title, "description": v.desc,
			"mimeType": UIMimeType, "_meta": viewMeta()})
	}
	return out
}

// readView answers resources/read of a view.
func (q *request) readView(uri string, v *view) map[string]any {
	return q.cacheable(map[string]any{"contents": []any{map[string]any{"uri": uri, "mimeType": UIMimeType, "text": v.html,
		"_meta": viewMeta()}}})
}

// tagView names the tool in a UI client's tools/call result (_meta), when
// the tool renders with a view: a CallToolResult only, not a task or a
// 2026-07-28 input_required.
func (q *request) tagView(res map[string]any) {
	if res == nil || res["content"] == nil || !q.clientUI() {
		return
	}
	name, _ := q.params["name"].(string)
	t, ok := q.s.byName[name]
	if !ok || viewFor(t) == nil {
		return
	}
	meta, _ := res["_meta"].(map[string]any)
	if meta == nil {
		meta = map[string]any{}
	}
	meta[metaToolName] = t.Name
	res["_meta"] = meta
}
