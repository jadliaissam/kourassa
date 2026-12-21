// Package config reads all runtime settings from environment variables.
// It is the only package allowed to call os.Getenv.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/obs"
)

// BuildRevision is the git sha baked in at build time:
//
//	go build -ldflags "-X github.com/jadliaissam/kourassa/backend/internal/config.BuildRevision=<sha>"
//
// When empty, the REVISION environment variable is used instead.
var BuildRevision string

// BuildVersion is the release number (semver, web/package.json) baked in at
// build time like BuildRevision (-X ...config.BuildVersion=<x.y.z>). When
// empty, APP_VERSION is used instead.
var BuildVersion string

// DefaultRevision is reported when neither a build value nor REVISION is set.
const DefaultRevision = "dev"

// MinDBMaxConns is the smallest DB_MAX_CONNS: the pool also serves the job
// worker (2) and the sweepers (2 tasks, plus the quiz auto-submit's own
// slot, M3-T09), and requests keep at least 2.
const MinDBMaxConns = 7

// Config holds every tunable of the service. Build it with Load.
type Config struct {
	Port        int    // PORT: TCP port to listen on
	ListenHost  string // LISTEN_HOST: address to listen on; empty: every interface
	Revision    string // git sha served at /revision.txt
	Version     string // release number (BuildVersion or APP_VERSION); empty when neither is set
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
	LoginRatePerMin   int           // LOGIN_RATE_PER_MIN: failed logins per IP per minute (a success gives its attempt back)
	ResetRatePerMin   int           // RESET_RATE_PER_MIN: forgot-password and reset requests per client IP per minute
	// CheckinWrongRatePerMin (CHECKIN_WRONG_RATE_PER_MIN): a student's refused
	// check-ins (wrong or expired code) per minute.
	CheckinWrongRatePerMin int
	// FeedbackRatePerHour (FEEDBACK_RATE_PER_HOUR): feedback a professor may
	// send per hour.
	FeedbackRatePerHour int
	// ContactRatePerHour (CONTACT_RATE_PER_HOUR): messages the landing
	// page's contact form takes per client IP per hour (M1-T25).
	ContactRatePerHour int
	// CalendarFeedRatePerHour (CALENDAR_FEED_RATE_PER_HOUR): reads of one
	// iCal feed URL per hour (M7-T05b).
	CalendarFeedRatePerHour int
	// CalendarFeedIPRatePerHour (CALENDAR_FEED_IP_RATE_PER_HOUR): reads of
	// any iCal feed URL per client IP per hour, before the token lookup.
	CalendarFeedIPRatePerHour int
	// ChatSendRate (CHAT_SEND_RATE): chat messages an account may send per
	// 10 seconds, over the socket and REST together (M8-T01a).
	ChatSendRate int
	// ReportRatePerMin (REPORT_RATE_PER_MIN): browser reports (CSP and
	// Trusted Types violations, M8-T09) POST /public/reports takes per
	// client IP per minute.
	ReportRatePerMin int
	// Observability (docs/ops/monitoring.md).
	// LogLevel (LOG_LEVEL): debug, info, warn or error. Default info.
	LogLevel string
	// LogAccess (LOG_ACCESS): per-request log lines: all (but the health
	// probes), errors (4xx, 5xx and slow ones) or off. Default all.
	LogAccess string
	// LogSlow (LOG_SLOW): a request slower than this is logged at warn.
	// Default 1s.
	LogSlow time.Duration
	// DeployEnv (DEPLOY_ENV): the environment's name on the metrics and the
	// startup line (production, test...). Default: empty.
	DeployEnv string
	// MetricsAddr (METRICS_ADDR): address of the internal Prometheus
	// listener serving GET /metrics (":9100" in the Hetzner compose). Empty
	// (default): no metrics listener. Never published or proxied.
	MetricsAddr string
	// ClientLogs (CLIENT_LOGS): POST /public/client-logs logs the browser's
	// error reports. false: it answers 204 and drops them. Default true.
	ClientLogs bool
	// ClientLogRatePerMin (CLIENT_LOG_RATE_PER_MIN): browser log POSTs per
	// client IP per minute. Default 12.
	ClientLogRatePerMin int
	// InviteLookupRatePerMin (INVITE_LOOKUP_RATE_PER_MIN): invite link
	// lookups and acceptances per client IP per minute (M8-T06b).
	InviteLookupRatePerMin int
	// SurveyReadPerIPMin, SurveyReadPerLinkMin (SURVEY_PUBLIC_READ_PER_IP_MIN,
	// SURVEY_PUBLIC_READ_PER_LINK_MIN): reads of a public survey link per
	// client IP (an IPv6 /64) and per link per minute (SV-T01s).
	SurveyReadPerIPMin, SurveyReadPerLinkMin int
	// SurveySubmitPerIPMin, SurveySubmitPerLinkMin
	// (SURVEY_PUBLIC_SUBMIT_PER_IP_MIN, SURVEY_PUBLIC_SUBMIT_PER_LINK_MIN):
	// answers sent through a public survey link, likewise.
	SurveySubmitPerIPMin, SurveySubmitPerLinkMin int
	// SurveySubmitGlobalPerLinkMin (SURVEY_PUBLIC_SUBMIT_GLOBAL_PER_LINK_MIN):
	// answers per minute through the public link of a global survey (no
	// class), tighter than a class survey's (SG-T02h).
	SurveySubmitGlobalPerLinkMin int
	// SurveyMissPerIPMin (SURVEY_PUBLIC_MISS_PER_IP_MIN): distinct unknown,
	// closed or malformed public survey tokens a client IP may try per minute before
	// every public survey request from it is refused (anti-enumeration).
	SurveyMissPerIPMin int
	// SurveyPublicRatePerSec, SurveyPublicBurst, SurveyPublicMaxInFlight
	// (SURVEY_PUBLIC_RATE_PER_SEC, SURVEY_PUBLIC_BURST,
	// SURVEY_PUBLIC_MAX_INFLIGHT): the per-process ceiling of all public
	// survey requests together; past it 503 rate_limited (SG-T02h).
	SurveyPublicRatePerSec, SurveyPublicBurst, SurveyPublicMaxInFlight int
	// PublicRatePerSec, PublicBurst, PublicMaxInFlight (PUBLIC_RATE_PER_SEC,
	// PUBLIC_BURST, PUBLIC_MAX_INFLIGHT): the same ceiling for every other
	// unauthenticated route (sign-in, sign-up, reset, lookups, feeds).
	PublicRatePerSec, PublicBurst, PublicMaxInFlight int
	// LoginEmailFailures, LoginEmailWindow (LOGIN_EMAIL_FAILURES,
	// LOGIN_EMAIL_WINDOW): failed sign-ins against one email address from
	// one client IP before that pair is refused for the rest of the window;
	// counted alike for known and unknown addresses (SG-T02h).
	LoginEmailFailures int
	LoginEmailWindow   time.Duration
	// LoginEmailAllIPsFailures (LOGIN_EMAIL_ALL_IPS_FAILURES): the same
	// across every IP, a higher bar against many IPs aiming at one address.
	LoginEmailAllIPsFailures int
	// LoginFailureDelayMaxMS (LOGIN_FAILURE_DELAY_MAX_MS): the longest
	// progressive delay of a failed sign-in answer, in ms (0: none).
	LoginFailureDelayMaxMS int
	// EmailRequestPerHour, EmailRequestPerIPHour (EMAIL_REQUEST_PER_HOUR,
	// EMAIL_REQUEST_PER_IP_HOUR): forgot-password and sign-up requests per
	// email address per hour, from all IPs and from one IP.
	EmailRequestPerHour, EmailRequestPerIPHour int
	// SignupRatePerMin (SIGNUP_RATE_PER_MIN): the anonymous student routes
	// (class lookup, sign-up, verification link) per client IP per minute.
	SignupRatePerMin int
	// GoogleStartRatePerMin (GOOGLE_START_RATE_PER_MIN): Google sign-in
	// starts per client IP per minute.
	GoogleStartRatePerMin int
	// AuthRatePerSec, AuthBurst, AuthMaxInFlight (AUTH_RATE_PER_SEC,
	// AUTH_BURST, AUTH_MAX_INFLIGHT): the per-process gate of the sign-in,
	// sign-up, password reset and Google routes, apart from the other public
	// routes so a queue on the password hashes cannot refuse them.
	AuthRatePerSec, AuthBurst, AuthMaxInFlight int
	// Argon2MaxWait (ARGON2_MAX_WAIT): how long a request waits for a
	// password-hash slot before 503 rate_limited.
	Argon2MaxWait time.Duration
	// OAuth endpoints of the MCP connector (docs/specs/mcp.md, rate-limits.md):
	// per client IP (an AI provider calls from few shared addresses, so the
	// token, registration and revocation limits are generous), and a
	// per-process ceiling per endpoint (requests per second; burst five
	// seconds' worth). OAUTH_AUTHORIZE_PER_IP_MIN, OAUTH_TOKEN_PER_IP_MIN,
	// OAUTH_REVOKE_PER_IP_MIN, OAUTH_REGISTER_PER_IP_HOUR,
	// OAUTH_TOKEN_GLOBAL_PER_SEC, OAUTH_REVOKE_GLOBAL_PER_SEC,
	// OAUTH_REGISTER_GLOBAL_PER_SEC.
	OAuthAuthorizePerIPMin, OAuthTokenPerIPMin, OAuthRevokePerIPMin, OAuthRegisterPerIPHour int
	OAuthTokenGlobalPerSec, OAuthRevokeGlobalPerSec, OAuthRegisterGlobalPerSec              int
	// RateLimitMaxKeys (RATE_LIMIT_MAX_KEYS): keys (IPs, links, addresses)
	// each in-memory limiter keeps at most; the least recently seen is
	// evicted past it.
	RateLimitMaxKeys int
	// ContactMaxPerDay (CONTACT_MAX_PER_DAY): contact emails sent per day
	// (Africa/Casablanca) at most, all visitors together.
	ContactMaxPerDay  int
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

	// Google sign-in (docs/specs/auth.md): on only when both are set, else
	// both are empty here. A CHANGE_ME value counts as unset.
	GoogleClientID     string // GOOGLE_CLIENT_ID
	GoogleClientSecret string // GOOGLE_CLIENT_SECRET
	// GoogleIssuerURL (GOOGLE_ISSUER_URL) replaces Google with a local fake
	// provider: an http(s) origin on a loopback host, accepted only with
	// COOKIE_SECURE=false. Empty: Google.
	GoogleIssuerURL string
	// GoogleAndroidClientIDs (GOOGLE_ANDROID_CLIENT_IDS): the OAuth client ids
	// of the Android app (comma-separated). A native sign-in's ID token names
	// one of them as its authorized party (azp) and GOOGLE_CLIENT_ID as its
	// audience. Empty: native Google sign-in is off.
	GoogleAndroidClientIDs []string

	// Push notifications to the mobile app (docs/specs/mobile.md): FCM HTTP
	// v1 with a Firebase service account. Off when both are empty.
	FCMCredentialsJSON string        // FCM_CREDENTIALS_JSON: the service-account JSON itself
	FCMCredentialsFile string        // FCM_CREDENTIALS_FILE: or a path to it
	FCMEndpoint        string        // FCM_ENDPOINT: default https://fcm.googleapis.com
	PushTimeout        time.Duration // PUSH_TIMEOUT: per FCM request, default 10s
	// PushKinds (PUSH_KINDS): the notification kinds pushed to phones,
	// comma-separated; "all" (default) or "none".
	PushKinds []string

	// The Android app (docs/specs/mobile.md).
	AndroidMinVersion  string // ANDROID_MIN_VERSION: semver below which the app asks to update, default 0.0.0
	AndroidDownloadURL string // ANDROID_DOWNLOAD_URL: where the APK is downloaded
	// AndroidCertSHA256 (ANDROID_CERT_SHA256): the SHA-256 fingerprints
	// (AA:BB:…) of the app's signing certificate, comma-separated, published in
	// /.well-known/assetlinks.json so the join, reset and verification links
	// open in the app. Empty: no assetlinks.json (404).
	AndroidCertSHA256 []string

	// File storage (docs/specs/files.md): an S3-compatible bucket, Cloudflare
	// R2 in production and MinIO in development. The files service is off
	// (its routes answer 503 files_not_configured) until all four of
	// endpoint, bucket, key id and secret are set; a value starting with
	// CHANGE_ME counts as unset, so a placeholder env still starts.
	S3Endpoint        string // S3_ENDPOINT: http(s) origin of the S3 API, e.g. https://<account>.r2.cloudflarestorage.com
	S3Bucket          string // S3_BUCKET
	S3AccessKeyID     string // S3_ACCESS_KEY_ID
	S3SecretAccessKey string // S3_SECRET_ACCESS_KEY
	S3Region          string // S3_REGION: SigV4 region; "auto" (default) for R2 and for MinIO without MINIO_REGION

	// AIKeyring (AI_KEYRING): the versioned master keys sealing AI provider
	// keys, "1:<base64 32 bytes>,2:…" (internal/ai/keyring parses it at
	// startup). Empty or a CHANGE_ME placeholder: AI is off (503 ai_unavailable).
	AIKeyring string
	// AIAllowInsecureLocal (AI_ALLOW_INSECURE_LOCAL): the AI outbound client
	// (internal/ai/netguard) also calls plain http and loopback addresses,
	// for tests and a local fake provider. Refused with COOKIE_SECURE=true.
	AIAllowInsecureLocal bool
	// AIAnthropicBaseURL (AI_ANTHROPIC_BASE_URL) and AIGeminiBaseURL
	// (AI_GEMINI_BASE_URL) replace the providers' fixed hosts with a local
	// fake: an http(s) origin on a loopback host, accepted only with
	// AI_ALLOW_INSECURE_LOCAL=true. Empty: the real APIs.
	AIAnthropicBaseURL string
	AIGeminiBaseURL    string
	// AIMonthlyRequests (AI_MONTHLY_REQUESTS): AI requests a professor may
	// make per calendar month (M9-T06a), every kind and key counted.
	AIMonthlyRequests int
	// AIRatePerMinute (AI_RATE_PER_MINUTE): AI requests a professor may make
	// per minute.
	AIRatePerMinute int
	UploadMaxBytes  int64    // UPLOAD_MAX_BYTES: per-file size limit (1 B..1 GiB) unless the org overrides it
	UploadTypes     []string // UPLOAD_TYPES: allowed file extensions, comma-separated, unless the org overrides them
	// VideoProviders (VIDEO_PROVIDERS): the video hosts a course may embed
	// (M2-T05), comma-separated among youtube, vimeo, drive; all by default.
	// The web's CSP frame-src (VIDEO_FRAME_SRC) must list their players.
	VideoProviders []string
}

// FilesEnabled reports whether the S3 settings are complete.
func (c Config) FilesEnabled() bool { return c.S3Endpoint != "" }

// GoogleEnabled reports whether Google sign-in is configured.
func (c Config) GoogleEnabled() bool { return c.GoogleClientID != "" && c.GoogleClientSecret != "" }

// MaxUploadBytes is the upper bound of UPLOAD_MAX_BYTES and of the per-org
// override (1 GiB): documents, images and archives only, no video.
const MaxUploadBytes = 1 << 30

// DefaultUploadTypes are the extensions allowed when UPLOAD_TYPES is unset:
// documents, images and archives (ROADMAP 2.2), no video.
var DefaultUploadTypes = []string{
	"pdf", "doc", "docx", "xls", "xlsx", "ppt", "pptx", "odt", "ods", "odp", "rtf", "txt", "csv", "md",
	"png", "jpg", "jpeg", "gif", "webp", "zip", "7z", "rar", "tar", "gz",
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
func (c Config) Addr() string { return net.JoinHostPort(c.ListenHost, strconv.Itoa(c.Port)) }

// Default returns the configuration used when no variable is set.
func Default() Config {
	return Config{
		Port: 8080, Revision: DefaultRevision, DBMaxConns: 10,
		SessionTTL: 168 * time.Hour, AdminSessionTTL: 12 * time.Hour,
		CookieSecure: true, LoginRatePerMin: 30, ResetRatePerMin: 5, CheckinWrongRatePerMin: 5, FeedbackRatePerHour: 10, ContactRatePerHour: 3, CalendarFeedRatePerHour: 60, CalendarFeedIPRatePerHour: 300, ChatSendRate: 20, ReportRatePerMin: 30, LogLevel: "info", LogAccess: "all", LogSlow: time.Second, ClientLogs: true, ClientLogRatePerMin: 12, InviteLookupRatePerMin: 30, SurveyReadPerIPMin: 60, SurveyReadPerLinkMin: 600, SurveySubmitPerIPMin: 10, SurveySubmitPerLinkMin: 120, SurveySubmitGlobalPerLinkMin: 60, SurveyMissPerIPMin: 20, SurveyPublicRatePerSec: 50, SurveyPublicBurst: 100, SurveyPublicMaxInFlight: 32, PublicRatePerSec: 50, PublicBurst: 200, PublicMaxInFlight: 64, LoginEmailFailures: 10, LoginEmailWindow: 15 * time.Minute, LoginEmailAllIPsFailures: 50, LoginFailureDelayMaxMS: 2000, EmailRequestPerHour: 20, EmailRequestPerIPHour: 5, SignupRatePerMin: 10, GoogleStartRatePerMin: 60, AuthRatePerSec: 50, AuthBurst: 200, AuthMaxInFlight: 256, Argon2MaxWait: 5 * time.Second, RateLimitMaxKeys: 100000, OAuthAuthorizePerIPMin: 60, OAuthTokenPerIPMin: 600, OAuthRevokePerIPMin: 600, OAuthRegisterPerIPHour: 300, OAuthTokenGlobalPerSec: 100, OAuthRevokeGlobalPerSec: 50, OAuthRegisterGlobalPerSec: 5, ContactMaxPerDay: 100, Argon2Concurrency: 2, AIMonthlyRequests: 300, AIRatePerMinute: 10,
		Mailer: MailerLog, SMTPPort: 587,
		PublicBaseURL: "http://localhost:5173",
		S3Region:      "auto", UploadMaxBytes: 25 << 20, UploadTypes: DefaultUploadTypes, VideoProviders: []string{"youtube", "vimeo", "drive"},
		FCMEndpoint: "https://fcm.googleapis.com", PushTimeout: 10 * time.Second, PushKinds: []string{"all"},
		AndroidMinVersion: "0.0.0", AndroidDownloadURL: "https://github.com/jadliaissam/kourassa/releases/latest/download/kourassa.apk",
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
	c.ListenHost = l.str("LISTEN_HOST", c.ListenHost)
	c.Revision = l.str("REVISION", c.Revision)
	c.DatabaseURL = l.required("DATABASE_URL", "a Postgres URL such as postgres://user:pass@host:5432/db")
	// At least MinDBMaxConns: the job worker (2 claims) and the sweepers (3 tasks)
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
	c.CheckinWrongRatePerMin = l.intRange("CHECKIN_WRONG_RATE_PER_MIN", c.CheckinWrongRatePerMin, 1, 10000)
	c.FeedbackRatePerHour = l.intRange("FEEDBACK_RATE_PER_HOUR", c.FeedbackRatePerHour, 1, 10000)
	c.ContactRatePerHour = l.intRange("CONTACT_RATE_PER_HOUR", c.ContactRatePerHour, 1, 10000)
	c.CalendarFeedRatePerHour = l.intRange("CALENDAR_FEED_RATE_PER_HOUR", c.CalendarFeedRatePerHour, 1, 10000)
	c.CalendarFeedIPRatePerHour = l.intRange("CALENDAR_FEED_IP_RATE_PER_HOUR", c.CalendarFeedIPRatePerHour, 1, 100000)
	c.ChatSendRate = l.intRange("CHAT_SEND_RATE", c.ChatSendRate, 1, 1000)
	c.ContactMaxPerDay = l.intRange("CONTACT_MAX_PER_DAY", c.ContactMaxPerDay, 1, 100000)
	c.ReportRatePerMin = l.intRange("REPORT_RATE_PER_MIN", c.ReportRatePerMin, 1, 10000)
	c.LogLevel = l.str("LOG_LEVEL", c.LogLevel)
	if _, err := obs.ParseLevel(c.LogLevel); err != nil {
		l.fail("LOG_LEVEL", err)
	}
	c.LogAccess = l.str("LOG_ACCESS", c.LogAccess)
	if _, err := obs.ParseAccessLog(c.LogAccess); err != nil {
		l.fail("LOG_ACCESS", err)
	}
	c.LogSlow = l.duration("LOG_SLOW", c.LogSlow)
	c.DeployEnv = l.str("DEPLOY_ENV", c.DeployEnv)
	c.MetricsAddr = l.str("METRICS_ADDR", c.MetricsAddr)
	if c.MetricsAddr != "" {
		if _, _, err := net.SplitHostPort(c.MetricsAddr); err != nil {
			l.fail("METRICS_ADDR", fmt.Errorf("want host:port or :port: %w", err))
		}
	}
	c.ClientLogs = l.boolean("CLIENT_LOGS", c.ClientLogs)
	c.ClientLogRatePerMin = l.intRange("CLIENT_LOG_RATE_PER_MIN", c.ClientLogRatePerMin, 1, 10000)
	c.Version = l.str("APP_VERSION", c.Version)
	c.InviteLookupRatePerMin = l.intRange("INVITE_LOOKUP_RATE_PER_MIN", c.InviteLookupRatePerMin, 1, 10000)
	c.SurveyReadPerIPMin = l.intRange("SURVEY_PUBLIC_READ_PER_IP_MIN", c.SurveyReadPerIPMin, 1, 10000)
	c.SurveyReadPerLinkMin = l.intRange("SURVEY_PUBLIC_READ_PER_LINK_MIN", c.SurveyReadPerLinkMin, 1, 100000)
	c.SurveySubmitPerIPMin = l.intRange("SURVEY_PUBLIC_SUBMIT_PER_IP_MIN", c.SurveySubmitPerIPMin, 1, 10000)
	c.SurveySubmitPerLinkMin = l.intRange("SURVEY_PUBLIC_SUBMIT_PER_LINK_MIN", c.SurveySubmitPerLinkMin, 1, 100000)
	c.SurveySubmitGlobalPerLinkMin = l.intRange("SURVEY_PUBLIC_SUBMIT_GLOBAL_PER_LINK_MIN", c.SurveySubmitGlobalPerLinkMin, 1, 100000)
	c.SurveyMissPerIPMin = l.intRange("SURVEY_PUBLIC_MISS_PER_IP_MIN", c.SurveyMissPerIPMin, 1, 10000)
	c.SurveyPublicRatePerSec = l.intRange("SURVEY_PUBLIC_RATE_PER_SEC", c.SurveyPublicRatePerSec, 1, 100000)
	c.SurveyPublicBurst = l.intRange("SURVEY_PUBLIC_BURST", c.SurveyPublicBurst, 1, 100000)
	c.SurveyPublicMaxInFlight = l.intRange("SURVEY_PUBLIC_MAX_INFLIGHT", c.SurveyPublicMaxInFlight, 1, 10000)
	c.PublicRatePerSec = l.intRange("PUBLIC_RATE_PER_SEC", c.PublicRatePerSec, 1, 100000)
	c.PublicBurst = l.intRange("PUBLIC_BURST", c.PublicBurst, 1, 100000)
	c.PublicMaxInFlight = l.intRange("PUBLIC_MAX_INFLIGHT", c.PublicMaxInFlight, 1, 10000)
	c.LoginEmailFailures = l.intRange("LOGIN_EMAIL_FAILURES", c.LoginEmailFailures, 1, 10000)
	c.LoginEmailWindow = l.duration("LOGIN_EMAIL_WINDOW", c.LoginEmailWindow)
	c.LoginEmailAllIPsFailures = l.intRange("LOGIN_EMAIL_ALL_IPS_FAILURES", c.LoginEmailAllIPsFailures, 1, 100000)
	c.LoginFailureDelayMaxMS = l.intRange("LOGIN_FAILURE_DELAY_MAX_MS", c.LoginFailureDelayMaxMS, 0, 10000)
	c.EmailRequestPerHour = l.intRange("EMAIL_REQUEST_PER_HOUR", c.EmailRequestPerHour, 1, 10000)
	c.EmailRequestPerIPHour = l.intRange("EMAIL_REQUEST_PER_IP_HOUR", c.EmailRequestPerIPHour, 1, 10000)
	c.SignupRatePerMin = l.intRange("SIGNUP_RATE_PER_MIN", c.SignupRatePerMin, 1, 10000)
	c.GoogleStartRatePerMin = l.intRange("GOOGLE_START_RATE_PER_MIN", c.GoogleStartRatePerMin, 1, 10000)
	c.AuthRatePerSec = l.intRange("AUTH_RATE_PER_SEC", c.AuthRatePerSec, 1, 100000)
	c.AuthBurst = l.intRange("AUTH_BURST", c.AuthBurst, 1, 100000)
	c.AuthMaxInFlight = l.intRange("AUTH_MAX_INFLIGHT", c.AuthMaxInFlight, 1, 10000)
	c.Argon2MaxWait = l.duration("ARGON2_MAX_WAIT", c.Argon2MaxWait)
	c.RateLimitMaxKeys = l.intRange("RATE_LIMIT_MAX_KEYS", c.RateLimitMaxKeys, 1000, 10000000)
	c.OAuthAuthorizePerIPMin = l.intRange("OAUTH_AUTHORIZE_PER_IP_MIN", c.OAuthAuthorizePerIPMin, 1, 100000)
	c.OAuthTokenPerIPMin = l.intRange("OAUTH_TOKEN_PER_IP_MIN", c.OAuthTokenPerIPMin, 1, 100000)
	c.OAuthRevokePerIPMin = l.intRange("OAUTH_REVOKE_PER_IP_MIN", c.OAuthRevokePerIPMin, 1, 100000)
	c.OAuthRegisterPerIPHour = l.intRange("OAUTH_REGISTER_PER_IP_HOUR", c.OAuthRegisterPerIPHour, 1, 100000)
	c.OAuthTokenGlobalPerSec = l.intRange("OAUTH_TOKEN_GLOBAL_PER_SEC", c.OAuthTokenGlobalPerSec, 1, 100000)
	c.OAuthRevokeGlobalPerSec = l.intRange("OAUTH_REVOKE_GLOBAL_PER_SEC", c.OAuthRevokeGlobalPerSec, 1, 100000)
	c.OAuthRegisterGlobalPerSec = l.intRange("OAUTH_REGISTER_GLOBAL_PER_SEC", c.OAuthRegisterGlobalPerSec, 1, 100000)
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
	c.GoogleClientID = l.secretOrPlaceholder("GOOGLE_CLIENT_ID")
	c.GoogleClientSecret = l.secretOrPlaceholder("GOOGLE_CLIENT_SECRET")
	if !c.GoogleEnabled() {
		c.GoogleClientID, c.GoogleClientSecret = "", ""
	}
	c.GoogleIssuerURL = l.fakeIssuerURL("GOOGLE_ISSUER_URL", !c.CookieSecure)
	c.GoogleAndroidClientIDs = l.list("GOOGLE_ANDROID_CLIENT_IDS", nil)
	c.FCMCredentialsJSON = l.secretOrPlaceholder("FCM_CREDENTIALS_JSON")
	c.FCMCredentialsFile = l.str("FCM_CREDENTIALS_FILE", c.FCMCredentialsFile)
	c.FCMEndpoint = strings.TrimRight(l.str("FCM_ENDPOINT", c.FCMEndpoint), "/")
	c.PushTimeout = l.duration("PUSH_TIMEOUT", c.PushTimeout)
	c.PushKinds = l.list("PUSH_KINDS", c.PushKinds)
	c.AndroidMinVersion = l.semver("ANDROID_MIN_VERSION", c.AndroidMinVersion)
	c.AndroidDownloadURL = l.str("ANDROID_DOWNLOAD_URL", c.AndroidDownloadURL)
	c.AndroidCertSHA256 = l.list("ANDROID_CERT_SHA256", nil)
	for _, f := range c.AndroidCertSHA256 {
		if !certFingerprint.MatchString(f) {
			l.fail("ANDROID_CERT_SHA256", errors.New("want SHA-256 fingerprints like AA:BB:…:FF (32 bytes)"))
		}
	}
	c.S3Endpoint = strings.TrimRight(l.secretOrPlaceholder("S3_ENDPOINT"), "/")
	c.S3Bucket = l.secretOrPlaceholder("S3_BUCKET")
	c.S3AccessKeyID = l.secretOrPlaceholder("S3_ACCESS_KEY_ID")
	c.S3SecretAccessKey = l.secretOrPlaceholder("S3_SECRET_ACCESS_KEY")
	c.AIKeyring = l.secretOrPlaceholder("AI_KEYRING")
	c.AIAllowInsecureLocal = l.boolean("AI_ALLOW_INSECURE_LOCAL", c.AIAllowInsecureLocal)
	if c.AIAllowInsecureLocal && c.CookieSecure {
		// COOKIE_SECURE=true (the default) is the production signal.
		l.fail("AI_ALLOW_INSECURE_LOCAL", errors.New("must not be true with COOKIE_SECURE=true (it is for tests and local development only)"))
	}
	c.AIAnthropicBaseURL = l.fakeProviderURL("AI_ANTHROPIC_BASE_URL", c.AIAllowInsecureLocal)
	c.AIGeminiBaseURL = l.fakeProviderURL("AI_GEMINI_BASE_URL", c.AIAllowInsecureLocal)
	c.AIMonthlyRequests = l.intRange("AI_MONTHLY_REQUESTS", c.AIMonthlyRequests, 1, 100000)
	c.AIRatePerMinute = l.intRange("AI_RATE_PER_MINUTE", c.AIRatePerMinute, 1, 1000)
	// Placeholder-aware too: a CHANGE_ME region must never be signed with.
	if r := l.secretOrPlaceholder("S3_REGION"); r != "" {
		c.S3Region = r
	}
	c.UploadMaxBytes = int64(l.intRange("UPLOAD_MAX_BYTES", int(c.UploadMaxBytes), 1, MaxUploadBytes))
	c.UploadTypes = l.extensions("UPLOAD_TYPES", c.UploadTypes)
	c.VideoProviders = l.videoProviders("VIDEO_PROVIDERS", c.VideoProviders)
	l.checkMailer(&c)
	l.checkPublicBaseURL(&c)
	l.checkS3(&c)
	if BuildRevision != "" {
		c.Revision = BuildRevision
	}
	if BuildVersion != "" {
		c.Version = BuildVersion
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

// checkS3 validates the file storage settings: all of endpoint, bucket and
// key pair, or none (the files service is then off). Error messages never
// echo the secret.
func (l *loader) checkS3(c *Config) {
	set := 0
	for _, v := range []string{c.S3Endpoint, c.S3Bucket, c.S3AccessKeyID, c.S3SecretAccessKey} {
		if v != "" {
			set++
		}
	}
	if set == 0 {
		return
	}
	if set != 4 {
		l.fail("S3_ENDPOINT", errors.New("S3_ENDPOINT, S3_BUCKET, S3_ACCESS_KEY_ID and S3_SECRET_ACCESS_KEY must be set together"))
		return
	}
	u, err := url.Parse(c.S3Endpoint)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil ||
		u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		l.fail("S3_ENDPOINT", errors.New("must be an http(s) origin such as https://<account>.r2.cloudflarestorage.com"))
	} else {
		// The host is signed (SigV4) and compared with FILES_ORIGIN by the
		// browser's CSP: keep one spelling, lowercase without a default port.
		host := strings.ToLower(u.Host)
		if (u.Scheme == "https" && u.Port() == "443") || (u.Scheme == "http" && u.Port() == "80") {
			host = strings.ToLower(u.Hostname())
			if strings.Contains(host, ":") {
				host = "[" + host + "]" // IPv6 literal
			}
		}
		c.S3Endpoint = u.Scheme + "://" + host
	}
	if !bucketRe.MatchString(c.S3Bucket) {
		l.fail("S3_BUCKET", errors.New("must be a bucket name: 3-63 lowercase letters, digits, dots and hyphens"))
	}
	if c.S3Region == "" || strings.ContainsAny(c.S3Region, " /") {
		l.fail("S3_REGION", errors.New("must be a region name such as auto or us-east-1"))
	}
}

var (
	bucketRe    = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
	extensionRe = regexp.MustCompile(`^[a-z0-9]{1,10}$`)
)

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

// placeholderPrefix marks a value that is not filled in yet (the CapRover env
// carries CHANGE_ME values until the owner provides the real ones).
const placeholderPrefix = "CHANGE_ME"

// secretOrPlaceholder is str with no default, where a CHANGE_ME placeholder
// reads as unset.
func (l *loader) secretOrPlaceholder(key string) string {
	v, _ := l.lookup(key)
	if strings.HasPrefix(strings.ToUpper(v), placeholderPrefix) {
		return ""
	}
	return v
}

// extensions reads a comma-separated list of file extensions (a leading dot
// and case are dropped, duplicates removed).
// videoProviders parses a comma-separated list of video providers (youtube,
// vimeo, drive); "none" turns videos off.
func (l *loader) videoProviders(key string, def []string) []string {
	v, ok := l.lookup(key)
	if !ok {
		return def
	}
	out := []string{}
	if strings.TrimSpace(strings.ToLower(v)) == "none" {
		return out
	}
	for p := range strings.SplitSeq(v, ",") {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" {
			continue
		}
		if p != "youtube" && p != "vimeo" && p != "drive" {
			l.fail(key, fmt.Errorf("%q is not a video provider (youtube, vimeo, drive, or none)", p))
			return def
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// list reads a comma-separated list; blanks are dropped, duplicates kept once.
func (l *loader) list(key string, def []string) []string {
	v, ok := l.lookup(key)
	if !ok {
		return def
	}
	out := []string{}
	for p := range strings.SplitSeq(v, ",") {
		if p = strings.TrimSpace(p); p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// semver reads MAJOR.MINOR.PATCH (digits only).
func (l *loader) semver(key, def string) string {
	v, ok := l.lookup(key)
	if !ok {
		return def
	}
	if !semverRe.MatchString(v) {
		l.fail(key, fmt.Errorf("%q is not MAJOR.MINOR.PATCH", v))
		return def
	}
	return v
}

var certFingerprint = regexp.MustCompile(`^[0-9A-F]{2}(:[0-9A-F]{2}){31}$`)

var semverRe = regexp.MustCompile(`^(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})$`)

func (l *loader) extensions(key string, def []string) []string {
	v, ok := l.lookup(key)
	if !ok {
		return def
	}
	var out []string
	for e := range strings.SplitSeq(v, ",") {
		e = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(e)), ".")
		if e == "" {
			continue
		}
		if !extensionRe.MatchString(e) {
			l.fail(key, fmt.Errorf("%q is not a file extension such as pdf", e))
			return def
		}
		if !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	if len(out) == 0 {
		l.fail(key, errors.New("must list at least one extension"))
		return def
	}
	return out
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

// fakeIssuerURL is fakeProviderURL for the fake Google provider, which
// decides who signs in: never with the production cookie.
func (l *loader) fakeIssuerURL(key string, allowed bool) string {
	v := l.fakeProviderURL(key, true)
	if v != "" && !allowed {
		l.fail(key, errors.New("is only for a local fake provider and needs COOKIE_SECURE=false"))
		return ""
	}
	return v
}

// fakeProviderURL reads a provider host override (AI_ANTHROPIC_BASE_URL,
// AI_GEMINI_BASE_URL): empty, or an http(s) origin on a loopback host, and
// only with AI_ALLOW_INSECURE_LOCAL; it never points a real key elsewhere.
func (l *loader) fakeProviderURL(key string, insecureLocal bool) string {
	v := strings.TrimRight(strings.TrimSpace(l.str(key, "")), "/")
	if v == "" {
		return ""
	}
	if !insecureLocal {
		l.fail(key, errors.New("is only for a local fake provider and needs AI_ALLOW_INSECURE_LOCAL=true"))
		return ""
	}
	u, err := url.Parse(v)
	host := ""
	if err == nil {
		host = u.Hostname()
	}
	loopback := host == "localhost"
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		loopback = true
	}
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !loopback || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		l.fail(key, errors.New("must be an http(s) origin on a loopback host, e.g. http://127.0.0.1:8099"))
		return ""
	}
	return v
}
