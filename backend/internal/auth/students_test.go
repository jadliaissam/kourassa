package auth_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/datarights"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// studentFixture is the reset fixture plus the student routes and a class
// (join code) in each of the world's two orgs.
type studentFixture struct {
	*resetFixture
	codeA, codeB string
}

func newStudentFixture(t *testing.T) studentFixture {
	t.Helper()
	f := newResetFixture(t)
	reg := authz.NewRegistry(f.h.(*http.ServeMux), f.svc)
	reg.Handle("POST /public/classes/lookup", authz.Public, f.svc.HandleJoinLookup)
	reg.Handle("POST /public/students/signup", authz.Public, f.svc.HandleSignup)
	reg.Handle("POST /public/email/verify", authz.Public, f.svc.HandleVerifyLink)
	reg.Handle("POST /app/me/email/verify", authz.Self, f.svc.HandleVerifyCode)
	reg.Handle("POST /app/me/email/resend", authz.Self, f.svc.HandleVerifyResend)
	return studentFixture{f, newClass(t, f, f.world.A, "ABCD2345"), newClass(t, f, f.world.B, "WXYZ6789")}
}

func newClass(t *testing.T, f *resetFixture, tn testdb.Tenant, code string) string {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(f.owner)
	start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
	y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: tn.Org.ID, Label: "2025-2026", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
	if err != nil {
		t.Fatal(err)
	}
	sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: tn.Org.ID, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
	if err != nil {
		t.Fatal(err)
	}
	co, err := q.CreateCourse(ctx, dbq.CreateCourseParams{ID: db.NewID(), OwnerID: tn.Professor.ID, Title: "Algo", Language: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateClass(ctx, dbq.CreateClassParams{ID: db.NewID(), OrgID: tn.Org.ID, CourseID: co.ID, SemesterID: sem.ID, OwnerID: tn.Professor.ID,
		Title: "L3 " + code, JoinCode: code, JoinEnabled: true, DefaultSessionMinutes: 120, DefaultLateAfterMinutes: 10, QrStepSeconds: 20, GradeRelease: "manual"}); err != nil {
		t.Fatal(err)
	}
	return code
}

func (f studentFixture) signup(code, name, email, password string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(map[string]string{"code": code, "name": name, "email": email, "password": password, "locale": "ar"})
	return f.req(nil, "POST", "/public/students/signup", string(b))
}

// verifyMail is the latest verification email to `to`: its code and token.
func (f studentFixture) verifyMail(t *testing.T, to string) (code, token string, n int) {
	t.Helper()
	rows, err := f.owner.Query(context.Background(), `SELECT payload FROM jobs WHERE kind = 'send_email' AND payload->>'template' = 'verify_email' AND payload->>'to' = $1 ORDER BY created_at, id`, to)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var p struct {
			Locale string
			Data   map[string]string
		}
		if err := rows.Scan(&p); err != nil {
			t.Fatal(err)
		}
		if p.Locale != "ar" || !strings.HasPrefix(p.Data["url"], resetBase+"/verify-email#") {
			t.Fatalf("verify email %+v", p)
		}
		code, token, n = p.Data["code"], strings.TrimPrefix(p.Data["url"], resetBase+"/verify-email#"), n+1
	}
	return code, token, n
}

func sessionCookie(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.PlainCookieName && c.Value != "" {
			return c
		}
	}
	return nil
}

type meView struct {
	Account struct {
		Kind          string `json:"kind"`
		EmailVerified bool   `json:"email_verified"`
		ActiveOrgID   string `json:"active_org_id"`
		DisplayName   string `json:"display_name"`
	} `json:"account"`
}

func decodeMe(t *testing.T, rec *httptest.ResponseRecorder) meView {
	t.Helper()
	var v meView
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	return v
}

func TestStudentSignupVerifyLogin(t *testing.T) {
	f := newStudentFixture(t)
	w := f.world
	// The signup page's lookup.
	rec := f.req(nil, "POST", "/public/classes/lookup", `{"code":"abcd2345"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"class_title":"L3 ABCD2345"`) || !strings.Contains(rec.Body.String(), w.A.Org.Name) {
		t.Fatalf("lookup: %d %s", rec.Code, rec.Body)
	}
	if rec := f.req(nil, "POST", "/public/classes/lookup", `{"code":"AAAAAAAA"}`); rec.Code != http.StatusNotFound {
		t.Errorf("unknown code: %d", rec.Code)
	}

	rec = f.signup("ABCD2345", "  Amina   Benali ", "amina@etu.test", "a long password")
	if rec.Code != http.StatusCreated {
		t.Fatalf("signup: %d %s", rec.Code, rec.Body)
	}
	var signedUp int
	_ = f.owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = 'student.signed_up' AND org_id = $1`, w.A.Org.ID).Scan(&signedUp)
	if signedUp != 1 {
		t.Errorf("signup audited in the org: %d", signedUp)
	}
	me := decodeMe(t, rec)
	if me.Account.Kind != "student" || me.Account.EmailVerified || me.Account.ActiveOrgID != w.A.Org.ID.String() || me.Account.DisplayName != "Amina Benali" {
		t.Errorf("signed up: %+v", me)
	}
	cookie := sessionCookie(rec)
	if cookie == nil {
		t.Fatal("no session cookie")
	}
	code, _, n := f.verifyMail(t, "amina@etu.test")
	if n != 1 || len(code) != 6 {
		t.Fatalf("verify email: %q %d", code, n)
	}
	// Same address in the same org: taken.
	if rec := f.signup("ABCD2345", "Other", "AMINA@etu.test", "a long password"); rec.Code != http.StatusConflict || code0(rec) != "email_taken" {
		t.Errorf("taken: %d %s", rec.Code, rec.Body)
	}

	// A wrong code counts; the right one verifies.
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	if rec := f.req(cookie, "POST", "/app/me/email/verify", `{"code":"`+wrong+`"}`); rec.Code != http.StatusBadRequest || code0(rec) != "wrong_code" {
		t.Errorf("wrong code: %d %s", rec.Code, rec.Body)
	}
	rec = f.req(cookie, "POST", "/app/me/email/verify", `{"code":"`+code[:3]+` `+code[3:]+`"}`)
	if rec.Code != http.StatusOK || !decodeMe(t, rec).Account.EmailVerified {
		t.Fatalf("verify: %d %s", rec.Code, rec.Body)
	}
	if rec := f.req(cookie, "GET", "/app/me", ""); !decodeMe(t, rec).Account.EmailVerified {
		t.Errorf("/app/me after verifying: %s", rec.Body)
	}
	if rec := f.req(cookie, "POST", "/app/me/email/resend", ""); rec.Code != http.StatusConflict {
		t.Errorf("resend when verified: %d", rec.Code)
	}

	// Login with email and password.
	if rec := f.login("amina@etu.test", "a long password"); rec.Code != http.StatusOK || decodeMe(t, rec).Account.ActiveOrgID != w.A.Org.ID.String() {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	if rec := f.login("amina@etu.test", "wrong password!"); rec.Code != http.StatusUnauthorized {
		t.Errorf("wrong password: %d", rec.Code)
	}
}

// One account per address, whatever its kind or org (A-T01s): sign-up with a
// professor's, the admin's or another org's student address is refused, in any
// letter case, and two sign-ups at once give one account.
func TestSignupOneAccountPerEmail(t *testing.T) {
	f := newStudentFixture(t)
	w := f.world
	if rec := f.signup(f.codeA, "Amina", "amina@etu.test", "a long password"); rec.Code != http.StatusCreated {
		t.Fatalf("signup: %d %s", rec.Code, rec.Body)
	}
	for name, email := range map[string]string{
		"another org's student": "AMINA@etu.test",
		"a professor":           strings.ToUpper(w.B.Professor.Email),
		"the admin":             w.Admin.Email,
	} {
		rec := f.signup(f.codeB, "Other", email, "another password")
		if rec.Code != http.StatusConflict || code0(rec) != "email_taken" || sessionCookie(rec) != nil || strings.Contains(rec.Body.String(), w.A.Org.Name) {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}

	recs := make([]*httptest.ResponseRecorder, 2)
	var wg sync.WaitGroup
	for i, code := range []string{f.codeA, f.codeB} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			recs[i] = f.signup(code, "Race", "race@etu.test", "a long password")
		}()
	}
	wg.Wait()
	got := []int{recs[0].Code, recs[1].Code}
	slices.Sort(got)
	if !slices.Equal(got, []int{http.StatusCreated, http.StatusConflict}) {
		t.Errorf("two sign-ups at once: %v %s %s", got, recs[0].Body, recs[1].Body)
	}
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM accounts WHERE lower(email) = 'race@etu.test'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("accounts of the raced address: %d %v", n, err)
	}
}

func code0(rec *httptest.ResponseRecorder) string {
	var b struct{ Error struct{ Code string } }
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

func TestVerifyLinkResendAndAttempts(t *testing.T) {
	f := newStudentFixture(t)
	rec := f.signup("ABCD2345", "Yassine", "y@etu.test", "a long password")
	cookie := sessionCookie(rec)
	_, firstToken, _ := f.verifyMail(t, "y@etu.test")
	// Resend at once: throttled; a minute later: a new code, the old link spent.
	if rec := f.req(cookie, "POST", "/app/me/email/resend", ""); rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Errorf("resend at once: %d", rec.Code)
	}
	if _, err := f.owner.Exec(context.Background(), `UPDATE email_verifications SET created_at = now() - interval '2 minutes'`); err != nil {
		t.Fatal(err)
	}
	if rec := f.req(cookie, "POST", "/app/me/email/resend", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("resend: %d %s", rec.Code, rec.Body)
	}
	code, token, n := f.verifyMail(t, "y@etu.test")
	if n != 2 || token == firstToken {
		t.Fatalf("resent: %d", n)
	}
	if rec := f.req(nil, "POST", "/public/email/verify", `{"token":"`+firstToken+`"}`); rec.Code != http.StatusGone {
		t.Errorf("old link: %d %s", rec.Code, rec.Body)
	}
	// Five wrong codes spend the code.
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	for range 5 {
		f.req(cookie, "POST", "/app/me/email/verify", `{"code":"`+wrong+`"}`)
	}
	if rec := f.req(cookie, "POST", "/app/me/email/verify", `{"code":"`+code+`"}`); rec.Code != http.StatusGone || code0(rec) != "verify_expired" {
		t.Errorf("after 5 wrong codes: %d %s", rec.Code, rec.Body)
	}
	// The link still works, without a session (another browser).
	if rec := f.req(nil, "POST", "/public/email/verify", `{"token":"`+token+`"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("link: %d %s", rec.Code, rec.Body)
	}
	if rec := f.req(cookie, "GET", "/app/me", ""); !decodeMe(t, rec).Account.EmailVerified {
		t.Error("not verified after the link")
	}
	if rec := f.req(nil, "POST", "/public/email/verify", `{"token":"`+token+`"}`); rec.Code != http.StatusGone {
		t.Errorf("link twice: %d", rec.Code)
	}
	if rec := f.req(nil, "POST", "/public/email/verify", `{"token":"nope"}`); rec.Code != http.StatusNotFound {
		t.Errorf("unknown link: %d", rec.Code)
	}
	// A day's cap on wrong codes, across resends.
	rec = f.signup("ABCD2345", "Guess", "guess@etu.test", "a long password")
	guess := sessionCookie(rec)
	if _, err := f.owner.Exec(context.Background(), `UPDATE email_verifications SET attempts = 4 WHERE account_id = (SELECT id FROM accounts WHERE email = 'guess@etu.test')`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(context.Background(), `INSERT INTO email_verifications (id, account_id, code_hash, token_hash, attempts, expires_at, used_at)
		SELECT gen_random_uuid(), id, '\x00', decode(md5(random()::text) || md5(random()::text), 'hex'), 16, now(), now() FROM accounts WHERE email = 'guess@etu.test'`); err != nil {
		t.Fatal(err)
	}
	guessCode, _, _ := f.verifyMail(t, "guess@etu.test")
	if rec := f.req(guess, "POST", "/app/me/email/verify", `{"code":"`+guessCode+`"}`); rec.Code != http.StatusTooManyRequests || code0(rec) != "verify_locked" {
		t.Errorf("daily cap: %d %s", rec.Code, rec.Body)
	}
	// An expired code.
	rec = f.signup("ABCD2345", "Late", "late@etu.test", "a long password")
	late := sessionCookie(rec)
	lateCode, _, _ := f.verifyMail(t, "late@etu.test")
	if _, err := f.owner.Exec(context.Background(), `UPDATE email_verifications SET expires_at = now() - interval '1 second' WHERE used_at IS NULL`); err != nil {
		t.Fatal(err)
	}
	if rec := f.req(late, "POST", "/app/me/email/verify", `{"code":"`+lateCode+`"}`); rec.Code != http.StatusGone {
		t.Errorf("expired code: %d", rec.Code)
	}
}

func TestSignupRefusals(t *testing.T) {
	f := newStudentFixture(t)
	ctx := context.Background()
	for name, tc := range map[string]struct{ code, name, email, pw, want string }{
		"unknown code": {"AAAAAAAA", "N", "a@etu.test", "a long password", "invalid_code"},
		"short code":   {"ABC", "N", "a@etu.test", "a long password", "invalid_code"},
		"no name":      {"ABCD2345", "   ", "a@etu.test", "a long password", "invalid_name"},
		"bad email":    {"ABCD2345", "N", "not an email", "a long password", "invalid_email"},
		"weak":         {"ABCD2345", "N", "a@etu.test", "short", "weak_password"},
	} {
		if rec := f.signup(tc.code, tc.name, tc.email, tc.pw); code0(rec) != tc.want {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// Joining closed, or the class archived: the code no longer opens it.
	for _, q := range []string{`UPDATE classes SET join_enabled = false WHERE join_code = 'ABCD2345'`,
		`UPDATE classes SET join_enabled = true, archived_at = now() WHERE join_code = 'ABCD2345'`} {
		if _, err := f.owner.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
		if rec := f.signup("ABCD2345", "N", "a@etu.test", "a long password"); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d", q, rec.Code)
		}
	}
	// The per-IP limit.
	var last *httptest.ResponseRecorder
	for i := range 12 {
		b := fmt.Sprintf(`{"code":"WXYZ6789","name":"N","email":"r%d@etu.test","password":"x"}`, i)
		r := httptest.NewRequest("POST", "/public/students/signup", strings.NewReader(b))
		r.RemoteAddr = "198.51.100.7:1"
		r.Header.Set("Content-Type", "application/json")
		last = httptest.NewRecorder()
		f.h.ServeHTTP(last, r)
	}
	if last.Code != http.StatusTooManyRequests {
		t.Errorf("rate limit: %d", last.Code)
	}
}

func TestStudentPasswordReset(t *testing.T) {
	f := newStudentFixture(t)
	f.signup("ABCD2345", "Sara", "sara@etu.test", "a long password")
	f.forgot("sara@etu.test")
	tokens := f.resetTokens(t, "sara@etu.test")
	if len(tokens) != 1 {
		t.Fatalf("%d reset links", len(tokens))
	}
	if rec := f.reset(tokens[0], "a brand new password"); rec.Code != http.StatusNoContent {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	rec := f.login("sara@etu.test", "a brand new password")
	if rec.Code != http.StatusOK || !decodeMe(t, rec).Account.EmailVerified {
		t.Errorf("login with the new password (and the address now verified): %d %s", rec.Code, rec.Body)
	}
}

// TestPasswordResetCancelsDeletion (M1-T23b, owner's decision): a student
// frozen for deletion gets a reset link and the reset gives the account
// back, within the 7 days; after them, no link, and an earlier link no
// longer works (the purge may have begun).
func TestPasswordResetCancelsDeletion(t *testing.T) {
	f := newStudentFixture(t)
	ctx := context.Background()
	freeze := func(email, ago string) {
		t.Helper()
		if _, err := f.owner.Exec(ctx, `UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now() - $2::interval WHERE email = $1 AND kind = 'student'`, email, ago); err != nil {
			t.Fatal(err)
		}
	}
	status := func(email string) string {
		t.Helper()
		var s string
		if err := f.owner.QueryRow(ctx, `SELECT status FROM accounts WHERE email = $1 AND kind = 'student'`, email).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}

	f.signup("ABCD2345", "Sara", "sara@etu.test", "a long password")
	freeze("sara@etu.test", "1 day")
	f.forgot("sara@etu.test")
	tokens := f.resetTokens(t, "sara@etu.test")
	if len(tokens) != 1 {
		t.Fatalf("%d reset links for a frozen student", len(tokens))
	}
	if rec := f.reset(tokens[0], "a brand new password"); rec.Code != http.StatusNoContent {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	var cancelled int
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'student.deletion_cancelled' AND meta->>'by' = 'password_reset' AND org_id IS NOT NULL`).Scan(&cancelled)
	if s := status("sara@etu.test"); s != "active" || cancelled != 1 {
		t.Errorf("after the reset: %s, %d audit", s, cancelled)
	}
	if rec := f.login("sara@etu.test", "a brand new password"); rec.Code != http.StatusOK {
		t.Errorf("login: %d %s", rec.Code, rec.Body)
	}

	// A link asked within the 7 days, used after them: refused, still frozen.
	f.signup("ABCD2345", "Nora", "nora@etu.test", "a long password")
	freeze("nora@etu.test", "6 days")
	f.forgot("nora@etu.test")
	tokens = f.resetTokens(t, "nora@etu.test")
	if len(tokens) != 1 {
		t.Fatalf("%d reset links for Nora", len(tokens))
	}
	freeze("nora@etu.test", "7 days 30 seconds")
	if rec := f.reset(tokens[0], "a brand new password"); rec.Code != http.StatusNotFound {
		t.Errorf("a reset after the 7 days: %d %s", rec.Code, rec.Body)
	}
	if s := status("nora@etu.test"); s != "pending_deletion" {
		t.Errorf("Nora after a late reset: %s", s)
	}
	// Past the 7 days, no new link.
	if _, err := f.owner.Exec(ctx, `DELETE FROM jobs`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `DELETE FROM password_resets`); err != nil {
		t.Fatal(err)
	}
	f.forgot("nora@etu.test")
	if tokens := f.resetTokens(t, "nora@etu.test"); len(tokens) != 0 {
		t.Errorf("%d links after the 7 days", len(tokens))
	}
}

// TestStaffDeletionStaysScheduled (DR-T03s): no route schedules a staff
// deletion any more, but one already pending keeps its rules: the login
// fails like a wrong password (audited deletion_scheduled) and never
// cancels it, "mot de passe oublié" sends no link, and the sweeper purges
// the account after the grace.
func TestStaffDeletionStaysScheduled(t *testing.T) {
	f := newStudentFixture(t)
	ctx := context.Background()
	f.signup("ABCD2345", "Lina", "lina@etu.test", "a long password")
	var id uuid.UUID
	if err := f.owner.QueryRow(ctx, `UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now() - interval '1 day', deletion_source = 'staff'
		WHERE email = 'lina@etu.test' AND kind = 'student' RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if rec := f.login("lina@etu.test", "a long password"); rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "invalid_credentials") {
		t.Errorf("login: %d %s", rec.Code, rec.Body)
	}
	var failed int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'auth.login_failed' AND target_id = $1 AND meta->>'reason' = 'deletion_scheduled'`, id).Scan(&failed); err != nil || failed != 1 {
		t.Errorf("audit: %d %v", failed, err)
	}
	if _, err := f.owner.Exec(ctx, `DELETE FROM jobs`); err != nil {
		t.Fatal(err)
	}
	f.forgot("lina@etu.test")
	if tokens := f.resetTokens(t, "lina@etu.test"); len(tokens) != 0 {
		t.Errorf("%d reset links for a staff deletion", len(tokens))
	}
	var status string
	var source *string
	if err := f.owner.QueryRow(ctx, `SELECT status, deletion_source FROM accounts WHERE id = $1`, id).Scan(&status, &source); err != nil || status != "pending_deletion" || source == nil || *source != "staff" {
		t.Fatalf("still scheduled: %s %v %v", status, source, err)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET deletion_requested_at = now() - interval '7 days 2 minutes' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := datarights.New(f.api, datarights.Config{}).PurgeDue(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM accounts WHERE id = $1`, id).Scan(&n); err != nil || n != 0 {
		t.Errorf("not purged: %d %v", n, err)
	}
}

// TestSignupNames (N-T01s): the signup takes the Latin name and an optional
// Arabic one; the signup, /app/me and login answers carry both stored names;
// each script's errors.
func TestSignupNames(t *testing.T) {
	f := newStudentFixture(t)
	post := func(body map[string]string) *httptest.ResponseRecorder {
		b, _ := json.Marshal(body)
		return f.req(nil, "POST", "/public/students/signup", string(b))
	}
	base := func(name, nameAr string) map[string]string {
		return map[string]string{"code": "ABCD2345", "name": name, "name_ar": nameAr, "email": "names@etu.test", "password": "a long password", "locale": "ar"}
	}
	for _, c := range []struct{ name, nameAr, want string }{
		{"Amina 2", "", "name_not_latin"},
		{"أمينة", "", "name_not_latin"},
		{"Amina", "Amina", "name_ar_not_arabic"},
		{"Amina", "أمينة 2", "name_ar_not_arabic"},
	} {
		if rec := post(base(c.name, c.nameAr)); code0(rec) != c.want {
			t.Errorf("%q %q: %d %s, want %s", c.name, c.nameAr, rec.Code, rec.Body, c.want)
		}
	}
	type names struct {
		Account struct {
			DisplayName   string  `json:"display_name"`
			DisplayNameAr *string `json:"display_name_ar"`
		} `json:"account"`
	}
	check := func(what string, rec *httptest.ResponseRecorder) {
		t.Helper()
		var v names
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil || v.Account.DisplayName != "Amina Benali" ||
			v.Account.DisplayNameAr == nil || *v.Account.DisplayNameAr != "أمينة بنعلي" {
			t.Errorf("%s: %d %s", what, rec.Code, rec.Body)
		}
	}
	rec := post(base(" Amina  Benali", "أمينة  بنعـلي "))
	if rec.Code != http.StatusCreated {
		t.Fatalf("signup: %d %s", rec.Code, rec.Body)
	}
	check("signup", rec)
	check("me", f.req(sessionCookie(rec), "GET", "/app/me", ""))
	check("login", f.req(nil, "POST", "/app/auth/login", `{"email":"names@etu.test","password":"a long password"}`))

	// No Arabic name: null.
	b := base("Badr", "")
	b["email"] = "badr@etu.test"
	var v names
	if rec := post(b); json.Unmarshal(rec.Body.Bytes(), &v) != nil || rec.Code != http.StatusCreated || v.Account.DisplayNameAr != nil {
		t.Errorf("no Arabic name: %d %s", rec.Code, rec.Body)
	}
	// The older single fields leave the parts null.
	var p partsView
	if rec := f.req(sessionCookie(rec), "GET", "/app/me", ""); json.Unmarshal(rec.Body.Bytes(), &p) != nil || p.Account.FirstName != nil || p.Account.FirstNameAr != nil {
		t.Errorf("single fields: parts %s", rec.Body)
	}
}

// partsView is an account answer's names with their parts (NM-T01s).
type partsView struct {
	Account struct {
		DisplayName   string  `json:"display_name"`
		DisplayNameAr *string `json:"display_name_ar"`
		FirstName     *string `json:"first_name"`
		LastName      *string `json:"last_name"`
		FirstNameAr   *string `json:"first_name_ar"`
		LastNameAr    *string `json:"last_name_ar"`
	} `json:"account"`
}

func (v partsView) String() string {
	d := func(p *string) string {
		if p == nil {
			return "<nil>"
		}
		return *p
	}
	a := v.Account
	return strings.Join([]string{a.DisplayName, d(a.DisplayNameAr), d(a.FirstName), d(a.LastName), d(a.FirstNameAr), d(a.LastNameAr)}, "|")
}

// TestSignupNameParts (NM-T01s): the signup takes the four parts, stores
// them with the composed full names, answers with them (signup, /app/me,
// login); the Arabic pair is optional but both or neither; per-part errors.
func TestSignupNameParts(t *testing.T) {
	const arF, arL = "أمينة", "بنعلي"
	f := newStudentFixture(t)
	post := func(email string, kv ...string) *httptest.ResponseRecorder {
		body := map[string]string{"code": "ABCD2345", "email": email, "password": "a long password", "locale": "fr"}
		for i := 0; i+1 < len(kv); i += 2 {
			body[kv[i]] = kv[i+1]
		}
		b, _ := json.Marshal(body)
		return f.req(nil, "POST", "/public/students/signup", string(b))
	}
	for _, c := range []struct {
		kv   []string
		want string
	}{
		{[]string{"first_name", "Amina"}, "invalid_last_name"},
		{[]string{"first_name", "Amina 2", "last_name", "Benali"}, "first_name_not_latin"},
		{[]string{"first_name", "Amina", "last_name", arL}, "last_name_not_latin"},
		{[]string{"first_name", "Amina", "last_name", "Benali", "first_name_ar", arF}, "invalid_last_name_ar"},
		{[]string{"first_name", "Amina", "last_name", "Benali", "last_name_ar", arL}, "invalid_first_name_ar"},
		{[]string{"first_name", "Amina", "last_name", "Benali", "first_name_ar", "Amina", "last_name_ar", arL}, "first_name_ar_not_arabic"},
		{[]string{"first_name", strings.Repeat("a", 101), "last_name", "Benali"}, "invalid_first_name"},
		// Parts sent: the single name is ignored, so a missing part still fails.
		{[]string{"name", "Amina Benali", "last_name", "Benali"}, "invalid_first_name"},
	} {
		if rec := post("parts-err@etu.test", c.kv...); code0(rec) != c.want {
			t.Errorf("%v: %d %s, want %s", c.kv, rec.Code, rec.Body, c.want)
		}
	}
	want := "Amina Benali|" + arF + " " + arL + "|Amina|Benali|" + arF + "|" + arL
	check := func(what string, rec *httptest.ResponseRecorder) {
		t.Helper()
		var v partsView
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil || v.String() != want {
			t.Errorf("%s: %d %s", what, rec.Code, rec.Body)
		}
	}
	rec := post("parts@etu.test", "first_name", " Amina ", "last_name", "Benali", "first_name_ar", arF, "last_name_ar", arL)
	if rec.Code != http.StatusCreated {
		t.Fatalf("signup: %d %s", rec.Code, rec.Body)
	}
	check("signup", rec)
	check("me", f.req(sessionCookie(rec), "GET", "/app/me", ""))
	check("login", f.req(nil, "POST", "/app/auth/login", `{"email":"parts@etu.test","password":"a long password"}`))

	// Latin parts only: no Arabic name.
	var v partsView
	rec = post("parts-latin@etu.test", "first_name", "Badr", "last_name", "Alaoui", "first_name_ar", "", "last_name_ar", "")
	if json.Unmarshal(rec.Body.Bytes(), &v) != nil || rec.Code != http.StatusCreated || v.String() != "Badr Alaoui|<nil>|Badr|Alaoui|<nil>|<nil>" {
		t.Errorf("latin only: %d %s", rec.Code, rec.Body)
	}
}
