package presentations_test

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/calendar"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/datarights"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	nt "github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
	"github.com/jadliaissam/kourassa/backend/internal/presentations"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

type fixture struct {
	h     http.Handler
	owner *pgxpool.Pool
	api   *pgxpool.Pool
	w     *authztest.World
}

// newFixture: the presentation, files and calendar routes on the dev MinIO
// (S3_TEST_ENDPOINT); org A in Europe/Paris.
func newFixture(t *testing.T) fixture {
	t.Helper()
	ep := os.Getenv("S3_TEST_ENDPOINT")
	if ep == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("S3_TEST_ENDPOINT must be set in CI")
		}
		t.Skip("S3_TEST_ENDPOINT not set (run `make db-up`; `make backend-test` sets it)")
	}
	store, err := files.NewS3(files.S3Config{Endpoint: ep, Bucket: cmp.Or(os.Getenv("S3_TEST_BUCKET"), "kourassa-test"), Region: "auto",
		AccessKeyID: cmp.Or(os.Getenv("S3_TEST_ACCESS_KEY_ID"), "kourassa-dev"), SecretAccessKey: cmp.Or(os.Getenv("S3_TEST_SECRET_ACCESS_KEY"), "kourassa-dev-secret")})
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("S3_TEST_BUCKET") == "" {
		p := store.PresignPut("", 0, "text/plain", time.Minute)
		req, _ := http.NewRequest(http.MethodPut, p.URL, http.NoBody)
		req.Header.Set("Content-Type", "text/plain")
		if resp, err := http.DefaultClient.Do(req); err == nil {
			_ = resp.Body.Close()
		}
	}
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, authn)
	fs := files.New(api, store, files.Limits{MaxBytes: 25 << 20, Types: config.DefaultUploadTypes})
	fs.Routes(reg)
	presentations.New(api).WithFiles(fs).Routes(reg)
	calendar.New(api).WithFeed(calendar.FeedConfig{BaseURL: "https://kourassa.test"}).Routes(reg)
	f := fixture{h: mux, owner: owner, api: api, w: authztest.NewWorld(t, authn, owner)}
	f.exec(t, `UPDATE orgs SET timezone = 'Europe/Paris'`)
	return f
}

func (f fixture) do(method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, body, c)
}

func (f fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.owner.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func errCode(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

// class makes a class of org A's professor, student A an active member.
func (f fixture) class(t *testing.T) (class, member uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(f.owner)
	org, prof := f.w.A.Org.ID, f.w.A.Professor.ID
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: org, Label: "Y", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
	if err != nil {
		t.Fatal(err)
	}
	sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: org, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 5, 0)})
	if err != nil {
		t.Fatal(err)
	}
	course, err := q.CreateCourse(ctx, dbq.CreateCourseParams{ID: db.NewID(), OwnerID: prof, Title: "BD", Language: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	cl, err := q.CreateClass(ctx, dbq.CreateClassParams{ID: db.NewID(), OrgID: org, CourseID: course.ID, SemesterID: sem.ID, OwnerID: prof,
		Title: "L3 Info", JoinCode: "PRESBCDE", DefaultSessionMinutes: 120, DefaultLateAfterMinutes: 10, QrStepSeconds: 20, GradeRelease: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	member = db.NewID()
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, member, org, cl.ID, f.w.StudentA.ID)
	return cl.ID, member
}

// student signs in a new student of org A, an active member of class.
func (f fixture) student(t *testing.T, class uuid.UUID, name string) (account, member uuid.UUID, c *http.Cookie) {
	t.Helper()
	account, member = uuid.New(), uuid.New()
	token := "student-session-token-" + uuid.NewString()
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name) VALUES ($1, 'student', $2, $3, $4)`, account, f.w.A.Org.ID, account.String()+"@etu.test", name)
	f.exec(t, `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id) VALUES (gen_random_uuid(), $1, sha256($2::bytea), now() + interval '1 hour', $3)`, account, token, f.w.A.Org.ID)
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, member, f.w.A.Org.ID, class, account)
	return account, member, &http.Cookie{Name: auth.CookieName, Value: token}
}

// upload signs a presentation resource as c and sends its bytes; its id.
func (f fixture) upload(t *testing.T, c *http.Cookie, name string) uuid.UUID {
	t.Helper()
	body := []byte("%PDF-1.4 expose " + name)
	rec := f.do("POST", "/app/files", fmt.Sprintf(`{"purpose":"presentation_resource","name":%q,"size":%d}`, name, len(body)), c)
	if rec.Code != http.StatusCreated {
		t.Fatalf("sign %s: %d %s", name, rec.Code, rec.Body)
	}
	var v struct {
		File   struct{ ID uuid.UUID }
		Upload files.Presigned
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &v)
	req, _ := http.NewRequest(v.Upload.Method, v.Upload.URL, bytes.NewReader(body))
	for k, val := range v.Upload.Headers {
		req.Header.Set(k, val)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("send %s: HTTP %d", name, resp.StatusCode)
	}
	return v.File.ID
}

func one(t *testing.T, rec *httptest.ResponseRecorder, want int) presentations.Presentation {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("want %d, got %d %s", want, rec.Code, rec.Body)
	}
	var v struct{ Presentation presentations.Presentation }
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %s: %v", rec.Body, err)
	}
	return v.Presentation
}

func list(t *testing.T, rec *httptest.ResponseRecorder) []presentations.Presentation {
	t.Helper()
	var v struct{ Presentations []presentations.Presentation }
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	return v.Presentations
}

func total(p presentations.Presentation, member uuid.UUID) *float64 {
	for _, x := range p.Totals {
		if x.MemberID == member {
			return x.Total
		}
	}
	return nil
}

// TestPresentations (PR-T01s): every route, the professor's and the
// students'; the isolation and privacy rules; notifications; the calendar.
func TestPresentations(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	org := w.A.Org.ID
	class, memberA := f.class(t)
	badr, memberB, badrC := f.student(t, class, "Badr")
	_, memberC, chaimaC := f.student(t, class, "Chaima")
	base := "/app/classes/" + class.String() + "/presentations"
	me := "/app/me/classes/" + class.String() + "/presentations"

	// Create: validation, then a dated presentation in the org's zone.
	for _, body := range []string{`{"title":""}`, `{"title":"x","scheduled_at":"2027-13-01T10:00"}`, `{"title":"x","duration_minutes":0}`,
		`{"title":"x","duration_minutes":601}`, `{"title":"` + strings.Repeat("a", 201) + `"}`} {
		if rec := f.do("POST", base, body, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_presentation" {
			t.Errorf("create %s: %d %s", body, rec.Code, rec.Body)
		}
	}
	p := one(t, f.do("POST", base, `{"title":"Les index","description":"B-arbres","scheduled_at":"2027-01-15T10:00","duration_minutes":30,"room":"B12"}`, w.ProfA), http.StatusCreated)
	if p.ScheduledAt == nil || !p.ScheduledAt.Equal(time.Date(2027, 1, 15, 9, 0, 0, 0, time.UTC)) || p.Status != presentations.InProgress || !p.UploadsOpen ||
		p.Timezone != "Europe/Paris" || p.Room == nil || *p.Room != "B12" || len(p.Assignees) != 0 {
		t.Fatalf("created: %+v", p)
	}
	pp := base + "/" + p.ID.String()
	mp := me + "/" + p.ID.String()
	other := one(t, f.do("POST", base, `{"title":"Sans date"}`, w.ProfA), http.StatusCreated)

	// Isolation: another org's professor, a student, the admin; impersonation reads only.
	for _, path := range []string{base, pp} {
		if rec := f.do("GET", path, "", w.ProfB); rec.Code != http.StatusNotFound {
			t.Errorf("another org's professor %s: %d", path, rec.Code)
		}
		if rec := f.do("GET", path, "", w.StudentAC); rec.Code != http.StatusForbidden {
			t.Errorf("student on %s: %d", path, rec.Code)
		}
		if rec := f.do("GET", path, "", w.AdminC); rec.Code != http.StatusForbidden {
			t.Errorf("admin on %s: %d", path, rec.Code)
		}
	}
	// A colleague of the same org who does not own the class.
	f.exec(t, `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, org, w.B.Professor.ID)
	colleague := "colleague-session-token-" + uuid.NewString()
	f.exec(t, `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id) VALUES (gen_random_uuid(), $1, sha256($2::bytea), now() + interval '1 hour', $3)`,
		w.B.Professor.ID, colleague, org)
	colC := &http.Cookie{Name: auth.CookieName, Value: colleague}
	for _, c := range []struct{ m, path, body string }{{"GET", base, ""}, {"GET", pp, ""}, {"PUT", pp + "/status", `{"status":"done"}`}, {"DELETE", pp, ""}} {
		if rec := f.do(c.m, c.path, c.body, colC); rec.Code != http.StatusNotFound {
			t.Errorf("colleague %s %s: %d", c.m, c.path, rec.Code)
		}
	}
	w.EnsureImpersonation(t)
	if rec := f.do("GET", pp, "", w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("impersonation read: %d", rec.Code)
	}
	if rec := f.do("PUT", pp, `{"title":"x"}`, w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation write: %d %s", rec.Code, rec.Body)
	}

	// Update.
	p = one(t, f.do("PUT", pp, `{"title":"Les index","description":"B-arbres et hachage","scheduled_at":"2027-01-15T10:00","duration_minutes":30,"room":"B12"}`, w.ProfA), http.StatusOK)
	if p.Description != "B-arbres et hachage" {
		t.Errorf("updated: %+v", p)
	}

	// Assignees: unknown member refused, then A and Badr, notified.
	if rec := f.do("PUT", pp+"/assignees", fmt.Sprintf(`{"member_ids":[%q,%q]}`, memberA, uuid.New()), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "unknown_member" {
		t.Errorf("unknown member: %d %s", rec.Code, rec.Body)
	}
	p = one(t, f.do("PUT", pp+"/assignees", fmt.Sprintf(`{"member_ids":[%q,%q,%q]}`, memberA, memberB, memberC), w.ProfA), http.StatusOK)
	if len(p.Assignees) != 3 {
		t.Fatalf("assignees: %+v", p.Assignees)
	}
	p = one(t, f.do("PUT", pp+"/assignees", fmt.Sprintf(`{"member_ids":[%q,%q]}`, memberA, memberB), w.ProfA), http.StatusOK)
	if len(p.Assignees) != 2 {
		t.Fatalf("assignees: %+v", p.Assignees)
	}
	if n := len(nt.Payloads(t, f.owner, w.StudentA.ID, notify.PresentationAssigned)); n != 1 {
		t.Errorf("A assigned: %d", n)
	}
	if ps := nt.Payloads(t, f.owner, badr, notify.PresentationAssigned); len(ps) != 1 || ps[0]["presentation_title"] != "Les index" {
		t.Errorf("Badr assigned: %+v", ps)
	}
	chaima := f.count(t, `SELECT count(*) FROM notifications WHERE kind = $1`, notify.PresentationUnassigned)
	if chaima != 1 {
		t.Errorf("Chaima unassigned: %d", chaima)
	}

	// A student reads only their own presentations.
	if ps := list(t, f.do("GET", me, "", w.StudentAC)); len(ps) != 1 || ps[0].ID != p.ID {
		t.Errorf("A's list: %+v", ps)
	}
	if ps := list(t, f.do("GET", me, "", chaimaC)); len(ps) != 0 {
		t.Errorf("Chaima's list: %+v", ps)
	}
	for _, c := range []struct{ m, path, body string }{{"GET", mp, ""}, {"GET", me + "/" + other.ID.String(), ""},
		{"PUT", mp + "/status", `{"status":"done"}`}} {
		if rec := f.do(c.m, c.path, c.body, chaimaC); rec.Code != http.StatusNotFound {
			t.Errorf("unassigned %s %s: %d", c.m, c.path, rec.Code)
		}
	}
	if rec := f.do("GET", me, "", w.ProfA); rec.Code != http.StatusForbidden {
		t.Errorf("professor on the student route: %d", rec.Code)
	}

	// Categories.
	if rec := f.do("PUT", pp+"/categories", `{"categories":[{"name":"Fond","max_points":10},{"name":"fond","max_points":5}]}`, w.ProfA); errCode(rec) != "invalid_categories" {
		t.Errorf("duplicate names: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", pp+"/categories", `{"categories":[{"name":"Fond","max_points":0}]}`, w.ProfA); errCode(rec) != "invalid_categories" {
		t.Errorf("zero max: %d %s", rec.Code, rec.Body)
	}
	p = one(t, f.do("PUT", pp+"/categories", `{"categories":[{"name":"Fond","max_points":12},{"name":"Forme","max_points":8}]}`, w.ProfA), http.StatusOK)
	if len(p.Categories) != 2 || p.MaxTotal != 20 {
		t.Fatalf("categories: %+v", p)
	}
	fond, forme := p.Categories[0].ID, p.Categories[1].ID

	// Marks.
	for _, body := range []string{
		fmt.Sprintf(`{"marks":[{"member_id":%q,"category_id":%q,"value":13}]}`, memberA, fond),
		fmt.Sprintf(`{"marks":[{"member_id":%q,"category_id":%q,"value":1.555}]}`, memberA, fond),
		fmt.Sprintf(`{"marks":[{"member_id":%q,"category_id":%q,"value":5}]}`, memberC, fond),
		fmt.Sprintf(`{"marks":[{"member_id":%q,"category_id":%q,"value":5}]}`, memberA, uuid.New()),
	} {
		if rec := f.do("PUT", pp+"/marks", body, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_marks" {
			t.Errorf("marks %s: %d %s", body, rec.Code, rec.Body)
		}
	}
	p = one(t, f.do("PUT", pp+"/marks", fmt.Sprintf(`{"marks":[{"member_id":%q,"category_id":%q,"value":10},{"member_id":%q,"category_id":%q,"value":7.5},{"member_id":%q,"category_id":%q,"value":9}]}`,
		memberA, fond, memberA, forme, memberB, fond), w.ProfA), http.StatusOK)
	if a := total(p, memberA); a == nil || *a != 17.5 {
		t.Errorf("A's total: %v", a)
	}
	if b := total(p, memberB); b == nil || *b != 9 {
		t.Errorf("Badr's total: %v", b)
	}
	// A maximum under a mark given: refused, nothing written.
	if rec := f.do("PUT", pp+"/categories", fmt.Sprintf(`{"categories":[{"id":%q,"name":"Fond","max_points":9},{"id":%q,"name":"Forme","max_points":8}]}`, fond, forme), w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "marks_above_max" {
		t.Errorf("max under a mark: %d %s", rec.Code, rec.Body)
	}
	// Unpublished: the students see no mark.
	if mine := one(t, f.do("GET", mp, "", w.StudentAC), http.StatusOK); len(mine.Marks) != 0 || len(mine.Totals) != 0 || mine.MaxTotal != 20 {
		t.Errorf("unpublished marks shown: %+v", mine)
	}

	// Publish: notified; each student sees their own marks only.
	p = one(t, f.do("POST", pp+"/marks/publish", "", w.ProfA), http.StatusOK)
	if p.MarksPublishedAt == nil {
		t.Fatal("not published")
	}
	one(t, f.do("POST", pp+"/marks/publish", "", w.ProfA), http.StatusOK)
	if n := len(nt.Payloads(t, f.owner, w.StudentA.ID, notify.PresentationMarksPublished)); n != 1 {
		t.Errorf("A marks published: %d", n)
	}
	if ps := nt.Payloads(t, f.owner, badr, notify.PresentationMarksPublished); len(ps) != 1 || ps[0]["value"] != nil {
		t.Errorf("Badr marks published: %+v", ps)
	}
	mine := one(t, f.do("GET", mp, "", w.StudentAC), http.StatusOK)
	if len(mine.Marks) != 2 || len(mine.Totals) != 1 || mine.Totals[0].MemberID != memberA || *mine.Totals[0].Total != 17.5 {
		t.Errorf("A's published marks: %+v", mine)
	}
	for _, m := range mine.Marks {
		if m.MemberID != memberA {
			t.Errorf("a classmate's mark shown: %+v", m)
		}
	}
	for _, a := range mine.Assignees {
		if a.Status != "" || (a.MemberID == memberA) != a.Me {
			t.Errorf("assignee as a student sees it: %+v", a)
		}
	}
	// Unpublish hides them again.
	one(t, f.do("DELETE", pp+"/marks/publish", "", w.ProfA), http.StatusOK)
	if mine := one(t, f.do("GET", mp, "", w.StudentAC), http.StatusOK); len(mine.Marks) != 0 {
		t.Errorf("hidden again: %+v", mine.Marks)
	}
	one(t, f.do("POST", pp+"/marks/publish", "", w.ProfA), http.StatusOK)
	if n := len(nt.Payloads(t, f.owner, badr, notify.PresentationMarksPublished)); n != 2 {
		t.Errorf("Badr marks published again: %d", n)
	}

	// The calendar: dated, the assignees' and the professor's.
	win := "?from=2027-01-15T00:00:00Z&to=2027-01-16T00:00:00Z"
	items := func(path string, c *http.Cookie) []calendar.Item {
		t.Helper()
		var v struct{ Items []calendar.Item }
		rec := f.do("GET", path+win, "", c)
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
			t.Fatalf("calendar: %d %s", rec.Code, rec.Body)
		}
		var out []calendar.Item
		for _, x := range v.Items {
			if x.Kind == calendar.PresentationKind {
				out = append(out, x)
			}
		}
		return out
	}
	for _, c := range []struct {
		who  string
		path string
		c    *http.Cookie
		n    int
	}{{"A", "/app/me/calendar", w.StudentAC, 1}, {"Chaima", "/app/me/calendar", chaimaC, 0}, {"professor", "/app/calendar", w.ProfA, 1}} {
		got := items(c.path, c.c)
		if len(got) != c.n {
			t.Errorf("%s calendar: %+v", c.who, got)
			continue
		}
		if c.n == 1 && (got[0].ID != p.ID || got[0].End == nil || !got[0].End.Equal(time.Date(2027, 1, 15, 9, 30, 0, 0, time.UTC)) ||
			got[0].Presentation == nil || got[0].Presentation.Room != "B12" || got[0].Title != "Les index") {
			t.Errorf("%s calendar item: %+v", c.who, got[0])
		}
	}
	// Status: a student sets it, the motif required for cancelled.
	if rec := f.do("PUT", mp+"/status", `{"status":"cancelled"}`, badrC); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_status" {
		t.Errorf("no motif: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", mp+"/status", `{"status":"done","motif":"x"}`, badrC); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_status" {
		t.Errorf("motif on done: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", mp+"/status", `{"status":"cancelled","motif":"`+strings.Repeat("m", 501)+`"}`, badrC); rec.Code != http.StatusBadRequest {
		t.Errorf("long motif: %d", rec.Code)
	}
	got := one(t, f.do("PUT", mp+"/status", `{"status":"cancelled","motif":"Malade"}`, badrC), http.StatusOK)
	if got.Status != presentations.Cancelled || got.Motif == nil || *got.Motif != "Malade" || got.UploadsOpen {
		t.Errorf("cancelled: %+v", got)
	}
	if ps := nt.Payloads(t, f.owner, w.A.Professor.ID, notify.PresentationStatusChanged); len(ps) != 1 || ps[0]["status"] != "cancelled" || ps[0]["member"] != memberB.String() ||
		strings.Contains(fmt.Sprint(ps[0]), "Malade") {
		t.Errorf("professor told: %+v", ps)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'presentation.status_changed' AND meta::text LIKE '%Malade%'`); n != 0 {
		t.Errorf("motif in the audit: %d", n)
	}
	if a := one(t, f.do("GET", mp, "", w.StudentAC), http.StatusOK); a.Motif == nil || *a.Motif != "Malade" {
		t.Errorf("A sees the motif: %+v", a)
	}
	if prof := one(t, f.do("GET", pp, "", w.ProfA), http.StatusOK); prof.Motif == nil || *prof.Motif != "Malade" {
		t.Errorf("professor sees the motif: %+v", prof)
	}
	// Cancelled leaves the calendars.
	if got := items("/app/calendar", w.ProfA); len(got) != 0 {
		t.Errorf("cancelled in the calendar: %+v", got)
	}

	// Uploads: closed after cancelled, reopened by the professor.
	fileA := f.upload(t, w.StudentAC, "a.pdf")
	if rec := f.do("POST", mp+"/resources", fmt.Sprintf(`{"file_id":%q}`, fileA), w.StudentAC); rec.Code != http.StatusConflict || errCode(rec) != "uploads_closed" {
		t.Errorf("closed: %d %s", rec.Code, rec.Body)
	}
	p = one(t, f.do("PUT", pp+"/uploads", `{"reopened":true}`, w.ProfA), http.StatusOK)
	if !p.UploadsOpen || !p.UploadsReopened {
		t.Errorf("reopened: %+v", p)
	}
	if rec := f.do("POST", mp+"/resources", fmt.Sprintf(`{"file_id":%q}`, fileA), badrC); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_file_id" {
		t.Errorf("another's file: %d %s", rec.Code, rec.Body)
	}
	got = one(t, f.do("POST", mp+"/resources", fmt.Sprintf(`{"file_id":%q}`, fileA), w.StudentAC), http.StatusCreated)
	if len(got.Resources) != 1 || !got.Resources[0].Mine || got.Resources[0].ByProfessor || got.Resources[0].Name != "a.pdf" {
		t.Fatalf("A's resource: %+v", got.Resources)
	}
	resA := got.Resources[0].ID
	if rec := f.do("POST", mp+"/resources", fmt.Sprintf(`{"file_id":%q}`, fileA), w.StudentAC); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_file_id" {
		t.Errorf("attached twice: %d %s", rec.Code, rec.Body)
	}
	fileB := f.upload(t, badrC, "b.pdf")
	one(t, f.do("POST", mp+"/resources", fmt.Sprintf(`{"file_id":%q}`, fileB), badrC), http.StatusCreated)
	fileP := f.upload(t, w.ProfA, "consignes.pdf")
	p = one(t, f.do("POST", pp+"/resources", fmt.Sprintf(`{"file_id":%q}`, fileP), w.ProfA), http.StatusCreated)
	if len(p.Resources) != 3 || !p.Resources[2].ByProfessor {
		t.Fatalf("resources: %+v", p.Resources)
	}
	resP := p.Resources[2].ID
	// Downloads: the assignees and the professor; nobody else.
	for _, c := range []struct {
		who  string
		path string
		c    *http.Cookie
		want int
	}{
		{"Badr, A's resource", mp + "/resources/" + resA.String(), badrC, http.StatusFound},
		{"A, the professor's", mp + "/resources/" + resP.String(), w.StudentAC, http.StatusFound},
		{"professor", pp + "/resources/" + resA.String(), w.ProfA, http.StatusFound},
		{"Chaima", mp + "/resources/" + resA.String(), chaimaC, http.StatusNotFound},
		{"another org", pp + "/resources/" + resA.String(), w.ProfB, http.StatusNotFound},
		{"another presentation", base + "/" + other.ID.String() + "/resources/" + resA.String(), w.ProfA, http.StatusNotFound},
	} {
		if rec := f.do("GET", c.path, "", c.c); rec.Code != c.want {
			t.Errorf("download %s: %d", c.who, rec.Code)
		}
	}
	// The file route: the uploader only.
	if rec := f.do("GET", "/app/files/"+fileA.String(), "", badrC); rec.Code == http.StatusFound || rec.Code == http.StatusOK {
		t.Errorf("Badr reads A's file through /app/files: %d", rec.Code)
	}
	// Removal: the uploader (student) or the professor.
	if rec := f.do("DELETE", mp+"/resources/"+resA.String(), "", badrC); rec.Code != http.StatusForbidden || errCode(rec) != "not_uploader" {
		t.Errorf("Badr removes A's: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", mp+"/resources/"+resP.String(), "", w.StudentAC); rec.Code != http.StatusForbidden {
		t.Errorf("A removes the professor's: %d", rec.Code)
	}
	if rec := f.do("DELETE", mp+"/resources/"+resA.String(), "", w.StudentAC); rec.Code != http.StatusNoContent {
		t.Errorf("A removes hers: %d %s", rec.Code, rec.Body)
	}
	// A status change closes the reopening; the professor still removes.
	p = one(t, f.do("PUT", pp+"/status", `{"status":"done"}`, w.ProfA), http.StatusOK)
	if p.UploadsOpen || p.UploadsReopened || p.Motif != nil {
		t.Errorf("done: %+v", p)
	}
	fileA2 := f.upload(t, w.StudentAC, "a2.pdf")
	if rec := f.do("POST", mp+"/resources", fmt.Sprintf(`{"file_id":%q}`, fileA2), w.StudentAC); errCode(rec) != "uploads_closed" {
		t.Errorf("closed after done: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", pp+"/resources/"+resP.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Errorf("professor removes: %d", rec.Code)
	}
	// The professor resets the status; the students are not told (their own change only notifies).
	p = one(t, f.do("PUT", pp+"/status", `{"status":"in_progress"}`, w.ProfA), http.StatusOK)
	if p.Status != presentations.InProgress || !p.UploadsOpen {
		t.Errorf("reset: %+v", p)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'presentation.status_changed'`); n != 3 {
		t.Errorf("status audits: %d", n)
	}
	for _, a := range []string{"presentation.created", "presentation.updated", "presentation.assignees_changed", "presentation.categories_changed",
		"presentation.marks_changed", "presentation.marks_published", "presentation.marks_unpublished", "presentation.uploads_reopened",
		"presentation.resource_added", "presentation.resource_removed"} {
		if f.count(t, `SELECT count(*) FROM audit_log WHERE action = $1`, a) == 0 {
			t.Errorf("no %s audit", a)
		}
	}

	// A removed member: kept for the professor, no access for them.
	f.exec(t, `UPDATE class_members SET status = 'removed' WHERE id = $1`, memberB)
	if rec := f.do("GET", mp, "", badrC); rec.Code != http.StatusNotFound {
		t.Errorf("removed member reads: %d", rec.Code)
	}
	p = one(t, f.do("GET", pp, "", w.ProfA), http.StatusOK)
	var seen bool
	for _, a := range p.Assignees {
		if a.MemberID == memberB {
			seen = a.Status == "removed"
		}
	}
	if !seen {
		t.Errorf("removed member for the professor: %+v", p.Assignees)
	}
	if mine := one(t, f.do("GET", mp, "", w.StudentAC), http.StatusOK); len(mine.Assignees) != 1 {
		t.Errorf("a removed classmate shown to A: %+v", mine.Assignees)
	}
	f.exec(t, `UPDATE class_members SET status = 'active' WHERE id = $1`, memberB)

	// The list (bounded reads: one answer for both).
	if ps := list(t, f.do("GET", base, "", w.ProfA)); len(ps) != 2 || ps[0].ID != p.ID || ps[1].ID != other.ID {
		t.Errorf("list: %+v", ps)
	}

	// An archived class: read-only.
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, class)
	for _, c := range []struct {
		m, path, body string
		c             *http.Cookie
	}{
		{"PUT", pp, `{"title":"x"}`, w.ProfA}, {"POST", base, `{"title":"x"}`, w.ProfA}, {"PUT", pp + "/status", `{"status":"done"}`, w.ProfA},
		{"POST", pp + "/marks/publish", "", w.ProfA}, {"PUT", mp + "/status", `{"status":"done"}`, w.StudentAC},
		{"DELETE", mp + "/resources/" + uuid.NewString(), "", w.StudentAC},
	} {
		if rec := f.do(c.m, c.path, c.body, c.c); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
			t.Errorf("archived %s %s: %d %s", c.m, c.path, rec.Code, rec.Body)
		}
	}
	if rec := f.do("GET", mp, "", w.StudentAC); rec.Code != http.StatusOK {
		t.Errorf("archived read: %d", rec.Code)
	}
	f.exec(t, `UPDATE classes SET archived_at = NULL WHERE id = $1`, class)

	// Delete.
	if rec := f.do("DELETE", base+"/"+other.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Errorf("delete: %d", rec.Code)
	}
	if rec := f.do("GET", base+"/"+other.ID.String(), "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("deleted: %d", rec.Code)
	}
	_ = ctx
}

// TestPresentationFeedEvent (PR-T01s): a dated presentation in the iCal
// feed: its room as LOCATION, busy time, the class page's presentations tab.
func TestPresentationFeedEvent(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, memberA := f.class(t)
	base := "/app/classes/" + class.String() + "/presentations"
	when := time.Now().In(time.UTC).AddDate(0, 0, 2).Truncate(time.Hour)
	paris, _ := time.LoadLocation("Europe/Paris")
	p := one(t, f.do("POST", base, fmt.Sprintf(`{"title":"Graphes","scheduled_at":%q,"duration_minutes":20,"room":"Amphi; 2"}`, when.In(paris).Format("2006-01-02T15:04")), w.ProfA), http.StatusCreated)
	one(t, f.do("PUT", base+"/"+p.ID.String()+"/assignees", fmt.Sprintf(`{"member_ids":[%q]}`, memberA), w.ProfA), http.StatusOK)
	for _, c := range []struct {
		who string
		c   *http.Cookie
		url string
	}{
		{"professor", w.ProfA, "https://kourassa.test/workspace/" + w.A.Org.ID.String() + "/classes/" + class.String() + "?tab=presentations"},
		{"student", w.StudentAC, "https://kourassa.test/home/classes/" + class.String() + "?tab=presentations"},
	} {
		rec := f.do("POST", "/app/me/calendar/feed", "", c.c)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s feed: %d %s", c.who, rec.Code, rec.Body)
		}
		var v struct{ URL string }
		_ = json.Unmarshal(rec.Body.Bytes(), &v)
		i := strings.Index(v.URL, "/cal/")
		if i < 0 {
			t.Fatalf("feed url %q", v.URL)
		}
		out := f.do("GET", v.URL[i:], "", nil)
		ics := strings.ReplaceAll(out.Body.String(), "\r\n ", "")
		uid := "UID:presentation-" + p.ID.String() + "@kourassa\r\n"
		j := strings.Index(ics, uid)
		if out.Code != http.StatusOK || j < 0 {
			t.Fatalf("%s: no event in %d %s", c.who, out.Code, ics)
		}
		e := ics[j : j+strings.Index(ics[j:], "END:VEVENT")]
		for _, want := range []string{"DTSTART:" + when.Format("20060102T150405Z"), "DTEND:" + when.Add(20*time.Minute).Format("20060102T150405Z"),
			"SUMMARY:Exposé · Graphes — L3 Info", `LOCATION:Amphi\; 2`, "TRANSP:OPAQUE", "URL:" + c.url} {
			if !strings.Contains(e, want+"\r\n") {
				t.Errorf("%s: no %q in %s", c.who, want, e)
			}
		}
	}
}

// TestPresentationDataRights (PR-T01s): the export holds the student's
// presentations and her published marks only; the purge clears the motif
// and her resources; a member's deletion takes her rows and files.
func TestPresentationDataRights(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	org := w.A.Org.ID
	class, memberA := f.class(t)
	badr, memberB, badrC := f.student(t, class, "Badr")
	base := "/app/classes/" + class.String() + "/presentations"
	p := one(t, f.do("POST", base, `{"title":"=Les index","scheduled_at":"2027-01-15T10:00","room":"B12"}`, w.ProfA), http.StatusCreated)
	pp, mp := base+"/"+p.ID.String(), "/app/me/classes/"+class.String()+"/presentations/"+p.ID.String()
	one(t, f.do("PUT", pp+"/assignees", fmt.Sprintf(`{"member_ids":[%q,%q]}`, memberA, memberB), w.ProfA), http.StatusOK)
	p = one(t, f.do("PUT", pp+"/categories", `{"categories":[{"name":"Fond","max_points":20}]}`, w.ProfA), http.StatusOK)
	cat := p.Categories[0].ID
	one(t, f.do("PUT", pp+"/marks", fmt.Sprintf(`{"marks":[{"member_id":%q,"category_id":%q,"value":15},{"member_id":%q,"category_id":%q,"value":11}]}`, memberA, cat, memberB, cat), w.ProfA), http.StatusOK)
	fileA := f.upload(t, w.StudentAC, "mes-slides.pdf")
	one(t, f.do("POST", mp+"/resources", fmt.Sprintf(`{"file_id":%q}`, fileA), w.StudentAC), http.StatusCreated)
	fileB := f.upload(t, badrC, "badr.pdf")
	one(t, f.do("POST", mp+"/resources", fmt.Sprintf(`{"file_id":%q}`, fileB), badrC), http.StatusCreated)
	one(t, f.do("PUT", mp+"/status", `{"status":"excused","motif":"Raison A"}`, w.StudentAC), http.StatusOK)

	dr := datarights.New(f.api, datarights.Config{})
	export := func(account uuid.UUID) (datarights.Export, string) {
		t.Helper()
		var buf bytes.Buffer
		e, err := dr.Archive(ctx, &buf, account, org)
		if err != nil {
			t.Fatal(err)
		}
		return e, buf.String()
	}
	e, _ := export(w.StudentA.ID)
	if len(e.Presentations) != 1 || e.Presentations[0].Title != "=Les index" || e.Presentations[0].Motif == nil || *e.Presentations[0].Motif != "Raison A" ||
		e.Presentations[0].Files != "mes-slides.pdf" || e.Presentations[0].Status != "excused" {
		t.Errorf("export presentations: %+v", e.Presentations)
	}
	if len(e.PresentationMarks) != 0 {
		t.Errorf("unpublished marks exported: %+v", e.PresentationMarks)
	}
	one(t, f.do("POST", pp+"/marks/publish", "", w.ProfA), http.StatusOK)
	e, _ = export(w.StudentA.ID)
	if len(e.PresentationMarks) != 1 || e.PresentationMarks[0].Value != 15 || e.PresentationMarks[0].MaxPoints != 20 || e.PresentationMarks[0].Category != "Fond" {
		t.Errorf("published marks: %+v", e.PresentationMarks)
	}

	// Badr's purge: the motif cleared, his resource and file gone, his marks kept with the "former" member.
	f.exec(t, `UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now() - interval '8 days' WHERE id = $1`, badr)
	var former *uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT app_purge_student($1)`, badr).Scan(&former); err != nil || former == nil {
		t.Fatalf("purge: %v %v", former, err)
	}
	if n := f.count(t, `SELECT count(*) FROM presentations WHERE id = $1 AND status_motif = '-'`, p.ID); n != 1 {
		t.Errorf("motif after the purge: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM presentation_resources WHERE file_id = $1`, fileB); n != 0 {
		t.Errorf("Badr's resource after the purge: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM files WHERE id = $1`, fileB); n != 0 {
		t.Errorf("Badr's file after the purge: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM presentation_marks WHERE member_id = $1`, memberB); n != 1 {
		t.Errorf("Badr's mark after the purge: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM presentation_resources WHERE file_id = $1`, fileA); n != 1 {
		t.Errorf("A's resource after Badr's purge: %d", n)
	}

	// A's deletion from the class: her rows go, her file chosen for deletion.
	var res string
	if err := f.owner.QueryRow(ctx, `SELECT app_delete_class_member($1, $2, $3, $4)::text`, org, class, memberA, w.A.Professor.ID).Scan(&res); err != nil || strings.Contains(res, "error") {
		t.Fatalf("member delete: %s %v", res, err)
	}
	for _, q := range []string{`SELECT count(*) FROM presentation_assignees WHERE member_id = $1`, `SELECT count(*) FROM presentation_marks WHERE member_id = $1`,
		`SELECT count(*) FROM presentation_resources WHERE member_id = $1`} {
		if n := f.count(t, q, memberA); n != 0 {
			t.Errorf("%s: %d", q, n)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM files WHERE id = $1`, fileA); n != 0 {
		t.Errorf("A's file after her deletion: %d", n)
	}
}
