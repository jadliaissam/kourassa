package db_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// TestNamePartsMigration (NM-T01s, migration 00170): rolled back to 00169
// the four columns and app_arabic_name_ok are gone and an account keeps its
// full names; migrated again, the account's parts are NULL (no split is
// guessed), and the CHECKs and the grant hold.
func TestNamePartsMigration(t *testing.T) {
	const ar1, ar2 = "سعيد", "بنعلي"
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
	if _, err := p.DownTo(ctx, 169); err != nil {
		t.Fatalf("down to 169: %v", err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'accounts'
		AND column_name IN ('first_name', 'last_name', 'first_name_ar', 'last_name_ar')`).Scan(&n); err != nil || n != 0 {
		t.Errorf("columns after down: %d %v", n, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_proc WHERE proname = 'app_arabic_name_ok'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("function after down: %d %v", n, err)
	}
	email := "parts-" + db.NewID().String() + "@x.test"
	if _, err := pool.Exec(ctx, `INSERT INTO accounts (id, kind, email, display_name, display_name_ar) VALUES (gen_random_uuid(), 'professor', $1, 'Said Benali', $2)`,
		email, ar1+" "+ar2); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	var nulls bool
	if err := pool.QueryRow(ctx, `SELECT first_name IS NULL AND last_name IS NULL AND first_name_ar IS NULL AND last_name_ar IS NULL
		FROM accounts WHERE email = $1`, email).Scan(&nulls); err != nil || !nulls {
		t.Errorf("parts of an existing account: %v %v", nulls, err)
	}

	set := func(f, l, fa, la *string) error {
		_, err := pool.Exec(ctx, `UPDATE accounts SET first_name = $2, last_name = $3, first_name_ar = $4, last_name_ar = $5 WHERE email = $1`,
			email, f, l, fa, la)
		return err
	}
	s := func(v string) *string { return &v }
	for name, c := range map[string]struct {
		f, l, fa, la *string
		ok           bool
	}{
		"all":                {s("Said"), s("Benali"), s(ar1), s(ar2), true},
		"latin only":         {s("Said"), s("Benali"), nil, nil, true},
		"none":               {nil, nil, nil, nil, true},
		"first without last": {s("Said"), nil, nil, nil, false},
		"arabic half":        {s("Said"), s("Benali"), s(ar1), nil, false},
		"empty part":         {s(""), s("Benali"), nil, nil, false},
		"101 code points":    {s(strings.Repeat("a", 101)), s("B"), nil, nil, false},
		"100 code points":    {s(strings.Repeat("a", 100)), s("B"), s(strings.Repeat("ب", 100)), s(ar2), true},
		"arabic latin":       {s("Said"), s("Benali"), s(ar1 + " Said"), s(ar2), false},
		"arabic no letter":   {s("Said"), s("Benali"), s("-"), s(ar2), false},
	} {
		if err := set(c.f, c.l, c.fa, c.la); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}

	for _, col := range []string{"first_name", "last_name", "first_name_ar", "last_name_ar"} {
		var granted bool
		if err := pool.QueryRow(ctx, `SELECT has_column_privilege('kourassa_app', 'accounts', $1, 'UPDATE')`, col).Scan(&granted); err != nil || !granted {
			t.Errorf("update grant on %s: %v %v", col, granted, err)
		}
	}
	// app_arabic_name_ok agrees with the display_name_ar CHECK's script rule.
	for _, v := range []string{ar1, "مُحَمَّد", ar1 + " x", "123", "ـ", "ـ" + ar2} {
		var a, b bool
		if err := pool.QueryRow(ctx, `SELECT app_arabic_name_ok($1),
			$1 ~ '[ؠ-ؿف-يٮ-ٯٱ-ۓەۮ-ۯۺ-ۼۿݐ-ݿࢠ-ࣉ]' AND $1 !~ '[A-Za-z]'`,
			v).Scan(&a, &b); err != nil || a != b {
			t.Errorf("%q: function %v, rule %v, %v", v, a, b, err)
		}
	}
}
