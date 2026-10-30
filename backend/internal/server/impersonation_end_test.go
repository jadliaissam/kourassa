package server

import (
	"context"
	"net/http"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
)

func (f impFixture) sessionID(t *testing.T, c *http.Cookie) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT id FROM sessions WHERE token_hash = sha256($1::bytea)`, c.Value).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// Revoking the admin's session from another device ends the impersonation it
// parents (sessions.parent_session_id), audited as stopped (via revoked).
func TestImpersonationEndsWithRevokedParent(t *testing.T) {
	f := newImpFixture(t)
	imp, _ := f.start(t)
	other, _, err := f.svc.StartSession(context.Background(), f.world.Admin, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	otherC := &http.Cookie{Name: auth.CookieName, Value: other.Token}
	if rec := f.req("DELETE", "/app/me/sessions/"+f.sessionID(t, f.world.AdminC).String(), "", otherC); rec.Code != http.StatusNoContent {
		t.Fatalf("revoke: %d %s", rec.Code, rec.Body)
	}
	if rec := f.req("GET", "/app/me", "", imp); rec.Code != http.StatusUnauthorized {
		t.Errorf("impersonation survived its parent: %d", rec.Code)
	}
	if n := f.auditCount(t, "impersonation.stopped", f.world.A.Org.ID, `{"via":"revoked"}`); n != 1 {
		t.Errorf("impersonation.stopped via revoked rows: %d", n)
	}
	// The parent cascade alone (an expired admin session purged by the
	// sweeper) ends it too.
	f.world.AdminC = otherC
	imp, _ = f.start(t)
	if _, err := f.owner.Exec(context.Background(), `DELETE FROM sessions WHERE token_hash = sha256($1::bytea)`, otherC.Value); err != nil {
		t.Fatal(err)
	}
	if rec := f.req("GET", "/app/me", "", imp); rec.Code != http.StatusUnauthorized {
		t.Errorf("impersonation survived its deleted parent: %d", rec.Code)
	}
}

// Stop audits in the session's org even when the professor lost the
// membership meanwhile (the actor then has no org scope).
func TestImpersonationStopAfterMembershipRemoved(t *testing.T) {
	f := newImpFixture(t)
	imp, parked := f.start(t)
	if _, err := f.owner.Exec(context.Background(), `UPDATE org_memberships SET status = 'disabled' WHERE org_id = $1 AND professor_id = $2`,
		f.world.A.Org.ID, f.world.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.req("POST", "/app/auth/impersonation/stop", "", imp, parked); rec.Code != http.StatusOK {
		t.Fatalf("stop: %d %s", rec.Code, rec.Body)
	}
	if n := f.auditCount(t, "impersonation.stopped", f.world.A.Org.ID, `{"via":"stop"}`); n != 1 {
		t.Errorf("impersonation.stopped rows in the org: %d", n)
	}
}

// Deactivating the professor and the admin's "sign out other devices" end
// the impersonation, each audited with its reason (a password reset uses the
// same EndImpersonations call, via reset).
func TestImpersonationEndReasons(t *testing.T) {
	f := newImpFixture(t)
	prof := "/app/admin/professors/" + f.world.A.Professor.ID.String()
	imp, _ := f.start(t)
	sid := f.sessionID(t, imp)
	if rec := f.req("POST", prof+"/deactivate", "", f.world.AdminC); rec.Code != http.StatusOK {
		t.Fatalf("deactivate: %d %s", rec.Code, rec.Body)
	}
	if rec := f.req("GET", "/app/me", "", imp); rec.Code != http.StatusUnauthorized {
		t.Errorf("impersonation survived the deactivation: %d", rec.Code)
	}
	if n := f.auditCount(t, "impersonation.stopped", f.world.A.Org.ID, `{"via":"deactivated","session":"`+sid.String()+`"}`); n != 1 {
		t.Errorf("via deactivated rows: %d", n)
	}
	if rec := f.req("POST", prof+"/reactivate", "", f.world.AdminC); rec.Code != http.StatusOK {
		t.Fatalf("reactivate: %d %s", rec.Code, rec.Body)
	}
	imp, _ = f.start(t)
	if rec := f.req("POST", "/app/me/sessions/revoke-others", "", f.world.AdminC); rec.Code != http.StatusOK {
		t.Fatalf("revoke others: %d %s", rec.Code, rec.Body)
	}
	if rec := f.req("GET", "/app/me", "", imp); rec.Code != http.StatusUnauthorized {
		t.Errorf("impersonation survived revoke-others: %d", rec.Code)
	}
	if n := f.auditCount(t, "impersonation.stopped", f.world.A.Org.ID, `{"via":"revoked"}`); n != 1 {
		t.Errorf("via revoked rows: %d", n)
	}
}

// MaxReauthFailures wrong passwords on one session end it, and the
// impersonation it parents.
func TestReauthFailuresEndTheSession(t *testing.T) {
	f := newImpFixture(t)
	imp, _ := f.start(t)
	for i := 1; i < auth.MaxReauthFailures; i++ {
		if rec := f.req("POST", "/app/auth/reauth", `{"password":"nope"}`, f.world.AdminC); rec.Code != http.StatusForbidden || errCode(rec) != "wrong_password" {
			t.Fatalf("failure %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	rec := f.req("POST", "/app/auth/reauth", `{"password":"nope"}`, f.world.AdminC)
	if rec.Code != http.StatusUnauthorized || errCode(rec) != "reauth_locked" {
		t.Fatalf("last failure: %d %s", rec.Code, rec.Body)
	}
	for _, c := range []*http.Cookie{f.world.AdminC, imp} {
		if rec := f.req("GET", "/app/me", "", c); rec.Code != http.StatusUnauthorized {
			t.Errorf("a session survived the lock: %d", rec.Code)
		}
	}
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = 'auth.reauth_locked' AND actor_id = $1`,
		f.world.Admin.ID).Scan(&n); err != nil || n != 1 {
		t.Errorf("reauth_locked rows: %d %v", n, err)
	}
	if n := f.auditCount(t, "impersonation.stopped", f.world.A.Org.ID, `{"via":"locked"}`); n != 1 {
		t.Errorf("via locked rows: %d", n)
	}
}

// Starts racing on one re-authentication: exactly one wins.
func TestConcurrentStartsSpendOneReauth(t *testing.T) {
	f := newImpFixture(t)
	f.reauth(t)
	body := f.startBody(f.world.A.Professor.ID, f.world.A.Org.ID, "race")
	const n = 4
	codes := make([]int, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { codes[i] = f.req("POST", "/app/admin/impersonations", body, f.world.AdminC).Code })
	}
	wg.Wait()
	var ok, refused int
	for _, c := range codes {
		switch c {
		case http.StatusOK:
			ok++
		case http.StatusForbidden:
			refused++
		}
	}
	if ok != 1 || refused != n-1 {
		t.Errorf("codes %v: want one 200 and %d 403", codes, n-1)
	}
}
