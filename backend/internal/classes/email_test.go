package classes_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/classes"
)

// TestClassEmailSettings (M7-T01d4): the class's switches for the emails to
// its students start off, are read with the class (get and list), set by
// the owner only (a partial body keeps the others), an unchanged save
// writes nothing, a change is audited with the categories and on/off only;
// another professor 404, impersonation 403, a read-only class 409, a
// student 403.
func TestClassEmailSettings(t *testing.T) {
	f := newFixture(t)
	w := f.world
	c := f.create(t, w.ProfA, body("L3", f.course(t, w.ProfA, "Algo"), f.semA, ""))
	path := "/app/classes/" + c.ID.String()
	ep := path + "/email-settings"
	if c.Email != (classes.EmailSettings{}) {
		t.Errorf("not off by default: %+v", c.Email)
	}

	rec := f.do("PUT", ep, `{"grades":true,"join_decisions":true}`, w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("set: %d %s", rec.Code, rec.Body)
	}
	want := classes.EmailSettings{Grades: true, JoinDecisions: true}
	if got := decode[one](t, rec).Class; got.Email != want || got.Title != "L3" {
		t.Errorf("set: %+v", got)
	}
	if got := decode[one](t, f.do("GET", path, "", w.ProfA)).Class.Email; got != want {
		t.Errorf("get: %+v", got)
	}
	if got := decode[page](t, f.do("GET", "/app/classes", "", w.ProfA)).Classes; len(got) != 1 || got[0].Email != want {
		t.Errorf("list: %+v", got)
	}
	// A partial body keeps the others; unchanged: nothing written.
	if got := decode[one](t, f.do("PUT", ep, `{"grades":true}`, w.ProfA)).Class.Email; got != want {
		t.Errorf("unchanged: %+v", got)
	}
	rec = f.do("PUT", ep, `{"grades":false,"activity":true}`, w.ProfA)
	want = classes.EmailSettings{Activity: true, JoinDecisions: true}
	if got := decode[one](t, rec).Class.Email; got != want {
		t.Errorf("second change: %+v", got)
	}
	got := f.audits(t, "class.email_settings_changed")
	if len(got) != 2 || got[0] != `{"email": {"grades": true, "join_decisions": true}}` || got[1] != `{"email": {"grades": false, "activity": true}}` {
		t.Errorf("audits: %v", got)
	}
	// The settings route is the only way in: PUT /app/classes/{id} refuses the field.
	if rec := f.do("PUT", path, `{"email":{"grades":true}}`, w.ProfA); rec.Code != http.StatusBadRequest {
		t.Errorf("email through the settings: %d %s", rec.Code, rec.Body)
	}
	for _, b := range []string{`{"grades":"yes"}`, `{"nope":true}`, `[]`} {
		if rec := f.do("PUT", ep, b, w.ProfA); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", b, rec.Code, rec.Body)
		}
	}

	// Another org's professor, then another professor of the same org: 404.
	if rec := f.do("PUT", ep, `{"grades":true}`, w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("other org: %d", rec.Code)
	}
	ctx := context.Background()
	if _, err := f.owner.Exec(ctx, `INSERT INTO org_memberships (org_id, professor_id, status) VALUES ($1, $2, 'active')`, w.A.Org.ID, w.B.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("POST", "/app/me/active-org", fmt.Sprintf(`{"org_id":%q}`, w.A.Org.ID), w.ProfB); rec.Code != http.StatusOK {
		t.Fatalf("B switches to A: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", ep, `{"grades":true}`, w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("same-org professor: %d %s", rec.Code, rec.Body)
	}
	// A student; an impersonation of the owner (reads, never writes).
	if rec := f.do("PUT", ep, `{"grades":true}`, w.StudentAC); rec.Code != http.StatusForbidden {
		t.Errorf("student: %d", rec.Code)
	}
	w.EnsureImpersonation(t)
	if rec := f.do("GET", path, "", w.ImpersonatingA); rec.Code != http.StatusOK || decode[one](t, rec).Class.Email != want {
		t.Errorf("impersonation read: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", ep, `{"grades":true}`, w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != "read_only_impersonation" {
		t.Errorf("impersonation write: %d %s", rec.Code, rec.Body)
	}
	// An archived class: read-only.
	if rec := f.do("POST", path+"/archive", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("archive: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", ep, `{"grades":true}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived: %d %s", rec.Code, rec.Body)
	}
	if got := decode[one](t, f.do("GET", path, "", w.ProfA)).Class.Email; got != want {
		t.Errorf("after the refusals: %+v", got)
	}
	if got := f.audits(t, "class.email_settings_changed"); len(got) != 2 {
		t.Errorf("refusals audited: %v", got)
	}
}
