// Package invites is the platform admin's invitations of professors to an
// org, and the public check of an invite link. Accepting an invite (creating
// the account or adding the membership) is M0-T13.
package invites

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/adminhome"
	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
	"github.com/jadliaissam/kourassa/backend/internal/names"
)

// TTL is how long an invite link works (ROADMAP 2.4: 7 days).
const TTL = 7 * 24 * time.Hour

// LookupRatePerMin is the default bound on link lookups and acceptances per
// client IP per minute (INVITE_LOOKUP_RATE_PER_MIN): tokens cannot be
// guessed, but each lookup costs a transaction.
const LookupRatePerMin = 30

// Config is what the service needs from the process configuration.
type Config struct {
	// BaseURL is PUBLIC_BASE_URL, the origin of the links in the emails.
	BaseURL string
	// TrustProxyHeaders: take the client IP from X-Real-IP (see auth.ClientIP).
	TrustProxyHeaders bool
	// LookupPerMin: link lookups and acceptances per client IP per minute
	// (INVITE_LOOKUP_RATE_PER_MIN; 0 means LookupRatePerMin).
	LookupPerMin int
	// Auth hashes new passwords and signs in a professor who accepts (nil:
	// acceptance is not served, as in tests of the admin routes only).
	Auth *auth.Service
	// Media signs the org's logo and banner URLs on the invite page
	// (MD-T01s, the files service); nil: none.
	Media auth.MediaSigner
}

// Service serves the invite routes on the request pool.
type Service struct {
	pool    *pgxpool.Pool
	cfg     Config
	limiter *auth.Limiter
	now     func() time.Time
}

// New returns a Service on pool, the request pool.
func New(pool *pgxpool.Pool, cfg Config) *Service {
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	if cfg.LookupPerMin <= 0 {
		cfg.LookupPerMin = LookupRatePerMin
	}
	return &Service{pool: pool, cfg: cfg, limiter: auth.NewLimiter(cfg.LookupPerMin, time.Minute), now: time.Now}
}

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// Routes registers the admin routes and the public link check.
func (s *Service) Routes(reg *authz.Registry) {
	const base = "/app/admin/orgs/{orgId}/invites"
	reg.Handle("GET "+base, authz.Platform, s.admin(authz.Read, s.list))
	reg.Handle("POST "+base, authz.Platform, s.admin(authz.Create, s.create))
	reg.Handle("POST "+base+"/{inviteId}/resend", authz.Platform, s.admin(authz.Update, s.resend))
	reg.Handle("POST "+base+"/{inviteId}/revoke", authz.Platform, s.admin(authz.Update, s.revoke))
	// POST with the token in the body, not in the URL: links carry it in the
	// fragment (/invite#<token>), so it never reaches access logs or Referer.
	reg.Handle("POST /public/invites/lookup", authz.Public, s.HandleLookup)
	if s.cfg.Auth != nil {
		reg.Handle("POST /public/invites/accept", authz.Public, s.HandleAccept)
		// Acceptance with Google goes through auth's callback.
		s.cfg.Auth.SetGoogleInvites(s)
	}
	s.mineRoutes(reg)
}

// Status of an invite, derived from its timestamps.
const (
	StatusPending  = "pending"
	StatusExpired  = "expired"
	StatusAccepted = "accepted"
	StatusRevoked  = "revoked"
)

func status(accepted, revoked *time.Time, expires, now time.Time) string {
	switch {
	case accepted != nil:
		return StatusAccepted
	case revoked != nil:
		return StatusRevoked
	case !now.Before(expires):
		return StatusExpired
	}
	return StatusPending
}

// View is an invite as the admin console sees it (never its token).
type View struct {
	ID         uuid.UUID  `json:"id"`
	Email      string     `json:"email"`
	Locale     string     `json:"locale"`
	Status     string     `json:"status"`
	ExpiresAt  time.Time  `json:"expires_at"`
	CreatedAt  time.Time  `json:"created_at"`
	AcceptedAt *time.Time `json:"accepted_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
}

func (s *Service) view(i dbq.Invite) View {
	return View{
		ID: i.ID, Email: i.Email, Locale: i.Locale, Status: status(i.AcceptedAt, i.RevokedAt, i.ExpiresAt, s.now()),
		ExpiresAt: i.ExpiresAt, CreatedAt: i.CreatedAt, AcceptedAt: i.AcceptedAt, RevokedAt: i.RevokedAt,
	}
}

// --- admin routes (scope: the org in the URL, like academic years) ---

type adminReq struct {
	r     *http.Request
	actor auth.Actor
	org   dbq.Org
	q     *dbq.Queries
	tx    pgx.Tx // for the email job, enqueued in the same transaction
}

type adminHandler func(w http.ResponseWriter, x adminReq) error

func (s *Service) admin(act authz.Action, h adminHandler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.PlatformData}, act); err != nil {
			return err
		}
		orgID, err := uuid.Parse(r.PathValue("orgId"))
		if err != nil {
			return httpx.NotFound("not_found")
		}
		scope := db.Scope{OrgID: orgID, AccountID: a.AccountID, Role: db.RolePlatformAdmin, ReadOnly: !act.IsWrite()}
		return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error {
			q := dbq.New(tx)
			org, err := q.GetOrg(r.Context(), orgID)
			if err != nil {
				return notFound(err)
			}
			return h(w, adminReq{r: r, actor: a, org: org, q: q, tx: tx})
		})
	}
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	}
	return err
}

func (s *Service) list(w http.ResponseWriter, x adminReq) error {
	st := x.r.URL.Query().Get("status")
	if st == "" {
		st = "open"
	}
	if st != "open" && st != "all" {
		return httpx.BadRequest("bad_status", "status must be open or all")
	}
	rows, err := x.q.ListInvites(x.r.Context(), dbq.ListInvitesParams{OrgID: x.org.ID, OpenOnly: st == "open"})
	if err != nil {
		return err
	}
	out := make([]View, 0, len(rows))
	for _, i := range rows {
		out = append(out, s.view(i))
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]View{"invites": out})
}

func newToken() (token string, hash []byte, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, hashToken(token), nil
}

// hashToken is SHA-256: the token is 256 random bits, so the lookup stays an
// indexed equality and a database read yields no usable link.
func hashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// issue creates an invite row with a fresh token and queues its email, in the
// caller's transaction (the email exists only if the invite does).
func (s *Service) issue(ctx context.Context, x adminReq, email, locale string, replaces *uuid.UUID) (dbq.Invite, error) {
	token, hash, err := newToken()
	if err != nil {
		return dbq.Invite{}, err
	}
	inv, err := x.q.CreateInvite(ctx, dbq.CreateInviteParams{
		ID: db.NewID(), OrgID: x.org.ID, Email: email, Locale: locale, TokenHash: hash,
		ExpiresAt: s.now().Add(TTL), InvitedBy: x.actor.AccountID, Replaces: replaces,
	})
	if err != nil {
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23505" && pe.ConstraintName == "invites_open_email_key" {
			return dbq.Invite{}, httpx.Conflict("invite_pending", "an open invite already exists for this address")
		}
		return dbq.Invite{}, err
	}
	loc, err := time.LoadLocation(x.org.Timezone)
	if err != nil {
		return dbq.Invite{}, err
	}
	_, err = mailer.Enqueue(ctx, x.tx, mailer.Payload{
		Template: "invite", To: email, Locale: locale,
		Data: map[string]string{
			"org":     x.org.Name,
			"url":     s.cfg.BaseURL + "/invite#" + token,
			"expires": inv.ExpiresAt.In(loc).Format("02/01/2006 15:04"),
		},
	})
	return inv, err
}

type createBody struct {
	Email  string `json:"email"`
	Locale string `json:"locale"`
}

func (s *Service) create(w http.ResponseWriter, x adminReq) error {
	var in createBody
	if err := httpx.DecodeJSON(w, x.r, &in); err != nil {
		return err
	}
	email, err := mailer.ParseRecipient(strings.TrimSpace(in.Email))
	if err != nil {
		return httpx.BadRequest("invalid_email", "a plain email address is required")
	}
	if in.Locale != "" && in.Locale != "fr" && in.Locale != "ar" {
		return httpx.BadRequest("invalid_locale", "locale must be fr or ar")
	}
	ctx := x.r.Context()
	if x.org.ArchivedAt != nil {
		return orgArchived()
	}
	locale, existing, err := eligible(ctx, x, email, in.Locale)
	if err != nil {
		return err
	}
	// An expired invite for the same address is replaced; a live one is not.
	var replaces *uuid.UUID
	open, err := x.q.GetOpenInviteByEmail(ctx, dbq.GetOpenInviteByEmailParams{OrgID: x.org.ID, Email: email})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return err
	case s.now().Before(open.ExpiresAt):
		return httpx.Conflict("invite_pending", "an open invite already exists for this address; resend it instead")
	default:
		if _, err := x.q.RevokeInvite(ctx, dbq.RevokeInviteParams{ID: open.ID, OrgID: x.org.ID}); err != nil {
			return err
		}
		replaces = &open.ID
	}
	inv, err := s.issue(ctx, x, email, locale, replaces)
	if err != nil {
		return err
	}
	meta := map[string]any{"existing_account": existing}
	if replaces != nil {
		meta["replaces"] = *replaces
	}
	if err := audit.Org(ctx, x.q, x.actor, x.org.ID, "invite.created", "invite", inv.ID, meta); err != nil {
		return err
	}
	if err := adminhome.Notify(ctx, x.tx, "invite"); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]View{"invite": s.view(inv)})
}

func orgArchived() error {
	return httpx.Conflict("org_archived", "restore the org before inviting professors")
}

// eligible checks that email may be invited into the org and picks the
// email's language: the professor's own when they already have an account,
// else requested, else the org's default. Create and resend both use it, so a
// resend re-checks an address whose account changed since the first invite.
func eligible(ctx context.Context, x adminReq, email, requested string) (locale string, existing bool, err error) {
	locale = requested
	if locale == "" {
		locale = x.org.LocaleDefault
	}
	acct, err := x.q.GetGlobalAccountByEmail(ctx, email)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		student, err := isStudentEmail(ctx, x.tx, email)
		if err != nil {
			return "", false, err
		}
		if student {
			return "", true, errNotAProfessor()
		}
		return locale, false, nil
	case err != nil:
		return "", false, err
	case acct.Kind != db.RoleProfessor:
		return "", true, errNotAProfessor()
	case acct.Status != "active":
		return "", true, httpx.Conflict("account_disabled", "this professor's account is disabled")
	}
	member, err := x.q.IsActiveMember(ctx, dbq.IsActiveMemberParams{OrgID: x.org.ID, ProfessorID: acct.ID})
	if err != nil {
		return "", true, err
	}
	if member {
		return "", true, httpx.Conflict("already_member", "this professor is already a member of the org")
	}
	return acct.Locale, true, nil
}

// errNotAProfessor refuses an address held by the admin or by a student of
// any institution (which one is never said): one account per address.
func errNotAProfessor() error {
	return httpx.Conflict("not_a_professor", "this address belongs to an account that is not a professor: the person needs another address")
}

// isStudentEmail asks a definer function (migration 00154): the request's
// scope does not see the students of every org. A login email of any account
// (LE-T01s, no RLS) is refused alike: one account per address.
func isStudentEmail(ctx context.Context, q dbq.DBTX, email string) (student bool, err error) {
	err = q.QueryRow(ctx, `SELECT app_email_is_student($1)
	                          OR EXISTS (SELECT 1 FROM account_emails e WHERE lower(e.email) = lower($1))`, email).Scan(&student)
	return student, err
}

// openInvite locks the invite in the URL and requires it to be neither
// accepted nor revoked (an expired one may still be resent or revoked).
func (s *Service) openInvite(x adminReq) (dbq.Invite, error) {
	id, err := uuid.Parse(x.r.PathValue("inviteId"))
	if err != nil {
		return dbq.Invite{}, httpx.NotFound("not_found")
	}
	inv, err := x.q.GetInviteForUpdate(x.r.Context(), dbq.GetInviteForUpdateParams{ID: id, OrgID: x.org.ID})
	if err != nil {
		return dbq.Invite{}, notFound(err)
	}
	if inv.AcceptedAt != nil || inv.RevokedAt != nil {
		return dbq.Invite{}, httpx.Conflict("invite_closed", "this invite was already accepted or revoked")
	}
	return inv, nil
}

// resend revokes the invite and issues a new one with a new token, so the old
// link stops working (ROADMAP 2.4).
func (s *Service) resend(w http.ResponseWriter, x adminReq) error {
	old, err := s.openInvite(x)
	if err != nil {
		return err
	}
	if x.org.ArchivedAt != nil {
		return orgArchived()
	}
	ctx := x.r.Context()
	locale, _, err := eligible(ctx, x, old.Email, old.Locale)
	if err != nil {
		return err
	}
	if _, err := x.q.RevokeInvite(ctx, dbq.RevokeInviteParams{ID: old.ID, OrgID: x.org.ID}); err != nil {
		return err
	}
	inv, err := s.issue(ctx, x, old.Email, locale, &old.ID)
	if err != nil {
		return err
	}
	if err := audit.Org(ctx, x.q, x.actor, x.org.ID, "invite.resent", "invite", inv.ID, map[string]any{"replaces": old.ID}); err != nil {
		return err
	}
	if err := adminhome.Notify(ctx, x.tx, "invite"); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]View{"invite": s.view(inv)})
}

func (s *Service) revoke(w http.ResponseWriter, x adminReq) error {
	inv, err := s.openInvite(x)
	if err != nil {
		return err
	}
	ctx := x.r.Context()
	if inv, err = x.q.RevokeInvite(ctx, dbq.RevokeInviteParams{ID: inv.ID, OrgID: x.org.ID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, x.q, x.actor, x.org.ID, "invite.revoked", "invite", inv.ID, nil); err != nil {
		return err
	}
	if err := adminhome.Notify(ctx, x.tx, "invite"); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]View{"invite": s.view(inv)})
}

// --- public link check ---

// Link is what an invite link shows before acceptance.
type Link struct {
	OrgName   string    `json:"org_name"`
	Email     string    `json:"email"`
	Locale    string    `json:"locale"`
	ExpiresAt time.Time `json:"expires_at"`
	// HasAccount: the address already has a Kourassa account, so acceptance
	// asks for no password (the professor signs in as usual).
	HasAccount bool `json:"has_account"`
	// OrgLogoURL and OrgBannerURL show the org's logo and banner on the
	// invite page (MD-T01s); null when none.
	OrgLogoURL   *string `json:"org_logo_url"`
	OrgBannerURL *string `json:"org_banner_url"`
}

// errLink is how an unusable link is answered: 404 for a token that was never
// issued, 410 Gone with the reason for one that no longer works.
func errLink(code string) error {
	if code == "invite_not_found" {
		return httpx.NotFound(code)
	}
	return &httpx.Error{Status: http.StatusGone, Code: code, Message: "this invite link no longer works"}
}

// Found is an invite found by its token.
type Found struct {
	ID    uuid.UUID
	OrgID uuid.UUID
	Link  Link
	// The org's logo and banner files (MD-T01s); nil: none.
	OrgLogoFileID, OrgBannerFileID *uuid.UUID
}

// Lookup resolves a token in the caller's transaction (any scope: the definer
// function needs none). Expired, revoked and used tokens, and invites of an
// archived org, are refused. Acceptance (M0-T13) must call it inside its write
// transaction and then lock the row with GetInviteForUpdate in the scope of
// the returned org, re-deriving the status there: the result is only valid
// for the transaction it was read in.
func Lookup(ctx context.Context, q dbq.DBTX, token string, now time.Time) (Found, error) {
	var (
		f                 Found
		accepted, revoked *time.Time
		orgArchived       bool
	)
	if token == "" || len(token) > 100 {
		return f, errLink("invite_not_found")
	}
	err := q.QueryRow(ctx, `SELECT id, org_id, email, locale, expires_at, accepted_at, revoked_at, org_name, org_archived,
		org_logo_file_id, org_banner_file_id
		FROM app_invite_by_token($1)`, hashToken(token)).
		Scan(&f.ID, &f.OrgID, &f.Link.Email, &f.Link.Locale, &f.Link.ExpiresAt, &accepted, &revoked, &f.Link.OrgName, &orgArchived,
			&f.OrgLogoFileID, &f.OrgBannerFileID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return f, errLink("invite_not_found")
	case err != nil:
		return f, err
	}
	switch status(accepted, revoked, f.Link.ExpiresAt, now) {
	case StatusAccepted:
		return f, errLink("invite_used")
	case StatusRevoked:
		return f, errLink("invite_revoked")
	case StatusExpired:
		return f, errLink("invite_expired")
	}
	if orgArchived {
		return f, errLink("invite_org_archived")
	}
	// Global accounts are readable without a scope (accounts RLS).
	_, err = dbq.New(q).GetGlobalAccountByEmail(ctx, f.Link.Email)
	switch {
	case err == nil:
		f.Link.HasAccount = true
	case !errors.Is(err, pgx.ErrNoRows):
		return f, err
	}
	return f, nil
}

// HandleLookup answers POST /public/invites/lookup {token}: what the invite
// page shows before acceptance. Rate-limited per client IP.
func (s *Service) HandleLookup(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	if err := s.limit(w, r); err != nil {
		return err
	}
	var in struct {
		Token string `json:"token"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	var f Found
	err := db.InTx(r.Context(), s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) (err error) {
		f, err = Lookup(r.Context(), tx, in.Token, s.now())
		return err
	})
	if err != nil {
		return err
	}
	if m := s.cfg.Media; m != nil {
		f.Link.OrgLogoURL = m.OrgMediaURL(f.OrgID, f.OrgLogoFileID)
		f.Link.OrgBannerURL = m.OrgMediaURL(f.OrgID, f.OrgBannerFileID)
	}
	return httpx.JSON(w, http.StatusOK, map[string]Link{"invite": f.Link})
}

// limit applies the per-IP limit shared by lookup and accept.
func (s *Service) limit(w http.ResponseWriter, r *http.Request) error {
	key := "unknown"
	if ip, ok := auth.ClientIP(r, s.cfg.TrustProxyHeaders); ok {
		key = auth.LimitKey(ip)
	}
	if ok, retry := s.limiter.Allow(key); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
		return httpx.TooManyRequests()
	}
	return nil
}

// Accept results.
const (
	// AcceptedSignedIn: a new professor account was created and signed in.
	AcceptedSignedIn = "signed_in"
	// AcceptedSignIn: an existing professor joined the org and signs in as usual.
	AcceptedSignIn = "sign_in"
)

type acceptBody struct {
	Token         string `json:"token"`
	DisplayName   string `json:"display_name"`
	DisplayNameAr string `json:"display_name_ar"`
	Password      string `json:"password"`
	// The name parts (NM-T01s); without them display_name and
	// display_name_ar are used.
	names.Parts
}

// HandleAccept answers POST /public/invites/accept {token, first_name?,
// last_name?, first_name_ar?, last_name_ar?, password?} (an older client:
// display_name?, display_name_ar? instead of the parts). A new account's
// names follow package names (400 invalid_first_name, first_name_not_latin
// and the other part codes; from the single fields invalid_display_name,
// name_not_latin, invalid_name_ar, name_ar_not_arabic). A new address gets a professor account (its email counts as
// verified: the link reached it) and is signed in with the invite's org
// active; an existing professor gets the membership (a disabled one is
// re-activated) and signs in as usual. Rate-limited like the lookup.
func (s *Service) HandleAccept(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	if err := s.limit(w, r); err != nil {
		return err
	}
	var in acceptBody
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	// A first look, read-only, to know the org and whether a password is
	// needed; everything is checked again under a lock below.
	var first Found
	err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) (err error) {
		first, err = Lookup(ctx, tx, in.Token, s.now())
		return err
	})
	if err != nil {
		return err
	}
	var hash string
	var nm names.Stored
	if !first.Link.HasAccount {
		var nerr *httpx.Error
		if nm, nerr = names.New(in.Parts, in.DisplayName, in.DisplayNameAr); nerr != nil {
			if nerr.Code == names.CodeInvalid && !in.Parts.Given() {
				// The invite page's code for an empty or too long name.
				return httpx.BadRequest("invalid_display_name", "a name of 1 to 200 characters is required")
			}
			return nerr
		}
		// Hashed outside the transaction: argon2id is slow on purpose.
		if hash, err = s.cfg.Auth.HashPassword(ctx, in.Password); err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return err
			}
			return httpx.BadRequest("invalid_password", err.Error())
		}
	}

	acct, err := s.accept(ctx, in.Token, first.OrgID, newProfessor{hash: hash, names: nm})
	if err != nil {
		return err
	}
	if hash == "" {
		return httpx.JSON(w, http.StatusOK, map[string]any{"result": AcceptedSignIn, "org_id": first.OrgID})
	}
	c := auth.Client{UserAgent: r.UserAgent()}
	if ip, ok := auth.ClientIP(r, s.cfg.TrustProxyHeaders); ok {
		c.IP = &ip
	}
	sess, _, err := s.cfg.Auth.StartSessionInOrg(ctx, acct, c, first.OrgID)
	if errors.Is(err, auth.ErrAccountInactive) {
		return httpx.Conflict("account_disabled", "this professor's account is disabled")
	}
	if err != nil {
		return err
	}
	s.cfg.Auth.SetSessionCookie(w, sess)
	return httpx.JSON(w, http.StatusOK, map[string]any{"result": AcceptedSignedIn, "org_id": first.OrgID})
}

// newProfessor is what the acceptor chose or proved: a password hash for a
// new address, or a verified Google identity; names name a new account.
type newProfessor struct {
	hash   string
	google *auth.GoogleIdentity
	names  names.Stored
}

// accept is the acceptance transaction, for a password and for Google: it
// returns the professor who is now a member of org.
func (s *Service) accept(ctx context.Context, token string, org uuid.UUID, p newProfessor) (dbq.Account, error) {
	var acct dbq.Account
	// The invite's org only: org isolation covers the invite, membership and
	// audit rows, and accounts allow inserting a global professor from any
	// scope. No role, so no role-based policy (student accounts) applies.
	err := db.InTx(ctx, s.pool, db.Scope{OrgID: org}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		f, err := Lookup(ctx, tx, token, s.now())
		if err != nil {
			return err
		}
		inv, err := q.GetInviteForUpdate(ctx, dbq.GetInviteForUpdateParams{ID: f.ID, OrgID: f.OrgID})
		if err != nil {
			return notFound(err)
		}
		switch status(inv.AcceptedAt, inv.RevokedAt, inv.ExpiresAt, s.now()) {
		case StatusAccepted:
			return errLink("invite_used")
		case StatusRevoked:
			return errLink("invite_revoked")
		case StatusExpired:
			return errLink("invite_expired")
		}
		isNew := false
		acct, err = q.GetGlobalAccountByEmail(ctx, inv.Email)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			// A student may have signed up with the address since the invite.
			if student, err := isStudentEmail(ctx, tx, inv.Email); err != nil {
				return err
			} else if student {
				return errNotAProfessor()
			}
			var hash *string
			if p.google == nil {
				if p.hash == "" {
					// The account went away between the two looks.
					return httpx.Conflict("account_changed", "reload the invite page")
				}
				hash = &p.hash
			}
			isNew = true
			now := s.now()
			acct, err = q.CreatePasswordAccount(ctx, dbq.CreatePasswordAccountParams{
				ID: db.NewID(), Kind: db.RoleProfessor, Email: inv.Email, EmailVerifiedAt: &now,
				PasswordHash: hash, DisplayName: p.names.Latin, DisplayNameAr: p.names.Arabic, Locale: &inv.Locale,
				FirstName: p.names.First, LastName: p.names.Last, FirstNameAr: p.names.FirstAr, LastNameAr: p.names.LastAr,
			})
			var pe *pgconn.PgError
			if errors.As(err, &pe) && pe.Code == "23505" {
				// The address got an account at the same moment (another org's
				// invite, or a student signup): the reload says which.
				return httpx.Conflict("account_changed", "reload the invite page")
			}
			if err != nil {
				return err
			}
		case err != nil:
			return err
		case p.hash != "":
			// An account appeared since the first look: no password is set
			// over it; the page reloads and offers to sign in.
			return httpx.Conflict("account_changed", "reload the invite page")
		case acct.Kind != db.RoleProfessor:
			return errNotAProfessor()
		case acct.Status != "active":
			return httpx.Conflict("account_disabled", "this professor's account is disabled")
		}
		if p.google != nil {
			// An existing account is told by email; a new one needs no notice.
			accountURL := ""
			if !isNew {
				accountURL = auth.AccountURL(s.cfg.BaseURL)
			}
			if err := auth.LinkGoogle(ctx, tx, acct.ID, p.google.Subject, accountURL); err != nil {
				return err
			}
		}
		meta := map[string]any{"account": acct.ID, "new_account": isNew}
		if p.google != nil {
			meta["via"] = "google"
		}
		return s.join(ctx, tx, inv, f.OrgID, acct.ID, meta)
	})
	return acct, err
}

// join makes the professor a member of org and closes the invite, in the
// caller's transaction (scoped to org, the invite locked and open).
func (s *Service) join(ctx context.Context, tx pgx.Tx, inv dbq.Invite, org, professor uuid.UUID, meta map[string]any) error {
	q := dbq.New(tx)
	if err := q.UpsertActiveMembership(ctx, dbq.UpsertActiveMembershipParams{OrgID: org, ProfessorID: professor}); err != nil {
		return err
	}
	if _, err := q.MarkInviteAccepted(ctx, dbq.MarkInviteAcceptedParams{ID: inv.ID, OrgID: org}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, auth.Actor{AccountID: professor}, org, "invite.accepted", "invite", inv.ID, meta); err != nil {
		return err
	}
	// The admin home's onboarding and activity counters (M0-T23).
	return adminhome.Notify(ctx, tx, "invite")
}
