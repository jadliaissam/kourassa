package invites_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

func refusal(err error) string {
	var he *httpx.Error
	if errors.As(err, &he) {
		return he.Code
	}
	return ""
}

func TestAcceptWithGoogle(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	invite := func(org uuid.UUID, email string) string {
		t.Helper()
		if rec := f.admin("POST", path(org), `{"email":"`+email+`","locale":"ar"}`); rec.Code != 201 {
			t.Fatalf("invite: %d %s", rec.Code, rec.Body)
		}
		all := f.emails(t) // oldest first
		_, token, _ := strings.Cut(all[len(all)-1].Data["url"], "/invite#")
		return token
	}
	count := func(q string, args ...any) (n int) {
		t.Helper()
		if err := f.owner.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	orgA, orgB := f.world.A.Org.ID, f.world.B.Org.ID
	token := invite(orgA, "new@example.test")
	id := auth.GoogleIdentity{Subject: "sub-new", Email: "New@Example.test", EmailVerified: true, Name: "  Nadia\u0000 B "}

	other := id
	other.Email = "someone@example.test"
	if _, _, err := f.svc.AcceptWithGoogle(ctx, token, other); refusal(err) != auth.GoogleEmailMismatch {
		t.Errorf("other address: %v", err)
	}
	unverified := id
	unverified.EmailVerified = false
	if _, _, err := f.svc.AcceptWithGoogle(ctx, token, unverified); refusal(err) != auth.GoogleUnverifiedEmail {
		t.Errorf("unverified: %v", err)
	}
	if _, _, err := f.svc.AcceptWithGoogle(ctx, "nope", id); refusal(err) != "invite_not_found" {
		t.Errorf("unknown token: %v", err)
	}
	if n := count(`SELECT count(*) FROM accounts WHERE lower(email) = 'new@example.test'`); n != 0 {
		t.Fatalf("a refusal created %d accounts", n)
	}

	acct, org, err := f.svc.AcceptWithGoogle(ctx, token, id)
	if err != nil {
		t.Fatal(err)
	}
	if org != orgA || acct.Kind != db.RoleProfessor || acct.Email != "new@example.test" || acct.DisplayName != "Nadia B" || acct.Locale != "ar" {
		t.Errorf("account %+v in %s", acct, org)
	}
	if n := count(`SELECT count(*) FROM accounts WHERE id = $1 AND google_sub = 'sub-new' AND password_hash IS NULL AND email_verified_at IS NOT NULL`, acct.ID); n != 1 {
		t.Error("the new account is not a verified, linked one without a password")
	}
	if n := count(`SELECT count(*) FROM org_memberships WHERE org_id = $1 AND professor_id = $2 AND status = 'active'`, org, acct.ID); n != 1 {
		t.Error("no membership")
	}
	if n := count(`SELECT count(*) FROM audit_log WHERE action = 'invite.accepted' AND meta->>'via' = 'google'`); n != 1 {
		t.Error("not audited")
	}
	if _, _, err := f.svc.AcceptWithGoogle(ctx, token, id); refusal(err) != "invite_used" {
		t.Errorf("used: %v", err)
	}

	// An existing professor joins another org; another identity is refused
	// and nothing of that acceptance stays.
	second := invite(orgB, "new@example.test")
	wrong := id
	wrong.Subject = "sub-else"
	if _, _, err := f.svc.AcceptWithGoogle(ctx, second, wrong); refusal(err) != auth.GoogleAccountMismatch {
		t.Errorf("other identity: %v", err)
	}
	if n := count(`SELECT count(*) FROM org_memberships WHERE professor_id = $1`, acct.ID); n != 1 {
		t.Errorf("memberships %d after a refusal", n)
	}
	again, org2, err := f.svc.AcceptWithGoogle(ctx, second, id)
	if err != nil || again.ID != acct.ID || org2 != orgB {
		t.Fatalf("existing professor: %v %s %s", err, again.ID, org2)
	}
	// The identity cannot make a second account.
	third := invite(orgA, "third@example.test")
	taken := auth.GoogleIdentity{Subject: "sub-new", Email: "third@example.test", EmailVerified: true}
	if _, _, err := f.svc.AcceptWithGoogle(ctx, third, taken); refusal(err) != auth.GoogleAccountMismatch {
		t.Errorf("identity in use: %v", err)
	}
	if n := count(`SELECT count(*) FROM accounts WHERE email = 'third@example.test'`); n != 0 {
		t.Error("account kept after a refusal")
	}
}

// TestAcceptWithGoogleArabicName (N-T01s): a new professor's Google name
// fills display_name_ar when it is a valid Arabic name; a Latin one leaves it
// null.
func TestAcceptWithGoogleArabicName(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for _, c := range []struct{ email, name, want string }{
		{"ar@example.test", "نادية  العلوي", "نادية العلوي"},
		{"latin@example.test", "Nadia Alaoui", ""},
	} {
		if rec := f.admin("POST", path(f.world.A.Org.ID), `{"email":"`+c.email+`"}`); rec.Code != 201 {
			t.Fatalf("invite: %d %s", rec.Code, rec.Body)
		}
		all := f.emails(t)
		_, token, _ := strings.Cut(all[len(all)-1].Data["url"], "/invite#")
		acct, _, err := f.svc.AcceptWithGoogle(ctx, token, auth.GoogleIdentity{Subject: "sub-" + c.email, Email: c.email, EmailVerified: true, Name: c.name})
		if err != nil {
			t.Fatal(err)
		}
		if got := deref(acct.DisplayNameAr); got != c.want || acct.DisplayName != c.name {
			t.Errorf("%s: %q %q", c.email, acct.DisplayName, got)
		}
	}
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
