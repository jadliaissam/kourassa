package writtenexams_test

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
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
	"github.com/jadliaissam/kourassa/backend/internal/writtenexams"
)

func TestMain(m *testing.M) { testdb.Main(m) }

// memStore is a bucket in memory: an upload is the test's Put.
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
	store *memStore
	w     *authztest.World
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, authn)
	store := &memStore{objs: map[string]files.Object{}}
	fs := files.New(api, store, files.Limits{MaxBytes: 25 << 20, Types: config.DefaultUploadTypes})
	fs.Routes(reg)
	grading.New(api).Routes(reg)
	writtenexams.New(api).WithFiles(fs).Routes(reg)
	return fixture{h: mux, owner: owner, store: store, w: authztest.NewWorld(t, authn, owner)}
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
		Title: "L3 Info", JoinCode: "EXAMBCDE", DefaultSessionMinutes: 120, DefaultLateAfterMinutes: 10, QrStepSeconds: 20, GradeRelease: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	member = db.NewID()
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, member, org, cl.ID, f.w.StudentA.ID)
	return cl.ID, member
}

// upload signs a scan as c and stores its bytes; its id.
func (f fixture) upload(t *testing.T, c *http.Cookie, name string) uuid.UUID {
	t.Helper()
	rec := f.do("POST", "/app/files", fmt.Sprintf(`{"purpose":"written_exam_copy","name":%q,"size":1000}`, name), c)
	if rec.Code != http.StatusCreated {
		t.Fatalf("sign %s: %d %s", name, rec.Code, rec.Body)
	}
	var v struct {
		File   struct{ ID uuid.UUID }
		Upload files.Presigned
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &v)
	_ = f.store.Put(context.Background(), strings.TrimPrefix(v.Upload.URL, "mem://"), make([]byte, 1000), v.Upload.Headers["Content-Type"])
	return v.File.ID
}

type exam struct {
	ID          uuid.UUID
	Title       string
	MaxPoints   float64 `json:"max_points"`
	Date        *time.Time
	PublishedAt *time.Time `json:"published_at"`
	CopiesCount int        `json:"copies_count"`
	Marked      int
	Copies      []struct {
		ID       uuid.UUID
		MemberID uuid.UUID `json:"member_id"`
		Name     string
		URL      string
	}
}

func decodeExam(t *testing.T, rec *httptest.ResponseRecorder) exam {
	t.Helper()
	var v struct{ Exam exam }
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v.Exam
}

func TestWrittenExams(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, member := f.class(t)
	base := "/app/classes/" + class.String() + "/written-exams"

	// Create: a draft manual column of the gradebook, 20 points by default.
	rec := f.do("POST", base, `{"title":"Examen final","date":"2026-12-16T00:00:00Z"}`, w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	e := decodeExam(t, rec)
	if e.Title != "Examen final" || e.MaxPoints != 20 || e.Date == nil || e.PublishedAt != nil {
		t.Fatalf("created: %+v", e)
	}
	if n := f.count(t, `SELECT count(*) FROM assessments WHERE id = $1 AND kind = 'manual'`, e.ID); n != 1 {
		t.Fatalf("column: %d", n)
	}
	if rec := f.do("POST", base, `{"title":""}`, w.ProfA); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty title: %d", rec.Code)
	}
	// Another professor sees nothing; a student can't reach the professor's routes.
	if rec := f.do("GET", base, "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Fatalf("other professor: %d", rec.Code)
	}
	if rec := f.do("GET", base, "", w.StudentAC); rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
		t.Fatalf("student: %d", rec.Code)
	}

	// A scan of the student's copy.
	file := f.upload(t, w.ProfA, "copie-p1.jpg")
	exPath := base + "/" + e.ID.String()
	rec = f.do("POST", exPath+"/copies", fmt.Sprintf(`{"member_id":%q,"file_id":%q}`, member, file), w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add copy: %d %s", rec.Code, rec.Body)
	}
	e = decodeExam(t, rec)
	if len(e.Copies) != 1 || e.Copies[0].MemberID != member || e.CopiesCount != 1 {
		t.Fatalf("copies: %+v", e)
	}
	cp := e.Copies[0]
	// The same file twice, a stranger as member: refused.
	if rec := f.do("POST", exPath+"/copies", fmt.Sprintf(`{"member_id":%q,"file_id":%q}`, member, file), w.ProfA); errCode(rec) != "invalid_file_id" {
		t.Fatalf("twice: %d %s", rec.Code, rec.Body)
	}
	other := f.upload(t, w.ProfA, "copie-p2.jpg")
	if rec := f.do("POST", exPath+"/copies", fmt.Sprintf(`{"member_id":%q,"file_id":%q}`, uuid.New(), other), w.ProfA); errCode(rec) != "invalid_member" {
		t.Fatalf("stranger: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", exPath+"/copies/"+cp.ID.String(), "", w.ProfA); rec.Code != http.StatusFound {
		t.Fatalf("download: %d %s", rec.Code, rec.Body)
	}

	// The mark is the gradebook's cell; the student sees nothing until published.
	if rec := f.do("PUT", "/app/classes/"+class.String()+"/gradebook/columns/"+e.ID.String()+"/grades/"+member.String(), `{"value":14.5}`, w.ProfA); rec.Code != http.StatusOK && rec.Code != http.StatusNoContent {
		t.Fatalf("mark: %d %s", rec.Code, rec.Body)
	}
	me := "/app/me/classes/" + class.String()
	myCopy := me + "/written-exams/" + e.ID.String() + "/copies/" + cp.ID.String()
	if rec := f.do("GET", myCopy, "", w.StudentAC); rec.Code != http.StatusNotFound {
		t.Fatalf("draft copy: %d", rec.Code)
	}
	if rec := f.do("POST", "/app/classes/"+class.String()+"/gradebook/publish", fmt.Sprintf(`{"assessment_ids":[%q]}`, e.ID), w.ProfA); rec.Code >= 300 {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	rec = f.do("GET", base, "", w.ProfA)
	var list struct{ Exams []exam }
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Exams) != 1 || list.Exams[0].Marked != 1 || list.Exams[0].PublishedAt == nil {
		t.Fatalf("list: %s", rec.Body)
	}
	rec = f.do("GET", me+"/grades", "", w.StudentAC)
	var grades struct {
		Columns []struct {
			ID          uuid.UUID
			WrittenExam bool `json:"written_exam"`
			Cell        struct{ Value *float64 }
			Copies      []struct{ URL string }
		}
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &grades)
	if len(grades.Columns) != 1 || !grades.Columns[0].WrittenExam || len(grades.Columns[0].Copies) != 1 || grades.Columns[0].Copies[0].URL != myCopy {
		t.Fatalf("student grades: %s", rec.Body)
	}
	if rec := f.do("GET", myCopy, "", w.StudentAC); rec.Code != http.StatusFound {
		t.Fatalf("my copy: %d %s", rec.Code, rec.Body)
	}

	// Remove the scan; deleting the column removes the exam.
	if rec := f.do("DELETE", exPath+"/copies/"+cp.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	if n := f.count(t, `SELECT count(*) FROM written_exam_copies`); n != 0 {
		t.Fatalf("copies left: %d", n)
	}
	f.do("POST", exPath+"/copies", fmt.Sprintf(`{"member_id":%q,"file_id":%q}`, member, other), w.ProfA)
	if rec := f.do("DELETE", "/app/classes/"+class.String()+"/gradebook/columns/"+e.ID.String(), "", w.ProfA); rec.Code >= 300 {
		t.Fatalf("delete column: %d %s", rec.Code, rec.Body)
	}
	if n := f.count(t, `SELECT count(*) FROM written_exams`) + f.count(t, `SELECT count(*) FROM written_exam_copies`); n != 0 {
		t.Fatalf("left after delete: %d", n)
	}
}
