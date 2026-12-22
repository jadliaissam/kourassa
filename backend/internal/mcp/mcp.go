// Package mcp is Kourassa's remote MCP server (docs/specs/mcp.md): one
// endpoint, POST /mcp (Streamable HTTP, JSON-RPC 2.0, JSON answers), for
// clients of protocol 2026-07-28 (stateless, server/discover, the version in
// each request's _meta) and of 2025-11-25 and 2025-06-18 (initialize and an
// Mcp-Session-Id kept in mcp_sessions). Every request carries an OAuth
// bearer token of internal/oauth; each call runs as the professor of the
// grant, in the grant's org, through the very handlers of the web app's
// routes (authz.Registry.Invoke), so authorization, RLS, validation and
// audit are the web app's. The phase 1 tools only read; the exports return a
// short-lived link. The phase 2 write tools (writes.go) run only their
// declared mutating routes, and the destructive ones, those that reach
// students and large writes are confirmed by the professor first
// (confirm.go). Each professor's calls are counted in Postgres against the
// admin's limits (limits.go).
package mcp

import (
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/oauth"
)

// Paths of the endpoint and of the exports' downloads.
const (
	PathMCP   = "/mcp"
	PathFiles = "/mcp/files/"
)

// Protocol versions served: the stateless revision first, then the
// session-based ones.
const (
	VersionModern = "2026-07-28"
	VersionLegacy = "2025-11-25"
	version0618   = "2025-06-18"
)

// SupportedVersions lists every version the endpoint answers.
var SupportedVersions = []string{VersionModern, VersionLegacy, version0618}

const (
	// maxBody caps a request's body (the edge caps it at 8 MB too): room for
	// a course file of 5 MB sent in a call, base64-encoded (MCP-T09).
	maxBody = 8 << 20
	// ProtocolPerMinute is the fixed ceiling of requests of any method per
	// professor and minute ("A flood at the protocol level", 429).
	ProtocolPerMinute = 120
	// FileTTL is how long an export's link answers.
	FileTTL = 10 * time.Minute
	// MaxExportBytes caps an export (too_large beyond).
	MaxExportBytes = 10 << 20
	// listTTL is the caching hint of the lists (ttlMs).
	listTTL = 5 * time.Minute
	// pageSize is the page of resources/list and prompts/list.
	pageSize = 50
	// toolsPageSize is the page of tools/list: every tool on one page (the
	// catalog has fewer), as some clients read only the first page.
	toolsPageSize = 200
	// maxSessionsPerGrant: a grant keeps its newest sessions only.
	maxSessionsPerGrant = 20
	// MaxLimit bounds every list tool's page.
	MaxLimit   = 100
	serverName = "kourassa"
)

// Service serves /mcp.
type Service struct {
	pool    *pgxpool.Pool
	oauth   *oauth.Service
	authn   *auth.Service
	reg     *authz.Registry
	base    string
	version string
	tools   []*Tool
	byName  map[string]*Tool
	now     func() time.Time
	// syncLimit, taskRunLimit: how long a task-capable tool runs within a
	// request, and as a task; taskWait and aiPoll: how often tasks/result
	// and questions_generate look again; taskDefer: how long a task waits
	// behind the professor's running ones (tests shorten them).
	syncLimit, taskRunLimit, taskWait, aiPoll, taskDefer time.Duration
	// waits counts each grant's tasks/result calls waiting now.
	waitMu sync.Mutex
	waits  map[uuid.UUID]int
	// hook, when set (tests), runs at named points of a task's run.
	hook func(point string)
}

// at runs the test hook at point (no-op in production).
func (s *Service) at(point string) {
	if s.hook != nil {
		s.hook(point)
	}
}

// New returns the MCP server: tokens are checked by oa, the professor's
// actor is built by authn, links point to PUBLIC_BASE_URL.
func New(cfg config.Config, pool *pgxpool.Pool, authn *auth.Service, oa *oauth.Service) *Service {
	s := &Service{pool: pool, oauth: oa, authn: authn, base: strings.TrimRight(cfg.PublicBaseURL, "/"), version: cfg.Revision, now: time.Now,
		syncLimit: syncLimit, taskRunLimit: TaskRunLimit, taskWait: time.Second, aiPoll: time.Second, taskDefer: taskDeferDelay,
		waits: map[uuid.UUID]int{}}
	s.tools = append(append(append(append(append(append(catalog(), writeCatalog()...), teachingWrites()...), commsWrites()...), taskWrites()...), examTools()...), presentationTools()...)
	s.tools = append(s.tools, courseWrites()...)
	if len(s.tools) > toolsPageSize {
		panic("mcp: more tools than one tools/list page")
	}
	s.byName = map[string]*Tool{}
	for _, t := range s.tools {
		if err := t.check(); err != nil {
			panic(err)
		}
		s.byName[t.Name] = t
	}
	return s
}

// Tools lists the tools (tests and docs).
func (s *Service) Tools() []*Tool { return append([]*Tool(nil), s.tools...) }

// Routes registers the endpoint on reg, which it also uses to reach the
// web app's route handlers: register it after every other service. The
// routes are public in the registry's sense (no cookie session) and
// cross-origin (bearer only, cookies dropped); the handler authenticates
// every request with its bearer token.
func (s *Service) Routes(reg *authz.Registry) {
	s.reg = reg
	cors := authz.CrossOrigin("Mcp-Session-Id", "MCP-Protocol-Version", "Mcp-Method", "Mcp-Name", "Last-Event-ID")
	reg.Handle("POST "+PathMCP, authz.Public, s.post, cors)
	reg.Handle("GET "+PathMCP, authz.Public, s.get, cors)
	reg.Handle("DELETE "+PathMCP, authz.Public, s.del, cors)
	reg.Handle("GET "+PathFiles+"{token}", authz.Public, s.download, cors)
	s.adminRoutes(reg)
}
