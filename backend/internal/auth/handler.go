package auth

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

type actorKey struct{}

// ActorFrom returns the actor RequireSession stored in ctx.
func ActorFrom(ctx context.Context) (Actor, bool) {
	a, ok := ctx.Value(actorKey{}).(Actor)
	return a, ok
}

// Routes registers the auth endpoints:
//
//	POST /app/auth/login   {email, password} -> 200 {account} + session cookie
//	POST /app/auth/logout  -> 204, session ended, cookie cleared
//	GET  /app/me           -> 200 {account}, 401 without a session
func (s *Service) Routes(mux *http.ServeMux) {
	mux.Handle("POST /app/auth/login", httpx.Handle(s.login))
	mux.Handle("POST /app/auth/logout", httpx.Handle(s.logout))
	mux.Handle("GET /app/me", httpx.Handle(s.RequireSession(s.me)))
}

// RequireSession runs next only for a request with a valid session cookie,
// with the Actor in the context (ActorFrom). The response carries a refreshed
// cookie whenever the sliding expiry moved. Without a session it answers 401
// and clears a stale cookie.
func (s *Service) RequireSession(next httpx.HandlerFunc) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		c, err := r.Cookie(CookieName)
		if err != nil {
			return httpx.Unauthorized("unauthenticated")
		}
		a, refreshed, err := s.Resolve(r.Context(), c.Value)
		if errors.Is(err, ErrNoSession) {
			s.clearCookie(w)
			return httpx.Unauthorized("unauthenticated")
		}
		if err != nil {
			return err
		}
		if refreshed != nil {
			s.setCookie(w, c.Value, *refreshed)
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
}

func viewOf(a Actor) map[string]accountView {
	return map[string]accountView{"account": {
		ID: a.AccountID, Kind: a.Kind, Email: a.Email, DisplayName: a.DisplayName,
		Locale: a.Locale, Theme: a.Theme, ActiveOrgID: orgPtr(a.ActiveOrgID),
	}}
}

func (s *Service) me(w http.ResponseWriter, r *http.Request) error {
	a, _ := ActorFrom(r.Context())
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, viewOf(a))
}

// maxLoginPasswordLen only bounds the work a request can cause; it is larger
// than MaxPasswordLen so a password set under an older rule still works.
const maxLoginPasswordLen = 1024

func (s *Service) login(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	ip, haveIP := ClientIP(r, s.cfg.TrustProxyHeaders)
	key := "unknown"
	if haveIP {
		key = ip.String()
	}
	if ok, retry := s.limiter.Allow(key); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
		return httpx.TooManyRequests()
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
	sess, actor, err := s.Login(r.Context(), in.Email, in.Password, c)
	if errors.Is(err, ErrInvalidCredentials) {
		return &httpx.Error{Status: http.StatusUnauthorized, Code: "invalid_credentials", Message: "wrong email or password"}
	}
	if err != nil {
		return err
	}
	s.setCookie(w, sess.Token, sess.ExpiresAt)
	return httpx.JSON(w, http.StatusOK, viewOf(actor))
}

func (s *Service) logout(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	if c, err := r.Cookie(CookieName); err == nil {
		a, _, err := s.Resolve(r.Context(), c.Value)
		switch {
		case err == nil:
			if err := s.Logout(r.Context(), a); err != nil {
				return err
			}
		case !errors.Is(err, ErrNoSession):
			return err
		}
	}
	s.clearCookie(w)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) setCookie(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: token, Path: "/",
		Expires: expires, MaxAge: max(int(expires.Sub(s.now()).Seconds()), 1),
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
}

func (s *Service) clearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
}
