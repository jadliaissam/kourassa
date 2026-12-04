package db_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// TestAIPageGenerationsMigration (AI-T02s, migration 00167): down to 00166
// drops the page generations' table and function and keeps a page request
// (as a section generation, so its tokens still count); up again brings
// them back and takes the page kind.
func TestAIPageGenerationsMigration(t *testing.T) {
	ctx := context.Background()
	url := testdb.URL(t)
	pool := testdb.Pool(t, url)
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB := stdlib.OpenDB(*cfg)
	defer sqlDB.Close()
	p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, db.Migrations())
	if err != nil {
		t.Fatal(err)
	}
	tn := testdb.NewTenant(t, pool, "pagegen")
	req := db.NewID()
	if _, err := pool.Exec(ctx, `INSERT INTO ai_requests (id, owner_id, kind, key_source, key_id, provider, model, tokens_in)
		VALUES ($1, $2, 'page', 'professor', $1, 'openai', 'm', 42)`, req, tn.Professor.ID); err != nil {
		t.Fatal(err)
	}
	count := func(sql string) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, sql).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	const objects = `SELECT (SELECT count(*) FROM pg_class WHERE relname = 'ai_page_generations')
		+ (SELECT count(*) FROM pg_proc WHERE proname = 'app_purge_ai_page_generations')`

	if _, err := p.DownTo(ctx, 166); err != nil {
		t.Fatalf("down to 166: %v", err)
	}
	if n := count(objects); n != 0 {
		t.Fatalf("%d of 00167's objects left after down", n)
	}
	var kind string
	var tokens int
	if err := pool.QueryRow(ctx, `SELECT kind, tokens_in FROM ai_requests WHERE id = $1`, req).Scan(&kind, &tokens); err != nil || kind != "section" || tokens != 42 {
		t.Fatalf("page request after down: %q %d %v", kind, tokens, err)
	}

	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	if n := count(objects); n != 2 {
		t.Fatalf("%d of 00167's 2 objects after up", n)
	}
	if _, err := pool.Exec(ctx, `UPDATE ai_requests SET kind = 'page' WHERE id = $1`, req); err != nil {
		t.Fatalf("page kind after up: %v", err)
	}
}
