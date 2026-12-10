package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const testDBURL = "postgres://u:p@db:5432/x"

// setRequired sets every required variable to a valid value.
func setRequired(t *testing.T) {
	t.Helper()
	t.Setenv("DATABASE_URL", testDBURL)
}

func TestLoadDefaults(t *testing.T) {
	setRequired(t)
	t.Setenv("PORT", "")
	t.Setenv("REVISION", "")
	t.Setenv("DB_MAX_CONNS", "")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	want := Default()
	want.DatabaseURL = testDBURL
	if !reflect.DeepEqual(c, want) {
		t.Fatalf("got %+v, want %+v", c, want)
	}
	if c.Addr() != ":8080" || c.Revision != "dev" {
		t.Fatalf("addr %q revision %q", c.Addr(), c.Revision)
	}
}

func TestLoadOverrides(t *testing.T) {
	setRequired(t)
	t.Setenv("PORT", "9090")
	t.Setenv("REVISION", "abc123")
	t.Setenv("DB_MAX_CONNS", "25")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Addr() != ":9090" || c.Revision != "abc123" || c.DBMaxConns != 25 || c.DatabaseURL != testDBURL {
		t.Fatalf("got %+v", c)
	}
}

func TestLoadAuthSettings(t *testing.T) {
	setRequired(t)
	t.Setenv("API_DATABASE_URL", "postgres://kourassa_api:pw@db:5432/x")
	t.Setenv("SESSION_TTL", "24h")
	t.Setenv("ADMIN_SESSION_TTL", "30m")
	t.Setenv("COOKIE_SECURE", "false")
	t.Setenv("TRUST_PROXY_HEADERS", "true")
	t.Setenv("LOGIN_RATE_PER_MIN", "5")
	t.Setenv("INVITE_LOOKUP_RATE_PER_MIN", "1000")
	t.Setenv("ARGON2_CONCURRENCY", "4")
	t.Setenv("SEED_ADMIN_EMAIL", "admin@example.test")
	t.Setenv("SEED_ADMIN_PASSWORD", "a long password")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	want := Default()
	want.DatabaseURL = testDBURL
	want.APIDatabaseURL = "postgres://kourassa_api:pw@db:5432/x"
	want.SessionTTL, want.AdminSessionTTL = 24*time.Hour, 30*time.Minute
	want.CookieSecure, want.TrustProxyHeaders = false, true
	want.LoginRatePerMin, want.Argon2Concurrency = 5, 4
	want.InviteLookupRatePerMin = 1000
	want.SeedAdminEmail, want.SeedAdminPassword = "admin@example.test", "a long password"
	if !reflect.DeepEqual(c, want) {
		t.Fatalf("got %+v, want %+v", c, want)
	}
}

func TestAuthDefaults(t *testing.T) {
	d := Default()
	if d.SessionTTL != 168*time.Hour || d.AdminSessionTTL != 12*time.Hour || !d.CookieSecure ||
		d.TrustProxyHeaders || d.LoginRatePerMin != 30 || d.InviteLookupRatePerMin != 30 || d.APIDatabaseURL != "" {
		t.Fatalf("defaults: %+v", d)
	}
}

func TestLoadInvalidAuthSettings(t *testing.T) {
	for _, c := range []struct{ key, val string }{
		{"SESSION_TTL", "a week"}, {"SESSION_TTL", "0s"}, {"SESSION_TTL", "-1h"}, {"SESSION_TTL", "90s"}, {"ADMIN_SESSION_TTL", "1m"}, {"ADMIN_SESSION_TTL", "12"},
		{"COOKIE_SECURE", "maybe"}, {"TRUST_PROXY_HEADERS", "2"},
		{"LOGIN_RATE_PER_MIN", "0"}, {"INVITE_LOOKUP_RATE_PER_MIN", "0"}, {"INVITE_LOOKUP_RATE_PER_MIN", "10001"}, {"ARGON2_CONCURRENCY", "0"}, {"ARGON2_CONCURRENCY", "65"},
	} {
		t.Run(c.key+"="+c.val, func(t *testing.T) {
			setRequired(t)
			t.Setenv(c.key, c.val)
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), c.key) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestSeedAdminNeedsBoth(t *testing.T) {
	for _, c := range []struct{ email, pw string }{{"a@example.test", ""}, {"", "a long password"}} {
		setRequired(t)
		t.Setenv("SEED_ADMIN_EMAIL", c.email)
		t.Setenv("SEED_ADMIN_PASSWORD", c.pw)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "SEED_ADMIN_EMAIL") {
			t.Fatalf("%+v: err = %v", c, err)
		}
	}
}

func TestMailerDefaultsToLog(t *testing.T) {
	setRequired(t)
	for _, k := range []string{"MAILER", "SMTP_HOST", "SMTP_PORT", "SMTP_USERNAME", "SMTP_PASSWORD", "SMTP_FROM"} {
		t.Setenv(k, "")
	}
	c, err := Load()
	if err != nil {
		t.Fatalf("no mail variables at all must load (scripts/stack-smoke.sh sets none): %v", err)
	}
	if c.Mailer != MailerLog || c.SMTPPort != 587 {
		t.Fatalf("mailer %q port %d", c.Mailer, c.SMTPPort)
	}
}

func TestLoadSMTP(t *testing.T) {
	setRequired(t)
	t.Setenv("MAILER", "smtp")
	t.Setenv("SMTP_HOST", "mail.example.test")
	t.Setenv("SMTP_PORT", "465")
	t.Setenv("SMTP_USERNAME", "user")
	t.Setenv("SMTP_PASSWORD", "pw")
	t.Setenv("SMTP_FROM", "Kourassa <no-reply@example.test>")
	t.Setenv("PUBLIC_BASE_URL", "https://kourassa.example.test/")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Mailer != MailerSMTP || c.SMTPHost != "mail.example.test" || c.SMTPPort != 465 ||
		c.SMTPUsername != "user" || c.SMTPPassword != "pw" || c.SMTPFrom != "Kourassa <no-reply@example.test>" ||
		c.PublicBaseURL != "https://kourassa.example.test" {
		t.Fatalf("got %+v", c)
	}
}

func TestLoadInvalidMailer(t *testing.T) {
	smtp := map[string]string{"MAILER": "smtp", "SMTP_HOST": "mail.example.test", "SMTP_FROM": "no-reply@example.test", "PUBLIC_BASE_URL": "https://kourassa.example.test"}
	for name, c := range map[string]struct {
		env map[string]string
		key string
	}{
		"unknown mailer":        {map[string]string{"MAILER": "sendmail"}, "MAILER"},
		"smtp without host":     {map[string]string{"MAILER": "smtp", "SMTP_FROM": "a@example.test"}, "SMTP_HOST"},
		"smtp without from":     {map[string]string{"MAILER": "smtp", "SMTP_HOST": "h"}, "SMTP_FROM"},
		"username only":         {map[string]string{"MAILER": "smtp", "SMTP_HOST": "h", "SMTP_FROM": "a@example.test", "SMTP_USERNAME": "u"}, "SMTP_USERNAME"},
		"password only":         {map[string]string{"MAILER": "smtp", "SMTP_HOST": "h", "SMTP_FROM": "a@example.test", "SMTP_PASSWORD": "p"}, "SMTP_USERNAME"},
		"bad from":              {map[string]string{"MAILER": "smtp", "SMTP_HOST": "h", "SMTP_FROM": "not an address"}, "SMTP_FROM"},
		"from with newline":     {map[string]string{"MAILER": "smtp", "SMTP_HOST": "h", "SMTP_FROM": "a@example.test\nBcc: x@example.test"}, "SMTP_FROM"},
		"host with a slash":     {map[string]string{"MAILER": "smtp", "SMTP_HOST": "smtp://h", "SMTP_FROM": "a@example.test"}, "SMTP_HOST"},
		"port out of range":     {map[string]string{"SMTP_PORT": "70000"}, "SMTP_PORT"},
		"port not a number":     {map[string]string{"SMTP_PORT": "smtp"}, "SMTP_PORT"},
		"smtp settings are ok":  {smtp, ""},
		"log with junk is fine": {map[string]string{"MAILER": "log", "SMTP_HOST": "h"}, ""},
		// Production had SMTP_USERNAME set alone (no mailer yet); the default log mailer must start.
		"log ignores half-set credentials": {map[string]string{"SMTP_USERNAME": "u", "SMTP_HOST": "smtp://h", "SMTP_FROM": "not an address"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			setRequired(t)
			for k, v := range c.env {
				t.Setenv(k, v)
			}
			_, err := Load()
			switch {
			case c.key == "" && err != nil:
				t.Fatal(err)
			case c.key != "" && (err == nil || !strings.Contains(err.Error(), c.key)):
				t.Fatalf("err = %v, want it to name %s", err, c.key)
			}
		})
	}
}

func TestLoadRequiresDatabaseURL(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL: required") {
		t.Fatalf("err = %v", err)
	}
}

func TestDBMaxConnsMinimum(t *testing.T) {
	setRequired(t)
	t.Setenv("DB_MAX_CONNS", "7")
	if c, err := Load(); err != nil || c.DBMaxConns != 7 {
		t.Fatalf("7 connections: %+v, %v", c, err)
	}
	t.Setenv("DB_MAX_CONNS", "6")
	if _, err := Load(); err == nil {
		t.Fatal("6 connections accepted")
	}
	if Default().DBMaxConns < MinDBMaxConns {
		t.Fatal("the default is below the minimum")
	}
	t.Setenv("DB_MAX_CONNS", "3")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "7..1000") {
		t.Fatalf("err = %v, want the range in the message", err)
	}
}

func TestLoadInvalidDBMaxConns(t *testing.T) {
	for _, v := range []string{"x", "0", "1", "2", "3", "5", "1001"} {
		t.Run(v, func(t *testing.T) {
			setRequired(t)
			t.Setenv("DB_MAX_CONNS", v)
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), "DB_MAX_CONNS") {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestBuildRevisionWins(t *testing.T) {
	old := BuildRevision
	t.Cleanup(func() { BuildRevision = old })
	BuildRevision = "fromldflags"
	setRequired(t)
	t.Setenv("REVISION", "fromenv")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Revision != "fromldflags" {
		t.Fatalf("revision %q", c.Revision)
	}
}

func TestLoadInvalidPort(t *testing.T) {
	for _, v := range []string{"abc", "0", "65536", "-1"} {
		t.Run(v, func(t *testing.T) {
			setRequired(t)
			t.Setenv("PORT", v)
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), "PORT") {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestAddr(t *testing.T) {
	for host, want := range map[string]string{"": ":8080", "127.0.0.1": "127.0.0.1:8080", "::1": "[::1]:8080"} {
		if got := (Config{ListenHost: host, Port: 8080}).Addr(); got != want {
			t.Errorf("Addr(%q) = %q, want %q", host, got, want)
		}
	}
}

func TestEnvVars(t *testing.T) {
	v := EnvVars()
	seen := map[string]bool{}
	for _, n := range v {
		if seen[n] {
			t.Errorf("duplicate %s", n)
		}
		seen[n] = true
	}
	for _, want := range []string{"PORT", "REVISION", "DATABASE_URL", "DB_MAX_CONNS", "API_DATABASE_URL", "SESSION_TTL", "ADMIN_SESSION_TTL", "COOKIE_SECURE", "TRUST_PROXY_HEADERS", "LOGIN_RATE_PER_MIN", "ARGON2_CONCURRENCY", "SEED_ADMIN_EMAIL", "SEED_ADMIN_PASSWORD", "MAILER", "SMTP_HOST", "SMTP_PORT", "SMTP_USERNAME", "SMTP_PASSWORD", "SMTP_FROM"} {
		if !slices.Contains(v, want) {
			t.Errorf("missing %s", want)
		}
	}
}

// TestEnvExampleComplete fails when the code reads a variable that
// backend/.env.example does not document (commented-out entries count).
func TestEnvExampleComplete(t *testing.T) {
	data, err := os.ReadFile("../../.env.example")
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "#"))
		if k, _, ok := strings.Cut(line, "="); ok && k != "" && !strings.ContainsAny(k, " \t") {
			have[k] = true
		}
	}
	for _, n := range EnvVars() {
		if !have[n] {
			t.Errorf(".env.example is missing %s", n)
		}
	}
}

// TestOnlyConfigReadsEnv keeps os.Getenv/LookupEnv inside this package, so
// EnvVars (and therefore the completeness test) sees every variable.
// internal/testdb is test support (never linked into the server) and reads
// DATABASE_URL and CI itself.
func TestOnlyConfigReadsEnv(t *testing.T) {
	root := "../.."
	var offenders []string
	err := walkGo(root, func(path string, src []byte) {
		if strings.Contains(path, "internal/config/") || strings.Contains(path, "internal/testdb/") || strings.HasSuffix(path, "_test.go") {
			return
		}
		s := string(src)
		if strings.Contains(s, "os.Getenv") || strings.Contains(s, "os.LookupEnv") || strings.Contains(s, "os.Environ") {
			offenders = append(offenders, path)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(offenders) > 0 {
		t.Fatalf("read the environment through internal/config only: %v", offenders)
	}
}

func walkGo(root string, fn func(path string, src []byte)) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".go" {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		fn(filepath.ToSlash(path), src)
		return nil
	})
}

func TestPublicBaseURL(t *testing.T) {
	setRequired(t)
	if c, err := Load(); err != nil || c.PublicBaseURL != "http://localhost:5173" {
		t.Fatalf("default: %q %v", c.PublicBaseURL, err)
	}
	for _, bad := range []string{"kourassa.example.test", "ftp://kourassa.example.test", "https://kourassa.example.test/app",
		"https://user:pw@kourassa.example.test", "https://kourassa.example.test?x=1", "https://"} {
		t.Setenv("PUBLIC_BASE_URL", bad)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "PUBLIC_BASE_URL") {
			t.Errorf("%q: err = %v, want a PUBLIC_BASE_URL error", bad, err)
		}
	}
	// With real email, links must be public https.
	t.Setenv("MAILER", "smtp")
	t.Setenv("SMTP_HOST", "mail.example.test")
	t.Setenv("SMTP_FROM", "no-reply@example.test")
	for _, bad := range []string{"", "http://kourassa.example.test", "https://localhost:5173", "https://127.0.0.1"} {
		t.Setenv("PUBLIC_BASE_URL", bad)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "PUBLIC_BASE_URL") {
			t.Errorf("smtp with %q: err = %v, want a PUBLIC_BASE_URL error", bad, err)
		}
	}
	t.Setenv("PUBLIC_BASE_URL", "https://kourassa.example.test")
	if _, err := Load(); err != nil {
		t.Errorf("smtp with a public https URL: %v", err)
	}
}

func TestMailerDirOnlyLocally(t *testing.T) {
	setRequired(t)
	t.Setenv("MAILER", "dir")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "MAILER_DIR") {
		t.Errorf("dir without MAILER_DIR: %v", err)
	}
	t.Setenv("MAILER_DIR", t.TempDir())
	if c, err := Load(); err != nil || c.Mailer != MailerDir {
		t.Errorf("dir locally: %+v %v", c.Mailer, err)
	}
	t.Setenv("PUBLIC_BASE_URL", "https://kourassa.example.test")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "MAILER") {
		t.Errorf("dir on a public https site: err = %v, want a MAILER error", err)
	}
}

func setS3(t *testing.T, endpoint, bucket, key, secret string) {
	t.Helper()
	t.Setenv("S3_ENDPOINT", endpoint)
	t.Setenv("S3_BUCKET", bucket)
	t.Setenv("S3_ACCESS_KEY_ID", key)
	t.Setenv("S3_SECRET_ACCESS_KEY", secret)
}

func TestLoadFiles(t *testing.T) {
	setRequired(t)
	setS3(t, "https://acct.r2.cloudflarestorage.com/", "kourassa-files", "key", "secret")
	t.Setenv("UPLOAD_MAX_BYTES", "1048576")
	t.Setenv("UPLOAD_TYPES", " .PDF, png,pdf ,")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !c.FilesEnabled() || c.S3Endpoint != "https://acct.r2.cloudflarestorage.com" || c.S3Bucket != "kourassa-files" ||
		c.S3Region != "auto" || c.UploadMaxBytes != 1<<20 || !slices.Equal(c.UploadTypes, []string{"pdf", "png"}) {
		t.Fatalf("got %+v", c)
	}
}

// The production env holds CHANGE_ME placeholders until the R2 bucket exists
// (gate G6): the API must start, with files off.
func TestLoadFilesPlaceholders(t *testing.T) {
	setRequired(t)
	setS3(t, "CHANGE_ME", "CHANGE_ME", "change_me_key", "CHANGE_ME")
	t.Setenv("S3_REGION", "CHANGE_ME")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.FilesEnabled() || c.S3Endpoint != "" || c.S3SecretAccessKey != "" || c.S3Region != "auto" {
		t.Fatalf("placeholders enabled files: %+v", c)
	}
	if !slices.Equal(c.UploadTypes, DefaultUploadTypes) || c.UploadMaxBytes != 25<<20 {
		t.Fatalf("default limits: %d %v", c.UploadMaxBytes, c.UploadTypes)
	}
}

// One spelling of the endpoint origin: it is signed into every URL and must
// match FILES_ORIGIN in the web CSP.
func TestLoadFilesEndpointNormalized(t *testing.T) {
	for in, want := range map[string]string{
		"https://Kourassa-MinIO.Captain-3.duckdns.org:443": "https://kourassa-minio.captain-3.duckdns.org",
		"HTTP://LocalHost:80/":                             "http://localhost",
		"http://localhost:9000":                            "http://localhost:9000",
		"https://acct.r2.cloudflarestorage.com:8443":       "https://acct.r2.cloudflarestorage.com:8443",
		"https://[::1]:443":                                "https://[::1]",
	} {
		setRequired(t)
		setS3(t, in, "kourassa-files", "key", "secret")
		t.Setenv("S3_REGION", "us-east-1")
		c, err := Load()
		if err != nil || c.S3Endpoint != want || c.S3Region != "us-east-1" {
			t.Errorf("%s: %q region %q, %v; want %q", in, c.S3Endpoint, c.S3Region, err, want)
		}
	}
}

func TestLoadFilesInvalid(t *testing.T) {
	for _, tc := range []struct {
		name, endpoint, bucket, extraKey, extraVal, want string
	}{
		{"partial", "https://acct.r2.cloudflarestorage.com", "", "", "", "S3_ENDPOINT"},
		{"endpoint path", "https://acct.r2.cloudflarestorage.com/bucket", "b-1", "", "", "S3_ENDPOINT"},
		{"endpoint scheme", "ftp://acct", "b-1", "", "", "S3_ENDPOINT"},
		{"bucket", "http://localhost:9000", "Bad_Bucket", "", "", "S3_BUCKET"},
		{"max bytes", "", "", "UPLOAD_MAX_BYTES", "1073741825", "UPLOAD_MAX_BYTES"},
		{"types", "", "", "UPLOAD_TYPES", "pdf,p d f", "UPLOAD_TYPES"},
		{"no types", "", "", "UPLOAD_TYPES", " , ", "UPLOAD_TYPES"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setRequired(t)
			key, secret := "", ""
			if tc.endpoint != "" {
				key, secret = "key", "secret-value"
			}
			setS3(t, tc.endpoint, tc.bucket, key, secret)
			if tc.extraKey != "" {
				t.Setenv(tc.extraKey, tc.extraVal)
			}
			_, err := Load()
			if err == nil || !strings.HasPrefix(err.Error(), tc.want+":") {
				t.Fatalf("err = %v, want %s", err, tc.want)
			}
			if strings.Contains(err.Error(), "secret-value") {
				t.Fatalf("error echoes the secret: %v", err)
			}
		})
	}
}

func TestAIAllowInsecureLocal(t *testing.T) {
	setRequired(t)
	if c, err := Load(); err != nil || c.AIAllowInsecureLocal {
		t.Fatalf("default: %v, %v", c.AIAllowInsecureLocal, err)
	}
	t.Setenv("COOKIE_SECURE", "false")
	t.Setenv("AI_ALLOW_INSECURE_LOCAL", "true")
	if c, err := Load(); err != nil || !c.AIAllowInsecureLocal {
		t.Fatalf("local: %v, %v", c.AIAllowInsecureLocal, err)
	}
	for _, secure := range []string{"true", ""} { // "" is the default, true
		t.Setenv("COOKIE_SECURE", secure)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "AI_ALLOW_INSECURE_LOCAL") {
			t.Fatalf("COOKIE_SECURE=%q: err = %v", secure, err)
		}
	}
	t.Setenv("COOKIE_SECURE", "true")
	t.Setenv("AI_ALLOW_INSECURE_LOCAL", "false")
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AI_ALLOW_INSECURE_LOCAL", "maybe")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "AI_ALLOW_INSECURE_LOCAL") {
		t.Fatalf("invalid: err = %v", err)
	}
}

func TestAIFakeProviderURLs(t *testing.T) {
	setRequired(t)
	if c, err := Load(); err != nil || c.AIAnthropicBaseURL != "" || c.AIGeminiBaseURL != "" {
		t.Fatalf("default: %+v, %v", c, err)
	}
	// Without insecure-local mode (production), any value is refused.
	t.Setenv("AI_ANTHROPIC_BASE_URL", "http://127.0.0.1:8099")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "AI_ANTHROPIC_BASE_URL") {
		t.Fatalf("without insecure local: err = %v", err)
	}
	t.Setenv("COOKIE_SECURE", "false")
	t.Setenv("AI_ALLOW_INSECURE_LOCAL", "true")
	t.Setenv("AI_GEMINI_BASE_URL", "http://localhost:8099/")
	c, err := Load()
	if err != nil || c.AIAnthropicBaseURL != "http://127.0.0.1:8099" || c.AIGeminiBaseURL != "http://localhost:8099" {
		t.Fatalf("local: %q %q %v", c.AIAnthropicBaseURL, c.AIGeminiBaseURL, err)
	}
	for _, bad := range []string{
		"https://api.anthropic.com", "http://10.0.0.1:8099", "http://169.254.169.254", "ftp://127.0.0.1",
		"http://127.0.0.1:8099/v1", "http://u:p@127.0.0.1", "http://127.0.0.1/?x=1", "127.0.0.1:8099",
	} {
		t.Setenv("AI_GEMINI_BASE_URL", bad)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "AI_GEMINI_BASE_URL") {
			t.Fatalf("%q: err = %v", bad, err)
		}
	}
}

// Google sign-in is on only with both settings, and a fake issuer is refused
// with the production cookie or off loopback.
func TestGoogleSettings(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://u:p@localhost:5432/db")
	t.Setenv("GOOGLE_CLIENT_ID", "id")
	for secret, on := range map[string]bool{"": false, "CHANGE_ME": false, "s": true} {
		t.Setenv("GOOGLE_CLIENT_SECRET", secret)
		c, err := Load()
		if err != nil || c.GoogleEnabled() != on {
			t.Errorf("secret %q: on %v, %v", secret, c.GoogleEnabled(), err)
		}
	}
	t.Setenv("GOOGLE_ISSUER_URL", "http://127.0.0.1:8098")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "GOOGLE_ISSUER_URL") {
		t.Errorf("fake issuer with a secure cookie: %v", err)
	}
	t.Setenv("COOKIE_SECURE", "false")
	if c, err := Load(); err != nil || c.GoogleIssuerURL != "http://127.0.0.1:8098" {
		t.Errorf("local fake issuer: %q %v", c.GoogleIssuerURL, err)
	}
	t.Setenv("GOOGLE_ISSUER_URL", "https://evil.example")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "GOOGLE_ISSUER_URL") {
		t.Errorf("remote issuer: %v", err)
	}
}
