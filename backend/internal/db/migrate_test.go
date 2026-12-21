package db_test

import (
	"context"
	"io/fs"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func migrate(t *testing.T, url string) db.MigrateResult {
	t.Helper()
	res, err := db.Migrate(context.Background(), url, time.Minute)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return res
}

func TestMigrateIdempotent(t *testing.T) {
	url := testdb.EmptyURL(t)
	first := migrate(t, url)
	if len(first.Applied) == 0 || first.DBVersion != first.Binary || first.DBNewer() {
		t.Fatalf("first run: %+v", first)
	}
	second := migrate(t, url)
	if len(second.Applied) != 0 || second.DBVersion != first.DBVersion {
		t.Fatalf("second run applied again: %+v", second)
	}
}

// embeddedVersions lists the versions of the embedded migrations, sorted.
// Numbers may have gaps: tasks built in parallel reserve theirs.
func embeddedVersions(t *testing.T) []int64 {
	t.Helper()
	entries, err := fs.ReadDir(db.Migrations(), ".")
	if err != nil {
		t.Fatal(err)
	}
	var out []int64
	for _, e := range entries {
		num, _, ok := strings.Cut(e.Name(), "_")
		v, err := strconv.ParseInt(num, 10, 64)
		if !ok || err != nil || !strings.HasSuffix(e.Name(), ".sql") {
			t.Fatalf("migration file %q is not <version>_<name>.sql", e.Name())
		}
		out = append(out, v)
	}
	slices.Sort(out)
	return out
}

// Several instances starting at once must not race: goose's advisory lock
// serialises them and each migration is applied exactly once.
func TestMigrateConcurrent(t *testing.T) {
	url := testdb.EmptyURL(t)
	const n = 4
	res := make([]db.MigrateResult, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { res[i], errs[i] = db.Migrate(context.Background(), url, time.Minute) })
	}
	wg.Wait()
	var applied []int64
	for i := range n {
		if errs[i] != nil {
			t.Fatalf("migrate %d: %v", i, errs[i])
		}
		applied = append(applied, res[i].Applied...)
	}
	slices.Sort(applied)
	want := embeddedVersions(t)
	if !slices.Equal(applied, want) {
		t.Fatalf("applied across instances: %v, want each of %v exactly once", applied, want)
	}
	pool := testdb.Pool(t, url)
	var total, distinct int
	if err := pool.QueryRow(context.Background(),
		"SELECT count(*), count(DISTINCT version_id) FROM goose_db_version WHERE version_id > 0").Scan(&total, &distinct); err != nil {
		t.Fatal(err)
	}
	if total != distinct || total != len(want) {
		t.Fatalf("goose_db_version: %d rows, %d distinct, binary %d", total, distinct, res[0].Binary)
	}
}

// After a rollback the older binary meets a database with migrations it does
// not know. Startup must continue (with a warning), not fail.
func TestMigrateToleratesNewerDatabase(t *testing.T) {
	url := testdb.EmptyURL(t)
	base := migrate(t, url)
	pool := testdb.Pool(t, url)
	future := base.Binary + 1000
	if _, err := pool.Exec(context.Background(),
		"INSERT INTO goose_db_version (version_id, is_applied) VALUES ($1, true)", future); err != nil {
		t.Fatal(err)
	}
	res := migrate(t, url)
	if !res.DBNewer() || res.DBVersion != future || len(res.Applied) != 0 {
		t.Fatalf("got %+v, want DBNewer with db version %d and nothing applied", res, future)
	}
}

// Platform tables deliberately have no RLS (docs/specs/db-tenancy.md). Any
// other table must have RLS enabled and forced, and every table must grant
// the request role something (otherwise it is unusable from InTx).
// account_emails (LE-T01s): login looks an address up before any scope;
// account_email_proposals (00185) marks some of them, read at login too.
// The MCP connector's (MCP-T01, migration 00176): the OAuth tables are read
// by a token, code, request or client id before any scope. (Its providers,
// matches and settings have RLS: everyone reads, the platform admin writes.)
var platformTables = []string{"orgs", "sessions", "jobs", "password_resets", "ws_dedupe", "topic_seq", "events", "email_verifications", "contact_daily", "account_emails", "account_email_proposals", "push_devices",
	"oauth_clients", "oauth_auth_requests", "oauth_codes", "oauth_tokens", "mcp_sessions"}

func TestSchemaTenancyRules(t *testing.T) {
	pool := testdb.New(t)
	rows, err := pool.Query(context.Background(), `
		SELECT c.relname, c.relrowsecurity, c.relforcerowsecurity,
		       has_table_privilege($1, c.oid, 'SELECT')
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p') AND c.relname <> 'goose_db_version'
		ORDER BY 1`, db.AppRole)
	if err != nil {
		t.Fatal(err)
	}
	type tbl struct {
		name                 string
		rls, forced, select_ bool
	}
	got, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x tbl, err error) {
		err = r.Scan(&x.name, &x.rls, &x.forced, &x.select_)
		return x, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) < 5 {
		t.Fatalf("only %d tables found", len(got))
	}
	for _, x := range got {
		if !x.select_ {
			t.Errorf("%s: no SELECT grant for %s", x.name, db.AppRole)
		}
		if slices.Contains(platformTables, x.name) {
			continue
		}
		if !x.rls || !x.forced {
			t.Errorf("%s: row-level security enabled=%v forced=%v; org-scoped tables need both "+
				"(SELECT app_enable_org_rls(...)), or list it as a platform table", x.name, x.rls, x.forced)
		}
	}
}
