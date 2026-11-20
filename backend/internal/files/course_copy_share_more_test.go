package files_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// shareWorld is the setting of the M10-T04b review tests: A's professor
// (w.ProfA) and a colleague of A's org (cc), the files and courses routes on
// mux, a MinIO store.
type shareWorld struct {
	t          *testing.T
	ctx        context.Context
	owner, api *pgxpool.Pool
	mux        *http.ServeMux
	store      files.Store
	w          *authztest.World
	colleague  dbq.Account
	cc         *http.Cookie
}

func newShareWorld(t *testing.T) *shareWorld {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	store := files.TestStore(t)
	fs := files.New(api, store, defaults)
	fs.Routes(reg)
	courses.New(api).WithFiles(fs).Routes(reg)
	w := authztest.NewWorld(t, svc, owner)
	ctx := context.Background()
	q := dbq.New(owner)
	colleague, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleProfessor, Email: "copieur@world-a.test", DisplayName: "Copieur"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.AddOrgMembership(ctx, dbq.AddOrgMembershipParams{OrgID: w.A.Org.ID, ProfessorID: colleague.ID}); err != nil {
		t.Fatal(err)
	}
	sess, _, err := svc.StartSession(ctx, colleague, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	return &shareWorld{t: t, ctx: ctx, owner: owner, api: api, mux: mux, store: store, w: w, colleague: colleague,
		cc: &http.Cookie{Name: auth.CookieName, Value: sess.Token}}
}

func (s *shareWorld) do(c *http.Cookie, method, path, body string) (int, string) {
	rec := authztest.Request(s.mux, method, path, body, c)
	return rec.Code, rec.Body.String()
}

// must fails the test unless the request answers want; the body.
func (s *shareWorld) must(want int, c *http.Cookie, method, path, body string) string {
	s.t.Helper()
	code, b := s.do(c, method, path, body)
	if code != want {
		s.t.Fatalf("%s %s: %d, want %d: %s", method, path, code, want, b)
	}
	return b
}

func coursePath(id uuid.UUID) string { return "/app/courses/" + id.String() }

func (s *shareWorld) course(c *http.Cookie, title string) uuid.UUID {
	s.t.Helper()
	return decode[struct{ Course courses.View }](s.t, authztest.Request(s.mux, "POST", "/app/courses", fmt.Sprintf(`{"title":%q,"language":"fr"}`, title), c)).Course.ID
}

func (s *shareWorld) section(c *http.Cookie, course uuid.UUID, title string) uuid.UUID {
	s.t.Helper()
	return decode[struct{ Section courses.Section }](s.t, authztest.Request(s.mux, "POST", coursePath(course)+"/sections", fmt.Sprintf(`{"title":%q}`, title), c)).Section.ID
}

// upload signs, sends and confirms one file of course as c.
func (s *shareWorld) upload(c *http.Cookie, course uuid.UUID, name string, image bool) uuid.UUID {
	s.t.Helper()
	body := []byte("\x89PNG revue " + name)
	rec := authztest.Request(s.mux, "POST", coursePath(course)+"/files", fmt.Sprintf(`{"name":%q,"size":%d,"image":%v}`, name, len(body), image), c)
	if rec.Code != http.StatusCreated {
		s.t.Fatalf("sign %s: %d %s", name, rec.Code, rec.Body)
	}
	x := decode[created](s.t, rec)
	if code := send(s.t, x.Upload, body); code != http.StatusOK {
		s.t.Fatalf("upload %s: %d", name, code)
	}
	s.must(http.StatusOK, c, "POST", coursePath(course)+"/files/"+x.File.ID.String()+"/confirm", "")
	return x.File.ID
}

func (s *shareWorld) share(c *http.Cookie, course, with uuid.UUID, role string) {
	s.t.Helper()
	if code, b := s.do(c, "PUT", coursePath(course)+"/collaborators/"+with.String(), fmt.Sprintf(`{"role":%q}`, role)); code/100 != 2 {
		s.t.Fatalf("share %s: %d %s", role, code, b)
	}
}

func (s *shareWorld) count(query string, args ...any) (n int) {
	s.t.Helper()
	if err := s.owner.QueryRow(s.ctx, query, args...).Scan(&n); err != nil {
		s.t.Fatal(err)
	}
	return n
}

func (s *shareWorld) key(file uuid.UUID) (k string) {
	s.t.Helper()
	if err := s.owner.QueryRow(s.ctx, `SELECT object_key FROM files WHERE id = $1`, file).Scan(&k); err != nil {
		s.t.Fatal(err)
	}
	return k
}

func (s *shareWorld) inBucket(key string) bool {
	s.t.Helper()
	_, err := s.store.Stat(s.ctx, key)
	if err != nil && !errors.Is(err, files.ErrNotFound) {
		s.t.Fatal(err)
	}
	return err == nil
}

// written counts the copier's rows: what a refused copy must not add.
func (s *shareWorld) written() int {
	return s.count(`SELECT (SELECT count(*) FROM course_sections WHERE owner_id = $1) + (SELECT count(*) FROM course_items WHERE owner_id = $1)
		+ (SELECT count(*) FROM questions WHERE owner_id = $1) + (SELECT count(*) FROM files WHERE owner_id = $1)
		+ (SELECT count(*) FROM course_files WHERE owner_id = $1)`, s.colleague.ID)
}

// TestCopyFromSharedCourseFileGone (M10-T04b review): a source file deleted
// by its owner while a copy reads it. The owner's delete holds the object's
// advisory lock (as the files delete does through the job's lock order);
// the copy has read the source rows and waits on that lock; once the delete
// commits, the copy finds the row gone: 409 file_gone, nothing written.
func TestCopyFromSharedCourseFileGone(t *testing.T) {
	s := newShareWorld(t)
	src := s.course(s.w.ProfA, "Source")
	sec := s.section(s.w.ProfA, src, "Images")
	img := s.upload(s.w.ProfA, src, "image.png", true)
	s.must(http.StatusCreated, s.w.ProfA, "POST", coursePath(src)+"/sections/"+sec.String()+"/items",
		fmt.Sprintf(`{"kind":"page","title":"Page","body_md":"![i](/app/files/%s)"}`, img))
	s.share(s.w.ProfA, src, s.colleague.ID, "copy")
	mine := s.course(s.cc, "Mien")
	before := s.written()

	tx, err := s.owner.Begin(s.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(s.ctx) }()
	if _, err := tx.Exec(s.ctx, `SELECT pg_advisory_xact_lock(hashtextextended('files.object:' || $1, 0))`, s.key(img)); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(s.ctx, `DELETE FROM course_files WHERE file_id = $1`, img); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(s.ctx, `DELETE FROM files WHERE id = $1`, img); err != nil {
		t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- authztest.Request(s.mux, "POST", coursePath(mine)+"/sections/copy", fmt.Sprintf(`{"source_id":%q,"section_ids":[%q]}`, src, sec), s.cc)
	}()
	// The copy waits on the object's lock: it has read the source rows.
	for deadline := time.Now().Add(10 * time.Second); ; {
		if s.count(`SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted`) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the copy never waited on the object's lock")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := tx.Commit(s.ctx); err != nil {
		t.Fatal(err)
	}
	rec := <-done
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "file_gone") {
		t.Fatalf("a source file gone meanwhile: %d %s", rec.Code, rec.Body)
	}
	if after := s.written(); after != before {
		t.Errorf("a refused copy wrote %d rows", after-before)
	}
}

// TestCopyFromSharedCourseUnmappedFile (M10-T04b review): the file mapping
// is read before the inserts and a shared source is not locked, so a page or
// prompt edited in between can show a source file the copy did not map. A
// test trigger makes that edit deterministically, inside the copy's
// transaction, after the mapping is read (when the copy links its files);
// the copy is refused (409) and nothing is written. A reference to no file
// of the source course (already broken there) does not refuse a copy.
func TestCopyFromSharedCourseUnmappedFile(t *testing.T) {
	s := newShareWorld(t)
	src := s.course(s.w.ProfA, "Source")
	sec := s.section(s.w.ProfA, src, "Images")
	img, other := s.upload(s.w.ProfA, src, "image.png", true), s.upload(s.w.ProfA, src, "autre.png", true)
	page := decode[struct{ Item struct{ ID uuid.UUID } }](t, authztest.Request(s.mux, "POST", coursePath(src)+"/sections/"+sec.String()+"/items",
		fmt.Sprintf(`{"kind":"page","title":"Page","body_md":"![i](/app/files/%s) ![x](/app/files/%s)"}`, img, uuid.New()), s.w.ProfA)).Item.ID
	rec := authztest.Request(s.mux, "POST", coursePath(src)+"/questions",
		fmt.Sprintf(`{"kind":"true_false","prompt_md":"Vrai ? ![i](/app/files/%s)","value":true}`, img), s.w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("question: %d %s", rec.Code, rec.Body)
	}
	qn := decode[struct{ Question courses.Question }](t, rec).Question.ID
	s.share(s.w.ProfA, src, s.colleague.ID, "copy")
	mine := s.course(s.cc, "Mien")
	secs := fmt.Sprintf(`{"source_id":%q,"section_ids":[%q]}`, src, sec)
	qs := fmt.Sprintf(`{"source_id":%q,"question_ids":[%q]}`, src, qn)

	// The owner's edit, made when the copy links its files (after its
	// mapping): the page and the prompt now show other too.
	if _, err := s.owner.Exec(s.ctx, fmt.Sprintf(`
		CREATE FUNCTION test_edit_source() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER AS $f$
		BEGIN
		  UPDATE course_items SET body_md = body_md || ' ![o](/app/files/%[1]s)' WHERE id = '%[2]s';
		  UPDATE questions SET prompt_md = prompt_md || ' ![o](/app/files/%[1]s)' WHERE id = '%[3]s';
		  RETURN NULL;
		END $f$;
		GRANT EXECUTE ON FUNCTION test_edit_source() TO kourassa_app;
		CREATE TRIGGER test_edit_source AFTER INSERT ON course_files FOR EACH STATEMENT EXECUTE FUNCTION test_edit_source();`,
		other, page, qn)); err != nil {
		t.Fatal(err)
	}
	before := s.written()
	for name, path := range map[string]string{"sections": coursePath(mine) + "/sections/copy", "questions": coursePath(mine) + "/questions/copy"} {
		body := secs
		if name == "questions" {
			body = qs
		}
		if code, b := s.do(s.cc, "POST", path, body); code != http.StatusConflict || !strings.Contains(b, "invalid_selection") {
			t.Errorf("%s: a copied text showing an unmapped source file: %d %s", name, code, b)
		}
	}
	if after := s.written(); after != before {
		t.Errorf("a refused copy wrote %d rows", after-before)
	}
	var body, prompt string
	if err := s.owner.QueryRow(s.ctx, `SELECT (SELECT body_md FROM course_items WHERE id = $1), (SELECT prompt_md FROM questions WHERE id = $2)`, page, qn).Scan(&body, &prompt); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body, other.String()) || strings.Contains(prompt, other.String()) {
		t.Error("the refused copy's transaction was not rolled back")
	}

	// Without the edit the same copies go through; the broken reference
	// (no file of the source) is copied as it is.
	if _, err := s.owner.Exec(s.ctx, `DROP TRIGGER test_edit_source ON course_files`); err != nil {
		t.Fatal(err)
	}
	s.must(http.StatusOK, s.cc, "POST", coursePath(mine)+"/sections/copy", secs)
	s.must(http.StatusOK, s.cc, "POST", coursePath(mine)+"/questions/copy", qs)
}

// TestDeleteObjectKeptWhileNamed (M10-T04b review): the delete job keeps an
// object a copier's row still names after the owner's row went, and deletes
// it once no row names it.
func TestDeleteObjectKeptWhileNamed(t *testing.T) {
	s := newShareWorld(t)
	src := s.course(s.w.ProfA, "Source")
	f := s.upload(s.w.ProfA, src, "image.png", true)
	key := s.key(f)
	copied := db.NewID()
	if _, err := s.owner.Exec(s.ctx, `INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size, sha256, uploaded_at)
		SELECT $1, 'professor', NULL, $2, purpose, object_key, name, mime, size, sha256, now() FROM files WHERE id = $3`, copied, s.colleague.ID, f); err != nil {
		t.Fatal(err)
	}
	h := files.DeleteObjectHandler(s.store, s.api)
	run := func() {
		t.Helper()
		if err := h(s.ctx, jobs.Job{Kind: files.KindDeleteObject, Payload: []byte(fmt.Sprintf(`{"key":%q}`, key))}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.owner.Exec(s.ctx, `DELETE FROM course_files WHERE file_id = $1`, f); err != nil {
		t.Fatal(err)
	}
	if _, err := s.owner.Exec(s.ctx, `DELETE FROM files WHERE id = $1`, f); err != nil {
		t.Fatal(err)
	}
	run()
	if !s.inBucket(key) {
		t.Fatal("the job deleted an object the copier's row still names")
	}
	if _, err := s.owner.Exec(s.ctx, `DELETE FROM files WHERE id = $1`, copied); err != nil {
		t.Fatal(err)
	}
	run()
	if s.inBucket(key) {
		t.Error("the object outlived its last row")
	}
}

// TestCopyBackReusesOwnersRow (M10-T04b review): A shares a course with B, B
// copies it; B shares the copy with A, and A copies it back into another of
// A's courses. A already holds a row for each object (the upload): it is
// reused (one row per object and owner), linked to the new course, counted
// once more; the copies download.
func TestCopyBackReusesOwnersRow(t *testing.T) {
	s := newShareWorld(t)
	src := s.course(s.w.ProfA, "Source")
	sec := s.section(s.w.ProfA, src, "Images")
	img, pdf := s.upload(s.w.ProfA, src, "image.png", true), s.upload(s.w.ProfA, src, "cours.png", false)
	items := coursePath(src) + "/sections/" + sec.String() + "/items"
	s.must(http.StatusCreated, s.w.ProfA, "POST", items, fmt.Sprintf(`{"kind":"page","title":"Page","body_md":"![i](/app/files/%s)"}`, img))
	s.must(http.StatusCreated, s.w.ProfA, "POST", items, fmt.Sprintf(`{"kind":"file","title":"Cours","file_id":%q}`, pdf))
	s.share(s.w.ProfA, src, s.colleague.ID, "copy")
	mine := s.course(s.cc, "Mien")
	s.must(http.StatusOK, s.cc, "POST", coursePath(mine)+"/sections/copy", fmt.Sprintf(`{"source_id":%q,"section_ids":[%q]}`, src, sec))
	var mineSec uuid.UUID
	if err := s.owner.QueryRow(s.ctx, `SELECT id FROM course_sections WHERE course_id = $1`, mine).Scan(&mineSec); err != nil {
		t.Fatal(err)
	}

	s.share(s.cc, mine, s.w.A.Professor.ID, "copy")
	back := s.course(s.w.ProfA, "Retour")
	b := s.must(http.StatusOK, s.w.ProfA, "POST", coursePath(back)+"/sections/copy", fmt.Sprintf(`{"source_id":%q,"section_ids":[%q]}`, mine, mineSec))
	if got := decodeString[struct{ Copied courses.Copied }](t, b).Copied; got.Items != 2 || got.Files != 2 {
		t.Errorf("copied back: %+v", got)
	}
	for _, f := range []uuid.UUID{img, pdf} {
		key := s.key(f)
		if n := s.count(`SELECT count(*) FROM files WHERE object_key = $1`, key); n != 2 {
			t.Errorf("rows for %s's object: %d, want 2 (A's and B's)", f, n)
		}
		if n := s.count(`SELECT count(*) FROM files WHERE object_key = $1 AND owner_id = $2`, key, s.w.A.Professor.ID); n != 1 {
			t.Errorf("A's rows for %s's object: %d", f, n)
		}
		if n := s.count(`SELECT ref_count FROM files WHERE id = $1`, f); n != 2 {
			t.Errorf("A's %s used by %d courses, want 2", f, n)
		}
		if n := s.count(`SELECT ref_count FROM files WHERE object_key = $1 AND owner_id = $2`, key, s.colleague.ID); n != 1 {
			t.Errorf("B's row for %s used by %d courses, want 1", f, n)
		}
		if n := s.count(`SELECT count(*) FROM course_files WHERE course_id = $1 AND file_id = $2`, back, f); n != 1 {
			t.Errorf("the new course does not link A's %s", f)
		}
		if code, _ := s.do(s.w.ProfA, "GET", "/app/files/"+f.String(), ""); code != http.StatusFound {
			t.Errorf("A's download of %s: %d", f, code)
		}
	}
	if n := s.count(`SELECT count(*) FROM course_files WHERE course_id = $1`, back); n != 2 {
		t.Errorf("the new course links %d files, want 2", n)
	}
	if n := s.count(`SELECT count(*) FROM course_items WHERE course_id = $1 AND (file_id = $2 OR body_md LIKE '%' || $3 || '%')`, back, pdf, img.String()); n != 2 {
		t.Errorf("the copied-back items name A's own files: %d of 2", n)
	}
}

// TestCopyRefusedWhileImpersonating (M10-T04b review): an impersonation
// session reads only; both copy routes are refused.
func TestCopyRefusedWhileImpersonating(t *testing.T) {
	s := newShareWorld(t)
	src := s.course(s.w.ProfA, "Source")
	sec := s.section(s.w.ProfA, src, "Partie")
	rec := authztest.Request(s.mux, "POST", coursePath(src)+"/questions", `{"kind":"true_false","prompt_md":"Vrai ?","value":true}`, s.w.ProfA)
	qn := decode[struct{ Question courses.Question }](t, rec).Question.ID
	into := s.course(s.w.ProfA, "Cible")
	before := s.count(`SELECT (SELECT count(*) FROM course_sections) + (SELECT count(*) FROM questions)`)
	for path, body := range map[string]string{
		coursePath(into) + "/sections/copy":  fmt.Sprintf(`{"source_id":%q,"section_ids":[%q]}`, src, sec),
		coursePath(into) + "/questions/copy": fmt.Sprintf(`{"source_id":%q,"question_ids":[%q]}`, src, qn),
	} {
		if code, b := s.do(s.w.ImpersonatingA, "POST", path, body); code != http.StatusForbidden || !strings.Contains(b, "read_only_impersonation") {
			t.Errorf("%s while impersonating: %d %s", path, code, b)
		}
	}
	if after := s.count(`SELECT (SELECT count(*) FROM course_sections) + (SELECT count(*) FROM questions)`); after != before {
		t.Errorf("an impersonated copy wrote %d rows", after-before)
	}
}
