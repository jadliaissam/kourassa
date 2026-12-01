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

// TestArabicNameSearchMigration (N-T03s, migration 00159): app_fold folds
// the Arabic letter variants one character to one, app_alt_name is the
// version app_name does not show, and app_find_colleague shows the name in
// the transaction's language. Down restores the earlier bodies and drops
// app_alt_name; up again restores 00159.
func TestArabicNameSearchMigration(t *testing.T) {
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

	a := testdb.NewTenant(t, pool, "nsearch-a")
	b := testdb.NewTenant(t, pool, "nsearch-b")
	if _, err := pool.Exec(ctx, `UPDATE accounts SET display_name_ar = 'أستاذ ب' WHERE id = $1`, b.Professor.ID); err != nil {
		t.Fatal(err)
	}
	// a and b share an org, so b is a's colleague.
	if _, err := pool.Exec(ctx, `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, a.Org.ID, b.Professor.ID); err != nil {
		t.Fatal(err)
	}

	fold := func(s string) string {
		t.Helper()
		var out string
		if err := pool.QueryRow(ctx, `SELECT app_fold($1)`, s).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	colleague := func(locale string) string {
		t.Helper()
		var name string
		s := db.Scope{OrgID: a.Org.ID, AccountID: a.Professor.ID, Role: db.RoleProfessor, Locale: locale}
		if err := db.InTx(ctx, pool, s, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT display_name FROM app_find_colleague($1)`, b.Professor.Email).Scan(&name)
		}); err != nil {
			t.Fatal(err)
		}
		return name
	}
	alt := func(locale string, fr string, ar *string) *string {
		t.Helper()
		var out *string
		s := db.Scope{OrgID: a.Org.ID, AccountID: a.Professor.ID, Role: db.RoleProfessor, Locale: locale}
		if err := db.InTx(ctx, pool, s, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT app_alt_name($1, $2)`, fr, ar).Scan(&out)
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}

	check := func(stage string) {
		t.Helper()
		for in, want := range map[string]string{
			"أحمد": "احمد", "إيمان": "ايمان", "آمنة": "امنه", "ٱلله": "الله",
			"مؤمن": "مومن", "هيئة": "هييه", "مصطفى": "مصطفي", "فاطمة": "فاطمه",
			"عیسی": "عيسي", "کریم": "كريم", "مُحَمَّد": "محمد", "Hélène  Ünal": "helene unal",
		} {
			if got := fold(in); got != want {
				t.Errorf("%s: app_fold(%q) = %q, want %q", stage, in, got, want)
			}
		}
		// One character to one: each variant folds alone to one character.
		for _, c := range []string{"أ", "إ", "آ", "ٱ", "ؤ", "ئ", "ى", "ی", "ک", "ة"} {
			if got := []rune(fold(c)); len(got) != 1 {
				t.Errorf("%s: app_fold(%q) = %q, want one character", stage, c, string(got))
			}
		}
		if got := colleague(db.LocaleAr); got != "أستاذ ب" {
			t.Errorf("%s: colleague in Arabic = %q", stage, got)
		}
		if got := colleague(db.LocaleFr); got != b.Professor.DisplayName {
			t.Errorf("%s: colleague in French = %q", stage, got)
		}
		ar := "سعيد"
		if got := alt(db.LocaleFr, "Said", &ar); got == nil || *got != ar {
			t.Errorf("%s: alt in French = %v, want the Arabic one", stage, got)
		}
		if got := alt(db.LocaleAr, "Said", &ar); got == nil || *got != "Said" {
			t.Errorf("%s: alt in Arabic = %v, want the Latin one", stage, got)
		}
		if got := alt(db.LocaleAr, "Said", nil); got != nil {
			t.Errorf("%s: alt without an Arabic name = %q, want null", stage, *got)
		}
	}
	check("up")

	if _, err := p.DownTo(ctx, 158); err != nil {
		t.Fatalf("down to 158: %v", err)
	}
	if got := fold("أحمد"); got != "أحمد" {
		t.Errorf("down: app_fold(أحمد) = %q, want the letters kept", got)
	}
	if got := fold("مُحَمَّد"); got != "محمد" {
		t.Errorf("down: app_fold(مُحَمَّد) = %q, want marks still dropped", got)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_proc WHERE proname = 'app_alt_name'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("down: app_alt_name count %d, err %v", n, err)
	}
	if got := colleague(db.LocaleAr); got != b.Professor.DisplayName {
		t.Errorf("down: colleague in Arabic = %q, want the Latin name of 00109", got)
	}

	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	check("up again")
}
