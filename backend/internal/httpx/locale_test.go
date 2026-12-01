package httpx_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// The request's locale, in the order of docs/plans/NAMES.md decision 5.
func TestRequestLocale(t *testing.T) {
	cases := []struct {
		name, query, cookie, account, accept, want string
	}{
		{"lang wins over all", "lang=ar", "fr", "fr", "fr", "ar"},
		{"lang fr over an ar cookie", "lang=fr", "ar", "ar", "ar", "fr"},
		{"unknown lang falls to the cookie", "lang=en", "ar", "fr", "fr", "ar"},
		{"cookie over the account", "", "ar", "fr", "fr", "ar"},
		{"invalid cookie falls to the account", "", "en", "ar", "fr", "ar"},
		{"account over Accept-Language", "", "", "ar", "fr-FR", "ar"},
		{"Accept-Language ar-MA", "", "", "", "ar-MA,fr;q=0.8", "ar"},
		{"Accept-Language weights", "", "", "", "en;q=1, fr;q=0.4, ar;q=0.9", "ar"},
		{"Accept-Language ties in order", "", "", "", "fr, ar", "fr"},
		{"Accept-Language q=0 refuses", "", "", "", "ar;q=0, en", "fr"},
		{"Accept-Language without fr or ar", "", "", "", "en-US,de", "fr"},
		{"none", "", "", "", "", "fr"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/x?"+c.query, nil)
			if c.cookie != "" {
				r.AddCookie(&http.Cookie{Name: httpx.LocaleCookie, Value: c.cookie})
			}
			if c.accept != "" {
				r.Header.Set("Accept-Language", c.accept)
			}
			if got := httpx.RequestLocale(r, c.account); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// A name cursor reads back in its own locale only.
func TestNameCursor(t *testing.T) {
	id := uuid.New()
	c := httpx.NameCursor("ar", id, "سارة")
	gotID, gotName, err := httpx.ParseNameCursor(c, "ar")
	if err != nil || *gotID != id || *gotName != "سارة" {
		t.Fatalf("round trip: %v %v %v", gotID, gotName, err)
	}
	for _, bad := range []struct{ c, locale string }{{c, "fr"}, {"%%", "ar"}, {"AAAA", "ar"}, {httpx.NameCursor("fr", id, "x"), "ar"}} {
		_, _, err := httpx.ParseNameCursor(bad.c, bad.locale)
		var he *httpx.Error
		if e, ok := err.(*httpx.Error); ok {
			he = e
		}
		if he == nil || he.Status != http.StatusBadRequest || he.Code != "bad_cursor" {
			t.Errorf("%q in %s: %v, want 400 bad_cursor", bad.c, bad.locale, err)
		}
	}
}
