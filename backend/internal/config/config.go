// Package config reads all runtime settings from environment variables.
// It is the only package allowed to call os.Getenv.
package config

import (
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// BuildRevision is the git sha baked in at build time:
//
//	go build -ldflags "-X github.com/jadliaissam/kourassa/backend/internal/config.BuildRevision=<sha>"
//
// When empty, the REVISION environment variable is used instead.
var BuildRevision string

// DefaultRevision is reported when neither a build value nor REVISION is set.
const DefaultRevision = "dev"

// MinDBMaxConns is the smallest DB_MAX_CONNS: the pool also serves the job
// worker and the sweeper.
const MinDBMaxConns = 6

// Config holds every tunable of the service. Build it with Load.
type Config struct {
	Port        int    // PORT: TCP port to listen on
	Revision    string // git sha served at /revision.txt
	DatabaseURL string // DATABASE_URL: Postgres connection string (required)
	DBMaxConns  int    // DB_MAX_CONNS: connection pool size (MinDBMaxConns..1000)

	// APIDatabaseURL (API_DATABASE_URL) is the request pool's connection
	// string: a non-superuser LOGIN role (created at startup from this URL),
	// so RLS cannot be bypassed by a stray RESET ROLE. DatabaseURL then serves
	// migrations and seeding only. Empty: the request pool uses DatabaseURL.
	APIDatabaseURL string

	SessionTTL        time.Duration // SESSION_TTL: sliding session lifetime (professors, students)
	AdminSessionTTL   time.Duration // ADMIN_SESSION_TTL: sliding session lifetime (platform admin)
	CookieSecure      bool          // COOKIE_SECURE: Secure flag on the session cookie (false only for http dev)
	TrustProxyHeaders bool          // TRUST_PROXY_HEADERS: take the client IP from X-Real-IP (set by the web nginx)
	LoginRatePerMin   int
	ResetRatePerMin   int    // RESET_RATE_PER_MIN: forgot-password and reset requests per client IP per minute           // LOGIN_RATE_PER_MIN: login attempts per IP per minute
	Argon2Concurrency int    // ARGON2_CONCURRENCY: password hashes computed at once (64 MiB each)
	SeedAdminEmail    string // SEED_ADMIN_EMAIL: platform admin created at startup when missing
	SeedAdminPassword string // SEED_ADMIN_PASSWORD: its password (only used to create the account)

	Mailer       string // MAILER: "log" (default; logs recipient domain and template, sends nothing) or "smtp"
	SMTPHost     string // SMTP_HOST: required when MAILER=smtp
	SMTPPort     int    // SMTP_PORT: 465 is implicit TLS, any other port uses STARTTLS
	SMTPUsername string // SMTP_USERNAME: optional, set together with SMTP_PASSWORD
	SMTPPassword string // SMTP_PASSWORD
	SMTPFrom     string // SMTP_FROM: sender address, "name@host" or "Name <name@host>"; required when MAILER=smtp
	MailerDir    string // MAILER_DIR: where MAILER=dir writes each email as a JSON file (development and e2e only)

	// PublicBaseURL (PUBLIC_BASE_URL) is the site's address as users reach it
	// (scheme and host, no trailing slash), for links in emails.
	PublicBaseURL string
}

// Mailer values.
const (
	MailerLog  = "log"
	MailerSMTP = "smtp"
	// MailerDir writes emails as files: a local mail catcher for development
	// and the end-to-end tests, which read invite links from it.
	MailerDir = "dir"
)

// Addr is the listen address for net/http.
func (c Config) Addr() string { return ":" + strconv.Itoa(c.Port) }

// Default returns the configuration used when no variable is set.
func Default() Config {
	return Config{
		Port: 8080, Revision: DefaultRevision, DBMaxConns: 10,
		SessionTTL: 168 * time.Hour, AdminSessionTTL: 12 * time.Hour,
		CookieSecure: true, LoginRatePerMin: 10, ResetRatePerMin: 5, Argon2Concurrency: 2,
		Mailer: MailerLog, SMTPPort: 587,
		PublicBaseURL: "http://localhost:5173",
	}
}

// Load returns Default() overlaid with the process environment. Empty
// variables count as unset. The first invalid or missing required value is
// reported by name.
func Load() (Config, error) {
	l := loader{get: os.Getenv}
	return l.config()
}

// EnvVars lists every environment variable name Load reads. It works by
// running the loader with empty values, so every l.str/l.port call in
// config() must be unconditional: read all variables first, then apply
// conditions (e.g. SMTP_* only when MAILER=smtp) to the loaded values.
func EnvVars() []string {
	l := loader{get: func(string) string { return "" }, record: true}
	_, _ = l.config()
	return l.names
}

type loader struct {
	get    func(string) string
	record bool
	names  []string
	err    error
}

func (l *loader) config() (Config, error) {
	c := Default()
	c.Port = l.port("PORT", c.Port)
	c.Revision = l.str("REVISION", c.Revision)
	c.DatabaseURL = l.required("DATABASE_URL", "a Postgres URL such as postgres://user:pass@host:5432/db")
	// At least MinDBMaxConns: the job worker (2 claims) and the sweeper (2 tasks)
	// can each hold a connection for a moment, and requests and /healthz need
	// connections left over (docs/specs/jobs.md).
	c.DBMaxConns = l.intRange("DB_MAX_CONNS", c.DBMaxConns, MinDBMaxConns, 1000)
	c.APIDatabaseURL = l.str("API_DATABASE_URL", c.APIDatabaseURL)
	c.SessionTTL = l.duration("SESSION_TTL", c.SessionTTL)
	c.AdminSessionTTL = l.duration("ADMIN_SESSION_TTL", c.AdminSessionTTL)
	for _, t := range []struct {
		key string
		d   time.Duration
	}{{"SESSION_TTL", c.SessionTTL}, {"ADMIN_SESSION_TTL", c.AdminSessionTTL}} {
		if t.d < 2*time.Minute {
			l.fail(t.key, errors.New("must be at least 2m"))
		}
	}
	c.CookieSecure = l.boolean("COOKIE_SECURE", c.CookieSecure)
	c.TrustProxyHeaders = l.boolean("TRUST_PROXY_HEADERS", c.TrustProxyHeaders)
	c.LoginRatePerMin = l.intRange("LOGIN_RATE_PER_MIN", c.LoginRatePerMin, 1, 10000)
	c.Argon2Concurrency = l.intRange("ARGON2_CONCURRENCY", c.Argon2Concurrency, 1, 64)
	c.ResetRatePerMin = l.intRange("RESET_RATE_PER_MIN", c.ResetRatePerMin, 1, 10000)
	c.SeedAdminEmail = l.str("SEED_ADMIN_EMAIL", c.SeedAdminEmail)
	c.SeedAdminPassword = l.str("SEED_ADMIN_PASSWORD", c.SeedAdminPassword)
	if (c.SeedAdminEmail == "") != (c.SeedAdminPassword == "") {
		l.fail("SEED_ADMIN_EMAIL", errors.New("SEED_ADMIN_EMAIL and SEED_ADMIN_PASSWORD must be set together"))
	}
	c.Mailer = l.str("MAILER", c.Mailer)
	c.SMTPHost = l.str("SMTP_HOST", c.SMTPHost)
	c.SMTPPort = l.port("SMTP_PORT", c.SMTPPort)
	c.SMTPUsername = l.str("SMTP_USERNAME", c.SMTPUsername)
	c.SMTPPassword = l.str("SMTP_PASSWORD", c.SMTPPassword)
	c.SMTPFrom = l.str("SMTP_FROM", c.SMTPFrom)
	c.MailerDir = l.str("MAILER_DIR", c.MailerDir)
	c.PublicBaseURL = strings.TrimRight(l.str("PUBLIC_BASE_URL", c.PublicBaseURL), "/")
	l.checkMailer(&c)
	l.checkPublicBaseURL(&c)
	if BuildRevision != "" {
		c.Revision = BuildRevision
	}
	return c, l.err
}

// checkMailer validates the mailer settings. SMTP_* are only required (and
// only checked for consistency) when MAILER=smtp, so the default log mailer
// needs none of them. Error messages never echo SMTP_PASSWORD.
func (l *loader) checkMailer(c *Config) {
	switch c.Mailer {
	case MailerLog:
	case MailerSMTP:
		if c.SMTPHost == "" {
			l.fail("SMTP_HOST", errors.New("required when MAILER=smtp"))
		}
		if c.SMTPFrom == "" {
			l.fail("SMTP_FROM", errors.New("required when MAILER=smtp"))
		}
		if strings.ContainsAny(c.SMTPHost, " \t\r\n/@") {
			l.fail("SMTP_HOST", errors.New("must be a host name or IP address"))
		}
		if (c.SMTPUsername == "") != (c.SMTPPassword == "") {
			l.fail("SMTP_USERNAME", errors.New("SMTP_USERNAME and SMTP_PASSWORD must be set together"))
		}
		if c.SMTPFrom != "" {
			if _, err := mail.ParseAddress(c.SMTPFrom); err != nil || strings.ContainsAny(c.SMTPFrom, "\r\n") {
				l.fail("SMTP_FROM", errors.New("must be an email address such as no-reply@example.test or Name <no-reply@example.test>"))
			}
		}
	case MailerDir:
		if c.MailerDir == "" {
			l.fail("MAILER_DIR", errors.New("required when MAILER=dir"))
		}
		// A file catcher on a public site would silently swallow real emails.
		if u, err := url.Parse(strings.TrimRight(c.PublicBaseURL, "/")); err == nil && u.Scheme == "https" && !isLocalHost(u.Hostname()) {
			l.fail("MAILER", errors.New("dir is for development and tests, not a public https site"))
		}
	default:
		l.fail("MAILER", fmt.Errorf("must be %q, %q or %q", MailerLog, MailerSMTP, MailerDir))
	}
}

// checkPublicBaseURL validates PUBLIC_BASE_URL: an origin (scheme and host,
// no path, query or credentials). When real email goes out (MAILER=smtp) it
// must be https and not a local address, so a forgotten variable cannot send
// links to http://localhost.
func (l *loader) checkPublicBaseURL(c *Config) {
	u, err := url.Parse(c.PublicBaseURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil ||
		u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		l.fail("PUBLIC_BASE_URL", errors.New("must be an http(s) origin such as https://kourassa.example"))
		return
	}
	if c.Mailer == MailerSMTP {
		if u.Scheme != "https" || isLocalHost(u.Hostname()) {
			l.fail("PUBLIC_BASE_URL", errors.New("must be the public https address when MAILER=smtp (links in emails)"))
		}
	}
}

func isLocalHost(host string) bool {
	return host == "localhost" || strings.HasSuffix(host, ".localhost") || host == "127.0.0.1" || host == "::1"
}

// lookup returns the raw value; empty means unset.
func (l *loader) lookup(key string) (string, bool) {
	if l.record {
		l.names = append(l.names, key)
	}
	v := l.get(key)
	return v, v != ""
}

func (l *loader) fail(key string, err error) {
	if l.err == nil {
		l.err = fmt.Errorf("%s: %w", key, err)
	}
}

func (l *loader) str(key, def string) string {
	if v, ok := l.lookup(key); ok {
		return v
	}
	return def
}

// required is str for a variable that has no default: unset fails Load.
func (l *loader) required(key, hint string) string {
	v, ok := l.lookup(key)
	if !ok {
		l.fail(key, errors.New("required but not set; expected "+hint))
	}
	return v
}

// duration reads a Go duration such as 168h; it must be positive.
func (l *loader) duration(key string, def time.Duration) time.Duration {
	v, ok := l.lookup(key)
	if !ok {
		return def
	}
	d, err := time.ParseDuration(v)
	if err == nil && d <= 0 {
		err = errors.New("must be positive")
	}
	if err != nil {
		l.fail(key, err)
		return def
	}
	return d
}

func (l *loader) boolean(key string, def bool) bool {
	v, ok := l.lookup(key)
	if !ok {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		l.fail(key, err)
		return def
	}
	return b
}

func (l *loader) port(key string, def int) int { return l.intRange(key, def, 1, 65535) }

func (l *loader) intRange(key string, def, lo, hi int) int {
	v, ok := l.lookup(key)
	if !ok {
		return def
	}
	n, err := strconv.Atoi(v)
	if err == nil && (n < lo || n > hi) {
		err = fmt.Errorf("value %d out of range %d..%d", n, lo, hi)
	}
	if err != nil {
		l.fail(key, err)
		return def
	}
	return n
}
