package authz

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/obs"
)

// Route is one registered HTTP route.
type Route struct {
	Method  string // GET, POST...
	Path    string // /app/auth/login, /app/classes/{id}
	Access  Access
	Mutates bool // the method is not GET/HEAD/OPTIONS
	// ImpersonationWrite lets a read-only impersonation session use this
	// mutating route (logout is the only one).
	ImpersonationWrite bool
	// NullOrigin accepts `Origin: null` on this public route (the browser's
	// report uploads may carry an opaque origin, M8-T09).
	NullOrigin bool
	// Ungated keeps a public route out of the per-process public gates
	// (health checks, logout): SG-T02h.
	Ungated bool
	// CrossOrigin: a public, cookie-less route other sites' scripts may call
	// (CORS for any origin, no credentials; no Origin check; the Cookie
	// header is dropped before the handler). Its OPTIONS preflight is
	// registered with it.
	CrossOrigin bool
	// CORSHeaders are the request headers a cross-origin caller may send
	// (CrossOrigin routes).
	CORSHeaders []string
}

// Pattern is the net/http mux pattern, "METHOD /path".
func (r Route) Pattern() string { return r.Method + " " + r.Path }

// Option adjusts a route at registration.
type Option func(*Route)

// AllowNullOrigin lets a public, log-only route take `Origin: null` (the
// browser's report uploads, M8-T09). Any other cross-site Origin is still
// refused.
func AllowNullOrigin() Option { return func(r *Route) { r.NullOrigin = true } }

// Ungated keeps a public route out of the public gates: the health and
// revision checks the deploy polls, logout, which ends a session, and the QR
// check-in tickets (a whole class at once; the edge and the failure limit
// cover them).
func Ungated() Option { return func(r *Route) { r.Ungated = true } }

// CrossOrigin opens a public route to browser-based clients of other sites
// (the MCP connector's OAuth endpoints and discovery documents; later /mcp):
// any Origin is accepted and answered with Access-Control-Allow-Origin: *
// and no credentials; the request's Cookie header is dropped, so a session
// cookie can never act on it; an OPTIONS preflight for the path is
// registered too. headers are request headers allowed besides
// Authorization and Content-Type. Only for routes that carry no cookie and
// change nothing a cookie would authorize.
func CrossOrigin(headers ...string) Option {
	return func(r *Route) {
		r.CrossOrigin = true
		r.CORSHeaders = append(append([]string(nil), httpx.CORSDefaultHeaders...), headers...)
	}
}

// PublicGates are the per-process ceilings of the unauthenticated routes
// (SG-T02h): Surveys for the public survey links (/public/surveys/...), Auth
// for sign-in, sign-up, password reset and Google (AuthPaths), Other for
// every other public route. A nil gate lets everything through.
type PublicGates struct {
	Surveys, Auth, Other *httpx.Gate
}

// AuthPaths are the public routes behind the Auth gate besides /app/auth/...:
// a queue on the password hashes there cannot refuse the other routes.
var AuthPaths = map[string]bool{
	"/public/password/forgot": true, "/public/password/reset": true, "/public/students/signup": true,
}

// AllowDuringImpersonation puts a mutating route on the write allow-list.
func AllowDuringImpersonation() Option { return func(r *Route) { r.ImpersonationWrite = true } }

// Registry is how routes reach the mux. Every route is declared with its
// Access class; the registry wraps the handler with the Origin check,
// authentication and Guard, and remembers the route so tests can enumerate
// them (Routes, Mutating). A test fails if code outside this package calls
// mux.Handle directly.
type Registry struct {
	mux    *http.ServeMux
	authn  *auth.Service
	routes []Route
	gates  PublicGates
	// cors: the cross-origin routes' methods and headers by path, for their
	// preflight.
	cors map[string]*corsPath
	// handlers: each authenticated route's own handler by pattern, for
	// Invoke.
	handlers map[string]invocable
}

type invocable struct {
	rt Route
	h  httpx.HandlerFunc
}

type corsPath struct {
	methods, headers []string
}

// SetPublicGates puts the public routes behind gates (before serving).
func (g *Registry) SetPublicGates(p PublicGates) { g.gates = p }

// gate is the public gate rt is behind, nil for none.
func (g *Registry) gate(rt Route) *httpx.Gate {
	if rt.Access != Public || rt.Ungated {
		return nil
	}
	switch {
	case strings.HasPrefix(rt.Path, "/public/surveys/"):
		return g.gates.Surveys
	case strings.HasPrefix(rt.Path, "/app/auth/") || AuthPaths[rt.Path]:
		return g.gates.Auth
	}
	return g.gates.Other
}

// NewRegistry returns a Registry registering on mux. authn may be nil only if
// no non-Public route is registered.
func NewRegistry(mux *http.ServeMux, authn *auth.Service) *Registry {
	return &Registry{mux: mux, authn: authn}
}

// Handle registers pattern ("GET /app/me") with its access class.
func (g *Registry) Handle(pattern string, access Access, h httpx.HandlerFunc, opts ...Option) {
	method, path, ok := strings.Cut(pattern, " ")
	if !ok || strings.ContainsAny(method, " /") || !strings.HasPrefix(path, "/") {
		panic(fmt.Sprintf("authz: pattern %q must be \"METHOD /path\"", pattern))
	}
	rt := Route{Method: method, Path: path, Access: access, Mutates: IsMutating(method)}
	for _, o := range opts {
		o(&rt)
	}
	if rt.ImpersonationWrite && (!rt.Mutates || access == Public) {
		panic(fmt.Sprintf("authz: %s: AllowDuringImpersonation only applies to authenticated mutating routes", pattern))
	}
	if rt.NullOrigin && access != Public {
		panic(fmt.Sprintf("authz: %s: AllowNullOrigin only applies to public routes", pattern))
	}
	if rt.Ungated && access != Public {
		panic(fmt.Sprintf("authz: %s: Ungated only applies to public routes", pattern))
	}
	if rt.CrossOrigin && (access != Public || rt.NullOrigin || method == http.MethodOptions) {
		panic(fmt.Sprintf("authz: %s: CrossOrigin only applies to public routes (not OPTIONS, not with AllowNullOrigin)", pattern))
	}
	if access != Public && g.authn == nil {
		panic(fmt.Sprintf("authz: %s needs authentication but the registry has none", pattern))
	}
	g.routes = append(g.routes, rt)
	if access != Public {
		if g.handlers == nil {
			g.handlers = map[string]invocable{}
		}
		g.handlers[rt.Pattern()] = invocable{rt: rt, h: h}
	}
	inner := g.wrap(rt, h)
	if rt.Access == Public && !rt.Ungated {
		// The gate is read per request: SetPublicGates may come after.
		wrapped := inner
		inner = func(w http.ResponseWriter, r *http.Request) error {
			return g.gate(rt).Wrap(wrapped)(w, r)
		}
	}
	if rt.CrossOrigin {
		inner = crossOrigin(inner)
		g.preflight(rt)
	}
	g.mux.Handle(pattern, httpx.Handle(inner))
}

// crossOrigin answers h's responses, errors included, readable from any
// origin, and drops the request's cookies first.
func crossOrigin(h httpx.HandlerFunc) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		r.Header.Del("Cookie")
		httpx.SetCORS(w, "WWW-Authenticate")
		return h(w, r)
	}
}

// preflight registers, once per path, the OPTIONS answer of the
// cross-origin route rt (public, gated like rt).
func (g *Registry) preflight(rt Route) {
	if g.cors == nil {
		g.cors = map[string]*corsPath{}
	}
	cp, ok := g.cors[rt.Path]
	if !ok {
		cp = &corsPath{}
		g.cors[rt.Path] = cp
	}
	cp.methods = append(cp.methods, rt.Method)
	for _, h := range rt.CORSHeaders {
		if !slices.Contains(cp.headers, h) {
			cp.headers = append(cp.headers, h)
		}
	}
	if ok {
		return
	}
	opt := Route{Method: http.MethodOptions, Path: rt.Path, Access: Public, Ungated: rt.Ungated}
	g.routes = append(g.routes, opt)
	inner := func(w http.ResponseWriter, r *http.Request) error {
		return httpx.CORSPreflight(cp.methods, cp.headers)(w, r)
	}
	if !opt.Ungated {
		answer := inner
		inner = func(w http.ResponseWriter, r *http.Request) error {
			return g.gate(opt).Wrap(answer)(w, r)
		}
	}
	g.mux.Handle(opt.Pattern(), httpx.Handle(inner))
}

func (g *Registry) wrap(rt Route, h httpx.HandlerFunc) httpx.HandlerFunc {
	// A public route shows names in the request's language without an
	// account; RequireSession sets it with the account's (NAMES.md decision 5).
	inner := func(w http.ResponseWriter, r *http.Request) error {
		return h(w, r.WithContext(db.WithLocale(r.Context(), httpx.RequestLocale(r, ""))))
	}
	if rt.Access != Public {
		guarded := func(w http.ResponseWriter, r *http.Request) error {
			a, ok := auth.ActorFrom(r.Context())
			if ok {
				// The request's log lines name the account (its id, never its email).
				obs.SetAccount(r.Context(), a.AccountID.String(), a.Kind)
			}
			if err := Guard(a, rt.Access, rt.Mutates, rt.ImpersonationWrite); err != nil {
				return err
			}
			return ReadOnlyRefusal(r.Context(), a, rt.Pattern(), h(w, r))
		}
		inner = g.authn.RequireSession(guarded)
	}
	pattern := rt.Pattern()
	named := func(h httpx.HandlerFunc) httpx.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) error {
			// Log lines of this request name its route (obs.Middleware).
			obs.SetRoute(r.Context(), pattern)
			return h(w, r)
		}
	}
	if !rt.Mutates {
		return named(inner)
	}
	if rt.CrossOrigin {
		// Any origin: the route reads no cookie (crossOrigin drops them).
		return named(inner)
	}
	return named(func(w http.ResponseWriter, r *http.Request) error {
		if rt.NullOrigin && r.Header.Get("Origin") == "null" {
			return inner(w, r)
		}
		if err := CheckOrigin(r); err != nil {
			return err
		}
		return inner(w, r)
	})
}

// Routes lists every registered route.
func (g *Registry) Routes() []Route { return append([]Route(nil), g.routes...) }

// Mutating lists the routes that change data.
func (g *Registry) Mutating() []Route {
	var out []Route
	for _, r := range g.routes {
		if r.Mutates {
			out = append(out, r)
		}
	}
	return out
}

// IsMutating reports whether an HTTP method can change data.
func IsMutating(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return true
}

// CheckOrigin rejects a mutating request whose Origin header names another
// host than the one it was sent to: browsers attach Origin to cross-site
// POSTs, so this backs up SameSite=Lax and the JSON-only content type for
// every mutating route, uploads included. A request without Origin (curl,
// server-to-server, some same-origin browsers) is not a cross-site browser
// request and passes.
func CheckOrigin(r *http.Request) error {
	o := r.Header.Get("Origin")
	if o == "" {
		return nil
	}
	u, err := url.Parse(o)
	if err != nil || u.Host == "" || !strings.EqualFold(u.Host, r.Host) {
		return httpx.Forbidden("bad_origin")
	}
	return nil
}
