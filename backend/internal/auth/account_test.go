package auth_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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

// TestAppInstalled (docs/specs/mobile.md "Install prompt"): any account says
// it has the Android app, the first date stays, it can be cleared, and an
// impersonation cannot change it.
func TestAppInstalled(t *testing.T) {
	f := newResetFixture(t)
	type acct struct {
		Account struct {
			AppInstalled bool `json:"app_installed"`
		} `json:"account"`
	}
	read := func(c *http.Cookie) bool {
		var a acct
		_ = json.Unmarshal(f.req(c, "GET", "/app/me", "").Body.Bytes(), &a)
		return a.Account.AppInstalled
	}
	if read(f.world.ProfA) {
		t.Fatal("not said yet")
	}
	rec := f.req(f.world.ProfA, "PUT", "/app/me/app-installed", `{"installed":true}`)
	var a acct
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &a) != nil || !a.Account.AppInstalled || !read(f.world.ProfA) {
		t.Fatalf("set: %d %s", rec.Code, rec.Body)
	}
	var first time.Time
	at := func() time.Time {
		t.Helper()
		var v time.Time
		if err := f.owner.QueryRow(context.Background(), `SELECT app_installed_at FROM accounts WHERE id = $1`, f.world.A.Professor.ID).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	first = at()
	f.req(f.world.ProfA, "PUT", "/app/me/app-installed", `{"installed":true}`)
	if !at().Equal(first) {
		t.Error("the first date stays")
	}
	if read(f.world.ProfB) {
		t.Error("another account's is its own")
	}
	if rec := f.req(f.world.ProfA, "PUT", "/app/me/app-installed", `{}`); rec.Code != http.StatusBadRequest {
		t.Errorf("empty: %d", rec.Code)
	}
	if rec := f.req(f.world.ImpersonatingA, "PUT", "/app/me/app-installed", `{"installed":false}`); rec.Code != http.StatusForbidden {
		t.Errorf("impersonation: %d", rec.Code)
	}
	st := f.world.StudentA
	f.setPassword(t, st.ID, "app-password-1")
	student := f.signIn(t, st.Email, "app-password-1", 1)[0]
	if rec := f.req(student, "PUT", "/app/me/app-installed", `{"installed":true}`); rec.Code != http.StatusOK || !read(student) {
		t.Errorf("student: %d %s", rec.Code, rec.Body)
	}
	if rec := f.req(f.world.ProfA, "PUT", "/app/me/app-installed", `{"installed":false}`); rec.Code != http.StatusOK || read(f.world.ProfA) {
		t.Errorf("clear: %d %s", rec.Code, rec.Body)
	}
}

// TestProfessorNameParts (NM-T01s): PUT /app/me/name takes the four parts,
// composes the full names, answers with the parts; a pair not sent is kept;
// the Arabic pair is cleared with "" for both; an older client's
// display_name that changes the full name drops the Latin parts; the audit
// names the changed columns only.
func TestProfessorNameParts(t *testing.T) {
	const arF, arL = "نادية", "بناني"
	f := newResetFixture(t)
	put := func(body string) (partsView, *httptest.ResponseRecorder) {
		t.Helper()
		var v partsView
		rec := f.req(f.world.ProfA, "PUT", "/app/me/name", body)
		_ = json.Unmarshal(rec.Body.Bytes(), &v)
		return v, rec
	}
	lastAudit := func() string {
		t.Helper()
		var meta string
		if err := f.owner.QueryRow(context.Background(), `SELECT meta::text FROM audit_log WHERE action = 'auth.name_changed' AND actor_id = $1
			ORDER BY at DESC, id DESC LIMIT 1`, f.world.A.Professor.ID).Scan(&meta); err != nil {
			t.Fatal(err)
		}
		return meta
	}
	v, rec := put(`{"first_name":" Nadia ","last_name":"Bennani","first_name_ar":"` + arF + `","last_name_ar":"` + arL + `"}`)
	if rec.Code != http.StatusOK || v.String() != "Nadia Bennani|"+arF+" "+arL+"|Nadia|Bennani|"+arF+"|"+arL {
		t.Fatalf("set: %d %s", rec.Code, rec.Body)
	}
	if m := lastAudit(); strings.Contains(m, "Nadia") || !strings.Contains(m, "first_name_ar") {
		t.Errorf("audit: %s", m)
	}
	var me partsView
	_ = json.Unmarshal(f.req(f.world.ProfA, "GET", "/app/me", "").Body.Bytes(), &me)
	if me.String() != v.String() {
		t.Errorf("me: %s", me)
	}
	// The Latin pair only: the Arabic one is kept.
	if v, rec = put(`{"first_name":"Nadia","last_name":"El Idrissi"}`); v.String() != "Nadia El Idrissi|"+arF+" "+arL+"|Nadia|El Idrissi|"+arF+"|"+arL {
		t.Errorf("latin pair: %d %s", rec.Code, rec.Body)
	}
	// "" for both Arabic parts clears the Arabic name.
	if v, rec = put(`{"first_name_ar":"","last_name_ar":""}`); v.String() != "Nadia El Idrissi|<nil>|Nadia|El Idrissi|<nil>|<nil>" {
		t.Errorf("clear: %d %s", rec.Code, rec.Body)
	}
	for body, code := range map[string]string{
		`{"first_name":"Nadia"}`:                                 "invalid_last_name",
		`{"first_name_ar":"` + arF + `"}`:                        "invalid_last_name_ar",
		`{"first_name":"Nadia","last_name":"` + arL + `"}`:       "last_name_not_latin",
		`{"first_name_ar":"Nadia","last_name_ar":"` + arL + `"}`: "first_name_ar_not_arabic",
		`{"first_name":3,"last_name":"Bennani"}`:                 "",
	} {
		if _, rec := put(body); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), code) {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
	// An older client changes the full name: the Latin parts go.
	if v, rec = put(`{"display_name":"Nadia Bennani"}`); v.String() != "Nadia Bennani|<nil>|<nil>|<nil>|<nil>|<nil>" {
		t.Errorf("single field: %d %s", rec.Code, rec.Body)
	}
	if m := lastAudit(); m != `{"fields": ["display_name", "first_name", "last_name"]}` {
		t.Errorf("single field's audit: %s", m)
	}
	// Under impersonation the save is refused.
	if rec := f.req(f.world.ImpersonatingA, "PUT", "/app/me/name", `{"first_name":"A","last_name":"B"}`); rec.Code != http.StatusForbidden {
		t.Errorf("impersonation: %d", rec.Code)
	}
}

// TestProfessorNames (UX12-T07s): a professor sets their own Latin and
// Arabic names (the Account page's "Nom affiché"), by the names rules; an
// unchanged save writes nothing; a change is audited with the fields' names
// only; another professor is untouched; students and an impersonation are
// refused.
func TestProfessorNames(t *testing.T) {
	f := newResetFixture(t)
	type acct struct {
		Account struct {
			DisplayName   string  `json:"display_name"`
			DisplayNameAr *string `json:"display_name_ar"`
		} `json:"account"`
	}
	audits := func() (n int, meta string) {
		t.Helper()
		if err := f.owner.QueryRow(context.Background(), `SELECT count(*), coalesce(max(meta::text), '') FROM audit_log WHERE action = 'auth.name_changed' AND actor_id = $1 AND target_id = $1`, f.world.A.Professor.ID).Scan(&n, &meta); err != nil {
			t.Fatal(err)
		}
		return n, meta
	}
	var a acct
	rec := f.req(f.world.ProfA, "PUT", "/app/me/name", `{"display_name":"  Nadia   Bennani ","display_name_ar":"نادية بناني"}`)
	_ = json.Unmarshal(rec.Body.Bytes(), &a)
	if rec.Code != http.StatusOK || a.Account.DisplayName != "Nadia Bennani" || a.Account.DisplayNameAr == nil || *a.Account.DisplayNameAr != "نادية بناني" {
		t.Fatalf("set: %d %s", rec.Code, rec.Body)
	}
	if n, meta := audits(); n != 1 || meta != `{"fields": ["display_name", "display_name_ar"]}` {
		t.Errorf("audit: %d %s", n, meta)
	}
	a = acct{}
	_ = json.Unmarshal(f.req(f.world.ProfA, "GET", "/app/me", "").Body.Bytes(), &a)
	if a.Account.DisplayName != "Nadia Bennani" || a.Account.DisplayNameAr == nil {
		t.Errorf("read back: %+v", a.Account)
	}
	// Unchanged (the Arabic name absent keeps it): nothing written.
	if rec := f.req(f.world.ProfA, "PUT", "/app/me/name", `{"display_name":"Nadia Bennani"}`); rec.Code != http.StatusOK {
		t.Fatalf("unchanged: %d %s", rec.Code, rec.Body)
	}
	if n, _ := audits(); n != 1 {
		t.Errorf("an unchanged save is audited: %d", n)
	}
	// null clears the Arabic name.
	a = acct{}
	rec = f.req(f.world.ProfA, "PUT", "/app/me/name", `{"display_name":"Nadia Bennani","display_name_ar":null}`)
	_ = json.Unmarshal(rec.Body.Bytes(), &a)
	if rec.Code != http.StatusOK || a.Account.DisplayNameAr != nil {
		t.Errorf("clear: %d %s", rec.Code, rec.Body)
	}
	if n, meta := audits(); n != 2 || !strings.Contains(meta, "display_name_ar") || strings.Contains(meta, "Nadia") {
		t.Errorf("clear's audit: %d %s", n, meta)
	}
	for name, c := range map[string]struct{ body, code string }{
		"empty":     {`{"display_name":""}`, "invalid_name"},
		"not latin": {`{"display_name":"نادية"}`, "name_not_latin"},
		"digit":     {`{"display_name":"Nadia 2"}`, "name_not_latin"},
		"ar latin":  {`{"display_name":"Nadia Bennani","display_name_ar":"Nadia"}`, "name_ar_not_arabic"},
		"ar number": {`{"display_name":"Nadia Bennani","display_name_ar":3}`, "invalid_name_ar"},
		"bidi mark": {`{"display_name":"Nadia\u202eBennani"}`, "invalid_name"},
		"unknown":   {`{"display_name":"Nadia Bennani","phone":"0600000000"}`, ""},
	} {
		rec := f.req(f.world.ProfA, "PUT", "/app/me/name", c.body)
		if rec.Code != http.StatusBadRequest || (c.code != "" && !strings.Contains(rec.Body.String(), c.code)) {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// Another professor is untouched.
	a = acct{}
	_ = json.Unmarshal(f.req(f.world.ProfB, "GET", "/app/me", "").Body.Bytes(), &a)
	if a.Account.DisplayName == "Nadia Bennani" {
		t.Errorf("another professor changed: %+v", a.Account)
	}
	ok := `{"display_name":"Someone Else"}`
	st := f.world.StudentA
	f.setPassword(t, st.ID, "name-password-1")
	student := f.signIn(t, st.Email, "name-password-1", 1)[0]
	if rec := f.req(student, "PUT", "/app/me/name", ok); rec.Code != http.StatusForbidden {
		t.Errorf("student: %d", rec.Code)
	}
	if rec := f.req(f.world.ImpersonatingA, "PUT", "/app/me/name", ok); rec.Code != http.StatusForbidden {
		t.Errorf("impersonation: %d", rec.Code)
	}
	if n, _ := audits(); n != 2 {
		t.Errorf("a refused save is audited: %d", n)
	}
}
