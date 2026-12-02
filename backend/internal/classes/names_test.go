package classes_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// The members list shows each name in the viewer's language (docs/plans/
// NAMES.md decisions 5 and 6): the Arabic name in the Arabic interface, the
// Latin one when there is none, sorted by the shown name, a page at a time,
// and a cursor of one language is refused in the other.
func TestMemberNamesByLocale(t *testing.T) {
	f := newFixture(t)
	w := f.world
	c := f.create(t, w.ProfA, body("L3", f.course(t, w.ProfA, "Algo"), f.semA, ""))
	q := dbq.New(f.owner)
	students := []struct{ latin, arabic string }{
		{"Zineb Alaoui", "زينب العلوي"}, {"Amine Berrada", "أمين برادة"}, {"Karim Naciri", ""}, {"bachir Tazi", "بشير التازي"}, {"Omar Idrissi", ""},
	}
	var fr, ar []string
	for i, s := range students {
		acct, err := q.CreateAccount(context.Background(), dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &w.A.Org.ID,
			Email: fmt.Sprintf("names%d@test", i), DisplayName: s.latin})
		if err != nil {
			t.Fatal(err)
		}
		f.member(t, w.A.Org.ID, c.ID, acct.ID)
		fr, ar = append(fr, s.latin), append(ar, s.latin)
		if s.arabic != "" {
			authztest.SetArabicName(t, f.owner, acct.ID, s.arabic)
			ar[i] = s.arabic
		}
	}
	base := "/app/classes/" + c.ID.String() + "/members"
	// All pages of the list in locale, one member a page.
	pages := func(locale string) ([]string, string) {
		t.Helper()
		var got []string
		cursor, first := "", ""
		for range len(students) + 1 {
			rec := authztest.RequestIn(f.h, locale, "GET", base+"?limit=1&cursor="+cursor, "", w.ProfA)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s page: %d %s", locale, rec.Code, rec.Body)
			}
			p := decode[memberPage](t, rec)
			for _, m := range p.Members {
				got = append(got, m.DisplayName)
			}
			if first == "" {
				first = p.Next
			}
			if cursor = p.Next; cursor == "" {
				break
			}
		}
		return got, first
	}
	gotFr, curFr := pages("fr")
	if want := authztest.ByShownName(t, f.owner, fr); !slices.Equal(gotFr, want) {
		t.Errorf("French viewer: %q, want %q", gotFr, want)
	}
	gotAr, curAr := pages("ar")
	if want := authztest.ByShownName(t, f.owner, ar); !slices.Equal(gotAr, want) {
		t.Errorf("Arabic viewer: %q, want %q (Arabic names, Latin fallback, by shown name)", gotAr, want)
	}
	// A cursor of the other language, or of the format before the locale tag
	// (the first French page's last member, id then lower-cased name).
	first := decode[memberPage](t, authztest.RequestIn(f.h, "fr", "GET", base+"?limit=1", "", w.ProfA)).Members[0]
	untagged := base64.RawURLEncoding.EncodeToString([]byte(first.ID.String() + strings.ToLower(first.DisplayName)))
	for _, x := range []struct{ locale, cursor string }{{"fr", curAr}, {"ar", curFr}, {"fr", untagged}, {"ar", untagged}} {
		rec := authztest.RequestIn(f.h, x.locale, "GET", base+"?limit=1&cursor="+x.cursor, "", w.ProfA)
		if rec.Code != http.StatusBadRequest || errCode(rec) != "bad_cursor" {
			t.Errorf("%s with cursor %q: %d %s, want 400 bad_cursor", x.locale, x.cursor, rec.Code, rec.Body)
		}
	}
	// Without the cookie, the account's saved language decides.
	if _, err := f.owner.Exec(context.Background(), `UPDATE accounts SET locale = 'ar' WHERE id = $1`, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range decode[memberPage](t, f.do("GET", base, "", w.ProfA)).Members {
		got = append(got, m.DisplayName)
	}
	if !slices.Equal(got, gotAr) {
		t.Errorf("account locale ar: %q, want %q", got, gotAr)
	}
}
