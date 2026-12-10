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
// an email goes out to the address's account when it is active (or a student
// in her own deletion's grace), at most once per ResetCooldown.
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
	// Per address and per (address, IP), alike whether it has an account
	// (SG-T02h): one IP cannot use up an address's resets.
	if _, err := s.emails.request(email, s.ipKey(r)); err != nil {
		return err
	}
	ctx := r.Context()
	start := time.Now()
	err := db.InTx(ctx, s.pool, db.Scope{}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		acct, err := q.GetGlobalAccountByEmail(ctx, email)
		if errors.Is(err, pgx.ErrNoRows) {
			return s.forgotStudents(ctx, tx, email)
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

// DeletionGrace is how long a student's account stays frozen for deletion
// (M1-T23b); signing in or resetting the password meanwhile cancels it.
const DeletionGrace = 7 * 24 * time.Hour

// resettable reports whether acct may reset its password: active, or a
// student frozen for her own deletion within DeletionGrace (the reset
// cancels it). A deletion the staff scheduled (DR-T01s) is never cancelled
// by a reset: no link, and an earlier one no longer works.
func resettable(acct dbq.Account, now time.Time) bool {
	switch acct.Status {
	case "active":
		return true
	case "pending_deletion":
		return acct.Kind == db.RoleStudent && acct.DeletionSource == nil && acct.DeletionRequestedAt != nil && now.Sub(*acct.DeletionRequestedAt) < DeletionGrace
	}
	return false
}

// forgotStudents sends a reset link to the student account of email when it
// is active, or frozen for deletion within its grace (M1-T23b).
func (s *Service) forgotStudents(ctx context.Context, tx pgx.Tx, email string) error {
	q := dbq.New(tx)
	rows, err := q.StudentLogins(ctx, email)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.Status != "active" && r.Status != "pending_deletion" {
			continue
		}
		// The account's own scope, to read it and write its reset and audit.
		if _, err := tx.Exec(ctx, `SELECT set_config('app.account_id', $1, true), set_config('app.org_id', $2, true)`,
			r.ID.String(), r.OrgID.String()); err != nil {
			return err
		}
		recent, err := q.RecentPasswordReset(ctx, dbq.RecentPasswordResetParams{AccountID: r.ID, Since: s.now().Add(-ResetCooldown)})
		if err != nil {
			return err
		}
		if recent {
			continue
		}
		acct, err := q.GetAccount(ctx, r.ID)
		if err != nil {
			return err
		}
		if !resettable(acct, s.now()) {
			continue
		}
		if err := s.issueReset(ctx, tx, acct, nil); err != nil {
			return err
		}
		if err := insertAudit(ctx, q, nil, "auth.password_reset_requested", &acct.ID, nil); err != nil {
			return err
		}
	}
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
	check := func(tx pgx.Tx) (dbq.PasswordReset, dbq.Account, error) {
		q := dbq.New(tx)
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
		// The link names the account: read it in its own scope (a student's
		// row is visible only to itself or its org).
		if _, err := tx.Exec(ctx, `SELECT set_config('app.account_id', $1, true)`, pr.AccountID.String()); err != nil {
			return pr, dbq.Account{}, err
		}
		acct, err := q.GetAccount(ctx, pr.AccountID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !resettable(acct, s.now())) {
			return pr, acct, errReset("reset_not_found")
		}
		return pr, acct, err
	}
	// The link is checked before the (slow) hash, and again under a lock.
	var acct dbq.Account
	// Not read-only: the check locks the row (released at once).
	err := db.InTx(ctx, s.pool, db.Scope{}, func(tx pgx.Tx) (err error) {
		_, acct, err = check(tx)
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
		pr, a, err := check(tx)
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
		// An address never confirmed may carry someone else's Google identity.
		if _, err := q.DropUnverifiedAccountGoogle(ctx, pr.AccountID); err != nil {
			return err
		}
		// The link came to the address: it is the account holder's.
		if _, err := q.MarkEmailVerified(ctx, dbq.MarkEmailVerifiedParams{Now: &now, ID: pr.AccountID}); err != nil {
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
		// A student frozen for deletion gets the account back (M1-T23b), on
		// the database's clock like a login; past the grace, the purge may
		// have begun: the link no longer works.
		if a.Status == "pending_deletion" {
			c, err := q.CancelStudentDeletion(ctx, dbq.CancelStudentDeletionParams{ID: a.ID, OrgID: a.OrgID})
			if err != nil {
				return err
			}
			if c == 0 {
				return errReset("reset_not_found")
			}
			if err := insertAuditIn(ctx, q, a.OrgID, &pr.AccountID, "student.deletion_cancelled", &pr.AccountID, map[string]any{"by": "password_reset"}); err != nil {
				return err
			}
		}
		return insertAudit(ctx, q, &pr.AccountID, "auth.password_reset", &pr.AccountID, map[string]any{"sessions_ended": n + int64(imps)})
	})
	if err != nil {
		return err
	}
	// The mailbox's holder is back in: the address's sign-in failures go.
	s.emails.passwordReset(acct.Email)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ipKey is the rate-limit key of the request's client IP ("unknown" when
// none is found).
func (s *Service) ipKey(r *http.Request) string {
	if ip, ok := ClientIP(r, s.cfg.TrustProxyHeaders); ok {
		return LimitKey(ip)
	}
	return "unknown"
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
