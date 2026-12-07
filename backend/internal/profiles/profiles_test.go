package profiles_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/profiles"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

// memStore is a bucket in memory (as in the feedback tests).
type memStore struct {
	mu   sync.Mutex
	objs map[string]files.Object
}

func (s *memStore) PresignPut(key string, _ int64, ct string, ttl time.Duration) files.Presigned {
	return files.Presigned{Method: "PUT", URL: "mem://" + key, Headers: map[string]string{"Content-Type": ct}, ExpiresAt: time.Now().Add(ttl)}
}
func (s *memStore) PresignGet(key string, _ time.Duration, _ string) string { return "mem://" + key }
func (s *memStore) PresignMedia(key string, _ time.Time, _ time.Duration, _ string) string {
	return "mem://" + key
}
func (s *memStore) Put(_ context.Context, key string, data []byte, ct string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objs[key] = files.Object{Size: int64(len(data)), ContentType: ct}
	return nil
}
func (s *memStore) Stat(_ context.Context, key string) (files.Object, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.objs[key]
	if !ok {
		return files.Object{}, files.ErrNotFound
	}
	return o, nil
}
func (s *memStore) Open(context.Context, string) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(nil)), nil
}
func (s *memStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.objs, key)
	return nil
}

type fixture struct {
	h     http.Handler
	owner *pgxpool.Pool
	api   *pgxpool.Pool
	svc   *auth.Service
	world *authztest.World
	store *memStore
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	reg.Handle("POST /app/auth/login", authz.Public, svc.HandleLogin)
	store := &memStore{objs: map[string]files.Object{}}
	fs := files.New(api, store, files.Limits{MaxBytes: 25 << 20, Types: config.DefaultUploadTypes})
	fs.Routes(reg)
	profiles.New(api, fs).Routes(reg)
	return fixture{h: mux, owner: owner, api: api, svc: svc, world: authztest.NewWorld(t, svc, owner), store: store}
}

func (f fixture) do(method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, body, c)
}

func errCode(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

func profileOf(t *testing.T, rec *httptest.ResponseRecorder) profiles.Profile {
	t.Helper()
	var b struct{ Profile profiles.Profile }
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	return b.Profile
}

// student is a new verified student of org with a password, signed in.
func (f fixture) student(t *testing.T, org uuid.UUID, email string) (*http.Cookie, dbq.Account) {
	t.Helper()
	ctx := context.Background()
	hash, err := f.svc.HashPassword(ctx, "a long password")
	if err != nil {
		t.Fatal(err)
	}
	acct, err := dbq.New(f.owner).CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &org, Email: email, DisplayName: "Étudiant"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET email_verified_at = now(), password_hash = $2 WHERE id = $1`, acct.ID, hash); err != nil {
		t.Fatal(err)
	}
	sess, _, err := f.svc.StartSession(ctx, acct, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: auth.CookieName, Value: sess.Token}, acct
}

// lastCode is the code in the newest institutional_email message to `to`.
func (f fixture) lastCode(t *testing.T, to string) string {
	t.Helper()
	var code string
	err := f.owner.QueryRow(context.Background(), `SELECT payload->'data'->>'code' FROM jobs
		WHERE kind = 'send_email' AND payload->>'template' = 'institutional_email' AND payload->>'to' = $1 ORDER BY created_at DESC LIMIT 1`, to).Scan(&code)
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// sinceCooldown moves the student's codes back past the resend throttle.
func (f fixture) sinceCooldown(t *testing.T, acct uuid.UUID) {
	t.Helper()
	if _, err := f.owner.Exec(context.Background(), `UPDATE institutional_email_codes SET created_at = created_at - interval '2 minutes' WHERE account_id = $1`, acct); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) verifyEmail(t *testing.T, c *http.Cookie, acct uuid.UUID, email string) *httptest.ResponseRecorder {
	t.Helper()
	f.sinceCooldown(t, acct)
	if rec := f.do("POST", "/app/me/institutional-email", fmt.Sprintf(`{"email":%q}`, email), c); rec.Code != http.StatusAccepted {
		t.Fatalf("add email: %d %s", rec.Code, rec.Body)
	}
	return f.do("POST", "/app/me/institutional-email/verify", fmt.Sprintf(`{"code":%q}`, f.lastCode(t, strings.ToLower(email))), c)
}

func (f fixture) audits(t *testing.T, action string) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = $1`, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestProfileJourney(t *testing.T) {
	f := newFixture(t)
	st, acct := f.student(t, f.world.A.Org.ID, "amina@gmail.test")

	p := profileOf(t, f.do("GET", "/app/me/profile", "", st))
	if p.Email != "amina@gmail.test" || p.InstitutionalID != nil || p.InstitutionalEmail != nil || p.Review != nil {
		t.Errorf("empty profile %+v", p)
	}
	// The org's time zone (M7-T09): the column's default until the admin sets one.
	if p.Timezone != "Africa/Casablanca" {
		t.Errorf("default zone %q", p.Timezone)
	}

	// Name and phone.
	if rec := f.do("PUT", "/app/me/profile", `{"display_name":"  Amina   Benali ","phone":"call me"}`, st); errCode(rec) != "invalid_phone" {
		t.Errorf("bad phone: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", "/app/me/profile", `{"display_name":"  ","phone":""}`, st); errCode(rec) != "invalid_name" {
		t.Errorf("no name: %d %s", rec.Code, rec.Body)
	}
	p = profileOf(t, f.do("PUT", "/app/me/profile", `{"display_name":"  Amina   Benali ","phone":"+212 6 12 34 56 78"}`, st))
	if p.DisplayName != "Amina Benali" || p.Phone == nil || *p.Phone != "+212 6 12 34 56 78" {
		t.Errorf("contact %+v", p)
	}
	if p = profileOf(t, f.do("PUT", "/app/me/profile", `{"display_name":"Amina Benali","phone":""}`, st)); p.Phone != nil {
		t.Errorf("phone removed %+v", p)
	}

	// The ID, normalized; an unconfirmed ID is simply saved.
	if rec := f.do("PUT", "/app/me/institutional-id", `{"institutional_id":"R13-0045"}`, st); errCode(rec) != "invalid_institutional_id" {
		t.Errorf("bad id: %d %s", rec.Code, rec.Body)
	}
	if p = profileOf(t, f.do("PUT", "/app/me/institutional-id", `{"institutional_id":" r130 045 "}`, st)); p.InstitutionalID == nil || *p.InstitutionalID != "R130045" || p.InstitutionalIDConfirmed {
		t.Errorf("id %+v", p)
	}
	if p = profileOf(t, f.do("PUT", "/app/me/institutional-id", `{"institutional_id":"R130046"}`, st)); *p.InstitutionalID != "R130046" || p.Review != nil {
		t.Errorf("unconfirmed change %+v", p)
	}

	// The institutional email: a code, a throttle, wrong and right codes.
	if rec := f.do("POST", "/app/me/institutional-email", `{"email":"not an address"}`, st); errCode(rec) != "invalid_email" {
		t.Errorf("bad email: %d %s", rec.Code, rec.Body)
	}
	rec := f.do("POST", "/app/me/institutional-email", `{"email":" A.Benali@UH2.ac.ma "}`, st)
	if p = profileOf(t, rec); rec.Code != http.StatusAccepted || p.PendingEmail == nil || *p.PendingEmail != "a.benali@uh2.ac.ma" || p.InstitutionalEmail != nil {
		t.Fatalf("add email: %d %+v", rec.Code, p)
	}
	if rec := f.do("POST", "/app/me/institutional-email", `{"email":"a.benali@uh2.ac.ma"}`, st); rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Errorf("resend at once: %d", rec.Code)
	}
	code := f.lastCode(t, "a.benali@uh2.ac.ma")
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	if rec := f.do("POST", "/app/me/institutional-email/verify", `{"code":"`+wrong+`"}`, st); errCode(rec) != "wrong_code" {
		t.Errorf("wrong code: %d %s", rec.Code, rec.Body)
	}
	rec = f.do("POST", "/app/me/institutional-email/verify", `{"code":"`+code[:3]+" "+code[3:]+`"}`, st)
	if p = profileOf(t, rec); rec.Code != http.StatusOK || p.InstitutionalEmail == nil || *p.InstitutionalEmail != "a.benali@uh2.ac.ma" || p.PendingEmail != nil {
		t.Fatalf("verify: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", "/app/me/institutional-email/verify", `{"code":"`+code+`"}`, st); rec.Code != http.StatusGone {
		t.Errorf("a used code: %d", rec.Code)
	}
	// A new address pending, then cancelled: the verified one stays.
	f.sinceCooldown(t, acct.ID)
	if p = profileOf(t, f.do("POST", "/app/me/institutional-email", `{"email":"other@uh2.ac.ma"}`, st)); p.PendingEmail == nil || *p.InstitutionalEmail != "a.benali@uh2.ac.ma" {
		t.Errorf("second address pending: %+v", p)
	}
	if p = profileOf(t, f.do("DELETE", "/app/me/institutional-email/pending", "", st)); p.PendingEmail != nil || p.InstitutionalEmail == nil {
		t.Errorf("cancelled: %+v", p)
	}
	if p = profileOf(t, f.do("DELETE", "/app/me/institutional-email", "", st)); p.InstitutionalEmail != nil {
		t.Errorf("removed %+v", p)
	}

	for action, want := range map[string]int{"student.profile_updated": 2, "student.institutional_id_set": 2, "student.institutional_email_verified": 1, "student.institutional_email_removed": 1} {
		if n := f.audits(t, action); n != want {
			t.Errorf("%s: %d audits", action, n)
		}
	}

	// Professors and the admin have no student profile; an impersonation cannot write.
	for name, c := range map[string]*http.Cookie{"professor": f.world.ProfA, "admin": f.world.AdminC} {
		if rec := f.do("GET", "/app/me/profile", "", c); rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
}

// Acceptance: the institutional email never logs in (Round 40).
func TestInstitutionalEmailIsNotALogin(t *testing.T) {
	f := newFixture(t)
	st, acct := f.student(t, f.world.A.Org.ID, "karim@gmail.test")
	if rec := f.verifyEmail(t, st, acct.ID, "k.alaoui@uh2.ac.ma"); rec.Code != http.StatusOK {
		t.Fatalf("verify: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", "/app/auth/login", `{"email":"k.alaoui@uh2.ac.ma","password":"a long password"}`, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("login with the institutional email: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", "/app/auth/login", `{"email":"karim@gmail.test","password":"a long password"}`, nil); rec.Code != http.StatusOK {
		t.Errorf("login with the account's email: %d %s", rec.Code, rec.Body)
	}
}

// One verified institutional email per org; another org may verify it too.
func TestInstitutionalEmailUniquePerOrg(t *testing.T) {
	f := newFixture(t)
	s1, a1 := f.student(t, f.world.A.Org.ID, "s1@gmail.test")
	s2, a2 := f.student(t, f.world.A.Org.ID, "s2@gmail.test")
	s3, a3 := f.student(t, f.world.B.Org.ID, "s3@gmail.test")
	if rec := f.verifyEmail(t, s1, a1.ID, "shared@uh2.ac.ma"); rec.Code != http.StatusOK {
		t.Fatalf("first: %d %s", rec.Code, rec.Body)
	}
	if rec := f.verifyEmail(t, s2, a2.ID, "Shared@uh2.ac.ma"); rec.Code != http.StatusConflict || errCode(rec) != "institutional_email_taken" {
		t.Errorf("same org: %d %s", rec.Code, rec.Body)
	}
	if rec := f.verifyEmail(t, s3, a3.ID, "shared@uh2.ac.ma"); rec.Code != http.StatusOK {
		t.Errorf("other org: %d %s", rec.Code, rec.Body)
	}
}

// Acceptance: changing a confirmed ID opens a review instead of overwriting.
func TestConfirmedIDChangeOpensReview(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	st, acct := f.student(t, f.world.A.Org.ID, "nora@gmail.test")
	f.do("PUT", "/app/me/institutional-id", `{"institutional_id":"A1000"}`, st)
	// Roster matching (M1-T09) confirms it.
	if _, err := f.owner.Exec(ctx, `UPDATE student_profiles SET institutional_id_confirmed_at = now() WHERE account_id = $1`, acct.ID); err != nil {
		t.Fatal(err)
	}
	p := profileOf(t, f.do("PUT", "/app/me/institutional-id", `{"institutional_id":"B2000"}`, st))
	if *p.InstitutionalID != "A1000" || !p.InstitutionalIDConfirmed || p.Review == nil || *p.Review.NewInstitutionalID != "B2000" {
		t.Fatalf("change: %+v", p)
	}
	// Asking again replaces the open request; removing is a request too.
	p = profileOf(t, f.do("PUT", "/app/me/institutional-id", `{"institutional_id":""}`, st))
	if p.Review == nil || p.Review.NewInstitutionalID != nil || *p.InstitutionalID != "A1000" {
		t.Errorf("removal request: %+v", p)
	}
	var open, all int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status = 'pending'), count(*) FROM identity_reviews WHERE account_id = $1`, acct.ID).Scan(&open, &all); err != nil || open != 1 || all != 1 {
		t.Errorf("%d open, %d reviews %v", open, all, err)
	}
	// The confirmed value again withdraws it.
	if p = profileOf(t, f.do("PUT", "/app/me/institutional-id", `{"institutional_id":"a1000"}`, st)); p.Review != nil {
		t.Errorf("withdrawn: %+v", p)
	}
	// The same request twice: one audit, the date unchanged.
	f.do("PUT", "/app/me/institutional-id", `{"institutional_id":"C3000"}`, st)
	f.do("PUT", "/app/me/institutional-id", `{"institutional_id":"c3000"}`, st)
	if n := f.audits(t, "student.identity_review_requested"); n != 3 {
		t.Errorf("%d review audits", n)
	}
	if n := f.audits(t, "student.identity_review_withdrawn"); n != 1 {
		t.Errorf("%d withdraw audits", n)
	}
}

func TestPhoto(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	st, _ := f.student(t, f.world.A.Org.ID, "photo@gmail.test")
	sign := func(c *http.Cookie, purpose, name string, size int) *httptest.ResponseRecorder {
		return f.do("POST", "/app/files", fmt.Sprintf(`{"purpose":%q,"name":%q,"size":%d}`, purpose, name, size), c)
	}
	upload := func(name string) uuid.UUID {
		rec := sign(st, files.PurposeProfilePhoto, name, 4000)
		if rec.Code != http.StatusCreated {
			t.Fatalf("sign: %d %s", rec.Code, rec.Body)
		}
		var b struct{ File files.View }
		_ = json.Unmarshal(rec.Body.Bytes(), &b)
		var key string
		if err := f.owner.QueryRow(ctx, `SELECT object_key FROM files WHERE id = $1`, b.File.ID).Scan(&key); err != nil {
			t.Fatal(err)
		}
		f.store.mu.Lock()
		f.store.objs[key] = files.Object{Size: 4000, ContentType: b.File.Mime}
		f.store.mu.Unlock()
		return b.File.ID
	}
	// Who may sign what: photos are students', rosters professors'.
	if rec := sign(f.world.ProfA, files.PurposeProfilePhoto, "p.jpg", 4000); rec.Code != http.StatusForbidden {
		t.Errorf("professor signs a photo: %d", rec.Code)
	}
	if rec := sign(st, files.PurposeRoster, "r.csv", 4000); rec.Code != http.StatusForbidden {
		t.Errorf("student signs a roster: %d", rec.Code)
	}
	if rec := sign(st, files.PurposeProfilePhoto, "p.pdf", 4000); errCode(rec) != "type_not_allowed" {
		t.Errorf("a pdf photo: %d %s", rec.Code, rec.Body)
	}
	if rec := sign(st, files.PurposeProfilePhoto, "p.jpg", 2<<20); errCode(rec) != "file_too_large" {
		t.Errorf("a 2 MiB photo: %d %s", rec.Code, rec.Body)
	}

	// Not uploaded yet, another's file: refused.
	rec := sign(st, files.PurposeProfilePhoto, "missing.jpg", 4000)
	var missing struct{ File files.View }
	_ = json.Unmarshal(rec.Body.Bytes(), &missing)
	if rec := f.do("PUT", "/app/me/photo", `{"file_id":"`+missing.File.ID.String()+`"}`, st); errCode(rec) != "upload_missing" {
		t.Errorf("not uploaded: %d %s", rec.Code, rec.Body)
	}
	other, _ := f.student(t, f.world.A.Org.ID, "other@gmail.test")
	first := upload("me.jpg")
	if rec := f.do("PUT", "/app/me/photo", `{"file_id":"`+first.String()+`"}`, other); errCode(rec) != "invalid_file_id" {
		t.Errorf("another's photo: %d %s", rec.Code, rec.Body)
	}

	p := profileOf(t, f.do("PUT", "/app/me/photo", `{"file_id":"`+first.String()+`"}`, st))
	if p.PhotoFileID == nil || *p.PhotoFileID != first {
		t.Fatalf("set: %+v", p)
	}
	second := upload("me2.webp")
	profileOf(t, f.do("PUT", "/app/me/photo", `{"file_id":"`+second.String()+`"}`, st))
	refs := func(id uuid.UUID) (n int) {
		if err := f.owner.QueryRow(ctx, `SELECT ref_count FROM files WHERE id = $1`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if refs(first) != 0 || refs(second) != 1 {
		t.Errorf("refs %d %d", refs(first), refs(second))
	}

	// Readable by the student and the org's professors, not a classmate.
	for name, c := range map[string]*http.Cookie{"student": st, "professor": f.world.ProfA} {
		if rec := f.do("GET", "/app/files/"+second.String(), "", c); rec.Code != http.StatusFound {
			t.Errorf("%s reads the photo: %d", name, rec.Code)
		}
	}
	for name, c := range map[string]*http.Cookie{"classmate": other, "other org": f.world.ProfB} {
		if rec := f.do("GET", "/app/files/"+second.String(), "", c); rec.Code != http.StatusNotFound {
			t.Errorf("%s reads the photo: %d", name, rec.Code)
		}
	}

	// The replaced photo is no longer the professors' to read.
	if rec := f.do("GET", "/app/files/"+first.String(), "", f.world.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("professor reads a replaced photo: %d", rec.Code)
	}
	if p = profileOf(t, f.do("DELETE", "/app/me/photo", "", st)); p.PhotoFileID != nil || refs(second) != 0 {
		t.Errorf("removed: %+v", p)
	}
	if rec := f.do("GET", "/app/files/"+second.String(), "", f.world.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("professor reads a removed photo: %d", rec.Code)
	}
	if rec := f.do("DELETE", "/app/me/photo", "", st); rec.Code != http.StatusOK {
		t.Errorf("remove twice: %d", rec.Code)
	}
	if n := f.audits(t, "student.photo_set"); n != 2 {
		t.Errorf("%d photo_set audits", n)
	}
	if n := f.audits(t, "student.photo_removed"); n != 1 {
		t.Errorf("%d photo_removed audits", n)
	}
}

// Codes: 5 wrong tries spend a code (no longer pending); 10 codes a day.
func TestInstitutionalEmailLimits(t *testing.T) {
	f := newFixture(t)
	st, acct := f.student(t, f.world.A.Org.ID, "limits@gmail.test")
	f.do("POST", "/app/me/institutional-email", `{"email":"l@uh2.ac.ma"}`, st)
	code := f.lastCode(t, "l@uh2.ac.ma")
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	for range 5 {
		f.do("POST", "/app/me/institutional-email/verify", `{"code":"`+wrong+`"}`, st)
	}
	if p := profileOf(t, f.do("GET", "/app/me/profile", "", st)); p.PendingEmail != nil {
		t.Errorf("a spent code is still pending: %+v", p)
	}
	if rec := f.do("POST", "/app/me/institutional-email/verify", `{"code":"`+code+`"}`, st); rec.Code != http.StatusGone {
		t.Errorf("the right code after 5 wrong ones: %d", rec.Code)
	}
	for i := range 9 {
		f.sinceCooldown(t, acct.ID)
		if rec := f.do("POST", "/app/me/institutional-email", `{"email":"l@uh2.ac.ma"}`, st); rec.Code != http.StatusAccepted {
			t.Fatalf("code %d: %d %s", i+2, rec.Code, rec.Body)
		}
	}
	f.sinceCooldown(t, acct.ID)
	if rec := f.do("POST", "/app/me/institutional-email", `{"email":"l@uh2.ac.ma"}`, st); rec.Code != http.StatusTooManyRequests || errCode(rec) != "codes_exhausted" {
		t.Errorf("an 11th code: %d %s", rec.Code, rec.Body)
	}
}

// TestProfileTimeZone (M7-T09): the profile carries the zone of the
// student's own org (a student of another org gets that org's), and follows
// the admin's change.
func TestProfileTimeZone(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.owner.Exec(ctx, `UPDATE orgs SET timezone = 'Pacific/Honolulu' WHERE id = $1`, f.world.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE orgs SET timezone = 'Asia/Tokyo' WHERE id = $1`, f.world.B.Org.ID); err != nil {
		t.Fatal(err)
	}
	a, _ := f.student(t, f.world.A.Org.ID, "tz-a@gmail.test")
	b, _ := f.student(t, f.world.B.Org.ID, "tz-b@gmail.test")
	if p := profileOf(t, f.do("GET", "/app/me/profile", "", a)); p.Timezone != "Pacific/Honolulu" {
		t.Errorf("org A: %q", p.Timezone)
	}
	if p := profileOf(t, f.do("GET", "/app/me/profile", "", b)); p.Timezone != "Asia/Tokyo" {
		t.Errorf("org B: %q", p.Timezone)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE orgs SET timezone = 'Europe/Paris' WHERE id = $1`, f.world.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	if p := profileOf(t, f.do("GET", "/app/me/profile", "", a)); p.Timezone != "Europe/Paris" {
		t.Errorf("after the change: %q", p.Timezone)
	}
}

// TestProfileNameParts (NM-T01s): the student's profile takes the four
// parts, composes the full names and answers with the parts (null for an
// account from before them); a pair not sent is kept; the phone is saved with
// them; an older client's unchanged display_name keeps the parts; the audit
// names columns only; no write under an impersonation.
func TestProfileNameParts(t *testing.T) {
	const arF, arL = "أمينة", "بنعلي"
	f := newFixture(t)
	ctx := context.Background()
	st, acct := f.student(t, f.world.A.Org.ID, "parts@gmail.test")
	d := func(p *string) string {
		if p == nil {
			return "<nil>"
		}
		return *p
	}
	show := func(p profiles.Profile) string {
		return strings.Join([]string{p.DisplayName, d(p.DisplayNameAr), d(p.FirstName), d(p.LastName), d(p.FirstNameAr), d(p.LastNameAr), d(p.Phone)}, "|")
	}
	if p := profileOf(t, f.do("GET", "/app/me/profile", "", st)); p.FirstName != nil || p.FirstNameAr != nil {
		t.Errorf("before: %s", show(p))
	}
	for body, code := range map[string]string{
		`{"first_name":"Amina","phone":""}`:                                     "invalid_last_name",
		`{"first_name":"Amina","last_name":"Benali 2","phone":""}`:              "last_name_not_latin",
		`{"first_name_ar":"` + arF + `","phone":""}`:                            "invalid_last_name_ar",
		`{"first_name_ar":"` + arF + `","last_name_ar":"Benali","phone":""}`:    "last_name_ar_not_arabic",
		`{"first_name":"Amina","last_name":"Benali","phone":"x"}`:               "invalid_phone",
		`{"first_name":"Amina","last_name":"` + strings.Repeat("b", 101) + `"}`: "invalid_last_name",
		`{"first_name_ar":"` + arF + "‏" + `","last_name_ar":"` + arL + `"}`:    "invalid_first_name_ar",
	} {
		if rec := f.do("PUT", "/app/me/profile", body, st); rec.Code != http.StatusBadRequest || errCode(rec) != code {
			t.Errorf("%s: %d %s, want %s", body, rec.Code, rec.Body, code)
		}
	}
	p := profileOf(t, f.do("PUT", "/app/me/profile", `{"first_name":" Aït ","last_name":"Ben  Ali","first_name_ar":"`+arF+`","last_name_ar":"`+arL+`","phone":"0600000000"}`, st))
	want := "Aït Ben Ali|" + arF + " " + arL + "|Aït|Ben Ali|" + arF + "|" + arL + "|0600000000"
	if show(p) != want {
		t.Errorf("set: %s", show(p))
	}
	if p = profileOf(t, f.do("GET", "/app/me/profile", "", st)); show(p) != want {
		t.Errorf("read back: %s", show(p))
	}
	// The Arabic pair only: the Latin one is kept.
	p = profileOf(t, f.do("PUT", "/app/me/profile", `{"first_name_ar":"`+arL+`","last_name_ar":"`+arF+`","phone":"0600000000"}`, st))
	if show(p) != "Aït Ben Ali|"+arL+" "+arF+"|Aït|Ben Ali|"+arL+"|"+arF+"|0600000000" {
		t.Errorf("arabic pair: %s", show(p))
	}
	// An older client sends the unchanged full names: the parts stay.
	p = profileOf(t, f.do("PUT", "/app/me/profile", `{"display_name":"Aït Ben Ali","phone":"0600000000"}`, st))
	if d(p.FirstName) != "Aït" || d(p.FirstNameAr) != arL {
		t.Errorf("single fields unchanged: %s", show(p))
	}
	var metas []string
	rows, err := f.owner.Query(ctx, `SELECT meta::text FROM audit_log WHERE action = 'student.profile_updated' AND target_id = $1 ORDER BY at, id`, acct.ID)
	if err != nil {
		t.Fatal(err)
	}
	if metas, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		t.Fatal(err)
	}
	wantMetas := []string{`{"fields": ["display_name", "display_name_ar", "first_name", "last_name", "first_name_ar", "last_name_ar", "phone"]}`,
		`{"fields": ["display_name_ar", "first_name_ar", "last_name_ar"]}`, `{"fields": []}`}
	if strings.Join(metas, "|") != strings.Join(wantMetas, "|") {
		t.Errorf("audit metas %q, want %q", metas, wantMetas)
	}
	f.world.EnsureImpersonation(t)
	if rec := f.do("PUT", "/app/me/profile", `{"first_name":"A","last_name":"B"}`, f.world.ImpersonatingA); rec.Code != http.StatusForbidden {
		t.Errorf("impersonation: %d %s", rec.Code, rec.Body)
	}
}

// TestProfileNames (N-T01s): the Latin and the Arabic name, their errors,
// clearing, the review flag for a legacy Arabic name in the Latin field, an
// audit naming the changed fields without values, and no write under an
// impersonation.
func TestProfileNames(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	st, acct := f.student(t, f.world.A.Org.ID, "names@gmail.test")

	for body, code := range map[string]string{
		`{"display_name":"Amina 2"}`:                                     "name_not_latin",
		`{"display_name":"أمينة"}`:                                       "name_not_latin",
		`{"display_name":"Amina\u200fBenali"}`:                           "invalid_name",
		`{"display_name":"Amina","display_name_ar":"أمينة Amina"}`:       "name_ar_not_arabic",
		`{"display_name":"Amina","display_name_ar":"أمينة\u202e"}`:       "invalid_name_ar",
		`{"display_name":"Amina","display_name_ar":"أمينة","phone":"x"}`: "invalid_phone",
	} {
		if rec := f.do("PUT", "/app/me/profile", body, st); rec.Code != http.StatusBadRequest || errCode(rec) != code {
			t.Errorf("%s: %d %s, want %s", body, rec.Code, rec.Body, code)
		}
	}
	p := profileOf(t, f.do("PUT", "/app/me/profile", `{"display_name":" Aït-Ben  Ali ","display_name_ar":" آيت  بن علي ـ ","phone":""}`, st))
	if p.DisplayName != "Aït-Ben Ali" || p.DisplayNameAr == nil || *p.DisplayNameAr != "آيت بن علي" || p.NameReview {
		t.Errorf("both names %+v", p)
	}
	if p = profileOf(t, f.do("GET", "/app/me/profile", "", st)); p.DisplayNameAr == nil || *p.DisplayNameAr != "آيت بن علي" {
		t.Errorf("read back %+v", p)
	}
	// The same names again: nothing changed. The current web's body (no
	// display_name_ar) keeps the Arabic name; "" and null clear it.
	profileOf(t, f.do("PUT", "/app/me/profile", `{"display_name":"Aït-Ben Ali","display_name_ar":"آيت بن علي"}`, st))
	if p = profileOf(t, f.do("PUT", "/app/me/profile", `{"display_name":"Aït-Ben Ali","phone":""}`, st)); p.DisplayNameAr == nil || *p.DisplayNameAr != "آيت بن علي" {
		t.Errorf("kept when absent %+v", p)
	}
	if p = profileOf(t, f.do("PUT", "/app/me/profile", `{"display_name":"Aït-Ben Ali","display_name_ar":""}`, st)); p.DisplayNameAr != nil {
		t.Errorf("cleared by \"\" %+v", p)
	}
	profileOf(t, f.do("PUT", "/app/me/profile", `{"display_name":"Aït-Ben Ali","display_name_ar":"آيت بن علي"}`, st))
	if p = profileOf(t, f.do("PUT", "/app/me/profile", `{"display_name":"Aït-Ben Ali","display_name_ar":null}`, st)); p.DisplayNameAr != nil {
		t.Errorf("cleared by null %+v", p)
	}
	if rec := f.do("PUT", "/app/me/profile", `{"display_name":"Aït-Ben Ali","display_name_ar":3}`, st); errCode(rec) != "invalid_name_ar" {
		t.Errorf("not a string: %d %s", rec.Code, rec.Body)
	}
	rows, err := f.owner.Query(ctx, `SELECT meta::text FROM audit_log WHERE action = 'student.profile_updated' AND target_id = $1 ORDER BY at, id`, acct.ID)
	if err != nil {
		t.Fatal(err)
	}
	metas, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	want := []string{`{"fields": ["display_name", "display_name_ar"]}`, `{"fields": []}`, `{"fields": []}`,
		`{"fields": ["display_name_ar"]}`, `{"fields": ["display_name_ar"]}`, `{"fields": ["display_name_ar"]}`}
	if strings.Join(metas, "|") != strings.Join(want, "|") {
		t.Errorf("audit metas %q, want %q", metas, want)
	}

	// A legacy name in Arabic letters in the Latin field asks for review.
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET display_name = 'أمينة' WHERE id = $1`, acct.ID); err != nil {
		t.Fatal(err)
	}
	if p = profileOf(t, f.do("GET", "/app/me/profile", "", st)); !p.NameReview {
		t.Errorf("review %+v", p)
	}

	// Unchanged, the legacy name is not checked: the phone alone changes.
	// A changed name must be Latin.
	if p = profileOf(t, f.do("PUT", "/app/me/profile", `{"display_name":"أمينة","phone":"+212 6 00 00 00 01"}`, st)); p.DisplayName != "أمينة" || p.Phone == nil || !p.NameReview {
		t.Errorf("phone only %+v", p)
	}
	if rec := f.do("PUT", "/app/me/profile", `{"display_name":"أمينة بنعلي"}`, st); errCode(rec) != "name_not_latin" {
		t.Errorf("changed legacy name: %d %s", rec.Code, rec.Body)
	}

	// Only professors can be impersonated, so an impersonation never reaches
	// a student route: the guard answers forbidden (a professor's kind).
	f.world.EnsureImpersonation(t)
	if rec := f.do("PUT", "/app/me/profile", `{"display_name":"Amina"}`, f.world.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != "forbidden" {
		t.Errorf("impersonation: %d %s", rec.Code, rec.Body)
	}
}
