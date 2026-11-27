package auth

import (
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// MyOrg is one org of the org switcher.
type MyOrg struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Slug     string    `json:"slug"`
	Timezone string    `json:"timezone"`
	// LogoURL shows the org's logo in the switcher (MD-T01s); null: none.
	LogoURL *string `json:"logo_url"`
}

// HandleMyOrgs answers GET /app/me/orgs: the professor's active memberships
// in orgs that are not archived (the switcher shows when there are two).
func (s *Service) HandleMyOrgs(w http.ResponseWriter, r *http.Request) error {
	a, _ := ActorFrom(r.Context())
	scope := a.Scope()
	scope.ReadOnly = true
	var out []MyOrg
	err := db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error {
		rows, err := dbq.New(tx).ListMyOrgs(r.Context(), a.AccountID)
		for _, o := range rows {
			m := MyOrg{ID: o.ID, Name: o.Name, Slug: o.Slug, Timezone: o.Timezone}
			if s.media != nil {
				m.LogoURL = s.media.OrgMediaURL(o.ID, o.LogoFileID)
			}
			out = append(out, m)
		}
		return err
	})
	if err != nil {
		return err
	}
	if out == nil {
		out = []MyOrg{}
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]MyOrg{"orgs": out})
}

// HandleSwitchOrg answers POST /app/me/active-org {org_id}: it makes org the
// session's active org after checking the professor is an active member and
// the org is not archived (404 otherwise, so another org's id is not
// confirmed). The next requests run in that org's scope.
func (s *Service) HandleSwitchOrg(w http.ResponseWriter, r *http.Request) error {
	a, _ := ActorFrom(r.Context())
	var in struct {
		OrgID uuid.UUID `json:"org_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	err := db.InTx(r.Context(), s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		member, err := q.IsActiveMember(r.Context(), dbq.IsActiveMemberParams{OrgID: in.OrgID, ProfessorID: a.AccountID})
		if err != nil {
			return err
		}
		org, err := q.GetOrg(r.Context(), in.OrgID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (!member || org.ArchivedAt != nil)) {
			return httpx.NotFound("not_found")
		}
		if err != nil {
			return err
		}
		_, err = q.SetSessionActiveOrg(r.Context(), dbq.SetSessionActiveOrgParams{ID: a.SessionID, ActiveOrgID: &in.OrgID})
		return err
	})
	if err != nil {
		return err
	}
	a.ActiveOrgID = in.OrgID
	return s.writeAccount(w, r.Context(), http.StatusOK, a)
}
