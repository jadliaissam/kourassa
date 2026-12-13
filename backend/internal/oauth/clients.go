package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/ai/netguard"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Limits of a client's metadata (registration and CIMD alike).
const (
	maxRedirectURIs   = 10
	maxRedirectURILen = 2000
	maxClientNameLen  = 200
	maxClientIDLen    = 512
	maxRegisterBody   = 16 << 10
)

// Match kinds of mcp_provider_matches.
const (
	MatchCIMDHost     = "cimd_host"
	MatchRedirectHost = "redirect_host"
)

// errClient is a client that cannot be used: unknown, or a metadata
// document that cannot be fetched or is not valid. The authorization
// endpoint never redirects on it.
var errClient = errors.New("oauth: invalid client")

// errCIMDUnreachable marks a document that could not be fetched (network,
// timeout, a status other than 200), as against one that is not valid.
var errCIMDUnreachable = errors.New("oauth: client metadata document unreachable")

// isCIMD reports whether a client_id names a Client ID Metadata Document.
func isCIMD(clientID string) bool { return strings.HasPrefix(clientID, "https://") }

// cimdURL checks a CIMD client_id: https, a host, a path other than "/", no
// user info, query, fragment or dot segment, at most 512 characters.
func cimdURL(clientID string) (*url.URL, error) {
	if len(clientID) > maxClientIDLen {
		return nil, errClient
	}
	u, err := url.Parse(clientID)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery ||
		u.Fragment != "" || strings.Contains(clientID, "#") || u.Path == "" || u.Path == "/" || u.Opaque != "" {
		return nil, errClient
	}
	for seg := range strings.SplitSeq(u.Path, "/") {
		if seg == "." || seg == ".." {
			return nil, errClient
		}
	}
	return u, nil
}

// loopbackHost is the canonical loopback name of host ("localhost",
// "127.0.0.1" or "::1"), "" when host is not a loopback host.
func loopbackHost(host string) string {
	h := strings.TrimSuffix(strings.ToLower(host), ".")
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return "localhost"
	}
	a, err := netip.ParseAddr(h)
	if err != nil || a.Zone() != "" || !a.Unmap().IsLoopback() {
		return ""
	}
	if a.Unmap().Is4() {
		return "127.0.0.1"
	}
	return "::1"
}

// checkRedirectURI parses a redirect URI a client declares: https (no user
// info, no fragment), or http to a loopback host (native clients, any
// port). native reports the latter.
func checkRedirectURI(raw string) (u *url.URL, native bool, err error) {
	bad := fmt.Errorf("redirect URI %q is not allowed", raw)
	if raw == "" || len(raw) > maxRedirectURILen || strings.Contains(raw, "#") {
		return nil, false, bad
	}
	u, err = url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return nil, false, bad
	}
	switch u.Scheme {
	case "https":
		return u, loopbackHost(u.Hostname()) != "", nil
	case "http":
		if loopbackHost(u.Hostname()) != "" {
			return u, true, nil
		}
	}
	return nil, false, bad
}

// redirectMatches reports whether the requested redirect URI is one the
// client registered: exact string match, except that a loopback http URI
// may use any port (OAuth 2.1, native clients).
func redirectMatches(registered []string, requested string) bool {
	if slices.Contains(registered, requested) {
		return true
	}
	ru, err := url.Parse(requested)
	if err != nil || ru.Scheme != "http" || loopbackHost(ru.Hostname()) == "" {
		return false
	}
	for _, r := range registered {
		u, err := url.Parse(r)
		if err != nil || u.Scheme != "http" || loopbackHost(u.Hostname()) == "" {
			continue
		}
		if strings.EqualFold(u.Hostname(), ru.Hostname()) && u.EscapedPath() == ru.EscapedPath() && u.RawQuery == ru.RawQuery {
			return true
		}
	}
	return false
}

// matchKey is the provider match for a client using redirect: a loopback
// redirect is a local tool whatever the client; else a CIMD client by its
// document's host (cimdHost), a DCR client by its redirect's host.
func matchKey(kind, cimdHost string, redirect *url.URL) (matchKind, value string) {
	if lb := loopbackHost(redirect.Hostname()); lb != "" {
		return MatchRedirectHost, lb
	}
	if kind == "cimd" {
		return MatchCIMDHost, cimdHost
	}
	return MatchRedirectHost, strings.ToLower(redirect.Hostname())
}

// cimdHostOf is the lower-case host of a CIMD client's document URL, "" for
// a DCR client.
func cimdHostOf(c dbq.OauthClient) string {
	if c.Kind != "cimd" {
		return ""
	}
	u, err := url.Parse(c.ClientID)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// findProvider is the provider of a match, ok false when no provider has it.
func findProvider(ctx context.Context, q *dbq.Queries, kind, value string) (p dbq.McpProvider, ok bool, err error) {
	p, err = q.FindMcpProviderByMatch(ctx, dbq.FindMcpProviderByMatchParams{MatchKind: kind, MatchValue: value})
	if errors.Is(err, pgx.ErrNoRows) {
		return p, false, nil
	}
	return p, err == nil, err
}

// clientMeta is the part of a client's metadata Kourassa reads, from a
// registration request or a Client ID Metadata Document.
type clientMeta struct {
	ClientID                string   `json:"client_id,omitempty"`
	ClientSecret            *string  `json:"client_secret,omitempty"`
	ClientName              string   `json:"client_name,omitempty"`
	RedirectURIs            []string `json:"redirect_uris"`
	GrantTypes              []string `json:"grant_types,omitempty"`
	ResponseTypes           []string `json:"response_types,omitempty"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method,omitempty"`
	// TokenEndpointAuthMethods lists every method the client can use
	// (ChatGPT's document: none and private_key_jwt, with the latter as its
	// legacy singular preference).
	TokenEndpointAuthMethods []string `json:"token_endpoint_auth_methods_supported,omitempty"`
	ApplicationType          string   `json:"application_type,omitempty"`
	Scope                    string   `json:"scope,omitempty"`
	LogoURI                  string   `json:"logo_uri,omitempty"`
	ClientURI                string   `json:"client_uri,omitempty"`
	SoftwareID               string   `json:"software_id,omitempty"`
	SoftwareVersion          string   `json:"software_version,omitempty"`
}

// checked is a client's metadata after validation.
type checked struct {
	name, appType, authMethod string
	redirects                 []string
	urls                      []*url.URL
	stored                    []byte // metadata jsonb: display fields only
}

// check validates m: 1 to 10 redirect URIs (https, or loopback http for a
// native client), code and the two grant types only, a supported auth
// method. application_type defaults to native when every redirect is a
// loopback one, else web; a web client may not use loopback http.
func (m clientMeta) check(allowSecret bool) (checked, string, error) {
	var c checked
	fail := func(code, msg string) (checked, string, error) { return checked{}, code, errors.New(msg) }
	if len(m.RedirectURIs) == 0 || len(m.RedirectURIs) > maxRedirectURIs {
		return fail("invalid_redirect_uri", "between 1 and 10 redirect_uris are required")
	}
	allNative, anyHTTP := true, false
	for _, raw := range m.RedirectURIs {
		u, native, err := checkRedirectURI(raw)
		if err != nil {
			return fail("invalid_redirect_uri", err.Error())
		}
		allNative = allNative && native
		anyHTTP = anyHTTP || u.Scheme == "http"
		c.urls = append(c.urls, u)
	}
	c.redirects = slices.Clone(m.RedirectURIs)
	// Grant types Kourassa does not offer (Claude's document also lists
	// jwt-bearer) are ignored, never granted: the token endpoint answers
	// authorization_code and refresh_token only. The client must use the
	// code flow.
	if len(m.GrantTypes) > 0 && !slices.Contains(m.GrantTypes, "authorization_code") {
		return fail("invalid_client_metadata", "the authorization_code grant type is required")
	}
	for _, rt := range m.ResponseTypes {
		if rt != "code" {
			return fail("invalid_client_metadata", "only the code response type is supported")
		}
	}
	method := m.TokenEndpointAuthMethod
	if method != "" && method != "none" && method != "client_secret_post" && slices.Contains(m.TokenEndpointAuthMethods, "none") {
		method = "none" // a method Kourassa does not offer, but the client can also be public
	}
	switch method {
	case "", "none":
		c.authMethod = "none"
	case "client_secret_post":
		if !allowSecret {
			return fail("invalid_client_metadata", "this client must be public (token_endpoint_auth_method none)")
		}
		c.authMethod = "client_secret_post"
	default:
		return fail("invalid_client_metadata", "token_endpoint_auth_method must be none or client_secret_post")
	}
	switch m.ApplicationType {
	case "":
		c.appType = "web"
		if allNative {
			c.appType = "native"
		}
	case "web", "native":
		c.appType = m.ApplicationType
	default:
		return fail("invalid_client_metadata", "application_type must be web or native")
	}
	if c.appType == "web" && anyHTTP {
		return fail("invalid_redirect_uri", "a web client must use https redirect URIs")
	}
	if m.Scope != "" {
		if _, ok := normalizeScopes(strings.Fields(m.Scope)); !ok {
			return fail("invalid_client_metadata", "unknown scope")
		}
	}
	c.name = strings.TrimSpace(m.ClientName)
	if len(c.name) > maxClientNameLen || strings.ContainsFunc(c.name, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return fail("invalid_client_metadata", "client_name is too long or holds control characters")
	}
	display := map[string]string{}
	for k, v := range map[string]string{"logo_uri": m.LogoURI, "client_uri": m.ClientURI, "software_id": m.SoftwareID, "software_version": m.SoftwareVersion} {
		if v == "" {
			continue
		}
		if len(v) > maxRedirectURILen {
			return fail("invalid_client_metadata", k+" is too long")
		}
		if (k == "logo_uri" || k == "client_uri") && !strings.HasPrefix(v, "https://") {
			continue // never shown
		}
		display[k] = v
	}
	var err error
	if c.stored, err = json.Marshal(display); err != nil {
		return checked{}, "", err
	}
	return c, "", nil
}

// providerFor is the one provider every redirect URI of a client matches
// (cimdHost: the CIMD document's host, "" for DCR), ok false when they
// match none or several.
func providerFor(ctx context.Context, q *dbq.Queries, kind string, cimdHost string, urls []*url.URL) (p dbq.McpProvider, ok bool, err error) {
	for i, u := range urls {
		k, v := matchKey(kind, cimdHost, u)
		got, found, err := findProvider(ctx, q, k, v)
		if err != nil || !found {
			return p, false, err
		}
		if i > 0 && got.ID != p.ID {
			return p, false, nil
		}
		p = got
	}
	return p, len(urls) > 0, nil
}

// resolveClient loads client_id: a DCR row, or a CIMD document from its
// cache (24 h) or fetched now through netguard. When the document's host
// cannot be reached (see unreachableStatus), a cached copy fetched within
// cimdStaleTTL serves instead, and the host is not tried again for that
// client for cimdRetryAfter. errClient for an unknown
// DCR client or a document that cannot be used. A CIMD client_id whose host
// is not the cimd_host of an enabled provider is refused first: nothing is
// fetched and nothing is cached for it (a loopback redirect and "Local
// tools" do not make any host acceptable).
func (s *Service) resolveClient(ctx context.Context, clientID string) (dbq.OauthClient, error) {
	var c dbq.OauthClient
	cimd := isCIMD(clientID)
	var host string
	if cimd {
		u, err := cimdURL(clientID)
		if err != nil {
			return c, err
		}
		host = strings.ToLower(u.Hostname())
	}
	err := db.InTx(ctx, s.pool, db.Scope{}, func(tx pgx.Tx) (err error) {
		q := dbq.New(tx)
		if cimd {
			p, found, err := findProvider(ctx, q, MatchCIMDHost, host)
			if err != nil {
				return err
			}
			if !found || !p.Enabled {
				return fmt.Errorf("%w: %s is not the document host of an enabled provider", errClient, host)
			}
		}
		c, err = q.GetOAuthClient(ctx, clientID)
		return err
	})
	if errors.Is(err, errClient) {
		return c, err
	}
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if !cimd {
			return c, errClient
		}
	case err != nil:
		return c, err
	case c.Kind == "dcr":
		return c, nil
	case c.FetchedAt != nil && s.now().Sub(*c.FetchedAt) < cimdCacheTTL:
		return c, nil
	}
	// A document host that cannot be reached for a while (a bot wall in
	// front of it, an outage) does not lock out a client already known: its
	// cached copy serves up to cimdStaleTTL. An invalid or withdrawn
	// document never does.
	stale := c.Kind == "cimd" && c.FetchedAt != nil && s.now().Sub(*c.FetchedAt) < cimdStaleTTL
	if stale {
		if last, ok := s.cimdFailed.Load(clientID); ok && s.now().Sub(last.(time.Time)) < cimdRetryAfter {
			return c, nil
		}
	}
	fresh, ferr := s.fetchCIMD(ctx, clientID)
	if errors.Is(ferr, errCIMDUnreachable) && stale {
		s.cimdFailed.Store(clientID, s.now())
		slog.WarnContext(ctx, "oauth: client metadata document unreachable, serving the cached copy", "client_id", clientID, "err", ferr)
		return c, nil
	}
	s.cimdFailed.Delete(clientID)
	return fresh, ferr
}

// unreachableStatus reports whether a document answer means its host cannot
// serve it now (refused, throttled, failing) rather than that the document
// is gone or wrong.
func unreachableStatus(code int) bool {
	return code == http.StatusForbidden || code == http.StatusRequestTimeout || code == http.StatusTooManyRequests || code >= 500
}

// fetchCIMD fetches and caches a Client ID Metadata Document: https only,
// public addresses only (netguard), 3 s, 5 KB, JSON whose client_id is the
// URL itself and whose client is public. A transport failure or an
// unreachableStatus answer is also marked errCIMDUnreachable.
func (s *Service) fetchCIMD(ctx context.Context, clientID string) (dbq.OauthClient, error) {
	var c dbq.OauthClient
	u, err := cimdURL(clientID)
	if err != nil {
		return c, err
	}
	fctx, cancel := context.WithTimeout(ctx, cimdTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(fctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return c, errClient
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Kourassa-OAuth/1 (+"+s.issuer+")")
	resp, err := s.fetch.Do(req)
	if err != nil {
		if errors.Is(err, netguard.ErrAddressRefused) || errors.Is(err, netguard.ErrRedirect) {
			return c, fmt.Errorf("%w: %v", errClient, err)
		}
		return c, fmt.Errorf("%w: %w: fetch: %v", errClient, errCIMDUnreachable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if unreachableStatus(resp.StatusCode) {
			return c, fmt.Errorf("%w: %w: document answered %d", errClient, errCIMDUnreachable, resp.StatusCode)
		}
		return c, fmt.Errorf("%w: document answered %d", errClient, resp.StatusCode)
	}
	body, err := netguard.ReadBody(resp.Body, cimdMaxBytes)
	if err != nil {
		return c, fmt.Errorf("%w: %v", errClient, err)
	}
	var m clientMeta
	if err := json.Unmarshal(body, &m); err != nil || m.ClientID != clientID || m.ClientSecret != nil {
		return c, fmt.Errorf("%w: not a valid metadata document", errClient)
	}
	ck, _, err := m.check(false)
	if err != nil {
		return c, fmt.Errorf("%w: %v", errClient, err)
	}
	if ck.name == "" {
		ck.name = u.Hostname()
	}
	now := s.now()
	err = db.InTx(ctx, s.pool, db.Scope{}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		p, ok, err := providerFor(ctx, q, "cimd", strings.ToLower(u.Hostname()), ck.urls)
		if err != nil {
			return err
		}
		params := dbq.UpsertCimdClientParams{ClientID: clientID, Name: ck.name, RedirectUris: ck.redirects,
			ApplicationType: ck.appType, Metadata: ck.stored, FetchedAt: &now}
		if ok {
			params.ProviderID = &p.ID
		}
		c, err = q.UpsertCimdClient(ctx, params)
		return err
	})
	return c, err
}

// register answers POST /oauth/register (RFC 7591): a public client by
// default (token_endpoint_auth_method none), client_secret_post on request.
// Every redirect URI must belong to the same accepted, enabled AI provider.
// Rate limited per IP.
func (s *Service) register(w http.ResponseWriter, r *http.Request) error {
	if err := s.limits.register.allow(s.clientKey(r)); err != nil {
		return err
	}
	var m clientMeta
	if err := decodeRegistration(w, r, &m); err != nil {
		return writeOAuthError(w, http.StatusBadRequest, "invalid_client_metadata", "the body must be a JSON object of client metadata")
	}
	ck, code, err := m.check(true)
	if err != nil {
		return writeOAuthError(w, http.StatusBadRequest, code, err.Error())
	}
	if ck.name == "" {
		ck.name = ck.urls[0].Hostname()
	}
	clientID, _, err := newSecret("kc_")
	if err != nil {
		return err
	}
	clientID = clientID[:3+22] // 128 bits are plenty for an identifier
	var secret string
	var secretHash []byte
	if ck.authMethod == "client_secret_post" {
		if secret, secretHash, err = newSecret("ks_"); err != nil {
			return err
		}
	}
	now := s.now()
	var created dbq.OauthClient
	refused := false
	err = db.InTx(r.Context(), s.pool, db.Scope{}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		p, ok, err := providerFor(r.Context(), q, "dcr", "", ck.urls)
		if err != nil {
			return err
		}
		if !ok || !p.Enabled {
			refused = true
			return nil
		}
		created, err = q.CreateOAuthClient(r.Context(), dbq.CreateOAuthClientParams{
			ClientID: clientID, Kind: "dcr", Name: ck.name, RedirectUris: ck.redirects, ApplicationType: ck.appType,
			TokenEndpointAuthMethod: ck.authMethod, ClientSecretHash: secretHash, Metadata: ck.stored, ProviderID: &p.ID,
		})
		return err
	})
	if err != nil {
		return err
	}
	if refused {
		return writeOAuthError(w, http.StatusBadRequest, "invalid_redirect_uri", "this AI provider is not allowed on Kourassa")
	}
	out := map[string]any{
		"client_id":                  created.ClientID,
		"client_id_issued_at":        now.Unix(),
		"client_name":                created.Name,
		"redirect_uris":              created.RedirectUris,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": created.TokenEndpointAuthMethod,
		"application_type":           created.ApplicationType,
		"scope":                      strings.Join(AllScopes, " "),
	}
	if secret != "" {
		out["client_secret"] = secret
		out["client_secret_expires_at"] = 0
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusCreated, out)
}

// decodeRegistration reads a registration body: application/json, at most
// 16 KB, one object. Unknown members are ignored (RFC 7591).
func decodeRegistration(w http.ResponseWriter, r *http.Request, m *clientMeta) error {
	ct := r.Header.Get("Content-Type")
	if mt, _, _ := strings.Cut(ct, ";"); strings.TrimSpace(strings.ToLower(mt)) != "application/json" {
		return errors.New("not json")
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRegisterBody))
	if err := dec.Decode(m); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("trailing data")
	}
	return nil
}

// hostOf is the host name of a URL for display, without a port ("" when it
// does not parse).
func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}
