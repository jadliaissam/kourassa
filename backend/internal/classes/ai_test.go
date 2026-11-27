package classes_test

import (
	"net/http"
	"strings"
	"testing"
)

// TestClassAISettings (M9-T07): a class starts with French comments; the
// owner sets the language, an unchanged save writes nothing, a change is
// audited with the new language only. The students' AI notice is gone
// (AI-T01s): no ai_notice_enabled on the class, no ai_notice on the
// student's class view, and a body that still sends it is 400 bad_request.
// Another professor 404, a student 403, impersonation 403, a read-only class
// 409.
func TestClassAISettings(t *testing.T) {
	f := newFixture(t)
	w := f.world
	c := f.create(t, w.ProfA, body("L3", f.course(t, w.ProfA, "Algo"), f.semA, ""))
	path := "/app/classes/" + c.ID.String()
	ep := path + "/ai-settings"
	if c.AILanguage != "fr" {
		t.Fatalf("default language: %q", c.AILanguage)
	}
	if !c.NotifyOnRelease { // UX6-T01s: the release bell is on by default; the class read carries the switch
		t.Error("notify_on_release is off by default")
	}
	f.member(t, w.A.Org.ID, c.ID, w.StudentA.ID)
	if rec := f.do("GET", "/app/me/classes/"+c.ID.String(), "", w.StudentAC); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "ai_notice") {
		t.Errorf("student view: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", path, "", w.ProfA); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "ai_notice") {
		t.Errorf("class read: %d %s", rec.Code, rec.Body)
	}

	rec := f.do("PUT", ep, `{"ai_language":"ar"}`, w.ProfA)
	if got := decode[one](t, rec).Class; rec.Code != http.StatusOK || got.AILanguage != "ar" || got.Title != "L3" || strings.Contains(rec.Body.String(), "ai_notice") {
		t.Fatalf("language: %d %s", rec.Code, rec.Body)
	}
	if got := decode[one](t, f.do("GET", path, "", w.ProfA)).Class; got.AILanguage != "ar" {
		t.Errorf("get: %+v", got)
	}
	// Unchanged: nothing written.
	if rec := f.do("PUT", ep, `{"ai_language":"ar"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("unchanged: %d", rec.Code)
	}
	if rec := f.do("PUT", ep, `{"ai_language":"en"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("en: %d", rec.Code)
	}
	got := f.audits(t, "class.ai_settings_changed")
	if len(got) != 2 || got[0] != `{"ai_language": "ar"}` || got[1] != `{"ai_language": "en"}` {
		t.Errorf("audits: %v", got)
	}
	for _, b := range []string{`{}`, `{"ai_language":"es"}`, `{"ai_language":null}`, `{"nope":true}`, `[]`} {
		if rec := f.do("PUT", ep, b, w.ProfA); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", b, rec.Code, rec.Body)
		}
	}
	// The removed notice switch, as an open tab from before still sends it.
	for _, b := range []string{`{"ai_notice_enabled":false}`, `{"ai_language":"fr","ai_notice_enabled":true}`} {
		if rec := f.do("PUT", ep, b, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "bad_request" {
			t.Errorf("%s: %d %s", b, rec.Code, rec.Body)
		}
	}
	if rec := f.do("PUT", ep, `{"ai_language":"es"}`, w.ProfA); errCode(rec) != "invalid_ai_language" {
		t.Errorf("code: %s", rec.Body)
	}
	// The class settings route does not take them.
	if rec := f.do("PUT", path, `{"ai_language":"en"}`, w.ProfA); rec.Code != http.StatusBadRequest {
		t.Errorf("through the settings: %d %s", rec.Code, rec.Body)
	}

	if rec := f.do("PUT", ep, `{"ai_language":"en"}`, w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("other org: %d", rec.Code)
	}
	if rec := f.do("PUT", ep, `{"ai_language":"en"}`, w.StudentAC); rec.Code != http.StatusForbidden {
		t.Errorf("student: %d", rec.Code)
	}
	w.EnsureImpersonation(t)
	if rec := f.do("PUT", ep, `{"ai_language":"en"}`, w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != "read_only_impersonation" {
		t.Errorf("impersonation: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", path+"/archive", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("archive: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", ep, `{"ai_language":"en"}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived: %d %s", rec.Code, rec.Body)
	}
	if got := f.audits(t, "class.ai_settings_changed"); len(got) != 2 {
		t.Errorf("refusals audited: %v", got)
	}
}
