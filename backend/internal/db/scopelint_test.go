package db_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// "Every tenant query has org scope": a sqlc query that touches a table with
// row-level security must name the scoping column (org_id, or owner_id for
// professor-owned tables) in its own SQL, so it stays correct with RLS off and
// the RLS parity test can compare the two. RLS is the second line, not the
// only one (docs/specs/db-tenancy.md). A query that is safe for another reason
// says so with a `-- scope-exempt: <reason>` line right after its `-- name:` line.

var (
	tableRef    = regexp.MustCompile(`(?i)\b(?:from|join|into|update)\s+(?:only\s+)?([a-z_][a-z0-9_]*)`)
	sqlComment  = regexp.MustCompile(`--[^\n]*`)
	exemptMark  = regexp.MustCompile(`(?m)^--\s*scope-exempt:(.*)$`)
	queryHeader = regexp.MustCompile(`(?m)^--\s*name:\s*(\w+)`)
)

// scopeColumn maps each RLS table to the column its queries must mention.
type scopeColumn map[string]string

// checkScope returns one message per query in src (the text of a queries
// file) that touches a scoped table without its scope column or an exemption.
func checkScope(file, src string, scoped scopeColumn) []string {
	idx := queryHeader.FindAllStringSubmatchIndex(src, -1)
	var out []string
	for i, m := range idx {
		end := len(src)
		if i+1 < len(idx) {
			end = idx[i+1][0]
		}
		name, block := src[m[2]:m[3]], src[m[0]:end]
		if em := exemptMark.FindStringSubmatch(block); em != nil {
			if strings.TrimSpace(em[1]) == "" {
				out = append(out, file+": "+name+": scope-exempt needs a reason")
			}
			continue
		}
		body := sqlComment.ReplaceAllString(block, "")
		seen := map[string]bool{}
		for _, t := range tableRef.FindAllStringSubmatch(body, -1) {
			table := strings.ToLower(t[1])
			col, ok := scoped[table]
			if !ok || seen[table] {
				continue
			}
			seen[table] = true
			if !regexp.MustCompile(`(?i)\b` + col + `\b`).MatchString(body) {
				out = append(out, file+": "+name+": touches "+table+" without "+col+
					" (add the filter, or `-- scope-exempt: <reason>` after the name line)")
			}
		}
	}
	return out
}

func TestQueriesCarryOrgScope(t *testing.T) {
	pool := testdb.New(t)
	rows, err := pool.Query(ctx, `
		SELECT c.relname,
		       EXISTS (SELECT 1 FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attname = 'org_id' AND NOT a.attisdropped),
		       EXISTS (SELECT 1 FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attname = 'owner_id' AND NOT a.attisdropped)
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p') AND c.relrowsecurity`)
	if err != nil {
		t.Fatal(err)
	}
	scoped := scopeColumn{}
	for rows.Next() {
		var name string
		var hasOrg, hasOwner bool
		if err := rows.Scan(&name, &hasOrg, &hasOwner); err != nil {
			t.Fatal(err)
		}
		switch {
		case hasOrg:
			scoped[name] = "org_id"
		case hasOwner:
			scoped[name] = "owner_id"
		default:
			t.Errorf("%s has RLS but neither org_id nor owner_id: the lint cannot scope-check its queries", name)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"accounts", "org_memberships", "audit_log"} {
		if scoped[want] != "org_id" {
			t.Fatalf("scoped tables %v: missing %s", scoped, want)
		}
	}

	files, err := filepath.Glob("queries/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no query files: %v", err)
	}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, msg := range checkScope(f, string(src), scoped) {
			t.Error(msg)
		}
	}
}

// The check itself must be able to fail.
func TestScopeLintCatchesUnscopedQuery(t *testing.T) {
	scoped := scopeColumn{"classes": "org_id", "courses": "owner_id", "audit_log": "org_id"}
	cases := []struct {
		name, sql string
		bad       int
	}{
		{"select without org", "-- name: GetClass :one\nSELECT * FROM classes WHERE id = @id;", 1},
		{"select with org", "-- name: GetClass :one\nSELECT * FROM classes WHERE id = @id AND org_id = @org_id;", 0},
		{"org_id only in a comment", "-- name: GetClass :one\n-- filters by org_id\nSELECT * FROM classes WHERE id = @id;", 1},
		{"update without org", "-- name: Rename :exec\nUPDATE classes SET title = @t WHERE id = @id;", 1},
		{"delete without org", "-- name: Drop :exec\nDELETE FROM classes WHERE id = @id;", 1},
		{"insert with org column", "-- name: Add :one\nINSERT INTO classes (id, org_id) VALUES (@id, @org_id);", 0},
		{"join leaks a scoped table", "-- name: J :many\nSELECT s.* FROM sessions s JOIN classes c ON c.id = s.class_id WHERE s.id = @id;", 1},
		{"owner table needs owner_id", "-- name: C :one\nSELECT * FROM courses WHERE id = @id AND org_id = @o;", 1},
		{"owner table with owner_id", "-- name: C :one\nSELECT * FROM courses WHERE id = @id AND owner_id = @o;", 0},
		{"unscoped table is fine", "-- name: S :one\nSELECT * FROM sessions WHERE id = @id;", 0},
		{"exempt with reason", "-- name: G :one\n-- scope-exempt: by primary key, RLS limits it\nSELECT * FROM classes WHERE id = @id;", 0},
		{"exempt without reason", "-- name: G :one\n-- scope-exempt:\nSELECT * FROM classes WHERE id = @id;", 1},
		{"second query in the file is checked", "-- name: A :one\nSELECT * FROM classes WHERE org_id = @o;\n\n-- name: B :one\nSELECT * FROM classes WHERE id = @id;", 1},
		{"exemption does not leak to the next query", "-- name: A :one\n-- scope-exempt: reason\nSELECT * FROM classes WHERE id = @id;\n\n-- name: B :one\nSELECT * FROM audit_log WHERE id = @id;", 1},
	}
	for _, c := range cases {
		if got := checkScope("sample.sql", c.sql, scoped); len(got) != c.bad {
			t.Errorf("%s: %d findings %v, want %d", c.name, len(got), got, c.bad)
		}
	}
}
