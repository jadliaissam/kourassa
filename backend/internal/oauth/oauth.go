// Package oauth is Kourassa's OAuth 2.1 authorization server for the MCP
// connector (docs/specs/mcp.md "OAuth 2.1 authorization"): the discovery
// documents (RFC 9728, RFC 8414), the authorization endpoint with PKCE and
// the consent API the web's /oauth/consent page calls, the token, dynamic
// registration (RFC 7591) and revocation (RFC 7009) endpoints, Client ID
// Metadata Documents fetched through netguard, the accepted AI providers,
// the professors' grants and the platform admin's switch and limits.
// Authenticate checks a bearer token for the /mcp endpoint.
//
// Tokens and codes are opaque 256-bit values; only their SHA-256 is stored.
// The token tables are platform tables read before any scope exists; a
// lookup then narrows its transaction to the token's account before it
// reads the grant (RLS: the account's own grants).
package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/ai/netguard"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// The two scopes (docs/specs/mcp.md "Scopes").
const (
	ScopeRead  = "kourassa.read"
	ScopeWrite = "kourassa.write"
)

// AllScopes is scopes_supported, in this order.
var AllScopes = []string{ScopeRead, ScopeWrite}

// Lifetimes.
const (
	AuthRequestTTL  = 10 * time.Minute
	CodeTTL         = 60 * time.Second
	AccessTTL       = time.Hour
	RefreshIdle     = 30 * 24 * time.Hour
	RefreshAbsolute = 90 * 24 * time.Hour
	// ConsentMaxAge: a session whose last sign-in or re-authentication is
	// older cannot consent (reauth_required).
	ConsentMaxAge = 12 * time.Hour
	// grantTouchEvery bounds the writes of grants' last_used_at.
	grantTouchEvery = time.Minute
)

// Client ID Metadata Documents: https only, at most 5 KB, 3 s, cached 24 h.
const (
	cimdMaxBytes = 5 << 10
	cimdTimeout  = 3 * time.Second
	cimdCacheTTL = 24 * time.Hour
	// cimdStaleTTL is how long a cached document serves when its host
	// cannot be reached.
	cimdStaleTTL = 7 * 24 * time.Hour
	// cimdRetryAfter is how long a stale copy serves without trying its
	// host again after a failed fetch.
	cimdRetryAfter = 10 * time.Minute
)

// endpointLimit is a public endpoint's limits (docs/specs/rate-limits.md):
// a sliding window per client IP (layer 4) and a per-process ceiling of the
// endpoint (nil: none).
type endpointLimit struct {
	perIP  *auth.Limiter
	global *httpx.Gate
}

// allow admits one request from key: the IP's window first (429), then the
// endpoint's ceiling (503), both rate_limited with Retry-After.
func (l endpointLimit) allow(key string) error {
	if ok, retry := l.perIP.Allow(key); !ok {
		return httpx.RateLimited(retry)
	}
	release, err := l.global.Enter()
	if err != nil {
		return err
	}
	release()
	return nil
}

type limits struct {
	authorize, token, revoke, register endpointLimit
}

// orDefault is v, or def when v is not positive (a zero Config in tests).
func orDefault(v, def int) int {
	if v <= 0 {
		return def
	}
	return v
}

// newLimits builds the endpoints' limits from cfg (defaults for unset
// values). A ceiling's burst is five seconds' worth of its rate.
func newLimits(cfg config.Config) limits {
	d := config.Default()
	gate := func(perSec, def int) *httpx.Gate {
		r := orDefault(perSec, def)
		return httpx.NewGate(r, 5*r, 0)
	}
	return limits{
		authorize: endpointLimit{perIP: auth.NewLimiter(orDefault(cfg.OAuthAuthorizePerIPMin, d.OAuthAuthorizePerIPMin), time.Minute)},
		token: endpointLimit{perIP: auth.NewLimiter(orDefault(cfg.OAuthTokenPerIPMin, d.OAuthTokenPerIPMin), time.Minute),
			global: gate(cfg.OAuthTokenGlobalPerSec, d.OAuthTokenGlobalPerSec)},
		revoke: endpointLimit{perIP: auth.NewLimiter(orDefault(cfg.OAuthRevokePerIPMin, d.OAuthRevokePerIPMin), time.Minute),
			global: gate(cfg.OAuthRevokeGlobalPerSec, d.OAuthRevokeGlobalPerSec)},
		register: endpointLimit{perIP: auth.NewLimiter(orDefault(cfg.OAuthRegisterPerIPHour, d.OAuthRegisterPerIPHour), time.Hour),
			global: gate(cfg.OAuthRegisterGlobalPerSec, d.OAuthRegisterGlobalPerSec)},
	}
}

// Paths.
const (
	PathProtectedResource    = "/.well-known/oauth-protected-resource"
	PathAuthorizationServer  = "/.well-known/oauth-authorization-server"
	PathAuthorize            = "/oauth/authorize"
	PathToken                = "/oauth/token"
	PathRegister             = "/oauth/register"
	PathRevoke               = "/oauth/revoke"
	PathConsent              = "/oauth/consent"
	PathMCP                  = "/mcp"
	pathProtectedResourceMCP = PathProtectedResource + PathMCP
)

// Service serves the authorization server on the request pool.
type Service struct {
	pool         *pgxpool.Pool
	issuer       string
	resource     string
	resourceTwin string // the resource under the www / bare twin host
	trustProxy   bool
	cimdFailed   sync.Map // CIMD client_id -> time of its last unreachable fetch
	fetch        *http.Client
	now          func() time.Time
	limits       limits
}

// New returns the service for cfg: the issuer is PUBLIC_BASE_URL and the
// protected resource its /mcp. Client ID Metadata Documents are fetched
// through netguard (public addresses only, https only).
func New(cfg config.Config, pool *pgxpool.Pool) *Service {
	issuer := strings.TrimRight(cfg.PublicBaseURL, "/")
	return &Service{
		pool: pool, issuer: issuer, resource: issuer + PathMCP, resourceTwin: twinHost(issuer) + PathMCP, trustProxy: cfg.TrustProxyHeaders,
		fetch:  netguard.New(netguard.Options{Timeout: cimdTimeout}),
		now:    time.Now,
		limits: newLimits(cfg),
	}
}

// twinHost returns an https base URL under its www twin (www.x.y for x.y,
// x.y for www.x.y), or the URL itself for anything but a plain https
// two-label host name (a subdomain such as staging.x.y gets no twin).
func twinHost(base string) string {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Path != "" || u.Port() != "" {
		return base
	}
	bare, www := strings.CutPrefix(u.Host, "www.")
	if strings.Count(bare, ".") != 1 || strings.HasPrefix(bare, ".") || strings.HasSuffix(bare, ".") {
		return base
	}
	if www {
		u.Host = bare
	} else {
		u.Host = "www." + bare
	}
	return u.String()
}

// WithFetcher replaces the client that fetches Client ID Metadata Documents
// (tests: a netguard client allowed to reach a local TLS server).
func (s *Service) WithFetcher(c *http.Client) *Service {
	s.fetch = c
	return s
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

// Issuer is the authorization server's issuer identifier.
func (s *Service) Issuer() string { return s.issuer }

// Resource is the protected resource (the MCP endpoint's URL).
func (s *Service) Resource() string { return s.resource }

// ResourceMetadataURL is the protected resource metadata of /mcp
// (RFC 9728 path form), named in the 401 challenge.
func (s *Service) ResourceMetadataURL() string { return s.issuer + pathProtectedResourceMCP }

// Routes registers the routes. The discovery documents and the OAuth
// endpoints are public (they sit at the site root, beside the SPA's
// /oauth/consent page), the documents and the token, registration and
// revocation endpoints cross-origin; the consent API is any signed-in account (a student
// or an admin gets a 403 the page can show); the grants are the professor's;
// the providers, settings and limits are the platform admin's.
func (s *Service) Routes(reg *authz.Registry) {
	// Browser-based MCP clients call the discovery documents and the token,
	// registration and revocation endpoints from their own origin: CORS for
	// any origin, no credentials, no cookie read (authz.CrossOrigin). The
	// authorization endpoint is a top-level navigation and keeps no CORS.
	cors := authz.CrossOrigin()
	reg.Handle("GET "+PathProtectedResource, authz.Public, s.protectedResource, cors)
	reg.Handle("GET "+pathProtectedResourceMCP, authz.Public, s.protectedResource, cors)
	reg.Handle("GET "+PathAuthorizationServer, authz.Public, s.authorizationServer, cors)
	reg.Handle("GET "+PathAuthorize, authz.Public, s.authorize)
	reg.Handle("POST "+PathToken, authz.Public, s.token, cors)
	reg.Handle("POST "+PathRegister, authz.Public, s.register, cors)
	reg.Handle("POST "+PathRevoke, authz.Public, s.revoke, cors)

	reg.Handle("GET /app/oauth/requests/{id}", authz.Self, s.consentGet)
	reg.Handle("POST /app/oauth/requests/{id}/approve", authz.Self, s.consentApprove)
	reg.Handle("POST /app/oauth/requests/{id}/deny", authz.Self, s.consentDeny)

	reg.Handle("GET /app/mcp/grants", authz.Professor, s.listGrants)
	reg.Handle("DELETE /app/mcp/grants/{id}", authz.Professor, s.revokeGrant)

	reg.Handle("GET /app/admin/mcp/providers", authz.Platform, s.listProviders)
	reg.Handle("POST /app/admin/mcp/providers", authz.Platform, s.createProvider)
	reg.Handle("PUT /app/admin/mcp/providers/{id}", authz.Platform, s.updateProvider)
	reg.Handle("DELETE /app/admin/mcp/providers/{id}", authz.Platform, s.deleteProvider)
	reg.Handle("GET /app/admin/mcp/settings", authz.Platform, s.getSettings)
	reg.Handle("PUT /app/admin/mcp/settings", authz.Platform, s.putSettings)
	reg.Handle("GET /app/admin/professors/{id}/mcp-limits", authz.Platform, s.getLimits)
	reg.Handle("PUT /app/admin/professors/{id}/mcp-limits", authz.Platform, s.putLimits)
	reg.Handle("DELETE /app/admin/professors/{id}/mcp-limits", authz.Platform, s.deleteLimits)
}

// newSecret is a 256-bit random value, base64url without padding, with a
// prefix that tells what it is in a leaked log; hashSecret is its SHA-256.
func newSecret(prefix string) (string, []byte, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	v := prefix + base64.RawURLEncoding.EncodeToString(b)
	return v, hashSecret(v), nil
}

func hashSecret(v string) []byte {
	h := sha256.Sum256([]byte(v))
	return h[:]
}

// narrow scopes tx to a professor's account (app.account_id, app.role) after
// a lookup by token or code hash under the empty scope, like the session
// lookup does: the grant is then visible through its RLS policy.
func narrow(ctx context.Context, tx pgx.Tx, account uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT set_config('app.account_id', $1, true), set_config('app.role', $2, true)`,
		account.String(), db.RoleProfessor)
	return err
}

// normalizeScopes returns the scopes of a space-separated scope parameter in
// the canonical order, write implying read; ok is false for an unknown or
// empty value.
func normalizeScopes(fields []string) ([]string, bool) {
	var read, write bool
	for _, f := range fields {
		switch f {
		case ScopeRead:
			read = true
		case ScopeWrite:
			write = true
		default:
			return nil, false
		}
	}
	switch {
	case write:
		return []string{ScopeRead, ScopeWrite}, true
	case read:
		return []string{ScopeRead}, true
	}
	return nil, false
}

// subset reports whether every scope of a is in b.
func subset(a, b []string) bool {
	for _, x := range a {
		if !slices.Contains(b, x) {
			return false
		}
	}
	return true
}

// writeAudit writes a platform audit row (org_id NULL) done by actor; meta
// holds ids and codes only. target may be nil.
func writeAudit(ctx context.Context, q *dbq.Queries, actor *uuid.UUID, action, targetType string, target *uuid.UUID, meta map[string]any) error {
	if meta == nil {
		meta = map[string]any{}
	}
	b, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	var tt *string
	if target != nil {
		tt = &targetType
	}
	return q.InsertAudit(ctx, dbq.InsertAuditParams{ID: db.NewID(), ActorID: actor, Action: action, TargetType: tt, TargetID: target, Meta: b})
}

// clientKey is the per-IP limiter key of r.
func (s *Service) clientKey(r *http.Request) string {
	ip, _ := auth.ClientIP(r, s.trustProxy)
	return auth.LimitKey(ip)
}

// Housekeeping (sweeper task mcp.prune): PruneEvery is its interval,
// pruneBatch bounds each kind of row per statement, pruneRounds one run.
const (
	PruneEvery  = time.Hour
	pruneBatch  = 2000
	pruneRounds = 20
)

// Prune deletes the stale rows of the authorization server and the MCP
// tables in bounded batches, each its own transaction (app_prune_mcp:
// expired authorization requests, codes an hour past their expiry, tokens
// past their absolute limit, sessions idle 24 h, quota counters older than 2
// days, grants revoked 13 months ago, DCR clients with no grant 30 days
// after registration, cached CIMD documents unused for 30 days with no
// grant).
func (s *Service) Prune(ctx context.Context) error {
	total := 0
	for range pruneRounds {
		var n int32
		if err := db.InTx(ctx, s.pool, db.Scope{}, func(tx pgx.Tx) (err error) {
			n, err = dbq.New(tx).PruneMcp(ctx, pruneBatch)
			return err
		}); err != nil {
			return err
		}
		total += int(n)
		if n == 0 {
			break
		}
	}
	if total > 0 {
		slog.InfoContext(ctx, "oauth: pruned stale rows", "count", total)
	}
	return nil
}
