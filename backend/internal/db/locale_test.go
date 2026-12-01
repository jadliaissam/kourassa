package db_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// InTx sets app.locale (docs/plans/NAMES.md decision 5): the scope's, else the
// request's from the context, else fr; app_name shows the Arabic name in ar
// only, the Latin one when there is no Arabic name.
func TestInTxLocale(t *testing.T) {
	pool := testdb.Pool(t, testdb.URL(t))
	ar := db.WithLocale(context.Background(), "ar")
	cases := []struct {
		name  string
		ctx   context.Context
		scope db.Scope
		want  string
	}{
		{"none", context.Background(), db.Scope{}, "fr"},
		{"scope ar", context.Background(), db.Scope{Locale: "ar"}, "ar"},
		{"scope unknown", context.Background(), db.Scope{Locale: "en"}, "fr"},
		{"context ar", ar, db.Scope{}, "ar"},
		{"scope over context", ar, db.Scope{Locale: "fr"}, "fr"},
		{"context unknown", db.WithLocale(context.Background(), "de"), db.Scope{}, "fr"},
	}
	for _, c := range cases {
		var got, withAr, withoutAr string
		err := db.InTx(c.ctx, pool, c.scope, func(tx pgx.Tx) error {
			return tx.QueryRow(c.ctx, `SELECT current_setting('app.locale'), app_name('Sara', 'سارة'), app_name('Omar', NULL)`).Scan(&got, &withAr, &withoutAr)
		})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		wantName := map[string]string{"fr": "Sara", "ar": "سارة"}[c.want]
		if got != c.want || withAr != wantName || withoutAr != "Omar" {
			t.Errorf("%s: app.locale %q, names %q %q; want %q %q Omar", c.name, got, withAr, withoutAr, c.want, wantName)
		}
	}
	if db.LocaleFrom(context.Background()) != "fr" || db.LocaleFrom(ar) != "ar" {
		t.Error("LocaleFrom")
	}
}
