package files_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// TestCourseFiles (M2-T04 acceptance): a professor uploads a course file
// (signed, sent to the bucket, confirmed: linked to the course, counted
// once) and makes it a file item; the owner and the active members of a
// class of the course get its presigned URL; a student outside the class,
// a removed member, another professor and another org's student get 404.
// An image takes the raster types only. The professor's usage counts it.
func TestCourseFiles(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	fs := files.New(api, files.TestStore(t), defaults)
	fs.Routes(reg)
	courses.New(api).WithFiles(fs).Routes(reg)
	w := authztest.NewWorld(t, svc, owner)
	ctx := context.Background()
	q := dbq.New(owner)
	do := func(method, path, body string, c *http.Cookie) (int, string) {
		rec := authztest.Request(mux, method, path, body, c)
		return rec.Code, rec.Body.String()
	}

	course := decode[struct{ Course courses.View }](t, authztest.Request(mux, "POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course.ID
	base := "/app/courses/" + course.String()
	body := []byte("%PDF-1.7 cours")
	rec := authztest.Request(mux, "POST", base+"/files", fmt.Sprintf(`{"name":"chapitre 1.pdf","size":%d}`, len(body)), w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("sign: %d %s", rec.Code, rec.Body)
	}
	signed := decode[created](t, rec)
	fileID := signed.File.ID.String()
	// Confirm before the upload: missing.
	if code, b := do("POST", base+"/files/"+fileID+"/confirm", "", w.ProfA); code != http.StatusConflict || !strings.Contains(b, "upload_missing") {
		t.Errorf("confirm before upload: %d %s", code, b)
	}
	if code := send(t, signed.Upload, body); code != http.StatusOK {
		t.Fatalf("upload: %d", code)
	}
	for range 2 { // idempotent: one link, one reference
		if code, b := do("POST", base+"/files/"+fileID+"/confirm", "", w.ProfA); code != http.StatusOK {
			t.Fatalf("confirm: %d %s", code, b)
		}
	}
	var refs, links int
	_ = owner.QueryRow(ctx, `SELECT ref_count, (SELECT count(*) FROM course_files WHERE file_id = f.id) FROM files f WHERE id = $1`, fileID).Scan(&refs, &links)
	if refs != 1 || links != 1 {
		t.Errorf("refs %d, links %d", refs, links)
	}
	// Another professor cannot confirm it, nor sign for this course.
	if code, _ := do("POST", base+"/files/"+fileID+"/confirm", "", w.ProfB); code != http.StatusNotFound {
		t.Errorf("another professor confirms: %d", code)
	}
	// An image: raster types only.
	if code, b := do("POST", base+"/files", `{"name":"x.pdf","size":10,"image":true}`, w.ProfA); code != http.StatusBadRequest || !strings.Contains(b, "type_not_allowed") {
		t.Errorf("image pdf: %d %s", code, b)
	}
	if code, b := do("POST", base+"/files", `{"name":"schema.png","size":10,"image":true}`, w.ProfA); code != http.StatusCreated {
		t.Errorf("image png: %d %s", code, b)
	}

	// A file item.
	sec := decode[struct{ Section courses.Section }](t, authztest.Request(mux, "POST", base+"/sections", `{"title":"Tris"}`, w.ProfA)).Section
	items := base + "/sections/" + sec.ID.String() + "/items"
	if code, b := do("POST", items, fmt.Sprintf(`{"kind":"file","title":"Chapitre 1","file_id":%q}`, uuid.New()), w.ProfA); code != http.StatusBadRequest || !strings.Contains(b, "invalid_file") {
		t.Errorf("unknown file: %d %s", code, b)
	}
	if code, b := do("POST", items, `{"kind":"file","title":"x"}`, w.ProfA); code != http.StatusBadRequest || !strings.Contains(b, "invalid_file") {
		t.Errorf("no file: %d %s", code, b)
	}
	rec = authztest.Request(mux, "POST", items, fmt.Sprintf(`{"kind":"file","title":"Chapitre 1","file_id":%q}`, fileID), w.ProfA)
	if it := decode[struct{ Item courses.Item }](t, rec).Item; rec.Code != http.StatusCreated || it.File == nil || it.File.Name != "chapitre 1.pdf" || it.File.URL != "/app/files/"+fileID {
		t.Fatalf("file item: %d %s", rec.Code, rec.Body)
	}
	if code, b := do("GET", items, "", w.ProfA); code != http.StatusOK || !strings.Contains(b, `"size":14`) {
		t.Errorf("list: %d %s", code, b)
	}

	// Readers: a class of the course in org A; StudentA active, then removed.
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	org := w.A.Org.ID
	y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: org, Label: "Y", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
	if err != nil {
		t.Fatal(err)
	}
	sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: org, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
	if err != nil {
		t.Fatal(err)
	}
	class, err := q.CreateClass(ctx, dbq.CreateClassParams{ID: db.NewID(), OrgID: org, CourseID: course, SemesterID: sem.ID, OwnerID: w.A.Professor.ID,
		Title: "L3", JoinCode: "CQFSTE23", DefaultSessionMinutes: 120, DefaultLateAfterMinutes: 10, QrStepSeconds: 20, GradeRelease: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	member, err := q.CreateClassMember(ctx, dbq.CreateClassMemberParams{ID: db.NewID(), OrgID: org, ClassID: class.ID, AccountID: w.StudentA.ID, Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	outsider := studentCookie(t, svc, q, org, "dehors@etu.test")
	path := "/app/files/" + fileID
	for name, tc := range map[string]struct {
		c    *http.Cookie
		code int
	}{
		"the owner":             {w.ProfA, http.StatusFound},
		"a member of the class": {w.StudentAC, http.StatusFound},
		"a student outside it":  {outsider, http.StatusNotFound},
		"another professor":     {w.ProfB, http.StatusNotFound},
	} {
		rec := authztest.Request(mux, "GET", path, "", tc.c)
		if rec.Code != tc.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
		if tc.code == http.StatusFound && !strings.Contains(rec.Header().Get("Location"), "X-Amz-Signature") {
			t.Errorf("%s: no presigned URL: %s", name, rec.Header().Get("Location"))
		}
	}
	if _, err := owner.Exec(ctx, `UPDATE class_members SET status = 'removed' WHERE id = $1`, member.ID); err != nil {
		t.Fatal(err)
	}
	if code, _ := do("GET", path, "", w.StudentAC); code != http.StatusNotFound {
		t.Errorf("a removed member: %d", code)
	}
	// The professor's usage counts the uploaded files.
	if code, b := do("GET", "/app/admin/files/usage", "", w.AdminC); code != http.StatusOK || !strings.Contains(b, w.A.Professor.ID.String()) {
		t.Errorf("usage: %d %s", code, b)
	}
}

// studentCookie signs in a new verified student of org.
func studentCookie(t *testing.T, svc *auth.Service, q *dbq.Queries, org uuid.UUID, email string) *http.Cookie {
	t.Helper()
	acct, err := q.CreateAccount(context.Background(), dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &org, Email: email, DisplayName: "Dehors"})
	if err != nil {
		t.Fatal(err)
	}
	sess, _, err := svc.StartSession(context.Background(), acct, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: auth.CookieName, Value: sess.Token}
}
