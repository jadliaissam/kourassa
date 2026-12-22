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
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/oauth2"

	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
	"github.com/jadliaissam/kourassa/backend/internal/names"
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
	maxJoinCodeLen    = 16
	methodGoogle      = "google"
	// The flow's purpose; empty is a sign-in.
	purposeLink   = "link"
	purposeReauth = "reauth"
)

// Error codes the callback hands to the web (google_error).
const (
	googleFailed          = "google_failed"
	googleCancelled       = "google_cancelled"
	googleRateLimited     = "google_rate_limited"
	googleNoAccount       = "google_no_account"
	googleNeedClassLink   = "google_need_class_link"
	googleInvalidCode     = "google_invalid_code"
	googleInvitePending   = "google_invite_pending"
	googleAccountChanged  = "google_account_changed"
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
	// AuthTime is the auth_time claim, when the provider sends it.
	AuthTime int64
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
	// androidID is the Android OAuth client of the app (GOOGLE_ANDROID_CLIENT_ID):
	// the azp of an ID token the native plugin asks for. Empty: no native sign-in.
	androidID string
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
		client:    client,
		androidID: cfg.GoogleAndroidClientID,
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
	return g.verify(ctx, raw, nonce, false)
}

// verify checks an ID token (signature, issuer, audience, expiry, nonce) and
// reads the identity. native accepts the Android client as authorized party,
// for a token the app's Google plugin asked for with the web client as audience.
func (g *googleProvider) verify(ctx context.Context, raw, nonce string, native bool) (GoogleIdentity, error) {
	var id GoogleIdentity
	ctx = context.WithValue(ctx, oauth2.HTTPClient, g.client)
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
		AuthTime      int64  `json:"auth_time"`
	}
	if err := idt.Claims(&claims); err != nil {
		return id, errors.New("claims")
	}
	azpOK := claims.AZP == "" || claims.AZP == g.oauth.ClientID ||
		(native && g.androidID != "" && claims.AZP == g.androidID)
	if !azpOK {
		return id, errors.New("authorized party")
	}
	if idt.Subject == "" || len(idt.Subject) > 255 || claims.Email == "" || len(claims.Email) > maxEmailLen {
		return id, errors.New("subject or email")
	}
	return GoogleIdentity{Subject: idt.Subject, Email: claims.Email, EmailVerified: claims.EmailVerified, Name: claims.Name, HostedDomain: claims.HD, AuthTime: claims.AuthTime}, nil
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
	// JoinCode and Locale are for a student sign-up.
	JoinCode string `json:"j,omitempty"`
	Locale   string `json:"l,omitempty"`
	// Purpose with Session binds a link or a re-authentication to the session
	// that asked for it.
	Purpose string    `json:"p,omitempty"`
	Session uuid.UUID `json:"x"`
	Expires int64     `json:"e"`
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
	return httpx.JSON(w, http.StatusOK, map[string]bool{"google": s.GoogleEnabled(), "google_native": s.NativeGoogleEnabled()})
}

// HandleGoogleStart answers POST /app/auth/google/start: the provider URL to
// go to, and the flow cookie. Registered only when GoogleEnabled.
func (s *Service) HandleGoogleStart(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	_, key := s.clientOf(r)
	if err := s.limitGoogleStart(w, key); err != nil {
		return err
	}
	f, err := s.googleStartFlow(w, r)
	if err != nil {
		return err
	}
	return s.startGoogle(w, f)
}

// googleStartFlow reads the body of a start request into a flow.
func (s *Service) googleStartFlow(w http.ResponseWriter, r *http.Request) (googleFlow, error) {
	var in struct {
		ReturnTo    string `json:"return_to"`
		InviteToken string `json:"invite_token"`
		JoinCode    string `json:"join_code"`
		Locale      string `json:"locale"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return googleFlow{}, err
	}
	if len(in.InviteToken) > maxInviteTokenLen {
		return googleFlow{}, httpx.BadRequest("bad_request", "invalid invite token")
	}
	code := strings.TrimSpace(in.JoinCode)
	if len(code) > maxJoinCodeLen {
		return googleFlow{}, httpx.BadRequest("bad_request", "invalid join code")
	}
	return googleFlow{
		ReturnTo: safeReturnPath(in.ReturnTo), Invite: in.InviteToken,
		JoinCode: strings.ToUpper(code), Locale: mailer.NormalizeLocale(in.Locale),
	}, nil
}

func (s *Service) limitGoogleStart(w http.ResponseWriter, key string) error {
	if ok, retry := s.googleStartLimiter.Allow(key); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
		return httpx.TooManyRequests()
	}
	return nil
}

// sealGoogleFlow completes f (state, nonce, verifier, expiry) and sets the
// flow cookie.
func (s *Service) sealGoogleFlow(w http.ResponseWriter, f googleFlow) (googleFlow, error) {
	state, _, err := newToken()
	if err != nil {
		return f, err
	}
	nonce, _, err := newToken()
	if err != nil {
		return f, err
	}
	f.State, f.Nonce, f.Verifier = state, nonce, oauth2.GenerateVerifier()
	f.Expires = s.now().Add(googleFlowTTL).Unix()
	b, err := json.Marshal(f)
	if err != nil {
		return f, err
	}
	s.setGoogleCookie(w, base64.RawURLEncoding.EncodeToString(b), int(googleFlowTTL.Seconds()))
	return f, nil
}

// startGoogle completes f, sets the flow cookie and answers the provider URL.
func (s *Service) startGoogle(w http.ResponseWriter, f googleFlow, opts ...oauth2.AuthCodeOption) error {
	f, err := s.sealGoogleFlow(w, f)
	if err != nil {
		return err
	}
	opts = append(opts, oidc.Nonce(f.Nonce), oauth2.S256ChallengeOption(f.Verifier),
		oauth2.SetAuthURLParam("prompt", "select_account"))
	u := s.google.oauth.AuthCodeURL(f.State, opts...)
	return httpx.JSON(w, http.StatusOK, map[string]string{"url": u})
}

// HandleGoogleLink answers POST /app/me/google/link {return_to?} (Self): a
// flow that links a Google identity to this session's account.
func (s *Service) HandleGoogleLink(w http.ResponseWriter, r *http.Request) error {
	return s.startOwnGoogle(w, r, purposeLink)
}

// HandleGoogleReauth answers POST /app/me/google/reauth {return_to?} (Self):
// the re-authentication of an account without a password.
func (s *Service) HandleGoogleReauth(w http.ResponseWriter, r *http.Request) error {
	return s.startOwnGoogle(w, r, purposeReauth)
}

func (s *Service) startOwnGoogle(w http.ResponseWriter, r *http.Request, purpose string) error {
	w.Header().Set("Cache-Control", "no-store")
	a, _ := ActorFrom(r.Context())
	if err := s.limitGoogleStart(w, "account:"+a.AccountID.String()); err != nil {
		return err
	}
	var in struct {
		ReturnTo string `json:"return_to"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	switch {
	case a.Kind == db.RolePlatformAdmin:
		return httpx.Forbidden(googlePasswordOnly)
	case purpose == purposeReauth && a.HasPassword:
		return httpx.BadRequest("has_password", "confirm with the password")
	case purpose == purposeReauth && !a.GoogleLinked:
		return httpx.BadRequest("not_linked", "no Google account is linked")
	}
	opts := []oauth2.AuthCodeOption{oauth2.SetAuthURLParam("login_hint", a.Email)}
	if purpose == purposeReauth {
		opts = append(opts, oauth2.SetAuthURLParam("max_age", "0"))
	}
	return s.startGoogle(w, googleFlow{ReturnTo: safeReturnPath(in.ReturnTo), Purpose: purpose, Session: a.SessionID}, opts...)
}

// HandleGoogleUnlink answers DELETE /app/me/google (Self): 204, also when
// nothing was linked; 409 no_password for an account that would be left
// without a way in.
func (s *Service) HandleGoogleUnlink(w http.ResponseWriter, r *http.Request) error {
	a, _ := ActorFrom(r.Context())
	ctx := r.Context()
	err := db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		n, err := q.UnlinkAccountGoogle(ctx, a.AccountID)
		if err != nil {
			return err
		}
		acct, err := q.GetAccount(ctx, a.AccountID)
		if err != nil {
			return err
		}
		if n == 0 {
			if acct.GoogleSub != nil {
				return httpx.Conflict("no_password", "set a password before unlinking Google")
			}
			return nil
		}
		return insertAuditIn(ctx, q, acct.OrgID, &a.AccountID, "auth.google_unlinked", &a.AccountID, nil)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// redirectTo answers 303 to a path of this site.
func redirectTo(w http.ResponseWriter, path string) {
	if u, err := url.Parse(path); err == nil {
		path = u.String() // escapes what a header cannot carry
	}
	w.Header().Set("Location", path)
	w.WriteHeader(http.StatusSeeOther)
}

// accountPath is where a link or a re-authentication lands.
const accountPath = "/account"

// AccountURL is the account page of the site at base, for emails.
func AccountURL(base string) string { return strings.TrimRight(base, "/") + accountPath }

// withQuery adds key=value to a path of this site.
func withQuery(path, key, value string) string {
	u, err := url.Parse(path)
	if err != nil {
		u = &url.URL{Path: accountPath}
	}
	q := u.Query()
	q.Set(key, value)
	u.RawQuery = q.Encode()
	return u.String()
}

// ownTarget is where a link or a re-authentication returns.
func ownTarget(f googleFlow) string {
	if f.ReturnTo != "" {
		return f.ReturnTo
	}
	return accountPath
}

func redirectError(w http.ResponseWriter, f googleFlow, code string) {
	redirectTo(w, errorPath(f, code))
}

// errorPath is the page of this site that shows a refusal.
func errorPath(f googleFlow, code string) string {
	if f.Purpose != "" {
		return withQuery(ownTarget(f), "google_error", code)
	}
	q := url.Values{"google_error": {code}}
	page := "/login"
	if f.Invite != "" {
		page = "/invite"
	} else if f.ReturnTo != "" {
		q.Set("returnTo", f.ReturnTo)
	}
	return page + "?" + q.Encode()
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
	sess, target, err := s.finishGoogle(ctx, r, c, f, id)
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
	if sess.Token != "" {
		s.setCookie(w, sess.Token, sess.ExpiresAt)
	}
	redirectTo(w, target)
	return nil
}

// finishGoogle acts on a verified identity: a link or a re-authentication, an
// invitation, or a sign-in or sign-up. It returns the new session, if any, and
// the path to land on; a refusal is an *httpx.Error.
func (s *Service) finishGoogle(ctx context.Context, r *http.Request, c Client, f googleFlow, id GoogleIdentity) (Session, string, error) {
	var (
		sess   Session
		target string
		err    error
	)
	switch {
	case f.Purpose != "":
		target, err = s.googleOwn(ctx, r, f, id)
	case f.Invite != "":
		sess, err = s.googleInvite(ctx, f.Invite, id, c)
		target = f.ReturnTo
		if target == "" {
			target = "/workspace"
		}
	default:
		sess, target, err = s.googleLogin(ctx, r, f, id, c)
	}
	return sess, target, err
}

// googleOwn links or re-authenticates the account signed in on the very
// session that started the flow; it starts no session.
func (s *Service) googleOwn(ctx context.Context, r *http.Request, f googleFlow, id GoogleIdentity) (string, error) {
	token, ok := s.SessionToken(r)
	if !ok {
		return "", googleRefusal(googleFailed)
	}
	a, err := s.Peek(ctx, token)
	if errors.Is(err, ErrNoSession) {
		return "", googleRefusal(googleFailed)
	} else if err != nil {
		return "", err
	}
	if a.SessionID != f.Session || a.Impersonating() || a.Kind == db.RolePlatformAdmin {
		return "", googleRefusal(googleFailed)
	}
	var acct dbq.Account
	scope := a.Scope()
	scope.ReadOnly = true
	if err := db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) (err error) {
		acct, err = dbq.New(tx).GetAccount(ctx, a.AccountID)
		return err
	}); err != nil {
		return "", err
	}
	switch f.Purpose {
	case purposeReauth:
		if acct.PasswordHash != nil || acct.GoogleSub == nil || *acct.GoogleSub != id.Subject {
			s.auditFailedGoogleReauth(ctx, a)
			return "", googleRefusal(GoogleAccountMismatch)
		}
		// auth_time is optional at Google; when sent, it must be recent.
		if id.AuthTime != 0 && s.now().Sub(time.Unix(id.AuthTime, 0)) > ReauthWindow {
			s.auditFailedGoogleReauth(ctx, a)
			return "", googleRefusal(googleFailed)
		}
		if err := s.MarkReauthenticated(ctx, a, methodGoogle); err != nil {
			return "", err
		}
		return withQuery(ownTarget(f), "google", "reauthenticated"), nil
	case purposeLink:
		switch {
		case !id.EmailVerified:
			return "", googleRefusal(GoogleUnverifiedEmail)
		case !SameEmail(acct.Email, id.Email):
			return "", googleRefusal(GoogleEmailMismatch)
		}
		err := db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
			if err := LinkGoogle(ctx, tx, a.AccountID, id.Subject, AccountURL(s.cfg.PublicBaseURL)); err != nil {
				return err
			}
			if acct.EmailVerifiedAt != nil || !id.authoritative() {
				return nil
			}
			// Google runs the mailbox: the address is confirmed.
			if acct.Kind == db.RoleStudent {
				return s.claimUnverified(ctx, tx, acct, a.SessionID)
			}
			return s.markVerified(ctx, tx, a.AccountID)
		})
		if err != nil {
			return "", err
		}
		return withQuery(ownTarget(f), "google", "linked"), nil
	}
	return "", googleRefusal(googleFailed)
}

func (s *Service) auditFailedGoogleReauth(ctx context.Context, a Actor) {
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	err := db.InTx(actx, s.pool, db.Scope{AccountID: a.AccountID, Role: a.Kind}, func(tx pgx.Tx) error {
		return insertAudit(actx, dbq.New(tx), &a.AccountID, "auth.reauth_failed", &a.AccountID,
			map[string]any{"session": a.SessionID, "method": methodGoogle})
	})
	if err != nil {
		slog.ErrorContext(ctx, "audit reauth failure", "err", err)
	}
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

// googleFound is the account a Google identity leads to.
type googleFound struct {
	acct  dbq.Account
	bySub bool
	// status is the account's, or 'deletion_scheduled' for a student's staff
	// deletion.
	status string
}

// findGoogle looks the identity up: by google_sub, else (verified email only)
// by address, professors and the admin before students. nil: no account.
func (s *Service) findGoogle(ctx context.Context, id GoogleIdentity) (*googleFound, error) {
	var (
		found *googleFound
		// A student found outside any scope, to be read in its own.
		studentID, studentOrg uuid.UUID
		status                string
		bySub                 bool
	)
	err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		a, err := q.GetGlobalAccountByGoogleSub(ctx, id.Subject)
		if err == nil {
			found = &googleFound{acct: a, bySub: true, status: a.Status}
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		err = tx.QueryRow(ctx, `SELECT id, org_id, status FROM app_student_by_google_sub($1)`, id.Subject).
			Scan(&studentID, &studentOrg, &status)
		if err == nil {
			bySub = true
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if !id.EmailVerified {
			return nil
		}
		a, err = q.GetGlobalAccountByEmail(ctx, id.Email)
		if err == nil {
			// The database's lower() folds more than ASCII.
			if SameEmail(a.Email, id.Email) {
				found = &googleFound{acct: a, status: a.Status}
			}
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		rows, err := q.StudentLogins(ctx, id.Email)
		if err != nil || len(rows) == 0 {
			return err
		}
		studentID, studentOrg, status = rows[0].ID, rows[0].OrgID, rows[0].Status
		return nil
	})
	if err != nil || found != nil || studentID == uuid.Nil {
		return found, err
	}
	a, err := s.studentAccount(ctx, studentID, studentOrg)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !bySub && !SameEmail(a.Email, id.Email)) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return &googleFound{acct: a, bySub: bySub, status: status}, nil
}

// googleLogin signs in the account behind a verified token: by google_sub,
// else by a verified email Google is authoritative for (which links it). An
// unknown address becomes a student, only with a class join code.
func (s *Service) googleLogin(ctx context.Context, r *http.Request, f googleFlow, id GoogleIdentity, c Client) (Session, string, error) {
	found, err := s.findGoogle(ctx, id)
	if err != nil {
		return Session{}, "", fmt.Errorf("find account: %w", err)
	}
	refuse := func(code, reason string) (Session, string, error) {
		var target *uuid.UUID
		if found != nil {
			target = &found.acct.ID
		}
		s.auditFailure(ctx, target, map[string]any{"reason": reason, "method": methodGoogle})
		return Session{}, "", googleRefusal(code)
	}
	if found == nil {
		if !id.EmailVerified {
			return refuse(GoogleUnverifiedEmail, "unverified_email")
		}
		var student, invited bool
		if err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) error {
			// A login email of an account (LE-T01s) counts as taken, like a
			// student of an archived institution: no new student with it.
			return tx.QueryRow(ctx, `SELECT app_email_is_student($1) OR EXISTS (SELECT 1 FROM account_emails e WHERE lower(e.email) = lower($1)),
			                                app_email_has_open_invite($1, $2)`, id.Email, s.now()).
				Scan(&student, &invited)
		}); err != nil {
			return Session{}, "", fmt.Errorf("check address: %w", err)
		}
		switch {
		case student: // of an archived institution, or a login email
			return refuse(googleNoAccount, "unknown_account")
		case invited:
			return refuse(googleInvitePending, "invite_pending")
		case f.JoinCode == "":
			return refuse(googleNeedClassLink, "unknown_account")
		}
		return s.googleSignup(ctx, r, f, id, c)
	}
	acct := found.acct
	student := acct.Kind == db.RoleStudent
	switch {
	case acct.Kind == db.RolePlatformAdmin:
		return refuse(googlePasswordOnly, "password_only")
	case !found.bySub && acct.GoogleSub != nil && *acct.GoogleSub != id.Subject:
		return refuse(GoogleAccountMismatch, "other_identity")
	case found.status == "deletion_scheduled":
		return refuse(googleAccountDisabled, "deletion_scheduled")
	case found.status != "active" && !(student && found.status == "pending_deletion"):
		return refuse(googleAccountDisabled, "inactive")
	case !found.bySub && !id.authoritative():
		return refuse(googleNotLinkable, "not_authoritative")
	}
	// A student who asked for deletion signs in to cancel it.
	if found.status == "pending_deletion" {
		if err := s.cancelDeletion(ctx, acct.ID, *acct.OrgID); err != nil {
			return Session{}, "", err
		}
	}
	if !found.bySub {
		err := s.linkAtSignIn(ctx, acct, id)
		var he *httpx.Error
		if errors.As(err, &he) {
			return refuse(he.Code, "other_identity")
		}
		if err != nil {
			return Session{}, "", fmt.Errorf("link google identity: %w", err)
		}
	}
	if student {
		if acct, err = s.studentAccount(ctx, acct.ID, *acct.OrgID); errors.Is(err, pgx.ErrNoRows) {
			return refuse(googleNoAccount, "unknown_account") // purged meanwhile
		} else if err != nil {
			return Session{}, "", err
		}
	} else if !found.bySub {
		acct.GoogleSub = &id.Subject
	}
	sess, _, err := s.StartSession(ctx, acct, c)
	if errors.Is(err, ErrAccountInactive) {
		return refuse(googleAccountDisabled, "inactive")
	}
	return sess, landing(f, acct.Kind), err
}

// landing is where a sign-in goes.
func landing(f googleFlow, kind string) string {
	switch {
	case f.ReturnTo != "":
		return f.ReturnTo
	case kind != db.RoleStudent:
		return "/workspace"
	case f.JoinCode != "":
		return "/join?code=" + url.QueryEscape(f.JoinCode)
	}
	return "/home"
}

// linkAtSignIn links an account found by its address.
func (s *Service) linkAtSignIn(ctx context.Context, acct dbq.Account, id GoogleIdentity) error {
	scope := db.Scope{AccountID: acct.ID, Role: acct.Kind}
	if acct.OrgID != nil {
		scope.OrgID = *acct.OrgID
	}
	return db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) error {
		// Only a student opens an account without proving the address.
		if acct.Kind == db.RoleStudent {
			if err := s.claimUnverified(ctx, tx, acct, uuid.Nil); err != nil {
				return err
			}
		}
		return LinkGoogle(ctx, tx, acct.ID, id.Subject, AccountURL(s.cfg.PublicBaseURL))
	})
}

// claimUnverified takes over a student's account whose address was never
// confirmed, once Google proves it: whoever opened it may be someone else, so
// its password, open codes, reset links and sessions go (all but keep, when
// set). A confirmed account is left alone.
func (s *Service) claimUnverified(ctx context.Context, tx pgx.Tx, acct dbq.Account, keep uuid.UUID) error {
	q := dbq.New(tx)
	now := s.now()
	claimed, err := q.ClaimUnverifiedAccount(ctx, dbq.ClaimUnverifiedAccountParams{ID: acct.ID, Now: &now})
	if err != nil || claimed == 0 {
		return err
	}
	if err := q.SpendEmailVerifications(ctx, dbq.SpendEmailVerificationsParams{Now: &now, AccountID: acct.ID}); err != nil {
		return err
	}
	if err := q.SpendPasswordResets(ctx, dbq.SpendPasswordResetsParams{AccountID: acct.ID, Now: &now}); err != nil {
		return err
	}
	var n int64
	if keep == uuid.Nil {
		n, err = q.DeleteAllAccountSessions(ctx, acct.ID)
	} else {
		n, err = q.DeleteOtherAccountSessions(ctx, dbq.DeleteOtherAccountSessionsParams{AccountID: acct.ID, Keep: keep})
	}
	if err != nil {
		return err
	}
	return insertAuditIn(ctx, q, acct.OrgID, &acct.ID, "auth.account_claimed", &acct.ID, map[string]any{"sessions_ended": n})
}

// googleStudentName is Google's name made fit for a student's, else the
// address's local part.
func googleStudentName(name, email string) string {
	local, _, _ := strings.Cut(email, "@")
	for _, v := range []string{name, local} {
		v = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) && !unicode.IsSpace(r) {
				return -1
			}
			return r
		}, strings.ToValidUTF8(v, ""))
		v = strings.Join(strings.Fields(v), " ")
		if r := []rune(v); len(r) > maxNameLen {
			v = string(r[:maxNameLen])
		}
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return "?"
}

// googleSignup creates the student of the class f.JoinCode opens, without a
// password, under the checks and the per-IP limit of the password sign-up.
// Where Google does not run the mailbox, the address is verified by the usual
// code.
func (s *Service) googleSignup(ctx context.Context, r *http.Request, f googleFlow, id GoogleIdentity, c Client) (Session, string, error) {
	_, key := s.clientOf(r)
	if ok, _ := s.signupLimiter.Allow(key); !ok {
		return Session{}, "", googleRefusal(googleRateLimited)
	}
	if a, err := mail.ParseAddress(id.Email); err != nil || a.Address != id.Email {
		return Session{}, "", errors.New("google address is not usable")
	}
	class, err := s.classByCode(ctx, f.JoinCode)
	var he *httpx.Error
	if errors.As(err, &he) {
		s.auditFailure(ctx, nil, map[string]any{"reason": "invalid_code", "method": methodGoogle})
		return Session{}, "", googleRefusal(googleInvalidCode)
	} else if err != nil {
		return Session{}, "", err
	}
	locale := mailer.NormalizeLocale(f.Locale)
	var verified *time.Time
	if id.authoritative() {
		now := s.now()
		verified = &now
	}
	accountID := db.NewID()
	var acct dbq.Account
	err = db.InTx(ctx, s.pool, db.Scope{OrgID: class.OrgID, AccountID: accountID}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		var err error
		acct, err = q.CreatePasswordAccount(ctx, dbq.CreatePasswordAccountParams{ID: accountID, Kind: db.RoleStudent, OrgID: &class.OrgID,
			Email: id.Email, EmailVerifiedAt: verified, DisplayName: googleStudentName(id.Name, id.Email),
			DisplayNameAr: names.ArabicIfValid(id.Name), Locale: &locale})
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23505" {
			return googleRefusal(googleAccountChanged)
		} else if err != nil {
			return err
		}
		if err := LinkGoogle(ctx, tx, acct.ID, id.Subject, ""); err != nil {
			return err
		}
		if verified == nil {
			if err := s.issueVerification(ctx, tx, acct); err != nil {
				return err
			}
		}
		if err := insertAuditIn(ctx, q, &class.OrgID, &accountID, "student.signed_up", &accountID,
			map[string]any{"class": class.ClassID, "method": methodGoogle}); err != nil {
			return err
		}
		acct, err = q.GetAccount(ctx, accountID)
		return err
	})
	if err != nil {
		return Session{}, "", err
	}
	sess, _, err := s.StartSession(ctx, acct, c)
	target := landing(f, db.RoleStudent)
	if verified == nil {
		target = "/verify-email?returnTo=" + url.QueryEscape(target)
	}
	return sess, target, err
}

// LinkGoogle records sub as the account's Google identity, in the caller's
// transaction, which it scopes to that account for the write (the update
// policy) and then restores. An account already linked to sub is left as is; another identity, or an
// identity another account holds, is a GoogleAccountMismatch refusal (the
// transaction must then be rolled back). A new link is audited and, with an
// accountURL, announced to the account's address. A student's link is audited
// in its institution, which the caller's scope must name.
func LinkGoogle(ctx context.Context, tx pgx.Tx, account uuid.UUID, sub, accountURL string) error {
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
	a, err := q.GetAccount(ctx, account)
	if err != nil {
		return err
	}
	if n == 0 {
		if a.GoogleSub == nil || *a.GoogleSub != sub {
			return googleRefusal(GoogleAccountMismatch)
		}
	} else {
		if err := insertAuditIn(ctx, q, a.OrgID, &account, "auth.google_linked", &account, nil); err != nil {
			return err
		}
		if accountURL != "" {
			if _, err := mailer.Enqueue(ctx, tx, mailer.Payload{Template: "google_linked", To: a.Email, Locale: a.Locale,
				Data: map[string]string{"url": accountURL}}); err != nil {
				return err
			}
		}
	}
	// On a refusal or an error above, the caller rolls back instead.
	_, err = tx.Exec(ctx, setAccount, before)
	return err
}

// maxIDTokenLen bounds the ID token a native sign-in posts (a Google token is
// about 1 KiB).
const maxIDTokenLen = 8 << 10

// NativeGoogleEnabled reports whether the app's native Google sign-in is
// configured: Google sign-in plus the Android client id.
func (s *Service) NativeGoogleEnabled() bool { return s.google != nil && s.google.androidID != "" }

// HandleGoogleNativeStart answers POST /app/auth/google/native/start with the
// same body as the web start: the nonce the app's Google plugin must put in the
// ID token, and the flow cookie. Registered only when NativeGoogleEnabled.
func (s *Service) HandleGoogleNativeStart(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	_, key := s.clientOf(r)
	if err := s.limitGoogleStart(w, key); err != nil {
		return err
	}
	f, err := s.googleStartFlow(w, r)
	if err != nil {
		return err
	}
	f, err = s.sealGoogleFlow(w, f)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]string{"nonce": f.Nonce, "client_id": s.google.oauth.ClientID})
}

// HandleGoogleNative answers POST /app/auth/google/native {id_token}: the
// callback's work for an ID token the app obtained natively. Always 200
// {"redirect": path} (the landing path, or the page that shows the refusal),
// as the callback always redirects. Registered only when NativeGoogleEnabled.
func (s *Service) HandleGoogleNative(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	c, key := s.clientOf(r)
	c.Method = methodGoogle
	var in struct {
		IDToken string `json:"id_token"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	f, ok := s.googleFlowOf(r)
	reply := func(path string) error { return httpx.JSON(w, http.StatusOK, map[string]string{"redirect": path}) }
	if allowed, _ := s.limiter.Allow(key); !allowed {
		return reply(errorPath(f, googleRateLimited))
	}
	// A flow of this route is never a link or a re-authentication: those
	// start from a session, through the web callback.
	if !ok || f.Purpose != "" || in.IDToken == "" || len(in.IDToken) > maxIDTokenLen {
		return reply(errorPath(f, googleFailed))
	}
	s.setGoogleCookie(w, "", -1)
	id, err := s.google.verify(ctx, in.IDToken, f.Nonce, true)
	if err != nil {
		slog.WarnContext(ctx, "google native sign-in rejected", "step", err.Error())
		return reply(errorPath(f, googleFailed))
	}
	sess, target, err := s.finishGoogle(ctx, r, c, f, id)
	var refusal *httpx.Error
	switch {
	case errors.As(err, &refusal):
		return reply(errorPath(f, refusal.Code))
	case err != nil:
		slog.ErrorContext(ctx, "google native sign-in", "err", err)
		return reply(errorPath(f, googleFailed))
	}
	if sess.Token != "" {
		s.setCookie(w, sess.Token, sess.ExpiresAt)
	}
	return reply(target)
}
