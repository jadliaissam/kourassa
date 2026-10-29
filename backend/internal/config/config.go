// Package config reads all runtime settings from environment variables.
// It is the only package allowed to call os.Getenv.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
)

// BuildRevision is the git sha baked in at build time:
//
//	go build -ldflags "-X github.com/jadliaissam/kourassa/backend/internal/config.BuildRevision=<sha>"
//
// When empty, the REVISION environment variable is used instead.
var BuildRevision string

// DefaultRevision is reported when neither a build value nor REVISION is set.
const DefaultRevision = "dev"

// Config holds every tunable of the service. Build it with Load.
type Config struct {
	Port        int    // PORT: TCP port to listen on
	Revision    string // git sha served at /revision.txt
	DatabaseURL string // DATABASE_URL: Postgres connection string (required)
	DBMaxConns  int    // DB_MAX_CONNS: connection pool size
}

// Addr is the listen address for net/http.
func (c Config) Addr() string { return ":" + strconv.Itoa(c.Port) }

// Default returns the configuration used when no variable is set.
func Default() Config {
	return Config{Port: 8080, Revision: DefaultRevision, DBMaxConns: 10}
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
	c.DBMaxConns = l.intRange("DB_MAX_CONNS", c.DBMaxConns, 1, 1000)
	if BuildRevision != "" {
		c.Revision = BuildRevision
	}
	return c, l.err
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
