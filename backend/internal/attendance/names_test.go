package attendance_test

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
)

// The attendance grid's students in the viewer's language
// (docs/plans/NAMES.md decisions 5 and 6): the Arabic name or the Latin
// fallback, in the order of the shown name.
func TestGridNamesByLocale(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class, _, _ := f.class(t, 0, 0)
	students := []struct{ latin, arabic string }{{"Zineb Grid", "زينب"}, {"Amine Grid", "أمين"}, {"Karim Grid", ""}, {"bachir Grid", "بشير"}}
	var fr, ar []string
	for _, s := range students {
		_, m := f.namedStudent(t, class, uuid.Nil, "active", s.latin)
		fr, ar = append(fr, s.latin), append(ar, s.latin)
		if s.arabic != "" {
			if _, err := f.owner.Exec(context.Background(), `UPDATE accounts SET display_name_ar = $2 WHERE id = (SELECT account_id FROM class_members WHERE id = $1)`, m, s.arabic); err != nil {
				t.Fatal(err)
			}
			ar[len(ar)-1] = s.arabic
		}
	}
	for _, x := range []struct {
		locale string
		want   []string
	}{{"fr", authztest.ByShownName(t, f.owner, fr)}, {"ar", authztest.ByShownName(t, f.owner, ar)}} {
		rec := authztest.RequestIn(f.h, x.locale, "GET", "/app/classes/"+class.String()+"/attendance/grid", "", w.ProfA)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", x.locale, rec.Code, rec.Body)
		}
		var got []string
		for _, r := range decode[gridResp](t, rec).Students {
			got = append(got, r.Name)
		}
		if !slices.Equal(got, x.want) {
			t.Errorf("%s: %q, want %q", x.locale, got, x.want)
		}
	}
}
