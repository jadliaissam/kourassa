package auth_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

// TestMeActiveOrgTimezone (M7-T09): /app/me gives the active org's zone to
// a professor, a student and an impersonation, the admin none; an archived
// active org still gives its zone (the web reads its data in it).
func TestMeActiveOrgTimezone(t *testing.T) {
	f := newResetFixture(t)
	w := f.world
	ctx := context.Background()
	if _, err := f.owner.Exec(ctx, `UPDATE orgs SET timezone = 'Pacific/Honolulu' WHERE id = $1`, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	w.EnsureImpersonation(t)
	zone := func(c *http.Cookie) *string {
		t.Helper()
		rec := f.req(c, "GET", "/app/me", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		var b struct {
			Account struct {
				ActiveOrgTimezone *string `json:"active_org_timezone"`
			}
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
			t.Fatal(err)
		}
		return b.Account.ActiveOrgTimezone
	}
	for name, c := range map[string]*http.Cookie{"professor": w.ProfA, "student": w.StudentAC, "impersonation": w.ImpersonatingA} {
		if z := zone(c); z == nil || *z != "Pacific/Honolulu" {
			t.Errorf("%s: %v", name, z)
		}
	}
	if z := zone(w.AdminC); z != nil {
		t.Errorf("admin: %q", *z)
	}
	// Archived: the session keeps its org, and its zone.
	if _, err := f.owner.Exec(ctx, `UPDATE orgs SET archived_at = now() WHERE id = $1`, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	if z := zone(w.ProfA); z == nil || *z != "Pacific/Honolulu" {
		t.Errorf("archived org: %v", z)
	}
}
