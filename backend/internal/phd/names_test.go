package phd_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
)

// The PhD student look-up in the viewer's language (docs/plans/NAMES.md
// decisions 5 and 6): French on the Latin name's index order, Arabic on the
// Arabic name or the Latin fallback (SearchOrgActiveStudentsForPhdAr, 00158).
func TestPhdStudentLookupNamesByLocale(t *testing.T) {
	f := newFixture(t)
	w := f.world
	var fr, ar []string
	for _, s := range []struct{ latin, arabic string }{{"Zineb Look", "زينب"}, {"Amine Look", "أمين"}, {"Karim Look", ""}, {"bachir Look", "بشير"}} {
		id, _ := f.student(t, w.A.Org.ID, s.latin, "active", "")
		fr, ar = append(fr, s.latin), append(ar, s.latin)
		if s.arabic != "" {
			authztest.SetArabicName(t, f.owner, id, s.arabic)
			ar[len(ar)-1] = s.arabic
		}
	}
	for _, x := range []struct {
		locale string
		want   []string
	}{{"fr", authztest.ByShownName(t, f.owner, fr)}, {"ar", authztest.ByShownName(t, f.owner, ar)}} {
		rec := authztest.RequestIn(f.h, x.locale, "GET", "/app/phd/students?q=look", "", w.ProfA)
		var out struct {
			Students []struct {
				DisplayName string `json:"display_name"`
			} `json:"students"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); rec.Code != http.StatusOK || err != nil {
			t.Fatalf("%s: %d %s", x.locale, rec.Code, rec.Body)
		}
		var got []string
		for _, s := range out.Students {
			got = append(got, s.DisplayName)
		}
		if !slices.Equal(got, x.want) {
			t.Errorf("%s: %q, want %q", x.locale, got, x.want)
		}
	}
}
