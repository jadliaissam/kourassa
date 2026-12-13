package oauth

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// writeOAuthError answers an OAuth error (RFC 6749 §5.2) as JSON.
func writeOAuthError(w http.ResponseWriter, status int, code, description string) error {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	body := map[string]string{"error": code}
	if description != "" {
		body["error_description"] = description
	}
	return httpx.JSON(w, status, body)
}

// consentError sends the browser to the consent page with an error code,
// for a request that must not go back to the client (unknown client or
// redirect URI not validated): the page explains it.
func consentError(w http.ResponseWriter, r *http.Request, code string) error {
	http.Redirect(w, r, PathConsent+"?error="+url.QueryEscape(code), http.StatusFound)
	return nil
}

// withParams is raw with params added to its query (existing parameters
// kept).
func withParams(raw string, params url.Values) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	q := u.Query()
	for k, vs := range params {
		for _, v := range vs {
			q.Add(k, v)
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// errorRedirect is the client's redirect URI carrying an authorization error
// (RFC 6749 §4.1.2.1), the state and the issuer (RFC 9207).
func (s *Service) errorRedirect(redirect, state, code, description string) string {
	p := url.Values{"error": {code}, "iss": {s.issuer}}
	if description != "" {
		p.Set("error_description", description)
	}
	if state != "" {
		p.Set("state", state)
	}
	return withParams(redirect, p)
}

// singleParams reads the query: every parameter at most once.
func singleParams(r *http.Request) (map[string]string, bool) {
	out := map[string]string{}
	for k, vs := range r.URL.Query() {
		if len(vs) > 1 {
			return nil, false
		}
		out[k] = vs[0]
	}
	return out, true
}

// sameResource reports whether a resource indicator names our MCP endpoint
// (a trailing slash aside), under the issuer's host or its www / bare
// twin: the site answers on both, so a professor may type either.
func (s *Service) sameResource(v string) bool {
	v = strings.TrimRight(v, "/")
	return v == s.resource || v == s.resourceTwin
}

// authorize answers GET /oauth/authorize. It checks the client (CIMD or
// DCR), its redirect URI and its provider first, and answers a bad one on
// the consent page: the browser goes back to a client only once the client
// is known, the redirect URI is one it registered and both match an enabled
// provider. Then PKCE S256, the response type, the scopes, the resource and
// the switch, each refused by a redirect to the client. A valid request is
// stored for 10 minutes and the browser goes to the consent page.
func (s *Service) authorize(w http.ResponseWriter, r *http.Request) error {
	if err := s.limits.authorize.allow(s.clientKey(r)); err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	p, ok := singleParams(r)
	if !ok {
		return consentError(w, r, "invalid_request")
	}
	clientID := p["client_id"]
	if clientID == "" {
		return consentError(w, r, "invalid_client")
	}
	ctx := r.Context()
	client, err := s.resolveClient(ctx, clientID)
	if errors.Is(err, errClient) {
		slog.InfoContext(ctx, "oauth authorize: client refused", "err", err)
		return consentError(w, r, "invalid_client")
	} else if err != nil {
		return err
	}
	redirect, redirectSent := p["redirect_uri"]
	switch {
	case !redirectSent && len(client.RedirectUris) == 1:
		redirect = client.RedirectUris[0]
	case !redirectSent || !redirectMatches(client.RedirectUris, redirect):
		return consentError(w, r, "invalid_redirect_uri")
	}
	ru, err := url.Parse(redirect)
	if err != nil {
		return consentError(w, r, "invalid_redirect_uri")
	}
	// The provider before any redirect: an unknown or disabled one never
	// gets the browser back.
	var prov dbq.McpProvider
	var found, enabled bool
	err = db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		settings, err := q.GetMcpSettings(ctx)
		if err != nil {
			return err
		}
		enabled = settings.Enabled
		kind, value := matchKey(client.Kind, cimdHostOf(client), ru)
		prov, found, err = findProvider(ctx, q, kind, value)
		return err
	})
	if err != nil {
		return err
	}
	if !found || !prov.Enabled {
		slog.InfoContext(ctx, "oauth authorize: provider refused", "client", client.ClientID)
		return consentError(w, r, "unauthorized_client")
	}
	state := p["state"]
	if len(state) > 1024 {
		return consentError(w, r, "invalid_request")
	}
	fail := func(code, description string) error {
		http.Redirect(w, r, s.errorRedirect(redirect, state, code, description), http.StatusFound)
		return nil
	}
	if !enabled {
		return fail("access_denied", "AI clients are turned off on Kourassa")
	}
	if p["response_type"] != "code" {
		return fail("unsupported_response_type", "only response_type=code is supported")
	}
	challenge := p["code_challenge"]
	if p["code_challenge_method"] != "S256" || !validChallenge(challenge) {
		return fail("invalid_request", "PKCE with code_challenge_method=S256 is required")
	}
	scopes := []string{ScopeRead}
	if v := strings.TrimSpace(p["scope"]); v != "" {
		if scopes, ok = normalizeScopes(strings.Fields(v)); !ok {
			return fail("invalid_scope", "the scopes are kourassa.read and kourassa.write")
		}
	}
	if v, set := p["resource"]; set && !s.sameResource(v) {
		return fail("invalid_target", "the resource must be "+s.resource)
	}
	id := uuid.New() // random: the request id is a capability until a professor binds it
	err = db.InTx(ctx, s.pool, db.Scope{}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		now := s.now()
		if err := q.TouchOAuthClient(ctx, dbq.TouchOAuthClientParams{ClientID: client.ClientID, At: &now}); err != nil {
			return err
		}
		var st *string
		if state != "" {
			st = &state
		}
		return q.CreateOAuthAuthRequest(ctx, dbq.CreateOAuthAuthRequestParams{
			ID: id, ClientID: client.ClientID, ProviderID: prov.ID, RedirectUri: redirect, RedirectUriSent: redirectSent,
			State: st, CodeChallenge: challenge, Scopes: scopes, Resource: s.resource, ExpiresAt: now.Add(AuthRequestTTL),
		})
	})
	if err != nil {
		return err
	}
	http.Redirect(w, r, PathConsent+"?request="+id.String(), http.StatusFound)
	return nil
}

// validChallenge: an S256 challenge is the base64url (no padding) of a
// SHA-256, 43 characters.
func validChallenge(c string) bool {
	if len(c) != 43 {
		return false
	}
	for _, r := range c {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}
