package auth

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
)

const (
	// ResetTTL is how long a reset link works (once).
	ResetTTL = 30 * time.Minute
	// ResetCooldown: at most one self-service reset email per account in this
	// window, whatever the number of requests.
	ResetCooldown = time.Minute
	// ForgotMinDuration: the forgot answer never comes sooner, so a known
	// address (a row, a job and an audit insert) cannot be told from an
	// unknown one by timing.
	ForgotMinDuration = 250 * time.Millisecond
)

// limitReset applies the per-IP limit of the reset endpoints.
func (s *Service) limitReset(w http.ResponseWriter, r *http.Request) error {
	key := "unknown"
	if ip, ok := ClientIP(r, s.cfg.TrustProxyHeaders); ok {
		key = LimitKey(ip)
	}
	if ok, retry := s.resetLimiter.Allow(key); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
		return httpx.TooManyRequests()
	}
	return nil
}

// issueReset creates a reset link for acct and queues its email, in the
// caller's transaction (tx: the email exists only if the link does).
func (s *Service) issueReset(ctx context.Context, tx pgx.Tx, acct dbq.Account, requestedBy *uuid.UUID) error {
	token, hash, err := newToken()
	if err != nil {
		return err
	}
	q := dbq.New(tx)
	if _, err := q.CreatePasswordReset(ctx, dbq.CreatePasswordResetParams{
		ID: db.NewID(), AccountID: acct.ID, TokenHash: hash, ExpiresAt: s.now().Add(ResetTTL), RequestedBy: requestedBy,
	}); err != nil {
		return err
	}
	_, err = mailer.Enqueue(ctx, tx, mailer.Payload{
		Template: "password_reset", To: acct.Email, Locale: acct.Locale,
		Data: map[string]string{
			// The token is in the fragment: it never reaches an access log.
			"url":     strings.TrimRight(s.cfg.PublicBaseURL, "/") + "/reset#" + token,
			"minutes": strconv.Itoa(int(ResetTTL / time.Minute)),
		},
	})
	return err
}

// HandleForgot answers POST /public/password/forgot {email}. The answer is
// the same 202 whether or not the address has an account (no enumeration);
// an email goes out only to an active global account (professors and the
// admin; students log in per org from M1-T04), at most once per
// ResetCooldown.
func (s *Service) HandleForgot(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	if err := s.limitReset(w, r); err != nil {
		return err
	}
	var in struct {
		Email string `json:"email"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	email := strings.TrimSpace(in.Email)
	if email == "" || len(email) > maxEmailLen {
		return httpx.BadRequest("invalid_email", "an email address is required")
	}
	ctx := r.Context()
	start := time.Now()
	err := db.InTx(ctx, s.pool, db.Scope{}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		acct, err := q.GetGlobalAccountByEmail(ctx, email)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if acct.Status != "active" {
			return nil
		}
		recent, err := q.RecentPasswordReset(ctx, dbq.RecentPasswordResetParams{AccountID: acct.ID, Since: s.now().Add(-ResetCooldown)})
		if err != nil || recent {
			return err
		}
		if err := s.issueReset(ctx, tx, acct, nil); err != nil {
			return err
		}
		// Anonymous request: no actor, the account is the target.
		return insertAudit(ctx, q, nil, "auth.password_reset_requested", &acct.ID, nil)
	})
	if err != nil {
		return err
	}
	if wait := ForgotMinDuration - time.Since(start); wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	w.WriteHeader(http.StatusAccepted)
	return nil
}

func errReset(code string) error {
	if code == "reset_not_found" {
		return httpx.NotFound(code)
	}
	return &httpx.Error{Status: http.StatusGone, Code: code, Message: "this reset link no longer works"}
}

// HandleReset answers POST /public/password/reset {token, password}: the new
// password replaces the old one, every open reset link of the account is
// spent, and every session of the account ends (the professor signs in again).
func (s *Service) HandleReset(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	if err := s.limitReset(w, r); err != nil {
		return err
	}
	var in struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Token == "" || len(in.Token) > 100 {
		return errReset("reset_not_found")
	}
	ctx := r.Context()
	check := func(q *dbq.Queries) (dbq.PasswordReset, dbq.Account, error) {
		pr, err := q.GetPasswordResetForUpdate(ctx, hashToken(in.Token))
		if errors.Is(err, pgx.ErrNoRows) {
			return pr, dbq.Account{}, errReset("reset_not_found")
		}
		if err != nil {
			return pr, dbq.Account{}, err
		}
		switch {
		case pr.UsedAt != nil:
			return pr, dbq.Account{}, errReset("reset_used")
		case !s.now().Before(pr.ExpiresAt):
			return pr, dbq.Account{}, errReset("reset_expired")
		}
		acct, err := q.GetAccount(ctx, pr.AccountID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && acct.Status != "active") {
			return pr, acct, errReset("reset_not_found")
		}
		return pr, acct, err
	}
	// The link is checked before the (slow) hash, and again under a lock.
	var acct dbq.Account
	// Not read-only: the check locks the row (released at once).
	err := db.InTx(ctx, s.pool, db.Scope{}, func(tx pgx.Tx) (err error) {
		_, acct, err = check(dbq.New(tx))
		return err
	})
	if err != nil {
		return err
	}
	if err := ValidatePassword(in.Password); err != nil {
		return httpx.BadRequest("invalid_password", err.Error())
	}
	hash, err := s.hasher.Hash(ctx, in.Password)
	if err != nil {
		return err
	}
	// The account's own scope: accounts RLS lets it update its row.
	scope := db.Scope{AccountID: acct.ID, Role: acct.Kind}
	if acct.OrgID != nil {
		scope.OrgID = *acct.OrgID
	}
	err = db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		pr, a, err := check(q)
		if err != nil {
			return err
		}
		if a.ID != acct.ID {
			return errReset("reset_not_found")
		}
		if n, err := q.SetAccountPassword(ctx, dbq.SetAccountPasswordParams{ID: pr.AccountID, PasswordHash: &hash}); err != nil || n != 1 {
			if err == nil {
				err = errors.New("password not updated")
			}
			return err
		}
		now := s.now()
		if err := q.SpendPasswordResets(ctx, dbq.SpendPasswordResetsParams{AccountID: pr.AccountID, Now: &now}); err != nil {
			return err
		}
		imps, err := EndImpersonations(ctx, tx, dbq.DeleteImpersonationsEndingParams{AccountID: &pr.AccountID, ImpersonatorID: &pr.AccountID}, "reset")
		if err != nil {
			return err
		}
		n, err := q.DeleteAllAccountSessions(ctx, pr.AccountID)
		if err != nil {
			return err
		}
		return insertAudit(ctx, q, &pr.AccountID, "auth.password_reset", &pr.AccountID, map[string]any{"sessions_ended": n + int64(imps)})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// HandleAdminReset answers POST /app/admin/professors/{accountId}/password-reset
// (Platform): the admin sends a reset link to an active professor. No
// cooldown: the admin acts on a support request.
func (s *Service) HandleAdminReset(w http.ResponseWriter, r *http.Request) error {
	a, _ := ActorFrom(r.Context())
	id, err := uuid.Parse(r.PathValue("accountId"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	ctx := r.Context()
	err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		acct, err := q.GetAccount(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (acct.Kind != db.RoleProfessor || acct.OrgID != nil)) {
			return httpx.NotFound("not_found")
		}
		if err != nil {
			return err
		}
		if acct.Status != "active" {
			return httpx.Conflict("account_disabled", "this professor's account is disabled")
		}
		if err := s.issueReset(ctx, tx, acct, &a.AccountID); err != nil {
			return err
		}
		return insertAudit(ctx, q, &a.AccountID, "auth.password_reset_sent", &acct.ID, nil)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusAccepted)
	return nil
}
