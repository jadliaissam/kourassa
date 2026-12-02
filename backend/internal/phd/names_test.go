package phd_test

import (
	"encoding/json"
	"net/http"
	"net/url"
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

// TestPhdLookupBothVersions (N-T03s, docs/plans/NAMES.md decisions 8 and 9):
// the student look-up matches the Arabic name in the French interface and
// the Latin one in the Arabic interface; alt_name is the version not shown.
func TestPhdLookupBothVersions(t *testing.T) {
	f := newFixture(t)
	w := f.world
	id, _ := f.student(t, w.A.Org.ID, "Zineb Both", "active", "")
	authztest.SetArabicName(t, f.owner, id, "زينب بوث")
	f.student(t, w.A.Org.ID, "Karim Both", "active", "")
	type option struct {
		DisplayName string  `json:"display_name"`
		AltName     *string `json:"alt_name"`
	}
	for _, x := range []struct {
		locale, q string
		name      string
		alt       *string
	}{
		{"fr", "زينب", "Zineb Both", ptrStr("زينب بوث")},
		{"ar", "zineb", "زينب بوث", ptrStr("Zineb Both")},
		{"ar", "karim both", "Karim Both", nil},
	} {
		rec := authztest.RequestIn(f.h, x.locale, "GET", "/app/phd/students?q="+url.QueryEscape(x.q), "", w.ProfA)
		var out struct {
			Students []option `json:"students"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); rec.Code != http.StatusOK || err != nil {
			t.Fatalf("%s %q: %d %s", x.locale, x.q, rec.Code, rec.Body)
		}
		if len(out.Students) != 1 || out.Students[0].DisplayName != x.name ||
			(out.Students[0].AltName == nil) != (x.alt == nil) || (x.alt != nil && *out.Students[0].AltName != *x.alt) {
			t.Errorf("%s %q: %+v", x.locale, x.q, out.Students)
		}
	}
}

func ptrStr(s string) *string { return &s }
