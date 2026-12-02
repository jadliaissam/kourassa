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

// TestAIPromptsMigration (M9-T09s, migration 00161): down to 00160 drops the
// prompts' tables and columns and keeps a section request (as a generation,
// so its tokens still count); up again brings them back.
func TestAIPromptsMigration(t *testing.T) {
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
	tn := testdb.NewTenant(t, pool, "prompts")
	req := db.NewID()
	if _, err := pool.Exec(ctx, `INSERT INTO professor_ai_settings (owner_id, prompt) VALUES ($1, 'p')`, tn.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO ai_requests (id, owner_id, kind, key_source, key_id, provider, model, tokens_in)
		VALUES ($1, $2, 'section', 'professor', $1, 'openai', 'm', 42)`, req, tn.Professor.ID); err != nil {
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
	const objects = `SELECT (SELECT count(*) FROM pg_class WHERE relname IN ('professor_ai_settings', 'class_ai_prompts', 'course_section_ai_prompts', 'ai_section_drafts'))
		+ (SELECT count(*) FROM information_schema.columns WHERE (table_name, column_name) = ('ai_generations', 'class_id'))
		+ (SELECT count(*) FROM pg_proc WHERE proname = 'app_purge_ai_section_drafts')`

	if _, err := p.DownTo(ctx, 160); err != nil {
		t.Fatalf("down to 160: %v", err)
	}
	if n := count(objects); n != 0 {
		t.Fatalf("%d of 00161's objects left after down", n)
	}
	var kind string
	var tokens int
	if err := pool.QueryRow(ctx, `SELECT kind, tokens_in FROM ai_requests WHERE id = $1`, req).Scan(&kind, &tokens); err != nil || kind != "generate" || tokens != 42 {
		t.Fatalf("section request after down: %q %d %v", kind, tokens, err)
	}

	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	if n := count(objects); n != 6 {
		t.Fatalf("%d of 00161's 6 objects after up", n)
	}
	if _, err := pool.Exec(ctx, `UPDATE ai_requests SET kind = 'section' WHERE id = $1`, req); err != nil {
		t.Fatalf("section kind after up: %v", err)
	}
}
