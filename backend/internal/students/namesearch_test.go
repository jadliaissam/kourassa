package students_test

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/students"
)

// TestListQBothNameVersions (N-T03s, docs/plans/NAMES.md decision 8): the
// list's q filter matches the version not shown too: an Arabic query in the
// French interface, a Latin one in the Arabic interface.
func TestListQBothNameVersions(t *testing.T) {
	f := newFixture(t)
	class := f.class(t)
	amina := f.member(t, class, "Amina Berrada", "active")
	f.exec(t, `UPDATE accounts SET display_name_ar = 'أمينة برادة' WHERE id = $1`, f.accountOf(t, amina))
	f.member(t, class, "Karim Tazi", "active")
	for _, tc := range []struct{ locale, q, name string }{
		{"fr", "برادة", "Amina Berrada"},
		{"fr", "berrada", "Amina Berrada"},
		{"ar", "berrada", "أمينة برادة"},
		{"ar", "أمينة", "أمينة برادة"},
	} {
		rec := authztest.RequestIn(f.h, tc.locale, "GET", fmt.Sprintf("/app/classes/%v/students?q=%s", class, url.QueryEscape(tc.q)), "", f.world.ProfA)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %q: %d %s", tc.locale, tc.q, rec.Code, rec.Body)
		}
		l := decode[students.List](t, rec)
		if l.Total != 1 || len(l.Students) != 1 || l.Students[0].ID != amina || l.Students[0].DisplayName != tc.name {
			t.Errorf("%s %q: %+v", tc.locale, tc.q, l.Students)
		}
	}
}
