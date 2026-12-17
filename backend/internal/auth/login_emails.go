package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
)

// Login emails (LE-T01s, docs/specs/auth.md "Login emails"). The signup
// address (accounts.email, the primary) is never removed: a platform admin
// may change it on an account without Google, and send its reset link. The
// admin may also add other addresses to a professor's or student's account;
// each signs in with its own password, set from a link sent to it (which
// proves the address), and changed later from the account page.

const (
	// MaxLoginEmails is how many login emails an account may hold besides
	// its primary address.
	MaxLoginEmails = 5
	// LoginEmailLinkTTL is how long the link sent to a new login email works
	// (once): it is the address's first password.
	LoginEmailLinkTTL = 72 * time.Hour
	// methodLoginEmail marks a sign-in by a login email in the audit.
	methodLoginEmail = "login_email"
)

// LoginEmail is a login email as the account page and the admin show it.
type LoginEmail struct {
	ID          uuid.UUID  `json:"id"`
	Email       string     `json:"email"`
	Verified    bool       `json:"verified"`
	HasPassword bool       `json:"has_password"`
	CreatedAt   time.Time  `json:"created_at"`
	VerifiedAt  *time.Time `json:"verified_at"`
	// From an official list: it waits for the account's yes and signs in
	// only once accepted (POST /app/me/emails/{emailId}/accept).
	Pending bool `json:"pending"`
}

func loginEmailOf(e dbq.AccountEmail) LoginEmail {
	return LoginEmail{ID: e.ID, Email: e.Email, Verified: e.VerifiedAt != nil, HasPassword: e.PasswordHash != nil,
		CreatedAt: e.CreatedAt, VerifiedAt: e.VerifiedAt}
}

// isProposed: the login email came from an official list and the account
// has not accepted it yet. It takes no link and no password until then.
func isProposed(ctx context.Context, q *dbq.Queries, accountID, emailID uuid.UUID) (bool, error) {
	proposed, err := q.ListProposedAccountEmails(ctx, accountID)
	return slices.Contains(proposed, emailID), err
}

// loginEmailsOf lists an account's login emails, the proposed ones marked.
func loginEmailsOf(ctx context.Context, q *dbq.Queries, accountID uuid.UUID) ([]LoginEmail, error) {
	rows, err := q.ListAccountEmails(ctx, accountID)
	if err != nil {
		return nil, err
	}
	proposed, err := q.ListProposedAccountEmails(ctx, accountID)
	if err != nil {
		return nil, err
	}
	out := make([]LoginEmail, 0, len(rows))
	for _, e := range rows {
		le := loginEmailOf(e)
		le.Pending = slices.Contains(proposed, e.ID)
		out = append(out, le)
	}
	return out, nil
}

// validAddress trims an address and checks it like the student sign-up.
func validAddress(s string) (string, error) {
	s = strings.TrimSpace(s)
	if a, err := mail.ParseAddress(s); err != nil || a.Address != s || len(s) > maxEmailLen {
		return "", httpx.BadRequest("invalid_email", "a valid email address is required")
	}
	return s, nil
}

func errEmailTaken() error {
	return httpx.Conflict("email_taken", "this address already belongs to an account")
}

// AddressInUse reports whether an address is a login email of any account
// or has an open professor invitation (addressInUse, now): a roster's
// prepared account refuses such an address.
func AddressInUse(ctx context.Context, tx pgx.Tx, email string) (bool, error) {
	return addressInUse(ctx, tx, email, time.Now())
}

// addressInUse reports whether an address is a login email of any account or
// has an open professor invitation: such an address is refused before the
// write (the unique indexes and the guard triggers decide a race).
func addressInUse(ctx context.Context, tx pgx.Tx, email string, now time.Time) (bool, error) {
	var used bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM account_emails e WHERE lower(e.email) = lower($1))
	                           OR app_email_has_open_invite($1, $2)`, email, now).Scan(&used)
	return used, err
}

func isUniqueViolation(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

// issueLoginEmailLink creates a link for login email e of acct and queues its
// email, in the caller's transaction: the first password's link (72 hours)
// while the address is unproven, else a reset link (ResetTTL).
func (s *Service) issueLoginEmailLink(ctx context.Context, tx pgx.Tx, acct dbq.Account, e dbq.AccountEmail, requestedBy *uuid.UUID) error {
	token, hash, err := newToken()
	if err != nil {
		return err
	}
	ttl, template := ResetTTL, "password_reset"
	if e.VerifiedAt == nil {
		ttl, template = LoginEmailLinkTTL, "login_email_added"
	}
	// One live link per address: a new one spends the earlier ones.
	now := s.now()
	if err := dbq.New(tx).SpendPasswordResets(ctx, dbq.SpendPasswordResetsParams{AccountID: acct.ID, Now: &now, AccountEmailID: &e.ID}); err != nil {
		return err
	}
	if _, err := dbq.New(tx).CreatePasswordReset(ctx, dbq.CreatePasswordResetParams{
		ID: db.NewID(), AccountID: acct.ID, TokenHash: hash, ExpiresAt: s.now().Add(ttl), RequestedBy: requestedBy, AccountEmailID: &e.ID,
	}); err != nil {
		return err
	}
	data := map[string]string{"url": strings.TrimRight(s.cfg.PublicBaseURL, "/") + "/reset#" + token}
	if template == "password_reset" {
		data["minutes"] = strconv.Itoa(int(ttl / time.Minute))
	} else {
		data["hours"] = strconv.Itoa(int(ttl / time.Hour))
	}
	_, err = mailer.Enqueue(ctx, tx, mailer.Payload{Template: template, To: e.Email, Locale: acct.Locale, Data: data})
	return err
}

// Outcomes of AttachLoginEmail.
const (
	// LoginEmailAdded: the address is now a login email of the account,
	// proposed: it signs in once the account accepts it.
	LoginEmailAdded = "added"
	// LoginEmailAlready: the account's primary address or one of its login
	// emails already; nothing changes.
	LoginEmailAlready = "already"
	// LoginEmailTaken: another account's address (primary or login email,
	// any institution) or an open invitation's; nothing changes.
	LoginEmailTaken = "taken"
	// LoginEmailLimit: the account holds MaxLoginEmails already.
	LoginEmailLimit = "limit"
	// LoginEmailInvalid: not a valid address.
	LoginEmailInvalid = "invalid"
	// LoginEmailInactive: the account is not active.
	LoginEmailInactive = "inactive"
)

// AttachLoginEmail adds email as a login email of acct inside the caller's
// transaction, with the admin's add's limit and uniqueness, for an address
// of the professor's official list once the professor confirmed the
// student's match (docs/specs/roster.md). No email is sent (owner,
// 2026-12-16): the address has no password until its holder asks for one
// with "forgot password" (forgotLoginEmail sends the first password's link).
// A refused address is an outcome (LoginEmail*), never an error, and changes
// nothing: the insert runs in a savepoint, so a lost race on the address
// leaves the caller's transaction usable. The row is set when added.
func AttachLoginEmail(ctx context.Context, tx pgx.Tx, acct dbq.Account, email string, by uuid.UUID, now time.Time) (string, *dbq.AccountEmail, error) {
	email, err := validAddress(email)
	if err != nil || !strings.Contains(email[strings.LastIndex(email, "@")+1:], ".") {
		return LoginEmailInvalid, nil, nil
	}
	if strings.EqualFold(email, acct.Email) {
		return LoginEmailAlready, nil, nil
	}
	if acct.Status != "active" {
		return LoginEmailInactive, nil, nil
	}
	q := dbq.New(tx)
	if err := q.LockAccountEmails(ctx, acct.ID); err != nil {
		return "", nil, err
	}
	own, err := q.ListAccountEmails(ctx, acct.ID)
	if err != nil {
		return "", nil, err
	}
	for _, e := range own {
		if strings.EqualFold(e.Email, email) {
			return LoginEmailAlready, nil, nil
		}
	}
	if len(own) >= MaxLoginEmails {
		return LoginEmailLimit, nil, nil
	}
	if used, err := addressInUse(ctx, tx, email, now); err != nil {
		return "", nil, err
	} else if used {
		return LoginEmailTaken, nil, nil
	}
	sp, err := tx.Begin(ctx)
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = sp.Rollback(ctx) }()
	e, err := dbq.New(sp).CreateAccountEmail(ctx, dbq.CreateAccountEmailParams{ID: db.NewID(), AccountID: acct.ID, Email: email, CreatedBy: &by})
	if isUniqueViolation(err) {
		// Another account's primary address (the guard trigger sees every
		// institution) or a concurrent add.
		return LoginEmailTaken, nil, sp.Rollback(ctx)
	} else if err != nil {
		return "", nil, err
	}
	// The professor wrote the list: the address signs in only once the
	// student accepts it (migration 00185).
	if err := dbq.New(sp).ProposeAccountEmail(ctx, e.ID); err != nil {
		return "", nil, err
	}
	if err := sp.Commit(ctx); err != nil {
		return "", nil, err
	}
	return LoginEmailAdded, &e, nil
}

// loginByEmail is Login for an address that is neither a global account's
// nor a student's: a login email. Only an active account signs in this way
// (a student frozen for her own deletion signs in with her primary address
// to cancel it).
func (s *Service) loginByEmail(ctx context.Context, email, password string, c Client) (Session, Actor, error) {
	var rows []dbq.LoginEmailRow
	if err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) (err error) {
		rows, err = dbq.New(tx).LoginEmail(ctx, email)
		return err
	}); err != nil {
		return Session{}, Actor{}, fmt.Errorf("find login email: %w", err)
	}
	if len(rows) == 0 {
		// The same work as a real check: no account enumeration by timing.
		if err := s.hasher.VerifyDummy(ctx, password); err != nil {
			return Session{}, Actor{}, err
		}
		s.auditLoginFailure(ctx, nil, "unknown_account")
		return Session{}, Actor{}, ErrInvalidCredentials
	}
	r := rows[0]
	ok := false
	if r.PasswordHash == "" { // the link was never used
		if err := s.hasher.VerifyDummy(ctx, password); err != nil {
			return Session{}, Actor{}, err
		}
	} else {
		var err error
		ok, err = s.hasher.Verify(ctx, password, r.PasswordHash)
		if errors.Is(err, errBadHash) { // corrupt row: fail like any other, after the same work
			slog.ErrorContext(ctx, "stored password hash is malformed", "account", r.AccountID, "login_email", r.EmailID)
			if err := s.hasher.VerifyDummy(ctx, password); err != nil {
				return Session{}, Actor{}, err
			}
		} else if err != nil {
			return Session{}, Actor{}, fmt.Errorf("verify password of %s: %w", r.AccountID, err)
		}
	}
	fail := func(reason string) (Session, Actor, error) {
		s.auditFailure(ctx, &r.AccountID, map[string]any{"reason": reason, "method": methodLoginEmail})
		return Session{}, Actor{}, ErrInvalidCredentials
	}
	switch {
	case !ok:
		return fail("bad_password")
	case r.Status != "active":
		return fail("inactive")
	}
	var acct dbq.Account
	var err error
	if r.OrgID != uuid.Nil {
		acct, err = s.studentAccount(ctx, r.AccountID, r.OrgID)
	} else {
		err = db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) (err error) {
			acct, err = dbq.New(tx).GetAccount(ctx, r.AccountID)
			return err
		})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, Actor{}, ErrInvalidCredentials // purged meanwhile
	} else if err != nil {
		return Session{}, Actor{}, err
	}
	c.Method, c.LoginEmailID = methodLoginEmail, &r.EmailID
	sess, a, err := s.StartSession(ctx, acct, c)
	if errors.Is(err, ErrAccountInactive) {
		return fail("inactive")
	} else if err == nil {
		s.upgradeLoginEmailHash(ctx, a, r, password)
	}
	return sess, a, err
}

// forgotLoginEmail sends a reset link to a login email whose account is
// active, at most once per ResetCooldown per address. The caller's
// transaction has no scope; each account's own is set to read and write.
func (s *Service) forgotLoginEmail(ctx context.Context, tx pgx.Tx, email string) error {
	q := dbq.New(tx)
	rows, err := q.LoginEmail(ctx, email)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.Status != "active" {
			continue
		}
		org := ""
		if r.OrgID != uuid.Nil {
			org = r.OrgID.String()
		}
		if _, err := tx.Exec(ctx, `SELECT set_config('app.account_id', $1, true), set_config('app.org_id', $2, true)`,
			r.AccountID.String(), org); err != nil {
			return err
		}
		recent, err := q.RecentPasswordReset(ctx, dbq.RecentPasswordResetParams{AccountID: r.AccountID, Since: s.now().Add(-ResetCooldown), AccountEmailID: &r.EmailID})
		if err != nil {
			return err
		}
		if recent {
			continue
		}
		acct, err := q.GetAccount(ctx, r.AccountID)
		if err != nil {
			return err
		}
		e, err := q.GetAccountEmail(ctx, dbq.GetAccountEmailParams{ID: r.EmailID, AccountID: r.AccountID})
		if err != nil {
			return err
		}
		if err := s.issueLoginEmailLink(ctx, tx, acct, e, nil); err != nil {
			return err
		}
		if err := insertAuditIn(ctx, q, acct.OrgID, nil, "auth.password_reset_requested", &acct.ID, map[string]any{"login_email": e.ID}); err != nil {
			return err
		}
	}
	return nil
}

// resetLoginEmail is HandleReset's write for a link sent to a login email:
// the address gets the password and is proven, its open links are spent, and
// the sessions signed in with it end. The account's other ways in stay as
// they are. It returns the address (whose sign-in failures go).
func (s *Service) resetLoginEmail(ctx context.Context, tx pgx.Tx, pr dbq.PasswordReset, a dbq.Account, hash string) (string, error) {
	q := dbq.New(tx)
	if a.Status != "active" {
		return "", errReset("reset_not_found")
	}
	e, err := q.GetAccountEmail(ctx, dbq.GetAccountEmailParams{ID: *pr.AccountEmailID, AccountID: pr.AccountID})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errReset("reset_not_found")
	} else if err != nil {
		return "", err
	}
	// Second guard: a link never reaches a proposed address, but a password
	// set there would sign in the moment the student accepts it.
	if p, err := isProposed(ctx, q, e.AccountID, e.ID); err != nil {
		return "", err
	} else if p {
		return "", errReset("reset_not_found")
	}
	now := s.now()
	if _, err := q.SetAccountEmailPassword(ctx, dbq.SetAccountEmailPasswordParams{PasswordHash: &hash, Now: &now, ID: e.ID, AccountID: e.AccountID}); err != nil {
		return "", err
	}
	if err := q.SpendPasswordResets(ctx, dbq.SpendPasswordResetsParams{AccountID: pr.AccountID, Now: &now, AccountEmailID: &e.ID}); err != nil {
		return "", err
	}
	n, err := q.DeleteLoginEmailSessions(ctx, dbq.DeleteLoginEmailSessionsParams{LoginEmailID: &e.ID, Keep: uuid.Nil})
	if err != nil {
		return "", err
	}
	// A password of the account changed: its AI clients lose access (MCP).
	if _, err := RevokeMCPGrants(ctx, q, MCPGrantFilter{AccountID: &pr.AccountID}, MCPRevokedPasswordReset, &pr.AccountID); err != nil {
		return "", err
	}
	return e.Email, insertAuditIn(ctx, q, a.OrgID, &pr.AccountID, "auth.password_reset", &pr.AccountID,
		map[string]any{"login_email": e.ID, "sessions_ended": n})
}

// ---- Platform admin -------------------------------------------------------

// AdminAccount is the account a platform admin manages the addresses of.
type AdminAccount struct {
	ID            uuid.UUID  `json:"id"`
	Kind          string     `json:"kind"`
	OrgID         *uuid.UUID `json:"org_id"`
	Email         string     `json:"email"`
	EmailVerified bool       `json:"email_verified"`
	Status        string     `json:"status"`
	GoogleLinked  bool       `json:"google_linked"`
	HasPassword   bool       `json:"has_password"`
}

// AccountLogins is the answer of the admin's routes: the account and its
// login emails.
type AccountLogins struct {
	Account AdminAccount `json:"account"`
	Emails  []LoginEmail `json:"emails"`
}

func adminAccountOf(a dbq.Account) AdminAccount {
	return AdminAccount{ID: a.ID, Kind: a.Kind, OrgID: a.OrgID, Email: a.Email, EmailVerified: a.EmailVerifiedAt != nil,
		Status: a.Status, GoogleLinked: a.GoogleSub != nil, HasPassword: a.PasswordHash != nil}
}

func accountLogins(ctx context.Context, q *dbq.Queries, a dbq.Account) (AccountLogins, error) {
	emails, err := loginEmailsOf(ctx, q, a.ID)
	if err != nil {
		return AccountLogins{}, err
	}
	return AccountLogins{Account: adminAccountOf(a), Emails: emails}, nil
}

// adminAccountTx runs fn as the platform admin over the professor or student
// account the URL's accountId names (404 for any other), in the account's
// institution for a student: there the admin may read and update it.
func (s *Service) adminAccountTx(r *http.Request, write bool, fn func(tx pgx.Tx, q *dbq.Queries, admin Actor, acct dbq.Account) error) error {
	admin, _ := ActorFrom(r.Context())
	id, err := uuid.Parse(r.PathValue("accountId"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	ctx := r.Context()
	scope := db.Scope{AccountID: admin.AccountID, Role: db.RolePlatformAdmin, ReadOnly: true}
	var home dbq.AccountHomeRow
	if err := db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) (err error) {
		home, err = dbq.New(tx).AccountHome(ctx, id)
		return err
	}); errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	} else if err != nil {
		return err
	}
	if home.Kind != db.RoleProfessor && home.Kind != db.RoleStudent {
		return httpx.NotFound("not_found")
	}
	scope.ReadOnly = !write
	scope.OrgID = home.OrgID
	return db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		acct, err := q.GetAccount(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		} else if err != nil {
			return err
		}
		return fn(tx, q, admin, acct)
	})
}

func requireActive(acct dbq.Account) error {
	if acct.Status != "active" {
		return httpx.Conflict("account_disabled", "this account is not active")
	}
	return nil
}

func requireNoGoogle(acct dbq.Account) error {
	if acct.GoogleSub != nil {
		return httpx.Conflict("google_account", "this account signs in with Google: its address cannot be changed or reset here")
	}
	return nil
}

// cooldown refuses a second link to the same address within ResetCooldown
// (429 with Retry-After).
func (s *Service) cooldown(ctx context.Context, q *dbq.Queries, acct uuid.UUID, email *uuid.UUID) error {
	recent, err := q.RecentPasswordReset(ctx, dbq.RecentPasswordResetParams{AccountID: acct, Since: s.now().Add(-ResetCooldown), AccountEmailID: email})
	if err != nil {
		return err
	}
	if recent {
		return httpx.RateLimited(ResetCooldown)
	}
	return nil
}

// HandleAdminLogins answers GET /app/admin/accounts/{accountId}/logins
// (Platform).
func (s *Service) HandleAdminLogins(w http.ResponseWriter, r *http.Request) error {
	var out AccountLogins
	err := s.adminAccountTx(r, false, func(_ pgx.Tx, q *dbq.Queries, _ Actor, acct dbq.Account) (err error) {
		out, err = accountLogins(r.Context(), q, acct)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, out)
}

// HandleAdminChangeEmail answers PUT /app/admin/accounts/{accountId}/email
// {email, send_reset} (Platform): the primary address of an active account
// without Google changes. The new address is unproven until a link or code
// sent to it is used; the codes and reset links sent to the old one stop
// working, every session of the account ends, and the old address is told.
// With send_reset, a reset link goes to the new address.
func (s *Service) HandleAdminChangeEmail(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Email     string `json:"email"`
		SendReset bool   `json:"send_reset"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	email, err := validAddress(in.Email)
	if err != nil {
		return err
	}
	ctx := r.Context()
	var out AccountLogins
	err = s.adminAccountTx(r, true, func(tx pgx.Tx, q *dbq.Queries, admin Actor, acct dbq.Account) error {
		if err := requireNoGoogle(acct); err != nil {
			return err
		}
		if err := requireActive(acct); err != nil {
			return err
		}
		if strings.EqualFold(acct.Email, email) {
			return httpx.BadRequest("same_email", "this is already the account's address")
		}
		if used, err := addressInUse(ctx, tx, email, s.now()); err != nil {
			return err
		} else if used {
			return errEmailTaken()
		}
		n, err := q.AdminSetAccountEmail(ctx, dbq.AdminSetAccountEmailParams{Email: email, ID: acct.ID})
		if isUniqueViolation(err) {
			return errEmailTaken()
		} else if err != nil {
			return err
		}
		if n != 1 { // Google linked meanwhile
			return httpx.Conflict("google_account", "this account signs in with Google: its address cannot be changed or reset here")
		}
		old := acct.Email
		if err := q.DeleteEmailVerifications(ctx, acct.ID); err != nil {
			return err
		}
		now := s.now()
		if err := q.SpendPasswordResets(ctx, dbq.SpendPasswordResetsParams{AccountID: acct.ID, Now: &now}); err != nil {
			return err
		}
		imps, err := EndImpersonations(ctx, tx, dbq.DeleteImpersonationsEndingParams{AccountID: &acct.ID, ImpersonatorID: &acct.ID}, "email_changed")
		if err != nil {
			return err
		}
		ended, err := q.DeleteAllAccountSessions(ctx, acct.ID)
		if err != nil {
			return err
		}
		if _, err := RevokeMCPGrants(ctx, q, MCPGrantFilter{AccountID: &acct.ID}, MCPRevokedEmailChanged, &admin.AccountID); err != nil {
			return err
		}
		if _, err := mailer.Enqueue(ctx, tx, mailer.Payload{Template: "email_changed", To: old, Locale: acct.Locale,
			Data: map[string]string{}}); err != nil {
			return err
		}
		acct, err = q.GetAccount(ctx, acct.ID)
		if err != nil {
			return err
		}
		if in.SendReset {
			if err := s.issueReset(ctx, tx, acct, &admin.AccountID); err != nil {
				return err
			}
		}
		if err := insertAuditIn(ctx, q, acct.OrgID, &admin.AccountID, "account.email_changed", &acct.ID,
			map[string]any{"sessions_ended": ended + int64(imps), "reset_sent": in.SendReset}); err != nil {
			return err
		}
		out, err = accountLogins(ctx, q, acct)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, out)
}

// HandleAdminSendReset answers POST /app/admin/accounts/{accountId}/password-reset
// (Platform): a reset link to the primary address of an active account
// without Google, at most once per ResetCooldown (429).
func (s *Service) HandleAdminSendReset(w http.ResponseWriter, r *http.Request) error {
	return s.adminSendReset(w, r, "")
}

// adminSendReset is HandleAdminSendReset; with kind set, the account must be
// of that kind (the professors' route).
func (s *Service) adminSendReset(w http.ResponseWriter, r *http.Request, kind string) error {
	ctx := r.Context()
	err := s.adminAccountTx(r, true, func(tx pgx.Tx, q *dbq.Queries, admin Actor, acct dbq.Account) error {
		if kind != "" && acct.Kind != kind {
			return httpx.NotFound("not_found")
		}
		if err := requireNoGoogle(acct); err != nil {
			return err
		}
		if err := requireActive(acct); err != nil {
			return err
		}
		if err := s.cooldown(ctx, q, acct.ID, nil); err != nil {
			return err
		}
		if err := s.issueReset(ctx, tx, acct, &admin.AccountID); err != nil {
			return err
		}
		return insertAuditIn(ctx, q, acct.OrgID, &admin.AccountID, "auth.password_reset_sent", &acct.ID, nil)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusAccepted)
	return nil
}

// HandleAdminAddEmail answers POST /app/admin/accounts/{accountId}/emails
// {email} (Platform): a login email for an active account, at most
// MaxLoginEmails, with the link that sets its password sent to it (201).
func (s *Service) HandleAdminAddEmail(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Email string `json:"email"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	email, err := validAddress(in.Email)
	if err != nil {
		return err
	}
	ctx := r.Context()
	var out AccountLogins
	err = s.adminAccountTx(r, true, func(tx pgx.Tx, q *dbq.Queries, admin Actor, acct dbq.Account) error {
		if err := requireActive(acct); err != nil {
			return err
		}
		if err := q.LockAccountEmails(ctx, acct.ID); err != nil {
			return err
		}
		if n, err := q.CountAccountEmails(ctx, acct.ID); err != nil {
			return err
		} else if n >= MaxLoginEmails {
			return httpx.Conflict("too_many_emails", fmt.Sprintf("an account holds at most %d login emails", MaxLoginEmails))
		}
		if used, err := addressInUse(ctx, tx, email, s.now()); err != nil {
			return err
		} else if used {
			return errEmailTaken()
		}
		e, err := q.CreateAccountEmail(ctx, dbq.CreateAccountEmailParams{ID: db.NewID(), AccountID: acct.ID, Email: email, CreatedBy: &admin.AccountID})
		if isUniqueViolation(err) {
			return errEmailTaken()
		} else if err != nil {
			return err
		}
		if err := s.issueLoginEmailLink(ctx, tx, acct, e, &admin.AccountID); err != nil {
			return err
		}
		if err := insertAuditIn(ctx, q, acct.OrgID, &admin.AccountID, "account.login_email_added", &acct.ID, map[string]any{"login_email": e.ID}); err != nil {
			return err
		}
		out, err = accountLogins(ctx, q, acct)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, out)
}

// adminEmail runs fn over the login email the URL's emailId names on the
// account (404 otherwise).
func (s *Service) adminEmail(r *http.Request, fn func(tx pgx.Tx, q *dbq.Queries, admin Actor, acct dbq.Account, e dbq.AccountEmail) error) error {
	id, err := uuid.Parse(r.PathValue("emailId"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	return s.adminAccountTx(r, true, func(tx pgx.Tx, q *dbq.Queries, admin Actor, acct dbq.Account) error {
		e, err := q.GetAccountEmail(r.Context(), dbq.GetAccountEmailParams{ID: id, AccountID: acct.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		} else if err != nil {
			return err
		}
		return fn(tx, q, admin, acct, e)
	})
}

// HandleAdminRemoveEmail answers DELETE
// /app/admin/accounts/{accountId}/emails/{emailId} (Platform): the login
// email goes, with its links and the sessions signed in with it. The primary
// address is not a login email: it cannot be removed.
func (s *Service) HandleAdminRemoveEmail(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var out AccountLogins
	err := s.adminEmail(r, func(_ pgx.Tx, q *dbq.Queries, admin Actor, acct dbq.Account, e dbq.AccountEmail) error {
		if _, err := q.DeleteAccountEmail(ctx, dbq.DeleteAccountEmailParams{ID: e.ID, AccountID: acct.ID}); err != nil {
			return err
		}
		// A way in went: the account's AI clients lose access (MCP).
		if _, err := RevokeMCPGrants(ctx, q, MCPGrantFilter{AccountID: &acct.ID}, MCPRevokedLoginEmailRemoved, &admin.AccountID); err != nil {
			return err
		}
		if err := insertAuditIn(ctx, q, acct.OrgID, &admin.AccountID, "account.login_email_removed", &acct.ID, map[string]any{"login_email": e.ID}); err != nil {
			return err
		}
		var err error
		out, err = accountLogins(ctx, q, acct)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, out)
}

// HandleAdminEmailReset answers POST
// /app/admin/accounts/{accountId}/emails/{emailId}/password-reset (Platform):
// the link again (the first password's while the address is unproven, else a
// reset), at most once per ResetCooldown (429). An address from an official
// list that the student has not accepted takes no link (409 email_pending):
// whoever reads that mailbox would choose the password.
func (s *Service) HandleAdminEmailReset(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	err := s.adminEmail(r, func(tx pgx.Tx, q *dbq.Queries, admin Actor, acct dbq.Account, e dbq.AccountEmail) error {
		if err := requireActive(acct); err != nil {
			return err
		}
		if p, err := isProposed(ctx, q, acct.ID, e.ID); err != nil {
			return err
		} else if p {
			return httpx.Conflict("email_pending", "the student has not accepted this address yet")
		}
		if err := s.cooldown(ctx, q, acct.ID, &e.ID); err != nil {
			return err
		}
		if err := s.issueLoginEmailLink(ctx, tx, acct, e, &admin.AccountID); err != nil {
			return err
		}
		return insertAuditIn(ctx, q, acct.OrgID, &admin.AccountID, "auth.password_reset_sent", &acct.ID, map[string]any{"login_email": e.ID})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusAccepted)
	return nil
}

// ---- The account itself ---------------------------------------------------

// MyLogins is the answer of GET /app/me/emails.
type MyLogins struct {
	Primary      string       `json:"primary"`
	GoogleLinked bool         `json:"google_linked"`
	Emails       []LoginEmail `json:"emails"`
}

// HandleMyEmails answers GET /app/me/emails (Self): the primary address
// (never removable) and the login emails.
func (s *Service) HandleMyEmails(w http.ResponseWriter, r *http.Request) error {
	a, _ := ActorFrom(r.Context())
	ctx := r.Context()
	scope := a.Scope()
	scope.ReadOnly = true
	var out MyLogins
	err := db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		acct, err := q.GetAccount(ctx, a.AccountID)
		if err != nil {
			return err
		}
		emails, err := loginEmailsOf(ctx, q, a.AccountID)
		if err != nil {
			return err
		}
		out = MyLogins{Primary: acct.Email, GoogleLinked: acct.GoogleSub != nil, Emails: emails}
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, out)
}

func (a Actor) orgOfOwn() *uuid.UUID {
	if a.Kind == db.RoleStudent && a.ActiveOrgID != uuid.Nil {
		org := a.ActiveOrgID
		return &org
	}
	return nil
}

// HandleMyEmailPassword answers POST /app/me/emails/{emailId}/password
// {current_password, new_password} (Self): the login email's password
// changes; its current password is required, and a wrong one counts as a
// failed re-authentication, as on the account's own password change. The
// other sessions signed in with that address end. An address whose link was
// never used has no password yet (409 password_not_set).
func (s *Service) HandleMyEmailPassword(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	a, _ := ActorFrom(r.Context())
	if ok, retry := s.limiter.Allow("reauth:" + a.AccountID.String()); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
		return httpx.TooManyRequests()
	}
	id, err := uuid.Parse(r.PathValue("emailId"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	var in struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Current == "" || len(in.Current) > maxLoginPasswordLen {
		return httpx.BadRequest("bad_request", "current_password is required")
	}
	if err := ValidatePassword(in.New); err != nil {
		return httpx.BadRequest("invalid_password", err.Error())
	}
	ctx := r.Context()
	var e dbq.AccountEmail
	scope := a.Scope()
	scope.ReadOnly = true
	if err := db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) (err error) {
		e, err = dbq.New(tx).GetAccountEmail(ctx, dbq.GetAccountEmailParams{ID: id, AccountID: a.AccountID})
		return err
	}); errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	} else if err != nil {
		return err
	}
	if e.PasswordHash == nil {
		return httpx.Conflict("password_not_set", "use the link sent to this address to set its password")
	}
	ok, err := s.hasher.Verify(ctx, in.Current, *e.PasswordHash)
	if err != nil && !errors.Is(err, errBadHash) {
		return fmt.Errorf("change login email password: verify %s: %w", e.ID, err)
	}
	if !ok {
		if allowed, _ := s.reauthFails.Allow(a.SessionID.String()); allowed {
			s.auditReauthFailure(ctx, a)
			return httpx.Forbidden("wrong_password")
		}
		if err := s.lockSession(ctx, a); err != nil {
			return err
		}
		s.clearCookie(w)
		return httpx.Unauthorized("reauth_locked")
	}
	hash, err := s.hasher.Hash(ctx, in.New)
	if err != nil {
		return err
	}
	var ended int64
	err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if n, err := q.ChangeAccountEmailPassword(ctx, dbq.ChangeAccountEmailPasswordParams{NewHash: &hash, ID: e.ID, AccountID: a.AccountID, OldHash: e.PasswordHash}); err != nil {
			return err
		} else if n != 1 {
			return httpx.Conflict("password_changed", "the password changed meanwhile: sign in again")
		}
		n, err := q.DeleteLoginEmailSessions(ctx, dbq.DeleteLoginEmailSessionsParams{LoginEmailID: &e.ID, Keep: a.SessionID})
		if err != nil {
			return err
		}
		ended = n
		// A password of the account changed: its AI clients lose access (MCP).
		if _, err := RevokeMCPGrants(ctx, q, MCPGrantFilter{AccountID: &a.AccountID}, MCPRevokedPasswordChanged, &a.AccountID); err != nil {
			return err
		}
		return insertAuditIn(ctx, q, a.orgOfOwn(), &a.AccountID, "auth.login_email_password_changed", &a.AccountID,
			map[string]any{"login_email": e.ID, "sessions_ended": n})
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]int64{"sessions_ended": ended})
}

// HandleMyEmailRemove answers DELETE /app/me/emails/{emailId} (Self): the
// account gives up a login email, with its links and the sessions signed in
// with it. The primary address has no such route.
func (s *Service) HandleMyEmailRemove(w http.ResponseWriter, r *http.Request) error {
	a, _ := ActorFrom(r.Context())
	id, err := uuid.Parse(r.PathValue("emailId"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	ctx := r.Context()
	err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		n, err := q.DeleteAccountEmail(ctx, dbq.DeleteAccountEmailParams{ID: id, AccountID: a.AccountID})
		if err != nil {
			return err
		}
		if n == 0 {
			return httpx.NotFound("not_found")
		}
		// A way in went: the account's AI clients lose access (MCP).
		if _, err := RevokeMCPGrants(ctx, q, MCPGrantFilter{AccountID: &a.AccountID}, MCPRevokedLoginEmailRemoved, &a.AccountID); err != nil {
			return err
		}
		return insertAuditIn(ctx, q, a.orgOfOwn(), &a.AccountID, "account.login_email_removed", &a.AccountID,
			map[string]any{"login_email": id, "by": "self"})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// HandleMyEmailAccept answers POST /app/me/emails/{emailId}/accept (Self):
// the account says yes to a login email from an official list, which signs
// in, and takes a reset link, from now on. Refusing is DELETE on the same
// address. 404 for an address that is not the account's or not proposed.
func (s *Service) HandleMyEmailAccept(w http.ResponseWriter, r *http.Request) error {
	a, _ := ActorFrom(r.Context())
	id, err := uuid.Parse(r.PathValue("emailId"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	ctx := r.Context()
	err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		n, err := q.AcceptAccountEmail(ctx, dbq.AcceptAccountEmailParams{ID: id, AccountID: a.AccountID})
		if err != nil {
			return err
		}
		if n == 0 {
			return httpx.NotFound("not_found")
		}
		return insertAuditIn(ctx, q, a.orgOfOwn(), &a.AccountID, "account.login_email_accepted", &a.AccountID,
			map[string]any{"login_email": id})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// upgradeLoginEmailHash is upgradeHash for a login email's password: best
// effort, and a password changed meanwhile wins (the update checks the old hash).
func (s *Service) upgradeLoginEmailHash(ctx context.Context, a Actor, r dbq.LoginEmailRow, password string) {
	if !NeedsRehash(r.PasswordHash) {
		return
	}
	fresh, err := s.hasher.Hash(ctx, password)
	if err == nil {
		err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
			_, err := dbq.New(tx).ChangeAccountEmailPassword(ctx, dbq.ChangeAccountEmailPasswordParams{NewHash: &fresh, ID: r.EmailID, AccountID: r.AccountID, OldHash: &r.PasswordHash})
			return err
		})
	}
	if err != nil {
		slog.WarnContext(ctx, "login email hash upgrade failed", "account", r.AccountID, "login_email", r.EmailID, "err", err)
	}
}
