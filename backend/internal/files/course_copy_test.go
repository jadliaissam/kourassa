package files_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// TestCopySections (M2-T09 acceptance): a professor copies a section (with
// its chapter) and a chapter alone from one of their courses to another.
// The copies go to the end of the target's outline with their items; the
// copy is independent (renaming or editing one side leaves the other); the
// files are shared, not duplicated (one object, one more reference), so
// deleting the source's item keeps the object while the copy uses it. A copy
// from or into another professor's course (another org) is refused, and so
// is a copy past the bounds. One audit entry.
func TestCopySections(t *testing.T) {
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
	do := func(c *http.Cookie, method, path, body string) (int, string) {
		t.Helper()
		rec := authztest.Request(mux, method, path, body, c)
		return rec.Code, rec.Body.String()
	}
	newCourse := func(c *http.Cookie, title string) string {
		t.Helper()
		return "/app/courses/" + decode[struct{ Course courses.View }](t, authztest.Request(mux, "POST", "/app/courses", fmt.Sprintf(`{"title":%q,"language":"fr"}`, title), c)).Course.ID.String()
	}
	section := func(base, title string, parent *uuid.UUID) uuid.UUID {
		t.Helper()
		body := fmt.Sprintf(`{"title":%q}`, title)
		if parent != nil {
			body = fmt.Sprintf(`{"title":%q,"parent_id":%q}`, title, *parent)
		}
		rec := authztest.Request(mux, "POST", base+"/sections", body, w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("section %s: %d %s", title, rec.Code, rec.Body)
		}
		return decode[struct{ Section courses.Section }](t, rec).Section.ID
	}
	item := func(base string, sec uuid.UUID, body string) courses.Item {
		t.Helper()
		rec := authztest.Request(mux, "POST", base+"/sections/"+sec.String()+"/items", body, w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("item: %d %s", rec.Code, rec.Body)
		}
		return decode[struct{ Item courses.Item }](t, rec).Item
	}
	upload := func(base, name string, image bool) uuid.UUID {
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
		if code, b := do(w.ProfA, "POST", base+"/files/"+s.File.ID.String()+"/confirm", ""); code != http.StatusOK {
			t.Fatalf("confirm %s: %d %s", name, code, b)
		}
		return s.File.ID
	}
	refs := func(id uuid.UUID) (n int, key string) {
		if err := owner.QueryRow(ctx, `SELECT ref_count, object_key FROM files WHERE id = $1`, id).Scan(&n, &key); err != nil {
			return -1, ""
		}
		return n, key
	}
	jobCount := func() (n int) {
		_ = owner.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind = $1`, files.KindDeleteObject).Scan(&n)
		return n
	}

	// The source: "Tris" (a page with an image, a link, a video, a file;
	// chapter "Rapide" with a file), "Graphes" (chapter "Parcours", a page).
	src := newCourse(w.ProfA, "Algo 1")
	tris := section(src, "Tris", nil)
	rapide := section(src, "Rapide", &tris)
	graphes := section(src, "Graphes", nil)
	parcours := section(src, "Parcours", &graphes)
	img, pdf, quick := upload(src, "schema.png", true), upload(src, "cours.png", false), upload(src, "rapide.png", false)
	page := item(src, tris, fmt.Sprintf(`{"kind":"page","title":"Intro","body_md":"Voir ![s](/app/files/%s)"}`, img))
	item(src, tris, `{"kind":"link","title":"Wiki","url":"https://fr.wikipedia.org/wiki/Tri"}`)
	item(src, tris, `{"kind":"video","title":"Vidéo","url":"https://youtu.be/dQw4w9WgXcQ"}`)
	pdfItem := item(src, tris, fmt.Sprintf(`{"kind":"file","title":"Cours","file_id":%q}`, pdf))
	item(src, rapide, fmt.Sprintf(`{"kind":"file","title":"Rapide","file_id":%q}`, quick))
	item(src, parcours, `{"kind":"page","title":"BFS","body_md":"# BFS"}`)
	item(src, graphes, `{"kind":"page","title":"Not copied","body_md":"x"}`)

	// The target already has a section; the copies come after it.
	dst := newCourse(w.ProfA, "Algo 2")
	section(dst, "Déjà là", nil)
	srcID := strings.TrimPrefix(src, "/app/courses/")
	copyBody := func(source string, ids ...uuid.UUID) string {
		q := make([]string, len(ids))
		for i, id := range ids {
			q[i] = fmt.Sprintf("%q", id)
		}
		return fmt.Sprintf(`{"source_id":%q,"section_ids":[%s]}`, source, strings.Join(q, ","))
	}
	// A chapter picked with its section is part of it (no duplicate).
	code, b := do(w.ProfA, "POST", dst+"/sections/copy", copyBody(srcID, tris, rapide, parcours))
	if code != http.StatusOK {
		t.Fatalf("copy: %d %s", code, b)
	}
	res := decode[struct {
		Sections []courses.Section
		Copied   courses.Copied
	}](t, authztest.Request(mux, "GET", dst+"/sections", "", w.ProfA))
	if len(res.Sections) != 3 || res.Sections[1].Title != "Tris" || res.Sections[2].Title != "Parcours" || res.Sections[1].Position != 1 || res.Sections[2].Position != 2 {
		t.Fatalf("target outline: %+v", res.Sections)
	}
	triCopy, parcoursCopy := res.Sections[1], res.Sections[2]
	if len(*triCopy.Chapters) != 1 || (*triCopy.Chapters)[0].Title != "Rapide" || triCopy.Items != 4 || (*triCopy.Chapters)[0].Items != 1 || parcoursCopy.Items != 1 || len(*parcoursCopy.Chapters) != 0 {
		t.Fatalf("copied sections: %+v %+v", triCopy, *triCopy.Chapters)
	}
	if !strings.Contains(b, `"copied":{"sections":2,"chapters":1,"items":6,"files":3}`) {
		t.Errorf("copied counts: %s", b)
	}
	// The files are shared: one object, two references; nothing duplicated.
	for _, id := range []uuid.UUID{img, pdf, quick} {
		if n, _ := refs(id); n != 2 {
			t.Errorf("file %s: ref_count %d, want 2", id, n)
		}
	}
	var fileRows int
	_ = owner.QueryRow(ctx, `SELECT count(*) FROM files WHERE owner_id = $1`, w.A.Professor.ID).Scan(&fileRows)
	if fileRows != 3 {
		t.Errorf("%d file rows, want 3 (shared, not duplicated)", fileRows)
	}
	// The copied page keeps its body (the image now the target's too).
	copiedItems := decode[struct{ Items []courses.Item }](t, authztest.Request(mux, "GET", dst+"/sections/"+triCopy.ID.String()+"/items", "", w.ProfA)).Items
	if len(copiedItems) != 4 || copiedItems[0].Title != "Intro" || copiedItems[3].File == nil || copiedItems[3].File.ID != pdf {
		t.Fatalf("copied items: %+v", copiedItems)
	}
	pageCopy := copiedItems[0].ID
	if code, b := do(w.ProfA, "GET", dst+"/items/"+pageCopy.String(), ""); code != http.StatusOK || !strings.Contains(b, "/app/files/"+img.String()) {
		t.Errorf("copied page: %d %s", code, b)
	}

	// Independent: a rename and an edit in the target leave the source.
	if code, _ := do(w.ProfA, "PUT", dst+"/sections/"+triCopy.ID.String(), `{"title":"Tris (copie)"}`); code != http.StatusOK {
		t.Fatalf("rename the copy: %d", code)
	}
	if code, _ := do(w.ProfA, "PUT", dst+"/items/"+pageCopy.String(), `{"title":"Intro 2","body_md":"Autre"}`); code != http.StatusOK {
		t.Fatalf("edit the copy: %d", code)
	}
	if _, b := do(w.ProfA, "GET", src+"/items/"+page.ID.String(), ""); !strings.Contains(b, `"title":"Intro"`) || !strings.Contains(b, img.String()) {
		t.Errorf("the source page changed: %s", b)
	}
	if _, b := do(w.ProfA, "GET", src+"/sections", ""); !strings.Contains(b, `"title":"Tris"`) {
		t.Errorf("the source section changed: %s", b)
	}
	// The image left the target's page, but the source still shows it: kept.
	if n, _ := refs(img); n != 1 {
		t.Errorf("image ref_count %d after the copy's edit, want 1", n)
	}

	// Deleting the source's file item keeps the object (the copy uses it).
	_, key := refs(pdf)
	if code, _ := do(w.ProfA, "DELETE", src+"/items/"+pdfItem.ID.String(), ""); code != http.StatusNoContent {
		t.Fatalf("delete the source item: %d", code)
	}
	if n, _ := refs(pdf); n != 1 || jobCount() != 0 {
		t.Fatalf("after the source's delete: ref_count %d, %d jobs", n, jobCount())
	}
	if _, err := store.Stat(ctx, key); err != nil {
		t.Errorf("the shared object is gone: %v", err)
	}
	// Then the copy's delete removes it (the last course).
	if code, _ := do(w.ProfA, "DELETE", dst+"/items/"+copiedItems[3].ID.String(), ""); code != http.StatusNoContent {
		t.Fatalf("delete the copy: %d", code)
	}
	if n, _ := refs(pdf); n != -1 || jobCount() != 1 {
		t.Errorf("after both deletes: ref_count %d, %d jobs", n, jobCount())
	}
	// Deleting the target's copied section keeps the source's chapter file.
	if code, _ := do(w.ProfA, "DELETE", dst+"/sections/"+triCopy.ID.String(), ""); code != http.StatusNoContent {
		t.Fatalf("delete the copied section: %d", code)
	}
	if n, _ := refs(quick); n != 1 {
		t.Errorf("chapter file ref_count %d, want 1", n)
	}
	if _, b := do(w.ProfA, "GET", src+"/sections", ""); !strings.Contains(b, `"title":"Rapide"`) {
		t.Errorf("the source chapter went with the copy: %s", b)
	}

	// The audit: source, target, counts.
	var meta string
	if err := owner.QueryRow(ctx, `SELECT meta::text FROM audit_log WHERE action = 'course.sections_copied'`).Scan(&meta); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{srcID, `"sections": 2`, `"chapters": 1`, `"items": 6`, `"files": 3`} {
		if !strings.Contains(meta, want) {
			t.Errorf("audit meta %s: missing %s", meta, want)
		}
	}

	// A chapter alone, twice: the second copy shares the file already linked
	// (one reference per course, not per copy).
	for i, want := range []string{`"files":1`, `"files":0`} {
		if code, b := do(w.ProfA, "POST", dst+"/sections/copy", copyBody(srcID, rapide)); code != http.StatusOK || !strings.Contains(b, `"sections":1,"chapters":0,"items":1,`+want) {
			t.Errorf("chapter copy %d: %d %s", i, code, b)
		}
	}
	if n, _ := refs(quick); n != 2 {
		t.Errorf("chapter file ref_count %d after two copies, want 2", n)
	}

	// Refusals.
	other := newCourse(w.ProfB, "Autre")
	otherID := strings.TrimPrefix(other, "/app/courses/")
	dstID := strings.TrimPrefix(dst, "/app/courses/")
	for name, tc := range map[string]struct {
		c          *http.Cookie
		path, body string
		code       int
		err        string
	}{
		// A course neither theirs nor shared with them (M10-T04b: 404).
		"from another professor's course": {w.ProfA, dst, copyBody(otherID, tris), http.StatusNotFound, "not_found"},
		"another professor takes A's":     {w.ProfB, other, copyBody(srcID, tris), http.StatusNotFound, "not_found"},
		"into another professor's course": {w.ProfB, dst, copyBody(srcID, tris), http.StatusNotFound, "not_found"},
		"into the same course":            {w.ProfA, dst, copyBody(dstID, triCopy.ID), http.StatusBadRequest, "invalid_source"},
		"an empty selection":              {w.ProfA, dst, copyBody(srcID), http.StatusBadRequest, "invalid_selection"},
		"a section of another course":     {w.ProfA, dst, copyBody(srcID, parcoursCopy.ID), http.StatusBadRequest, "invalid_selection"},
		"a valid id with a foreign one":   {w.ProfA, dst, copyBody(srcID, tris, parcoursCopy.ID), http.StatusBadRequest, "invalid_selection"},
		"a student":                       {w.StudentAC, dst, copyBody(srcID, tris), http.StatusForbidden, ""},
	} {
		if code, b := do(tc.c, "POST", tc.path+"/sections/copy", tc.body); code != tc.code || !strings.Contains(b, tc.err) {
			t.Errorf("%s: %d %s", name, code, b)
		}
	}

	// Bounds: more than MaxCopySections sections and chapters in one copy.
	big := newCourse(w.ProfA, "Gros")
	bigID := strings.TrimPrefix(big, "/app/courses/")
	var ids []uuid.UUID
	for i := range 2 {
		s := section(big, fmt.Sprintf("S%d", i), nil)
		ids = append(ids, s)
		if _, err := owner.Exec(ctx, `INSERT INTO course_sections (id, course_id, owner_id, parent_id, title, position)
			SELECT gen_random_uuid(), $1, $2, $3, 'C' || n, n FROM generate_series(0, 49) AS n`, bigID, w.A.Professor.ID, s); err != nil {
			t.Fatal(err)
		}
	}
	if code, b := do(w.ProfA, "POST", dst+"/sections/copy", copyBody(bigID, ids...)); code != http.StatusBadRequest || !strings.Contains(b, "too_large") {
		t.Errorf("past the cap: %d %s", code, b)
	}

	// Two pages showing the same image: one link, one more reference.
	pics := newCourse(w.ProfA, "Images")
	picsID := strings.TrimPrefix(pics, "/app/courses/")
	album := section(pics, "Album", nil)
	shared := upload(pics, "shared.png", true)
	for _, title := range []string{"P1", "P2"} {
		item(pics, album, fmt.Sprintf(`{"kind":"page","title":%q,"body_md":"![x](/app/files/%s)"}`, title, shared))
	}
	item(pics, album, `{"kind":"link","title":"L","url":"https://example.org"}`)
	if code, b := do(w.ProfA, "POST", dst+"/sections/copy", copyBody(picsID, album)); code != http.StatusOK || !strings.Contains(b, `"items":3,"files":1`) {
		t.Errorf("two pages, one image: %d %s", code, b)
	}
	var links int
	_ = owner.QueryRow(ctx, `SELECT count(*) FROM course_files WHERE course_id = $1 AND file_id = $2`, dstID, shared).Scan(&links)
	if n, _ := refs(shared); n != 2 || links != 1 {
		t.Errorf("shared image: ref_count %d, %d links to the target; want 2 and 1", n, links)
	}

	// The other bounds refuse and write nothing: items, page bytes (lowered
	// for the test), and the target's MaxSections.
	written := func(course string) (sections, items int) {
		_ = owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM course_sections WHERE course_id = $1), (SELECT count(*) FROM course_items WHERE course_id = $1)`,
			strings.TrimPrefix(course, "/app/courses/")).Scan(&sections, &items)
		return
	}
	beforeS, beforeI := written(dst)
	for name, l := range map[string]courses.CopyLimits{
		"items": {Sections: 100, Items: 2, Bytes: 1 << 20},
		"bytes": {Sections: 100, Items: 100, Bytes: 60},
	} {
		low := http.NewServeMux()
		courses.New(api).WithFiles(fs).WithCopyLimits(l).Routes(authz.NewRegistry(low, svc))
		rec := authztest.Request(low, "POST", dst+"/sections/copy", copyBody(picsID, album), w.ProfA)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "too_large") {
			t.Errorf("past the %s cap: %d %s", name, rec.Code, rec.Body)
		}
	}
	if s, i := written(dst); s != beforeS || i != beforeI {
		t.Errorf("a refused copy wrote: %d/%d sections, %d/%d items", s, beforeS, i, beforeI)
	}
	if n, _ := refs(shared); n != 2 {
		t.Errorf("a refused copy counted a file: %d", n)
	}
	full := newCourse(w.ProfA, "Plein")
	if _, err := owner.Exec(ctx, `INSERT INTO course_sections (id, course_id, owner_id, title, position)
		SELECT gen_random_uuid(), $1, $2, 'S' || n, n FROM generate_series(0, 99) AS n`, strings.TrimPrefix(full, "/app/courses/"), w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if code, b := do(w.ProfA, "POST", full+"/sections/copy", copyBody(srcID, graphes)); code != http.StatusConflict || !strings.Contains(b, "too_many") {
		t.Errorf("past MaxSections: %d %s", code, b)
	}
	if s, _ := written(full); s != 100 {
		t.Errorf("a full target got %d sections", s)
	}

	var copies int
	_ = owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'course.sections_copied'`).Scan(&copies)
	if copies != 4 {
		t.Errorf("%d copy audits, want 4", copies)
	}
}
