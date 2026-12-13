package authz_test

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

func ok(w http.ResponseWriter, _ *http.Request) error {
	return httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// testRoutes registers one route per access class, mutating and not, the way
// later tasks register theirs.
func testRoutes(reg *authz.Registry) {
	reg.Handle("GET /app/t/platform", authz.Platform, ok)
	reg.Handle("POST /app/t/platform", authz.Platform, ok)
	reg.Handle("GET /app/t/classes/{id}", authz.Academic, ok)
	reg.Handle("POST /app/t/classes", authz.Academic, ok)
	reg.Handle("PUT /app/t/classes/{id}", authz.Academic, ok)
	reg.Handle("DELETE /app/t/classes/{id}", authz.Academic, ok)
	reg.Handle("POST /app/t/courses", authz.Professor, ok)
	reg.Handle("POST /app/t/join", authz.Student, ok)
	reg.Handle("GET /app/t/prefs", authz.Self, ok)
	reg.Handle("PUT /app/t/prefs", authz.Self, ok)
	reg.Handle("POST /app/t/ping", authz.Self, ok, authz.AllowDuringImpersonation())
	reg.Handle("GET /app/t/open", authz.Public, ok)
}

type fixture struct {
	h     http.Handler
	reg   *authz.Registry
	world *authztest.World
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	testRoutes(reg)
	return fixture{h: mux, reg: reg, world: authztest.NewWorld(t, svc, owner)}
}

// The task's acceptance check: enumerate the mutating routes and prove the
// platform admin is denied on the academic ones (and everything else in the
// access matrix, for every route).
func TestMutatingRoutesAdminDeniedOnAcademic(t *testing.T) {
	f := newFixture(t)
	var academicMutating int
	for _, rt := range f.reg.Mutating() {
		if rt.Access != authz.Academic && rt.Access != authz.Professor && rt.Access != authz.Student {
			continue
		}
		academicMutating++
		rec := authztest.Request(f.h, rt.Method, strings.ReplaceAll(rt.Path, "{id}", uuid.NewString()), "", f.world.AdminC)
		if rec.Code != http.StatusForbidden {
			t.Errorf("admin on %s: HTTP %d, want 403", rt.Pattern(), rec.Code)
		}
	}
	if academicMutating < 5 {
		t.Fatalf("only %d academic mutating routes enumerated; the check is vacuous", academicMutating)
	}
	if n := authztest.CheckRegistry(t, f.h, f.world, f.reg.Routes()); n != 11 {
		t.Errorf("CheckRegistry covered %d routes, want 11", n)
	}
}

func TestRoutesListsMutating(t *testing.T) {
	f := newFixture(t)
	got := map[string]bool{}
	for _, rt := range f.reg.Mutating() {
		got[rt.Pattern()] = true
	}
	for _, p := range []string{"POST /app/t/platform", "PUT /app/t/classes/{id}", "DELETE /app/t/classes/{id}", "PUT /app/t/prefs"} {
		if !got[p] {
			t.Errorf("%s is not listed as mutating", p)
		}
	}
	for _, p := range []string{"GET /app/t/platform", "GET /app/t/classes/{id}", "GET /app/t/open"} {
		if got[p] {
			t.Errorf("%s is listed as mutating", p)
		}
	}
	if len(f.reg.Routes()) != 12 {
		t.Errorf("%d routes", len(f.reg.Routes()))
	}
}

func TestPublicRouteNeedsNoSession(t *testing.T) {
	f := newFixture(t)
	if rec := authztest.Request(f.h, "GET", "/app/t/open", "", nil); rec.Code != http.StatusOK {
		t.Errorf("public route: %d", rec.Code)
	}
}

func TestImpersonationAllowList(t *testing.T) {
	f := newFixture(t)
	c := f.world.ImpersonatingA
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{"GET", "/app/t/classes/" + uuid.NewString(), 200},
		{"GET", "/app/me", 404}, // not registered in this fixture
		{"POST", "/app/t/ping", 200},
		{"POST", "/app/t/classes", 403},
		{"PUT", "/app/t/prefs", 403},
		{"DELETE", "/app/t/classes/" + uuid.NewString(), 403},
	} {
		if rec := authztest.Request(f.h, tc.method, tc.path, "", c); rec.Code != tc.want {
			t.Errorf("%s %s while impersonating: %d, want %d", tc.method, tc.path, rec.Code, tc.want)
		}
	}
}

func TestOriginCheck(t *testing.T) {
	f := newFixture(t)
	for origin, want := range map[string]int{
		"":                         200, // no Origin: not a cross-site browser request
		"http://example.com":       200, // httptest requests use Host example.com
		"https://EXAMPLE.com":      200,
		"https://evil.example":     403,
		"null":                     403,
		"https://example.com.evil": 403,
	} {
		var hdr []string
		if origin != "" {
			hdr = []string{"Origin", origin}
		}
		rec := authztest.Request(f.h, "POST", "/app/t/classes", "", f.world.ProfA, hdr...)
		if rec.Code != want {
			t.Errorf("Origin %q: %d, want %d", origin, rec.Code, want)
		}
	}
	// Reads are not checked.
	if rec := authztest.Request(f.h, "GET", "/app/t/classes/x", "", f.world.ProfA, "Origin", "https://evil.example"); rec.Code != 200 {
		t.Errorf("GET with a foreign Origin: %d", rec.Code)
	}
}

// AllowNullOrigin (M8-T09, the report receiver): `Origin: null` passes on
// that route only; a foreign origin is still refused there, and a route
// without the option still refuses null.
func TestAllowNullOrigin(t *testing.T) {
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, nil)
	reg.Handle("POST /reports", authz.Public, ok, authz.AllowNullOrigin())
	reg.Handle("POST /other", authz.Public, ok)
	for _, c := range []struct {
		path, origin string
		want         int
	}{{"/reports", "null", 200}, {"/reports", "https://evil.example", 403}, {"/reports", "http://example.com", 200}, {"/other", "null", 403}} {
		r := httptest.NewRequest("POST", c.path, nil)
		r.Header.Set("Origin", c.origin)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, r)
		if rec.Code != c.want {
			t.Errorf("%s Origin %q: %d, want %d", c.path, c.origin, rec.Code, c.want)
		}
	}
}

// CrossOrigin (the OAuth endpoints): any Origin passes, the response is
// readable from any origin without credentials, the session cookie never
// reaches the handler, and OPTIONS answers the preflight for every method
// of the path. A route without the option keeps the Origin check.
func TestCrossOrigin(t *testing.T) {
	_, api := testdb.NewAPI(t)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, auth.New(config.Default(), api))
	var cookies int
	seen := func(w http.ResponseWriter, r *http.Request) error {
		cookies = len(r.Cookies())
		return ok(w, r)
	}
	reg.Handle("POST /x", authz.Public, seen, authz.CrossOrigin())
	reg.Handle("GET /x", authz.Public, seen, authz.CrossOrigin("X-Extra"))
	reg.Handle("POST /plain", authz.Public, seen)
	send := func(method, path string, hdr ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.AddCookie(&http.Cookie{Name: "kourassa_session", Value: "anything"})
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, r)
		return rec
	}
	for _, m := range []string{"POST", "GET"} {
		cookies = -1
		rec := send(m, "/x", "Origin", "https://evil.example")
		if rec.Code != 200 || rec.Header().Get("Access-Control-Allow-Origin") != "*" || rec.Header().Get("Access-Control-Allow-Credentials") != "" || cookies != 0 {
			t.Errorf("%s /x: %d %v cookies %d", m, rec.Code, rec.Header(), cookies)
		}
	}
	rec := send("OPTIONS", "/x", "Origin", "https://evil.example", "Access-Control-Request-Method", "POST")
	if h := rec.Header(); rec.Code != http.StatusNoContent || h.Get("Access-Control-Allow-Origin") != "*" ||
		h.Get("Access-Control-Allow-Methods") != "POST, GET, OPTIONS" || h.Get("Access-Control-Allow-Headers") != "Authorization, Content-Type, X-Extra" {
		t.Errorf("preflight: %d %v", rec.Code, h)
	}
	if rec := send("POST", "/plain", "Origin", "https://evil.example"); rec.Code != http.StatusForbidden || rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("POST /plain: %d %v", rec.Code, rec.Header())
	}
	var options int
	for _, rt := range reg.Routes() {
		if rt.Method == http.MethodOptions && rt.Path == "/x" && rt.Access == authz.Public {
			options++
		}
	}
	if options != 1 {
		t.Errorf("OPTIONS /x registered %d times", options)
	}
}

func TestRegisterPanics(t *testing.T) {
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, nil)
	for name, fn := range map[string]func(){
		"no method":                  func() { reg.Handle("/x", authz.Public, ok) },
		"no path":                    func() { reg.Handle("GET x", authz.Public, ok) },
		"authenticated without auth": func() { reg.Handle("GET /x", authz.Self, ok) },
		"allow-list on a read":       func() { reg.Handle("GET /x", authz.Public, ok, authz.AllowDuringImpersonation()) },
		"null origin, not public":    func() { reg.Handle("POST /y", authz.Self, ok, authz.AllowNullOrigin()) },
		"cross-origin, not public":   func() { reg.Handle("POST /z", authz.Self, ok, authz.CrossOrigin()) },
		"cross-origin OPTIONS":       func() { reg.Handle("OPTIONS /z", authz.Public, ok, authz.CrossOrigin()) },
		"cross-origin, null origin":  func() { reg.Handle("POST /z", authz.Public, ok, authz.CrossOrigin(), authz.AllowNullOrigin()) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: no panic", name)
				}
			}()
			fn()
		}()
	}
}

// IDOR: an id addressed through the API must be authorized against the row's
// real owner. The handlers below do what every real handler must: load the row
// (here: a fixed owner), then authz.Authorize.
func TestIDORHarness(t *testing.T) {
	f := newFixture(t)
	w := f.world
	type row struct {
		res  authz.Resource
		data string
	}
	rows := map[string]row{
		"org-b-thing":     {authz.Resource{Category: authz.OrgData, OrgID: w.B.Org.ID}, "B-SECRET-ORG"},
		"prof-b-course":   {authz.Resource{Category: authz.OwnedData, OwnerID: w.B.Professor.ID}, "B-SECRET-COURSE"},
		"prof-b-settings": {authz.Resource{Category: authz.AccountData, AccountID: w.B.Professor.ID}, "B-SECRET-ACCOUNT"},
		"org-a-thing":     {authz.Resource{Category: authz.OrgData, OrgID: w.A.Org.ID}, "A-DATA"},
	}
	handler := func(act authz.Action) httpx.HandlerFunc {
		return func(rw http.ResponseWriter, r *http.Request) error {
			a, _ := auth.ActorFrom(r.Context())
			rr, found := rows[r.PathValue("id")]
			if !found {
				return httpx.NotFound("not_found")
			}
			if err := authz.Authorize(a, rr.res, act); err != nil {
				return err
			}
			return httpx.JSON(rw, 200, map[string]string{"data": rr.data})
		}
	}
	f.reg.Handle("GET /app/idor/things/{id}", authz.Academic, handler(authz.Read))
	f.reg.Handle("PUT /app/idor/things/{id}", authz.Academic, handler(authz.Update))
	f.reg.Handle("DELETE /app/idor/things/{id}", authz.Academic, handler(authz.Delete))

	var cases []authztest.IDORCase
	for id, r := range rows {
		if id == "org-a-thing" {
			continue
		}
		for _, m := range []string{"GET", "PUT", "DELETE"} {
			cases = append(cases, authztest.IDORCase{Name: m + " " + id, Method: m, Path: "/app/idor/things/" + id, Leak: r.data})
		}
	}
	authztest.RunIDOR(t, f.h, w.ProfA, cases) // A's professor against B's rows

	// Controls: the same endpoints serve the owners, so the denials above are
	// the rule's doing and not a broken route.
	for _, c := range []struct {
		who  *http.Cookie
		path string
		want int
	}{
		{w.ProfA, "/app/idor/things/org-a-thing", 200},
		{w.StudentAC, "/app/idor/things/org-a-thing", 200},
		{w.ProfB, "/app/idor/things/org-b-thing", 200},
		{w.ProfB, "/app/idor/things/prof-b-course", 200},
		{w.ProfB, "/app/idor/things/prof-b-settings", 200},
		{w.StudentAC, "/app/idor/things/prof-b-course", 403},    // a student never reads a course directly
		{w.StudentAC, "/app/idor/things/org-b-thing", 404},      // nor another org's rows
		{w.AdminC, "/app/idor/things/org-a-thing", 403},         // the admin is stopped at the route
		{w.ImpersonatingA, "/app/idor/things/org-a-thing", 200}, // read-only impersonation reads...
		{w.ImpersonatingA, "/app/idor/things/org-b-thing", 404}, // ...inside the impersonated org only
		{w.ProfA, "/app/idor/things/" + uuid.NewString(), 404},  // a missing id looks like a foreign one
	} {
		if rec := authztest.Request(f.h, "GET", c.path, "", c.who); rec.Code != c.want {
			t.Errorf("GET %s: %d, want %d (%s)", c.path, rec.Code, c.want, rec.Body)
		}
	}
	if rec := authztest.Request(f.h, "PUT", "/app/idor/things/org-a-thing", "", w.ImpersonatingA); rec.Code != 403 {
		t.Errorf("impersonation write: %d, want 403", rec.Code)
	}
}

func TestAuthorizeMatrix(t *testing.T) {
	org, other := uuid.New(), uuid.New()
	me, them := uuid.New(), uuid.New()
	prof := auth.Actor{AccountID: me, Kind: db.RoleProfessor, ActiveOrgID: org}
	student := auth.Actor{AccountID: me, Kind: db.RoleStudent, ActiveOrgID: org}
	admin := auth.Actor{AccountID: me, Kind: db.RolePlatformAdmin}
	noOrg := auth.Actor{AccountID: me, Kind: db.RoleProfessor}
	imp := prof
	imp.ImpersonatorID = uuid.New()

	for _, tc := range []struct {
		name string
		a    auth.Actor
		r    authz.Resource
		act  authz.Action
		want int // 0: allowed
	}{
		{"prof reads own org", prof, authz.Resource{Category: authz.OrgData, OrgID: org}, authz.Read, 0},
		{"prof writes own org", prof, authz.Resource{Category: authz.OrgData, OrgID: org}, authz.Update, 0},
		{"prof other org", prof, authz.Resource{Category: authz.OrgData, OrgID: other}, authz.Read, 404},
		{"prof no active org", noOrg, authz.Resource{Category: authz.OrgData, OrgID: org}, authz.Read, 404},
		{"prof zero org row", noOrg, authz.Resource{Category: authz.OrgData}, authz.Read, 404},
		{"student own org read", student, authz.Resource{Category: authz.OrgData, OrgID: org}, authz.Read, 0},
		{"student other org", student, authz.Resource{Category: authz.OrgData, OrgID: other}, authz.Read, 404},
		{"admin on org data", admin, authz.Resource{Category: authz.OrgData, OrgID: org}, authz.Read, 403},
		{"admin on platform data", admin, authz.Resource{Category: authz.PlatformData}, authz.Update, 0},
		{"prof on platform data", prof, authz.Resource{Category: authz.PlatformData}, authz.Read, 403},
		{"owner reads course", prof, authz.Resource{Category: authz.OwnedData, OwnerID: me}, authz.Read, 0},
		{"other prof's course", prof, authz.Resource{Category: authz.OwnedData, OwnerID: them}, authz.Read, 404},
		{"unowned row", prof, authz.Resource{Category: authz.OwnedData}, authz.Read, 404},
		{"student on course", student, authz.Resource{Category: authz.OwnedData, OwnerID: me}, authz.Read, 403},
		{"admin on course", admin, authz.Resource{Category: authz.OwnedData, OwnerID: me}, authz.Read, 403},
		{"own account", student, authz.Resource{Category: authz.AccountData, AccountID: me}, authz.Update, 0},
		{"other account", student, authz.Resource{Category: authz.AccountData, AccountID: them}, authz.Read, 404},
		{"impersonation reads", imp, authz.Resource{Category: authz.OrgData, OrgID: org}, authz.Read, 0},
		{"impersonation creates", imp, authz.Resource{Category: authz.OrgData, OrgID: org}, authz.Create, 403},
		{"impersonation updates account", imp, authz.Resource{Category: authz.AccountData, AccountID: me}, authz.Update, 403},
		{"impersonation deletes", imp, authz.Resource{Category: authz.OwnedData, OwnerID: me}, authz.Delete, 403},
		{"unknown category", prof, authz.Resource{Category: 99}, authz.Read, 403},
	} {
		err := authz.Authorize(tc.a, tc.r, tc.act)
		got := 0
		if err != nil {
			got = err.(*httpx.Error).Status
		}
		if got != tc.want {
			t.Errorf("%s: %v, want status %d", tc.name, err, tc.want)
		}
	}
}

func TestGuard(t *testing.T) {
	prof := auth.Actor{Kind: db.RoleProfessor}
	imp := auth.Actor{Kind: db.RoleProfessor, ImpersonatorID: uuid.New()}
	admin := auth.Actor{Kind: db.RolePlatformAdmin}
	for _, tc := range []struct {
		name   string
		a      auth.Actor
		acc    authz.Access
		write  bool
		allow  bool
		wantCd string
	}{
		{"prof academic write", prof, authz.Academic, true, false, ""},
		{"admin academic read", admin, authz.Academic, false, false, authz.CodeForbidden},
		{"admin academic write", admin, authz.Academic, true, false, authz.CodeForbidden},
		{"admin platform write", admin, authz.Platform, true, false, ""},
		{"prof platform read", prof, authz.Platform, false, false, authz.CodeForbidden},
		{"impersonation read", imp, authz.Academic, false, false, ""},
		{"impersonation write", imp, authz.Academic, true, false, authz.CodeReadOnlyImpersonation},
		{"impersonation allow-listed write", imp, authz.Self, true, true, ""},
		{"impersonation platform", imp, authz.Platform, false, false, authz.CodeForbidden},
	} {
		err := authz.Guard(tc.a, tc.acc, tc.write, tc.allow)
		got := ""
		if err != nil {
			got = err.(*httpx.Error).Code
		}
		if got != tc.wantCd {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.wantCd)
		}
	}
}

// Every HTTP route must go through authz.Registry, so none can skip the
// access class, the Origin check or the impersonation guard.
func TestNoRoutesOutsideRegistry(t *testing.T) {
	// Any Handle/HandleFunc call except httpx.Handle (the adapter) and reg.Handle (the registry).
	direct := regexp.MustCompile(`\b([A-Za-z_][\w.]*)\.(Handle|HandleFunc)\(`)
	var offenders []string
	err := filepath.WalkDir("../..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return err
		}
		if strings.Contains(filepath.ToSlash(path), "internal/authz/registry.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range direct.FindAllSubmatch(src, -1) {
			if r := string(m[1]); r != "httpx" && r != "reg" {
				offenders = append(offenders, path+": "+string(m[0]))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(offenders) > 0 {
		t.Fatalf("register routes through authz.Registry, not the mux directly: %v", offenders)
	}
}

// A GET route that writes (a "read that writes" the route classification
// missed) is still refused under impersonation: the actor's scope opens a
// READ ONLY transaction, and the refusal is the impersonation 403, not a 500.
func TestReadThatWritesRefusedDuringImpersonation(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	authz.NewRegistry(mux, svc).Handle("GET /app/t/sneaky", authz.Academic, func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		err := db.InTx(r.Context(), api, a.Scope(), func(tx pgx.Tx) error {
			_, err := tx.Exec(r.Context(), `INSERT INTO ws_dedupe (account_id, msg_id) VALUES ($1, $2)`, a.AccountID, uuid.NewString())
			return err
		})
		if err != nil {
			return err
		}
		return ok(w, r)
	})
	w := authztest.NewWorld(t, svc, owner)
	if rec := authztest.Request(mux, "GET", "/app/t/sneaky", "", w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("professor: %d %s", rec.Code, rec.Body)
	}
	rec := authztest.Request(mux, "GET", "/app/t/sneaky", "", w.ImpersonatingA)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), authz.CodeReadOnlyImpersonation) {
		t.Errorf("impersonation: %d %s", rec.Code, rec.Body)
	}
}
