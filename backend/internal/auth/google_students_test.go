package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth/googlefake"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

func newStudentGoogleEnv(t *testing.T) *googleEnv {
	t.Helper()
	e := newGoogleEnv(t)
	mux := e.h.(*http.ServeMux)
	mux.Handle("POST /app/me/google/link", httpx.Handle(e.svc.RequireSession(e.svc.HandleGoogleLink)))
	mux.Handle("POST /app/me/google/reauth", httpx.Handle(e.svc.RequireSession(e.svc.HandleGoogleReauth)))
	mux.Handle("DELETE /app/me/google", httpx.Handle(e.svc.RequireSession(e.svc.HandleGoogleUnlink)))
	mux.Handle("POST /app/me/password", httpx.Handle(e.svc.RequireSession(e.svc.HandleChangePassword)))
	return e
}

func (e *googleEnv) exec(query string, args ...any) {
	e.t.Helper()
	if _, err := e.owner.Exec(context.Background(), query, args...); err != nil {
		e.t.Fatal(err)
	}
}

// class creates a class with the join code in a new institution.
func (e *googleEnv) class(code string) uuid.UUID {
	e.t.Helper()
	ctx := context.Background()
	q := dbq.New(e.owner)
	prof := e.account(db.RoleProfessor, "owner-"+code+"@example.test", testPassword)
	org, err := q.CreateOrg(ctx, dbq.CreateOrgParams{ID: db.NewID(), Name: "O", Slug: "o-" + uuid.NewString()[:8], Timezone: "Africa/Casablanca", LocaleDefault: "fr"})
	if err != nil {
		e.t.Fatal(err)
	}
	start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
	y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: org.ID, Label: "2025-2026", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
	if err != nil {
		e.t.Fatal(err)
	}
	sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: org.ID, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
	if err != nil {
		e.t.Fatal(err)
	}
	co, err := q.CreateCourse(ctx, dbq.CreateCourseParams{ID: db.NewID(), OwnerID: prof.ID, Title: "Algo", Language: "fr"})
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := q.CreateClass(ctx, dbq.CreateClassParams{ID: db.NewID(), OrgID: org.ID, CourseID: co.ID, SemesterID: sem.ID, OwnerID: prof.ID,
		Title: "L3", JoinCode: code, JoinEnabled: true, DefaultSessionMinutes: 120, DefaultLateAfterMinutes: 10, QrStepSeconds: 20, GradeRelease: "manual"}); err != nil {
		e.t.Fatal(err)
	}
	return org.ID
}

func sessionOf(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == CookieName && c.Value != "" {
			return c
		}
	}
	t.Fatalf("no session: %q", rec.Header().Get("Location"))
	return nil
}

func gmail(sub, email string) googlefake.User {
	return googlefake.User{Subject: sub, Email: email, EmailVerified: true, Name: "  Amal \x00 B "}
}

// own runs a link or re-authentication flow from a session.
func (e *googleEnv) own(path string, session *http.Cookie, u googlefake.User, atCallback *http.Cookie) string {
	e.t.Helper()
	rec := e.do("POST", path, `{}`, withCookie(session))
	if rec.Code != http.StatusOK {
		e.t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
	}
	var flow *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == googleCookie {
			flow = c
		}
	}
	authURL := jsonField(e.t, rec, "url")
	back, err := url.Parse(e.approve(authURL, u))
	if err != nil {
		e.t.Fatal(err)
	}
	res := e.do("GET", back.RequestURI(), "", func(r *http.Request) {
		r.AddCookie(flow)
		if atCallback != nil {
			r.AddCookie(atCallback)
		}
	})
	if hasSession(res) {
		e.t.Errorf("%s: the callback started a session", path)
	}
	return res.Header().Get("Location")
}

func (e *googleEnv) mails(to string) int {
	return e.count(`SELECT count(*) FROM jobs WHERE kind = 'send_email' AND payload->>'template' = 'google_linked' AND payload->>'to' = '` + to + `'`)
}

func TestGoogleStudentSignUp(t *testing.T) {
	e := newStudentGoogleEnv(t)
	org := e.class("ABCD2345")
	u := gmail("s-new", "new@gmail.com")

	wantError(t, e.signIn(u, `{}`), googleNeedClassLink)
	wantError(t, e.signIn(u, `{"join_code":"NOPE2345"}`), googleInvalidCode)
	e.exec(`INSERT INTO invites (id, org_id, email, locale, token_hash, expires_at, invited_by)
		SELECT gen_random_uuid(), $1, 'Invited@gmail.com', 'fr', '\x01', now() + interval '1 day', id FROM accounts LIMIT 1`, org)
	wantError(t, e.signIn(gmail("s-inv", "invited@gmail.com"), `{"join_code":"ABCD2345"}`), googleInvitePending)
	if n := e.count(`SELECT count(*) FROM accounts WHERE kind = 'student'`); n != 0 {
		t.Fatalf("%d students after refusals", n)
	}

	rec := e.signIn(u, `{"join_code":"abcd2345","locale":"ar"}`)
	if loc := rec.Header().Get("Location"); loc != "/join?code=ABCD2345" || !hasSession(rec) {
		t.Fatalf("signup: %q", loc)
	}
	if n := e.count(`SELECT count(*) FROM accounts WHERE kind = 'student' AND google_sub = 's-new' AND password_hash IS NULL
		AND email_verified_at IS NOT NULL AND display_name = 'Amal B' AND locale = 'ar' AND org_id = '` + org.String() + `'`); n != 1 {
		t.Error("account not as expected")
	}
	if n := e.count(`SELECT count(*) FROM audit_log WHERE action IN ('student.signed_up', 'auth.google_linked') AND org_id = '` + org.String() + `'`); n != 2 {
		t.Errorf("%d audit rows", n)
	}
	if e.mails("new@gmail.com") != 0 {
		t.Error("a new account was told of its link")
	}
	// Known afterwards, without a code.
	if rec := e.signIn(u, `{}`); rec.Header().Get("Location") != "/home" || !hasSession(rec) {
		t.Errorf("return: %q", rec.Header().Get("Location"))
	}
	// Google does not run this mailbox: the usual code verifies it.
	rec = e.signIn(googlefake.User{Subject: "s-other", Email: "x@school.test", EmailVerified: true}, `{"join_code":"ABCD2345"}`)
	if loc := rec.Header().Get("Location"); loc != "/verify-email?returnTo=%2Fjoin%3Fcode%3DABCD2345" || !hasSession(rec) {
		t.Errorf("unverified signup: %q", loc)
	}
	if n := e.count(`SELECT count(*) FROM jobs WHERE payload->>'template' = 'verify_email' AND payload->>'to' = 'x@school.test'`); n != 1 {
		t.Errorf("%d verification emails", n)
	}
}

func TestGoogleStudentSignInAndDeletion(t *testing.T) {
	e := newStudentGoogleEnv(t)
	e.account(db.RoleStudent, "a@gmail.com", testPassword)
	e.exec(`UPDATE accounts SET email_verified_at = now(), status = 'pending_deletion', deletion_requested_at = now() WHERE email = 'a@gmail.com'`)
	rec := e.signIn(gmail("s-a", "A@gmail.com"), `{}`)
	if rec.Header().Get("Location") != "/home" || !hasSession(rec) {
		t.Fatalf("own deletion: %q", rec.Header().Get("Location"))
	}
	if n := e.count(`SELECT count(*) FROM accounts WHERE email = 'a@gmail.com' AND status = 'active' AND google_sub = 's-a' AND password_hash IS NOT NULL`); n != 1 {
		t.Error("deletion not cancelled, or not linked with the password kept")
	}
	if e.mails("a@gmail.com") != 1 {
		t.Error("no link email")
	}
	e.exec(`UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now(), deletion_source = 'staff' WHERE email = 'a@gmail.com'`)
	wantError(t, e.signIn(gmail("s-a", "a@gmail.com"), `{}`), googleAccountDisabled)
	e.exec(`UPDATE accounts SET status = 'disabled', deletion_requested_at = NULL, deletion_source = NULL WHERE email = 'a@gmail.com'`)
	wantError(t, e.signIn(gmail("s-a", "a@gmail.com"), `{}`), googleAccountDisabled)
}

// An account whose address was never confirmed loses the password and the
// sessions of whoever opened it when Google proves the address.
func TestGoogleClaimsAnUnverifiedAccount(t *testing.T) {
	e := newStudentGoogleEnv(t)
	e.account(db.RoleStudent, "v@gmail.com", testPassword)
	old := sessionOf(t, e.login("v@gmail.com", testPassword))
	rec := e.signIn(gmail("s-v", "v@gmail.com"), `{}`)
	sessionOf(t, rec)
	if e.me(old).Code != http.StatusUnauthorized {
		t.Error("the earlier session survived")
	}
	if e.login("v@gmail.com", testPassword).Code != http.StatusUnauthorized {
		t.Error("the earlier password survived")
	}
}

func TestGoogleLinkReauthPasswordUnlink(t *testing.T) {
	e := newStudentGoogleEnv(t)
	e.account(db.RoleStudent, "l@school.test", testPassword)
	e.account(db.RoleStudent, "o@school.test", testPassword)
	me := sessionOf(t, e.login("l@school.test", testPassword))
	other := sessionOf(t, e.login("o@school.test", testPassword))
	u := googlefake.User{Subject: "s-l", Email: "L@school.test", EmailVerified: true}

	// The flow is bound to the session that started it.
	for _, at := range []*http.Cookie{nil, other} {
		if loc := e.own("/app/me/google/link", me, u, at); loc != "/account?google_error="+googleFailed {
			t.Errorf("foreign session: %q", loc)
		}
	}
	wrong := u
	wrong.Email = "o@school.test"
	if loc := e.own("/app/me/google/link", me, wrong, me); loc != "/account?google_error="+GoogleEmailMismatch {
		t.Errorf("other address: %q", loc)
	}
	if n := e.count(`SELECT count(*) FROM accounts WHERE google_sub IS NOT NULL`); n != 0 {
		t.Fatalf("%d linked by refusals", n)
	}
	if loc := e.own("/app/me/google/link", me, u, me); loc != "/account?google=linked" {
		t.Fatalf("link: %q", loc)
	}
	if e.sub("l@school.test") != "s-l" || e.mails("l@school.test") != 1 {
		t.Error("not linked, or not announced")
	}
	// With a password, the password re-authenticates.
	if rec := e.do("POST", "/app/me/google/reauth", `{}`, withCookie(me)); rec.Code != http.StatusBadRequest {
		t.Errorf("reauth with a password: %d", rec.Code)
	}
	if rec := e.do("DELETE", "/app/me/google", "", withCookie(me)); rec.Code != http.StatusNoContent || e.sub("l@school.test") != "" {
		t.Fatalf("unlink: %d %s", rec.Code, rec.Body)
	}

	// Google only.
	if loc := e.own("/app/me/google/link", me, u, me); loc != "/account?google=linked" {
		t.Fatalf("relink: %q", loc)
	}
	e.exec(`UPDATE accounts SET password_hash = NULL WHERE email = 'l@school.test'`)
	if rec := e.do("DELETE", "/app/me/google", "", withCookie(me)); rec.Code != http.StatusConflict {
		t.Errorf("unlink without a password: %d", rec.Code)
	}
	set := func() *httptest.ResponseRecorder {
		return e.do("POST", "/app/me/password", `{"new_password":"a-brand-new-password"}`, withCookie(me))
	}
	if rec := set(); rec.Code != http.StatusForbidden {
		t.Errorf("password without re-authentication: %d %s", rec.Code, rec.Body)
	}
	stranger := u
	stranger.Subject = "s-stranger"
	if loc := e.own("/app/me/google/reauth", me, stranger, me); loc != "/account?google_error="+GoogleAccountMismatch {
		t.Errorf("another identity: %q", loc)
	}
	if loc := e.own("/app/me/google/reauth", me, u, me); loc != "/account?google=reauthenticated" {
		t.Fatalf("reauth: %q", loc)
	}
	if rec := set(); rec.Code != http.StatusOK {
		t.Fatalf("set password: %d %s", rec.Code, rec.Body)
	}
	if e.login("l@school.test", "a-brand-new-password").Code != http.StatusOK {
		t.Error("the new password does not sign in")
	}
	// A Google identity belongs to one account.
	e.exec(`UPDATE accounts SET google_sub = NULL WHERE email = 'o@school.test'`)
	same := googlefake.User{Subject: "s-l", Email: "o@school.test", EmailVerified: true}
	if loc := e.own("/app/me/google/link", other, same, other); loc != "/account?google_error="+GoogleAccountMismatch {
		t.Errorf("identity of another account: %q", loc)
	}
}

func jsonField(t *testing.T, rec *httptest.ResponseRecorder, key string) string {
	t.Helper()
	var m map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	return m[key]
}

// Linking from a session with an authoritative identity claims a
// never-confirmed account but keeps that session; a re-authentication asks for
// a fresh sign-in and refuses an old auth_time.
func TestGoogleSignedInClaimAndFreshReauth(t *testing.T) {
	e := newStudentGoogleEnv(t)
	e.account(db.RoleStudent, "c@gmail.com", testPassword)
	me := sessionOf(t, e.login("c@gmail.com", testPassword))
	other := sessionOf(t, e.login("c@gmail.com", testPassword))
	u := gmail("s-c", "c@gmail.com")
	if loc := e.own("/app/me/google/link", me, u, me); loc != "/account?google=linked" {
		t.Fatalf("link: %q", loc)
	}
	if this, that := e.me(me).Code, e.me(other).Code; this != http.StatusOK || that != http.StatusUnauthorized {
		t.Errorf("sessions: this %d, other %d", this, that)
	}
	if n := e.count(`SELECT count(*) FROM accounts WHERE email = 'c@gmail.com' AND password_hash IS NULL AND email_verified_at IS NOT NULL`); n != 1 {
		t.Error("not claimed")
	}

	q, err := url.Parse(jsonField(t, e.do("POST", "/app/me/google/reauth", `{}`, withCookie(me)), "url"))
	if err != nil {
		t.Fatal(err)
	}
	if q.Query().Get("max_age") != "0" || q.Query().Get("login_hint") != "c@gmail.com" {
		t.Errorf("reauth request: %s", q.RawQuery)
	}
	authTime := func(at time.Time) {
		e.fake.Mutate = func(c map[string]any) { c["auth_time"] = at.Unix() }
	}
	authTime(time.Now().Add(-ReauthWindow - time.Minute))
	if loc := e.own("/app/me/google/reauth", me, u, me); loc != "/account?google_error="+googleFailed {
		t.Errorf("old auth_time: %q", loc)
	}
	authTime(time.Now())
	if loc := e.own("/app/me/google/reauth", me, u, me); loc != "/account?google=reauthenticated" {
		t.Errorf("fresh auth_time: %q", loc)
	}
}

// TestGoogleStudentArabicName (N-T01s): a Google name that is a valid Arabic
// name also fills display_name_ar; a Latin one leaves it null.
func TestGoogleStudentArabicName(t *testing.T) {
	e := newStudentGoogleEnv(t)
	e.class("ABCD2345")
	for _, c := range []struct{ sub, email, name, want string }{
		{"s-ar", "ar@gmail.com", "أمل  بنعلي", "أمل بنعلي"},
		{"s-latin", "latin@gmail.com", "Amal Benali", ""},
	} {
		u := googlefake.User{Subject: c.sub, Email: c.email, EmailVerified: true, Name: c.name}
		if rec := e.signIn(u, `{"join_code":"ABCD2345"}`); !hasSession(rec) {
			t.Fatalf("%s: %q", c.email, rec.Header().Get("Location"))
		}
		if n := e.count(`SELECT count(*) FROM accounts WHERE google_sub = '` + c.sub + `' AND coalesce(display_name_ar, '') = '` + c.want + `'`); n != 1 {
			t.Errorf("%s: display_name_ar not %q", c.email, c.want)
		}
	}
}
