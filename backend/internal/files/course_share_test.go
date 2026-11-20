package files_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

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

// TestSharedCourseFiles (M10-T04a): a professor a course is shared with
// (any role) reads its files (the items' and the pages' images) while the
// share lasts; uploads stay the owner's (403); another professor gets 404;
// an editor's delete of a file item leaves the file to the hourly cleanup,
// which releases it in the owner's scope.
func TestSharedCourseFiles(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	fs := files.New(api, files.TestStore(t), defaults)
	fs.Routes(reg)
	cs := courses.New(api).WithFiles(fs)
	cs.Routes(reg)
	w := authztest.NewWorld(t, svc, owner)
	ctx := context.Background()
	q := dbq.New(owner)
	do := func(method, path, body string, c *http.Cookie) (int, string) {
		rec := authztest.Request(mux, method, path, body, c)
		return rec.Code, rec.Body.String()
	}
	colleague, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleProfessor, Email: "collegue@world-a.test", DisplayName: "Collègue"})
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
	cc := &http.Cookie{Name: auth.CookieName, Value: sess.Token}

	course := decode[struct{ Course courses.View }](t, authztest.Request(mux, "POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course.ID
	base := "/app/courses/" + course.String()
	upload := func(name string, image bool) string {
		t.Helper()
		body := []byte("contenu " + name)
		rec := authztest.Request(mux, "POST", base+"/files", fmt.Sprintf(`{"name":%q,"size":%d,"image":%v}`, name, len(body), image), w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("sign %s: %d %s", name, rec.Code, rec.Body)
		}
		s := decode[created](t, rec)
		if code := send(t, s.Upload, body); code != http.StatusOK {
			t.Fatalf("upload %s: %d", name, code)
		}
		if code, b := do("POST", base+"/files/"+s.File.ID.String()+"/confirm", "", w.ProfA); code != http.StatusOK {
			t.Fatalf("confirm %s: %d %s", name, code, b)
		}
		return s.File.ID.String()
	}
	doc, img := upload("cours.pdf", false), upload("schema.png", true)
	sec := decode[struct{ Section courses.Section }](t, authztest.Request(mux, "POST", base+"/sections", `{"title":"Tris"}`, w.ProfA)).Section.ID.String()
	items := base + "/sections/" + sec + "/items"
	fileItem := decode[struct{ Item courses.Item }](t, authztest.Request(mux, "POST", items, fmt.Sprintf(`{"kind":"file","title":"Cours","file_id":%q}`, doc), w.ProfA)).Item.ID.String()
	if code, b := do("POST", items, fmt.Sprintf(`{"kind":"page","title":"Schéma","body_md":"![s](/app/files/%s)"}`, img), w.ProfA); code != http.StatusCreated {
		t.Fatalf("page: %d %s", code, b)
	}

	// Not shared: 404 for the colleague.
	for _, id := range []string{doc, img} {
		if code, _ := do("GET", "/app/files/"+id, "", cc); code != http.StatusNotFound {
			t.Errorf("before the share, file %s: %d", id, code)
		}
	}
	if code, b := do("PUT", base+"/collaborators/"+colleague.ID.String(), `{"role":"read"}`, w.ProfA); code != http.StatusCreated {
		t.Fatalf("share: %d %s", code, b)
	}
	for _, id := range []string{doc, img} {
		if code, _ := do("GET", "/app/files/"+id, "", cc); code != http.StatusFound {
			t.Errorf("a reader, file %s: %d", id, code)
		}
		for name, c := range map[string]*http.Cookie{"a professor of org B": w.ProfB, "a student": w.StudentAC} {
			if code, _ := do("GET", "/app/files/"+id, "", c); code != http.StatusNotFound {
				t.Errorf("%s, file %s: %d", name, id, code)
			}
		}
	}
	// A reader (and a copier) neither signs nor confirms.
	for _, role := range []string{"read", "copy"} {
		if code, b := do("PUT", base+"/collaborators/"+colleague.ID.String(), fmt.Sprintf(`{"role":%q}`, role), w.ProfA); code/100 != 2 {
			t.Fatalf("share %s: %d %s", role, code, b)
		}
		if code, _ := do("POST", base+"/files", `{"name":"x.pdf","size":10}`, cc); code != http.StatusForbidden {
			t.Errorf("a %s collaborator signs: %d", role, code)
		}
		if code, _ := do("POST", base+"/files/"+doc+"/confirm", "", cc); code != http.StatusForbidden {
			t.Errorf("a %s collaborator confirms: %d", role, code)
		}
	}
	if code, b := do("GET", items, "", cc); code != http.StatusOK || !strings.Contains(b, `"name":"cours.pdf"`) {
		t.Errorf("the reader's items: %d %s", code, b)
	}
	if code, b := do("GET", base+"/items/"+fileItem, "", cc); code != http.StatusOK || !strings.Contains(b, `"name":"cours.pdf"`) {
		t.Errorf("the reader's file item: %d %s", code, b)
	}

	// Uploads stay the owner's, for an editor too; an editor may make an
	// item of a file the course already has.
	if code, b := do("PUT", base+"/collaborators/"+colleague.ID.String(), `{"role":"edit"}`, w.ProfA); code != http.StatusOK {
		t.Fatalf("edit: %d %s", code, b)
	}
	if code, _ := do("POST", base+"/files", `{"name":"x.pdf","size":10}`, cc); code != http.StatusForbidden {
		t.Errorf("an editor signs an upload: %d", code)
	}
	if code, _ := do("POST", base+"/files/"+doc+"/confirm", "", cc); code != http.StatusForbidden {
		t.Errorf("an editor confirms an upload: %d", code)
	}
	if code, b := do("POST", items, fmt.Sprintf(`{"kind":"file","title":"Encore","file_id":%q}`, doc), cc); code != http.StatusCreated {
		t.Errorf("an editor's file item: %d %s", code, b)
	}

	// The editor deletes both file items: the link stays (the owner's files
	// are read-only to them) until the cleanup releases it as the owner.
	var ids []string
	rows, err := owner.Query(ctx, `SELECT id::text FROM course_items WHERE course_id = $1 AND kind = 'file'`, course)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		_ = rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if code, b := do("DELETE", base+"/items/"+id, "", cc); code != http.StatusNoContent {
			t.Fatalf("an editor deletes a file item: %d %s", code, b)
		}
	}
	var links int
	_ = owner.QueryRow(ctx, `SELECT count(*) FROM course_files WHERE course_id = $1 AND file_id = $2`, course, doc).Scan(&links)
	if links != 1 {
		t.Errorf("the editor released the owner's file: %d links", links)
	}
	if _, err := owner.Exec(ctx, `UPDATE course_files SET created_at = now() - interval '2 days' WHERE file_id = $1`, doc); err != nil {
		t.Fatal(err)
	}
	if err := cs.CleanOrphanFiles(ctx); err != nil {
		t.Fatal(err)
	}
	var left int
	_ = owner.QueryRow(ctx, `SELECT count(*) FROM files WHERE id = $1`, doc).Scan(&left)
	if left != 0 {
		t.Errorf("the cleanup kept the unused file")
	}
	if code, _ := do("GET", "/app/files/"+img, "", cc); code != http.StatusFound {
		t.Errorf("the page's image after the cleanup: %d", code)
	}

	// Unshared: the files are gone for them at once.
	if code, _ := do("DELETE", base+"/collaborators/"+colleague.ID.String(), "", w.ProfA); code != http.StatusNoContent {
		t.Fatal(code)
	}
	if code, _ := do("GET", "/app/files/"+img, "", cc); code != http.StatusNotFound {
		t.Errorf("after the unshare: %d", code)
	}
	if code, _ := do("GET", "/app/files/"+img, "", w.ProfA); code != http.StatusFound {
		t.Errorf("the owner: %d", code)
	}
}
