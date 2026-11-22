package classes_test

import (
	"net/http"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
)

// TestClassAISettings (M9-T07): a class starts with French comments and the
// students' AI notice on; the owner sets either (a partial body keeps the
// other), an unchanged save writes nothing, a change is audited with the
// changed values only; the student's class view carries the notice; another
// professor 404, a student 403, impersonation 403, a read-only class 409.
func TestClassAISettings(t *testing.T) {
	f := newFixture(t)
	w := f.world
	c := f.create(t, w.ProfA, body("L3", f.course(t, w.ProfA, "Algo"), f.semA, ""))
	path := "/app/classes/" + c.ID.String()
	ep := path + "/ai-settings"
	if c.AILanguage != "fr" || !c.AINoticeEnabled {
		t.Fatalf("defaults: %q %v", c.AILanguage, c.AINoticeEnabled)
	}
	if !c.NotifyOnRelease { // UX6-T01s: the release bell is on by default; the class read carries the switch
		t.Error("notify_on_release is off by default")
	}
	f.member(t, w.A.Org.ID, c.ID, w.StudentA.ID)
	mine := func() classes.MyClass {
		t.Helper()
		rec := f.do("GET", "/app/me/classes/"+c.ID.String(), "", w.StudentAC)
		if rec.Code != http.StatusOK {
			t.Fatalf("student view: %d %s", rec.Code, rec.Body)
		}
		return decode[struct{ Class classes.MyClass }](t, rec).Class
	}
	if !mine().AINotice {
		t.Error("the notice is on by default for the students")
	}

	rec := f.do("PUT", ep, `{"ai_language":"ar"}`, w.ProfA)
	if got := decode[one](t, rec).Class; rec.Code != http.StatusOK || got.AILanguage != "ar" || !got.AINoticeEnabled || got.Title != "L3" {
		t.Fatalf("language: %d %s", rec.Code, rec.Body)
	}
	rec = f.do("PUT", ep, `{"ai_notice_enabled":false}`, w.ProfA)
	if got := decode[one](t, rec).Class; got.AILanguage != "ar" || got.AINoticeEnabled {
		t.Fatalf("notice off: %+v", got)
	}
	if mine().AINotice {
		t.Error("the notice is off for the students")
	}
	if rec := f.do("PUT", ep, `{"ai_notice_enabled":true}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("notice on again: %d", rec.Code)
	}
	// AI not set up on the server (no AI_KEYRING): no notice, whatever the switch.
	mux := http.NewServeMux()
	classes.New(f.api).Routes(authz.NewRegistry(mux, f.authn))
	rec = authztest.Request(mux, "GET", "/app/me/classes/"+c.ID.String(), "", w.StudentAC)
	if rec.Code != http.StatusOK || decode[struct{ Class classes.MyClass }](t, rec).Class.AINotice {
		t.Errorf("AI off: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", ep, `{"ai_notice_enabled":false}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("notice off again: %d", rec.Code)
	}
	if got := decode[one](t, f.do("GET", path, "", w.ProfA)).Class; got.AILanguage != "ar" || got.AINoticeEnabled {
		t.Errorf("get: %+v", got)
	}
	// Unchanged: nothing written.
	if rec := f.do("PUT", ep, `{"ai_language":"ar","ai_notice_enabled":false}`, w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("unchanged: %d", rec.Code)
	}
	got := f.audits(t, "class.ai_settings_changed")
	if len(got) != 4 || got[0] != `{"ai_language": "ar"}` || got[1] != `{"ai_notice_enabled": false}` || got[2] != `{"ai_notice_enabled": true}` {
		t.Errorf("audits: %v", got)
	}
	for _, b := range []string{`{}`, `{"ai_language":"es"}`, `{"ai_language":null}`, `{"ai_notice_enabled":"yes"}`, `{"ai_notice_enabled":null}`, `{"ai_language":"en","ai_notice_enabled":null}`, `{"nope":true}`, `[]`} {
		if rec := f.do("PUT", ep, b, w.ProfA); rec.Code != http.StatusBadRequest {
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
	if got := f.audits(t, "class.ai_settings_changed"); len(got) != 4 {
		t.Errorf("refusals audited: %v", got)
	}
}
