package auth

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Device is one signed-in session of the account, for the devices list.
type Device struct {
	ID         uuid.UUID `json:"id"`
	Current    bool      `json:"current"`
	UserAgent  string    `json:"user_agent"`
	IP         string    `json:"ip"`
	CreatedAt  time.Time `json:"created_at"`
	LastUsedAt time.Time `json:"last_used_at"`
}

// HandleDevices answers GET /app/me/sessions: the account's own live
// sessions, most recently used first (impersonation sessions are not listed).
func (s *Service) HandleDevices(w http.ResponseWriter, r *http.Request) error {
	a, _ := ActorFrom(r.Context())
	scope := a.Scope()
	scope.ReadOnly = true
	out := []Device{}
	err := db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error {
		rows, err := dbq.New(tx).ListAccountSessions(r.Context(), dbq.ListAccountSessionsParams{AccountID: a.AccountID, Now: s.now()})
		for _, row := range rows {
			d := Device{ID: row.ID, Current: row.ID == a.SessionID, CreatedAt: row.CreatedAt, LastUsedAt: row.LastUsedAt}
			if row.UserAgent != nil {
				d.UserAgent = *row.UserAgent
			}
			if row.Ip != nil {
				d.IP = row.Ip.String()
			}
			out = append(out, d)
		}
		return err
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]Device{"sessions": out})
}

// HandleRevokeDevice answers DELETE /app/me/sessions/{id}: it ends one of the
// account's other sessions (the current one ends with logout).
func (s *Service) HandleRevokeDevice(w http.ResponseWriter, r *http.Request) error {
	a, _ := ActorFrom(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	if id == a.SessionID {
		return httpx.BadRequest("current_session", "use logout to end this session")
	}
	err = db.InTx(r.Context(), s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		// Impersonations it parents end with it; rolled back below if the
		// session is not the account's.
		if _, err := EndImpersonations(r.Context(), tx, dbq.DeleteImpersonationsEndingParams{ParentID: &id}, "revoked"); err != nil {
			return err
		}
		n, err := q.DeleteAccountSession(r.Context(), dbq.DeleteAccountSessionParams{ID: id, AccountID: a.AccountID})
		if err != nil {
			return err
		}
		if n == 0 {
			return httpx.NotFound("not_found")
		}
		return insertAudit(r.Context(), q, &a.AccountID, "auth.session_revoked", &a.AccountID, map[string]any{"session": id})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// HandleRevokeOtherDevices answers POST /app/me/sessions/revoke-others: every
// session of the account except this one ends.
func (s *Service) HandleRevokeOtherDevices(w http.ResponseWriter, r *http.Request) error {
	a, _ := ActorFrom(r.Context())
	var n int64
	err := db.InTx(r.Context(), s.pool, a.Scope(), func(tx pgx.Tx) (err error) {
		q := dbq.New(tx)
		imps, err := EndImpersonations(r.Context(), tx, dbq.DeleteImpersonationsEndingParams{ImpersonatorID: &a.AccountID}, "revoked")
		if err != nil {
			return err
		}
		if n, err = q.DeleteOtherAccountSessions(r.Context(), dbq.DeleteOtherAccountSessionsParams{AccountID: a.AccountID, Keep: a.SessionID}); err != nil {
			return err
		}
		// "Sign out other devices" disconnects the AI clients too (MCP).
		if _, err := RevokeMCPGrants(r.Context(), q, MCPGrantFilter{AccountID: &a.AccountID}, MCPRevokedSessionsRevoked, &a.AccountID); err != nil {
			return err
		}
		n += int64(imps)
		return insertAudit(r.Context(), q, &a.AccountID, "auth.sessions_revoked", &a.AccountID, map[string]any{"count": n})
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]int64{"revoked": n})
}
