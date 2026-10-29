package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("PORT", "")
	t.Setenv("REVISION", "")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c != Default() {
		t.Fatalf("got %+v, want %+v", c, Default())
	}
	if c.Addr() != ":8080" || c.Revision != "dev" {
		t.Fatalf("addr %q revision %q", c.Addr(), c.Revision)
	}
}

func TestLoadOverrides(t *testing.T) {
	t.Setenv("PORT", "9090")
	t.Setenv("REVISION", "abc123")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Addr() != ":9090" || c.Revision != "abc123" {
		t.Fatalf("got %+v", c)
	}
}

func TestBuildRevisionWins(t *testing.T) {
	old := BuildRevision
	t.Cleanup(func() { BuildRevision = old })
	BuildRevision = "fromldflags"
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
			t.Setenv("PORT", v)
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), "PORT") {
				t.Fatalf("err = %v", err)
			}
		})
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
	for _, want := range []string{"PORT", "REVISION"} {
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
func TestOnlyConfigReadsEnv(t *testing.T) {
	root := "../.."
	var offenders []string
	err := walkGo(root, func(path string, src []byte) {
		if strings.Contains(path, "internal/config/") || strings.HasSuffix(path, "_test.go") {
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
