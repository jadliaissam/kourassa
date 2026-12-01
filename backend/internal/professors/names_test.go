package professors_test

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/professors"
)

// The admin sees each professor's name in the interface's language
// (docs/plans/NAMES.md decision 5): the directory, the professor page (a
// whole-row read picked in Go) and the audit's actor (an outer join: no
// actor stays null).
func TestProfessorNamesByLocale(t *testing.T) {
	f := newFixture(t)
	a := f.world.A
	authztest.SetArabicName(t, f.owner, a.Professor.ID, "سعيد بنعلي")
	if _, err := f.owner.Exec(context.Background(), `INSERT INTO audit_log (id, org_id, actor_id, action, meta) VALUES ($1, $2, $3, 'names.one', '{}'), ($4, $2, NULL, 'names.two', '{}')`,
		db.NewID(), a.Org.ID, a.Professor.ID, db.NewID()); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct{ locale, want string }{{"fr", a.Professor.DisplayName}, {"ar", "سعيد بنعلي"}} {
		in := func(path string) *httptest.ResponseRecorder {
			rec := authztest.RequestIn(f.h, x.locale, "GET", path, "", f.world.AdminC)
			if rec.Code != 200 {
				t.Fatalf("%s %s: %d %s", x.locale, path, rec.Code, rec.Body)
			}
			return rec
		}
		found := false
		for _, p := range decode[page](t, in("/app/admin/professors?limit=50")).Professors {
			if p.ID == a.Professor.ID {
				found = p.DisplayName == x.want
			}
		}
		if !found {
			t.Errorf("%s directory: want %q", x.locale, x.want)
		}
		d := decode[struct{ Professor professors.Professor }](t, in("/app/admin/professors/"+a.Professor.ID.String()))
		if d.Professor.DisplayName != x.want {
			t.Errorf("%s detail: %q, want %q", x.locale, d.Professor.DisplayName, x.want)
		}
		names := map[string]*string{}
		for _, e := range decode[auditPage](t, in("/app/admin/audit?action=names.")).Entries {
			names[e.Action] = e.ActorName
		}
		if n := names["names.one"]; n == nil || *n != x.want {
			t.Errorf("%s audit actor: %v, want %q", x.locale, n, x.want)
		}
		if n, ok := names["names.two"]; !ok || n != nil {
			t.Errorf("%s audit without an actor: %v, want null", x.locale, n)
		}
	}
}
