package auth_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

func newLoginEmailFixture(t *testing.T) *resetFixture {
	t.Helper()
	f := newResetFixture(t)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, f.svc)
	reg.Handle("GET /app/admin/accounts/{accountId}/logins", authz.Platform, f.svc.HandleAdminLogins)
	reg.Handle("PUT /app/admin/accounts/{accountId}/email", authz.Platform, f.svc.HandleAdminChangeEmail)
	reg.Handle("POST /app/admin/accounts/{accountId}/password-reset", authz.Platform, f.svc.HandleAdminSendReset)
	reg.Handle("POST /app/admin/accounts/{accountId}/emails", authz.Platform, f.svc.HandleAdminAddEmail)
	reg.Handle("DELETE /app/admin/accounts/{accountId}/emails/{emailId}", authz.Platform, f.svc.HandleAdminRemoveEmail)
	reg.Handle("POST /app/admin/accounts/{accountId}/emails/{emailId}/password-reset", authz.Platform, f.svc.HandleAdminEmailReset)
	reg.Handle("GET /app/me/emails", authz.Self, f.svc.HandleMyEmails)
	reg.Handle("POST /app/me/emails/{emailId}/password", authz.Self, f.svc.HandleMyEmailPassword)
	reg.Handle("DELETE /app/me/emails/{emailId}", authz.Self, f.svc.HandleMyEmailRemove)
	reg.Handle("POST /app/me/emails/{emailId}/accept", authz.Self, f.svc.HandleMyEmailAccept)
	old := f.h
	f.h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := mux.Handler(r); pattern != "" {
			mux.ServeHTTP(w, r)
			return
		}
		old.ServeHTTP(w, r)
	})
	return f
}

// mailTokens lists the link tokens of one template queued for to, oldest first.
func (f *resetFixture) mailTokens(t *testing.T, template, to string) []string {
	t.Helper()
	rows, err := f.owner.Query(context.Background(), `SELECT payload FROM jobs WHERE kind = 'send_email' ORDER BY created_at, id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p struct {
			Template, To string
			Data         map[string]string
		}
		if err := rows.Scan(&p); err != nil {
			t.Fatal(err)
		}
		if p.Template == template && p.To == to {
			out = append(out, strings.TrimPrefix(p.Data["url"], resetBase+"/reset#"))
		}
	}
	return out
}

func (f *resetFixture) addEmail(t *testing.T, accountID, email string) auth.LoginEmail {
	t.Helper()
	rec := f.req(f.world.AdminC, "POST", "/app/admin/accounts/"+accountID+"/emails", `{"email":"`+email+`"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add %s: %d %s", email, rec.Code, rec.Body)
	}
	var out auth.AccountLogins
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	for _, le := range out.Emails {
		if le.Email == email {
			return le
		}
	}
	t.Fatalf("add answer: %s", rec.Body)
	return auth.LoginEmail{}
}

func TestAdminChangesPrimaryEmail(t *testing.T) {
	f := newLoginEmailFixture(t)
	ctx := context.Background()
	prof := f.world.A.Professor
	path := "/app/admin/accounts/" + prof.ID.String()
	if rec := f.req(f.world.ProfA, "PUT", path+"/email", `{"email":"x@univ.test"}`); rec.Code != http.StatusForbidden {
		t.Errorf("non-admin: %d", rec.Code)
	}
	for body, want := range map[string]string{
		`{"email":"not an email"}`:                                    "invalid_email",
		`{"email":"` + prof.Email + `"}`:                              "same_email",
		`{"email":"` + strings.ToUpper(prof.Email) + `"}`:             "same_email",
		`{"email":"` + f.world.B.Professor.Email + `"}`:               "email_taken",
		`{"email":"` + strings.ToUpper(f.world.StudentA.Email) + `"}`: "email_taken",
	} {
		if rec := f.req(f.world.AdminC, "PUT", path+"/email", body); code(rec) != want {
			t.Errorf("%s: %d %s, want %s", body, rec.Code, rec.Body, want)
		}
	}
	f.forgot(prof.Email)
	old := f.resetTokens(t, prof.Email)
	rec := f.req(f.world.AdminC, "PUT", path+"/email", `{"email":"new-prof@univ.test","send_reset":true}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"new-prof@univ.test"`) {
		t.Fatalf("change: %d %s", rec.Code, rec.Body)
	}
	if rec := f.req(f.world.ProfA, "GET", "/app/me", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("a session survived the change: %d", rec.Code)
	}
	if rec := f.reset(old[0], "brand-new-password"); code(rec) != "reset_used" {
		t.Errorf("link to the old address still works: %d %s", rec.Code, rec.Body)
	}
	if n := len(f.mailTokens(t, "email_changed", prof.Email)); n != 1 {
		t.Errorf("%d notices to the old address", n)
	}
	toks := f.resetTokens(t, "new-prof@univ.test")
	if len(toks) != 1 {
		t.Fatalf("%d reset links to the new address", len(toks))
	}
	if rec := f.reset(toks[0], "brand-new-password"); rec.Code != http.StatusNoContent {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	if rec := f.login("new-prof@univ.test", "brand-new-password"); rec.Code != http.StatusOK {
		t.Errorf("login with the new address: %d %s", rec.Code, rec.Body)
	}
	if rec := f.login(prof.Email, "brand-new-password"); rec.Code == http.StatusOK {
		t.Error("the old address still signs in")
	}
	// A resend within the cooldown is refused.
	if rec := f.req(f.world.AdminC, "POST", path+"/password-reset", ""); rec.Code != http.StatusTooManyRequests {
		t.Errorf("resend in cooldown: %d %s", rec.Code, rec.Body)
	}
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'account.email_changed' AND target_id = $1 AND NOT meta::text LIKE '%@%'`, prof.ID).Scan(&n); err != nil || n != 1 {
		t.Errorf("audit: %d %v", n, err)
	}
}

func TestAdminChangesAStudentsEmail(t *testing.T) {
	f := newLoginEmailFixture(t)
	stu := f.world.StudentA
	rec := f.req(f.world.AdminC, "PUT", "/app/admin/accounts/"+stu.ID.String()+"/email", `{"email":"amina.new@etu.test","send_reset":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("change: %d %s", rec.Code, rec.Body)
	}
	if f.req(f.world.StudentAC, "GET", "/app/me", "").Code != http.StatusUnauthorized {
		t.Error("the student's session survived")
	}
	toks := f.resetTokens(t, "amina.new@etu.test")
	if len(toks) != 1 {
		t.Fatalf("%d links", len(toks))
	}
	if rec := f.reset(toks[0], "student-password-1"); rec.Code != http.StatusNoContent {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	if rec := f.login("amina.new@etu.test", "student-password-1"); rec.Code != http.StatusOK {
		t.Errorf("login: %d %s", rec.Code, rec.Body)
	}
}

func TestAdminChangeRefusedForGoogleAccounts(t *testing.T) {
	f := newLoginEmailFixture(t)
	prof := f.world.A.Professor
	if _, err := f.owner.Exec(context.Background(), `UPDATE accounts SET google_sub = 'g-123' WHERE id = $1`, prof.ID); err != nil {
		t.Fatal(err)
	}
	path := "/app/admin/accounts/" + prof.ID.String()
	if rec := f.req(f.world.AdminC, "PUT", path+"/email", `{"email":"other@univ.test"}`); code(rec) != "google_account" {
		t.Errorf("change: %d %s", rec.Code, rec.Body)
	}
	if rec := f.req(f.world.AdminC, "POST", path+"/password-reset", ""); code(rec) != "google_account" {
		t.Errorf("reset: %d %s", rec.Code, rec.Body)
	}
	if rec := f.req(f.world.AdminC, "POST", "/app/admin/professors/"+prof.ID.String()+"/password-reset", ""); code(rec) != "google_account" {
		t.Errorf("old reset route: %d %s", rec.Code, rec.Body)
	}
	// The admin can still add a login email to a Google account.
	f.addEmail(t, prof.ID.String(), "second@univ.test")
}

func TestLoginEmailEndToEnd(t *testing.T) {
	f := newLoginEmailFixture(t)
	ctx := context.Background()
	stu := f.world.StudentA
	base := "/app/admin/accounts/" + stu.ID.String()
	if rec := f.req(f.world.StudentAC, "POST", base+"/emails", `{"email":"x@univ.test"}`); rec.Code != http.StatusForbidden {
		t.Errorf("non-admin add: %d", rec.Code)
	}
	le := f.addEmail(t, stu.ID.String(), "Second@Univ.test")
	if le.Verified || le.HasPassword {
		t.Errorf("new login email: %+v", le)
	}
	// Unique across primary and login addresses, whatever the case.
	for _, email := range []string{"second@univ.test", f.world.A.Professor.Email} {
		if rec := f.req(f.world.AdminC, "POST", "/app/admin/accounts/"+f.world.B.Professor.ID.String()+"/emails", `{"email":"`+email+`"}`); code(rec) != "email_taken" {
			t.Errorf("add %s: %d %s", email, rec.Code, rec.Body)
		}
	}
	if rec := f.req(f.world.AdminC, "PUT", "/app/admin/accounts/"+f.world.B.Professor.ID.String()+"/email", `{"email":"SECOND@univ.test"}`); code(rec) != "email_taken" {
		t.Errorf("primary onto a login email: %d %s", rec.Code, rec.Body)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET email = 'second@univ.test' WHERE id = $1`, f.world.B.Professor.ID); err == nil {
		t.Error("the database let a primary address take a login email")
	}
	// No password yet: login fails like a wrong password.
	if rec := f.login("second@univ.test", "whatever-password"); rec.Code == http.StatusOK {
		t.Fatal("login before a password was set")
	}
	toks := f.mailTokens(t, "login_email_added", "Second@Univ.test")
	if len(toks) != 1 {
		t.Fatalf("%d setup links", len(toks))
	}
	if rec := f.reset(toks[0], "second-password-1"); rec.Code != http.StatusNoContent {
		t.Fatalf("set password: %d %s", rec.Code, rec.Body)
	}
	rec := f.login("second@univ.test", "second-password-1")
	if rec.Code != http.StatusOK {
		t.Fatalf("login with the login email: %d %s", rec.Code, rec.Body)
	}
	me := sessionCookie(rec)
	if rec := f.req(me, "GET", "/app/me", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), stu.ID.String()) {
		t.Errorf("me: %d %s", rec.Code, rec.Body)
	}
	// The primary address still signs in with its own flow: the student's
	// own password stays untouched.
	var hash *string
	if err := f.owner.QueryRow(ctx, `SELECT password_hash FROM accounts WHERE id = $1`, stu.ID).Scan(&hash); err != nil || hash != nil {
		t.Errorf("primary password changed: %v %v", hash, err)
	}
	// The user lists, changes the password, and can't touch the primary.
	var mine auth.MyLogins
	_ = json.Unmarshal(f.req(me, "GET", "/app/me/emails", "").Body.Bytes(), &mine)
	if mine.Primary != stu.Email || len(mine.Emails) != 1 || !mine.Emails[0].Verified || !mine.Emails[0].HasPassword {
		t.Errorf("my emails: %+v", mine)
	}
	pw := "/app/me/emails/" + le.ID.String() + "/password"
	if rec := f.req(me, "POST", pw, `{"current_password":"wrong-password-9","new_password":"third-password-1"}`); code(rec) != "wrong_password" {
		t.Errorf("wrong current: %d %s", rec.Code, rec.Body)
	}
	other := sessionCookie(f.login("second@univ.test", "second-password-1"))
	if rec := f.req(me, "POST", pw, `{"current_password":"second-password-1","new_password":"third-password-1"}`); rec.Code != http.StatusOK {
		t.Fatalf("change: %d %s", rec.Code, rec.Body)
	}
	if f.req(other, "GET", "/app/me", "").Code != http.StatusUnauthorized || f.req(me, "GET", "/app/me", "").Code != http.StatusOK {
		t.Error("other sessions of the login email should end, the current one stay")
	}
	if rec := f.login("second@univ.test", "third-password-1"); rec.Code != http.StatusOK {
		t.Errorf("login with the changed password: %d", rec.Code)
	}
	// Another account cannot touch it; the primary address has no id to remove.
	if rec := f.req(f.world.ProfA, "DELETE", "/app/me/emails/"+le.ID.String(), ""); rec.Code != http.StatusNotFound {
		t.Errorf("someone else's: %d", rec.Code)
	}
	if rec := f.req(me, "DELETE", "/app/me/emails/"+stu.ID.String(), ""); rec.Code != http.StatusNotFound {
		t.Errorf("primary: %d", rec.Code)
	}
	// Forgot works for the login email (cooldown: age the earlier link).
	if _, err := f.owner.Exec(ctx, `UPDATE password_resets SET created_at = now() - interval '2 minutes'`); err != nil {
		t.Fatal(err)
	}
	if rec := f.forgot("second@univ.test"); rec.Code != http.StatusAccepted {
		t.Fatalf("forgot: %d", rec.Code)
	}
	if n := len(f.mailTokens(t, "password_reset", "Second@Univ.test")); n != 1 {
		t.Errorf("%d reset links for the login email", n)
	}
	// Removing it ends its sessions and its sign-in.
	if rec := f.req(f.world.AdminC, "DELETE", base+"/emails/"+le.ID.String(), ""); rec.Code != http.StatusOK {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	if f.req(me, "GET", "/app/me", "").Code != http.StatusUnauthorized {
		t.Error("a session of the removed login email survived")
	}
	if rec := f.login("second@univ.test", "third-password-1"); rec.Code == http.StatusOK {
		t.Error("removed login email still signs in")
	}
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action LIKE 'account.login_email_%' AND target_id = $1 AND NOT meta::text LIKE '%@%'`, stu.ID).Scan(&n); err != nil || n != 2 {
		t.Errorf("audit: %d %v", n, err)
	}
}

func TestLoginEmailLimits(t *testing.T) {
	f := newLoginEmailFixture(t)
	prof := f.world.A.Professor
	for i := range auth.MaxLoginEmails {
		f.addEmail(t, prof.ID.String(), "extra"+itoa(i)+"@univ.test")
	}
	if rec := f.req(f.world.AdminC, "POST", "/app/admin/accounts/"+prof.ID.String()+"/emails", `{"email":"one-more@univ.test"}`); code(rec) != "too_many_emails" {
		t.Errorf("over the limit: %d %s", rec.Code, rec.Body)
	}
	var logins auth.AccountLogins
	_ = json.Unmarshal(f.req(f.world.AdminC, "GET", "/app/admin/accounts/"+prof.ID.String()+"/logins", "").Body.Bytes(), &logins)
	if len(logins.Emails) != auth.MaxLoginEmails || logins.Account.Email != prof.Email {
		t.Errorf("logins: %+v", logins)
	}
	le := logins.Emails[0]
	p := "/app/admin/accounts/" + prof.ID.String() + "/emails/" + le.ID.String() + "/password-reset"
	if rec := f.req(f.world.AdminC, "POST", p, ""); rec.Code != http.StatusTooManyRequests {
		t.Errorf("resend in cooldown: %d %s", rec.Code, rec.Body)
	}
	// The admin pages reach only professors and students.
	for _, id := range []string{f.world.Admin.ID.String(), "not-a-uuid"} {
		if rec := f.req(f.world.AdminC, "GET", "/app/admin/accounts/"+id+"/logins", ""); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d", id, rec.Code)
		}
	}
}

// Every password path of a login email, and its removal, revokes the
// account's MCP grants (AI clients) with its own reason.
func TestLoginEmailPathsRevokeMCPGrants(t *testing.T) {
	f := newLoginEmailFixture(t)
	ctx := context.Background()
	prof := f.world.A.Professor
	n := 0
	grant := func() {
		t.Helper()
		n++
		client := "mcp-test-client-" + strings.Repeat("x", n)
		if _, err := f.owner.Exec(ctx, `INSERT INTO oauth_clients (client_id, kind, name, redirect_uris, provider_id)
			VALUES ($1, 'dcr', 'Agent', ARRAY['https://client.example/cb'], '01940000-0000-7000-8000-000000000001')`, client); err != nil {
			t.Fatal(err)
		}
		if _, err := f.owner.Exec(ctx, `INSERT INTO mcp_grants (id, account_id, org_id, client_id, provider_id, scopes)
			VALUES (gen_random_uuid(), $1, $2, $3, '01940000-0000-7000-8000-000000000001', ARRAY['kourassa.read'])`, prof.ID, f.world.A.Org.ID, client); err != nil {
			t.Fatal(err)
		}
	}
	revoked := func(step, reason string) {
		t.Helper()
		var live, withReason int
		if err := f.owner.QueryRow(ctx, `SELECT count(*) FILTER (WHERE revoked_at IS NULL), count(*) FILTER (WHERE revoked_reason = $2)
			FROM mcp_grants WHERE account_id = $1`, prof.ID, reason).Scan(&live, &withReason); err != nil {
			t.Fatal(err)
		}
		if live != 0 || withReason != 1 {
			t.Errorf("%s: %d grants live, %d revoked with %s", step, live, withReason, reason)
		}
	}
	le := f.addEmail(t, prof.ID.String(), "prof-second@univ.test")
	grant()
	toks := f.mailTokens(t, "login_email_added", "prof-second@univ.test")
	if len(toks) != 1 {
		t.Fatalf("%d setup links", len(toks))
	}
	if rec := f.reset(toks[0], "second-password-1"); rec.Code != http.StatusNoContent {
		t.Fatalf("set password: %d %s", rec.Code, rec.Body)
	}
	revoked("reset link", auth.MCPRevokedPasswordReset)

	me := sessionCookie(f.login("prof-second@univ.test", "second-password-1"))
	grant()
	if rec := f.req(me, "POST", "/app/me/emails/"+le.ID.String()+"/password", `{"current_password":"second-password-1","new_password":"third-password-1"}`); rec.Code != http.StatusOK {
		t.Fatalf("change: %d %s", rec.Code, rec.Body)
	}
	revoked("password change", auth.MCPRevokedPasswordChanged)

	grant()
	if rec := f.req(me, "DELETE", "/app/me/emails/"+le.ID.String(), ""); rec.Code != http.StatusNoContent {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	revoked("removal", auth.MCPRevokedLoginEmailRemoved)

	le = f.addEmail(t, prof.ID.String(), "prof-third@univ.test")
	grant()
	if rec := f.req(f.world.AdminC, "DELETE", "/app/admin/accounts/"+prof.ID.String()+"/emails/"+le.ID.String(), ""); rec.Code != http.StatusOK {
		t.Fatalf("admin remove: %d %s", rec.Code, rec.Body)
	}
	var byAdmin int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM mcp_grants WHERE account_id = $1 AND revoked_reason = $2 AND revoked_by = $3`,
		prof.ID, auth.MCPRevokedLoginEmailRemoved, f.world.Admin.ID).Scan(&byAdmin); err != nil || byAdmin != 1 {
		t.Errorf("admin removal: %d %v", byAdmin, err)
	}
}

// TestAttachLoginEmail: an address of an official list attached once the
// professor confirms a match (roster's confirm calls it): no email sent; the
// student sets its first password with "forgot password", then signs in.
func TestAttachLoginEmail(t *testing.T) {
	f := newLoginEmailFixture(t)
	ctx := context.Background()
	stu := f.world.StudentA
	var acct dbq.Account
	attach := func(email string) string {
		t.Helper()
		var out string
		err := pgx.BeginFunc(ctx, f.owner, func(tx pgx.Tx) error {
			var err error
			if acct, err = dbq.New(tx).GetAccount(ctx, stu.ID); err != nil {
				return err
			}
			out, _, err = auth.AttachLoginEmail(ctx, tx, acct, email, f.world.A.Professor.ID, time.Now())
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := attach("Liste@Univ.test"); got != auth.LoginEmailAdded {
		t.Fatalf("attach: %s", got)
	}
	for email, want := range map[string]string{
		"liste@univ.test":         auth.LoginEmailAlready,
		stu.Email:                 auth.LoginEmailAlready,
		f.world.A.Professor.Email: auth.LoginEmailTaken,
		"not an address":          auth.LoginEmailInvalid,
		"nodot@localhost":         auth.LoginEmailInvalid,
	} {
		if got := attach(email); got != want {
			t.Errorf("%s: %s, want %s", email, got, want)
		}
	}
	if n := len(f.mailTokens(t, "login_email_added", "Liste@Univ.test")); n != 0 {
		t.Errorf("%d emails sent on attach", n)
	}
	// Proposed: no reset link and no sign-in until the student accepts it.
	if rec := f.forgot("liste@univ.test"); rec.Code != http.StatusAccepted {
		t.Fatalf("forgot: %d", rec.Code)
	}
	if n := len(f.mailTokens(t, "login_email_added", "Liste@Univ.test")); n != 0 {
		t.Errorf("%d links sent to a proposed address", n)
	}
	var mine auth.MyLogins
	_ = json.Unmarshal(f.req(f.world.StudentAC, "GET", "/app/me/emails", "").Body.Bytes(), &mine)
	if len(mine.Emails) != 1 || !mine.Emails[0].Pending {
		t.Fatalf("my emails: %+v", mine)
	}
	id := mine.Emails[0].ID.String()
	// The admin cannot send it a link either.
	if rec := f.req(f.world.AdminC, "POST", "/app/admin/accounts/"+stu.ID.String()+"/emails/"+id+"/password-reset", ""); code(rec) != "email_pending" {
		t.Errorf("admin link to a proposal: %d %s", rec.Code, rec.Body)
	}
	if rec := f.req(f.world.ProfA, "POST", "/app/me/emails/"+id+"/accept", ""); rec.Code != http.StatusNotFound {
		t.Errorf("someone else accepts: %d", rec.Code)
	}
	if rec := f.req(f.world.StudentAC, "POST", "/app/me/emails/"+id+"/accept", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("accept: %d %s", rec.Code, rec.Body)
	}
	if rec := f.req(f.world.StudentAC, "POST", "/app/me/emails/"+id+"/accept", ""); rec.Code != http.StatusNotFound {
		t.Errorf("accept twice: %d", rec.Code)
	}
	_ = json.Unmarshal(f.req(f.world.StudentAC, "GET", "/app/me/emails", "").Body.Bytes(), &mine)
	if len(mine.Emails) != 1 || mine.Emails[0].Pending {
		t.Errorf("accepted: %+v", mine)
	}
	if rec := f.forgot("liste@univ.test"); rec.Code != http.StatusAccepted {
		t.Fatalf("forgot: %d", rec.Code)
	}
	toks := f.mailTokens(t, "login_email_added", "Liste@Univ.test")
	if len(toks) != 1 {
		t.Fatalf("%d first-password links", len(toks))
	}
	if rec := f.reset(toks[0], "liste-password-1"); rec.Code != http.StatusNoContent {
		t.Fatalf("set password: %d %s", rec.Code, rec.Body)
	}
	if rec := f.login("liste@univ.test", "liste-password-1"); rec.Code != http.StatusOK {
		t.Errorf("login with the list's address: %d %s", rec.Code, rec.Body)
	}
	// Refusing a proposal removes the address.
	if got := attach("refused@univ.test"); got != auth.LoginEmailAdded {
		t.Fatalf("attach: %s", got)
	}
	_ = json.Unmarshal(f.req(f.world.StudentAC, "GET", "/app/me/emails", "").Body.Bytes(), &mine)
	var refused string
	for _, e := range mine.Emails {
		if e.Email == "refused@univ.test" && e.Pending {
			refused = e.ID.String()
		}
	}
	if rec := f.req(f.world.StudentAC, "DELETE", "/app/me/emails/"+refused, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("refuse: %d %s", rec.Code, rec.Body)
	}
	var left int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM account_email_proposals`).Scan(&left); err != nil || left != 0 {
		t.Errorf("proposals left: %d %v", left, err)
	}
	// An account that is not active gets nothing.
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET status = 'disabled' WHERE id = $1`, stu.ID); err != nil {
		t.Fatal(err)
	}
	if got := attach("other@univ.test"); got != auth.LoginEmailInactive {
		t.Errorf("inactive: %s", got)
	}
}
