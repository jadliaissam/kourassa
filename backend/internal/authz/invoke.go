package authz

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// ErrNoRoute: Invoke was asked for a pattern no authenticated route has.
var ErrNoRoute = errors.New("authz: no such authenticated route")

// ErrTooLarge: the handler's answer passed Invocation's byte limit.
var ErrTooLarge = errors.New("authz: response too large")

// ErrNotInvocable: the route exists but Invoke may not run it: a route that
// mutates without Invocation.AllowWrite, or a Self route outside
// SelfInvocable.
var ErrNotInvocable = errors.New("authz: route not invocable")

// SelfInvocable lists the Self routes Invoke may run (the MCP connector's
// me_get). Every other Self route (the account's own settings, devices,
// consent pages) stays out of reach of an in-process call, whatever
// actor it carries.
var SelfInvocable = map[string]bool{"GET /app/me": true}

// Invocation is an in-process call of an authenticated route's handler.
type Invocation struct {
	// Pattern is the route's registered pattern ("GET /app/classes/{id}").
	Pattern string
	// Path holds the path wildcards' values ({id} -> "…").
	Path map[string]string
	// Query is the request's query string.
	Query url.Values
	// MaxBytes bounds the answer's body (0: 8 MiB).
	MaxBytes int
	// AllowWrite lets Invoke run a route that mutates (POST, PUT, PATCH,
	// DELETE). Without it such a route is refused with ErrNotInvocable (the
	// MCP connector sets it only for a write tool's declared write routes).
	AllowWrite bool
	// ReadOnly runs the route, even one that mutates by its method, as a
	// dry run: every transaction its handler opens is READ ONLY
	// (db.WithReadOnly), so Postgres refuses any write it would make.
	ReadOnly bool
	// Body is the request's JSON body (nil: none), sent as
	// application/json.
	Body []byte
}

// Answer is what the handler wrote.
type Answer struct {
	Status int
	Header http.Header
	Body   []byte
}

const defaultInvokeMax = 8 << 20

// Invoke runs, in process, the handler an authenticated route was registered
// with, as actor a: a route that mutates only with in.AllowWrite, a Self
// route only from SelfInvocable, then the route's access class and Guard (a kind it does
// not permit is 403 forbidden, a write under impersonation is refused), then
// the handler itself with a in the request context, exactly as
// RequireSession would leave it, so the handler's own authorization, scope
// (RLS), validation and audit all apply. Nothing goes over the network and no
// cookie or session is involved: this is how the MCP connector's tools reach
// the same code the web app's routes run (docs/specs/mcp.md). The handler's
// error is returned as is (an *httpx.Error for the API's refusals).
func (g *Registry) Invoke(ctx context.Context, a auth.Actor, in Invocation) (Answer, error) {
	e, ok := g.handlers[in.Pattern]
	if !ok {
		return Answer{}, fmt.Errorf("%w: %s", ErrNoRoute, in.Pattern)
	}
	if e.rt.Mutates && !in.AllowWrite && !in.ReadOnly {
		return Answer{}, fmt.Errorf("%w: %s mutates", ErrNotInvocable, in.Pattern)
	}
	if e.rt.Access == Self && !SelfInvocable[in.Pattern] {
		return Answer{}, fmt.Errorf("%w: %s is a Self route", ErrNotInvocable, in.Pattern)
	}
	if err := Guard(a, e.rt.Access, e.rt.Mutates, e.rt.ImpersonationWrite); err != nil {
		return Answer{}, err
	}
	path := e.rt.Path
	for k, v := range in.Path {
		path = strings.ReplaceAll(path, "{"+k+"}", url.PathEscape(v))
	}
	u := &url.URL{Path: path, RawQuery: in.Query.Encode()}
	var body io.Reader = http.NoBody
	if in.Body != nil {
		body = bytes.NewReader(in.Body)
	}
	rctx := db.WithLocale(auth.WithActor(ctx, a), a.ViewLocale)
	if in.ReadOnly {
		rctx = db.WithReadOnly(rctx)
	}
	r, err := http.NewRequestWithContext(rctx, e.rt.Method, u.String(), body)
	if err != nil {
		return Answer{}, err
	}
	if in.Body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	r.Pattern = in.Pattern
	for k, v := range in.Path {
		r.SetPathValue(k, v)
	}
	max := in.MaxBytes
	if max <= 0 {
		max = defaultInvokeMax
	}
	rec := &recorder{header: http.Header{}, max: max}
	herr := e.h(rec, r)
	// Over the limit first: the handler's error is then most likely the
	// recorder's own refusal of the write.
	if rec.over {
		return Answer{}, ErrTooLarge
	}
	if err := ReadOnlyRefusal(ctx, a, in.Pattern, herr); err != nil {
		return Answer{}, err
	}
	if rec.status == 0 {
		rec.status = http.StatusOK
	}
	return Answer{Status: rec.status, Header: rec.header, Body: rec.body.Bytes()}, nil
}

// HasRoute reports whether pattern is a registered authenticated route, and
// its access class and whether it mutates.
func (g *Registry) HasRoute(pattern string) (Route, bool) {
	e, ok := g.handlers[pattern]
	return e.rt, ok
}

// recorder is the ResponseWriter of an invocation, bounded.
type recorder struct {
	header http.Header
	status int
	body   bytes.Buffer
	max    int
	over   bool
}

func (w *recorder) Header() http.Header { return w.header }

func (w *recorder) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}

func (w *recorder) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if w.body.Len()+len(p) > w.max {
		w.over = true
		return 0, httpx.BadRequest("too_large", "the answer is too large")
	}
	return w.body.Write(p)
}
