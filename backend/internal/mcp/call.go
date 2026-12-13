package mcp

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/oauth"
)

// visibleTools are the tools the token's scopes allow, in catalog order.
func (q *request) visibleTools() []*Tool {
	var out []*Tool
	for _, t := range q.s.tools {
		if q.missingScope(t) == "" {
			out = append(out, t)
		}
	}
	return out
}

// missingScope is the scope the token lacks for the tool, or "": a write
// tool needs kourassa.read too (its previews and results read).
func (q *request) missingScope(t *Tool) string {
	if t.Write() && !q.p.HasScope(oauth.ScopeRead) {
		return oauth.ScopeRead
	}
	if !q.p.HasScope(t.Scope) {
		return t.Scope
	}
	return ""
}

// listTools answers tools/list: the tools the token may call, all on one
// page (toolsPageSize), as some clients read only the first.
func (q *request) listTools() (map[string]any, error) {
	ts := q.visibleTools()
	ui := q.clientUI()
	all := make([]any, len(ts))
	for i, t := range ts {
		d := t.descriptor()
		if v := viewFor(t); ui && v != nil {
			withView(d, v)
		}
		if t.task && q.version == VersionLegacy {
			d["execution"] = map[string]any{"taskSupport": "optional"}
		}
		all[i] = d
	}
	return q.pageOf("tools", all, toolsPageSize)
}

// pageOf pages a list method's items by the params' cursor.
func (q *request) pageOf(key string, all []any, size int) (map[string]any, error) {
	cursor, _ := q.params["cursor"].(string)
	items, next, err := page(all, cursor, size)
	if err != nil {
		return nil, newErr(codeInvalidParams, "invalid cursor")
	}
	out := map[string]any{key: items}
	if next != nil {
		out["nextCursor"] = next
	}
	return q.cacheable(out), nil
}

// callTool answers tools/call. Protocol errors (an unknown tool, a missing
// scope) are JSON-RPC errors; everything the tool itself refuses, the
// quota included, is a result with isError and a stable code.
func (q *request) callTool(ctx context.Context) (map[string]any, error) {
	name, _ := q.params["name"].(string)
	t, ok := q.s.byName[name]
	if !ok {
		return nil, newErr(codeInvalidParams, "Unknown tool: "+truncate(name, 64))
	}
	if sc := q.missingScope(t); sc != "" {
		return nil, q.insufficientScope(sc)
	}
	args := map[string]any{}
	if raw, ok := q.params["arguments"]; ok && raw != nil {
		if args, ok = raw.(map[string]any); !ok {
			return nil, newErr(codeInvalidParams, "arguments must be an object")
		}
	}
	asTask, ttl, err := q.taskWanted(t)
	if err != nil {
		return nil, err
	}
	if t.Write() {
		return q.callWrite(ctx, t, args, asTask, ttl)
	}
	ref, err := q.take(ctx, false)
	if err != nil {
		return nil, err
	}
	if ref != nil {
		q.record(ctx, t.Name, t.Write(), false, true)
		return refusedResult(ref), nil
	}
	if asTask {
		// Its run is audited (method "task"); a refusal here is not.
		res, te, err := q.newTask(ctx, t, args, ttl)
		q.record(ctx, t.Name, false, te != nil || err != nil, false)
		return res, err
	}
	structured, summary, terr := q.runTool(ctx, t, args, "tools/call")
	q.record(ctx, t.Name, t.Write(), terr != nil, false)
	if terr != nil {
		return errorResult(terr), nil
	}
	res, err := okResult(structured, summary)
	if err == nil && t.link {
		res["content"] = append(res["content"].([]any), resourceLink(structured))
	}
	return res, err
}

// runTool runs the tool as the professor (execTool) and, for an audited
// tool (the bulk reads and the exports), writes its mcp.tool_called row,
// whichever method ran it (tools/call, resources/read): one path for both.
// A failed audit write fails the call, so no audited data leaves unaudited.
func (q *request) runTool(ctx context.Context, t *Tool, args map[string]any, method string) (map[string]any, string, *ToolError) {
	m, summary, terr := q.execTool(ctx, t, args)
	if !t.audited {
		return m, summary, terr
	}
	result := "ok"
	if terr != nil {
		result = terr.Code
	}
	if err := q.auditCall(ctx, t.Name, method, args, result); err != nil {
		return nil, "", asToolError(ctx, t.Name, err)
	}
	return m, summary, terr
}

// resourceLink is an export's resource_link content item.
func resourceLink(f map[string]any) map[string]any {
	return map[string]any{"type": "resource_link", "uri": f["uri"], "name": f["filename"], "mimeType": f["mime_type"], "size": f["size"]}
}

// execTool validates the arguments and runs the tool as the professor; a
// task-capable tool's synchronous call is bounded by syncLimit.
func (q *request) execTool(ctx context.Context, t *Tool, args map[string]any) (map[string]any, string, *ToolError) {
	if err := validate(t.Input, args); err != nil {
		return nil, "", toolErr("invalid_argument", err.Error())
	}
	a, err := q.actorOf(ctx)
	if err != nil {
		return nil, "", asToolError(ctx, t.Name, err)
	}
	if t.task {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, q.s.syncLimit)
		defer cancel()
	}
	return q.s.execAs(ctx, &Call{s: q.s, Actor: a, P: q.p, tool: t.Name, routes: t.Routes, writes: t.Writes, dryRuns: t.dryRuns,
		confirmed: q.confirmed}, t, args)
}

// execAs runs the tool in c (a request's call, or a task's run) and shapes
// its result as plain JSON.
func (s *Service) execAs(ctx context.Context, c *Call, t *Tool, args map[string]any) (map[string]any, string, *ToolError) {
	if err := validate(t.Input, args); err != nil {
		return nil, "", toolErr("invalid_argument", err.Error())
	}
	out, summary, err := t.run(ctx, c, args)
	if err != nil {
		return nil, "", asToolError(ctx, t.Name, err)
	}
	// Through JSON, so the result is the plain JSON the schema describes.
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, "", asToolError(ctx, t.Name, err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, "", asToolError(ctx, t.Name, err)
	}
	return stripSecrets(m).(map[string]any), summary, nil
}

// auditCall writes the mcp.tool_called row of an audited tool's call: ids
// and codes only (the tool, the class or course, the method that ran it,
// the result), the arguments as their SHA-256; via and grant_id come with
// the actor.
// A write tool's confirmation_token is left out of the hash (argsHash), so
// a call and its confirmed retry have the same.
func (q *request) auditCall(ctx context.Context, tool, method string, args map[string]any, result string) error {
	return q.s.auditAs(ctx, q.p, tool, method, args, result)
}

// auditAs writes the mcp.tool_called row of a call by p (auditCall; a
// task's run, method "task").
func (s *Service) auditAs(ctx context.Context, p oauth.Principal, tool, method string, args map[string]any, result string) error {
	sum, err := argsHash(args)
	if err != nil {
		return err
	}
	meta := map[string]any{"tool": tool, "method": method, "client": p.ClientID, "result": result, "args_sha256": hex.EncodeToString(sum)}
	for _, k := range []string{"class_id", "course_id"} {
		if id, ok := args[k].(string); ok {
			meta[k] = id
		}
	}
	a := auth.Actor{AccountID: p.AccountID, Kind: db.RoleProfessor, ActiveOrgID: p.OrgID, Via: auth.ViaMCP, GrantID: p.GrantID}
	return db.InTx(ctx, s.pool, scope(p), func(tx pgx.Tx) error {
		return audit.Org(ctx, dbq.New(tx), a, p.OrgID, "mcp.tool_called", "mcp_grant", p.GrantID,
			meta)
	})
}

// record adds the call to the day's usage; a failure there is logged, never
// the call's.
func (q *request) record(ctx context.Context, name string, write, failed, refused bool) {
	if err := q.usage(ctx, name, write, failed, refused); err != nil && !errors.Is(err, context.Canceled) {
		slog.ErrorContext(ctx, "mcp: usage", "tool", name, "err", err)
	}
}

// insufficientScope is the 403 step-up answer for a call that needs scope.
func (q *request) insufficientScope(scope string) *rpcError {
	ae := q.s.oauth.InsufficientScope(scope)
	q.w.Header().Set("WWW-Authenticate", ae.Challenge)
	return &rpcError{Code: codeInvalidRequest, Message: "insufficient_scope: this call needs the scope " + scope,
		Data: map[string]any{"code": "insufficient_scope", "scope": scope}, status: http.StatusForbidden}
}

// okResult is a tool's result: the structured content and, for clients
// that read only text, one summary line followed by the same JSON.
func okResult(structured map[string]any, summary string) (map[string]any, error) {
	raw, err := json.Marshal(structured)
	if err != nil {
		return nil, err
	}
	text := strings.TrimSpace(summary)
	if text != "" {
		text += "\n"
	}
	text += string(raw)
	return map[string]any{"content": []any{map[string]any{"type": "text", "text": text}},
		"structuredContent": structured, "isError": false}, nil
}

// errorResult is a tool's refusal: isError and the error as JSON text.
func errorResult(e *ToolError) map[string]any {
	body := map[string]any{"code": e.Code, "message": e.Message}
	if e.APICode != "" {
		body["api_code"] = e.APICode
	}
	for k, v := range e.Extra {
		body[k] = v
	}
	raw, _ := json.Marshal(map[string]any{"error": body})
	return map[string]any{"content": []any{map[string]any{"type": "text", "text": string(raw)}}, "isError": true}
}

// refusedResult is the quota's refusal of a tool call.
func refusedResult(r *Refusal) map[string]any {
	msg := "the professor's " + r.Window + " limit of " + itoa(r.Limit) + " calls is reached; retry after " + itoa(r.RetryAfter) + " s"
	if r.Window == WindowWrites {
		msg = "the professor's limit of " + itoa(r.Limit) + " writes per hour is reached; retry after " + itoa(r.RetryAfter) + " s"
	}
	if r.Limit == 0 {
		msg = "the platform admin has set this professor's " + r.Window + " limit to 0"
	}
	return errorResult(&ToolError{Code: "rate_limited", Message: msg,
		Extra: map[string]any{"window": r.Window, "limit": r.Limit, "retry_after_s": r.RetryAfter}})
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func itoa(n int) string { return strconv.Itoa(n) }
