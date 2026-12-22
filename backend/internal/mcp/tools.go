package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/oauth"
)

// Annotations are a tool's behaviour hints (MCP ToolAnnotations).
type Annotations struct {
	ReadOnlyHint    bool `json:"readOnlyHint"`
	DestructiveHint bool `json:"destructiveHint"`
	IdempotentHint  bool `json:"idempotentHint"`
	OpenWorldHint   bool `json:"openWorldHint"`
}

// Schema is a JSON Schema (2020-12) object.
type Schema = map[string]any

// Tool is one MCP tool: its descriptor and how it runs.
type Tool struct {
	Name        string
	Title       string
	Description string
	Input       Schema
	Output      Schema
	Annotations Annotations
	// Scope is the OAuth scope a call needs.
	Scope string
	// Routes are the web app's routes the tool runs (its contract with
	// authz.Registry: each must be registered, Professor or Self; a read
	// tool's are all non-mutating).
	Routes []string
	// Writes are the routes of Routes that mutate: a write tool's only
	// routes Invoke runs with AllowWrite (a read tool has none).
	Writes []string
	// risky: a destructive tool (D) or one that reaches students (C),
	// confirmed on every call ("Confirmation of risky actions").
	risky bool
	// rows is how many rows the call would change, when it can be more
	// than one: over MaxUnconfirmedRows, the call is confirmed too.
	rows func(args map[string]any) int
	// riskyIf reads, before the call runs, whether what it acts on makes
	// it risky now (grade_set: a released column, or a class whose grades
	// release by themselves): then it is confirmed whatever its rows.
	riskyIf func(ctx context.Context, c *Call, args map[string]any) (bool, error)
	// preview checks a call to confirm without writing (the routes' reads)
	// and says, in French, what it would do.
	preview func(ctx context.Context, c *Call, args map[string]any) (*Preview, error)
	// audited tools write an mcp.tool_called row per call, through
	// tools/call or resources/read (the bulk reads and the exports).
	audited bool
	// link: the result is a file's link, also given as a resource_link
	// content item (the exports).
	link bool
	// task: a call may run as a task (tasks.go), on the job queue; a call
	// that asks for none runs within syncLimit.
	task bool
	// dryRuns are routes of Routes that mutate by their method only: they
	// run in a READ ONLY transaction (a dry run), so the preview may run
	// them too (Call.dryRun).
	dryRuns []string
	// writeIf reports whether a call of this write tool counts as a write
	// (nil: always); roster_import's dry run does not.
	writeIf func(args map[string]any) bool
	run     func(ctx context.Context, c *Call, args map[string]any) (any, string, error)
}

// descriptor is the tool as tools/list shows it.
func (t *Tool) descriptor() map[string]any {
	return map[string]any{"name": t.Name, "title": t.Title, "description": t.Description,
		"inputSchema": t.Input, "outputSchema": t.Output, "annotations": t.Annotations}
}

// DryRuns are the tool's dry-run routes (tests and docs).
func (t *Tool) DryRuns() []string { return append([]string(nil), t.dryRuns...) }

// TaskCapable reports whether a call may run as a task.
func (t *Tool) TaskCapable() bool { return t.task }

// Write reports whether a call counts as a write (no readOnlyHint).
func (t *Tool) Write() bool { return !t.Annotations.ReadOnlyHint }

// Confirmed says when a call of the tool is confirmed by the professor:
// "always" (destructive, or reaches students), "conditional" (over
// MaxUnconfirmedRows rows, or when what it acts on makes it risky),
// "over_rows" (more than MaxUnconfirmedRows rows), or "" (never).
func (t *Tool) Confirmed() string {
	switch {
	case t.risky:
		return "always"
	case t.riskyIf != nil:
		return "conditional"
	case t.rows != nil:
		return "over_rows"
	}
	return ""
}

// check is the catalog's contract, enforced when the server is built: a
// read tool needs kourassa.read and writes nothing; a write tool needs
// kourassa.write and declares its write routes among its routes; a tool
// that may be confirmed has a preview and takes confirmation_token.
func (t *Tool) check() error {
	for _, w := range t.Writes {
		if !slices.Contains(t.Routes, w) {
			return fmt.Errorf("mcp: %s writes with %s, not among its routes", t.Name, w)
		}
	}
	for _, d := range t.dryRuns {
		if !slices.Contains(t.Routes, d) || slices.Contains(t.Writes, d) {
			return fmt.Errorf("mcp: %s dry-runs %s, not among its routes or among its writes", t.Name, d)
		}
	}
	switch {
	case !t.Write() && (len(t.Writes) > 0 || t.Scope != oauth.ScopeRead || t.confirmable()):
		return fmt.Errorf("mcp: read tool %s writes, is confirmed or needs %s", t.Name, t.Scope)
	case t.Write() && (len(t.Writes) == 0 || t.Scope != oauth.ScopeWrite):
		return fmt.Errorf("mcp: write tool %s declares no write route or needs %s", t.Name, t.Scope)
	case t.confirmable() && t.preview == nil:
		return fmt.Errorf("mcp: %s is confirmed without a preview", t.Name)
	}
	if err := compilePatterns(t.Input); err != nil {
		return fmt.Errorf("mcp: %s: %w", t.Name, err)
	}
	if props, _ := t.Input["properties"].(Schema); t.confirmable() != (props[ArgConfirmationToken] != nil) {
		return fmt.Errorf("mcp: %s: confirmation_token only on a tool that may be confirmed", t.Name)
	}
	return nil
}

// ToolError is a tool call's failure as the model sees it: a stable code
// (not_found, forbidden, invalid_argument, conflict, rate_limited,
// too_large, internal), the API's own code when it gave one, a message.
type ToolError struct {
	Code    string         `json:"code"`
	APICode string         `json:"api_code,omitempty"`
	Message string         `json:"message"`
	Extra   map[string]any `json:"-"`
}

func (e *ToolError) Error() string { return e.Code + ": " + e.Message }

func toolErr(code, msg string) *ToolError { return &ToolError{Code: code, Message: msg} }

// Call is one tool call's context: the professor's actor and grant.
type Call struct {
	s     *Service
	Actor auth.Actor
	P     oauth.Principal
	tool  string
	// routes are the tool's declared Routes: the only ones it may invoke;
	// writes, its declared Writes: the only ones run with AllowWrite.
	routes, writes []string
	// dryRuns are the tool's declared dryRuns.
	dryRuns []string
	// task is the running task, when the call runs as one.
	task *taskCtl
	// confirmed is the Bind of the preview the professor confirmed for
	// this call (nil: none).
	confirmed map[string]any
}

// errUndeclaredRoute: a tool asked for a route it does not declare (a bug,
// refused before anything runs).
var errUndeclaredRoute = errors.New("mcp: route not declared by the tool")

// get runs a route's handler as the professor and decodes its JSON answer.
func (c *Call) get(ctx context.Context, pattern string, path map[string]string, query url.Values) (map[string]any, error) {
	ans, err := c.invoke(ctx, pattern, path, query, 0)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(ans.Body, &out); err != nil {
		return nil, fmt.Errorf("mcp: %s: decode: %w", pattern, err)
	}
	return out, nil
}

// invoke runs a route's handler as the professor; an error answer is
// returned as an *httpx.Error.
func (c *Call) invoke(ctx context.Context, pattern string, path map[string]string, query url.Values, maxBytes int) (authz.Answer, error) {
	return c.do(ctx, authz.Invocation{Pattern: pattern, Path: path, Query: query, MaxBytes: maxBytes})
}

// send runs one of the tool's write routes with body as its JSON body and
// decodes its JSON answer (an empty answer, a 204, is an empty object).
func (c *Call) send(ctx context.Context, pattern string, path map[string]string, body any) (map[string]any, error) {
	if !slices.Contains(c.writes, pattern) {
		return nil, fmt.Errorf("%w: %s writes with %s", errUndeclaredRoute, c.tool, pattern)
	}
	raw := []byte("{}")
	if body != nil {
		var err error
		// Without HTML escaping: a text file or Markdown keeps its size
		// (json.Marshal writes each <, > and & on 6 bytes).
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		if err = enc.Encode(body); err != nil {
			return nil, err
		}
		raw = bytes.TrimRight(b.Bytes(), "\n")
	}
	ans, err := c.do(ctx, authz.Invocation{Pattern: pattern, Path: path, Body: raw, AllowWrite: true})
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	if len(ans.Body) > 0 {
		if err := json.Unmarshal(ans.Body, &out); err != nil {
			return nil, fmt.Errorf("mcp: %s: decode: %w", pattern, err)
		}
	}
	return out, nil
}

// dryRun runs one of the tool's dry-run routes (a POST that writes
// nothing) with body as its JSON body, as a read-only invocation: every
// transaction it opens is READ ONLY, whatever the route does.
func (c *Call) dryRun(ctx context.Context, pattern string, path map[string]string, body any) (map[string]any, error) {
	if !slices.Contains(c.dryRuns, pattern) {
		return nil, fmt.Errorf("%w: %s dry-runs %s", errUndeclaredRoute, c.tool, pattern)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	ans, err := c.do(ctx, authz.Invocation{Pattern: pattern, Path: path, Body: raw, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	if err := json.Unmarshal(ans.Body, &out); err != nil {
		return nil, fmt.Errorf("mcp: %s: decode: %w", pattern, err)
	}
	return out, nil
}

// do runs a declared route: a write route only from send (AllowWrite).
func (c *Call) do(ctx context.Context, in authz.Invocation) (authz.Answer, error) {
	if !slices.Contains(c.routes, in.Pattern) {
		return authz.Answer{}, fmt.Errorf("%w: %s runs %s", errUndeclaredRoute, c.tool, in.Pattern)
	}
	if in.Query == nil {
		in.Query = url.Values{}
	}
	ans, err := c.s.reg.Invoke(ctx, c.Actor, in)
	if err != nil {
		return ans, err
	}
	if ans.Status >= 400 {
		var body struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		_ = json.Unmarshal(ans.Body, &body)
		return ans, &httpx.Error{Status: ans.Status, Code: body.Error.Code, Message: body.Error.Message}
	}
	return ans, nil
}

// asToolError maps a handler's error to the tool error the model sees.
func asToolError(ctx context.Context, tool string, err error) *ToolError {
	var te *ToolError
	if errors.As(err, &te) {
		return te
	}
	if errors.Is(err, errTaskCancelled) {
		return toolErr("cancelled", "the task was cancelled")
	}
	if errors.Is(err, authz.ErrTooLarge) {
		return toolErr("too_large", "the result is too large; narrow the request")
	}
	var he *httpx.Error
	if errors.As(err, &he) {
		e := &ToolError{APICode: he.Code, Message: he.Message}
		switch he.Status {
		case http.StatusNotFound:
			e.Code, e.Message = "not_found", "not found"
		case http.StatusForbidden:
			e.Code = "forbidden"
		case http.StatusTooManyRequests:
			e.Code = "rate_limited"
		case http.StatusRequestEntityTooLarge:
			e.Code = "too_large"
		case http.StatusConflict:
			e.Code = "conflict"
		case http.StatusServiceUnavailable:
			// A feature the server has not set up (AI): the API's code says which.
			e.Code = "unavailable"
		default:
			if he.Status >= 500 {
				slog.ErrorContext(ctx, "mcp: tool's route failed", "tool", tool, "status", he.Status, "code", he.Code, "err", err)
				e.Code, e.APICode, e.Message = "internal", "", "internal error"
			} else {
				e.Code = "invalid_argument"
			}
		}
		if e.APICode == e.Code {
			e.APICode = ""
		}
		return e
	}
	if errors.Is(err, auth.ErrNoSession) {
		return toolErr("forbidden", "the connection no longer acts for an active professor of this institution")
	}
	slog.ErrorContext(ctx, "mcp: tool failed", "tool", tool, "err", err)
	return toolErr("internal", "internal error")
}

// Arguments.

func argStr(args map[string]any, k string) string {
	s, _ := args[k].(string)
	return s
}

func argInt(args map[string]any, k string, def int) int {
	switch v := args[k].(type) {
	case float64:
		return int(v)
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	}
	return def
}

func argBool(args map[string]any, k string) (bool, bool) {
	b, ok := args[k].(bool)
	return b, ok
}

// Paging over a list a route answers whole: an opaque offset cursor.

func encodeOffset(n int) string {
	return base64.RawURLEncoding.EncodeToString([]byte("o:" + strconv.Itoa(n)))
}

func decodeOffset(c string) (int, error) {
	if c == "" {
		return 0, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(c)
	n, err2 := strconv.Atoi(strings.TrimPrefix(string(b), "o:"))
	if err != nil || err2 != nil || !strings.HasPrefix(string(b), "o:") || n < 0 {
		return 0, toolErr("invalid_argument", "invalid cursor")
	}
	return n, nil
}

// page cuts list to the page of cursor and limit: the page and the next
// cursor ("" at the end).
func page(list []any, cursor string, limit int) ([]any, any, error) {
	off, err := decodeOffset(cursor)
	if err != nil {
		return nil, nil, err
	}
	off = min(off, len(list))
	end := min(off+limit, len(list))
	var next any
	if end < len(list) {
		next = encodeOffset(end)
	}
	out := list[off:end]
	if out == nil {
		out = []any{}
	}
	return out, next, nil
}

// orNil is a REST "next" cursor as next_cursor: null at the end.
func orNil(v any) any {
	if s, ok := v.(string); ok && s != "" {
		return s
	}
	return nil
}

// Output shaping.

// contactKeys are the fields that hold a person's contact data: only
// student_profile_get keeps them (docs/specs/mcp.md "Student data
// minimised").
var contactKeys = map[string]bool{"email": true, "institutional_email": true, "phone": true, "emails": true,
	"pending_email": true, "author_email": true, "actor_email": true}

// minimize removes contact data (string, null or list of strings values
// under a contact key) everywhere in v.
func minimize(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if contactKeys[k] && isContactValue(e) {
				delete(x, k)
				continue
			}
			x[k] = minimize(e)
		}
	case []any:
		for i := range x {
			x[i] = minimize(x[i])
		}
	}
	return v
}

func isContactValue(v any) bool {
	switch x := v.(type) {
	case nil, string:
		return true
	case []any:
		for _, e := range x {
			if _, ok := e.(string); !ok {
				return false
			}
		}
		return true
	}
	return false
}

// untrusted renames, everywhere in v, the fields that hold text written by
// students (from: to): the model reads them as data, never as orders.
func untrusted(v any, rename map[string]string) any {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			x[k] = untrusted(e, rename)
		}
		for from, to := range rename {
			if e, ok := x[from]; ok {
				if _, isStr := e.(string); isStr || isStrings(e) || e == nil {
					delete(x, from)
					x[to] = e
				}
			}
		}
	case []any:
		for i := range x {
			x[i] = untrusted(x[i], rename)
		}
	}
	return v
}

func isStrings(v any) bool {
	l, ok := v.([]any)
	if !ok {
		return false
	}
	for _, e := range l {
		if _, ok := e.(string); !ok {
			return false
		}
	}
	return true
}

// list is a JSON array under k, never nil.
func list(m map[string]any, k string) []any {
	l, _ := m[k].([]any)
	if l == nil {
		return []any{}
	}
	return l
}

// keep is m with only the keys named.
func keep(m map[string]any, keys ...string) map[string]any {
	out := make(map[string]any, len(keys))
	for _, k := range keys {
		if v, ok := m[k]; ok {
			out[k] = v
		}
	}
	return out
}

// studentNameKeys are a student row's name fields: the student sets them
// (their profile), so they are marked untrusted like the student's text.
var studentNameKeys = map[string]string{"name": "untrusted_name", "display_name": "untrusted_display_name",
	"display_name_ar": "untrusted_display_name_ar", "alt_name": "untrusted_alt_name",
	"first_name": "untrusted_first_name", "last_name": "untrusted_last_name",
	"first_name_ar": "untrusted_first_name_ar", "last_name_ar": "untrusted_last_name_ar"}

// studentRow renames the name fields of one student's row (its top level
// only: a group's name inside it is the professor's).
func studentRow(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	for from, to := range studentNameKeys {
		if e, ok := m[from]; ok {
			if _, isStr := e.(string); isStr || e == nil {
				delete(m, from)
				m[to] = e
			}
		}
	}
	return m
}

// studentRows is studentRow on each row of a list.
func studentRows(v any) any {
	if l, ok := v.([]any); ok {
		for i := range l {
			l[i] = studentRow(l[i])
		}
	}
	return v
}

// studentRowsOf marks the rows under key of m.
func studentRowsOf(m map[string]any, key string) {
	if m != nil {
		studentRows(m[key])
	}
}

// untrustedFiles renames, everywhere in v, the name of an uploaded file (an
// object under "file", or in a "files" list): its uploader chose it.
func untrustedFiles(v any) any {
	rename := func(f any) {
		if fm, ok := f.(map[string]any); ok {
			if n, ok := fm["name"].(string); ok {
				delete(fm, "name")
				fm["untrusted_name"] = n
			}
		}
	}
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			switch k {
			case "file":
				rename(e)
			case "files":
				if l, ok := e.([]any); ok {
					for _, f := range l {
						rename(f)
					}
				}
			default:
				untrustedFiles(e)
			}
		}
	case []any:
		for _, e := range x {
			untrustedFiles(e)
		}
	}
	return v
}

// stripSecrets removes, everywhere in v, what an agent never needs and a
// leak would misuse: a class's join code (join_code, and code under join).
func stripSecrets(v any) any {
	switch x := v.(type) {
	case map[string]any:
		delete(x, "join_code")
		if j, ok := x["join"].(map[string]any); ok {
			delete(j, "code")
		}
		for _, e := range x {
			stripSecrets(e)
		}
	case []any:
		for _, e := range x {
			stripSecrets(e)
		}
	}
	return v
}
