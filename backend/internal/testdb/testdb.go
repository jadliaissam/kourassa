// Package testdb gives each test its own Postgres database, cloned from a
// template migrated once per test binary. The server is DATABASE_URL (the CI
// Postgres service, or `make db-up` locally) and its user must be able to
// CREATE DATABASE. Without DATABASE_URL, tests are skipped locally and fail
// in CI (CI is set), so a misconfigured pipeline cannot pass silently.
//
// Pools returned here connect as that user (the schema owner), which bypasses
// RLS: seed data with them, and run the code under test through db.InTx.
package testdb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/db"
)

const tmplPrefix = "kourassa_tmpl_"

var (
	once    sync.Once
	tmplErr error
	tmpl    string
	// cloneMu serialises CREATE DATABASE ... TEMPLATE: Postgres rejects
	// concurrent clones of one template.
	cloneMu sync.Mutex
)

// BaseURL returns DATABASE_URL, skipping the test when it is unset outside CI.
func BaseURL(t testing.TB) string {
	t.Helper()
	base := os.Getenv("DATABASE_URL")
	if base == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("DATABASE_URL must be set in CI")
		}
		t.Skip("DATABASE_URL not set (run `make db-up`; `make backend-test` sets it)")
	}
	return base
}

// WithDB returns base with its database name replaced by name.
func WithDB(base, name string) string {
	u, err := url.Parse(base)
	if err != nil {
		return base
	}
	u.Path = "/" + name
	return u.String()
}

func admin(ctx context.Context, base string, fn func(*pgx.Conn) error) error {
	c, err := pgx.Connect(ctx, base)
	if err != nil {
		return err
	}
	defer c.Close(ctx)
	return fn(c)
}

// dropStale removes templates left by earlier runs whose process is gone.
func dropStale(ctx context.Context, c *pgx.Conn) {
	rows, err := c.Query(ctx, `SELECT datname FROM pg_database WHERE datname LIKE 'kourassa\_tmpl\_%'`)
	if err != nil {
		return
	}
	var stale []string
	for rows.Next() {
		var n string
		if rows.Scan(&n) == nil && n != tmpl {
			stale = append(stale, n)
		}
	}
	rows.Close()
	for _, n := range stale {
		pid, err := strconv.Atoi(strings.TrimPrefix(n, tmplPrefix))
		if err == nil && syscall.Kill(pid, 0) == nil {
			continue // owner still running (another package's test binary)
		}
		_, _ = c.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{n}.Sanitize()+" WITH (FORCE)")
	}
}

func setup(ctx context.Context, base string) error {
	tmpl = fmt.Sprintf("%s%d", tmplPrefix, os.Getpid())
	err := admin(ctx, base, func(c *pgx.Conn) error {
		dropStale(ctx, c)
		if _, err := c.Exec(ctx, "DROP DATABASE IF EXISTS "+tmpl); err != nil {
			return err
		}
		_, err := c.Exec(ctx, "CREATE DATABASE "+tmpl)
		return err
	})
	if err != nil {
		return err
	}
	_, err = db.Migrate(ctx, WithDB(base, tmpl), time.Minute)
	return err
}

func randName(prefix string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

// create makes database name (from template, or empty when template is "")
// and drops it at test cleanup. It returns the database URL.
func create(t testing.TB, base, name, template string) string {
	t.Helper()
	ctx := context.Background()
	stmt := "CREATE DATABASE " + name
	if template != "" {
		stmt += " TEMPLATE " + template
		cloneMu.Lock()
		defer cloneMu.Unlock()
	}
	if err := admin(ctx, base, func(c *pgx.Conn) error { _, err := c.Exec(ctx, stmt); return err }); err != nil {
		t.Fatalf("create test database: %v", err)
	}
	t.Cleanup(func() {
		dctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = admin(dctx, base, func(c *pgx.Conn) error {
			_, err := c.Exec(dctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
			return err
		})
	})
	return WithDB(base, name)
}

// Main runs the package's tests, then drops this binary's template database.
// Every package that uses testdb calls it from TestMain:
//
//	func TestMain(m *testing.M) { testdb.Main(m) }
//
// A binary that dies before cleanup leaves its template behind; the next run
// drops it (dropStale).
func Main(m *testing.M) {
	code := m.Run()
	if tmpl != "" && tmplErr == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		_ = admin(ctx, os.Getenv("DATABASE_URL"), func(c *pgx.Conn) error {
			_, err := c.Exec(ctx, "DROP DATABASE IF EXISTS "+tmpl+" WITH (FORCE)")
			return err
		})
		cancel()
	}
	os.Exit(code)
}

// URL returns the URL of a fresh, fully migrated database, dropped at cleanup.
func URL(t testing.TB) string {
	t.Helper()
	base := BaseURL(t)
	once.Do(func() { tmplErr = setup(context.Background(), base) })
	if tmplErr != nil {
		t.Fatalf("testdb template: %v", tmplErr)
	}
	return create(t, base, randName("kourassa_t_"), tmpl)
}

// EmptyURL returns the URL of a fresh database with no migrations applied,
// dropped at cleanup (for migration-runner tests).
func EmptyURL(t testing.TB) string {
	t.Helper()
	return create(t, BaseURL(t), randName("kourassa_e_"), "")
}

// New returns an owner pool on a fresh, fully migrated database.
func New(t testing.TB) *pgxpool.Pool {
	t.Helper()
	return Pool(t, URL(t))
}

// Pool opens a pool on url, closed at cleanup.
func Pool(t testing.TB, url string) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(pool.Close) // registered after the drop, so it runs first
	return pool
}

// APIRole is the restricted LOGIN role NewAPI connects as. Roles are
// cluster-wide, so every test database shares it.
const (
	APIRole     = "kourassa_api_test"
	apiPassword = "kourassa-api-test" // test-only throwaway
)

var (
	apiRoleOnce sync.Once
	apiRoleErr  error
)

// withUser returns rawURL with its credentials replaced.
func withUser(rawURL, user, password string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	u.User = url.UserPassword(user, password)
	return u.String()
}

// NewAPI returns pools on one fresh, migrated database: owner (the schema
// owner, RLS bypassed; seed with it) and api, which connects as the restricted
// APIRole exactly like the production request pool (NOSUPERUSER NOBYPASSRLS,
// member of kourassa_app). Run the code under test on api.
func NewAPI(t testing.TB) (owner, api *pgxpool.Pool) {
	t.Helper()
	dbURL := URL(t)
	apiRoleOnce.Do(func() {
		// Lock in the shared base database, so concurrent test binaries do not
		// race to create the cluster-wide role (advisory locks are per database).
		ctx := context.Background()
		base := Pool(t, BaseURL(t))
		apiRoleErr = db.EnsureLoginRole(ctx, base, withUser(dbURL, APIRole, apiPassword))
	})
	if apiRoleErr != nil {
		t.Fatalf("create %s: %v", APIRole, apiRoleErr)
	}
	owner = Pool(t, dbURL)
	api = Pool(t, withUser(dbURL, APIRole, apiPassword))
	if err := db.CheckRestricted(context.Background(), api); err != nil {
		t.Fatal(err)
	}
	return owner, api
}
