package surveys_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/surveys"
)

// SG-T02h: distinct tokens that find no live link are counted per client IP; past
// the budget every public survey request from that IP is refused with the
// same 429, a live token included, so the refusal tells nothing about which
// tokens exist. The refusal comes before any database work.
func TestPublicSurveyUnknownTokenBudget(t *testing.T) {
	f := newFixture(t, surveys.Config{ReadPerIPMin: 1000, SubmitPerIPMin: 1000, MissPerIPMin: 3})
	f.publicSurveys(t, true)
	base, sv := f.newGlobal(t, "Recherche")
	survey(t, f.do("PUT", base+"/access", `{"access":"public","public_cap":10}`, f.w.ProfA), http.StatusOK)
	f.open(t, base)
	// The same dead token again and again (a respondent reloading a closed
	// survey) spends one unit only.
	for range 10 {
		want(t, f.do("GET", "/public/surveys/"+strings.Repeat("a", 40), "", nil), http.StatusNotFound, "not_found")
	}
	for i := 1; i < 3; i++ {
		want(t, f.do("GET", "/public/surveys/"+strings.Repeat(string(rune('a'+i)), 40), "", nil), http.StatusNotFound, "not_found")
	}
	before := f.queries.Count()
	for _, path := range []string{"/public/surveys/" + strings.Repeat("z", 40), "/public/surveys/" + sv.PublicLink.Token} {
		rec := f.do("GET", path, "", nil)
		want(t, rec, http.StatusTooManyRequests, "rate_limited")
		if rec.Header().Get("Retry-After") == "" {
			t.Error("429 without Retry-After")
		}
	}
	want(t, f.do("POST", "/public/surveys/"+sv.PublicLink.Token+"/responses", `{"answers":{}}`, nil), http.StatusTooManyRequests, "rate_limited")
	if n := f.queries.Count() - before; n != 0 {
		t.Errorf("%d queries for refused requests, want none", n)
	}
}

// A global survey's link has its own, tighter, per-link submit ceiling.
func TestGlobalSurveyPerLinkSubmitCeiling(t *testing.T) {
	f := newFixture(t, surveys.Config{ReadPerIPMin: 1000, SubmitPerIPMin: 1000, SubmitGlobalPerLinkMin: 1})
	f.publicSurveys(t, true)
	base, sv := f.newGlobal(t, "Recherche")
	survey(t, f.do("PUT", base+"/access", `{"access":"public","public_cap":10}`, f.w.ProfA), http.StatusOK)
	f.open(t, base)
	token := sv.PublicLink.Token
	f.answer(t, token, `{"name":"Un","age":30}`)
	ps, dev := f.publicForm(t, token, nil)
	f.later()
	rec := f.publicSubmit(token, ps, `{"name":"Deux","age":31}`, dev, "")
	want(t, rec, http.StatusTooManyRequests, "rate_limited")
	if rec.Header().Get("Retry-After") == "" {
		t.Error("429 without Retry-After")
	}
}
