package auth_test

import (
	"context"
	"net/http"
	"testing"
)

// A prepared account (PA-T01s): signing up with its address in its org
// tells the student to use "forgot password" (409 account_prepared); in
// another org it is any taken address (409 email_taken, nothing said of
// the other org). "Forgot password" claims it: the password set, the
// address verified, the account no longer prepared for anyone else.
func TestSignupPreparedAccount(t *testing.T) {
	f := newStudentFixture(t)
	ctx := context.Background()
	const email = "amina.benali@uh2.test"
	if _, err := f.owner.Exec(ctx, `INSERT INTO accounts (id, kind, org_id, email, display_name, prepared_at) VALUES (gen_random_uuid(), 'student', $1, $2, 'Benali Amina', now())`,
		f.world.A.Org.ID, email); err != nil {
		t.Fatal(err)
	}
	if rec := f.signup(f.codeA, "Amina", "Amina.Benali@uh2.test", "a long password"); rec.Code != http.StatusConflict || code0(rec) != "account_prepared" || sessionCookie(rec) != nil {
		t.Errorf("same org: %d %s", rec.Code, rec.Body)
	}
	if rec := f.signup(f.codeB, "Amina", email, "a long password"); rec.Code != http.StatusConflict || code0(rec) != "email_taken" {
		t.Errorf("other org: %d %s", rec.Code, rec.Body)
	}

	if rec := f.forgot(email); rec.Code != http.StatusAccepted {
		t.Fatalf("forgot: %d %s", rec.Code, rec.Body)
	}
	tokens := f.resetTokens(t, email)
	if len(tokens) != 1 {
		t.Fatalf("reset tokens %v", tokens)
	}
	if rec := f.reset(tokens[0], "her own password"); rec.Code != http.StatusOK && rec.Code != http.StatusNoContent {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	if rec := f.login(email, "her own password"); rec.Code != http.StatusOK {
		t.Errorf("login: %d %s", rec.Code, rec.Body)
	}
	// Claimed: signing up again is an ordinary taken address.
	if rec := f.signup(f.codeA, "Amina", email, "a long password"); rec.Code != http.StatusConflict || code0(rec) != "email_taken" {
		t.Errorf("after claim: %d %s", rec.Code, rec.Body)
	}
}
