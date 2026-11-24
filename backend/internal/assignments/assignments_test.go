package assignments_test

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

	"github.com/jadliaissam/kourassa/backend/internal/assignments"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/rubrics"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

type fixture struct {
	h     http.Handler
	owner *pgxpool.Pool
	api   *pgxpool.Pool // the application role (the plan test)
	w     *authztest.World
	now   *time.Time
}

// newFixture: the assignment, gradebook and files routes on the dev MinIO
// (S3_TEST_ENDPOINT; skipped without it); the clock at 2026-04-06 09:00 in
// Casablanca (UTC+1).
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
	// The bucket may not exist on a fresh MinIO (CI): a signed PUT to the bucket's own key creates it, as the lab fixtures do.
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
	now := time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC)
	f := fixture{h: mux, owner: owner, api: api, w: authztest.NewWorld(t, authn, owner), now: &now}
	assignments.New(api).WithFiles(fs).WithClock(func() time.Time { return *f.now }).Routes(reg)
	grading.New(api).Routes(reg)
	rubrics.New(api).Routes(reg)
	if _, err := owner.Exec(context.Background(), `UPDATE orgs SET timezone = 'Africa/Casablanca'`); err != nil {
		t.Fatal(err)
	}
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

func errCode(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

// class makes a class of org A's professor with student A an active member.
func (f fixture) class(t *testing.T) (class, member uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(f.owner)
	org, prof := f.w.A.Org.ID, f.w.A.Professor.ID
	start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
	y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: org, Label: "Y", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
	if err != nil {
		t.Fatal(err)
	}
	sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: org, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
	if err != nil {
		t.Fatal(err)
	}
	course, err := q.CreateCourse(ctx, dbq.CreateCourseParams{ID: db.NewID(), OwnerID: prof, Title: "BD", Language: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	cl, err := q.CreateClass(ctx, dbq.CreateClassParams{ID: db.NewID(), OrgID: org, CourseID: course.ID, SemesterID: sem.ID, OwnerID: prof,
		Title: "L3", JoinCode: "ASGNBCDE", DefaultSessionMinutes: 120, DefaultLateAfterMinutes: 10, QrStepSeconds: 20, GradeRelease: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	member = db.NewID()
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, member, org, cl.ID, f.w.StudentA.ID)
	return cl.ID, member
}

// student signs in a new student of org A, an active member of class.
func (f fixture) student(t *testing.T, class uuid.UUID) *http.Cookie {
	t.Helper()
	id, token := uuid.New(), "student-session-token-"+uuid.NewString()
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name) VALUES ($1, 'student', $2, $3, 'Badr')`, id, f.w.A.Org.ID, id.String()+"@etu.test")
	f.exec(t, `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id) VALUES (gen_random_uuid(), $1, sha256($2::bytea), now() + interval '1 hour', $3)`, id, token, f.w.A.Org.ID)
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES (gen_random_uuid(), $1, $2, $3, 'active')`, f.w.A.Org.ID, class, id)
	return &http.Cookie{Name: auth.CookieName, Value: token}
}

// upload signs a file of purpose as c and sends its bytes; its id.
func (f fixture) upload(t *testing.T, c *http.Cookie, purpose, name string) uuid.UUID {
	t.Helper()
	body := []byte("%PDF-1.4 devoir " + name)
	rec := f.do("POST", "/app/files", fmt.Sprintf(`{"purpose":%q,"name":%q,"size":%d}`, purpose, name, len(body)), c)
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

func assignment(t *testing.T, rec *httptest.ResponseRecorder) assignments.Assignment {
	t.Helper()
	var v struct{ Assignment assignments.Assignment }
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %d %s: %v", rec.Code, rec.Body, err)
	}
	return v.Assignment
}

func (f fixture) mine(t *testing.T, class uuid.UUID, c *http.Cookie) []assignments.Mine {
	t.Helper()
	var v struct{ Assignments []assignments.Mine }
	rec := f.do("GET", "/app/me/classes/"+class.String()+"/assignments", "", c)
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
		t.Fatalf("mine: %d %s", rec.Code, rec.Body)
	}
	return v.Assignments
}

func (f fixture) audits(t *testing.T, action string) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = $1`, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestAssignments (M5-T02a): an assignment is a gradebook column with its
// instructions; a draft is unseen; open, a student submits text and files,
// each change a revision, until the due date on the server's clock; the
// professor reads every submission and its revisions and downloads the
// files; the column keeps its due date and is not deleted once submitted
// to; another professor, another class, a pending member and an archived
// class are refused.
func TestAssignments(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	class, member := f.class(t)
	base := "/app/classes/" + class.String() + "/assignments"
	body := `{"title":"Devoir 1","max_points":20,"category_id":null,"opens_at":"","closes_at":"2026-04-10T18:00","body_md":"# Consignes\n\nRendez un PDF."}`

	// Refusals at creation.
	for name, tc := range map[string]struct{ body, code string }{
		"no due date":         {`{"title":"D","max_points":20,"opens_at":"","closes_at":""}`, "invalid_dates"},
		"due before opening":  {`{"title":"D","max_points":20,"opens_at":"2026-04-11T08:00","closes_at":"2026-04-10T18:00"}`, "invalid_dates"},
		"no title":            {`{"title":" ","max_points":20,"closes_at":"2026-04-10T18:00"}`, "invalid_title"},
		"points":              {`{"title":"D","max_points":0,"closes_at":"2026-04-10T18:00"}`, "invalid_max_points"},
		"another class's cat": {fmt.Sprintf(`{"title":"D","max_points":20,"category_id":%q,"closes_at":"2026-04-10T18:00"}`, uuid.New()), "invalid_category"},
	} {
		if rec := f.do("POST", base, tc.body, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != tc.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	for name, c := range map[string]*http.Cookie{"another org's professor": w.ProfB} {
		if rec := f.do("POST", base, body, c); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	for name, c := range map[string]*http.Cookie{"a student": w.StudentAC, "the admin": w.AdminC, "an impersonation": w.ImpersonatingA} {
		if rec := f.do("POST", base, body, c); rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}

	rec := f.do("POST", base, body, w.ProfA)
	d := assignment(t, rec)
	casa := time.FixedZone("casa", 3600)
	if rec.Code != http.StatusCreated || d.State != assignments.Draft || d.MaxPoints != 20 || d.ClosesAt == nil || !d.ClosesAt.Equal(time.Date(2026, 4, 10, 18, 0, 0, 0, casa)) || d.BodyMD == "" {
		t.Fatalf("create: %d %+v", rec.Code, d)
	}
	one := base + "/" + d.ID.String()
	// Its gradebook column: a manual column, titled, due.
	var kind, title string
	if err := f.owner.QueryRow(ctx, `SELECT kind, title FROM assessments WHERE id = $1`, d.ID).Scan(&kind, &title); err != nil || kind != "manual" || title != "Devoir 1" {
		t.Fatalf("column: %s %s %v", kind, title, err)
	}
	// A draft is unseen.
	if got := f.mine(t, class, w.StudentAC); len(got) != 0 {
		t.Fatalf("a draft seen: %+v", got)
	}
	if rec := f.do("PUT", "/app/me/classes/"+class.String()+"/assignments/"+d.ID.String()+"/submission", `{"rev":0,"text_md":"x","file_ids":[]}`, w.StudentAC); rec.Code != http.StatusNotFound {
		t.Errorf("save to a draft: %d", rec.Code)
	}
	if rec := f.do("POST", one+"/open", "", w.ProfA); rec.Code != http.StatusOK || assignment(t, rec).State != assignments.Open {
		t.Fatalf("open: %d %s", rec.Code, rec.Body)
	}
	got := f.mine(t, class, w.StudentAC)
	if len(got) != 1 || got[0].Title != "Devoir 1" || got[0].Submission != nil || got[0].BodyMD == "" {
		t.Fatalf("seen: %+v", got)
	}

	// Submissions.
	save := "/app/me/classes/" + class.String() + "/assignments/" + d.ID.String() + "/submission"
	rapport := f.upload(t, w.StudentAC, "assignment_submission", "rapport.pdf")
	labFile := f.upload(t, w.StudentAC, "lab_submission", "tp.pdf")
	badr := f.student(t, class)
	theirs := f.upload(t, badr, "assignment_submission", "badr.pdf")
	for name, tc := range map[string]struct{ body, code string }{
		"empty":           {`{"rev":0,"text_md":"  ","file_ids":[]}`, "invalid_submission"},
		"a lab's file":    {fmt.Sprintf(`{"rev":0,"text_md":"x","file_ids":[%q]}`, labFile), "invalid_file_id"},
		"another's file":  {fmt.Sprintf(`{"rev":0,"text_md":"x","file_ids":[%q]}`, theirs), "invalid_file_id"},
		"a file twice":    {fmt.Sprintf(`{"rev":0,"text_md":"x","file_ids":[%q,%q]}`, rapport, rapport), "invalid_file_id"},
		"six files":       {fmt.Sprintf(`{"rev":0,"text_md":"x","file_ids":[%q,%q,%q,%q,%q,%q]}`, uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()), "too_many_files"},
		"too long a text": {fmt.Sprintf(`{"rev":0,"text_md":%q,"file_ids":[]}`, strings.Repeat("é", 50001)), "invalid_submission"},
	} {
		if rec := f.do("PUT", save, tc.body, w.StudentAC); rec.Code != http.StatusBadRequest || errCode(rec) != tc.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	var v struct{ Submission assignments.Submitted }
	rec = f.do("PUT", save, fmt.Sprintf(`{"rev":0,"text_md":"Mon rapport.","file_ids":[%q]}`, rapport), w.StudentAC)
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil || v.Submission.Rev != 1 || len(v.Submission.Files) != 1 || v.Submission.Files[0].ID != rapport {
		t.Fatalf("first save: %d %s", rec.Code, rec.Body)
	}
	// The same again: no revision. A stale rev: 409 with the stored one.
	if rec := f.do("PUT", save, fmt.Sprintf(`{"rev":1,"text_md":"Mon rapport.","file_ids":[%q]}`, rapport), w.StudentAC); rec.Code != http.StatusOK {
		t.Errorf("same again: %d", rec.Code)
	}
	rec = f.do("PUT", save, `{"rev":0,"text_md":"autre","file_ids":[]}`, w.StudentAC)
	if rec.Code != http.StatusConflict || errCode(rec) != "submission_changed" || !strings.Contains(rec.Body.String(), "Mon rapport.") {
		t.Errorf("stale: %d %s", rec.Code, rec.Body)
	}
	rec = f.do("PUT", save, `{"rev":1,"text_md":"Mon rapport, corrigé.","file_ids":[]}`, w.StudentAC)
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil || v.Submission.Rev != 2 || len(v.Submission.Files) != 0 {
		t.Fatalf("second save: %d %s", rec.Code, rec.Body)
	}
	if n := f.audits(t, "assignment.submitted"); n != 2 {
		t.Errorf("audits: %d", n)
	}
	// The student's view holds it.
	if got := f.mine(t, class, w.StudentAC); got[0].Submission == nil || got[0].Submission.Rev != 2 {
		t.Errorf("mine after: %+v", got[0].Submission)
	}

	// The professor: the students with their submission, the revisions newest first, the files.
	var list struct{ Students []assignments.Row }
	_ = json.Unmarshal(f.do("GET", one+"/submissions", "", w.ProfA).Body.Bytes(), &list)
	if len(list.Students) != 2 {
		t.Fatalf("students: %+v", list.Students)
	}
	var sid uuid.UUID
	for _, s := range list.Students {
		if s.SubmissionID != nil {
			sid = *s.SubmissionID
		}
	}
	var sub struct{ Submission assignments.Submission }
	rec = f.do("GET", one+"/submissions/"+sid.String(), "", w.ProfA)
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &sub) != nil || len(sub.Submission.Revisions) != 2 || sub.Submission.Revisions[0].Rev != 2 ||
		len(sub.Submission.Revisions[1].Files) != 1 || sub.Submission.Revisions[1].Files[0].ID != rapport {
		t.Fatalf("submission: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", "/app/files/"+rapport.String(), "", w.ProfA); rec.Code != http.StatusFound {
		t.Errorf("the professor downloads: %d", rec.Code)
	}
	if rec := f.do("GET", "/app/files/"+rapport.String(), "", badr); rec.Code != http.StatusNotFound {
		t.Errorf("a classmate downloads: %d", rec.Code)
	}
	if rec := f.do("GET", one+"/submissions/"+sid.String(), "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another org reads: %d", rec.Code)
	}

	// The column: its due date kept, not deleted once submitted to.
	if rec := f.do("PUT", "/app/classes/"+class.String()+"/gradebook/columns/"+d.ID.String(), `{"title":"Devoir 1","max_points":20,"closes_at":null}`, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "assignment_due" {
		t.Errorf("clearing the due date: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", "/app/classes/"+class.String()+"/gradebook/columns/"+d.ID.String(), "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "has_submissions" {
		t.Errorf("deleting the column: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", one, "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "has_submissions" {
		t.Errorf("deleting the assignment: %d %s", rec.Code, rec.Body)
	}
	// Updated: the due date moved through the assignment, the column follows.
	upd := `{"title":"Devoir 1 (rapport)","max_points":20,"category_id":null,"opens_at":"","closes_at":"2026-04-12T18:00","body_md":"# Consignes"}`
	if rec := f.do("PUT", one, upd, w.ProfA); rec.Code != http.StatusOK || assignment(t, rec).Title != "Devoir 1 (rapport)" {
		t.Errorf("update: %d %s", rec.Code, rec.Body)
	}

	// Past the due date (the server's clock): refused.
	*f.now = time.Date(2026, 4, 12, 17, 0, 1, 0, time.UTC) // 18:00:01 in Casablanca
	if rec := f.do("PUT", save, `{"rev":2,"text_md":"trop tard","file_ids":[]}`, w.StudentAC); rec.Code != http.StatusConflict || errCode(rec) != "assignment_closed" {
		t.Errorf("past due: %d %s", rec.Code, rec.Body)
	}
	// The gradebook past the due date (M5-T02b; its own clock is the real
	// one: the due date moved to the past): the student who submitted waits
	// for the grade (pending), the classmate who did not is missing; graded
	// through the cell route, graded.
	f.exec(t, `UPDATE assessments SET closes_at = now() - interval '1 minute' WHERE id = $1`, d.ID)
	cells := func() map[string]string {
		var v grading.GradebookView
		rec := f.do("GET", "/app/classes/"+class.String()+"/gradebook", "", w.ProfA)
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
			t.Fatalf("gradebook: %d %s", rec.Code, rec.Body)
		}
		out := map[string]string{}
		for j, c := range v.Columns {
			if c.ID == d.ID {
				for _, s := range v.Students {
					out[s.MemberID.String()] = s.Cells[j].Status
				}
			}
		}
		return out
	}
	if got := cells(); got[member.String()] != "pending" || len(got) != 2 {
		t.Errorf("submitted, ungraded: %v", got)
	} else {
		for m, st := range got {
			if m != member.String() && st != "missing" {
				t.Errorf("not submitted: %s", st)
			}
		}
	}
	// Publishing while a submission waits for its grade (M5-T02d): refused
	// until confirmed; the column says how many wait.
	publish := func(body string) *httptest.ResponseRecorder {
		return f.do("POST", "/app/classes/"+class.String()+"/gradebook/publish", body, w.ProfA)
	}
	published := func() (at *time.Time) {
		if err := f.owner.QueryRow(context.Background(), `SELECT grades_published_at FROM assessments WHERE id = $1`, d.ID).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	for _, body := range []string{`{"all":true}`, fmt.Sprintf(`{"assessment_ids":[%q]}`, d.ID), `{"all":true,"confirm_ungraded":false}`} {
		if rec := publish(body); rec.Code != http.StatusConflict || errCode(rec) != "ungraded_work" {
			t.Errorf("publish %s with a submission to grade: %d %s", body, rec.Code, rec.Body)
		}
	}
	if published() != nil {
		t.Fatal("a refused publish published")
	}
	var pv grading.PublishView
	if rec := publish(`{"all":true,"confirm_ungraded":true}`); rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &pv) != nil || published() == nil {
		t.Fatalf("confirmed publish: %d %s", rec.Code, rec.Body)
	}
	for j, c := range pv.Columns {
		if c.ID != d.ID {
			continue
		}
		if c.ToGrade != 1 {
			t.Errorf("column to grade: %d, want 1", c.ToGrade)
		}
		for _, s := range pv.Students {
			if s.Cells[j].ToGrade != (s.MemberID == member) {
				t.Errorf("cell of %s to grade: %v", s.MemberID, s.Cells[j].ToGrade)
			}
		}
	}
	if rec := f.do("POST", "/app/classes/"+class.String()+"/gradebook/unpublish", fmt.Sprintf(`{"assessment_ids":[%q]}`, d.ID), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("unpublish: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", "/app/classes/"+class.String()+"/gradebook/columns/"+d.ID.String()+"/grades/"+member.String(), `{"value":15}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("grade: %d %s", rec.Code, rec.Body)
	}
	// Graded: nothing waits, a publish needs no confirmation.
	if rec := publish(fmt.Sprintf(`{"assessment_ids":[%q]}`, d.ID)); rec.Code != http.StatusOK {
		t.Errorf("publish once graded: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", "/app/classes/"+class.String()+"/gradebook/unpublish", fmt.Sprintf(`{"assessment_ids":[%q]}`, d.ID), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("unpublish: %d %s", rec.Code, rec.Body)
	}
	if got := cells(); got[member.String()] != "graded" {
		t.Errorf("graded: %v", got)
	}
	f.exec(t, `UPDATE assessments SET closes_at = '2026-04-12T17:00:00Z' WHERE id = $1`, d.ID)
	*f.now = time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC)
	// A pending member: unseen; an archived class: read only.
	f.exec(t, `UPDATE class_members SET status = 'pending' WHERE class_id = $1 AND account_id <> $2`, class, w.StudentA.ID)
	if rec := f.do("PUT", save, `{"rev":0,"text_md":"x","file_ids":[]}`, badr); rec.Code != http.StatusNotFound {
		t.Errorf("pending: %d", rec.Code)
	}
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, class)
	if rec := f.do("PUT", save, `{"rev":2,"text_md":"x","file_ids":[]}`, w.StudentAC); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived: %d %s", rec.Code, rec.Body)
	}

	// A draft without submissions is deleted with its column, unless a
	// rattrapage column replaces it (409, not a foreign-key error).
	f.exec(t, `UPDATE classes SET archived_at = NULL, purge_at = NULL WHERE id = $1`, class)
	other := assignment(t, f.do("POST", base, body, w.ProfA))
	rec = f.do("POST", "/app/classes/"+class.String()+"/gradebook/columns", fmt.Sprintf(`{"title":"Rattrapage","max_points":20,"replaces_id":%q}`, other.ID), w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("rattrapage: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", base+"/"+other.ID.String(), "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "has_rattrapage" {
		t.Errorf("delete with a rattrapage: %d %s", rec.Code, rec.Body)
	}
	f.exec(t, `DELETE FROM assessments WHERE replaces_assessment_id = $1`, other.ID)
	if rec := f.do("DELETE", base+"/"+other.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete a draft: %d %s", rec.Code, rec.Body)
	}
	var n int
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM assessments WHERE id = $1`, other.ID).Scan(&n)
	if n != 0 {
		t.Errorf("its column stayed")
	}
}
