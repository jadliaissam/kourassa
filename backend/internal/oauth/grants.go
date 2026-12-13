package oauth

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Grant is one of the professor's connected AI clients (GET /app/mcp/grants).
type Grant struct {
	ID         uuid.UUID       `json:"id"`
	Provider   ConsentProvider `json:"provider"`
	Client     GrantClient     `json:"client"`
	Org        ConsentOrg      `json:"org"`
	Scopes     []string        `json:"scopes"`
	CreatedAt  time.Time       `json:"created_at"`
	LastUsedAt *time.Time      `json:"last_used_at"`
}

// GrantClient is the client of a grant, as it names itself (Verified: CIMD).
type GrantClient struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Verified bool   `json:"verified"`
}

// listGrants answers GET /app/mcp/grants: the professor's active grants, in
// every org, newest first.
func (s *Service) listGrants(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	scope := a.Scope()
	scope.ReadOnly = true
	out := []Grant{}
	err := db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error {
		rows, err := dbq.New(tx).ListMyMcpGrants(r.Context(), a.AccountID)
		for _, g := range rows {
			out = append(out, Grant{
				ID:         g.ID,
				Provider:   ConsentProvider{ID: g.ProviderID, Name: g.ProviderName, LogoURL: g.ProviderLogoUrl},
				Client:     GrantClient{Name: g.ClientName, Kind: g.ClientKind, Verified: g.ClientKind == "cimd"},
				Org:        ConsentOrg{ID: g.OrgID, Name: g.OrgName},
				Scopes:     g.Scopes,
				CreatedAt:  g.CreatedAt,
				LastUsedAt: g.LastUsedAt,
			})
		}
		return err
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]Grant{"grants": out})
}

// revokeGrant answers DELETE /app/mcp/grants/{id}: the professor revokes one
// of their grants (its tokens end). Another account's grant, or a revoked
// one, is 404.
func (s *Service) revokeGrant(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	err = db.InTx(r.Context(), s.pool, a.Scope(), func(tx pgx.Tx) error {
		n, err := auth.RevokeMCPGrants(r.Context(), dbq.New(tx), auth.MCPGrantFilter{GrantID: &id, AccountID: &a.AccountID},
			auth.MCPRevokedByProfessor, &a.AccountID)
		if err == nil && n == 0 {
			return httpx.NotFound("not_found")
		}
		return err
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// displayLogo is the https logo a client's metadata names, nil when none.
func displayLogo(meta []byte) *string {
	var m map[string]string
	if json.Unmarshal(meta, &m) != nil || m["logo_uri"] == "" {
		return nil
	}
	v := m["logo_uri"]
	return &v
}
