package invites_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/invites"
)

type mineList struct{ Invites []invites.Mine }

// TestExistingProfessorJoinsFromWorkspace: an existing professor invited to
// another org sees the open invite once signed in and joins with no token;
// nobody else sees or accepts it.
func TestExistingProfessorJoinsFromWorkspace(t *testing.T) {
	f := newFixture(t)
	a, b := f.world.A, f.world.B
	ctx := context.Background()

	if rec := f.admin("POST", path(b.Org.ID), `{"email":"`+strings.ToUpper(a.Professor.Email)+`"}`); rec.Code != http.StatusCreated {
		t.Fatalf("invite: %d %s", rec.Code, rec.Body)
	}
	tok := f.token(t)
	var inviteID uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT id FROM invites WHERE org_id = $1`, b.Org.ID).Scan(&inviteID); err != nil {
		t.Fatal(err)
	}

	mine := decodeAs[mineList](t, f.as(f.world.ProfA, "GET", "/app/me/invites", "")).Invites
	if len(mine) != 1 || mine[0].ID != inviteID || mine[0].OrgID != b.Org.ID || mine[0].OrgName != b.Org.Name {
		t.Fatalf("my invites: %+v", mine)
	}
	// Another professor: not listed, and accepting it is a 404.
	if other := decodeAs[mineList](t, f.as(f.world.ProfB, "GET", "/app/me/invites", "")).Invites; len(other) != 0 {
		t.Errorf("another professor sees %+v", other)
	}
	accept := "/app/me/invites/" + inviteID.String() + "/accept"
	if rec := f.as(f.world.ProfB, "POST", accept, ""); rec.Code != http.StatusNotFound {
		t.Errorf("another professor accepts: %d %s", rec.Code, rec.Body)
	}
	if rec := f.as(f.world.ProfA, "POST", "/app/me/invites/"+uuid.NewString()+"/accept", ""); rec.Code != http.StatusNotFound {
		t.Errorf("unknown invite: %d", rec.Code)
	}
	if rec := f.as(f.world.StudentAC, "GET", "/app/me/invites", ""); rec.Code != http.StatusForbidden {
		t.Errorf("a student lists invites: %d", rec.Code)
	}

	rec := f.as(f.world.ProfA, "POST", accept, "")
	if body := decodeAs[struct {
		OrgID uuid.UUID `json:"org_id"`
	}](t, rec); rec.Code != http.StatusOK || body.OrgID != b.Org.ID {
		t.Fatalf("accept: %d %s", rec.Code, rec.Body)
	}
	if orgs := decodeAs[orgList](t, f.as(f.world.ProfA, "GET", "/app/me/orgs", "")).Orgs; len(orgs) != 2 {
		t.Errorf("my orgs after joining: %+v", orgs)
	}
	switched := f.as(f.world.ProfA, "POST", "/app/me/active-org", `{"org_id":"`+b.Org.ID.String()+`"}`)
	if m := decodeAs[me](t, switched); switched.Code != http.StatusOK || m.Account.ActiveOrgID == nil || *m.Account.ActiveOrgID != b.Org.ID {
		t.Errorf("switch to the new org: %d %s", switched.Code, switched.Body)
	}
	if left := decodeAs[mineList](t, f.as(f.world.ProfA, "GET", "/app/me/invites", "")).Invites; len(left) != 0 {
		t.Errorf("still listed after joining: %+v", left)
	}
	// The email's link is used now, and a second accept finds nothing.
	if rec := f.accept(tok, "", ""); errCode(rec) != "invite_used" {
		t.Errorf("link after joining: %d %s", rec.Code, rec.Body)
	}
	if rec := f.as(f.world.ProfA, "POST", accept, ""); rec.Code != http.StatusNotFound {
		t.Errorf("second accept: %d", rec.Code)
	}
	if got := f.audit(t, b.Org.ID); len(got) != 2 || !strings.Contains(got[1], `"via": "workspace"`) {
		t.Errorf("audit: %v", got)
	}

	// An expired invite is neither listed nor accepted.
	f.admin("POST", path(a.Org.ID), `{"email":"`+b.Professor.Email+`"}`)
	var late uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT id FROM invites WHERE org_id = $1 AND lower(email) = lower($2)`, a.Org.ID, b.Professor.Email).Scan(&late); err != nil {
		t.Fatal(err)
	}
	if n := len(decodeAs[mineList](t, f.as(f.world.ProfB, "GET", "/app/me/invites", "")).Invites); n != 1 {
		t.Fatalf("open invite listed %d times", n)
	}
	f.now = f.now.Add(invites.TTL + 1)
	if n := len(decodeAs[mineList](t, f.as(f.world.ProfB, "GET", "/app/me/invites", "")).Invites); n != 0 {
		t.Errorf("expired invite listed")
	}
	if rec := f.as(f.world.ProfB, "POST", "/app/me/invites/"+late.String()+"/accept", ""); rec.Code != http.StatusNotFound {
		t.Errorf("expired accept: %d %s", rec.Code, rec.Body)
	}
}
