package auth_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
)

// signIn logs email in n times and returns the session cookies.
func (f *resetFixture) signIn(t *testing.T, email, password string, n int) []*http.Cookie {
	t.Helper()
	var out []*http.Cookie
	for range n {
		rec := f.login(email, password)
		if rec.Code != http.StatusOK {
			t.Fatalf("login %s: %d %s", email, rec.Code, rec.Body)
		}
		for _, c := range rec.Result().Cookies() {
			if c.Name == auth.PlainCookieName {
				out = append(out, &http.Cookie{Name: c.Name, Value: c.Value})
			}
		}
	}
	return out
}

func (f *resetFixture) setPassword(t *testing.T, id any, password string) {
	t.Helper()
	hash, err := f.svc.HashPassword(context.Background(), password)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(context.Background(), `UPDATE accounts SET password_hash = $1 WHERE id = $2`, hash, id); err != nil {
		t.Fatal(err)
	}
}

// TestChangePassword (M1-T07b acceptance): a password change requires the
// current password, keeps this session and signs the other sessions out;
// the new password works, the old one does not.
func TestChangePassword(t *testing.T) {
	f := newResetFixture(t)
	st := f.world.StudentA
	f.setPassword(t, st.ID, "old-password-1")
	cookies := f.signIn(t, st.Email, "old-password-1", 3)
	me, others := cookies[0], cookies[1:]

	change := func(c *http.Cookie, current, next string) *http.Response {
		b, _ := json.Marshal(map[string]string{"current_password": current, "new_password": next})
		return f.req(c, "POST", "/app/me/password", string(b)).Result()
	}
	if res := change(me, "wrong-password", "new-password-1"); res.StatusCode != http.StatusForbidden {
		t.Errorf("wrong current: %d", res.StatusCode)
	}
	b, _ := json.Marshal(map[string]string{"current_password": "old-password-1", "new_password": "short"})
	if rec := f.req(me, "POST", "/app/me/password", string(b)); code(rec) != "invalid_password" {
		t.Errorf("short new: %d %s", rec.Code, rec.Body)
	}
	if rec := f.req(me, "POST", "/app/me/password", `{"new_password":"new-password-1"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("no current: %d", rec.Code)
	}
	// Nothing changed so far: every session is still there.
	for _, c := range others {
		if rec := f.req(c, "GET", "/app/me", ""); rec.Code != http.StatusOK {
			t.Fatalf("other session before: %d", rec.Code)
		}
	}

	rec := f.req(me, "POST", "/app/me/password", `{"current_password":"old-password-1","new_password":"new-password-1"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("change: %d %s", rec.Code, rec.Body)
	}
	var got struct {
		SessionsEnded int64 `json:"sessions_ended"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	// The two other logins and the fixture's own session of the student.
	if got.SessionsEnded != 3 {
		t.Errorf("sessions ended: %d", got.SessionsEnded)
	}
	if rec := f.req(me, "GET", "/app/me", ""); rec.Code != http.StatusOK {
		t.Errorf("this session after: %d", rec.Code)
	}
	for _, c := range append(others, f.world.StudentAC) {
		if rec := f.req(c, "GET", "/app/me", ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("other session after: %d", rec.Code)
		}
	}
	if rec := f.login(st.Email, "old-password-1"); rec.Code == http.StatusOK {
		t.Error("the old password still works")
	}
	if rec := f.login(st.Email, "new-password-1"); rec.Code != http.StatusOK {
		t.Errorf("the new password: %d", rec.Code)
	}
	// After an outside change (a reset), the then-current password is the one
	// checked (the write is guarded by the hash it was checked against).
	f.setPassword(t, st.ID, "reset-password-1")
	if rec := f.req(me, "POST", "/app/me/password", `{"current_password":"reset-password-1","new_password":"another-password-1"}`); rec.Code != http.StatusOK {
		t.Errorf("after an outside change, with the current password: %d %s", rec.Code, rec.Body)
	}
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = 'auth.password_changed' AND actor_id = $1`, st.ID).Scan(&n); err != nil || n != 2 {
		t.Errorf("audit: %d %v", n, err)
	}
	// An impersonation cannot change the professor's password.
	if rec := f.req(f.world.ImpersonatingA, "POST", "/app/me/password", `{"current_password":"x","new_password":"new-password-2"}`); rec.Code != http.StatusForbidden || code(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation: %d %s", rec.Code, rec.Body)
	}
	if rec := f.req(nil, "POST", "/app/me/password", `{}`); rec.Code != http.StatusUnauthorized {
		t.Errorf("anonymous: %d", rec.Code)
	}
}

// TestPasswordChangeLockout: a wrong current password is a failed
// re-authentication: audited, and the MaxReauthFailures-th ends the session
// (no guessing from a borrowed session).
func TestPasswordChangeLockout(t *testing.T) {
	f := newResetFixture(t)
	st := f.world.StudentA
	f.setPassword(t, st.ID, "old-password-1")
	me := f.signIn(t, st.Email, "old-password-1", 1)[0]
	wrong := `{"current_password":"wrong-password","new_password":"new-password-1"}`
	for i := range auth.MaxReauthFailures - 1 {
		if rec := f.req(me, "POST", "/app/me/password", wrong); rec.Code != http.StatusForbidden || code(rec) != "wrong_password" {
			t.Fatalf("wrong %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	if rec := f.req(me, "POST", "/app/me/password", wrong); rec.Code != http.StatusUnauthorized || code(rec) != "reauth_locked" {
		t.Errorf("locked: %d %s", rec.Code, rec.Body)
	}
	if rec := f.req(me, "GET", "/app/me", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("session after the lockout: %d", rec.Code)
	}
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = 'auth.reauth_failed' AND actor_id = $1`, st.ID).Scan(&n); err != nil || n != auth.MaxReauthFailures-1 {
		t.Errorf("failures audited: %d %v", n, err)
	}
	if rec := f.login(st.Email, "old-password-1"); rec.Code != http.StatusOK {
		t.Errorf("the password is unchanged: %d", rec.Code)
	}
}

// TestPreferences (M1-T07b acceptance): the language and theme picked on
// one device are the account's at the next sign-in elsewhere.
func TestPreferences(t *testing.T) {
	f := newResetFixture(t)
	st := f.world.StudentA
	f.setPassword(t, st.ID, "pref-password-1")
	phone := f.signIn(t, st.Email, "pref-password-1", 1)[0]
	type acct struct {
		Account struct {
			Locale, Theme string
			PrefsSaved    bool `json:"prefs_saved"`
		} `json:"account"`
	}
	var a acct
	_ = json.Unmarshal(f.req(phone, "GET", "/app/me", "").Body.Bytes(), &a)
	if a.Account.PrefsSaved {
		t.Errorf("a new account has saved nothing: %+v", a)
	}
	rec := f.req(phone, "PUT", "/app/me/preferences", `{"locale":"ar"}`)
	_ = json.Unmarshal(rec.Body.Bytes(), &a)
	if rec.Code != http.StatusOK || a.Account.Locale != "ar" || a.Account.Theme != "system" || !a.Account.PrefsSaved {
		t.Fatalf("set locale: %d %s", rec.Code, rec.Body)
	}
	if rec := f.req(phone, "PUT", "/app/me/preferences", `{"theme":"dark"}`); rec.Code != http.StatusOK {
		t.Fatalf("set theme: %d", rec.Code)
	}
	// Another device: the login answers with them, as does /app/me.
	rec = f.login(st.Email, "pref-password-1")
	_ = json.Unmarshal(rec.Body.Bytes(), &a)
	if a.Account.Locale != "ar" || a.Account.Theme != "dark" || !a.Account.PrefsSaved {
		t.Errorf("login on another device: %s", rec.Body)
	}
	for name, body := range map[string]string{"locale": `{"locale":"en"}`, "theme": `{"theme":"blue"}`} {
		if rec := f.req(phone, "PUT", "/app/me/preferences", body); rec.Code != http.StatusBadRequest {
			t.Errorf("invalid %s: %d", name, rec.Code)
		}
	}
	// A professor too; an impersonation cannot.
	if rec := f.req(f.world.ProfA, "PUT", "/app/me/preferences", `{"locale":"ar"}`); rec.Code != http.StatusOK {
		t.Errorf("professor: %d %s", rec.Code, rec.Body)
	}
	if rec := f.req(f.world.ImpersonatingA, "PUT", "/app/me/preferences", `{"locale":"fr"}`); rec.Code != http.StatusForbidden {
		t.Errorf("impersonation: %d", rec.Code)
	}
}

// TestPinnedSections (UX2-T04): the professor's four pinned class sections
// are the account's, on every device, and leave the language and theme alone.
func TestPinnedSections(t *testing.T) {
	f := newResetFixture(t)
	type acct struct {
		Account struct {
			PinnedSections []string `json:"pinned_sections"`
			PrefsSaved     bool     `json:"prefs_saved"`
		} `json:"account"`
	}
	var a acct
	_ = json.Unmarshal(f.req(f.world.ProfA, "GET", "/app/me", "").Body.Bytes(), &a)
	if a.Account.PinnedSections != nil {
		t.Errorf("nothing chosen yet: %v", a.Account.PinnedSections)
	}
	saved := a.Account.PrefsSaved
	rec := f.req(f.world.ProfA, "PUT", "/app/me/pinned-sections", `{"sections":["overview","labs","grades","discussion"]}`)
	_ = json.Unmarshal(rec.Body.Bytes(), &a)
	if rec.Code != http.StatusOK || len(a.Account.PinnedSections) != 4 || a.Account.PinnedSections[1] != "labs" {
		t.Fatalf("pin: %d %s", rec.Code, rec.Body)
	}
	if a.Account.PrefsSaved != saved {
		t.Errorf("pinning is not a language or theme save: %s", rec.Body)
	}
	a = acct{}
	_ = json.Unmarshal(f.req(f.world.ProfA, "GET", "/app/me", "").Body.Bytes(), &a)
	if len(a.Account.PinnedSections) != 4 || a.Account.PinnedSections[3] != "discussion" {
		t.Errorf("read back: %v", a.Account.PinnedSections)
	}
	for name, body := range map[string]string{
		"three":     `{"sections":["overview","labs","grades"]}`,
		"five":      `{"sections":["overview","labs","grades","discussion","quizzes"]}`,
		"duplicate": `{"sections":["overview","labs","labs","discussion"]}`,
		"unknown":   `{"sections":["overview","labs","settings","discussion"]}`,
		"empty":     `{}`,
	} {
		if rec := f.req(f.world.ProfA, "PUT", "/app/me/pinned-sections", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	// Another professor's choice is theirs; students and an impersonation cannot.
	_ = json.Unmarshal(f.req(f.world.ProfB, "GET", "/app/me", "").Body.Bytes(), &a)
	if a.Account.PinnedSections != nil {
		t.Errorf("another professor: %v", a.Account.PinnedSections)
	}
	ok := `{"sections":["overview","labs","grades","discussion"]}`
	st := f.world.StudentA
	f.setPassword(t, st.ID, "pin-password-1")
	student := f.signIn(t, st.Email, "pin-password-1", 1)[0]
	if rec := f.req(student, "PUT", "/app/me/pinned-sections", ok); rec.Code != http.StatusForbidden {
		t.Errorf("student: %d", rec.Code)
	}
	if rec := f.req(f.world.ImpersonatingA, "PUT", "/app/me/pinned-sections", ok); rec.Code != http.StatusForbidden {
		t.Errorf("impersonation: %d", rec.Code)
	}
}
