package db_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// TestArabicNamesMigration (N-T01s, migration 00157): rolled back to 00156,
// legacy rows are written; migrated again, a name in Arabic letters only is
// copied to display_name_ar (tatweel dropped), any other is not, and the
// "former" accounts get their Arabic name. Then the CHECK, the grant and
// app_name.
func TestArabicNamesMigration(t *testing.T) {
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
	tn := testdb.NewTenant(t, pool, "names")
	if _, err := p.DownTo(ctx, 156); err != nil {
		t.Fatalf("down to 156: %v", err)
	}

	type row struct{ email, kind, name string }
	rows := []row{
		{"ar@x.test", "professor", "سعيد  بنعلي"},
		{"tatweel@x.test", "professor", "محـــمد"},
		{"latin@x.test", "professor", "Amina Benali"},
		{"mixed@x.test", "professor", "Amina أمينة"},
		{"accent@x.test", "professor", "Hélène سعيد"},
		{"digits@x.test", "professor", "123"},
		{"ardigit@x.test", "professor", "محمد 2"},
		{"bidi@x.test", "professor", "\u200fسعيد\u200c بنعلي"},
		{"form@x.test", "professor", "\ufee3\ufea4\ufee4\ufeaa"},
		{"marks@x.test", "professor", "مُحَمَّد"},
		{"former-1@deleted.invalid", "student", "Ancien étudiant #3"},
		{"former-2@deleted.invalid", "student", "Ancien étudiant #12"},
	}
	for _, r := range rows {
		var org any
		if r.kind == "student" {
			org = tn.Org.ID
		}
		if _, err := pool.Exec(ctx, `INSERT INTO accounts (id, kind, org_id, email, display_name) VALUES ($1, $2, $3, $4, $5)`,
			db.NewID(), r.kind, org, r.email, r.name); err != nil {
			t.Fatalf("%s: %v", r.email, err)
		}
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}

	want := map[string]*string{
		"ar@x.test": ptr("سعيد بنعلي"), "tatweel@x.test": ptr("محمد"), "latin@x.test": nil, "mixed@x.test": nil,
		"accent@x.test": nil, "digits@x.test": nil, "ardigit@x.test": nil, "bidi@x.test": ptr("سعيد بنعلي"),
		"form@x.test": nil, "marks@x.test": ptr("مُحَمَّد"),
		"former-1@deleted.invalid": ptr("طالب سابق #3"), "former-2@deleted.invalid": ptr("طالب سابق #12"),
	}
	for email, w := range want {
		var name string
		var ar *string
		if err := pool.QueryRow(ctx, `SELECT display_name, display_name_ar FROM accounts WHERE email = $1`, email).Scan(&name, &ar); err != nil {
			t.Fatal(err)
		}
		if (ar == nil) != (w == nil) || (ar != nil && *ar != *w) {
			t.Errorf("%s: display_name_ar %v, want %v", email, deref(ar), deref(w))
		}
		// The Latin field keeps the old value.
		for _, r := range rows {
			if r.email == email && r.name != name {
				t.Errorf("%s: display_name %q changed", email, name)
			}
		}
	}

	// The CHECK: 1 to 200 characters, an Arabic letter, no ASCII letter.
	for _, v := range []string{"Amina", "", "123", "سعيد Said", strings.Repeat("ب", 201), "\ufee3\ufea4\ufee4\ufeaa"} {
		_, err := pool.Exec(ctx, `UPDATE accounts SET display_name_ar = $1 WHERE email = 'latin@x.test'`, v)
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.Code != "23514" {
			t.Errorf("%q: %v, want a check violation", v, err)
		}
	}
	for _, v := range []string{"سعيد", "مُحَمَّد", strings.Repeat("ب", 200), "طالب سابق #3"} {
		if _, err := pool.Exec(ctx, `UPDATE accounts SET display_name_ar = $1 WHERE email = 'latin@x.test'`, v); err != nil {
			t.Errorf("%q: %v", v, err)
		}
	}

	// The request role may update the column (RLS and the routes decide who).
	var granted bool
	if err := pool.QueryRow(ctx, `SELECT has_column_privilege('kourassa_app', 'accounts', 'display_name_ar', 'UPDATE')`).Scan(&granted); err != nil || !granted {
		t.Errorf("update grant: %v %v", granted, err)
	}

	// app_name: Arabic only in the Arabic locale and when set.
	for _, c := range []struct {
		locale, ar, want string
	}{
		{"ar", "سعيد", "سعيد"}, {"ar", "", "Said"}, {"fr", "سعيد", "Said"}, {"", "سعيد", "Said"}, {"-", "سعيد", "Said"},
	} {
		var got string
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if c.locale != "-" {
				if _, err := tx.Exec(ctx, `SELECT set_config('app.locale', $1, true)`, c.locale); err != nil {
					return err
				}
			}
			return tx.QueryRow(ctx, `SELECT app_name('Said', nullif($1, ''))`, c.ar).Scan(&got)
		})
		if err != nil || got != c.want {
			t.Errorf("locale %q ar %q: %q %v, want %q", c.locale, c.ar, got, err, c.want)
		}
	}
}

func ptr(s string) *string { return &s }

func deref(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}
