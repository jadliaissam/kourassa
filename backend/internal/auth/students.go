package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/big"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
)

// Student accounts (M1-T04a): one per org (ROADMAP 2.4). A student signs up
// from a class's join link or code, which fixes the org, verifies the address
// with a 6-digit code or a link, and logs in with email and password. Google
// sign-in and linking come with M1-T04b. Spec: docs/specs/auth.md.

const (
	// VerifyTTL is how long a verification code and link work.
	VerifyTTL = 30 * time.Minute
	// VerifyResendCooldown is the resend throttle (ROADMAP 2.9: 1/min).
	VerifyResendCooldown = time.Minute
	// verifyMaxAttempts wrong codes spend a code: ask for a new one.
	verifyMaxAttempts = 5
	// verifyDailyAttempts caps wrong codes per account per day, across
	// resends: without it, a code a minute makes guessing practical.
	verifyDailyAttempts = 20
	// maxStudentLogins bounds the password checks one login can cause.
	maxStudentLogins = 5
	maxNameLen       = 200
)

// OrgChoice is one of a student's orgs, offered when a password matched
// accounts in several.
type OrgChoice struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// ChooseOrgError: the email and password matched several student accounts;
// the login is repeated with one of Orgs.
type ChooseOrgError struct{ Orgs []OrgChoice }

func (e *ChooseOrgError) Error() string { return "choose an org" }

// loginStudent is Login for an address without a global account (or whose
// global password did not match: fallback, which leaves the failure's audit
// to the caller): its student accounts (at most maxStudentLogins) are
// checked, and the active ones whose password matches are the candidates;
// org picks one.
func (s *Service) loginStudent(ctx context.Context, email, password string, org uuid.UUID, c Client, fallback bool) (Session, Actor, error) {
	var rows []dbq.StudentLoginsRow
	if err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) (err error) {
		rows, err = dbq.New(tx).StudentLogins(ctx, email)
		return err
	}); err != nil {
		return Session{}, Actor{}, fmt.Errorf("find student accounts: %w", err)
	}
	if len(rows) > maxStudentLogins {
		rows = rows[:maxStudentLogins]
	}
	if len(rows) == 0 {
		if fallback {
			return Session{}, Actor{}, ErrInvalidCredentials
		}
		// The same work as a real check: no account enumeration by timing.
		if err := s.hasher.VerifyDummy(ctx, password); err != nil {
			return Session{}, Actor{}, err
		}
		s.auditLoginFailure(ctx, nil, "unknown_account")
		return Session{}, Actor{}, ErrInvalidCredentials
	}
	var match []dbq.StudentLoginsRow
	var frozen *dbq.StudentLoginsRow
	checked := 0
	for _, r := range rows {
		if org != uuid.Nil && r.OrgID != org {
			continue
		}
		if r.PasswordHash == "" {
			continue // a Google-only account (M1-T04b)
		}
		checked++
		ok, err := s.hasher.Verify(ctx, password, r.PasswordHash)
		if errors.Is(err, errBadHash) {
			slog.ErrorContext(ctx, "stored password hash is malformed", "account", r.ID)
			continue
		} else if err != nil {
			return Session{}, Actor{}, fmt.Errorf("verify password of %s: %w", r.ID, err)
		}
		// A student who asked for deletion (M1-T23b) signs in to cancel it.
		if ok && (r.Status == "active" || r.Status == "pending_deletion") {
			match = append(match, r)
		} else if ok && r.Status == "deletion_scheduled" && frozen == nil {
			// A deletion the staff scheduled (DR-T01s): no sign-in during it,
			// and signing in never cancels it; it fails like a wrong password.
			frozen = &r
		}
	}
	if checked == 0 {
		// An org_id matching none of the accounts: the same work as an
		// unknown address, so the answer's timing tells nothing.
		if err := s.hasher.VerifyDummy(ctx, password); err != nil {
			return Session{}, Actor{}, err
		}
	}
	switch len(match) {
	case 0:
		switch {
		case fallback:
		case frozen != nil:
			s.auditLoginFailure(ctx, &dbq.Account{ID: frozen.ID}, "deletion_scheduled")
		default:
			s.auditLoginFailure(ctx, &dbq.Account{ID: rows[0].ID}, "bad_password")
		}
		return Session{}, Actor{}, ErrInvalidCredentials
	case 1:
	default:
		orgs := make([]OrgChoice, 0, len(match))
		for _, m := range match {
			orgs = append(orgs, OrgChoice{ID: m.OrgID, Name: m.OrgName})
		}
		return Session{}, Actor{}, &ChooseOrgError{Orgs: orgs}
	}
	if match[0].Status == "pending_deletion" {
		if err := s.cancelDeletion(ctx, match[0].ID, match[0].OrgID); err != nil {
			return Session{}, Actor{}, err
		}
	}
	acct, err := s.studentAccount(ctx, match[0].ID, match[0].OrgID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, Actor{}, ErrInvalidCredentials // purged meanwhile
	} else if err != nil {
		return Session{}, Actor{}, err
	}
	sess, a, err := s.StartSession(ctx, acct, c)
	if errors.Is(err, ErrAccountInactive) {
		s.auditLoginFailure(ctx, &acct, "inactive")
		return Session{}, Actor{}, ErrInvalidCredentials
	}
	return sess, a, err
}

// cancelDeletion gives back a student's account frozen for deletion (M1-T23b):
// the password just proved it is theirs. The purge locks the row too; if it
// ran first, nothing is left to cancel and the login fails.
func (s *Service) cancelDeletion(ctx context.Context, id, org uuid.UUID) error {
	return db.InTx(ctx, s.pool, db.Scope{OrgID: org, AccountID: id, Role: db.RoleStudent}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		n, err := q.CancelStudentDeletion(ctx, dbq.CancelStudentDeletionParams{ID: id, OrgID: &org})
		if err != nil || n == 0 {
			return err
		}
		return insertAuditIn(ctx, q, &org, &id, "student.deletion_cancelled", &id, nil)
	})
}

// studentAccount reads a student's account in its own scope.
func (s *Service) studentAccount(ctx context.Context, id, org uuid.UUID) (acct dbq.Account, err error) {
	err = db.InTx(ctx, s.pool, db.Scope{OrgID: org, AccountID: id, Role: db.RoleStudent, ReadOnly: true}, func(tx pgx.Tx) error {
		acct, err = dbq.New(tx).GetAccount(ctx, id)
		return err
	})
	return acct, err
}

// limitSignup applies the per-IP limit to the anonymous student routes
// (class lookup, signup, link verification): the login limit.
func (s *Service) limitSignup(w http.ResponseWriter, r *http.Request) error {
	key := "unknown"
	if ip, ok := ClientIP(r, s.cfg.TrustProxyHeaders); ok {
		key = LimitKey(ip)
	}
	if ok, retry := s.signupLimiter.Allow(key); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
		return httpx.TooManyRequests()
	}
	return nil
}

// JoinClass is what a join code opens, as the signup page shows it.
type JoinClass struct {
	ClassTitle    string `json:"class_title"`
	OrgName       string `json:"org_name"`
	ProfessorName string `json:"professor_name"`
	// OrgLogoURL and BannerURL (MD-T01s): the org's logo, and the banner
	// of the class, else its course, else its org; null when none.
	OrgLogoURL *string `json:"org_logo_url"`
	BannerURL  *string `json:"banner_url"`
}

// joinClass is the lookup's answer for c, its media signed.
func (s *Service) joinClass(c dbq.ClassByJoinCodeRow) JoinClass {
	j := JoinClass{ClassTitle: c.ClassTitle, OrgName: c.OrgName, ProfessorName: c.ProfessorName}
	if s.media == nil {
		return j
	}
	j.OrgLogoURL = s.media.OrgMediaURL(c.OrgID, mediaID(c.OrgLogoFileID))
	j.BannerURL = s.media.OrgMediaURL(c.OrgID, mediaID(c.ClassBannerFileID))
	if j.BannerURL == nil {
		j.BannerURL = s.media.ProfessorMediaURL(c.CourseOwnerID, mediaID(c.CourseBannerFileID))
	}
	if j.BannerURL == nil {
		j.BannerURL = s.media.OrgMediaURL(c.OrgID, mediaID(c.OrgBannerFileID))
	}
	return j
}

// mediaID parses a media id a definer returns as text ("" for none).
func mediaID(s string) *uuid.UUID {
	id, err := uuid.Parse(s)
	if err != nil {
		return nil
	}
	return &id
}

func (s *Service) classByCode(ctx context.Context, code string) (row dbq.ClassByJoinCodeRow, err error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if len(code) != 8 {
		return row, httpx.NotFound("invalid_code")
	}
	err = db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) error {
		row, err = dbq.New(tx).ClassByJoinCode(ctx, code)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return row, httpx.NotFound("invalid_code")
	}
	return row, err
}

// HandleJoinLookup answers POST /public/classes/lookup {code}: the class a
// join code opens (its joining open, the class and org not archived), or 404
// invalid_code. The signup page shows it; the join flow (M1-T05) too.
func (s *Service) HandleJoinLookup(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	if err := s.limitSignup(w, r); err != nil {
		return err
	}
	var in struct {
		Code string `json:"code"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	c, err := s.classByCode(r.Context(), in.Code)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]JoinClass{"class": s.joinClass(c)})
}

type signupBody struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Locale   string `json:"locale"`
}

// HandleSignup answers POST /public/students/signup {code, name, email,
// password, locale}: a student account in the org of the class the code
// opens, unverified, signed in, with the verification email queued. 201
// {account}. An address that already has an account in that org: 409
// email_taken (log in instead).
func (s *Service) HandleSignup(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	if err := s.limitSignup(w, r); err != nil {
		return err
	}
	var in signupBody
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	in.Name, in.Email = strings.Join(strings.Fields(in.Name), " "), strings.TrimSpace(in.Email)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > maxNameLen || !utf8.ValidString(in.Name) {
		return httpx.BadRequest("invalid_name", "a name of 1 to 200 characters is required")
	}
	if a, err := mail.ParseAddress(in.Email); err != nil || a.Address != in.Email || len(in.Email) > maxEmailLen {
		return httpx.BadRequest("invalid_email", "a valid email address is required")
	}
	if err := ValidatePassword(in.Password); err != nil {
		return httpx.BadRequest("weak_password", err.Error())
	}
	locale := mailer.NormalizeLocale(in.Locale)
	ctx := r.Context()
	class, err := s.classByCode(ctx, in.Code)
	if err != nil {
		return err
	}
	hash, err := s.HashPassword(ctx, in.Password)
	if err != nil {
		return err
	}
	var acct dbq.Account
	err = db.InTx(ctx, s.pool, db.Scope{OrgID: class.OrgID}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		var err error
		acct, err = q.CreatePasswordAccount(ctx, dbq.CreatePasswordAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &class.OrgID,
			Email: in.Email, PasswordHash: &hash, DisplayName: in.Name, Locale: &locale})
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23505" {
			return httpx.Conflict("email_taken", "this address already has an account here: log in instead")
		} else if err != nil {
			return err
		}
		if err := s.issueVerification(ctx, tx, acct); err != nil {
			return err
		}
		return insertAuditIn(ctx, q, &class.OrgID, &acct.ID, "student.signed_up", &acct.ID, map[string]any{"class": class.ClassID})
	})
	if err != nil {
		return err
	}
	c := Client{UserAgent: r.UserAgent()}
	if ip, ok := ClientIP(r, s.cfg.TrustProxyHeaders); ok {
		c.IP = &ip
	}
	sess, actor, err := s.StartSession(ctx, acct, c)
	if err != nil {
		return err
	}
	s.setCookie(w, sess.Token, sess.ExpiresAt)
	return s.writeAccount(w, r.Context(), http.StatusCreated, actor)
}

func verifyHash(account uuid.UUID, code string) []byte {
	h := sha256.Sum256([]byte(account.String() + ":" + code))
	return h[:]
}

func sixDigits() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// issueVerification spends the account's open codes, creates a code and a
// link and queues the email, in the caller's transaction.
func (s *Service) issueVerification(ctx context.Context, tx pgx.Tx, acct dbq.Account) error {
	code, err := sixDigits()
	if err != nil {
		return err
	}
	token, tokenHash, err := newToken()
	if err != nil {
		return err
	}
	q := dbq.New(tx)
	now := s.now()
	if err := q.SpendEmailVerifications(ctx, dbq.SpendEmailVerificationsParams{Now: &now, AccountID: acct.ID}); err != nil {
		return err
	}
	if _, err := q.CreateEmailVerification(ctx, dbq.CreateEmailVerificationParams{ID: db.NewID(), AccountID: acct.ID,
		CodeHash: verifyHash(acct.ID, code), TokenHash: tokenHash, ExpiresAt: now.Add(VerifyTTL)}); err != nil {
		return err
	}
	_, err = mailer.Enqueue(ctx, tx, mailer.Payload{Template: "verify_email", To: acct.Email, Locale: acct.Locale, Data: map[string]string{
		"code": code,
		// The token is in the fragment: it never reaches an access log.
		"url":     strings.TrimRight(s.cfg.PublicBaseURL, "/") + "/verify-email#" + token,
		"minutes": strconv.Itoa(int(VerifyTTL / time.Minute)),
	}})
	return err
}

func errVerify(code string) error {
	switch code {
	case "verify_expired":
		return &httpx.Error{Status: http.StatusGone, Code: code, Message: "this code no longer works: ask for a new one"}
	case "wrong_code":
		return httpx.BadRequest(code, "this is not the code we sent")
	}
	return httpx.NotFound(code)
}

// markVerified sets the account verified and spends its codes, in its scope.
func (s *Service) markVerified(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	q := dbq.New(tx)
	now := s.now()
	if _, err := q.MarkEmailVerified(ctx, dbq.MarkEmailVerifiedParams{Now: &now, ID: id}); err != nil {
		return err
	}
	if err := q.SpendEmailVerifications(ctx, dbq.SpendEmailVerificationsParams{Now: &now, AccountID: id}); err != nil {
		return err
	}
	return insertAudit(ctx, q, &id, "auth.email_verified", &id, nil)
}

// HandleVerifyCode answers POST /app/me/email/verify {code}: the signed-in
// account's open code. 200 {account}; 400 wrong_code (the code counts an
// attempt; after verifyMaxAttempts it is spent), 410 verify_expired (no open
// code: ask for a new one). Already verified: 200.
func (s *Service) HandleVerifyCode(w http.ResponseWriter, r *http.Request) error {
	a, _ := ActorFrom(r.Context())
	var in struct {
		Code string `json:"code"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if a.EmailVerified {
		return s.writeAccount(w, r.Context(), http.StatusOK, a)
	}
	code := strings.Join(strings.Fields(in.Code), "")
	ctx := r.Context()
	wrong := false
	err := db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		tries, err := q.EmailVerificationAttemptsSince(ctx, dbq.EmailVerificationAttemptsSinceParams{AccountID: a.AccountID, Since: s.now().Add(-24 * time.Hour)})
		if err != nil {
			return err
		}
		if tries >= verifyDailyAttempts {
			return &httpx.Error{Status: http.StatusTooManyRequests, Code: "verify_locked", Message: "too many wrong codes today: use the link in the email or try tomorrow"}
		}
		v, err := q.OpenEmailVerificationForUpdate(ctx, dbq.OpenEmailVerificationForUpdateParams{AccountID: a.AccountID, Now: s.now()})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && v.Attempts >= verifyMaxAttempts) {
			return errVerify("verify_expired")
		} else if err != nil {
			return err
		}
		if len(code) != 6 || subtle.ConstantTimeCompare(verifyHash(a.AccountID, code), v.CodeHash) != 1 {
			// Committed: the attempt counts even though the answer is an error.
			wrong = true
			return q.CountEmailVerificationAttempt(ctx, v.ID)
		}
		return s.markVerified(ctx, tx, a.AccountID)
	})
	if err != nil {
		return err
	}
	if wrong {
		return errVerify("wrong_code")
	}
	a.EmailVerified = true
	return s.writeAccount(w, r.Context(), http.StatusOK, a)
}

// HandleVerifyLink answers POST /public/email/verify {token}: the link from
// the email, opened with or without a session. 204; 404 verify_not_found,
// 410 verify_expired (used or past its 30 minutes).
func (s *Service) HandleVerifyLink(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	if err := s.limitSignup(w, r); err != nil {
		return err
	}
	var in struct {
		Token string `json:"token"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Token == "" || len(in.Token) > 128 {
		return errVerify("verify_not_found")
	}
	ctx := r.Context()
	// A first read finds the account; the second, in its scope, locks the row.
	var v dbq.EmailVerification
	err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) (err error) {
		v, err = dbq.New(tx).EmailVerificationByToken(ctx, hashToken(in.Token))
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return errVerify("verify_not_found")
	} else if err != nil {
		return err
	}
	if v.UsedAt != nil || !v.ExpiresAt.After(s.now()) {
		return errVerify("verify_expired")
	}
	// The account's own scope (its org from the account row the link names).
	err = db.InTx(ctx, s.pool, db.Scope{AccountID: v.AccountID}, func(tx pgx.Tx) error {
		acct, err := dbq.New(tx).GetAccount(ctx, v.AccountID)
		if err != nil {
			return err
		}
		if acct.Status != "active" {
			return errVerify("verify_not_found")
		}
		if _, err := tx.Exec(ctx, `SELECT set_config('app.org_id', $1, true)`, orgString(acct.OrgID)); err != nil {
			return err
		}
		// Spent between the two reads (another click): the same answer.
		cur, err := dbq.New(tx).EmailVerificationByTokenForUpdate(ctx, hashToken(in.Token))
		if err != nil {
			return err
		}
		if cur.UsedAt != nil || !cur.ExpiresAt.After(s.now()) {
			return errVerify("verify_expired")
		}
		return s.markVerified(ctx, tx, v.AccountID)
	})
	if errors.Is(err, pgx.ErrNoRows) { // pruned between the two reads
		return errVerify("verify_not_found")
	} else if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func orgString(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return id.String()
}

// HandleVerifyResend answers POST /app/me/email/resend: a new code and link
// (the old ones stop working), at most one per VerifyResendCooldown (429
// with Retry-After). 204; already verified: 409 already_verified.
func (s *Service) HandleVerifyResend(w http.ResponseWriter, r *http.Request) error {
	a, _ := ActorFrom(r.Context())
	if a.EmailVerified {
		return httpx.Conflict("already_verified", "this address is already verified")
	}
	ctx := r.Context()
	err := db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		recent, err := q.RecentEmailVerification(ctx, dbq.RecentEmailVerificationParams{AccountID: a.AccountID, Since: s.now().Add(-VerifyResendCooldown)})
		if err != nil {
			return err
		}
		if recent {
			w.Header().Set("Retry-After", strconv.Itoa(int(VerifyResendCooldown/time.Second)))
			return httpx.TooManyRequests()
		}
		acct, err := q.GetAccount(ctx, a.AccountID)
		if err != nil {
			return err
		}
		return s.issueVerification(ctx, tx, acct)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
