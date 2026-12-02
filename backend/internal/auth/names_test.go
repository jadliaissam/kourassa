package auth_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
)

// The join page names the class's teacher in the visitor's language
// (docs/plans/NAMES.md decision 5, app_class_by_join_code in 00158): the
// Arabic name for an Arabic visitor, the Latin one otherwise.
func TestJoinLookupProfessorNameByLocale(t *testing.T) {
	f := newStudentFixture(t)
	prof := f.world.A.Professor
	authztest.SetArabicName(t, f.owner, prof.ID, "سعيد بنعلي")
	for _, x := range []struct{ locale, want string }{{"fr", prof.DisplayName}, {"ar", "سعيد بنعلي"}} {
		rec := f.req(&http.Cookie{Name: "kourassa-locale", Value: x.locale}, "POST", "/public/classes/lookup", `{"code":"`+f.codeA+`"}`)
		var got struct {
			Class struct {
				ProfessorName string `json:"professor_name"`
			} `json:"class"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); rec.Code != http.StatusOK || err != nil || got.Class.ProfessorName != x.want {
			t.Errorf("%s: %d %s, want professor_name %q", x.locale, rec.Code, rec.Body, x.want)
		}
	}
}
