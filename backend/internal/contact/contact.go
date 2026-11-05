// Package contact serves the landing page's contact form (M1-T25): a
// visitor's message is emailed to the platform admins. Nothing is stored:
// the email is the record. Spec: docs/specs/landing.md.
package contact

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
)

const (
	maxName    = 200
	maxMessage = 2000
)

// Config is what the service needs besides the pool.
type Config struct {
	PerHour           int  // CONTACT_RATE_PER_HOUR: messages per client IP per hour
	MaxPerDay         int  // CONTACT_MAX_PER_DAY: emails sent per day, all visitors together
	TrustProxyHeaders bool // the client IP from X-Real-IP (behind the web nginx)
}

// Service serves POST /public/contact.
type Service struct {
	pool    *pgxpool.Pool
	cfg     Config
	limiter *auth.Limiter
	now     func() time.Time
}

// day is the calendar the daily cap counts on.
var day = func() *time.Location {
	loc, err := time.LoadLocation("Africa/Casablanca")
	if err != nil {
		return time.UTC
	}
	return loc
}()

// ErrDailyLimit refuses a message once the day's emails are spent.
var ErrDailyLimit = &httpx.Error{Status: http.StatusTooManyRequests, Code: "contact_daily_limit", Message: "the contact form takes no more messages today"}

// New returns a Service.
func New(pool *pgxpool.Pool, cfg Config) *Service {
	if cfg.PerHour <= 0 {
		cfg.PerHour = 3
	}
	if cfg.MaxPerDay <= 0 {
		cfg.MaxPerDay = 100
	}
	return &Service{pool: pool, cfg: cfg, limiter: auth.NewLimiter(cfg.PerHour, time.Hour), now: time.Now}
}

// Routes registers the public route.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("POST /public/contact", authz.Public, s.handle)
}

// Roles a visitor may say they are.
var roles = map[string]bool{"professor": true, "student": true, "other": true}

// text trims v and checks it: 1 to max characters, valid UTF-8, no control
// or bidi-format character (a newline only where multiline).
func text(v string, max int, multiline bool) (string, bool) {
	v = strings.TrimSpace(v)
	if v == "" || !utf8.ValidString(v) || utf8.RuneCountInString(v) > max {
		return "", false
	}
	for _, r := range v {
		if multiline && (r == '\n' || r == '\r' || r == '\t') {
			continue
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return "", false
		}
	}
	return v, true
}

// handle answers POST /public/contact {name, email, role, message, website}:
// 202 once the email to the admins is queued. website is the honeypot: a
// visitor never sees it, so a filled one is a robot, answered 202 alike and
// dropped. CONTACT_RATE_PER_HOUR per client IP (429).
func (s *Service) handle(w http.ResponseWriter, r *http.Request) error {
	key := "unknown"
	if ip, ok := auth.ClientIP(r, s.cfg.TrustProxyHeaders); ok {
		key = auth.LimitKey(ip)
	}
	if ok, retry := s.limiter.Allow(key); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
		return httpx.TooManyRequests()
	}
	var in struct {
		Name    string `json:"name"`
		Email   string `json:"email"`
		Role    string `json:"role"`
		Message string `json:"message"`
		Website string `json:"website"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Website != "" {
		slog.InfoContext(r.Context(), "contact: honeypot filled, dropped")
		w.WriteHeader(http.StatusAccepted)
		return nil
	}
	name, ok := text(in.Name, maxName, false)
	if !ok {
		return httpx.BadRequest("invalid_name", "a name of 1 to 200 characters is required")
	}
	email, err := mailer.ParseRecipient(strings.TrimSpace(in.Email))
	if err != nil {
		return httpx.BadRequest("invalid_email", "a valid email address is required")
	}
	if !roles[in.Role] {
		return httpx.BadRequest("invalid_role", "role is professor, student or other")
	}
	message, ok := text(in.Message, maxMessage, true)
	if !ok {
		return httpx.BadRequest("invalid_message", "a message of 1 to 2000 characters is required")
	}
	if err := s.send(r.Context(), map[string]string{"name": name, "email": email, "role": in.Role, "message": message}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusAccepted)
	return nil
}

// send queues the email to each active platform admin, counted against the
// day's cap in the same transaction (429 contact_daily_limit past it).
func (s *Service) send(ctx context.Context, data map[string]string) error {
	return db.InTx(ctx, s.pool, db.Scope{}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		admins, err := q.PlatformAdminRecipients(ctx)
		if err != nil {
			return err
		}
		if len(admins) == 0 {
			slog.WarnContext(ctx, "contact: no active platform admin to email")
			return nil
		}
		today := s.now().In(day)
		d := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
		if len(admins) > s.cfg.MaxPerDay {
			return ErrDailyLimit
		}
		if _, err := q.CountContactEmails(ctx, dbq.CountContactEmailsParams{Day: d, N: int32(len(admins)), Max: int32(s.cfg.MaxPerDay)}); errors.Is(err, pgx.ErrNoRows) {
			slog.WarnContext(ctx, "contact: the day's cap is reached", "max", s.cfg.MaxPerDay)
			return ErrDailyLimit
		} else if err != nil {
			return err
		}
		for _, ad := range admins {
			if _, err := mailer.Enqueue(ctx, tx, mailer.Payload{Template: "contact", To: ad.Email, Locale: ad.Locale, Data: data}); err != nil {
				return err
			}
		}
		return nil
	})
}
