package oauth

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Codes of an AuthError.
const (
	// CodeInvalidToken: no token, or a token that is unknown, expired,
	// revoked, for another resource, of a revoked grant, of an account no
	// longer an active professor of the grant's org, or of a provider turned
	// off. 401 with a challenge: the client asks the professor to reconnect.
	CodeInvalidToken = "invalid_token"
	// CodeInsufficientScope: a write with a read-only grant (403, step-up).
	CodeInsufficientScope = "insufficient_scope"
	// CodeDisabledForAccount: the platform admin turned MCP off for this
	// professor (403).
	CodeDisabledForAccount = "mcp_disabled_for_account"
)

// Limits are a professor's effective MCP limits (docs/specs/mcp.md "Rate
// limiting"): the override's value when set, else the global one. 0 blocks.
type Limits struct {
	CallsPerMinute int `json:"calls_per_minute"`
	CallsPerDay    int `json:"calls_per_day"`
	WritesPerHour  int `json:"writes_per_hour"`
}

// Principal is who an MCP request acts for: a professor in one org, through
// one grant. It is never a platform admin nor an impersonation.
type Principal struct {
	AccountID  uuid.UUID
	OrgID      uuid.UUID
	GrantID    uuid.UUID
	ProviderID uuid.UUID
	ClientID   string
	Scopes     []string
	Limits     Limits
}

// HasScope reports whether the token carries scope.
func (p Principal) HasScope(scope string) bool { return slices.Contains(p.Scopes, scope) }

// AuthError is why Authenticate refused a request, ready to answer: the
// status, the API error code and the WWW-Authenticate challenge (RFC 6750,
// MCP authorization), empty when none.
type AuthError struct {
	Status    int
	Code      string
	Challenge string
}

func (e *AuthError) Error() string { return "oauth: " + e.Code }

// Write answers the request with e: the challenge header and the API's
// error body.
func (e *AuthError) Write(w http.ResponseWriter) error {
	if e.Challenge != "" {
		w.Header().Set("WWW-Authenticate", e.Challenge)
	}
	w.Header().Set("Cache-Control", "no-store")
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	body.Error.Code, body.Error.Message = e.Code, http.StatusText(e.Status)
	return httpx.JSON(w, e.Status, &body)
}

// challenge is the Bearer challenge: the resource metadata, the scopes and,
// when set, the error.
func (s *Service) challenge(errCode, scope string) string {
	c := `Bearer resource_metadata="` + s.ResourceMetadataURL() + `"`
	if errCode != "" {
		c += `, error="` + errCode + `"`
	}
	return c + `, scope="` + scope + `"`
}

// Unauthorized is the 401 for a request without a usable token.
func (s *Service) Unauthorized(errCode string) *AuthError {
	return &AuthError{Status: http.StatusUnauthorized, Code: CodeInvalidToken, Challenge: s.challenge(errCode, strings.Join(AllScopes, " "))}
}

// InsufficientScope is the 403 step-up answer for a call that needs scope.
func (s *Service) InsufficientScope(scope string) *AuthError {
	return &AuthError{Status: http.StatusForbidden, Code: CodeInsufficientScope, Challenge: s.challenge(CodeInsufficientScope, scope)}
}

// bearer is the token of an "Authorization: Bearer" header, "" when none.
func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	scheme, tok, ok := strings.Cut(h, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(tok)
}

// EffectiveLimits applies an override (nil: none) to the global settings.
func EffectiveLimits(st dbq.McpSetting, o *dbq.McpLimitOverride) Limits {
	l := Limits{CallsPerMinute: int(st.CallsPerMinute), CallsPerDay: int(st.CallsPerDay), WritesPerHour: int(st.WritesPerHour)}
	if o != nil {
		if o.CallsPerMinute != nil {
			l.CallsPerMinute = int(*o.CallsPerMinute)
		}
		if o.CallsPerDay != nil {
			l.CallsPerDay = int(*o.CallsPerDay)
		}
		if o.WritesPerHour != nil {
			l.WritesPerHour = int(*o.WritesPerHour)
		}
	}
	return l
}

// Authenticate checks the bearer access token of an MCP request, in one
// transaction, against everything that can withdraw it: the global switch
// (503 mcp_disabled), the token (known, access, not expired or revoked,
// bound to this resource), its grant (not revoked), the account (an active
// professor, still an active member of the grant's org, which is not
// archived), the provider (on the accepted list and enabled) and the
// professor's own switch (403 mcp_disabled_for_account). A failure is an
// *AuthError. The grant's last use is recorded at most once a minute.
func (s *Service) Authenticate(r *http.Request) (Principal, error) {
	tok := bearer(r)
	if tok == "" {
		return Principal{}, s.Unauthorized("")
	}
	ctx := r.Context()
	var p Principal
	var refusal *AuthError
	err := db.InTx(ctx, s.pool, db.Scope{}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		st, err := q.GetMcpSettings(ctx)
		if err != nil {
			return err
		}
		if !st.Enabled {
			refusal = &AuthError{Status: http.StatusServiceUnavailable, Code: CodeDisabled}
			return nil
		}
		refusal, err = s.check(ctx, tx, q, tok, st, &p)
		return err
	})
	if err != nil {
		return Principal{}, err
	}
	if refusal != nil {
		return Principal{}, refusal
	}
	return p, nil
}

func (s *Service) check(ctx context.Context, tx pgx.Tx, q *dbq.Queries, tok string, st dbq.McpSetting, p *Principal) (*AuthError, error) {
	invalid := s.Unauthorized(CodeInvalidToken)
	now := s.now()
	t, err := q.GetOAuthToken(ctx, hashSecret(tok))
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid, nil
	} else if err != nil {
		return nil, err
	}
	if t.Kind != "access" || t.RevokedAt != nil || !now.Before(t.ExpiresAt) || t.Resource != s.resource {
		return invalid, nil
	}
	if err := narrow(ctx, tx, t.AccountID); err != nil {
		return nil, err
	}
	g, err := q.GetMcpGrant(ctx, dbq.GetMcpGrantParams{ID: t.GrantID, AccountID: t.AccountID})
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid, nil
	} else if err != nil {
		return nil, err
	}
	reason, override, err := grantRefusal(ctx, q, g)
	switch {
	case err != nil:
		return nil, err
	case reason == RefusedDisabledForAccount:
		return &AuthError{Status: http.StatusForbidden, Code: CodeDisabledForAccount}, nil
	case reason != "":
		return invalid, nil
	}
	if err := q.TouchMcpGrant(ctx, dbq.TouchMcpGrantParams{ID: g.ID, AccountID: g.AccountID, At: &now, Before: ptr(now.Add(-grantTouchEvery))}); err != nil {
		return nil, err
	}
	*p = Principal{AccountID: g.AccountID, OrgID: g.OrgID, GrantID: g.ID, ProviderID: g.ProviderID, ClientID: g.ClientID,
		Scopes: t.Scopes, Limits: EffectiveLimits(st, override)}
	return nil, nil
}

func ptr[T any](v T) *T { return &v }

// Why a grant no longer acts (GrantRefusal): "" when it does.
const (
	// RefusedDisabled: AI clients are turned off for everyone (kill switch).
	RefusedDisabled = CodeDisabled
	// RefusedDisabledForAccount: turned off for this professor.
	RefusedDisabledForAccount = CodeDisabledForAccount
	// RefusedGrantRevoked: the grant is revoked, or gone.
	RefusedGrantRevoked = "grant_revoked"
	// RefusedAccountInactive: the account is no longer an active professor.
	RefusedAccountInactive = "account_inactive"
	// RefusedNotMember: the professor left the grant's org.
	RefusedNotMember = "not_member"
	// RefusedOrgArchived: the grant's org is archived.
	RefusedOrgArchived = "org_archived"
	// RefusedProviderDisabled: the grant's AI provider is turned off.
	RefusedProviderDisabled = "provider_disabled"
)

// grantRefusal is why grant g no longer acts, beside its tokens and the
// kill switch (Authenticate's checks of the grant): "" when it does, with
// the professor's limits override. q runs narrowed to the grant's account.
func grantRefusal(ctx context.Context, q *dbq.Queries, g dbq.McpGrant) (string, *dbq.McpLimitOverride, error) {
	if g.RevokedAt != nil {
		return RefusedGrantRevoked, nil, nil
	}
	acct, err := q.GetAccount(ctx, g.AccountID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (acct.Kind != db.RoleProfessor || acct.Status != "active")) {
		return RefusedAccountInactive, nil, nil
	} else if err != nil {
		return "", nil, err
	}
	member, err := q.IsActiveMember(ctx, dbq.IsActiveMemberParams{OrgID: g.OrgID, ProfessorID: g.AccountID})
	if err != nil {
		return "", nil, err
	}
	if !member {
		return RefusedNotMember, nil, nil
	}
	org, err := q.GetOrg(ctx, g.OrgID)
	if err != nil {
		return "", nil, err
	}
	if org.ArchivedAt != nil {
		return RefusedOrgArchived, nil, nil
	}
	prov, err := q.GetMcpProvider(ctx, g.ProviderID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !prov.Enabled) {
		return RefusedProviderDisabled, nil, nil
	} else if err != nil {
		return "", nil, err
	}
	o, err := q.GetMcpLimitOverride(ctx, g.AccountID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "", nil, nil
	case err != nil:
		return "", nil, err
	case o.Enabled != nil && !*o.Enabled:
		return RefusedDisabledForAccount, nil, nil
	}
	return "", &o, nil
}

// GrantRefusal is why the grant no longer acts for its professor, with no
// token involved: the kill switch, then Authenticate's checks of the grant
// (revoked, the account an active professor and member of the grant's org,
// the org not archived, the provider enabled, MCP not turned off for the
// professor). "" when it acts. An MCP task's run checks it before it starts
// and again right before its irreversible write.
func (s *Service) GrantRefusal(ctx context.Context, grant, account uuid.UUID) (string, error) {
	var reason string
	err := db.InTx(ctx, s.pool, db.Scope{}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		st, err := q.GetMcpSettings(ctx)
		if err != nil {
			return err
		}
		if !st.Enabled {
			reason = RefusedDisabled
			return nil
		}
		if err := narrow(ctx, tx, account); err != nil {
			return err
		}
		g, err := q.GetMcpGrant(ctx, dbq.GetMcpGrantParams{ID: grant, AccountID: account})
		if errors.Is(err, pgx.ErrNoRows) {
			reason = RefusedGrantRevoked
			return nil
		} else if err != nil {
			return err
		}
		reason, _, err = grantRefusal(ctx, q, g)
		return err
	})
	return reason, err
}
