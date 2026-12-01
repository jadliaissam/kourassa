package materials_test

import (
	"net/http"
	"slices"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/materials"
)

// The not-finished students in the viewer's language (docs/plans/NAMES.md
// decisions 5 and 6): Arabic names or the Latin fallback, by shown name,
// paged, and another language's cursor refused.
func TestNotFinishedNamesByLocale(t *testing.T) {
	s := newSupports(t)
	f := s.f
	arabic := map[int]string{1: "يوسف", 3: "أحمد", 4: "سارة"}
	var fr, ar []string
	for i, acc := range s.students {
		latin := []string{"S1", "S2", "S3", "S4", "S5"}[i]
		fr, ar = append(fr, latin), append(ar, latin)
		if a, ok := arabic[i]; ok {
			authztest.SetArabicName(t, f.owner, acc, a)
			ar[i] = a
		}
	}
	type page struct {
		Count    int `json:"count"`
		Students []materials.NotFinishedStudent
		Next     string `json:"next"`
	}
	pages := func(locale string) ([]string, string) {
		t.Helper()
		var got []string
		cursor, first := "", ""
		for range len(s.students) + 1 {
			rec := authztest.RequestIn(f.h, locale, "GET", s.base+"/not-finished?limit=2&cursor="+cursor, "", f.w.ProfA)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s: %d %s", locale, rec.Code, rec.Body)
			}
			p := decode[page](t, rec)
			for _, x := range p.Students {
				got = append(got, x.DisplayName)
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
		t.Errorf("Arabic viewer: %q, want %q", gotAr, want)
	}
	for _, x := range []struct{ locale, cursor string }{{"fr", curAr}, {"ar", curFr}} {
		rec := authztest.RequestIn(f.h, x.locale, "GET", s.base+"/not-finished?limit=2&cursor="+x.cursor, "", f.w.ProfA)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s with the other language's cursor: %d %s, want 400", x.locale, rec.Code, rec.Body)
		}
	}
}
