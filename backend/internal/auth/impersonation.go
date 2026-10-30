package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Read-only impersonation (ROADMAP M0-T20, docs/specs/impersonation.md):
//
//	POST /app/auth/reauth                 HandleReauth   {password} -> 204 (Self)
//	POST /app/admin/impersonations        HandleStartImpersonation {account_id, org_id, reason} -> 200 {account} (Platform)
//	POST /app/auth/impersonation/stop     HandleStopImpersonation -> 200 {account} | 204 (Self, allowed during impersonation)
//
// Starting swaps the session cookie for a new impersonation session (the
// professor's account, the admin in impersonator_id) and parks the admin's own
// token in AdminCookieName, sent only to /app/auth/ (stop and logout). Stopping
// ends the impersonation session and puts the parked token back.

// AdminCookieName holds the admin's own session token during an impersonation.
const AdminCookieName = "kourassa_admin_session"

// adminCookiePath limits the parked token to the stop and logout routes.
const adminCookiePath = "/app/auth/"

// ReauthWindow is how recent a re-authentication must be to start an
// impersonation (Round 66).
const ReauthWindow = 5 * time.Minute

const maxReasonLen = 500

// MarkReauthenticated records that a's account proved its identity again on
// this session (now). The password route calls it; Google sign-in (M0-T15)
// calls it after an OIDC round trip with a fresh auth_time. Not for an
// impersonation session.
func (s *Service) MarkReauthenticated(ctx context.Context, a Actor, method string) error {
	if a.Impersonating() {
		return errors.New("auth: re-authentication on an impersonation session")
	}
	now := s.now()
	return db.InTx(ctx, s.pool, db.Scope{AccountID: a.AccountID, Role: a.Kind}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		n, err := q.MarkSessionReauthenticated(ctx, dbq.MarkSessionReauthenticatedParams{ID: a.SessionID, At: &now})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNoSession
		}
		return insertAudit(ctx, q, &a.AccountID, "auth.reauthenticated", &a.AccountID,
			map[string]any{"session": a.SessionID, "method": method})
	})
}

// HandleReauth answers POST /app/auth/reauth {password}: the signed-in account
// confirms its password. A wrong one is 403 wrong_password (not 401: the
// session itself is fine) and audited; attempts share the login rate limit.
func (s *Service) HandleReauth(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	a, _ := ActorFrom(r.Context())
	if ok, retry := s.limiter.Allow("reauth:" + a.AccountID.String()); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
		return httpx.TooManyRequests()
	}
	var in struct {
		Password string `json:"password"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Password == "" || len(in.Password) > maxLoginPasswordLen {
		return httpx.BadRequest("bad_request", "password is required")
	}
	ctx := r.Context()
	var acct dbq.Account
	scope := a.Scope()
	scope.ReadOnly = true
	err := db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) (err error) {
		acct, err = dbq.New(tx).GetAccount(ctx, a.AccountID)
		return err
	})
	if err != nil {
		return fmt.Errorf("reauth: read account: %w", err)
	}
	if acct.PasswordHash == nil {
		return httpx.BadRequest("no_password", "this account has no password")
	}
	ok, err := s.hasher.Verify(ctx, in.Password, *acct.PasswordHash)
	if err != nil && !errors.Is(err, errBadHash) {
		return fmt.Errorf("reauth: verify password of %s: %w", acct.ID, err)
	}
	if !ok {
		s.auditReauthFailure(ctx, a)
		return httpx.Forbidden("wrong_password")
	}
	if err := s.MarkReauthenticated(ctx, a, "password"); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) auditReauthFailure(ctx context.Context, a Actor) {
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	err := db.InTx(actx, s.pool, db.Scope{AccountID: a.AccountID, Role: a.Kind}, func(tx pgx.Tx) error {
		return insertAudit(actx, dbq.New(tx), &a.AccountID, "auth.reauth_failed", &a.AccountID, map[string]any{"session": a.SessionID})
	})
	if err != nil {
		slog.ErrorContext(ctx, "audit reauth failure", "err", err)
	}
}

// validReason trims the impersonation reason and checks it: 1 to 500
// characters, no control characters.
func validReason(reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" || utf8.RuneCountInString(reason) > maxReasonLen || strings.ContainsFunc(reason, unicode.IsControl) {
		return "", httpx.BadRequest("invalid_reason", "a reason of 1 to 500 characters is required")
	}
	return reason, nil
}

// HandleStartImpersonation answers POST /app/admin/impersonations
// {account_id, org_id, reason} (Platform). It needs a re-authentication of
// the admin's session within ReauthWindow and spends it; the target is an
// active professor with an active membership in an org that is not archived
// (404 otherwise). The impersonation session ends with the admin's own
// session at the latest and never slides. Audit impersonation.started (meta:
// the impersonations row, which holds the reason, and the session).
func (s *Service) HandleStartImpersonation(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	a, _ := ActorFrom(r.Context())
	var in struct {
		AccountID uuid.UUID `json:"account_id"`
		OrgID     uuid.UUID `json:"org_id"`
		Reason    string    `json:"reason"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	reason, err := validReason(in.Reason)
	if err != nil {
		return err
	}
	adminCookie, err := r.Cookie(CookieName)
	if err != nil { // RequireSession found it; only a broken client gets here
		return httpx.Unauthorized("unauthenticated")
	}
	token, hash, err := newToken()
	if err != nil {
		return err
	}
	ctx := r.Context()
	now := s.now()
	var (
		imp        Actor
		adminExp   time.Time
		ip, haveIP = ClientIP(r, s.cfg.TrustProxyHeaders)
	)
	err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		since := now.Add(-ReauthWindow)
		var err error
		adminExp, err = q.SpendSessionReauth(ctx, dbq.SpendSessionReauthParams{ID: a.SessionID, Since: &since})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Forbidden("reauth_required")
		}
		if err != nil {
			return err
		}
		prof, err := q.GetProfessor(ctx, in.AccountID)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		}
		if err != nil {
			return err
		}
		if prof.Status != "active" {
			return httpx.Conflict("account_disabled", "this professor's account is disabled")
		}
		member, err := q.IsActiveMember(ctx, dbq.IsActiveMemberParams{OrgID: in.OrgID, ProfessorID: prof.ID})
		if err != nil {
			return err
		}
		org, err := q.GetOrg(ctx, in.OrgID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (!member || org.ArchivedAt != nil)) {
			return httpx.NotFound("not_found")
		}
		if err != nil {
			return err
		}
		p := dbq.CreateImpersonationSessionParams{
			ID: db.NewID(), AccountID: prof.ID, TokenHash: hash, ExpiresAt: adminExp, ActiveOrgID: &org.ID,
			ImpersonatorID: &a.AccountID, Reason: &reason, UserAgent: userAgent(r.UserAgent()), Now: now,
		}
		if haveIP {
			p.Ip = &ip
		}
		sess, err := q.CreateImpersonationSession(ctx, p)
		if err != nil {
			return err
		}
		impID := db.NewID()
		if err := q.InsertImpersonation(ctx, dbq.InsertImpersonationParams{
			ID: impID, AdminID: a.AccountID, AccountID: prof.ID, OrgID: org.ID, SessionID: sess.ID, Reason: reason,
		}); err != nil {
			return err
		}
		imp = actorOf(prof, org.ID)
		imp.SessionID, imp.ExpiresAt, imp.ImpersonatorID = sess.ID, sess.ExpiresAt, a.AccountID
		return insertOrgAudit(ctx, q, a.AccountID, org.ID, "impersonation.started", prof.ID,
			map[string]any{"impersonation": impID, "session": sess.ID})
	})
	if err != nil {
		return err
	}
	s.setCookie(w, token, imp.ExpiresAt)
	http.SetCookie(w, &http.Cookie{
		Name: AdminCookieName, Value: adminCookie.Value, Path: adminCookiePath,
		Expires: adminExp, MaxAge: max(int(adminExp.Sub(now).Seconds()), 1),
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteStrictMode,
	})
	return httpx.JSON(w, http.StatusOK, viewOf(imp))
}

// HandleStopImpersonation answers POST /app/auth/impersonation/stop (Self,
// on the impersonation write allow-list): it ends the impersonation session
// (audit impersonation.stopped) and restores the admin's own session from the
// parked cookie, answering 200 {account} as GET /app/me; 204 when that
// session is gone (the admin signs in again). 409 not_impersonating outside
// an impersonation.
func (s *Service) HandleStopImpersonation(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	a, _ := ActorFrom(r.Context())
	if !a.Impersonating() {
		return httpx.Conflict("not_impersonating", "this session is not an impersonation")
	}
	ctx := r.Context()
	err := db.InTx(ctx, s.pool, adminScope(a.ImpersonatorID, a.ActiveOrgID), func(tx pgx.Tx) error {
		n, err := dbq.New(tx).DeleteImpersonationSession(ctx, a.SessionID)
		if err != nil || n == 0 {
			return err // already ended (a concurrent stop or logout): nothing to audit
		}
		return auditImpersonationEnd(ctx, tx, a.ImpersonatorID, a.ActiveOrgID, a.AccountID, a.SessionID, "stop")
	})
	if err != nil {
		return err
	}
	s.clearCookie(w)
	s.clearAdminCookie(w)
	if c, err := r.Cookie(AdminCookieName); err == nil {
		admin, err := s.Peek(ctx, c.Value)
		switch {
		case errors.Is(err, ErrNoSession):
		case err != nil:
			return err
		case admin.AccountID == a.ImpersonatorID && !admin.Impersonating():
			s.setCookie(w, c.Value, admin.ExpiresAt)
			return httpx.JSON(w, http.StatusOK, viewOf(admin))
		}
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) clearAdminCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: AdminCookieName, Value: "", Path: adminCookiePath, MaxAge: -1,
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteStrictMode,
	})
}

// adminScope is the writable scope the support session's own records use:
// the impersonating admin, in the impersonated org (audit_log admits an org
// row from the admin role). Never used to serve the impersonation's reads.
func adminScope(admin, org uuid.UUID) db.Scope {
	return db.Scope{OrgID: org, AccountID: admin, Role: db.RolePlatformAdmin}
}

// auditImpersonationEnd writes impersonation.stopped in tx, as the admin.
// via says how it ended (stop, logout). The transaction may run with another
// scope (logout has none), so it switches to adminScope first.
func auditImpersonationEnd(ctx context.Context, tx pgx.Tx, admin, org, account, session uuid.UUID, via string) error {
	if _, err := tx.Exec(ctx, `SELECT set_config('app.org_id', $1, true), set_config('app.account_id', $2, true),
		set_config('app.role', $3, true)`, org.String(), admin.String(), db.RolePlatformAdmin); err != nil {
		return err
	}
	return insertOrgAudit(ctx, dbq.New(tx), admin, org, "impersonation.stopped", account,
		map[string]any{"session": session, "via": via})
}

// insertOrgAudit writes an audit row of org by actor about an account.
func insertOrgAudit(ctx context.Context, q *dbq.Queries, actor, org uuid.UUID, action string, target uuid.UUID, meta map[string]any) error {
	b, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	t := "account"
	return q.InsertAudit(ctx, dbq.InsertAuditParams{
		ID: db.NewID(), OrgID: &org, ActorID: &actor, Action: action, TargetType: &t, TargetID: &target, Meta: b,
	})
}
