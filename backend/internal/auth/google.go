package auth

// Google sign-in (docs/specs/auth.md "Google sign-in"): authorization code
// with state, nonce and PKCE bound to the browser by a short-lived cookie.
// Nothing here logs or redirects with a token, a code or a provider's detail.

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/oauth2"

	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// GoogleCallbackPath is the redirect URI's path, as registered at Google.
const GoogleCallbackPath = "/app/auth/google/callback"

// Names of the cookie binding a flow to the browser (the __Host- one when
// the session cookie is Secure).
const (
	googleCookie      = "__Host-kourassa_google"
	googlePlainCookie = "kourassa_google"
)

const (
	googleFlowTTL     = 10 * time.Minute
	googleHTTPTimeout = 10 * time.Second
	maxReturnToLen    = 500
	maxInviteTokenLen = 100
	methodGoogle      = "google"
)

// Error codes the callback hands to the web (google_error).
const (
	googleFailed          = "google_failed"
	googleCancelled       = "google_cancelled"
	googleRateLimited     = "google_rate_limited"
	googleNoAccount       = "google_no_account"
	googleStudent         = "google_student_unavailable"
	googlePasswordOnly    = "google_password_only"
	googleAccountDisabled = "google_account_disabled"
	googleNotLinkable     = "google_email_not_authoritative"
	// GoogleUnverifiedEmail: Google has not verified the address.
	GoogleUnverifiedEmail = "google_unverified_email"
	// GoogleAccountMismatch: the account has another Google identity, or the
	// identity another account.
	GoogleAccountMismatch = "google_account_mismatch"
	// GoogleEmailMismatch: not the invited address.
	GoogleEmailMismatch = "google_email_mismatch"
)

// GoogleIdentity is what a verified ID token says.
type GoogleIdentity struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
	// HostedDomain is the hd claim: the Google Workspace domain, if any.
	HostedDomain string
}

// authoritative reports whether Google itself runs the address's mailbox: a
// Gmail address, or one of the account's Workspace domain. Elsewhere
// email_verified only says the address was checked once, which is not enough
// to take over an existing account.
func (id GoogleIdentity) authoritative() bool {
	at := strings.LastIndex(id.Email, "@")
	if at < 0 {
		return false
	}
	domain := id.Email[at+1:]
	return SameEmail(domain, "gmail.com") || SameEmail(domain, "googlemail.com") ||
		(id.HostedDomain != "" && SameEmail(domain, id.HostedDomain))
}

// GoogleInvites accepts a professor invitation for a Google identity (the
// invites service). A refusal is an *httpx.Error whose Code goes to the web.
type GoogleInvites interface {
	AcceptWithGoogle(ctx context.Context, token string, id GoogleIdentity) (dbq.Account, uuid.UUID, error)
}

// SetGoogleInvites plugs in invitation acceptance (the invites service
// imports auth). Call it while wiring routes, before serving.
func (s *Service) SetGoogleInvites(g GoogleInvites) { s.googleInvites = g }

// GoogleEnabled reports whether Google sign-in is configured.
func (s *Service) GoogleEnabled() bool { return s.google != nil }

type googleProvider struct {
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
	client   *http.Client
}

// newGoogle builds the client from fixed endpoints (no discovery request at
// startup), or from the fake provider's origin. now is the verifier's clock.
func newGoogle(cfg config.Config, now func() time.Time) *googleProvider {
	issuer := "https://accounts.google.com"
	authURL := "https://accounts.google.com/o/oauth2/v2/auth"
	tokenURL := "https://oauth2.googleapis.com/token"
	keysURL := "https://www.googleapis.com/oauth2/v3/certs"
	if base := cfg.GoogleIssuerURL; base != "" {
		issuer, authURL, tokenURL, keysURL = base, base+"/authorize", base+"/token", base+"/jwks"
	}
	client := &http.Client{Timeout: googleHTTPTimeout}
	keys := oidc.NewRemoteKeySet(oidc.ClientContext(context.Background(), client), keysURL)
	return &googleProvider{
		client: client,
		oauth: oauth2.Config{
			ClientID: cfg.GoogleClientID, ClientSecret: cfg.GoogleClientSecret,
			Endpoint:    oauth2.Endpoint{AuthURL: authURL, TokenURL: tokenURL, AuthStyle: oauth2.AuthStyleInParams},
			RedirectURL: cfg.PublicBaseURL + GoogleCallbackPath,
			Scopes:      []string{oidc.ScopeOpenID, "email", "profile"},
		},
		verifier: oidc.NewVerifier(issuer, keys, &oidc.Config{ClientID: cfg.GoogleClientID, Now: now}),
	}
}

// identity exchanges the code and verifies the ID token. The error names the
// failed step only: the library's errors can quote the provider's answer.
func (g *googleProvider) identity(ctx context.Context, code, verifier, nonce string) (GoogleIdentity, error) {
	var id GoogleIdentity
	ctx = context.WithValue(ctx, oauth2.HTTPClient, g.client)
	tok, err := g.oauth.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return id, errors.New("code exchange")
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok || raw == "" {
		return id, errors.New("no id token")
	}
	idt, err := g.verifier.Verify(ctx, raw)
	if err != nil {
		return id, errors.New("id token verification")
	}
	if subtle.ConstantTimeCompare([]byte(idt.Nonce), []byte(nonce)) != 1 {
		return id, errors.New("nonce")
	}
	var claims struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
		AZP           string `json:"azp"`
		HD            string `json:"hd"`
	}
	if err := idt.Claims(&claims); err != nil {
		return id, errors.New("claims")
	}
	if claims.AZP != "" && claims.AZP != g.oauth.ClientID {
		return id, errors.New("authorized party")
	}
	if idt.Subject == "" || len(idt.Subject) > 255 || claims.Email == "" || len(claims.Email) > maxEmailLen {
		return id, errors.New("subject or email")
	}
	return GoogleIdentity{Subject: idt.Subject, Email: claims.Email, EmailVerified: claims.EmailVerified, Name: claims.Name, HostedDomain: claims.HD}, nil
}

// SameEmail compares addresses ignoring ASCII case only: Unicode folding
// would let a look-alike letter match.
func SameEmail(a, b string) bool {
	lower := func(s string) string {
		return strings.Map(func(r rune) rune {
			if r >= 'A' && r <= 'Z' {
				return r + ('a' - 'A')
			}
			return r
		}, s)
	}
	return lower(a) == lower(b)
}

// safeReturnPath returns v when it is a path of this site, else "". The
// same rules as the web's safeReturnTo.
func safeReturnPath(v string) string {
	if len(v) > maxReturnToLen || !strings.HasPrefix(v, "/") || strings.HasPrefix(v, "//") || strings.Contains(v, `\`) ||
		strings.ContainsFunc(v, func(r rune) bool { return r < 0x20 || r == 0x7f }) ||
		v == "/login" || strings.HasPrefix(v, "/login?") || strings.HasPrefix(v, "/login#") {
		return ""
	}
	u, err := url.Parse(v)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil {
		return ""
	}
	return v
}

// googleFlow is the cookie's content.
type googleFlow struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
	ReturnTo string `json:"r,omitempty"`
	Invite   string `json:"i,omitempty"`
	Expires  int64  `json:"e"`
}

func (s *Service) googleCookieName() string {
	if s.cfg.CookieSecure {
		return googleCookie
	}
	return googlePlainCookie
}

func (s *Service) setGoogleCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: s.googleCookieName(), Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
}

// googleFlowOf reads the flow cookie. Its values are only ever compared or
// re-checked, so a browser that rewrites its own cookie gains nothing.
func (s *Service) googleFlowOf(r *http.Request) (googleFlow, bool) {
	var f googleFlow
	c, err := r.Cookie(s.googleCookieName())
	if err != nil {
		return googleFlow{}, false
	}
	b, err := base64.RawURLEncoding.DecodeString(c.Value)
	if err != nil || json.Unmarshal(b, &f) != nil {
		return googleFlow{}, false
	}
	if f.State == "" || f.Nonce == "" || f.Verifier == "" || s.now().Unix() >= f.Expires {
		return googleFlow{}, false
	}
	f.ReturnTo = safeReturnPath(f.ReturnTo)
	return f, true
}

func (s *Service) clientOf(r *http.Request) (Client, string) {
	c, key := Client{UserAgent: r.UserAgent()}, "unknown"
	if ip, ok := ClientIP(r, s.cfg.TrustProxyHeaders); ok {
		c.IP, key = &ip, LimitKey(ip)
	}
	return c, key
}

// HandleProviders answers GET /public/auth/providers.
func (s *Service) HandleProviders(w http.ResponseWriter, _ *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]bool{"google": s.GoogleEnabled()})
}

// HandleGoogleStart answers POST /app/auth/google/start: the provider URL to
// go to, and the flow cookie. Registered only when GoogleEnabled.
func (s *Service) HandleGoogleStart(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	_, key := s.clientOf(r)
	if ok, retry := s.googleStartLimiter.Allow(key); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
		return httpx.TooManyRequests()
	}
	var in struct {
		ReturnTo    string `json:"return_to"`
		InviteToken string `json:"invite_token"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if len(in.InviteToken) > maxInviteTokenLen {
		return httpx.BadRequest("bad_request", "invalid invite token")
	}
	state, _, err := newToken()
	if err != nil {
		return err
	}
	nonce, _, err := newToken()
	if err != nil {
		return err
	}
	f := googleFlow{
		State: state, Nonce: nonce, Verifier: oauth2.GenerateVerifier(),
		ReturnTo: safeReturnPath(in.ReturnTo), Invite: in.InviteToken, Expires: s.now().Add(googleFlowTTL).Unix(),
	}
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	s.setGoogleCookie(w, base64.RawURLEncoding.EncodeToString(b), int(googleFlowTTL.Seconds()))
	u := s.google.oauth.AuthCodeURL(f.State, oidc.Nonce(f.Nonce), oauth2.S256ChallengeOption(f.Verifier),
		oauth2.SetAuthURLParam("prompt", "select_account"))
	return httpx.JSON(w, http.StatusOK, map[string]string{"url": u})
}

// redirectTo answers 303 to a path of this site.
func redirectTo(w http.ResponseWriter, path string) {
	if u, err := url.Parse(path); err == nil {
		path = u.String() // escapes what a header cannot carry
	}
	w.Header().Set("Location", path)
	w.WriteHeader(http.StatusSeeOther)
}

func redirectError(w http.ResponseWriter, f googleFlow, code string) {
	q := url.Values{"google_error": {code}}
	page := "/login"
	if f.Invite != "" {
		page = "/invite"
	} else if f.ReturnTo != "" {
		q.Set("returnTo", f.ReturnTo)
	}
	redirectTo(w, page+"?"+q.Encode())
}

// HandleGoogleCallback answers GET /app/auth/google/callback, always with a
// redirect. Registered only when GoogleEnabled.
func (s *Service) HandleGoogleCallback(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	ctx := r.Context()
	c, key := s.clientOf(r)
	c.Method = methodGoogle
	f, ok := s.googleFlowOf(r)
	if allowed, _ := s.limiter.Allow(key); !allowed {
		redirectError(w, f, googleRateLimited)
		return nil
	}
	q := r.URL.Query()
	// A wrong state leaves the cookie: a forged link cannot cancel a flow.
	if !ok || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(f.State)) != 1 {
		redirectError(w, f, googleFailed)
		return nil
	}
	s.setGoogleCookie(w, "", -1)
	switch e := q.Get("error"); {
	case e == "access_denied":
		redirectError(w, f, googleCancelled)
		return nil
	case e != "" || q.Get("code") == "":
		redirectError(w, f, googleFailed)
		return nil
	}
	id, err := s.google.identity(ctx, q.Get("code"), f.Verifier, f.Nonce)
	if err != nil {
		slog.WarnContext(ctx, "google sign-in rejected", "step", err.Error())
		redirectError(w, f, googleFailed)
		return nil
	}
	var sess Session
	if f.Invite != "" {
		sess, err = s.googleInvite(ctx, f.Invite, id, c)
	} else {
		sess, err = s.googleLogin(ctx, id, c)
	}
	var refusal *httpx.Error
	switch {
	case errors.As(err, &refusal):
		redirectError(w, f, refusal.Code)
		return nil
	case err != nil:
		slog.ErrorContext(ctx, "google sign-in", "err", err)
		redirectError(w, f, googleFailed)
		return nil
	}
	s.setCookie(w, sess.Token, sess.ExpiresAt)
	target := f.ReturnTo
	if target == "" {
		target = "/workspace" // Google signs in professors only
	}
	redirectTo(w, target)
	return nil
}

func googleRefusal(code string) error {
	return &httpx.Error{Status: http.StatusForbidden, Code: code, Message: "google sign-in refused"}
}

func (s *Service) googleInvite(ctx context.Context, token string, id GoogleIdentity, c Client) (Session, error) {
	if s.googleInvites == nil {
		return Session{}, errors.New("invitation acceptance is not wired")
	}
	acct, org, err := s.googleInvites.AcceptWithGoogle(ctx, token, id)
	if err != nil {
		return Session{}, err
	}
	sess, _, err := s.StartSessionInOrg(ctx, acct, c, org)
	if errors.Is(err, ErrAccountInactive) {
		return Session{}, googleRefusal("account_disabled")
	}
	return sess, err
}

// googleLogin signs in the professor behind a verified token: by google_sub,
// else by a verified email Google is authoritative for (which links it). It
// creates nothing.
func (s *Service) googleLogin(ctx context.Context, id GoogleIdentity, c Client) (Session, error) {
	var (
		acct    *dbq.Account
		bySub   bool
		student bool
	)
	err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		a, err := q.GetGlobalAccountByGoogleSub(ctx, id.Subject)
		switch {
		case err == nil:
			acct, bySub = &a, true
			return nil
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		case !id.EmailVerified:
			return nil
		}
		a, err = q.GetGlobalAccountByEmail(ctx, id.Email)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return tx.QueryRow(ctx, `SELECT app_email_is_student($1)`, id.Email).Scan(&student)
		case err != nil:
			return err
		}
		// The database's lower() folds more than ASCII.
		if SameEmail(a.Email, id.Email) {
			acct = &a
		}
		return nil
	})
	if err != nil {
		return Session{}, fmt.Errorf("find account: %w", err)
	}
	refuse := func(code, reason string) (Session, error) {
		var target *uuid.UUID
		if acct != nil {
			target = &acct.ID
		}
		s.auditFailure(ctx, target, map[string]any{"reason": reason, "method": methodGoogle})
		return Session{}, googleRefusal(code)
	}
	switch {
	case acct == nil && !id.EmailVerified:
		return refuse(GoogleUnverifiedEmail, "unverified_email")
	case acct == nil && student:
		return refuse(googleStudent, "student")
	case acct == nil:
		return refuse(googleNoAccount, "unknown_account")
	case acct.Kind != db.RoleProfessor:
		return refuse(googlePasswordOnly, "password_only")
	case !bySub && acct.GoogleSub != nil && *acct.GoogleSub != id.Subject:
		return refuse(GoogleAccountMismatch, "other_identity")
	case acct.Status != "active":
		return refuse(googleAccountDisabled, "inactive")
	case !bySub && !id.authoritative():
		return refuse(googleNotLinkable, "not_authoritative")
	}
	if !bySub {
		err := db.InTx(ctx, s.pool, db.Scope{AccountID: acct.ID, Role: acct.Kind}, func(tx pgx.Tx) error {
			return LinkGoogle(ctx, tx, acct.ID, id.Subject)
		})
		var he *httpx.Error
		if errors.As(err, &he) {
			return refuse(he.Code, "other_identity")
		}
		if err != nil {
			return Session{}, fmt.Errorf("link google identity: %w", err)
		}
	}
	sess, _, err := s.StartSession(ctx, *acct, c)
	if errors.Is(err, ErrAccountInactive) {
		return refuse(googleAccountDisabled, "inactive")
	}
	return sess, err
}

// LinkGoogle records sub as the account's Google identity, in the caller's
// transaction, which it scopes to that account for the write (the update
// policy) and then restores. An account already linked to sub is left as is; another identity, or an
// identity another account holds, is a GoogleAccountMismatch refusal (the
// transaction must then be rolled back).
func LinkGoogle(ctx context.Context, tx pgx.Tx, account uuid.UUID, sub string) error {
	const setAccount = `SELECT set_config('app.account_id', $1, true)`
	var before string
	if err := tx.QueryRow(ctx, `SELECT coalesce(current_setting('app.account_id', true), '')`).Scan(&before); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, setAccount, account.String()); err != nil {
		return err
	}
	q := dbq.New(tx)
	n, err := q.LinkAccountGoogle(ctx, dbq.LinkAccountGoogleParams{ID: account, GoogleSub: sub})
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return googleRefusal(GoogleAccountMismatch)
	}
	if err != nil {
		return err
	}
	if n == 0 {
		a, err := q.GetAccount(ctx, account)
		if err != nil {
			return err
		}
		if a.GoogleSub == nil || *a.GoogleSub != sub {
			return googleRefusal(GoogleAccountMismatch)
		}
	} else if err := insertAudit(ctx, q, &account, "auth.google_linked", &account, nil); err != nil {
		return err
	}
	// On a refusal or an error above, the caller rolls back instead.
	_, err = tx.Exec(ctx, setAccount, before)
	return err
}
