package authz_test

import (
	"net/http"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// Every route gets the request's locale (docs/plans/NAMES.md decision 5): a
// public one without an account, a signed-in one with the account's saved
// language between the cookie and Accept-Language; the actor's scope
// carries it.
func TestRouteLocale(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	echo := func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		_, err := w.Write([]byte(db.LocaleFrom(r.Context()) + "/" + a.Scope().Locale))
		return err
	}
	reg.Handle("GET /public/locale", authz.Public, echo)
	reg.Handle("GET /app/locale", authz.Self, echo)
	w := authztest.NewWorld(t, svc, owner)
	if _, err := owner.Exec(t.Context(), `UPDATE accounts SET locale = 'ar' WHERE id = $1`, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, path, cookie, accept, want string
		c                                *http.Cookie
	}{
		{"public, none", "/public/locale", "", "", "fr/", nil},
		{"public, Accept-Language", "/public/locale", "", "ar-MA", "ar/", nil},
		{"public, cookie", "/public/locale", "ar", "", "ar/", nil},
		{"public, lang", "/public/locale?lang=ar", "fr", "", "ar/", nil},
		{"signed in, the account's language", "/app/locale", "", "fr", "ar/ar", w.ProfA},
		{"signed in, cookie over the account", "/app/locale", "fr", "", "fr/fr", w.ProfA},
		{"signed in, Accept-Language after the account", "/app/locale", "", "ar", "fr/fr", w.ProfB},
	}
	for _, c := range cases {
		var headers []string
		if c.accept != "" {
			headers = []string{"Accept-Language", c.accept}
		}
		rec := authztest.Request(mux, "GET", c.path, "", c.c, headers...)
		if c.cookie != "" {
			rec = authztest.RequestIn(mux, c.cookie, "GET", c.path, "", c.c)
		}
		if rec.Code != http.StatusOK || rec.Body.String() != c.want {
			t.Errorf("%s: %d %q, want %q", c.name, rec.Code, rec.Body, c.want)
		}
	}
}
