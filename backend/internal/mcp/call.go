package mcp

import (
	"context"
	"crypto/sha256"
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
)

// visibleTools are the tools the token's scopes allow, in catalog order.
func (q *request) visibleTools() []*Tool {
	var out []*Tool
	for _, t := range q.s.tools {
		if q.p.HasScope(t.Scope) {
			out = append(out, t)
		}
	}
	return out
}

// listTools answers tools/list: a page of the tools the token may call.
func (q *request) listTools() (map[string]any, error) {
	ts := q.visibleTools()
	all := make([]any, len(ts))
	for i, t := range ts {
		all[i] = t.descriptor()
	}
	return q.pageOf("tools", all)
}

// pageOf pages a list method's items by the params' cursor.
func (q *request) pageOf(key string, all []any) (map[string]any, error) {
	cursor, _ := q.params["cursor"].(string)
	items, next, err := page(all, cursor, pageSize)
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
	if !q.p.HasScope(t.Scope) {
		return nil, q.insufficientScope(t.Scope)
	}
	args := map[string]any{}
	if raw, ok := q.params["arguments"]; ok && raw != nil {
		if args, ok = raw.(map[string]any); !ok {
			return nil, newErr(codeInvalidParams, "arguments must be an object")
		}
	}
	ref, err := q.take(ctx, t.Write())
	if err != nil {
		return nil, err
	}
	if ref != nil {
		q.record(ctx, t.Name, t.Write(), false, true)
		return refusedResult(ref), nil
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

// execTool validates the arguments and runs the tool as the professor.
func (q *request) execTool(ctx context.Context, t *Tool, args map[string]any) (map[string]any, string, *ToolError) {
	if err := validate(t.Input, args); err != nil {
		return nil, "", toolErr("invalid_argument", err.Error())
	}
	a, err := q.actorOf(ctx)
	if err != nil {
		return nil, "", asToolError(ctx, t.Name, err)
	}
	c := &Call{s: q.s, Actor: a, P: q.p, tool: t.Name, routes: t.Routes}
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
// and codes only (the tool, the class, the method that ran it, the result),
// the arguments as their SHA-256; via and grant_id come with the actor.
func (q *request) auditCall(ctx context.Context, tool, method string, args map[string]any, result string) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	p := q.p
	meta := map[string]any{"tool": tool, "method": method, "client": p.ClientID, "result": result, "args_sha256": hex.EncodeToString(sum[:])}
	if id, ok := args["class_id"].(string); ok {
		meta["class_id"] = id
	}
	a := auth.Actor{AccountID: p.AccountID, Kind: db.RoleProfessor, ActiveOrgID: p.OrgID, Via: auth.ViaMCP, GrantID: p.GrantID}
	return db.InTx(ctx, q.s.pool, scope(p), func(tx pgx.Tx) error {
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
