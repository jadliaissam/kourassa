package invites

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Mine is an open invitation of the signed-in professor's address, as the
// workspace lists it.
type Mine struct {
	ID        uuid.UUID `json:"id"`
	OrgID     uuid.UUID `json:"org_id"`
	OrgName   string    `json:"org_name"`
	ExpiresAt time.Time `json:"expires_at"`
}

// mineRoutes registers the signed-in professor's side of invitations: an
// existing professor who left the invite page without joining (or never
// opened it) joins from the workspace, with no token: the session proves the
// address the invite was sent to.
func (s *Service) mineRoutes(reg *authz.Registry) {
	reg.Handle("GET /app/me/invites", authz.Professor, s.HandleMine)
	reg.Handle("POST /app/me/invites/{inviteId}/accept", authz.Professor, s.HandleAcceptMine)
}

// openFor lists the open invites of email in active orgs (any org: a definer
// function, migration 00186), oldest first.
func openFor(ctx context.Context, q dbq.DBTX, email string, now time.Time) ([]Mine, error) {
	rows, err := q.Query(ctx, `SELECT id, org_id, org_name, expires_at FROM app_open_invites_for_email($1, $2)`, email, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Mine{}
	for rows.Next() {
		var m Mine
		if err := rows.Scan(&m.ID, &m.OrgID, &m.OrgName, &m.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// myAccount reads the signed-in account in its own scope.
func (s *Service) myAccount(ctx context.Context, a auth.Actor) (dbq.Account, error) {
	var acct dbq.Account
	scope := a.Scope()
	scope.ReadOnly = true
	err := db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) (err error) {
		acct, err = dbq.New(tx).GetAccount(ctx, a.AccountID)
		return err
	})
	return acct, err
}

// HandleMine answers GET /app/me/invites: the open invitations sent to the
// professor's address, in orgs where the professor is not yet a member.
func (s *Service) HandleMine(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	a, _ := auth.ActorFrom(ctx)
	w.Header().Set("Cache-Control", "no-store")
	acct, err := s.myAccount(ctx, a)
	if err != nil {
		return err
	}
	var out []Mine
	scope := a.Scope()
	scope.ReadOnly = true
	err = db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) error {
		all, err := openFor(ctx, tx, acct.Email, s.now())
		if err != nil {
			return err
		}
		q := dbq.New(tx)
		out = make([]Mine, 0, len(all))
		for _, m := range all {
			// A member already (joined another way): nothing to accept.
			member, err := q.IsActiveMember(ctx, dbq.IsActiveMemberParams{OrgID: m.OrgID, ProfessorID: a.AccountID})
			if err != nil {
				return err
			}
			if !member {
				out = append(out, m)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string][]Mine{"invites": out})
}

// HandleAcceptMine answers POST /app/me/invites/{inviteId}/accept: the
// signed-in professor joins the invite's org. Only an open invite sent to the
// account's own address is found (404 otherwise, so another address's invite
// is not confirmed); 410 for one that stopped working meanwhile. The session
// does not switch: the web switches with POST /app/me/active-org.
func (s *Service) HandleAcceptMine(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	a, _ := auth.ActorFrom(ctx)
	id, err := uuid.Parse(r.PathValue("inviteId"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	acct, err := s.myAccount(ctx, a)
	if err != nil {
		return err
	}
	switch {
	case acct.Kind != db.RoleProfessor || acct.OrgID != nil:
		return errNotAProfessor()
	case acct.Status != "active":
		return httpx.Conflict("account_disabled", "this professor's account is disabled")
	}
	var org uuid.UUID
	if err := db.InTx(ctx, s.pool, db.Scope{AccountID: a.AccountID, Role: a.Kind, ReadOnly: true}, func(tx pgx.Tx) error {
		all, err := openFor(ctx, tx, acct.Email, s.now())
		for _, m := range all {
			if m.ID == id {
				org = m.OrgID
			}
		}
		return err
	}); err != nil {
		return err
	}
	if org == uuid.Nil {
		return httpx.NotFound("not_found")
	}
	err = db.InTx(ctx, s.pool, db.Scope{OrgID: org}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		inv, err := q.GetInviteForUpdate(ctx, dbq.GetInviteForUpdateParams{ID: id, OrgID: org})
		if err != nil {
			return notFound(err)
		}
		// Checked again under the lock: the list above was read before it.
		switch status(inv.AcceptedAt, inv.RevokedAt, inv.ExpiresAt, s.now()) {
		case StatusAccepted:
			return errLink("invite_used")
		case StatusRevoked:
			return errLink("invite_revoked")
		case StatusExpired:
			return errLink("invite_expired")
		}
		if !auth.SameEmail(inv.Email, acct.Email) {
			return httpx.NotFound("not_found")
		}
		return s.join(ctx, tx, inv, org, acct.ID, map[string]any{"account": acct.ID, "new_account": false, "via": "workspace"})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		err = httpx.NotFound("not_found")
	}
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"org_id": org})
}
