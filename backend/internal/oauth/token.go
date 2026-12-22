package oauth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

const maxFormBody = 16 << 10

// oauthErr is an OAuth error answer decided inside a transaction that must
// still commit (a reused code or refresh token revokes its grant).
type oauthErr struct {
	status            int
	code, description string
	// commit: the transaction's writes stand (the revocation of a reused
	// grant); the error is answered after the commit.
	commit bool
}

func (e *oauthErr) Error() string { return e.code }

func invalidGrant(d string) *oauthErr {
	return &oauthErr{status: http.StatusBadRequest, code: "invalid_grant", description: d}
}

// readForm parses an application/x-www-form-urlencoded body of at most
// 16 KB; every parameter at most once.
func readForm(w http.ResponseWriter, r *http.Request) (map[string]string, *oauthErr) {
	bad := &oauthErr{status: http.StatusBadRequest, code: "invalid_request", description: "the body must be a form (application/x-www-form-urlencoded)"}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/x-www-form-urlencoded" {
		return nil, bad
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBody)
	if err := r.ParseForm(); err != nil {
		return nil, bad
	}
	out := map[string]string{}
	for k, vs := range r.PostForm {
		if len(vs) > 1 {
			return nil, &oauthErr{status: http.StatusBadRequest, code: "invalid_request", description: "parameter " + k + " is repeated"}
		}
		out[k] = vs[0]
	}
	return out, nil
}

// authenticateClient finds the client of a token or revocation request:
// client_id (and client_secret for a confidential client) from the form,
// or HTTP Basic. A confidential client must prove its secret.
func (s *Service) authenticateClient(ctx context.Context, q *dbq.Queries, r *http.Request, f map[string]string) (dbq.OauthClient, *oauthErr) {
	id, secret := f["client_id"], f["client_secret"]
	if u, p, ok := r.BasicAuth(); ok {
		uu, err1 := url.QueryUnescape(u)
		pp, err2 := url.QueryUnescape(p)
		if err1 != nil || err2 != nil || (id != "" && id != uu) {
			return dbq.OauthClient{}, &oauthErr{status: http.StatusUnauthorized, code: "invalid_client", description: "bad client credentials"}
		}
		id, secret = uu, pp
	}
	bad := &oauthErr{status: http.StatusUnauthorized, code: "invalid_client", description: "unknown client or bad credentials"}
	if id == "" {
		return dbq.OauthClient{}, bad
	}
	c, err := q.GetOAuthClient(ctx, id)
	if err != nil {
		return c, bad
	}
	if c.TokenEndpointAuthMethod == "client_secret_post" {
		if secret == "" || subtle.ConstantTimeCompare(hashSecret(secret), c.ClientSecretHash) != 1 {
			return c, bad
		}
	}
	return c, nil
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
}

// token answers POST /oauth/token: the authorization_code grant (PKCE S256,
// single use, 60 s, same client, redirect URI and resource) and the
// refresh_token grant (rotation; a refresh token used twice revokes its
// family and its grant; 30 days idle, 90 days from the consent at most).
func (s *Service) token(w http.ResponseWriter, r *http.Request) error {
	if err := s.limits.token.allow(s.clientKey(r)); err != nil {
		return err
	}
	f, oe := readForm(w, r)
	if oe != nil {
		return writeOAuthError(w, oe.status, oe.code, oe.description)
	}
	ctx := r.Context()
	var out tokenResponse
	var reply *oauthErr
	err := db.InTx(ctx, s.pool, db.Scope{}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		client, oe := s.authenticateClient(ctx, q, r, f)
		if oe != nil {
			return oe
		}
		var err error
		switch f["grant_type"] {
		case "authorization_code":
			err = s.exchangeCode(ctx, tx, q, client, f, &out)
		case "refresh_token":
			err = s.refresh(ctx, tx, q, client, f, &out)
		case "":
			err = &oauthErr{status: http.StatusBadRequest, code: "invalid_request", description: "grant_type is required"}
		default:
			err = &oauthErr{status: http.StatusBadRequest, code: "unsupported_grant_type", description: "authorization_code and refresh_token only"}
		}
		if oe := (*oauthErr)(nil); errors.As(err, &oe) && oe.commit {
			reply = oe
			return nil
		}
		return err
	})
	if reply != nil {
		err = reply
	}
	var oerr *oauthErr
	if errors.As(err, &oerr) {
		return writeOAuthError(w, oerr.status, oerr.code, oerr.description)
	}
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	return httpx.JSON(w, http.StatusOK, out)
}

// revokeReused revokes, in tx, the grant of a replayed code or refresh token
// (and the token's family), and returns the invalid_grant answer to send
// once the transaction commits.
func revokeReused(ctx context.Context, tx pgx.Tx, q *dbq.Queries, grant, account uuid.UUID, family *uuid.UUID, description string) error {
	if family != nil {
		if err := q.RevokeOAuthTokenFamily(ctx, *family); err != nil {
			return err
		}
	}
	if err := narrow(ctx, tx, account); err != nil {
		return err
	}
	if _, err := auth.RevokeMCPGrants(ctx, q, auth.MCPGrantFilter{GrantID: &grant, AccountID: &account}, auth.MCPRevokedTokenReuse, nil); err != nil {
		return err
	}
	e := invalidGrant(description)
	e.commit = true
	return e
}

func (s *Service) exchangeCode(ctx context.Context, tx pgx.Tx, q *dbq.Queries, client dbq.OauthClient, f map[string]string, out *tokenResponse) error {
	raw := f["code"]
	if raw == "" {
		return &oauthErr{status: http.StatusBadRequest, code: "invalid_request", description: "code is required"}
	}
	code, err := q.GetOAuthCodeForUpdate(ctx, hashSecret(raw))
	if errors.Is(err, pgx.ErrNoRows) {
		return invalidGrant("unknown or expired code")
	} else if err != nil {
		return err
	}
	// The client and its PKCE verifier first: a code presented by another
	// client, or without the verifier, is refused with no side effect, so
	// holding a leaked code is not enough to revoke someone's grant.
	if code.ClientID != client.ClientID {
		return invalidGrant("the code was issued to another client")
	}
	if !pkceMatches(f["code_verifier"], code.CodeChallenge) {
		return invalidGrant("code_verifier does not match")
	}
	now := s.now()
	if code.UsedAt != nil {
		// A replayed code from its own client: the grant it made is revoked
		// (RFC 6749 §4.1.2).
		return revokeReused(ctx, tx, q, code.GrantID, code.AccountID, nil, "the code was already used")
	}
	// redirect_uri is required here only when the authorization request
	// named it; when present it must be the same string (RFC 6749 §4.1.3).
	redirect, sent := f["redirect_uri"]
	switch {
	case !now.Before(code.ExpiresAt):
		return invalidGrant("the code expired")
	case code.RedirectUriSent && !sent:
		return invalidGrant("redirect_uri is required")
	case sent && redirect != code.RedirectUri:
		return invalidGrant("redirect_uri does not match")
	}
	if v, set := f["resource"]; set && !s.sameResource(v) {
		return &oauthErr{status: http.StatusBadRequest, code: "invalid_target", description: "the resource must be " + s.resource}
	}
	if err := q.SpendOAuthCode(ctx, dbq.SpendOAuthCodeParams{CodeHash: code.CodeHash, At: &now}); err != nil {
		return err
	}
	if err := narrow(ctx, tx, code.AccountID); err != nil {
		return err
	}
	g, err := q.GetMcpGrant(ctx, dbq.GetMcpGrantParams{ID: code.GrantID, AccountID: code.AccountID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && g.RevokedAt != nil) {
		return invalidGrant("the authorization was revoked")
	} else if err != nil {
		return err
	}
	family := db.NewID()
	return s.issue(ctx, q, g, client.ClientID, family, code.Scopes, now.Add(RefreshAbsolute), now, out)
}

// pkceMatches checks an S256 verifier (43 to 128 unreserved characters)
// against the challenge.
func pkceMatches(verifier, challenge string) bool {
	if len(verifier) < 43 || len(verifier) > 128 {
		return false
	}
	for _, r := range verifier {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || strings.ContainsRune("-._~", r)) {
			return false
		}
	}
	sum := sha256.Sum256([]byte(verifier))
	return subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(challenge)) == 1
}

func (s *Service) refresh(ctx context.Context, tx pgx.Tx, q *dbq.Queries, client dbq.OauthClient, f map[string]string, out *tokenResponse) error {
	raw := f["refresh_token"]
	if raw == "" {
		return &oauthErr{status: http.StatusBadRequest, code: "invalid_request", description: "refresh_token is required"}
	}
	t, err := q.GetOAuthTokenForUpdate(ctx, hashSecret(raw))
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && t.Kind != "refresh") {
		return invalidGrant("unknown refresh token")
	} else if err != nil {
		return err
	}
	if t.ClientID != client.ClientID {
		return invalidGrant("the token was issued to another client")
	}
	if t.RevokedAt != nil {
		return invalidGrant("the refresh token was revoked")
	}
	now := s.now()
	if t.UsedAt != nil {
		// Reuse of a rotated token: someone else holds the family.
		return revokeReused(ctx, tx, q, t.GrantID, t.AccountID, &t.FamilyID, "the refresh token was already used")
	}
	if !now.Before(t.ExpiresAt) || !now.Before(t.AbsoluteExpiresAt) {
		return invalidGrant("the refresh token expired")
	}
	if v, set := f["resource"]; set && !s.sameResource(v) {
		return &oauthErr{status: http.StatusBadRequest, code: "invalid_target", description: "the resource must be " + s.resource}
	}
	scopes := t.Scopes
	if v := strings.TrimSpace(f["scope"]); v != "" {
		asked, ok := normalizeScopes(strings.Fields(v))
		if !ok || !subset(asked, t.Scopes) {
			return &oauthErr{status: http.StatusBadRequest, code: "invalid_scope", description: "the scopes must be among those granted"}
		}
		scopes = asked
	}
	if err := q.SpendOAuthToken(ctx, dbq.SpendOAuthTokenParams{ID: t.ID, At: &now}); err != nil {
		return err
	}
	if err := narrow(ctx, tx, t.AccountID); err != nil {
		return err
	}
	g, err := q.GetMcpGrant(ctx, dbq.GetMcpGrantParams{ID: t.GrantID, AccountID: t.AccountID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && g.RevokedAt != nil) {
		return invalidGrant("the authorization was revoked")
	} else if err != nil {
		return err
	}
	return s.issue(ctx, q, g, client.ClientID, t.FamilyID, scopes, t.AbsoluteExpiresAt, now, out)
}

// issue writes a new access token (1 h) and refresh token (30 days idle,
// absolute at most) of family for g, into out.
func (s *Service) issue(ctx context.Context, q *dbq.Queries, g dbq.McpGrant, client string, family uuid.UUID, scopes []string,
	absolute, now time.Time, out *tokenResponse) error {
	access, ah, err := newSecret("kat_")
	if err != nil {
		return err
	}
	refresh, rh, err := newSecret("krt_")
	if err != nil {
		return err
	}
	accessExp := now.Add(AccessTTL)
	refreshExp := now.Add(RefreshIdle)
	if absolute.Before(refreshExp) {
		refreshExp = absolute
	}
	for _, t := range []dbq.CreateOAuthTokenParams{
		{ID: db.NewID(), TokenHash: ah, Kind: "access", ExpiresAt: accessExp, AbsoluteExpiresAt: accessExp},
		{ID: db.NewID(), TokenHash: rh, Kind: "refresh", ExpiresAt: refreshExp, AbsoluteExpiresAt: absolute},
	} {
		t.GrantID, t.AccountID, t.ClientID, t.FamilyID, t.Scopes, t.Resource = g.ID, g.AccountID, client, family, scopes, s.resource
		if err := q.CreateOAuthToken(ctx, t); err != nil {
			return err
		}
	}
	*out = tokenResponse{AccessToken: access, TokenType: "Bearer", ExpiresIn: int(AccessTTL / time.Second),
		RefreshToken: refresh, Scope: strings.Join(scopes, " ")}
	return nil
}

// revoke answers POST /oauth/revoke (RFC 7009): an access token ends alone;
// a refresh token ends its family and its grant (the client disconnects).
// Unknown tokens, and tokens of another client, are answered 200 too.
func (s *Service) revoke(w http.ResponseWriter, r *http.Request) error {
	if err := s.limits.revoke.allow(s.clientKey(r)); err != nil {
		return err
	}
	f, oe := readForm(w, r)
	if oe != nil {
		return writeOAuthError(w, oe.status, oe.code, oe.description)
	}
	ctx := r.Context()
	err := db.InTx(ctx, s.pool, db.Scope{}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		client, oe := s.authenticateClient(ctx, q, r, f)
		if oe != nil {
			return oe
		}
		raw := f["token"]
		if raw == "" {
			return &oauthErr{status: http.StatusBadRequest, code: "invalid_request", description: "token is required"}
		}
		t, err := q.GetOAuthTokenForUpdate(ctx, hashSecret(raw))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		if t.ClientID != client.ClientID || t.RevokedAt != nil {
			return nil
		}
		if t.Kind == "access" {
			return q.RevokeOAuthToken(ctx, t.ID)
		}
		if err := q.RevokeOAuthTokenFamily(ctx, t.FamilyID); err != nil {
			return err
		}
		if err := narrow(ctx, tx, t.AccountID); err != nil {
			return err
		}
		_, err = auth.RevokeMCPGrants(ctx, q, auth.MCPGrantFilter{GrantID: &t.GrantID, AccountID: &t.AccountID}, auth.MCPRevokedClientRevoked, nil)
		return err
	})
	var oerr *oauthErr
	if errors.As(err, &oerr) {
		return writeOAuthError(w, oerr.status, oerr.code, oerr.description)
	}
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	return nil
}
