package db_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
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
	sqlLineComment  = regexp.MustCompile(`--[^\n]*`)
	sqlBlockComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	exemptMark      = regexp.MustCompile(`(?m)^--\s*scope-exempt:(.*)$`)
	queryHeader     = regexp.MustCompile(`(?m)^--\s*name:\s*(\w+)`)
	// A FROM list (comma separated), and the other places a table is named.
	fromList  = regexp.MustCompile(`(?is)\bfrom\b(.*?)(?:\bwhere\b|\bgroup\b|\border\b|\blimit\b|\bjoin\b|\bunion\b|\breturning\b|\bon\b|;|\)|$)`)
	tableName = regexp.MustCompile(`(?i)^\s*(?:only\s+)?(?:[a-z_][a-z0-9_]*\.)?([a-z_][a-z0-9_]*)`)
	tableKw   = regexp.MustCompile(`(?i)\b(?:join|into|update|using)\s+(?:only\s+)?(?:[a-z_][a-z0-9_]*\.)?([a-z_][a-z0-9_]*)`)
)

// scopeColumn maps each RLS table to the column its queries must mention.
type scopeColumn map[string]string

// touchedTables lists the tables of a (comment-free, unquoted) query body.
func touchedTables(body string) []string {
	var out []string
	for _, m := range fromList.FindAllStringSubmatch(body, -1) {
		for part := range strings.SplitSeq(m[1], ",") {
			if t := tableName.FindStringSubmatch(part); t != nil {
				out = append(out, strings.ToLower(t[1]))
			}
		}
	}
	for _, m := range tableKw.FindAllStringSubmatch(body, -1) {
		out = append(out, strings.ToLower(m[1]))
	}
	return out
}

// scopeUses counts the places in body where col scopes a row: compared in a
// predicate (col =, <>, IN, IS, = ANY) or listed as an INSERT column. A mention
// in a select list or RETURNING clause does not count.
func scopeUses(body, col string) int {
	pred := regexp.MustCompile(`(?i)\b` + col + `\b\s*(?:=|<>|!=|\bin\b|\bis\b)`)
	insert := regexp.MustCompile(`(?is)\binsert\s+into\s+[\w.]+\s*\([^)]*\b` + col + `\b`)
	return len(pred.FindAllString(body, -1)) + len(insert.FindAllString(body, -1))
}

// checkScope returns one message per query in src (the text of a queries
// file) that touches a scoped table without its scope column or an exemption.
// A query that touches several scoped tables needs the column at least once
// per table (it cannot tell which alias each use belongs to).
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
		body := sqlBlockComment.ReplaceAllString(block, " ")
		body = strings.ReplaceAll(sqlLineComment.ReplaceAllString(body, ""), `"`, "")
		byCol := map[string][]string{}
		seen := map[string]bool{}
		for _, table := range touchedTables(body) {
			if col, ok := scoped[table]; ok && !seen[table] {
				seen[table] = true
				byCol[col] = append(byCol[col], table)
			}
		}
		for col, tables := range byCol {
			if scopeUses(body, col) < len(tables) {
				out = append(out, file+": "+name+": touches "+strings.Join(tables, ", ")+" without filtering or setting "+col+
					" (add it, or `-- scope-exempt: <reason>` after the name line)")
			}
		}
	}
	return out
}

// roleOnlyRLSTables have RLS on the role alone: every scope reads every row,
// only the platform admin writes (the MCP providers, their matches and the
// settings, migration 00176). Their queries carry no scope column.
var roleOnlyRLSTables = []string{"mcp_providers", "mcp_provider_matches", "mcp_settings"}

func TestQueriesCarryOrgScope(t *testing.T) {
	pool := testdb.New(t)
	rows, err := pool.Query(ctx, `
		SELECT c.relname,
		       EXISTS (SELECT 1 FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attname = 'org_id' AND NOT a.attisdropped),
		       EXISTS (SELECT 1 FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attname = 'owner_id' AND NOT a.attisdropped),
		       EXISTS (SELECT 1 FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attname = 'account_id' AND NOT a.attisdropped)
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p') AND c.relrowsecurity`)
	if err != nil {
		t.Fatal(err)
	}
	scoped := scopeColumn{}
	for rows.Next() {
		var name string
		var hasOrg, hasOwner, hasAccount bool
		if err := rows.Scan(&name, &hasOrg, &hasOwner, &hasAccount); err != nil {
			t.Fatal(err)
		}
		switch {
		case hasOrg:
			scoped[name] = "org_id"
		case hasOwner:
			scoped[name] = "owner_id"
		case hasAccount:
			// One account's own rows (notification_prefs, M7-T01d1).
			scoped[name] = "account_id"
		case slices.Contains(roleOnlyRLSTables, name):
			// Shared configuration: no rows to scope, only who writes.
		default:
			t.Errorf("%s has RLS but no org_id, owner_id or account_id: the lint cannot scope-check its queries", name)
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
		{"schema-qualified table", "-- name: Q :one\nSELECT * FROM public.classes WHERE id = @id;", 1},
		{"quoted table", "-- name: Q :one\nSELECT * FROM \"classes\" WHERE id = @id;", 1},
		{"second table in a FROM list", "-- name: Q :many\nSELECT * FROM sessions, classes WHERE sessions.id = @id;", 1},
		{"DELETE USING", "-- name: Q :exec\nDELETE FROM sessions USING classes WHERE sessions.id = @id;", 1},
		{"org_id only selected", "-- name: Q :one\nSELECT org_id FROM classes WHERE id = @id;", 1},
		{"org_id only returned", "-- name: Q :one\nUPDATE classes SET title = @t WHERE id = @id RETURNING org_id;", 1},
		{"org_id in a block comment", "-- name: Q :one\n/* org_id */ SELECT * FROM classes WHERE id = @id;", 1},
		{"one org_id for two scoped tables", "-- name: Q :many\nSELECT * FROM classes c JOIN audit_log a ON a.id = c.id WHERE c.org_id = @o;", 1},
		{"org_id for each scoped table", "-- name: Q :many\nSELECT * FROM classes c JOIN audit_log a ON a.id = c.id WHERE c.org_id = @o AND a.org_id = @o;", 0},
		{"org_id = ANY", "-- name: Q :many\nSELECT * FROM classes WHERE org_id IN (@a, @b);", 0},
		{"CTE body is checked", "-- name: Q :many\nWITH x AS (SELECT id FROM classes WHERE id = @id) SELECT * FROM x;", 1},
		{"insert select", "-- name: Q :exec\nINSERT INTO sessions (id) SELECT id FROM classes;", 1},
		{"exemption does not leak to the next query", "-- name: A :one\n-- scope-exempt: reason\nSELECT * FROM classes WHERE id = @id;\n\n-- name: B :one\nSELECT * FROM audit_log WHERE id = @id;", 1},
	}
	for _, c := range cases {
		if got := checkScope("sample.sql", c.sql, scoped); len(got) != c.bad {
			t.Errorf("%s: %d findings %v, want %d", c.name, len(got), got, c.bad)
		}
	}
}
