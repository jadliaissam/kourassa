package grading_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
)

// The gradebook's students in the viewer's language (docs/plans/NAMES.md
// decisions 5 and 6): the Arabic name or the Latin fallback, in the order of
// the shown name (the book sorts in Go on lower-cased names).
func TestGradebookNamesByLocale(t *testing.T) {
	f := newBookFixture(t)
	students := []struct{ latin, arabic string }{{"Zineb Book", "زينب"}, {"Amine Book", "أمين"}, {"Karim Book", ""}, {"bachir Book", "بشير"}}
	for _, s := range students {
		m := f.member(t, s.latin, "active")
		if s.arabic != "" {
			f.exec(t, `UPDATE accounts SET display_name_ar = $2 WHERE id = (SELECT account_id FROM class_members WHERE id = $1)`, m, s.arabic)
		}
	}
	for _, locale := range []string{"fr", "ar"} {
		var want []string
		for _, s := range students {
			if locale == "ar" && s.arabic != "" {
				want = append(want, s.arabic)
			} else {
				want = append(want, s.latin)
			}
		}
		slices.SortFunc(want, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
		rec := authztest.RequestIn(f.h, locale, "GET", f.path(), "", f.w.ProfA)
		var v grading.GradebookView
		if err := json.Unmarshal(rec.Body.Bytes(), &v); rec.Code != http.StatusOK || err != nil {
			t.Fatalf("%s: %d %s", locale, rec.Code, rec.Body)
		}
		var got []string
		for _, r := range v.Students {
			got = append(got, r.Name)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", locale, got, want)
		}
	}
}
