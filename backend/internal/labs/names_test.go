package labs_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
)

// The lab grid's students in the viewer's language (docs/plans/NAMES.md
// decisions 5 and 6): the Arabic name or the Latin fallback, in the order of
// the shown name.
func TestLabGridNamesByLocale(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, _, _, _ := f.class(t, "LBNAMEAA")
	base := "/app/classes/" + class.String() + "/labs"
	rec := f.do("POST", base, `{"title":"Noms","kind":"normal","session_id":null}`, w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	one := base + "/" + lab(t, rec).ID.String()
	students := []struct{ latin, arabic string }{{"Zineb Lab", "زينب"}, {"Amine Lab", "أمين"}, {"Karim Lab", ""}, {"bachir Lab", "بشير"}}
	var fr, ar []string
	for _, s := range students {
		_, m := f.liveMember(t, class, nil)
		f.exec(t, `UPDATE accounts SET display_name = $2, display_name_ar = nullif($3, '') WHERE id = (SELECT account_id FROM class_members WHERE id = $1)`, m, s.latin, s.arabic)
		fr, ar = append(fr, s.latin), append(ar, s.latin)
		if s.arabic != "" {
			ar[len(ar)-1] = s.arabic
		}
	}
	for _, x := range []struct {
		locale string
		want   []string
	}{{"fr", authztest.ByShownName(t, f.owner, fr)}, {"ar", authztest.ByShownName(t, f.owner, ar)}} {
		rec := authztest.RequestIn(f.h, x.locale, "GET", one+"/submissions", "", w.ProfA)
		var g gridList
		if err := json.Unmarshal(rec.Body.Bytes(), &g); rec.Code != http.StatusOK || err != nil {
			t.Fatalf("%s: %d %s", x.locale, rec.Code, rec.Body)
		}
		var got []string
		for _, s := range g.Students {
			got = append(got, s.Name)
		}
		if !slices.Equal(got, x.want) {
			t.Errorf("%s: %q, want %q", x.locale, got, x.want)
		}
	}
}
