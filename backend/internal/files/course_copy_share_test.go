package files_test

import (
	"context"
	"encoding/json"
	"errors"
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
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// TestCopyFromSharedCourse (M10-T04b acceptance): a professor a course is
// shared with at role copy or edit copies its sections (with their files)
// and its bank's questions (with their prompts' images) into their own
// courses. The copies and their files rows are the copier's, naming the
// owner's objects; the source is unchanged. After the owner deletes the
// source's files and sections and ends the share, the copier's copies still
// download: the objects stay while any row names them, and go with the last.
// read is 403, an outsider and a course of another org 404, a student 403;
// caps; a second copy reuses the copier's rows and does not duplicate
// questions.
func TestCopyFromSharedCourse(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	store := files.TestStore(t)
	fs := files.New(api, store, defaults)
	fs.Routes(reg)
	cs := courses.New(api).WithFiles(fs)
	cs.Routes(reg)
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
	cc := &http.Cookie{Name: auth.CookieName, Value: sess.Token}

	do := func(c *http.Cookie, method, path, body string) (int, string) {
		t.Helper()
		rec := authztest.Request(mux, method, path, body, c)
		return rec.Code, rec.Body.String()
	}
	// must(do(…))(want): the body of an answer that must have status want.
	must := func(code int, b string) func(want int) string {
		return func(want int) string {
			t.Helper()
			if code != want {
				t.Fatalf("%d, want %d: %s", code, want, b)
			}
			return b
		}
	}
	newCourse := func(c *http.Cookie, title string) uuid.UUID {
		t.Helper()
		return decode[struct{ Course courses.View }](t, authztest.Request(mux, "POST", "/app/courses", fmt.Sprintf(`{"title":%q,"language":"fr"}`, title), c)).Course.ID
	}
	path := func(id uuid.UUID) string { return "/app/courses/" + id.String() }
	upload := func(course uuid.UUID, name string, image bool) uuid.UUID {
		t.Helper()
		body := []byte("\x89PNG partagé " + name)
		rec := authztest.Request(mux, "POST", path(course)+"/files", fmt.Sprintf(`{"name":%q,"size":%d,"image":%v}`, name, len(body), image), w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("sign %s: %d %s", name, rec.Code, rec.Body)
		}
		s := decode[created](t, rec)
		if code := send(t, s.Upload, body); code != http.StatusOK {
			t.Fatalf("upload %s: %d", name, code)
		}
		must(do(w.ProfA, "POST", path(course)+"/files/"+s.File.ID.String()+"/confirm", ""))(http.StatusOK)
		return s.File.ID
	}
	question := func(course uuid.UUID, body string) uuid.UUID {
		t.Helper()
		rec := authztest.Request(mux, "POST", path(course)+"/questions", body, w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("question: %d %s", rec.Code, rec.Body)
		}
		return decode[struct{ Question courses.Question }](t, rec).Question.ID
	}
	type fileRow struct {
		owner     uuid.UUID
		key       string
		refs      int
		uploaded  bool
		size      int64
		name      string
		sha256Set bool
	}
	fileOf := func(id uuid.UUID) (f fileRow, ok bool) {
		err := owner.QueryRow(ctx, `SELECT owner_id, object_key, ref_count, uploaded_at IS NOT NULL, size, name, sha256 IS NOT NULL FROM files WHERE id = $1`, id).
			Scan(&f.owner, &f.key, &f.refs, &f.uploaded, &f.size, &f.name, &f.sha256Set)
		return f, err == nil
	}
	rowsFor := func(key string) (n int) {
		_ = owner.QueryRow(ctx, `SELECT count(*) FROM files WHERE object_key = $1`, key).Scan(&n)
		return n
	}
	inBucket := func(key string) bool {
		t.Helper()
		_, err := store.Stat(ctx, key)
		if err != nil && !errors.Is(err, files.ErrNotFound) {
			t.Fatal(err)
		}
		return err == nil
	}
	// Runs the queued delete jobs, as the worker does.
	runJobs := func() int {
		t.Helper()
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
		h := files.DeleteObjectHandler(store, api)
		for _, p := range payloads {
			if err := h(ctx, jobs.Job{Kind: files.KindDeleteObject, Payload: p}); err != nil {
				t.Fatal(err)
			}
		}
		return len(payloads)
	}
	share := func(course uuid.UUID, role string) {
		t.Helper()
		if code, b := do(w.ProfA, "PUT", path(course)+"/collaborators/"+colleague.ID.String(), fmt.Sprintf(`{"role":%q}`, role)); code/100 != 2 {
			t.Fatalf("share %s: %d %s", role, code, b)
		}
	}

	// The source, A's: "Tris" (a page with an image, a file item) and its
	// chapter "Rapide" (a file item); a bank with a prompt image, a numeric,
	// a retired question and an essay with a rubric snapshot.
	src := newCourse(w.ProfA, "Algo partagé")
	tris := decode[struct{ Section courses.Section }](t, authztest.Request(mux, "POST", path(src)+"/sections", `{"title":"Tris"}`, w.ProfA)).Section.ID
	rapide := decode[struct{ Section courses.Section }](t, authztest.Request(mux, "POST", path(src)+"/sections", fmt.Sprintf(`{"title":"Rapide","parent_id":%q}`, tris), w.ProfA)).Section.ID
	img, pdf, quick, qimg := upload(src, "schema.png", true), upload(src, "cours.png", false), upload(src, "rapide.png", false), upload(src, "question.png", true)
	itemsOf := func(sec uuid.UUID) string { return path(src) + "/sections/" + sec.String() + "/items" }
	must(do(w.ProfA, "POST", itemsOf(tris), fmt.Sprintf(`{"kind":"page","title":"Intro","body_md":"Voir ![s](/app/files/%s)"}`, img)))(http.StatusCreated)
	must(do(w.ProfA, "POST", itemsOf(tris), fmt.Sprintf(`{"kind":"file","title":"Cours","file_id":%q}`, pdf)))(http.StatusCreated)
	must(do(w.ProfA, "POST", itemsOf(rapide), fmt.Sprintf(`{"kind":"file","title":"Rapide","file_id":%q}`, quick)))(http.StatusCreated)
	q1 := question(src, fmt.Sprintf(`{"kind":"single","prompt_md":"Quel tri ? ![q](/app/files/%s)","choices":[{"text":"Fusion","correct":true},{"text":"Bulles"}],"tags":["Tris"],"points":2}`, qimg))
	q2 := question(src, `{"kind":"numeric","prompt_md":"2 + 2 ?","number":4}`)
	q3 := question(src, `{"kind":"true_false","prompt_md":"Retirée","value":true}`)
	if code, b := do(w.ProfA, "POST", path(src)+"/questions/"+q3.String()+"/retire", ""); code/100 != 2 {
		t.Fatalf("retire: %d %s", code, b)
	}
	q4 := question(src, `{"kind":"essay","prompt_md":"Comparez.","max_words":100}`)
	if _, err := owner.Exec(ctx, `UPDATE questions SET rubric = '{"title":"Grille du propriétaire"}' WHERE id = $1`, q4); err != nil {
		t.Fatal(err)
	}
	srcState := func() string {
		var s string
		if err := owner.QueryRow(ctx, `SELECT (SELECT string_agg(title, ',' ORDER BY id) FROM course_sections WHERE course_id = $1)
			|| (SELECT string_agg(title || coalesce(body_md, '') || coalesce(file_id::text, ''), ',' ORDER BY id) FROM course_items WHERE course_id = $1)
			|| (SELECT string_agg(prompt_md || answer_key::text || coalesce(retired_at::text, ''), ',' ORDER BY id) FROM questions WHERE course_id = $1)
			|| (SELECT string_agg(f.id::text || f.ref_count::text, ',' ORDER BY f.id) FROM course_files cf JOIN files f ON f.id = cf.file_id WHERE cf.course_id = $1)`, src).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := srcState()

	mine := newCourse(cc, "Mon algo")
	secBody := fmt.Sprintf(`{"source_id":%q,"section_ids":[%q]}`, src, tris)
	qBody := fmt.Sprintf(`{"source_id":%q,"question_ids":[%q,%q,%q,%q]}`, src, q1, q2, q3, q4)
	copySecs := func(c *http.Cookie, into uuid.UUID) (int, string) {
		return do(c, "POST", path(into)+"/sections/copy", secBody)
	}
	copyQs := func(c *http.Cookie, into uuid.UUID, body string) (int, string) {
		return do(c, "POST", path(into)+"/questions/copy", body)
	}

	// Not shared: 404; shared to read: 403; nothing written.
	for _, step := range []struct {
		name string
		want int
	}{{"none", http.StatusNotFound}, {"read", http.StatusForbidden}} {
		name, want := step.name, step.want
		if name == "read" {
			share(src, "read")
		}
		if code, b := copySecs(cc, mine); code != want {
			t.Errorf("%s: sections %d %s", name, code, b)
		}
		if code, b := copyQs(cc, mine, qBody); code != want {
			t.Errorf("%s: questions %d %s", name, code, b)
		}
	}
	var n int
	_ = owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM course_sections WHERE course_id = $1) + (SELECT count(*) FROM questions WHERE course_id = $1)
		+ (SELECT count(*) FROM files WHERE owner_id = $2)`, mine, colleague.ID).Scan(&n)
	if n != 0 {
		t.Fatalf("a refused copy wrote %d rows", n)
	}

	// copy: the sections, their items and their files.
	share(src, "copy")
	b := must(copySecs(cc, mine))(http.StatusOK)
	got := decodeString[struct{ Copied courses.Copied }](t, b).Copied
	if got != (courses.Copied{Sections: 1, Chapters: 1, Items: 3, Files: 3}) {
		t.Errorf("copied: %+v", got)
	}
	// Each copied file item and image names the copier's own row, the same
	// object as the source's.
	type itemRow struct {
		kind   string
		body   string
		fileID *uuid.UUID
	}
	itemRows := func(course uuid.UUID) []itemRow {
		t.Helper()
		rows, err := owner.Query(ctx, `SELECT kind, coalesce(body_md, ''), file_id FROM course_items WHERE course_id = $1 ORDER BY title`, course)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []itemRow
		for rows.Next() {
			var x itemRow
			if err := rows.Scan(&x.kind, &x.body, &x.fileID); err != nil {
				t.Fatal(err)
			}
			out = append(out, x)
		}
		return out
	}
	copiedOf := map[uuid.UUID]uuid.UUID{} // source file -> the copier's
	for _, x := range itemRows(mine) {
		switch x.kind {
		case "file":
			f, _ := fileOf(*x.fileID)
			for _, s := range []uuid.UUID{pdf, quick} {
				if sf, _ := fileOf(s); sf.key == f.key {
					copiedOf[s] = *x.fileID
				}
			}
		case "page":
			if strings.Contains(x.body, img.String()) {
				t.Errorf("the copied page still shows the owner's file: %s", x.body)
			}
			for id := range strings.SplitSeq(x.body, "/app/files/") {
				if len(id) >= 36 {
					if u, err := uuid.Parse(id[:36]); err == nil {
						copiedOf[img] = u
					}
				}
			}
		}
	}
	if len(copiedOf) != 3 {
		t.Fatalf("the copier's files: %v", copiedOf)
	}
	for s, c := range copiedOf {
		sf, _ := fileOf(s)
		cf, ok := fileOf(c)
		if !ok || c == s || cf.owner != colleague.ID || cf.key != sf.key || cf.refs != 1 || !cf.uploaded || cf.size != sf.size || cf.name != sf.name {
			t.Errorf("the copier's row for %s: %+v (source %+v)", s, cf, sf)
		}
		if sf.refs != 1 {
			t.Errorf("the source's count changed: %+v", sf)
		}
		if code, _ := do(cc, "GET", "/app/files/"+c.String(), ""); code != http.StatusFound {
			t.Errorf("the copier's download of %s: %d", c, code)
		}
		for name, other := range map[string]*http.Cookie{"another org's professor": w.ProfB, "a student": w.StudentAC} {
			if code, _ := do(other, "GET", "/app/files/"+c.String(), ""); code != http.StatusNotFound {
				t.Errorf("%s reads the copier's file: %d", name, code)
			}
		}
	}

	// The questions: q3 is retired (skipped), the others copied with their
	// key, points and tags; the prompt's image is the copier's; no rubric.
	b = must(copyQs(cc, mine, qBody))(http.StatusOK)
	qc := decodeString[courses.QuestionsCopied](t, b)
	if qc.Copied.Questions != 3 || qc.Copied.Files != 1 || len(qc.Skipped.Retired) != 1 || qc.Skipped.Retired[0] != q3 || len(qc.Skipped.Existing) != 0 {
		t.Errorf("questions copied: %s", b)
	}
	copyOf := map[uuid.UUID]uuid.UUID{}
	for _, x := range qc.Questions {
		copyOf[x.Source] = x.ID
	}
	type qRow struct {
		owner, course    uuid.UUID
		prompt, key, tag string
		points           float64
		copiedFrom       *uuid.UUID
		rubric           bool
	}
	qOf := func(id uuid.UUID) (x qRow) {
		t.Helper()
		if err := owner.QueryRow(ctx, `SELECT owner_id, course_id, prompt_md, answer_key::text, array_to_string(tags, ','), default_points::float8, copied_from, rubric IS NOT NULL FROM questions WHERE id = $1`, id).
			Scan(&x.owner, &x.course, &x.prompt, &x.key, &x.tag, &x.points, &x.copiedFrom, &x.rubric); err != nil {
			t.Fatal(err)
		}
		return x
	}
	for _, s := range []uuid.UUID{q1, q2, q4} {
		sx, cx := qOf(s), qOf(copyOf[s])
		if cx.owner != colleague.ID || cx.course != mine || cx.key != sx.key || cx.points != sx.points || cx.tag != sx.tag || cx.copiedFrom == nil || *cx.copiedFrom != s || cx.rubric {
			t.Errorf("the copy of %s: %+v (source %+v)", s, cx, sx)
		}
	}
	if !qOf(q4).rubric {
		t.Error("the source lost its rubric")
	}
	qimgCopy := uuid.Nil
	if p := qOf(copyOf[q1]).prompt; strings.Contains(p, qimg.String()) {
		t.Errorf("the copied prompt shows the owner's file: %s", p)
	} else if i := strings.Index(p, "/app/files/"); i >= 0 {
		qimgCopy = uuid.MustParse(p[i+len("/app/files/") : i+len("/app/files/")+36])
	}
	if f, ok := fileOf(qimgCopy); !ok || f.owner != colleague.ID || f.refs != 1 {
		t.Errorf("the prompt's image: %+v", f)
	}
	// The copier reads the copy with its key, and its source while shared.
	if code, b := do(cc, "GET", path(mine)+"/questions/"+copyOf[q1].String(), ""); code != http.StatusOK ||
		!strings.Contains(b, `"correct":true`) || !strings.Contains(b, fmt.Sprintf(`"copied_from":{"course_id":%q`, src)) {
		t.Errorf("the copier reads the copy: %d %s", code, b)
	}
	if after := srcState(); after != before {
		t.Errorf("the copy changed the source:\n%s\n%s", before, after)
	}

	// The audit: the target course, the source and its owner.
	for action, want := range map[string]string{
		"course.sections_copied":  fmt.Sprintf(`{"files": 3, "items": 3, "source": %q, "chapters": 1, "sections": 1, "source_owner": %q}`, src, w.A.Professor.ID),
		"course.questions_copied": fmt.Sprintf(`{"files": 1, "source": %q, "retired": 1, "existing": 0, "questions": 3, "source_owner": %q}`, src, w.A.Professor.ID),
	} {
		var meta string
		if err := owner.QueryRow(ctx, `SELECT meta::text FROM audit_log WHERE action = $1 AND actor_id = $2 AND target_id = $3`, action, colleague.ID, mine).Scan(&meta); err != nil || meta != want {
			t.Errorf("%s: %q %v", action, meta, err)
		}
	}

	// A second copy: new sections, no new files rows (the copier's are
	// reused, not counted twice in the course); the questions are already
	// there (skipped, nothing written).
	got = decodeString[struct{ Copied courses.Copied }](t, must(copySecs(cc, mine))(http.StatusOK)).Copied
	if got.Sections != 1 || got.Files != 0 {
		t.Errorf("the second copy: %+v", got)
	}
	qc = decodeString[courses.QuestionsCopied](t, must(copyQs(cc, mine, qBody))(http.StatusOK))
	if qc.Copied.Questions != 0 || len(qc.Skipped.Existing) != 3 || len(qc.Questions) != 0 {
		t.Errorf("the second question copy: %+v", qc)
	}
	// edit copies too, into another of the copier's courses: the same rows,
	// one more course each.
	share(src, "edit")
	other := newCourse(cc, "Mon autre algo")
	must(copySecs(cc, other))(http.StatusOK)
	must(copyQs(cc, other, fmt.Sprintf(`{"source_id":%q,"question_ids":[%q]}`, src, q1)))(http.StatusOK)
	for s, c := range copiedOf {
		sf, _ := fileOf(s)
		if rows := rowsFor(sf.key); rows != 2 {
			t.Errorf("rows for %s's object: %d", s, rows)
		}
		if cf, _ := fileOf(c); cf.refs != 2 {
			t.Errorf("the copier's %s used by %d courses", c, cf.refs)
		}
	}
	// A copy of a copy brought home: the origin is known, nothing doubled.
	qc = decodeString[courses.QuestionsCopied](t, must(copyQs(cc, other, fmt.Sprintf(`{"source_id":%q,"question_ids":[%q]}`, mine, copyOf[q1])))(http.StatusOK))
	if qc.Copied.Questions != 0 || len(qc.Skipped.Existing) != 1 {
		t.Errorf("a copy of a copy: %+v", qc)
	}

	// The hourly cleanup releases nothing in use, the owner's or the copier's.
	if _, err := owner.Exec(ctx, `UPDATE course_files SET created_at = now() - interval '2 days'`); err != nil {
		t.Fatal(err)
	}
	var links int
	_ = owner.QueryRow(ctx, `SELECT count(*) FROM course_files`).Scan(&links)
	if err := cs.CleanOrphanFiles(ctx); err != nil {
		t.Fatal(err)
	}
	var left int
	_ = owner.QueryRow(ctx, `SELECT count(*) FROM course_files`).Scan(&left)
	if left != links {
		t.Errorf("the cleanup released used links: %d -> %d", links, left)
	}

	// The owner deletes the source section (its items, its files) and the
	// question, then ends the share: their rows go, the objects stay (the
	// copier's rows name them), and the copier's copies still download.
	share(src, "copy")
	must(do(w.ProfA, "DELETE", path(src)+"/sections/"+tris.String(), ""))(http.StatusNoContent)
	must(do(w.ProfA, "DELETE", path(src)+"/questions/"+q1.String(), ""))(http.StatusNoContent)
	must(do(w.ProfA, "DELETE", path(src)+"/collaborators/"+colleague.ID.String(), ""))(http.StatusNoContent)
	if jobs := runJobs(); jobs != 4 {
		t.Errorf("the owner's deletes queued %d jobs, want 4", jobs)
	}
	srcKeys := map[uuid.UUID]string{}
	for s, c := range copiedOf {
		if _, ok := fileOf(s); ok {
			t.Errorf("the owner's file %s is still there", s)
		}
		cf, _ := fileOf(c)
		srcKeys[c] = cf.key
		if !inBucket(cf.key) {
			t.Errorf("the object of the copier's %s was deleted", c)
		}
		if code, _ := do(cc, "GET", "/app/files/"+c.String(), ""); code != http.StatusFound {
			t.Errorf("after the owner's delete, the copier's download: %d", code)
		}
	}
	qf, _ := fileOf(qimgCopy)
	srcKeys[qimgCopy] = qf.key
	if !inBucket(qf.key) {
		t.Error("the prompt image's object was deleted")
	}
	if code, b := do(cc, "GET", path(mine)+"/questions/"+copyOf[q1].String(), ""); code != http.StatusOK || !strings.Contains(b, `"copied_from":null`) {
		t.Errorf("the copy after the unshare: %d %s", code, b)
	}
	// Copying again is 404 now.
	if code, _ := copySecs(cc, mine); code != http.StatusNotFound {
		t.Errorf("after the unshare: %d", code)
	}

	// The copier deletes their copies: with the last row, the objects go.
	rows, err := owner.Query(ctx, `SELECT course_id, id FROM course_sections WHERE course_id = ANY($1) AND parent_id IS NULL`, []uuid.UUID{mine, other})
	if err != nil {
		t.Fatal(err)
	}
	type pair struct{ course, id uuid.UUID }
	var secs []pair
	for rows.Next() {
		var p pair
		_ = rows.Scan(&p.course, &p.id)
		secs = append(secs, p)
	}
	rows.Close()
	for _, p := range secs {
		must(do(cc, "DELETE", path(p.course)+"/sections/"+p.id.String(), ""))(http.StatusNoContent)
	}
	for _, c := range []uuid.UUID{mine, other} {
		rows, err := owner.Query(ctx, `SELECT id FROM questions WHERE course_id = $1`, c)
		if err != nil {
			t.Fatal(err)
		}
		var ids []uuid.UUID
		for rows.Next() {
			var id uuid.UUID
			_ = rows.Scan(&id)
			ids = append(ids, id)
		}
		rows.Close()
		for _, id := range ids {
			must(do(cc, "DELETE", path(c)+"/questions/"+id.String(), ""))(http.StatusNoContent)
		}
	}
	runJobs()
	for c, key := range srcKeys {
		if _, ok := fileOf(c); ok {
			t.Errorf("the copier's %s is still there", c)
		}
		if inBucket(key) {
			t.Errorf("the object %s outlived its last row", key)
		}
	}
}

// TestCopyFromSharedCourseRefusals: who may copy, where to, and the bounds.
func TestCopyFromSharedCourseRefusals(t *testing.T) {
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
	cc := &http.Cookie{Name: auth.CookieName, Value: sess.Token}
	newCourse := func(c *http.Cookie, title string) uuid.UUID {
		t.Helper()
		return decode[struct{ Course courses.View }](t, authztest.Request(mux, "POST", "/app/courses", fmt.Sprintf(`{"title":%q,"language":"fr"}`, title), c)).Course.ID
	}
	do := func(c *http.Cookie, method, path, body string) (int, string) {
		rec := authztest.Request(mux, method, path, body, c)
		return rec.Code, rec.Body.String()
	}
	src := newCourse(w.ProfA, "Source secrète")
	sec := decode[struct{ Section courses.Section }](t, authztest.Request(mux, "POST", "/app/courses/"+src.String()+"/sections", `{"title":"Chapitre secret"}`, w.ProfA)).Section.ID
	rec := authztest.Request(mux, "POST", "/app/courses/"+src.String()+"/questions", `{"kind":"true_false","prompt_md":"Question secrète","value":true}`, w.ProfA)
	qn := decode[struct{ Question courses.Question }](t, rec).Question.ID
	rec = authztest.Request(mux, "POST", "/app/courses/"+src.String()+"/questions", `{"kind":"true_false","prompt_md":"Deuxième","value":false}`, w.ProfA)
	qn2 := decode[struct{ Question courses.Question }](t, rec).Question.ID
	if code, b := do(w.ProfA, "PUT", "/app/courses/"+src.String()+"/collaborators/"+colleague.ID.String(), `{"role":"copy"}`); code != http.StatusCreated {
		t.Fatal(code, b)
	}
	mine := newCourse(cc, "Mien")
	foreign := newCourse(w.ProfB, "Cours de B")
	secs := func(source, s uuid.UUID) string {
		return fmt.Sprintf(`{"source_id":%q,"section_ids":[%q]}`, source, s)
	}
	qs := func(source uuid.UUID, ids ...uuid.UUID) string {
		parts := make([]string, len(ids))
		for i, id := range ids {
			parts[i] = fmt.Sprintf("%q", id)
		}
		return fmt.Sprintf(`{"source_id":%q,"question_ids":[%s]}`, source, strings.Join(parts, ","))
	}
	count := func() (n int) {
		_ = owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM course_sections) + (SELECT count(*) FROM questions) + (SELECT count(*) FROM files)`).Scan(&n)
		return n
	}
	before := count()
	for name, tc := range map[string]struct {
		c          *http.Cookie
		path, body string
		code       int
		err        string
	}{
		"into the shared course (sections)":      {cc, "/app/courses/" + src.String() + "/sections/copy", secs(mine, sec), http.StatusForbidden, "forbidden"},
		"into the shared course (questions)":     {cc, "/app/courses/" + src.String() + "/questions/copy", qs(mine, qn), http.StatusForbidden, "forbidden"},
		"another org's professor (sections)":     {w.ProfB, "/app/courses/" + foreign.String() + "/sections/copy", secs(src, sec), http.StatusNotFound, "not_found"},
		"another org's professor (questions)":    {w.ProfB, "/app/courses/" + foreign.String() + "/questions/copy", qs(src, qn), http.StatusNotFound, "not_found"},
		"into another professor's course":        {cc, "/app/courses/" + foreign.String() + "/questions/copy", qs(src, qn), http.StatusNotFound, "not_found"},
		"a student":                              {w.StudentAC, "/app/courses/" + mine.String() + "/questions/copy", qs(src, qn), http.StatusForbidden, ""},
		"the same course":                        {cc, "/app/courses/" + mine.String() + "/questions/copy", qs(mine, qn), http.StatusBadRequest, "invalid_source"},
		"an unknown source":                      {cc, "/app/courses/" + mine.String() + "/questions/copy", qs(uuid.New(), qn), http.StatusNotFound, "not_found"},
		"nothing picked":                         {cc, "/app/courses/" + mine.String() + "/questions/copy", qs(src), http.StatusBadRequest, "invalid_selection"},
		"another course's question":              {cc, "/app/courses/" + mine.String() + "/questions/copy", qs(src, qn, uuid.New()), http.StatusBadRequest, "invalid_selection"},
		"a section of another course":            {cc, "/app/courses/" + mine.String() + "/sections/copy", secs(src, uuid.New()), http.StatusBadRequest, "invalid_selection"},
		"B's course as the source, by A's prof.": {w.ProfA, "/app/courses/" + src.String() + "/questions/copy", qs(foreign, qn), http.StatusNotFound, "not_found"},
	} {
		if code, b := do(tc.c, "POST", tc.path, tc.body); code != tc.code || !strings.Contains(b, tc.err) || strings.Contains(b, "secr") {
			t.Errorf("%s: %d %s", name, code, b)
		}
	}
	if after := count(); after != before {
		t.Errorf("refusals wrote %d rows", after-before)
	}

	// The question cap of one copy, lowered; the bank's MaxQuestions.
	low := http.NewServeMux()
	courses.New(api).WithFiles(fs).WithCopyLimits(courses.CopyLimits{Sections: 100, Items: 100, Bytes: 1 << 20, Questions: 1}).Routes(authz.NewRegistry(low, svc))
	if rec := authztest.Request(low, "POST", "/app/courses/"+mine.String()+"/questions/copy", qs(src, qn, qn2), cc); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_selection") {
		t.Errorf("past the pick cap: %d %s", rec.Code, rec.Body)
	}
	if rec := authztest.Request(low, "POST", "/app/courses/"+mine.String()+"/questions/copy", qs(src, qn, qn), cc); rec.Code != http.StatusOK {
		t.Errorf("one question picked twice: %d %s", rec.Code, rec.Body)
	}
	bytes := http.NewServeMux()
	courses.New(api).WithFiles(fs).WithCopyLimits(courses.CopyLimits{Sections: 100, Items: 100, Bytes: 10, Questions: 10}).Routes(authz.NewRegistry(bytes, svc))
	if rec := authztest.Request(bytes, "POST", "/app/courses/"+mine.String()+"/questions/copy", qs(src, qn2), cc); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "too_large") {
		t.Errorf("past the byte cap: %d %s", rec.Code, rec.Body)
	}
	full := newCourse(cc, "Plein")
	if _, err := owner.Exec(ctx, `INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, answer_key)
		SELECT gen_random_uuid(), $1, $2, 'true_false', 'Q' || g, '{"value": true}' FROM generate_series(1, $3::integer) g`, full, colleague.ID, courses.MaxQuestions); err != nil {
		t.Fatal(err)
	}
	if code, b := do(cc, "POST", "/app/courses/"+full.String()+"/questions/copy", qs(src, qn2)); code != http.StatusConflict || !strings.Contains(b, "too_many") {
		t.Errorf("a full bank: %d %s", code, b)
	}
	var inFull int
	_ = owner.QueryRow(ctx, `SELECT count(*) FROM questions WHERE course_id = $1`, full).Scan(&inFull)
	if inFull != courses.MaxQuestions {
		t.Errorf("a refused copy wrote: %d", inFull)
	}

	// The owner copies between their own courses through the same route.
	own := newCourse(w.ProfA, "Autre cours de A")
	if code, b := do(w.ProfA, "POST", "/app/courses/"+own.String()+"/questions/copy", qs(src, qn)); code != http.StatusOK || !strings.Contains(b, `"questions":1`) {
		t.Errorf("the owner's own copy: %d %s", code, b)
	}
}

// decodeString is decode for a body already read.
func decodeString[T any](t *testing.T, body string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	return v
}
