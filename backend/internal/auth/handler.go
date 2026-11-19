package auth

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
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
		switch {
		case refreshed != nil:
			s.setCookie(w, token, *refreshed)
		case s.carriesLegacyCookie(r):
			// The rename's rollout: the session moves to the new name now.
			s.setCookie(w, token, a.ExpiresAt)
		}
		return next(w, r.WithContext(context.WithValue(r.Context(), actorKey{}, a)))
	}
}

type accountView struct {
	ID          uuid.UUID  `json:"id"`
	Kind        string     `json:"kind"`
	Email       string     `json:"email"`
	DisplayName string     `json:"display_name"`
	Locale      string     `json:"locale"`
	Theme       string     `json:"theme"`
	ActiveOrgID *uuid.UUID `json:"active_org_id"`
	// ImpersonatorID is set during a read-only impersonation: the web app
	// shows the banner (M0-T20).
	ImpersonatorID *uuid.UUID `json:"impersonator_id"`
	EmailVerified  bool       `json:"email_verified"`
	// PrefsSaved: locale and theme were saved by the account (M1-T07b).
	PrefsSaved bool `json:"prefs_saved"`
	// ActiveOrgTimezone is the IANA zone of the active org (M7-T09), read
	// whatever the org's state (an archived org is still read): the web
	// shows the account's dates in it. Null without an active org.
	ActiveOrgTimezone *string `json:"active_org_timezone"`
}

// writeAccount answers with the account view of a, its active org's zone
// read on its own short transaction (orgs has no RLS).
func (s *Service) writeAccount(w http.ResponseWriter, ctx context.Context, status int, a Actor) error {
	v := accountView{
		ID: a.AccountID, Kind: a.Kind, Email: a.Email, DisplayName: a.DisplayName,
		Locale: a.Locale, Theme: a.Theme, ActiveOrgID: uuidPtr(a.ActiveOrgID), ImpersonatorID: uuidPtr(a.ImpersonatorID),
		EmailVerified: a.EmailVerified, PrefsSaved: a.PrefsSaved,
	}
	if a.ActiveOrgID != uuid.Nil {
		err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) error {
			o, err := dbq.New(tx).GetOrg(ctx, a.ActiveOrgID)
			if err == nil {
				v.ActiveOrgTimezone = &o.Timezone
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

// HandleLogin starts a session from {email, password}.
func (s *Service) HandleLogin(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	ip, haveIP := ClientIP(r, s.cfg.TrustProxyHeaders)
	key := "unknown"
	if haveIP {
		key = LimitKey(ip)
	}
	if ok, retry := s.limiter.Allow(key); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
		return httpx.TooManyRequests()
	}
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		// OrgID picks one of a student's accounts (after a choose_org answer).
		OrgID uuid.UUID `json:"org_id"`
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
	sess, actor, err := s.Login(r.Context(), in.Email, in.Password, in.OrgID, c)
	if errors.Is(err, ErrInvalidCredentials) {
		return &httpx.Error{Status: http.StatusUnauthorized, Code: "invalid_credentials", Message: "wrong email or password"}
	}
	var choose *ChooseOrgError
	if errors.As(err, &choose) {
		// The password matched several accounts: the student picks one.
		return httpx.JSON(w, http.StatusConflict, map[string]any{
			"error": map[string]string{"code": "choose_org", "message": "this address has accounts in several institutions"},
			"orgs":  choose.Orgs,
		})
	}
	if err != nil {
		return err
	}
	s.setCookie(w, sess.Token, sess.ExpiresAt)
	return s.writeAccount(w, r.Context(), http.StatusOK, actor)
}

// HandleLogout ends the session in the cookie, if any. Signing out during
// an impersonation also ends the admin's own session parked beside it.
func (s *Service) HandleLogout(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	for _, name := range []string{CookieName, LegacyCookieName, AdminCookieName} {
		if c, err := r.Cookie(name); err == nil {
			if err := s.EndSession(r.Context(), c.Value); err != nil {
				return err
			}
		}
	}
	s.clearCookie(w)
	s.clearAdminCookie(w)
	// Nothing of the account stays in the browser (privacy/privacy): its
	// HTTP cache and the origin's storage (localStorage, sessionStorage,
	// IndexedDB) are cleared. The web puts back the device's own keys
	// (theme, device ids) afterwards. Cookies are already handled above.
	w.Header().Set("Clear-Site-Data", `"cache", "storage"`)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// SetSessionCookie sets the session cookie for sess (sign-in outside this
// package: invite acceptance).
func (s *Service) SetSessionCookie(w http.ResponseWriter, sess Session) {
	s.setCookie(w, sess.Token, sess.ExpiresAt)
}

// cookieName is the name the session cookie is set under: CookieName
// (__Host-) when it is Secure, LegacyCookieName over plain http, where a
// browser refuses a __Host- cookie.
func (s *Service) cookieName() string {
	if s.cfg.CookieSecure {
		return CookieName
	}
	return LegacyCookieName
}

// SessionToken is the session token the request carries, under the name the
// session cookie is set with first (cookieName), then under the other one:
// with COOKIE_SECURE on, __Host-kourassa_session, then kourassa_session
// during the rename's rollout; over plain http, kourassa_session, then
// __Host-kourassa_session. Over http a dead __Host- cookie (left on
// localhost by a run with COOKIE_SECURE on) is never cleared by the plain
// clearCookie, so it must not shadow the live plain one (M8-T09 review).
func (s *Service) SessionToken(r *http.Request) (string, bool) {
	names := []string{CookieName, LegacyCookieName}
	switch {
	case !s.cfg.CookieSecure:
		names = []string{LegacyCookieName, CookieName}
	case !legacyCookieRollout:
		names = names[:1]
	}
	for _, name := range names {
		if c, err := r.Cookie(name); err == nil && c.Value != "" {
			return c.Value, true
		}
	}
	return "", false
}

// carriesLegacyCookie: the request still has the pre-rename cookie while the
// session cookie is a __Host- one.
func (s *Service) carriesLegacyCookie(r *http.Request) bool {
	if !s.cfg.CookieSecure || !legacyCookieRollout {
		return false
	}
	_, err := r.Cookie(LegacyCookieName)
	return err == nil
}

func (s *Service) setCookie(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name: s.cookieName(), Value: token, Path: "/",
		Expires: expires, MaxAge: max(int(expires.Sub(s.now()).Seconds()), 1),
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
	if s.cfg.CookieSecure && legacyCookieRollout {
		s.expireLegacyCookie(w)
	}
}

// ClearCookie removes the session cookie (a route that ended the session
// itself, such as a deletion request).
func (s *Service) ClearCookie(w http.ResponseWriter) { s.clearCookie(w) }

func (s *Service) clearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: s.cookieName(), Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
	if s.cfg.CookieSecure && legacyCookieRollout {
		s.expireLegacyCookie(w)
	}
}

// expireLegacyCookie removes the pre-rename cookie (set with Path=/ and no
// Domain, like this).
func (s *Service) expireLegacyCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: LegacyCookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
}
