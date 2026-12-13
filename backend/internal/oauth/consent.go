package oauth

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Codes the consent page shows.
const (
	// CodeProfessorOnly: a student or a platform admin opened the page.
	CodeProfessorOnly = "mcp_professor_only"
	// CodeImpersonation: an impersonation session cannot consent.
	CodeImpersonation = "mcp_impersonation"
	// CodeReauth: the session's sign-in is older than 12 h; the page sends
	// the professor through POST /app/auth/reauth (or Google) first.
	CodeReauth = "reauth_required"
	// CodeDisabled: AI clients are turned off (kill switch).
	CodeDisabled = "mcp_disabled"
	// CodeProviderNotAllowed: the client's provider was turned off since.
	CodeProviderNotAllowed = "provider_not_allowed"
	// CodeGrantConflict: another consent for the same professor, org and
	// client was saved at the same moment (409); the client starts again.
	CodeGrantConflict = "grant_conflict"
)

// ConsentRequest is GET /app/oauth/requests/{id}.
type ConsentRequest struct {
	ID uuid.UUID `json:"id"`
	// Client is what the client says it is; Provider is Kourassa's own
	// list (show the provider's name and logo; the client's own logo is
	// never shown).
	Client   ConsentClient   `json:"client"`
	Provider ConsentProvider `json:"provider"`
	// RedirectHost is where the browser goes after the answer.
	RedirectHost string `json:"redirect_host"`
	// Scopes asked for (kourassa.read, and kourassa.write when asked).
	Scopes    []string     `json:"scopes"`
	ExpiresAt time.Time    `json:"expires_at"`
	Orgs      []ConsentOrg `json:"orgs"`
	// ActiveOrgID is the session's org (pre-selected), null when none.
	ActiveOrgID *uuid.UUID `json:"active_org_id"`
}

// ConsentClient describes the client. Verified: a CIMD client matched to
// its provider by its document's host (cimd_host), the document being served
// by Domain itself; a DCR client, or a CIMD client matched by a loopback
// redirect, is not verified.
type ConsentClient struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Domain   string `json:"domain"`
	Verified bool   `json:"verified"`
}

// ConsentProvider is the accepted provider the client matched.
type ConsentProvider struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	LogoURL *string   `json:"logo_url"`
}

// ConsentOrg is an org the grant can be bound to.
type ConsentOrg struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// consentActor checks the caller may consent: a professor, before the
// request is looked up.
func consentActor(r *http.Request) (auth.Actor, uuid.UUID, error) {
	a, _ := auth.ActorFrom(r.Context())
	if a.Kind != db.RoleProfessor {
		return a, uuid.Nil, httpx.Forbidden(CodeProfessorOnly)
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return a, uuid.Nil, httpx.NotFound("not_found")
	}
	return a, id, nil
}

// checkConsenter refuses an impersonation and a stale session (12 h).
func (s *Service) checkConsenter(ctx context.Context, q *dbq.Queries, a auth.Actor) error {
	if a.Impersonating() {
		return httpx.Forbidden(CodeImpersonation)
	}
	at, err := q.SessionAuthenticatedAt(ctx, a.SessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.Unauthorized("unauthenticated")
	} else if err != nil {
		return err
	}
	if s.now().Sub(at) > ConsentMaxAge {
		return httpx.Forbidden(CodeReauth)
	}
	return nil
}

// loadRequest is the live request id, not bound to another professor.
func (s *Service) loadRequest(ctx context.Context, q *dbq.Queries, id, account uuid.UUID) (dbq.GetOAuthAuthRequestRow, error) {
	req, err := q.GetOAuthAuthRequest(ctx, dbq.GetOAuthAuthRequestParams{ID: id, Now: s.now()})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && req.AccountID != nil && *req.AccountID != account) {
		return req, httpx.NotFound("not_found")
	}
	return req, err
}

// consentGet answers GET /app/oauth/requests/{id}: the request's client,
// provider, redirect host, scopes and the professor's orgs. The first
// professor who opens it holds it.
func (s *Service) consentGet(w http.ResponseWriter, r *http.Request) error {
	a, id, err := consentActor(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	var out ConsentRequest
	err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		req, err := s.loadRequest(ctx, q, id, a.AccountID)
		if err != nil {
			return err
		}
		if err := s.checkConsenter(ctx, q, a); err != nil {
			return err
		}
		if n, err := q.BindOAuthAuthRequest(ctx, dbq.BindOAuthAuthRequestParams{ID: id, AccountID: &a.AccountID}); err != nil {
			return err
		} else if n == 0 {
			return httpx.NotFound("not_found")
		}
		client, err := q.GetOAuthClient(ctx, req.ClientID)
		if err != nil {
			return err
		}
		orgs, err := q.ListMyOrgs(ctx, a.AccountID)
		if err != nil {
			return err
		}
		out = ConsentRequest{
			ID: req.ID,
			Client: ConsentClient{Name: client.Name, Kind: client.Kind, Verified: verifiedClient(client, req.RedirectUri),
				Domain: clientDomain(client)},
			Provider:     ConsentProvider{ID: req.ProviderID, Name: req.ProviderName, LogoURL: req.ProviderLogoUrl},
			RedirectHost: hostOf(req.RedirectUri), Scopes: req.Scopes, ExpiresAt: req.ExpiresAt, Orgs: []ConsentOrg{},
		}
		for _, o := range orgs {
			out.Orgs = append(out.Orgs, ConsentOrg{ID: o.ID, Name: o.Name})
		}
		if a.ActiveOrgID != uuid.Nil {
			out.ActiveOrgID = &a.ActiveOrgID
		}
		return nil
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]ConsentRequest{"request": out})
}

// verifiedClient reports whether the request's provider vouches for the
// client by the host of its metadata document: a CIMD client whose redirect
// is not a loopback one (matched by cimd_host, see matchKey).
func verifiedClient(c dbq.OauthClient, redirect string) bool {
	if c.Kind != "cimd" {
		return false
	}
	u, err := url.Parse(redirect)
	return err == nil && loopbackHost(u.Hostname()) == ""
}

// clientDomain is the host that vouches for a CIMD client (its document's),
// or the host of a DCR client's first redirect URI.
func clientDomain(c dbq.OauthClient) string {
	if c.Kind == "cimd" {
		return cimdHostOf(c)
	}
	if len(c.RedirectUris) > 0 {
		return hostOf(c.RedirectUris[0])
	}
	return ""
}

type approveIn struct {
	OrgID  uuid.UUID `json:"org_id"`
	Scopes []string  `json:"scopes"`
}

// consentApprove answers POST /app/oauth/requests/{id}/approve {org_id,
// scopes}: the grant for (professor, org, client) is created (an active one
// is replaced), with a 60 s code; {redirect_to} carries code, state and iss.
func (s *Service) consentApprove(w http.ResponseWriter, r *http.Request) error {
	a, id, err := consentActor(r)
	if err != nil {
		return err
	}
	var in approveIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	var redirect string
	err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		req, err := s.loadRequest(ctx, q, id, a.AccountID)
		if err != nil {
			return err
		}
		if err := s.checkConsenter(ctx, q, a); err != nil {
			return err
		}
		scopes, ok := normalizeScopes(in.Scopes)
		if !ok || !subset(scopes, req.Scopes) {
			return httpx.BadRequest("bad_scopes", "the scopes must be among those the client asked for")
		}
		if err := s.checkOrg(ctx, q, in.OrgID, a.AccountID); err != nil {
			return err
		}
		settings, err := q.GetMcpSettings(ctx)
		if err != nil {
			return err
		}
		if !settings.Enabled {
			return httpx.Forbidden(CodeDisabled)
		}
		if !req.ProviderEnabled {
			return httpx.Forbidden(CodeProviderNotAllowed)
		}
		taken, err := q.TakeOAuthAuthRequest(ctx, dbq.TakeOAuthAuthRequestParams{ID: id, Now: s.now(), AccountID: &a.AccountID})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		} else if err != nil {
			return err
		}
		org, client := in.OrgID, taken.ClientID
		if _, err := auth.RevokeMCPGrants(ctx, q, auth.MCPGrantFilter{AccountID: &a.AccountID, OrgID: &org, ClientID: &client},
			auth.MCPRevokedReplaced, &a.AccountID); err != nil {
			return err
		}
		g, err := q.CreateMcpGrant(ctx, dbq.CreateMcpGrantParams{ID: db.NewID(), AccountID: a.AccountID, OrgID: org,
			ClientID: client, ProviderID: taken.ProviderID, Scopes: scopes})
		if isUniqueViolation(err) {
			// A concurrent consent made the active grant first (one per
			// professor, org and client): this one is rolled back.
			return httpx.Conflict(CodeGrantConflict, "another authorization was saved at the same time: start again from the AI client")
		} else if err != nil {
			return err
		}
		code, hash, err := newSecret("kz_")
		if err != nil {
			return err
		}
		if err := q.CreateOAuthCode(ctx, dbq.CreateOAuthCodeParams{CodeHash: hash, GrantID: g.ID, AccountID: a.AccountID,
			ClientID: client, RedirectUri: taken.RedirectUri, RedirectUriSent: taken.RedirectUriSent, CodeChallenge: taken.CodeChallenge, Scopes: scopes,
			Resource: taken.Resource, ExpiresAt: s.now().Add(CodeTTL)}); err != nil {
			return err
		}
		if err := writeAudit(ctx, q, &a.AccountID, "mcp.grant_created", "mcp_grant", &g.ID, map[string]any{
			"client": client, "scopes": scopes, "org": org, "provider": taken.ProviderID,
		}); err != nil {
			return err
		}
		p := url.Values{"code": {code}, "iss": {s.issuer}}
		if taken.State != nil {
			p.Set("state", *taken.State)
		}
		redirect = withParams(taken.RedirectUri, p)
		return nil
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]string{"redirect_to": redirect})
}

// checkOrg: the professor is an active member of org, which is not archived.
func (s *Service) checkOrg(ctx context.Context, q *dbq.Queries, org, account uuid.UUID) error {
	bad := httpx.BadRequest("bad_org", "choose one of your institutions")
	if org == uuid.Nil {
		return bad
	}
	member, err := q.IsActiveMember(ctx, dbq.IsActiveMemberParams{OrgID: org, ProfessorID: account})
	if err != nil {
		return err
	}
	if !member {
		return bad
	}
	o, err := q.GetOrg(ctx, org)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && o.ArchivedAt != nil) {
		return bad
	}
	return err
}

// consentDeny answers POST /app/oauth/requests/{id}/deny: the request is
// spent and {redirect_to} carries access_denied, state and iss.
func (s *Service) consentDeny(w http.ResponseWriter, r *http.Request) error {
	a, id, err := consentActor(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	var redirect string
	err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if _, err := s.loadRequest(ctx, q, id, a.AccountID); err != nil {
			return err
		}
		if a.Impersonating() {
			return httpx.Forbidden(CodeImpersonation)
		}
		taken, err := q.TakeOAuthAuthRequest(ctx, dbq.TakeOAuthAuthRequestParams{ID: id, Now: s.now(), AccountID: &a.AccountID})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		} else if err != nil {
			return err
		}
		state := ""
		if taken.State != nil {
			state = *taken.State
		}
		redirect = s.errorRedirect(taken.RedirectUri, state, "access_denied", "the professor refused")
		return nil
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]string{"redirect_to": redirect})
}
