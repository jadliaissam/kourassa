package auth

// Native Google sign-in from the Android app (docs/specs/mobile.md): the
// app gets an ID token from the system's "Sign in with Google" sheet and
// posts it here. The server issues the nonce the token must carry, checks
// the token as the web callback does (signature, issuer, audience = the
// server's client id, authorized party = one of the app's client ids,
// expiry, nonce) and then runs the web's sign-in, link and refusal rules.

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
)

const (
	nativeNonceTTL    = 10 * time.Minute
	maxIDTokenLen     = 8 << 10
	maxNativeNonceLen = 128
)

// NativeGoogleEnabled reports whether the app may sign in with Google: Google
// is on and at least one Android client id is set.
func (s *Service) NativeGoogleEnabled() bool {
	return s.google != nil && len(s.cfg.GoogleAndroidClientIDs) > 0
}

// nonceKey derives the nonce MAC key from the client secret, which only the
// server holds.
func (s *Service) nonceKey() []byte {
	sum := sha256.Sum256([]byte("kourassa.native-google-nonce\x00" + s.cfg.GoogleClientSecret))
	return sum[:]
}

// newNativeNonce is expiry (8 bytes) and 16 random bytes, then a MAC over
// them: stateless until used.
func (s *Service) newNativeNonce() (string, error) {
	raw := make([]byte, 24)
	binary.BigEndian.PutUint64(raw, uint64(s.now().Add(nativeNonceTTL).Unix()))
	if _, err := rand.Read(raw[8:]); err != nil {
		return "", err
	}
	m := hmac.New(sha256.New, s.nonceKey())
	m.Write(raw)
	return base64.RawURLEncoding.EncodeToString(raw) + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil)[:16]), nil
}

// checkNativeNonce verifies the MAC and the expiry, and spends the nonce.
func (s *Service) checkNativeNonce(n string) bool {
	if len(n) > maxNativeNonceLen {
		return false
	}
	body, mac, ok := strings.Cut(n, ".")
	if !ok {
		return false
	}
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil || len(raw) != 24 {
		return false
	}
	got, err := base64.RawURLEncoding.DecodeString(mac)
	if err != nil {
		return false
	}
	m := hmac.New(sha256.New, s.nonceKey())
	m.Write(raw)
	if subtle.ConstantTimeCompare(got, m.Sum(nil)[:16]) != 1 {
		return false
	}
	exp := time.Unix(int64(binary.BigEndian.Uint64(raw)), 0)
	now := s.now()
	if !now.Before(exp) {
		return false
	}
	return s.nativeNonces.spend(n, exp, now)
}

// usedNonces holds the spent nonces until they expire, so a token is
// accepted once.
type usedNonces struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

func (u *usedNonces) spend(n string, exp, now time.Time) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.seen) > 10000 {
		for k, e := range u.seen {
			if !now.Before(e) {
				delete(u.seen, k)
			}
		}
	}
	if _, dup := u.seen[n]; dup {
		return false
	}
	u.seen[n] = exp
	return true
}

// HandleNativeNonce answers POST /public/auth/google/nonce: {nonce}, valid
// 10 minutes, once.
func (s *Service) HandleNativeNonce(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	_, key := s.clientOf(r)
	if err := s.limitGoogleStart(w, key); err != nil {
		return err
	}
	n, err := s.newNativeNonce()
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]string{"nonce": n})
}

// verifyNative checks a native ID token. The error names the failed step.
func (s *Service) verifyNative(ctx context.Context, raw string) (GoogleIdentity, string, error) {
	var id GoogleIdentity
	g := s.google
	idt, err := g.verifier.Verify(ctx, raw)
	if err != nil {
		return id, "", errors.New("id token verification")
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
		return id, "", errors.New("claims")
	}
	if !slices.Contains(s.cfg.GoogleAndroidClientIDs, claims.AZP) {
		return id, "", errors.New("authorized party")
	}
	if idt.Subject == "" || len(idt.Subject) > 255 || claims.Email == "" || len(claims.Email) > maxEmailLen {
		return id, "", errors.New("subject or email")
	}
	return GoogleIdentity{Subject: idt.Subject, Email: claims.Email, EmailVerified: claims.EmailVerified, Name: claims.Name,
		HostedDomain: claims.HD, AuthTime: claims.AuthTime}, idt.Nonce, nil
}

// HandleNativeGoogle answers POST /app/auth/google/native {id_token, nonce,
// invite_token?, join_code?, locale?}: 200 {account} and the session cookie,
// or 403 with the web's google_* code (401 google_failed for a bad token).
func (s *Service) HandleNativeGoogle(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	c, key := s.clientOf(r)
	c.Method = methodGoogle
	if ok, retry := s.limiter.Allow(key); !ok {
		return httpx.RateLimited(retry)
	}
	var in struct {
		IDToken     string `json:"id_token"`
		Nonce       string `json:"nonce"`
		InviteToken string `json:"invite_token"`
		JoinCode    string `json:"join_code"`
		Locale      string `json:"locale"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	code := strings.ToUpper(strings.TrimSpace(in.JoinCode))
	if in.IDToken == "" || len(in.IDToken) > maxIDTokenLen || in.Nonce == "" ||
		len(in.InviteToken) > maxInviteTokenLen || len(code) > maxJoinCodeLen {
		return httpx.BadRequest("bad_request", "id_token and nonce are required")
	}
	failed := &httpx.Error{Status: http.StatusUnauthorized, Code: googleFailed, Message: "google sign-in failed"}
	id, nonce, err := s.verifyNative(ctx, in.IDToken)
	if err != nil {
		slog.WarnContext(ctx, "native google sign-in rejected", "step", err.Error())
		return failed
	}
	if subtle.ConstantTimeCompare([]byte(nonce), []byte(in.Nonce)) != 1 || !s.checkNativeNonce(in.Nonce) {
		slog.WarnContext(ctx, "native google sign-in rejected", "step", "nonce")
		return failed
	}
	// The per-IP limit counts failures only, as the password login.
	s.limiter.Release(key)
	f := googleFlow{Invite: in.InviteToken, JoinCode: code, Locale: mailer.NormalizeLocale(in.Locale)}
	var sess Session
	if f.Invite != "" {
		sess, err = s.googleInvite(ctx, f.Invite, id, c)
	} else {
		sess, _, err = s.googleLogin(ctx, r, f, id, c)
	}
	if err != nil {
		var refusal *httpx.Error
		if !errors.As(err, &refusal) {
			slog.ErrorContext(ctx, "native google sign-in", "err", err)
		}
		return err
	}
	a, err := s.Peek(ctx, sess.Token)
	if err != nil {
		return err
	}
	s.setCookie(w, sess.Token, sess.ExpiresAt)
	return s.writeAccount(w, ctx, http.StatusOK, a)
}
