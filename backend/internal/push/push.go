// Package push registers the Android app's devices and pushes notifications
// to them through FCM (docs/specs/mobile.md). The data message carries the
// notification's kind only; the app reads the bell over HTTPS to show it.
package push

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
)

const (
	// KindNotify is the job notify.Tell queues (query EnqueuePush).
	KindNotify = "push.notify"
	// MaxDevices an account keeps; the oldest beyond are dropped.
	MaxDevices = 10
	maxToken   = 4096
)

// Service serves the device routes and runs the push job.
type Service struct {
	cfg    config.Config
	pool   *pgxpool.Pool
	sender Sender // nil: push off (the job completes without sending)
	now    func() time.Time
}

// New returns a Service; sender may be nil.
func New(cfg config.Config, pool *pgxpool.Pool, sender Sender) *Service {
	return &Service{cfg: cfg, pool: pool, sender: sender, now: time.Now}
}

// Routes registers the device routes (Self) and the app's public settings.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("PUT /app/me/push-device", authz.Self, s.register)
	reg.Handle("DELETE /app/me/push-device", authz.Self, s.unregister)
	reg.Handle("GET /public/app/android", authz.Public, s.android)
	reg.Handle("GET /.well-known/assetlinks.json", authz.Public, s.assetLinks)
}

// assetLinks answers GET /.well-known/assetlinks.json (Android App Links):
// the app's package and signing certificates, so links on this host open in
// the app. 404 when ANDROID_CERT_SHA256 is not set.
func (s *Service) assetLinks(w http.ResponseWriter, _ *http.Request) error {
	if len(s.cfg.AndroidCertSHA256) == 0 {
		return httpx.NotFound("not_found")
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	return httpx.JSON(w, http.StatusOK, []map[string]any{{
		"relation": []string{"delegate_permission/common.handle_all_urls"},
		"target": map[string]any{
			"namespace": "android_app", "package_name": AndroidPackage, "sha256_cert_fingerprints": s.cfg.AndroidCertSHA256,
		},
	}})
}

// AndroidPackage is the app's application id (android/app/build.gradle.kts).
const AndroidPackage = "online.kourassa.app"

type deviceIn struct {
	Token      string `json:"token"`
	Platform   string `json:"platform"`
	AppVersion string `json:"app_version"`
	Locale     string `json:"locale"`
}

func (s *Service) own(r *http.Request) (auth.Actor, error) {
	a, _ := auth.ActorFrom(r.Context())
	return a, authz.Authorize(a, authz.Resource{Category: authz.AccountData, AccountID: a.AccountID}, authz.Update)
}

// register answers PUT /app/me/push-device {token, platform, app_version?,
// locale?}: 204. The token moves to this account if another had it.
func (s *Service) register(w http.ResponseWriter, r *http.Request) error {
	a, err := s.own(r)
	if err != nil {
		return err
	}
	var in deviceIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Platform == "" {
		in.Platform = "android"
	}
	if in.Locale != "ar" {
		in.Locale = "fr"
	}
	if in.Token == "" || len(in.Token) > maxToken || in.Platform != "android" || len(in.AppVersion) > 32 ||
		strings.ContainsFunc(in.Token, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return httpx.BadRequest("bad_request", "invalid device")
	}
	err = db.InTx(r.Context(), s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if err := q.UpsertPushDevice(r.Context(), dbq.UpsertPushDeviceParams{
			Token: in.Token, AccountID: a.AccountID, Platform: in.Platform, AppVersion: in.AppVersion, Locale: in.Locale, Now: s.now(),
		}); err != nil {
			return err
		}
		return q.TrimPushDevices(r.Context(), dbq.TrimPushDevicesParams{AccountID: a.AccountID, Keep: MaxDevices})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// unregister answers DELETE /app/me/push-device {token}: 204, also when the
// token was not this account's (nothing changes then).
func (s *Service) unregister(w http.ResponseWriter, r *http.Request) error {
	a, err := s.own(r)
	if err != nil {
		return err
	}
	var in deviceIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Token == "" || len(in.Token) > maxToken {
		return httpx.BadRequest("bad_request", "invalid device")
	}
	err = db.InTx(r.Context(), s.pool, a.Scope(), func(tx pgx.Tx) error {
		_, err := dbq.New(tx).DeletePushDevice(r.Context(), dbq.DeletePushDeviceParams{Token: in.Token, AccountID: a.AccountID})
		return err
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// android answers GET /public/app/android: the lowest accepted version and
// the download address.
func (s *Service) android(w http.ResponseWriter, _ *http.Request) error {
	w.Header().Set("Cache-Control", "public, max-age=300")
	return httpx.JSON(w, http.StatusOK, map[string]any{
		"min_version": s.cfg.AndroidMinVersion, "download_url": s.cfg.AndroidDownloadURL,
		"push": s.sender != nil, "google_native": len(s.cfg.GoogleAndroidClientIDs) > 0 && s.cfg.GoogleEnabled(),
	})
}

// Pushed reports whether kind is pushed (PUSH_KINDS).
func (s *Service) Pushed(kind string) bool {
	k := s.cfg.PushKinds
	switch {
	case slices.Contains(k, "none"):
		return false
	case len(k) == 0 || slices.Contains(k, "all"):
		return true
	}
	return slices.Contains(k, kind)
}

type notifyPayload struct {
	Kind     string      `json:"kind"`
	Accounts []uuid.UUID `json:"accounts"`
}

// Handler runs push.notify: one data message per device of the recipients.
// An invalid token's row is deleted; the job retries only when no device
// could be reached for another reason (FCM down).
func (s *Service) Handler() jobs.Handler {
	return func(ctx context.Context, j jobs.Job) error {
		var p notifyPayload
		if err := json.Unmarshal(j.Payload, &p); err != nil || p.Kind == "" {
			return jobs.Permanent(errors.New("push.notify: bad payload"))
		}
		if s.sender == nil || len(p.Accounts) == 0 || !s.Pushed(p.Kind) {
			return nil
		}
		var devices []dbq.PushDevicesOfRow
		if err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) error {
			var err error
			devices, err = dbq.New(tx).PushDevicesOf(ctx, p.Accounts)
			return err
		}); err != nil {
			return err
		}
		var sent, failed int
		var gone []string
		for _, d := range devices {
			err := s.sender.Send(ctx, d.Token, map[string]string{"type": "notification", "kind": p.Kind})
			switch {
			case err == nil:
				sent++
			case errors.Is(err, ErrTokenInvalid):
				gone = append(gone, d.Token)
			default:
				failed++
				slog.WarnContext(ctx, "push failed", "err", err)
			}
		}
		if len(gone) > 0 {
			if err := db.InTx(ctx, s.pool, db.Scope{}, func(tx pgx.Tx) error {
				q := dbq.New(tx)
				for _, t := range gone {
					if err := q.DeletePushToken(ctx, t); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				slog.ErrorContext(ctx, "push: drop invalid tokens", "err", err)
			}
		}
		if failed > 0 && sent == 0 {
			return errors.New("push.notify: no device reached")
		}
		return nil
	}
}
