// Package authztest is the isolation harness: two tenants, an admin and ready
// sessions for each, plus checks every route (CheckRegistry) and every
// id-addressed endpoint (RunIDOR) must pass. Test support only; it is never
// linked into the server.
package authztest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// World is a database with two tenants A and B and a session cookie for each
// kind of caller. Rows are seeded as the owner (RLS bypassed).
type World struct {
	A, B      testdb.Tenant // each: an org and a professor who is its member
	Admin     dbq.Account
	StudentA  dbq.Account // a student of A's org
	AdminC    *http.Cookie
	ProfA     *http.Cookie
	ProfB     *http.Cookie
	StudentAC *http.Cookie
	// ImpersonatingA is an admin impersonating A's professor: the acting
	// account is the professor, the session is read-only.
	ImpersonatingA *http.Cookie

	owner *pgxpool.Pool
}

const impersonationToken = "impersonation-session-token-for-tests"

// EnsureImpersonation (re)creates the ImpersonatingA session: a route that
// signs the admin's other sessions out ends it too.
func (w *World) EnsureImpersonation(t testing.TB) {
	t.Helper()
	_, err := w.owner.Exec(context.Background(), `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id, impersonator_id, impersonation_reason)
		VALUES ($1, $2, sha256($3::bytea), now() + interval '1 hour', $4, $5, 'test') ON CONFLICT (token_hash) DO NOTHING`,
		db.NewID(), w.A.Professor.ID, impersonationToken, w.A.Org.ID, w.Admin.ID)
	if err != nil {
		t.Fatal(err)
	}
}

func cookie(token string) *http.Cookie { return &http.Cookie{Name: auth.CookieName, Value: token} }

// NewWorld seeds the tenants and opens a session for each caller through svc.
func NewWorld(t *testing.T, svc *auth.Service, owner *pgxpool.Pool) *World {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(owner)
	w := &World{A: testdb.NewTenant(t, owner, "world-a"), B: testdb.NewTenant(t, owner, "world-b"), owner: owner}
	var err error
	if w.Admin, err = q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RolePlatformAdmin, Email: "admin@world.test", DisplayName: "Admin"}); err != nil {
		t.Fatal(err)
	}
	if w.StudentA, err = q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &w.A.Org.ID, Email: "student@world-a.test", DisplayName: "Student A"}); err != nil {
		t.Fatal(err)
	}
	start := func(a dbq.Account) *http.Cookie {
		sess, _, err := svc.StartSession(ctx, a, auth.Client{})
		if err != nil {
			t.Fatal(err)
		}
		return cookie(sess.Token)
	}
	w.AdminC, w.ProfA, w.ProfB, w.StudentAC = start(w.Admin), start(w.A.Professor), start(w.B.Professor), start(w.StudentA)

	w.EnsureImpersonation(t)
	w.ImpersonatingA = cookie(impersonationToken)
	return w
}

var pathParam = regexp.MustCompile(`\{[^}]*\}`)

// Request sends method path with body (JSON when non-empty) and the cookie to h.
func Request(h http.Handler, method, path, body string, c *http.Cookie, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = "192.0.2.1:1234"
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if c != nil {
		r.AddCookie(c)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func code(rec *httptest.ResponseRecorder) string {
	s := rec.Body.String()
	i := strings.Index(s, `"code":"`)
	if i < 0 {
		return ""
	}
	s = s[i+len(`"code":"`):]
	return s[:strings.IndexByte(s, '"')]
}

// CheckRegistry exercises every non-public route in routes against h with each
// kind of caller and fails on any deviation from the access rules:
//   - no session: 401;
//   - a kind the Access class does not permit (so the platform admin on every
//     Academic route): 403 "forbidden", before the handler runs;
//   - a permitted kind: neither 401 nor 403 "forbidden";
//   - a mutating route under read-only impersonation, unless allow-listed:
//     403 "read_only_impersonation"; reads and allow-listed routes pass;
//   - a mutating route with a foreign Origin: 403 "bad_origin".
//
// It returns how many routes it checked, so a caller can assert it was not
// vacuous.
func CheckRegistry(t *testing.T, h http.Handler, w *World, routes []authz.Route) (checked int) {
	t.Helper()
	callers := []struct {
		kind string
		c    *http.Cookie
	}{{db.RolePlatformAdmin, w.AdminC}, {db.RoleProfessor, w.ProfA}, {db.RoleStudent, w.StudentAC}}
	for _, rt := range routes {
		if rt.Access == authz.Public {
			continue
		}
		checked++
		path := pathParam.ReplaceAllString(rt.Path, uuid.NewString())
		name := rt.Pattern() + " [" + rt.Access.String() + "]"
		fail := func(who string, rec *httptest.ResponseRecorder, want string) {
			t.Errorf("%s as %s: HTTP %d %q, want %s", name, who, rec.Code, rec.Body.String(), want)
		}

		if rec := Request(h, rt.Method, path, "", nil); rec.Code != http.StatusUnauthorized {
			fail("anonymous", rec, "401")
		}
		for _, c := range callers {
			rec := Request(h, rt.Method, path, "", c.c)
			if !rt.Access.Permits(c.kind) {
				if rec.Code != http.StatusForbidden || code(rec) != authz.CodeForbidden {
					fail(c.kind, rec, "403 forbidden")
				}
			} else if rec.Code == http.StatusUnauthorized || (rec.Code == http.StatusForbidden && code(rec) == authz.CodeForbidden) {
				fail(c.kind, rec, "access granted")
			}
		}
		// Impersonating A's professor: a professor-kind caller, read-only.
		w.EnsureImpersonation(t)
		rec := Request(h, rt.Method, path, "", w.ImpersonatingA)
		switch {
		case !rt.Access.Permits(db.RoleProfessor):
			if rec.Code != http.StatusForbidden {
				fail("impersonating professor", rec, "403")
			}
		case rt.Mutates && !rt.ImpersonationWrite:
			if rec.Code != http.StatusForbidden || code(rec) != authz.CodeReadOnlyImpersonation {
				fail("impersonating professor", rec, "403 read_only_impersonation")
			}
		default:
			if rec.Code == http.StatusForbidden || rec.Code == http.StatusUnauthorized {
				fail("impersonating professor", rec, "allowed (read or allow-listed)")
			}
		}
		if rt.Mutates {
			for _, c := range callers {
				if rt.Access.Permits(c.kind) {
					rec := Request(h, rt.Method, path, "", c.c, "Origin", "https://evil.example")
					if rec.Code != http.StatusForbidden || code(rec) != "bad_origin" {
						fail(c.kind+" with a foreign Origin", rec, "403 bad_origin")
					}
					break
				}
			}
		}
	}
	return checked
}

// IDORCase is one endpoint addressed by an id the caller does not own.
type IDORCase struct {
	Name   string
	Method string
	Path   string // contains the victim's id
	Body   string
	// Leak is a string from the victim's data that must never appear in the
	// response, whatever the status.
	Leak string
}

// RunIDOR sends each case as attacker and requires 403 or 404 without leaking
// the victim's data. A 404 (not 403) on another tenant's id is what
// authz.Authorize returns, so an id is not confirmed to exist.
func RunIDOR(t *testing.T, h http.Handler, attacker *http.Cookie, cases []IDORCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			rec := Request(h, c.Method, c.Path, c.Body, attacker)
			if rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
				t.Errorf("%s %s: HTTP %d %q, want 403 or 404", c.Method, c.Path, rec.Code, rec.Body.String())
			}
			if c.Leak != "" && strings.Contains(rec.Body.String(), c.Leak) {
				t.Errorf("%s %s: response leaks %q: %s", c.Method, c.Path, c.Leak, rec.Body.String())
			}
		})
	}
}

// RequestIn is Request with the web's language cookie (kourassa-locale) set
// to locale next to the session cookie c (docs/plans/NAMES.md decision 5).
func RequestIn(h http.Handler, locale, method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = "192.0.2.1:1234"
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if c != nil {
		r.AddCookie(c)
	}
	r.AddCookie(&http.Cookie{Name: "kourassa-locale", Value: locale})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

// SetArabicName gives the account the Arabic-script name ar.
func SetArabicName(t testing.TB, owner *pgxpool.Pool, account uuid.UUID, ar string) {
	t.Helper()
	if _, err := owner.Exec(context.Background(), `UPDATE accounts SET display_name_ar = $2 WHERE id = $1`, account, ar); err != nil {
		t.Fatal(err)
	}
}

// ByShownName is names in the order a list sorts its shown names
// (lower(..) in the database's collation).
func ByShownName(t testing.TB, owner *pgxpool.Pool, names []string) []string {
	t.Helper()
	rows, err := owner.Query(context.Background(), `SELECT x FROM unnest($1::text[]) x ORDER BY lower(x)`, names)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}
