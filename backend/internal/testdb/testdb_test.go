package testdb_test

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestNewGivesMigratedIsolatedDatabases(t *testing.T) {
	ctx := context.Background()
	a, b := testdb.New(t), testdb.New(t)
	testdb.NewTenant(t, a, "only-in-a")
	var n int
	if err := a.QueryRow(ctx, "SELECT count(*) FROM orgs").Scan(&n); err != nil || n != 1 {
		t.Fatalf("a orgs: %d %v", n, err)
	}
	if err := b.QueryRow(ctx, "SELECT count(*) FROM orgs").Scan(&n); err != nil || n != 0 {
		t.Fatalf("b orgs: %d %v", n, err)
	}
}

func TestParallelClones(t *testing.T) {
	for i := range 4 {
		t.Run(fmt.Sprint("p", i), func(t *testing.T) {
			t.Parallel()
			var n int
			if err := testdb.New(t).QueryRow(context.Background(), "SELECT 1").Scan(&n); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestMain(m *testing.M) { testdb.Main(m) }

// testdb is test support: no production package may import it, and every
// package whose tests use it drops its template through testdb.Main. The
// harness package internal/authz/authztest may import it from non-test
// files, but no production package may import them.
func TestImportedOnlyByTests(t *testing.T) {
	const imp = `"github.com/jadliaissam/kourassa/backend/internal/testdb"`
	usesMain := map[string]bool{}
	users := map[string]bool{}
	err := filepath.WalkDir("../..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".go" {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		s, dir := string(src), filepath.Dir(path)
		if strings.Contains(s, `internal/authz/authztest"`) && !strings.HasSuffix(path, "_test.go") {
			t.Errorf("%s: non-test file imports the authztest harness", path)
		}
		if !strings.Contains(s, imp) {
			return nil
		}
		if filepath.ToSlash(dir) == "../../internal/authz/authztest" && !strings.HasSuffix(path, "_test.go") {
			return nil // a test-support package, checked below
		}
		if !strings.HasSuffix(path, "_test.go") {
			t.Errorf("%s: non-test file imports internal/testdb", path)
		}
		users[dir] = true
		if strings.Contains(s, "testdb.Main(m)") {
			usesMain[dir] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for dir := range users {
		if !usesMain[dir] {
			t.Errorf("%s: tests use testdb without func TestMain(m *testing.M) { testdb.Main(m) }", dir)
		}
	}
	if len(users) < 3 {
		t.Fatalf("found only %d packages using testdb; is the walk root right?", len(users))
	}
}
