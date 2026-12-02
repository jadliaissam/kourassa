package db_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// app.locale is transaction-local: on a pool of one connection, the next
// transaction (and a plain query) does not see the previous one's ar.
func TestInTxLocaleDoesNotCarryOver(t *testing.T) {
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(testdb.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	read := func(s db.Scope) string {
		var got string
		if err := db.InTx(ctx, pool, s, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT current_setting('app.locale') || ':' || app_name('Sara', 'سارة')`).Scan(&got)
		}); err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := read(db.Scope{Locale: "ar"}); got != "ar:سارة" {
		t.Fatalf("ar transaction: %q", got)
	}
	var plain *string
	if err := pool.QueryRow(ctx, `SELECT nullif(current_setting('app.locale', true), '')`).Scan(&plain); err != nil {
		t.Fatal(err)
	}
	if plain != nil {
		t.Errorf("after the transaction, the connection still has app.locale %q", *plain)
	}
	if got := read(db.Scope{}); got != "fr:Sara" {
		t.Errorf("next transaction without a locale: %q, want fr:Sara", got)
	}
}
