package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// CookieName is the session cookie (M8-T09): the __Host- prefix makes the
// browser accept it only with Secure, Path=/ and no Domain, so a sibling
// subdomain or a network attacker cannot plant or overwrite it
// (security/security §1.3). Used when COOKIE_SECURE is on (production).
const CookieName = "__Host-kourassa_session"

// PlainCookieName is the session cookie over plain http (COOKIE_SECURE=false:
// local dev, e2e), where a browser refuses a __Host- cookie. It was also the
// production name before M8-T09; production stopped reading it in M9-T01c.
// Spec: docs/specs/auth.md ("Session cookie").
const PlainCookieName = "kourassa_session"

// touchInterval is how often a session in use is extended: the sliding expiry
// writes at most once per interval, however many requests arrive.
const touchInterval = time.Minute

const (
	maxEmailLen     = 320
	maxUserAgentLen = 300
)

var (
	// ErrInvalidCredentials covers an unknown email, a wrong password and an
	// inactive account alike, so the response never says which.
	ErrInvalidCredentials = errors.New("invalid credentials")
	// ErrAccountInactive: the account stopped being active before its session
	// could start (deactivated during a login or an invite acceptance).
	ErrAccountInactive = errors.New("account is not active")
	// ErrNoSession means the token matches no live session of an active account.
	ErrNoSession = errors.New("no valid session")
)

// Actor is who a request acts as: the account behind a valid session.
type Actor struct {
	SessionID   uuid.UUID
	AccountID   uuid.UUID
	Kind        string // db.RolePlatformAdmin, db.RoleProfessor or db.RoleStudent
	Email       string
	DisplayName string
	// DisplayNameAr is the account's Arabic-script name, nil when unset
	// (docs/plans/NAMES.md).
	DisplayNameAr *string
	// The name parts (NM-T01s), nil when unset or when they no longer
	// compose the full names (names.Stored.Checked).
	FirstName, LastName, FirstNameAr, LastNameAr *string
	Locale                                       string
	// ViewLocale is the request's language (httpx.RequestLocale, set by
	// RequireSession): names are shown in it (Scope().Locale).
	ViewLocale string
	Theme      string
	// ActiveOrgID is the org the request is scoped to: sessions.active_org_id
	// for a professor, the account's org for a student, Nil for a platform
	// admin or a professor who has not picked an org.
	ActiveOrgID uuid.UUID
	// ImpersonatorID is the platform admin behind an impersonation session
	// (M0-T20), Nil otherwise. The Actor then is the impersonated account, and
	// the session is read-only (internal/authz).
	ImpersonatorID uuid.UUID
	// ExpiresAt is when the session ends (as of this request).
	ExpiresAt time.Time
	// EmailVerified: the account's address is confirmed (a student must
	// verify it before joining a class, M1-T04a).
	EmailVerified bool
	// PrefsSaved: the account has saved its language and theme (M1-T07b);
	// until then the device's choice wins at sign-in.
	PrefsSaved bool
	// PinnedSections: the four class sections the professor pinned on the
	// phone (UX2-T04); nil until chosen.
	PinnedSections []string
	// HasPassword and GoogleLinked: the ways in the account has.
	HasPassword  bool
	GoogleLinked bool
	// AppInstalled: the account said it has the Android app (docs/specs/mobile.md).
	AppInstalled bool
	// Via is how the request reached the API when not through the web app:
	// ViaMCP for an MCP client's call (docs/specs/mcp.md), with GrantID its
	// OAuth grant. Audit rows written for such an actor carry both in meta.
	Via     string
	GrantID uuid.UUID
}

// ViaMCP marks an Actor acting through an MCP client's grant.
const ViaMCP = "mcp"

// Impersonating reports whether a platform admin is acting as this account.
func (a Actor) Impersonating() bool { return a.ImpersonatorID != uuid.Nil }

// Scope is the transaction scope for db.InTx.
func (a Actor) Scope() db.Scope {
	return db.Scope{OrgID: a.ActiveOrgID, AccountID: a.AccountID, Role: a.Kind, ReadOnly: a.Impersonating(), Locale: a.ViewLocale}
}

// Client describes the connection a login came from, stored on the session.
type Client struct {
	IP        *netip.Addr
	UserAgent string
	// Method is how the identity was proven when not by a password
	// ("google"), for the login's audit row.
	Method string
	// LoginEmailID is the login email the session signs in with (nil: the
	// primary address or Google); removing it ends the session.
	LoginEmailID *uuid.UUID
}

// Session is a freshly created session: Token goes into the cookie and is
// never stored.
type Session struct {
	Token     string
	ExpiresAt time.Time
}

// Service implements login, logout and session resolution.
type Service struct {
	cfg     config.Config
	pool    *pgxpool.Pool
	hasher  *Hasher
	limiter *Limiter
	// resetLimiter bounds forgot-password and reset requests per client IP.
	resetLimiter *Limiter
	// signupLimiter bounds the anonymous student routes per client IP
	// (class lookup, signup, verification link): SIGNUP_RATE_PER_MIN.
	signupLimiter *Limiter
	// reauthFails counts failed re-authentications per session; the one past
	// the limit ends the session (HandleReauth).
	reauthFails *Limiter
	now         func() time.Time
	// media signs the orgs' and courses' logo and banner URLs (MD-T01s);
	// nil: none.
	media MediaSigner
	// google is nil when Google sign-in is off; googleInvites is set by the
	// invites service (google.go).
	google             *googleProvider
	googleStartLimiter *Limiter
	googleInvites      GoogleInvites
	// nativeNonces remembers the native sign-in nonces already used.
	nativeNonces *usedNonces
	// emails throttles per email address (sign-in failures, email requests).
	emails emailThrottle
}

// MediaSigner signs the URL of an org's image (an org's or a class's slot)
// or a professor's (a course's slot), nil for an empty slot or without
// storage: the files service (files imports auth).
type MediaSigner interface {
	OrgMediaURL(org uuid.UUID, file *uuid.UUID) *string
	ProfessorMediaURL(owner uuid.UUID, file *uuid.UUID) *string
}

// WithMedia gives the service the signer of the media URLs in the account
// answers, the org list and the join lookup (MD-T01s).
func (s *Service) WithMedia(m MediaSigner) *Service {
	s.media = m
	return s
}

// New returns a Service on pool, the request pool (every query runs through
// db.InTx).
func New(cfg config.Config, pool *pgxpool.Pool) *Service {
	s := &Service{
		cfg: cfg, pool: pool, now: time.Now,
		hasher:        NewHasher(cfg.Argon2Concurrency).WithMaxWait(cfg.Argon2MaxWait),
		limiter:       NewLimiter(cfg.LoginRatePerMin, time.Minute),
		resetLimiter:  NewLimiter(cfg.ResetRatePerMin, time.Minute),
		signupLimiter: NewLimiter(orDefault(cfg.SignupRatePerMin, 10), time.Minute),
		reauthFails:   NewLimiter(MaxReauthFailures-1, ReauthFailureWindow),

		googleStartLimiter: NewLimiter(orDefault(cfg.GoogleStartRatePerMin, 60), time.Minute),
		nativeNonces:       &usedNonces{seen: map[string]time.Time{}},
		emails: newEmailThrottle(ThrottleConfig{LoginFailures: cfg.LoginEmailFailures, LoginAllIPsFailures: cfg.LoginEmailAllIPsFailures,
			Window: cfg.LoginEmailWindow, RequestsPerHour: cfg.EmailRequestPerHour, RequestsPerIPHour: cfg.EmailRequestPerIPHour,
			DelayMaxMS: cfg.LoginFailureDelayMaxMS}),
	}
	if cfg.GoogleEnabled() {
		s.google = newGoogle(cfg, func() time.Time { return s.now() })
	}
	return s
}

// orDefault is v, or d when v is not set (a Config built by hand).
func orDefault(v, d int) int {
	if v > 0 {
		return v
	}
	return d
}

func (s *Service) ttl(kind string) time.Duration {
	if kind == db.RolePlatformAdmin {
		return s.cfg.AdminSessionTTL
	}
	return s.cfg.SessionTTL
}

func newToken() (token string, hash []byte, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, hashToken(token), nil
}

// HashPassword checks a new password against the rules (ValidatePassword) and
// hashes it with the bounded argon2id pool.
func (s *Service) HashPassword(ctx context.Context, password string) (string, error) {
	if err := ValidatePassword(password); err != nil {
		return "", err
	}
	return s.hasher.Hash(ctx, password)
}

// upgradeHash replaces a hash made with older argon2id parameters by one with
// the current parameters, after a successful sign-in (the password was just
// verified). Best effort: a failure is logged and the sign-in goes on, and a
// password changed meanwhile wins (the update checks the old hash).
func (s *Service) upgradeHash(ctx context.Context, id uuid.UUID, kind, old, password string) {
	if !NeedsRehash(old) {
		return
	}
	fresh, err := s.hasher.Hash(ctx, password)
	if err != nil {
		slog.WarnContext(ctx, "password hash upgrade failed", "account", id, "err", err)
		return
	}
	err = db.InTx(ctx, s.pool, db.Scope{AccountID: id, Role: kind}, func(tx pgx.Tx) error {
		_, err := dbq.New(tx).ChangeAccountPassword(ctx, dbq.ChangeAccountPasswordParams{ID: id, NewHash: &fresh, OldHash: &old})
		return err
	})
	if err != nil {
		slog.WarnContext(ctx, "password hash upgrade failed", "account", id, "err", err)
	}
}

// hashToken is SHA-256: the token is 256 random bits, so no slow hash or salt
// is needed, and the lookup stays an indexed equality.
func hashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// Login checks the email and password of a professor or platform admin and,
// on success, starts a session; an address with no such account is checked
// against the students' accounts (loginStudent), then the login emails
// (loginByEmail). Every failure returns
// ErrInvalidCredentials after hashing work, and is audited (IDs only).
func (s *Service) Login(ctx context.Context, email, password string, c Client) (Session, Actor, error) {
	email = strings.TrimSpace(email)
	var acct *dbq.Account
	err := db.InTx(ctx, s.pool, db.Scope{}, func(tx pgx.Tx) error {
		a, err := dbq.New(tx).GetGlobalAccountByEmail(ctx, email)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		acct = &a
		return err
	})
	if err != nil {
		return Session{}, Actor{}, fmt.Errorf("find account: %w", err)
	}

	if acct == nil {
		return s.loginStudent(ctx, email, password, c)
	}
	reason := ""
	switch {
	case acct.PasswordHash == nil:
		reason = "no_password"
	}
	if reason != "" {
		if err := s.hasher.VerifyDummy(ctx, password); err != nil {
			return Session{}, Actor{}, err
		}
	} else {
		ok, err := s.hasher.Verify(ctx, password, *acct.PasswordHash)
		if errors.Is(err, errBadHash) { // corrupt row: fail like any other, after the same work
			slog.ErrorContext(ctx, "stored password hash is malformed", "account", acct.ID)
			if err := s.hasher.VerifyDummy(ctx, password); err != nil {
				return Session{}, Actor{}, err
			}
			reason = "bad_hash"
		} else if err != nil {
			return Session{}, Actor{}, fmt.Errorf("verify password of %s: %w", acct.ID, err)
		}
		switch {
		case reason != "":
		case !ok:
			reason = "bad_password"
		case acct.Status != "active":
			reason = "inactive"
		}
	}
	if reason != "" {
		s.auditLoginFailure(ctx, acct, reason)
		return Session{}, Actor{}, ErrInvalidCredentials
	}

	s.upgradeHash(ctx, acct.ID, acct.Kind, *acct.PasswordHash, password)
	sess, a, err := s.StartSession(ctx, *acct, c)
	if errors.Is(err, ErrAccountInactive) {
		s.auditLoginFailure(ctx, acct, "inactive")
		return Session{}, Actor{}, ErrInvalidCredentials
	}
	return sess, a, err
}

// StartSession creates a session for an account whose identity the caller has
// already proven (password here; Google sign-in and the student flows later)
// and writes the login audit row. It does not check the account's status.
func (s *Service) StartSession(ctx context.Context, acct dbq.Account, c Client) (Session, Actor, error) {
	return s.startSession(ctx, acct, c, uuid.Nil)
}

// StartSessionInOrg is StartSession with org as the session's active org when
// the professor is an active member of it (invite acceptance lands there),
// else the usual initial org.
func (s *Service) StartSessionInOrg(ctx context.Context, acct dbq.Account, c Client, org uuid.UUID) (Session, Actor, error) {
	return s.startSession(ctx, acct, c, org)
}

func (s *Service) startSession(ctx context.Context, acct dbq.Account, c Client, prefer uuid.UUID) (Session, Actor, error) {
	token, hash, err := newToken()
	if err != nil {
		return Session{}, Actor{}, err
	}
	now := s.now()
	sess := Session{Token: token, ExpiresAt: now.Add(s.ttl(acct.Kind))}
	actor := actorOf(acct, uuid.Nil)
	err = db.InTx(ctx, s.pool, db.Scope{AccountID: acct.ID, Role: acct.Kind}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		// Re-checked under a row lock: a deactivation committed since the
		// caller read the account (during the slow password check) wins.
		status, err := q.LockAccountStatus(ctx, acct.ID)
		if err != nil {
			return err
		}
		if status != "active" {
			return ErrAccountInactive
		}
		actor.ActiveOrgID, err = s.initialOrg(ctx, q, acct)
		if err != nil {
			return err
		}
		if prefer != uuid.Nil && acct.Kind == db.RoleProfessor {
			member, err := q.IsActiveMember(ctx, dbq.IsActiveMemberParams{OrgID: prefer, ProfessorID: acct.ID})
			if err != nil {
				return err
			}
			if member {
				actor.ActiveOrgID = prefer
			}
		}
		row, err := q.CreateSession(ctx, dbq.CreateSessionParams{
			ID: db.NewID(), AccountID: acct.ID, TokenHash: hash, ExpiresAt: sess.ExpiresAt,
			ActiveOrgID: uuidPtr(actor.ActiveOrgID), Ip: c.IP, UserAgent: userAgent(c.UserAgent), Now: now,
			LoginEmailID: c.LoginEmailID,
		})
		if err != nil {
			return err
		}
		actor.SessionID, actor.ExpiresAt = row.ID, row.ExpiresAt
		if err := q.TouchAccountLastSeen(ctx, dbq.TouchAccountLastSeenParams{ID: acct.ID, At: &now}); err != nil {
			return err
		}
		meta := map[string]any{"session": row.ID}
		if c.Method != "" {
			meta["method"] = c.Method
		}
		if c.LoginEmailID != nil {
			meta["login_email"] = *c.LoginEmailID
		}
		return insertAudit(ctx, q, &acct.ID, "auth.login", &acct.ID, meta)
	})
	if err != nil {
		return Session{}, Actor{}, fmt.Errorf("start session: %w", err)
	}
	return sess, actor, nil
}

// initialOrg picks the session's org: a student's own org, or a professor's
// only active membership. A professor with several (or none) starts without
// one and picks through the org switcher.
func (s *Service) initialOrg(ctx context.Context, q *dbq.Queries, a dbq.Account) (uuid.UUID, error) {
	switch {
	case a.OrgID != nil:
		return *a.OrgID, nil
	case a.Kind != db.RoleProfessor:
		return uuid.Nil, nil
	}
	ms, err := q.ListMembershipsOfProfessor(ctx, a.ID)
	if err != nil {
		return uuid.Nil, err
	}
	org := uuid.Nil
	for _, m := range ms {
		if m.Status != "active" {
			continue
		}
		if org != uuid.Nil {
			return uuid.Nil, nil
		}
		org = m.OrgID
	}
	return org, nil
}

func (s *Service) auditLoginFailure(ctx context.Context, acct *dbq.Account, reason string) {
	var target *uuid.UUID
	if acct != nil {
		target = &acct.ID
	}
	s.auditFailure(ctx, target, map[string]any{"reason": reason})
}

// auditFailure writes auth.login_failed. meta holds codes only.
func (s *Service) auditFailure(ctx context.Context, target *uuid.UUID, meta map[string]any) {
	// Detached from the request: a client that disconnects mid-login must not
	// turn a counted attempt into an unaudited one.
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	err := db.InTx(actx, s.pool, db.Scope{}, func(tx pgx.Tx) error {
		return insertAudit(actx, dbq.New(tx), nil, "auth.login_failed", target, meta)
	})
	if err != nil {
		slog.ErrorContext(ctx, "audit login failure", "err", err)
	}
}

// Resolve returns the actor behind a session token, in one transaction. A
// non-admin session is extended (sliding expiry) at most once per
// touchInterval; refreshed is then the new expiry, so the caller can reissue
// the cookie. A platform admin session does not slide (it ends ADMIN_SESSION_TTL
// after login), nor does an impersonation session.
func (s *Service) Resolve(ctx context.Context, token string) (a Actor, refreshed *time.Time, err error) {
	return s.resolve(ctx, token, true)
}

// Peek is Resolve without the sliding expiry: for a long-lived connection
// re-checking its session (the WebSocket hub), which must not keep an idle
// session alive or move the expiry without a cookie to carry it.
func (s *Service) Peek(ctx context.Context, token string) (Actor, error) {
	a, _, err := s.resolve(ctx, token, false)
	return a, err
}

func (s *Service) resolve(ctx context.Context, token string, touch bool) (a Actor, refreshed *time.Time, err error) {
	if token == "" {
		return a, nil, ErrNoSession
	}
	now := s.now()
	err = db.InTx(ctx, s.pool, db.Scope{}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		sess, err := q.GetSessionByTokenHash(ctx, dbq.GetSessionByTokenHashParams{TokenHash: hashToken(token), Now: now})
		if err != nil {
			return err
		}
		// Narrow the transaction to the session's account before reading it
		// (the accounts policy admits a student row only by id or org).
		org := ""
		if sess.ActiveOrgID != nil {
			org = sess.ActiveOrgID.String()
		}
		if _, err := tx.Exec(ctx, `SELECT set_config('app.org_id', $1, true), set_config('app.account_id', $2, true)`,
			org, sess.AccountID.String()); err != nil {
			return err
		}
		acct, err := q.GetAccount(ctx, sess.AccountID)
		if err != nil {
			return err
		}
		if acct.Status != "active" {
			return ErrNoSession
		}
		a = actorOf(acct, uuid.Nil)
		if sess.ActiveOrgID != nil {
			a = actorOf(acct, *sess.ActiveOrgID)
		}
		a.SessionID, a.ExpiresAt = sess.ID, sess.ExpiresAt
		if sess.ImpersonatorID != nil {
			a.ImpersonatorID = *sess.ImpersonatorID
		}
		// A professor removed from (or disabled in) the org keeps the session
		// but loses the org scope until they pick another one.
		if acct.Kind == db.RoleProfessor && a.ActiveOrgID != uuid.Nil {
			member, err := q.IsActiveMember(ctx, dbq.IsActiveMemberParams{OrgID: a.ActiveOrgID, ProfessorID: acct.ID})
			if err != nil {
				return err
			}
			if !member {
				a.ActiveOrgID = uuid.Nil
			}
		}
		if !touch || acct.Kind == db.RolePlatformAdmin || sess.ImpersonatorID != nil {
			return nil // a peek, or fixed lifetime: admin sessions and impersonation never slide
		}
		exp, err := q.TouchSession(ctx, dbq.TouchSessionParams{
			ID: sess.ID, ExpiresAt: now.Add(s.ttl(acct.Kind)), Now: now, TouchBefore: now.Add(-touchInterval),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // not due yet
		}
		refreshed = &exp
		a.ExpiresAt = exp
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) { // no live session, or the account row is hidden
		return Actor{}, nil, ErrNoSession
	}
	return a, refreshed, err
}

// EndSession deletes the session behind token, whatever the state of its
// account. An unknown token is not an error.
func (s *Service) EndSession(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return db.InTx(ctx, s.pool, db.Scope{}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		// The impersonations this session parents end with it (an admin's
		// logout), each audited.
		if _, err := EndImpersonations(ctx, tx, dbq.DeleteImpersonationsEndingParams{ParentTokenHash: hashToken(token)}, "logout"); err != nil {
			return err
		}
		row, err := q.DeleteSessionByTokenHash(ctx, hashToken(token))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if row.ImpersonatorID != nil {
			return auditImpersonationEnd(ctx, tx, dbq.DeleteImpersonationsEndingRow(row), "logout")
		}
		return insertAudit(ctx, q, &row.AccountID, "auth.logout", &row.AccountID, map[string]any{"session": row.ID})
	})
}

// ActorFor builds the Actor of an MCP call: the professor account, as the
// cookie path builds it (actorOf), scoped to org (the grant's), marked
// ViaMCP with the grant. It refuses (ErrNoSession) an account that is not
// an active professor and active member of org; the caller has already
// authenticated the grant (oauth.Authenticate). Never an impersonation.
func (s *Service) ActorFor(ctx context.Context, account, org, grant uuid.UUID) (Actor, error) {
	var a Actor
	err := db.InTx(ctx, s.pool, db.Scope{}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('app.org_id', $1, true), set_config('app.account_id', $2, true)`,
			org.String(), account.String()); err != nil {
			return err
		}
		q := dbq.New(tx)
		acct, err := q.GetAccount(ctx, account)
		if err != nil {
			return err
		}
		if acct.Status != "active" || acct.Kind != db.RoleProfessor {
			return ErrNoSession
		}
		member, err := q.IsActiveMember(ctx, dbq.IsActiveMemberParams{OrgID: org, ProfessorID: account})
		if err != nil {
			return err
		}
		if !member {
			return ErrNoSession
		}
		a = actorOf(acct, org)
		if a.ActiveOrgID != org {
			return ErrNoSession // never another org than the grant's
		}
		a.Via, a.GrantID = ViaMCP, grant
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Actor{}, ErrNoSession
	}
	return a, err
}

func actorOf(a dbq.Account, activeOrg uuid.UUID) Actor {
	if a.OrgID != nil {
		activeOrg = *a.OrgID
	}
	out := Actor{
		AccountID: a.ID, Kind: a.Kind, Email: a.Email,
		Locale: a.Locale, Theme: a.Theme, ActiveOrgID: activeOrg, EmailVerified: a.EmailVerifiedAt != nil,
		PrefsSaved: a.PrefsSavedAt != nil, PinnedSections: a.PinnedClassSections,
		HasPassword: a.PasswordHash != nil, GoogleLinked: a.GoogleSub != nil, AppInstalled: a.AppInstalledAt != nil,
	}
	setActorNames(&out, storedOf(a))
	return out
}

func uuidPtr(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

func userAgent(ua string) *string {
	if ua == "" {
		return nil
	}
	if len(ua) > maxUserAgentLen {
		ua = strings.ToValidUTF8(ua[:maxUserAgentLen], "")
	}
	return &ua
}

// insertAudit writes a platform-level audit row (org_id NULL). meta holds IDs
// and numbers only, never emails or names.
func insertAudit(ctx context.Context, q *dbq.Queries, actor *uuid.UUID, action string, target *uuid.UUID, meta map[string]any) error {
	return insertAuditIn(ctx, q, nil, actor, action, target, meta)
}

// insertAuditIn is insertAudit for an org's data (a student's account and
// memberships, M3-T19d): the admin's org filter finds it.
func insertAuditIn(ctx context.Context, q *dbq.Queries, org, actor *uuid.UUID, action string, target *uuid.UUID, meta map[string]any) error {
	if meta == nil {
		meta = map[string]any{} // audit_log.meta must be an object
	}
	b, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	var targetType *string
	if target != nil {
		t := "account"
		targetType = &t
	}
	return q.InsertAudit(ctx, dbq.InsertAuditParams{
		ID: db.NewID(), OrgID: org, ActorID: actor, Action: action, TargetType: targetType, TargetID: target, Meta: b,
	})
}
