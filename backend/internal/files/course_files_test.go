package files_test

import (
	"context"
	"errors"
	"fmt"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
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
	// M2-T06: the section is hidden (no release): even a member gets 404;
	// released, the member reads it.
	if code, _ := do("GET", "/app/files/"+fileID, "", w.StudentAC); code != http.StatusNotFound {
		t.Errorf("a member, the section hidden: %d", code)
	}
	// M10-T06a: the section released after an item of another section (the
	// API checks it is earlier; inserted here directly):
	// the file reaches the member once they marked that item done (the rule
	// per member), and not a classmate; un-marked, it is 404 again.
	pre := decode[struct{ Section courses.Section }](t, authztest.Request(mux, "POST", base+"/sections", `{"title":"Avant"}`, w.ProfA)).Section
	preItem := decode[struct{ Item courses.Item }](t, authztest.Request(mux, "POST", base+"/sections/"+pre.ID.String()+"/items", `{"kind":"page","title":"Lisez-moi","body_md":"x"}`, w.ProfA)).Item.ID
	if _, err := owner.Exec(ctx, `INSERT INTO class_section_release (class_id, org_id, section_id, mode, updated_by) VALUES ($1, $2, $3, 'visible', $4)`,
		class.ID, org, pre.ID, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `INSERT INTO class_section_release (class_id, org_id, section_id, mode, prerequisite_item_id, updated_by) VALUES ($1, $2, $3, 'after_item', $4, $5)`,
		class.ID, org, sec.ID, preItem, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	classmate, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &org, Email: "voisin@etu.test", DisplayName: "Voisin"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateClassMember(ctx, dbq.CreateClassMemberParams{ID: db.NewID(), OrgID: org, ClassID: class.ID, AccountID: classmate.ID, Status: "active"}); err != nil {
		t.Fatal(err)
	}
	sess, _, err := svc.StartSession(ctx, classmate, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	classmateC := &http.Cookie{Name: auth.CookieName, Value: sess.Token}
	if code, _ := do("GET", "/app/files/"+fileID, "", w.StudentAC); code != http.StatusNotFound {
		t.Errorf("after an item not done: %d", code)
	}
	if _, err := owner.Exec(ctx, `INSERT INTO item_progress (member_id, item_id, class_id, org_id) VALUES ($1, $2, $3, $4)`, member.ID, preItem, class.ID, org); err != nil {
		t.Fatal(err)
	}
	if code, _ := do("GET", "/app/files/"+fileID, "", w.StudentAC); code != http.StatusFound {
		t.Errorf("after the item done: %d", code)
	}
	if code, _ := do("GET", "/app/files/"+fileID, "", classmateC); code != http.StatusNotFound {
		t.Errorf("a classmate who did not: %d", code)
	}
	if _, err := owner.Exec(ctx, `DELETE FROM item_progress WHERE member_id = $1`, member.ID); err != nil {
		t.Fatal(err)
	}
	if code, _ := do("GET", "/app/files/"+fileID, "", w.StudentAC); code != http.StatusNotFound {
		t.Errorf("un-marked: %d", code)
	}
	if _, err := owner.Exec(ctx, `DELETE FROM class_section_release WHERE class_id = $1`, class.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `INSERT INTO class_section_release (class_id, org_id, section_id, mode, updated_by) VALUES ($1, $2, $3, 'visible', $4)`,
		class.ID, org, sec.ID, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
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

// TestCourseFileDeletion (owner, Round 102: deleting a file deletes the real
// file): a file the course no longer uses (its last item deleted, its image
// taken out of the saved page) loses its course link; with no course left
// its row goes and a job removes the object from the bucket. A file still
// used (another item) stays; an image uploaded into an unsaved draft is not
// touched.
func TestCourseFileDeletion(t *testing.T) {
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
	req := func(method, path, body string) (int, string) {
		rec := authztest.Request(mux, method, path, body, w.ProfA)
		return rec.Code, rec.Body.String()
	}
	course := decode[struct{ Course courses.View }](t, authztest.Request(mux, "POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course.ID
	base := "/app/courses/" + course.String()
	upload := func(name string, image bool) files.View {
		t.Helper()
		body := []byte("\x89PNG fake " + name)
		rec := authztest.Request(mux, "POST", base+"/files", fmt.Sprintf(`{"name":%q,"size":%d,"image":%v}`, name, len(body), image), w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("sign %s: %d %s", name, rec.Code, rec.Body)
		}
		s := decode[created](t, rec)
		if code := send(t, s.Upload, body); code != http.StatusOK {
			t.Fatalf("upload %s: %d", name, code)
		}
		if code, b := req("POST", base+"/files/"+s.File.ID.String()+"/confirm", ""); code != http.StatusOK {
			t.Fatalf("confirm %s: %d %s", name, code, b)
		}
		return s.File
	}
	exists := func(id uuid.UUID) (row bool, key string) {
		err := owner.QueryRow(ctx, `SELECT object_key FROM files WHERE id = $1`, id).Scan(&key)
		return err == nil, key
	}
	// Runs the queued delete jobs, as the worker does.
	runJobs := func() int {
		rows, err := owner.Query(ctx, `DELETE FROM jobs WHERE kind = $1 RETURNING payload`, files.KindDeleteObject)
		if err != nil {
			t.Fatal(err)
		}
		var payloads [][]byte
		for rows.Next() {
			var p []byte
			_ = rows.Scan(&p)
			payloads = append(payloads, p)
		}
		rows.Close()
		for _, p := range payloads {
			if err := files.DeleteObjectHandler(store, api)(ctx, jobs.Job{Kind: files.KindDeleteObject, Payload: p}); err != nil {
				t.Fatal(err)
			}
		}
		return len(payloads)
	}
	sec := decode[struct{ Section courses.Section }](t, authztest.Request(mux, "POST", base+"/sections", `{"title":"Tris"}`, w.ProfA)).Section
	items := base + "/sections/" + sec.ID.String() + "/items"
	item := func(body string) courses.Item {
		t.Helper()
		rec := authztest.Request(mux, "POST", items, body, w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("item: %d %s", rec.Code, rec.Body)
		}
		return decode[struct{ Item courses.Item }](t, rec).Item
	}

	// A file in two items: the first delete keeps it, the second deletes it.
	pdf := upload("cours.png", false)
	one := item(fmt.Sprintf(`{"kind":"file","title":"A","file_id":%q}`, pdf.ID))
	two := item(fmt.Sprintf(`{"kind":"file","title":"B","file_id":%q}`, pdf.ID))
	req("DELETE", base+"/items/"+one.ID.String(), "")
	if row, _ := exists(pdf.ID); !row || runJobs() != 0 {
		t.Fatal("a file still used by an item was deleted")
	}
	_, key := exists(pdf.ID)
	req("DELETE", base+"/items/"+two.ID.String(), "")
	if row, _ := exists(pdf.ID); row {
		t.Error("the file's row stays after its last item's delete")
	}
	if n := runJobs(); n != 1 {
		t.Fatalf("%d delete jobs, want 1", n)
	}
	if _, err := store.Stat(ctx, key); !errors.Is(err, files.ErrNotFound) {
		t.Errorf("the object is still in the bucket: %v", err)
	}

	// Images in a page: one taken out of the saved text goes; an image
	// uploaded but not yet saved anywhere stays.
	kept, dropped, draft := upload("a.png", true), upload("b.png", true), upload("c.png", true)
	page := item(fmt.Sprintf(`{"kind":"page","title":"P","body_md":"![a](/app/files/%s)\n\n![b](/app/files/%s)"}`, kept.ID, dropped.ID))
	if code, b := req("PUT", base+"/items/"+page.ID.String(), fmt.Sprintf(`{"title":"P","body_md":"![a](/app/files/%s)"}`, kept.ID)); code != http.StatusOK {
		t.Fatalf("save the page: %d %s", code, b)
	}
	if row, _ := exists(dropped.ID); row {
		t.Error("an image taken out of the page stays")
	}
	if row, _ := exists(kept.ID); !row {
		t.Error("an image still in the page went")
	}
	if row, _ := exists(draft.ID); !row {
		t.Error("an unsaved image went")
	}
	// The page deleted: its image goes too.
	req("DELETE", base+"/items/"+page.ID.String(), "")
	if row, _ := exists(kept.ID); row {
		t.Error("the deleted page's image stays")
	}
	if n := runJobs(); n != 2 {
		t.Errorf("%d delete jobs, want 2", n)
	}
	var removed int
	_ = owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'course.file_removed'`).Scan(&removed)
	if removed != 3 {
		t.Errorf("%d course.file_removed audits, want 3", removed)
	}

	// A section deleted (a chapter's file item with it); an image taken out
	// of the saved syllabus.
	chapter := decode[struct{ Section courses.Section }](t, authztest.Request(mux, "POST", base+"/sections", fmt.Sprintf(`{"title":"Ch","parent_id":%q}`, sec.ID), w.ProfA)).Section
	inChapter := upload("chapitre.png", false)
	if rec := authztest.Request(mux, "POST", base+"/sections/"+chapter.ID.String()+"/items", fmt.Sprintf(`{"kind":"file","title":"C","file_id":%q}`, inChapter.ID), w.ProfA); rec.Code != http.StatusCreated {
		t.Fatalf("chapter item: %d %s", rec.Code, rec.Body)
	}
	syl := upload("syllabus.png", true)
	if code, b := req("PUT", base+"/syllabus", fmt.Sprintf(`{"syllabus_md":"# Programme\n\n![s](/app/files/%s)"}`, syl.ID)); code != http.StatusOK {
		t.Fatalf("syllabus: %d %s", code, b)
	}
	req("DELETE", base+"/sections/"+sec.ID.String(), "")
	if row, _ := exists(inChapter.ID); row {
		t.Error("a deleted section's chapter file stays")
	}
	req("PUT", base+"/syllabus", `{"syllabus_md":"# Programme"}`)
	if row, _ := exists(syl.ID); row {
		t.Error("an image taken out of the syllabus stays")
	}
	if n := runJobs(); n != 2 {
		t.Errorf("%d delete jobs for the section and the syllabus, want 2", n)
	}

	// A question's prompt (M3-T01) uses its images: one taken out of the
	// saved prompt goes, as do a deleted question's.
	qa, qb := upload("question-a.png", true), upload("question-b.png", true)
	qrec := authztest.Request(mux, "POST", base+"/questions", fmt.Sprintf(`{"kind":"true_false","prompt_md":"![a](/app/files/%s) ![b](/app/files/%s)","value":true}`, qa.ID, qb.ID), w.ProfA)
	if qrec.Code != http.StatusCreated {
		t.Fatalf("question: %d %s", qrec.Code, qrec.Body)
	}
	made := decode[struct{ Question courses.Question }](t, qrec)
	qpath := base + "/questions/" + made.Question.ID.String()
	if code, b := req("PUT", qpath, fmt.Sprintf(`{"prompt_md":"![b](/app/files/%s)","value":true}`, qb.ID)); code != http.StatusOK {
		t.Fatalf("question update: %d %s", code, b)
	}
	if row, _ := exists(qa.ID); row {
		t.Error("an image taken out of a question's prompt stays")
	}
	if row, _ := exists(qb.ID); !row {
		t.Error("an image a question's prompt still shows went")
	}
	req("DELETE", qpath, "")
	if row, _ := exists(qb.ID); row {
		t.Error("a deleted question's image stays")
	}
	if n := runJobs(); n != 2 {
		t.Errorf("%d delete jobs for the question's images, want 2", n)
	}
}

// TestOrphanCleanup (owner, Round 102: images uploaded into a page or
// syllabus that is never saved are cleaned up): after the grace, an image
// confirmed but in no saved text and no item goes (row, object), as does an
// upload signed but never confirmed; an image in a saved page, and a recent
// unsaved one, stay.
func TestOrphanCleanup(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	store := files.TestStore(t)
	fs := files.New(api, store, defaults)
	fs.Routes(reg)
	crs := courses.New(api).WithFiles(fs)
	crs.Routes(reg)
	w := authztest.NewWorld(t, svc, owner)
	ctx := context.Background()
	course := decode[struct{ Course courses.View }](t, authztest.Request(mux, "POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course.ID
	base := "/app/courses/" + course.String()
	sign := func(name string) created {
		t.Helper()
		body := []byte("png " + name)
		rec := authztest.Request(mux, "POST", base+"/files", fmt.Sprintf(`{"name":%q,"size":%d,"image":true}`, name, len(body)), w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("sign: %d %s", rec.Code, rec.Body)
		}
		s := decode[created](t, rec)
		if code := send(t, s.Upload, body); code != http.StatusOK {
			t.Fatalf("upload: %d", code)
		}
		return s
	}
	confirm := func(s created) {
		t.Helper()
		if rec := authztest.Request(mux, "POST", base+"/files/"+s.File.ID.String()+"/confirm", "", w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("confirm: %d %s", rec.Code, rec.Body)
		}
	}
	unsaved, saved, recent, abandoned, asked := sign("unsaved.png"), sign("saved.png"), sign("recent.png"), sign("abandoned.png"), sign("asked.png")
	confirm(asked)
	if rec := authztest.Request(mux, "POST", base+"/questions", fmt.Sprintf(`{"kind":"true_false","prompt_md":"![x](/app/files/%s)","value":false}`, asked.File.ID), w.ProfA); rec.Code != http.StatusCreated {
		t.Fatal(rec.Body)
	}
	confirm(unsaved)
	confirm(saved)
	confirm(recent)
	sec := decode[struct{ Section courses.Section }](t, authztest.Request(mux, "POST", base+"/sections", `{"title":"S"}`, w.ProfA)).Section
	if rec := authztest.Request(mux, "POST", base+"/sections/"+sec.ID.String()+"/items", fmt.Sprintf(`{"kind":"page","title":"P","body_md":"![x](/app/files/%s)"}`, saved.File.ID), w.ProfA); rec.Code != http.StatusCreated {
		t.Fatal(rec.Body)
	}
	// Two days pass for all but the recent one.
	old := []any{unsaved.File.ID, saved.File.ID, abandoned.File.ID, asked.File.ID}
	for _, id := range old {
		if _, err := owner.Exec(ctx, `UPDATE files SET created_at = now() - interval '2 days' WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
		if _, err := owner.Exec(ctx, `UPDATE course_files SET created_at = now() - interval '2 days' WHERE file_id = $1`, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := crs.CleanOrphanFiles(ctx); err != nil {
		t.Fatal(err)
	}
	exists := func(id uuid.UUID) bool {
		var n int
		_ = owner.QueryRow(ctx, `SELECT count(*) FROM files WHERE id = $1`, id).Scan(&n)
		return n == 1
	}
	if exists(unsaved.File.ID) || exists(abandoned.File.ID) {
		t.Error("an unsaved image or an abandoned upload stays")
	}
	if !exists(saved.File.ID) || !exists(recent.File.ID) {
		t.Error("a saved image or a recent one went")
	}
	if !exists(asked.File.ID) {
		t.Error("the image of a question's prompt went")
	}
	// The objects go with the jobs.
	rows, err := owner.Query(ctx, `DELETE FROM jobs WHERE kind = $1 RETURNING payload`, files.KindDeleteObject)
	if err != nil {
		t.Fatal(err)
	}
	var payloads [][]byte
	for rows.Next() {
		var p []byte
		_ = rows.Scan(&p)
		payloads = append(payloads, p)
	}
	rows.Close()
	if len(payloads) != 2 {
		t.Fatalf("%d delete jobs, want 2", len(payloads))
	}
	for _, p := range payloads {
		if err := files.DeleteObjectHandler(store, api)(ctx, jobs.Job{Payload: p}); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []created{unsaved, abandoned} {
		if _, err := store.Stat(ctx, "professors/"+w.A.Professor.ID.String()+"/"+s.File.ID.String()); !errors.Is(err, files.ErrNotFound) {
			t.Errorf("%s still in the bucket: %v", s.File.Name, err)
		}
	}
	var audits int
	_ = owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action IN ('course.file_removed', 'course.upload_abandoned') AND actor_id IS NULL`).Scan(&audits)
	if audits != 2 {
		t.Errorf("%d system audits, want 2", audits)
	}
}
