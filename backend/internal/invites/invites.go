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
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
)

// TTL is how long an invite link works (ROADMAP 2.4: 7 days).
const TTL = 7 * 24 * time.Hour

// Service serves the invite routes on the request pool.
type Service struct {
	pool    *pgxpool.Pool
	baseURL string
	now     func() time.Time
}

// New returns a Service; baseURL is PUBLIC_BASE_URL, the origin of the links
// in the emails.
func New(pool *pgxpool.Pool, baseURL string) *Service {
	return &Service{pool: pool, baseURL: strings.TrimRight(baseURL, "/"), now: time.Now}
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
	reg.Handle("GET /public/invites/{token}", authz.Public, s.HandleCheck)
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
	expires := inv.ExpiresAt
	if loc, err := time.LoadLocation(x.org.Timezone); err == nil {
		expires = expires.In(loc)
	}
	_, err = mailer.Enqueue(ctx, x.tx, mailer.Payload{
		Template: "invite", To: email, Locale: locale,
		Data: map[string]string{
			"org":     x.org.Name,
			"url":     s.baseURL + "/invite/" + token,
			"expires": expires.Format("02/01/2006"),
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
		return httpx.Conflict("org_archived", "restore the org before inviting professors")
	}
	// The email goes out in the professor's own language when they already
	// have an account, else the admin's choice, else the org's default.
	locale := in.Locale
	if locale == "" {
		locale = x.org.LocaleDefault
	}
	acct, err := x.q.GetGlobalAccountByEmail(ctx, email)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return err
	case acct.Kind != db.RoleProfessor:
		return httpx.Conflict("not_a_professor", "this address belongs to an account that is not a professor")
	default:
		member, err := x.q.IsActiveMember(ctx, dbq.IsActiveMemberParams{OrgID: x.org.ID, ProfessorID: acct.ID})
		if err != nil {
			return err
		}
		if member {
			return httpx.Conflict("already_member", "this professor is already a member of the org")
		}
		locale = acct.Locale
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
	meta := map[string]any{"existing_account": acct.ID != uuid.Nil}
	if replaces != nil {
		meta["replaces"] = *replaces
	}
	if err := audit.Org(ctx, x.q, x.actor, x.org.ID, "invite.created", "invite", inv.ID, meta); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]View{"invite": s.view(inv)})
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
		return httpx.Conflict("org_archived", "restore the org before inviting professors")
	}
	ctx := x.r.Context()
	if _, err := x.q.RevokeInvite(ctx, dbq.RevokeInviteParams{ID: old.ID, OrgID: x.org.ID}); err != nil {
		return err
	}
	inv, err := s.issue(ctx, x, old.Email, old.Locale, &old.ID)
	if err != nil {
		return err
	}
	if err := audit.Org(ctx, x.q, x.actor, x.org.ID, "invite.resent", "invite", inv.ID, map[string]any{"replaces": old.ID}); err != nil {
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
	if _, err := x.q.RevokeInvite(ctx, dbq.RevokeInviteParams{ID: inv.ID, OrgID: x.org.ID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, x.q, x.actor, x.org.ID, "invite.revoked", "invite", inv.ID, nil); err != nil {
		return err
	}
	now := s.now()
	inv.RevokedAt = &now
	return httpx.JSON(w, http.StatusOK, map[string]View{"invite": s.view(inv)})
}

// --- public link check ---

// Link is what an invite link shows before acceptance.
type Link struct {
	OrgName   string    `json:"org_name"`
	Email     string    `json:"email"`
	Locale    string    `json:"locale"`
	ExpiresAt time.Time `json:"expires_at"`
}

// errLink is how an unusable link is answered: 404 for a token that was never
// issued, 410 Gone with the reason for one that no longer works.
func errLink(code string) error {
	if code == "invite_not_found" {
		return httpx.NotFound(code)
	}
	return &httpx.Error{Status: http.StatusGone, Code: code, Message: "this invite link no longer works"}
}

// Check resolves a token to its invite: expired, revoked and used tokens, and
// invites of an archived org, are refused. M0-T13's acceptance builds on it.
func (s *Service) Check(ctx context.Context, token string) (uuid.UUID, uuid.UUID, Link, error) {
	var (
		id, org           uuid.UUID
		l                 Link
		accepted, revoked *time.Time
		orgArchived       bool
	)
	if token == "" || len(token) > 100 {
		return id, org, l, errLink("invite_not_found")
	}
	// No session and no org: the token is the credential. The definer
	// function returns this one invite only (migration 00007).
	err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id, org_id, email, locale, expires_at, accepted_at, revoked_at, org_name, org_archived
			FROM app_invite_by_token($1)`, hashToken(token)).
			Scan(&id, &org, &l.Email, &l.Locale, &l.ExpiresAt, &accepted, &revoked, &l.OrgName, &orgArchived)
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return id, org, l, errLink("invite_not_found")
	case err != nil:
		return id, org, l, err
	}
	switch status(accepted, revoked, l.ExpiresAt, s.now()) {
	case StatusAccepted:
		return id, org, l, errLink("invite_used")
	case StatusRevoked:
		return id, org, l, errLink("invite_revoked")
	case StatusExpired:
		return id, org, l, errLink("invite_expired")
	}
	if orgArchived {
		return id, org, l, errLink("invite_org_archived")
	}
	return id, org, l, nil
}

// HandleCheck answers GET /public/invites/{token}.
func (s *Service) HandleCheck(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	_, _, l, err := s.Check(r.Context(), r.PathValue("token"))
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]Link{"invite": l})
}
