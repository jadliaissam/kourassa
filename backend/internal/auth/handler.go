package auth

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

type actorKey struct{}

// ActorFrom returns the actor RequireSession stored in ctx.
func ActorFrom(ctx context.Context) (Actor, bool) {
	a, ok := ctx.Value(actorKey{}).(Actor)
	return a, ok
}

// WithActor returns ctx carrying a as the request's actor, as RequireSession
// stores it: for in-process calls of a route's handler (authz.Registry.Invoke).
func WithActor(ctx context.Context, a Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, a)
}

// The auth endpoints, registered by the server through authz.Registry:
//
//	POST /app/auth/login   HandleLogin   {email, password} -> 200 {account} + session cookie
//	POST /app/auth/logout  HandleLogout  -> 204, session ended, cookie cleared
//	GET  /app/me           HandleMe      -> 200 {account} (behind RequireSession)

// RequireSession runs next only for a request with a valid session cookie,
// with the Actor in the context (ActorFrom). The response carries a refreshed
// cookie whenever the sliding expiry moved. Without a session it answers 401
// and clears a stale cookie.
func (s *Service) RequireSession(next httpx.HandlerFunc) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		token, ok := s.SessionToken(r)
		if !ok {
			return httpx.Unauthorized("unauthenticated")
		}
		a, refreshed, err := s.Resolve(r.Context(), token)
		if errors.Is(err, ErrNoSession) {
			s.clearCookie(w)
			return httpx.Unauthorized("unauthenticated")
		}
		if err != nil {
			return err
		}
		if refreshed != nil {
			s.setCookie(w, token, *refreshed)
		}
		a.ViewLocale = httpx.RequestLocale(r, a.Locale)
		ctx := db.WithLocale(context.WithValue(r.Context(), actorKey{}, a), a.ViewLocale)
		return next(w, r.WithContext(ctx))
	}
}

type accountView struct {
	ID          uuid.UUID `json:"id"`
	Kind        string    `json:"kind"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name"`
	// DisplayNameAr is the Arabic-script name, null when unset: the own
	// account carries both stored names (docs/plans/NAMES.md decision 5).
	DisplayNameAr *string `json:"display_name_ar"`
	// The name parts (NM-T01s; docs/plans/NAMES.md decision 1), null when
	// unset: an account from before them has its full names only, and the
	// web proposes a split for the holder to confirm.
	FirstName   *string    `json:"first_name"`
	LastName    *string    `json:"last_name"`
	FirstNameAr *string    `json:"first_name_ar"`
	LastNameAr  *string    `json:"last_name_ar"`
	Locale      string     `json:"locale"`
	Theme       string     `json:"theme"`
	ActiveOrgID *uuid.UUID `json:"active_org_id"`
	// ImpersonatorID is set during a read-only impersonation: the web app
	// shows the banner (M0-T20).
	ImpersonatorID *uuid.UUID `json:"impersonator_id"`
	EmailVerified  bool       `json:"email_verified"`
	// PrefsSaved: locale and theme were saved by the account (M1-T07b).
	PrefsSaved bool `json:"prefs_saved"`
	// PinnedSections: the four class sections pinned on the phone (UX2-T04); null until chosen.
	PinnedSections []string `json:"pinned_sections"`
	// HasPassword and GoogleLinked drive the account page: Google can be
	// unlinked only with a password.
	HasPassword  bool `json:"has_password"`
	GoogleLinked bool `json:"google_linked"`
	// AppInstalled: the account has the Android app; the web then hides its
	// download card (docs/specs/mobile.md "Install prompt").
	AppInstalled bool `json:"app_installed"`
	// ActiveOrgTimezone is the IANA zone of the active org (M7-T09), read
	// whatever the org's state (an archived org is still read): the web
	// shows the account's dates in it. Null without an active org.
	ActiveOrgTimezone *string `json:"active_org_timezone"`
	// ActiveOrgLogoURL and ActiveOrgBannerURL show the active org's logo
	// and banner (MD-T01s); null when unset, without an active org or
	// without storage.
	ActiveOrgLogoURL   *string `json:"active_org_logo_url"`
	ActiveOrgBannerURL *string `json:"active_org_banner_url"`
}

// writeAccount answers with the account view of a, its active org's zone
// read on its own short transaction (orgs has no RLS).
func (s *Service) writeAccount(w http.ResponseWriter, ctx context.Context, status int, a Actor) error {
	v := accountView{
		ID: a.AccountID, Kind: a.Kind, Email: a.Email, DisplayName: a.DisplayName, DisplayNameAr: a.DisplayNameAr,
		FirstName: a.FirstName, LastName: a.LastName, FirstNameAr: a.FirstNameAr, LastNameAr: a.LastNameAr,
		Locale: a.Locale, Theme: a.Theme, ActiveOrgID: uuidPtr(a.ActiveOrgID), ImpersonatorID: uuidPtr(a.ImpersonatorID),
		EmailVerified: a.EmailVerified, PrefsSaved: a.PrefsSaved, PinnedSections: a.PinnedSections,
		HasPassword: a.HasPassword, GoogleLinked: a.GoogleLinked, AppInstalled: a.AppInstalled,
	}
	if a.ActiveOrgID != uuid.Nil {
		err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) error {
			o, err := dbq.New(tx).GetOrg(ctx, a.ActiveOrgID)
			if err == nil {
				v.ActiveOrgTimezone = &o.Timezone
				if s.media != nil {
					v.ActiveOrgLogoURL = s.media.OrgMediaURL(o.ID, o.LogoFileID)
					v.ActiveOrgBannerURL = s.media.OrgMediaURL(o.ID, o.BannerFileID)
				}
			}
			return err
		})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}
	return httpx.JSON(w, status, map[string]accountView{"account": v})
}

// HandleMe answers with the signed-in account; wrap it in RequireSession.
func (s *Service) HandleMe(w http.ResponseWriter, r *http.Request) error {
	a, _ := ActorFrom(r.Context())
	w.Header().Set("Cache-Control", "no-store")
	return s.writeAccount(w, r.Context(), http.StatusOK, a)
}

// maxLoginPasswordLen only bounds the work a request can cause; it is larger
// than MaxPasswordLen so a password set under an older rule still works.
const maxLoginPasswordLen = 1024

// HandleLogin starts a session from {email, password}. LOGIN_RATE_PER_MIN
// bounds the failed attempts per client IP (an attempt is taken up front and
// given back unless it fails).
func (s *Service) HandleLogin(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	ip, haveIP := ClientIP(r, s.cfg.TrustProxyHeaders)
	key := "unknown"
	if haveIP {
		key = LimitKey(ip)
	}
	if ok, retry := s.limiter.Allow(key); !ok {
		return httpx.RateLimited(retry)
	}
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Email == "" || in.Password == "" || len(in.Email) > maxEmailLen || len(in.Password) > maxLoginPasswordLen {
		return httpx.BadRequest("bad_request", "email and password are required")
	}
	c := Client{UserAgent: r.UserAgent()}
	if haveIP {
		c.IP = &ip
	}
	// Failures are counted per (address, IP) and per address across IPs,
	// alike for a known and an unknown address (SG-T02h).
	if blocked, retry := s.emails.loginBlocked(in.Email, key); blocked {
		return httpx.RateLimited(retry)
	}
	sess, actor, err := s.Login(r.Context(), in.Email, in.Password, c)
	if errors.Is(err, ErrInvalidCredentials) {
		sleep(r.Context(), s.emails.loginFailed(in.Email, key))
		return &httpx.Error{Status: http.StatusUnauthorized, Code: "invalid_credentials", Message: "wrong email or password"}
	}
	// The per-IP limit counts failures only: anything else gives the
	// attempt back.
	s.limiter.Release(key)
	if err != nil {
		return err
	}
	s.emails.loginSucceeded(in.Email, key)
	s.setCookie(w, sess.Token, sess.ExpiresAt)
	return s.writeAccount(w, r.Context(), http.StatusOK, actor)
}

// HandleLogout ends the session in the cookie, if any. Signing out during
// an impersonation also ends the admin's own session parked beside it.
func (s *Service) HandleLogout(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	// Every session the request carries ends, the plain-named one included.
	for _, name := range []string{CookieName, PlainCookieName, AdminCookieName} {
		if c, err := r.Cookie(name); err == nil {
			if err := s.EndSession(r.Context(), c.Value); err != nil {
				return err
			}
		}
	}
	s.clearCookie(w)
	s.clearAdminCookie(w)
	// Nothing of the account stays in the browser (privacy/privacy): its
	// origin storage (localStorage, sessionStorage,
	// IndexedDB) are cleared. The web puts back the device's own keys
	// (theme, device ids) afterwards. Cookies are already handled above.
	w.Header().Set("Clear-Site-Data", `"storage"`)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// SetSessionCookie sets the session cookie for sess (sign-in outside this
// package: invite acceptance).
func (s *Service) SetSessionCookie(w http.ResponseWriter, sess Session) {
	s.setCookie(w, sess.Token, sess.ExpiresAt)
}

// cookieName is the name the session cookie is set under: CookieName
// (__Host-) when it is Secure, PlainCookieName over plain http, where a
// browser refuses a __Host- cookie.
func (s *Service) cookieName() string {
	if s.cfg.CookieSecure {
		return CookieName
	}
	return PlainCookieName
}

// SessionToken is the session token the request carries. With COOKIE_SECURE
// on, only __Host-kourassa_session: the pre-v1.5 name is no longer read
// (M9-T01c), and a sibling subdomain could plant it. Over plain http,
// kourassa_session, then __Host-kourassa_session (Chromium keeps a Secure
// cookie on localhost); the plain one comes first because a dead __Host-
// cookie left by a run with COOKIE_SECURE on is never cleared by the plain
// clearCookie, so it must not shadow the live plain one (M8-T09 review).
func (s *Service) SessionToken(r *http.Request) (string, bool) {
	names := []string{CookieName}
	if !s.cfg.CookieSecure {
		names = []string{PlainCookieName, CookieName}
	}
	for _, name := range names {
		if c, err := r.Cookie(name); err == nil && c.Value != "" {
			return c.Value, true
		}
	}
	return "", false
}

func (s *Service) setCookie(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name: s.cookieName(), Value: token, Path: "/",
		Expires: expires, MaxAge: max(int(expires.Sub(s.now()).Seconds()), 1),
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
}

func (s *Service) clearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: s.cookieName(), Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
}
