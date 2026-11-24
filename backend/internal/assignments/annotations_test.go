package assignments_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/assignments"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

type annotationList struct {
	Published   bool                     `json:"published"`
	Rev         int32                    `json:"rev"`
	LatestRev   int32                    `json:"latest_rev"`
	Annotations []assignments.Annotation `json:"annotations"`
}

func annotationsOf(t *testing.T, rec *httptest.ResponseRecorder) annotationList {
	t.Helper()
	var v annotationList
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
		t.Fatalf("annotations: %d %s", rec.Code, rec.Body)
	}
	return v
}

func annotationOf(t *testing.T, rec *httptest.ResponseRecorder, code int) assignments.Annotation {
	t.Helper()
	var v struct{ Annotation *assignments.Annotation }
	if rec.Code != code || json.Unmarshal(rec.Body.Bytes(), &v) != nil || v.Annotation == nil {
		t.Fatalf("annotation: %d %s", rec.Code, rec.Body)
	}
	return *v.Annotation
}

// openAssignment creates and opens an assignment due 2026-04-10 18:00; its
// professor's path.
func (f fixture) openAssignment(t *testing.T, class uuid.UUID, title string) (uuid.UUID, string) {
	t.Helper()
	base := "/app/classes/" + class.String() + "/assignments"
	rec := f.do("POST", base, fmt.Sprintf(`{"title":%q,"max_points":20,"category_id":null,"opens_at":"","closes_at":"2026-04-10T18:00","body_md":""}`, title), f.w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	id := assignment(t, rec).ID
	if rec := f.do("POST", base+"/"+id.String()+"/open", "", f.w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("open: %d %s", rec.Code, rec.Body)
	}
	return id, base + "/" + id.String()
}

// submit saves the student's submission of files (from rev); its id.
func (f fixture) submit(t *testing.T, class, aid uuid.UUID, c *http.Cookie, rev int, text string, ids ...uuid.UUID) uuid.UUID {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"rev": rev, "text_md": text, "file_ids": ids})
	rec := f.do("PUT", "/app/me/classes/"+class.String()+"/assignments/"+aid.String()+"/submission", string(b), c)
	var v struct{ Submission assignments.Submitted }
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	return v.Submission.ID
}

func (f fixture) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestAssignmentAnnotations (UX9-T04s): the class's owner annotates a page
// of a submitted PDF, bound to its revision; the anchor, the text, the file
// and the limit are checked; another professor, a student, the admin and an
// impersonation's write are refused; the student reads their own once the
// grades are published, per revision; an archived class reads only.
func TestAssignmentAnnotations(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, _ := f.class(t)
	badr := f.student(t, class)
	aid, one := f.openAssignment(t, class, "Rapport")
	rapport := f.upload(t, w.StudentAC, "assignment_submission", "rapport.pdf")
	notes := f.upload(t, w.StudentAC, "assignment_submission", "notes.txt")
	sid := f.submit(t, class, aid, w.StudentAC, 0, "Mon rapport.", rapport, notes)
	theirs := f.upload(t, badr, "assignment_submission", "badr.pdf")
	badrSid := f.submit(t, class, aid, badr, 0, "Le mien.", theirs)
	list := one + "/submissions/" + sid.String() + "/annotations"
	mine := "/app/me/classes/" + class.String() + "/assignments/" + aid.String() + "/annotations"
	body := func(rev int, file uuid.UUID, page int, x, y, wd, h float64, text string) string {
		b, _ := json.Marshal(map[string]any{"rev": rev, "file_id": file, "page": page, "x": x, "y": y, "w": wd, "h": h, "body": text})
		return string(b)
	}
	edit := func(page int, x, y, wd, h float64, text string) string {
		b, _ := json.Marshal(map[string]any{"page": page, "x": x, "y": y, "w": wd, "h": h, "body": text})
		return string(b)
	}
	ok := body(1, rapport, 2, 0.1, 0.2, 0.3, 0.1, "Revoir ce paragraphe.")

	// Who may.
	if rec := f.do("POST", list, ok, w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another professor's create: %d", rec.Code)
	}
	if rec := f.do("GET", list, "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another professor's list: %d", rec.Code)
	}
	for name, c := range map[string]*http.Cookie{"a student": w.StudentAC, "the admin": w.AdminC, "an impersonation": w.ImpersonatingA} {
		if rec := f.do("POST", list, ok, c); rec.Code != http.StatusForbidden {
			t.Errorf("%s's create: %d %s", name, rec.Code, rec.Body)
		}
	}
	for name, c := range map[string]*http.Cookie{"a student": w.StudentAC, "the admin": w.AdminC} {
		if rec := f.do("GET", list, "", c); rec.Code != http.StatusForbidden {
			t.Errorf("%s's list: %d", name, rec.Code)
		}
	}
	if v := annotationsOf(t, f.do("GET", list, "", w.ImpersonatingA)); len(v.Annotations) != 0 {
		t.Errorf("an impersonation's list: %+v", v)
	}
	if rec := f.do("GET", one+"/submissions/"+uuid.NewString()+"/annotations", "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown submission: %d", rec.Code)
	}

	// The refusals.
	for name, tc := range map[string]struct {
		body string
		code int
		ec   string
	}{
		"no page":         {`{"rev":1,"file_id":"` + rapport.String() + `","x":0.1,"y":0.1,"w":0,"h":0,"body":"x"}`, 400, "invalid_anchor"},
		"no x":            {`{"rev":1,"file_id":"` + rapport.String() + `","page":1,"y":0.1,"w":0,"h":0,"body":"x"}`, 400, "invalid_anchor"},
		"page 0":          {body(1, rapport, 0, 0.1, 0.1, 0, 0, "x"), 400, "invalid_anchor"},
		"page 2001":       {body(1, rapport, 2001, 0.1, 0.1, 0, 0, "x"), 400, "invalid_anchor"},
		"x below 0":       {body(1, rapport, 1, -0.1, 0.1, 0, 0, "x"), 400, "invalid_anchor"},
		"y above 1":       {body(1, rapport, 1, 0.1, 1.1, 0, 0, "x"), 400, "invalid_anchor"},
		"past the right":  {body(1, rapport, 1, 0.6, 0.1, 0.5, 0.1, "x"), 400, "invalid_anchor"},
		"past the bottom": {body(1, rapport, 1, 0.1, 0.95, 0.1, 0.1, "x"), 400, "invalid_anchor"},
		"a line":          {body(1, rapport, 1, 0.1, 0.1, 0.2, 0, "x"), 400, "invalid_anchor"},
		"no text":         {body(1, rapport, 1, 0.1, 0.1, 0, 0, "  \n "), 400, "invalid_annotation"},
		"too long":        {body(1, rapport, 1, 0.1, 0.1, 0, 0, strings.Repeat("é", 2001)), 400, "invalid_annotation"},
		"a control":       {body(1, rapport, 1, 0.1, 0.1, 0, 0, "a\x07b"), 400, "invalid_annotation"},
		"no revision 2":   {body(2, rapport, 1, 0.1, 0.1, 0, 0, "x"), 404, "not_found"},
		"no revision 0":   {body(0, rapport, 1, 0.1, 0.1, 0, 0, "x"), 404, "not_found"},
		"another's file":  {body(1, theirs, 1, 0.1, 0.1, 0, 0, "x"), 404, "not_found"},
		"an unknown file": {body(1, uuid.New(), 1, 0.1, 0.1, 0, 0, "x"), 404, "not_found"},
		"not a PDF":       {body(1, notes, 1, 0.1, 0.1, 0, 0, "x"), 400, "not_pdf"},
	} {
		if rec := f.do("POST", list, tc.body, w.ProfA); rec.Code != tc.code || errCode(rec) != tc.ec {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM assignment_annotations`); n != 0 {
		t.Fatalf("%d annotations after the refusals", n)
	}

	// A rectangle on page 2 (rounded to four decimals), a point on page 1,
	// the longest text.
	rect := annotationOf(t, f.do("POST", list, body(1, rapport, 2, 0.33333, 0.2, 0.3, 0.1, "  Revoir ce paragraphe.\r\n"), w.ProfA), http.StatusCreated)
	if rect.Rev != 1 || rect.FileID != rapport || rect.Page != 2 || rect.X != 0.3333 || rect.Y != 0.2 || rect.W != 0.3 || rect.H != 0.1 || rect.Body != "Revoir ce paragraphe." {
		t.Errorf("rectangle: %+v", rect)
	}
	point := annotationOf(t, f.do("POST", list, body(1, rapport, 1, 1, 1, 0, 0, strings.Repeat("é", 2000)), w.ProfA), http.StatusCreated)
	if point.Page != 1 || point.X != 1 || point.W != 0 || point.H != 0 {
		t.Errorf("point: %+v", point)
	}
	if n := f.audits(t, "assignment.annotation_created"); n != 2 {
		t.Errorf("created audits: %d", n)
	}
	var meta string
	if err := f.owner.QueryRow(context.Background(), `SELECT meta::text FROM audit_log WHERE action = 'assignment.annotation_created' LIMIT 1`).Scan(&meta); err != nil ||
		strings.Contains(meta, "paragraphe") || strings.Contains(meta, "é") || !strings.Contains(meta, `"rev": 1`) {
		t.Errorf("audit meta: %s %v", meta, err)
	}
	v := annotationsOf(t, f.do("GET", list, "", w.ProfA))
	if v.Rev != 1 || v.LatestRev != 1 || len(v.Annotations) != 2 || v.Annotations[0].ID != point.ID || v.Annotations[1].ID != rect.ID {
		t.Errorf("list: %+v", v)
	}
	for _, q := range []string{"?rev=0", "?rev=2", "?rev=x"} {
		if rec := f.do("GET", list+q, "", w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_rev" {
			t.Errorf("list %s: %d %s", q, rec.Code, rec.Body)
		}
	}

	// Update: moved and edited; the same again writes nothing; through
	// another submission's path, unknown.
	put := list + "/" + rect.ID.String()
	moved := edit(3, 0.5, 0.5, 0.25, 0.25, "Mieux.")
	got := annotationOf(t, f.do("PUT", put, moved, w.ProfA), http.StatusOK)
	if got.ID != rect.ID || got.Page != 3 || got.X != 0.5 || got.W != 0.25 || got.Body != "Mieux." || got.Rev != 1 || got.FileID != rapport {
		t.Errorf("updated: %+v", got)
	}
	annotationOf(t, f.do("PUT", put, moved, w.ProfA), http.StatusOK)
	if n := f.audits(t, "assignment.annotation_updated"); n != 1 {
		t.Errorf("updated audits after the same twice: %d", n)
	}
	if rec := f.do("PUT", put, edit(3, 0.9, 0.5, 0.25, 0.25, "x"), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_anchor" {
		t.Errorf("update past the page: %d %s", rec.Code, rec.Body)
	}
	other := one + "/submissions/" + badrSid.String() + "/annotations/" + rect.ID.String()
	for _, m := range []string{"PUT", "DELETE"} {
		if rec := f.do(m, other, moved, w.ProfA); rec.Code != http.StatusNotFound {
			t.Errorf("%s through another submission: %d", m, rec.Code)
		}
		if rec := f.do(m, put, moved, w.ProfB); rec.Code != http.StatusNotFound {
			t.Errorf("%s by another professor: %d", m, rec.Code)
		}
		if rec := f.do(m, put, moved, w.ImpersonatingA); rec.Code != http.StatusForbidden {
			t.Errorf("%s by an impersonation: %d", m, rec.Code)
		}
	}

	// The limit: 200 on the revision.
	f.exec(t, `INSERT INTO assignment_annotations (id, org_id, class_id, revision_id, file_id, page, x, y, w, h, body, author_id)
		SELECT gen_random_uuid(), org_id, class_id, revision_id, file_id, 5, 0, 0, 0, 0, 'extra', author_id
		FROM assignment_annotations, generate_series(1, 198) WHERE id = $1`, point.ID)
	if rec := f.do("POST", list, ok, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "too_many_annotations" {
		t.Errorf("the 201st: %d %s", rec.Code, rec.Body)
	}
	f.exec(t, `DELETE FROM assignment_annotations WHERE body = 'extra'`)

	// The student: nothing before the publication.
	for name, c := range map[string]*http.Cookie{"Student A": w.StudentAC, "Badr": badr} {
		if v := annotationsOf(t, f.do("GET", mine, "", c)); v.Published || len(v.Annotations) != 0 || v.Rev != 1 {
			t.Errorf("%s before the publication: %+v", name, v)
		}
	}
	for name, c := range map[string]*http.Cookie{"a professor": w.ProfA, "the admin": w.AdminC} {
		if rec := f.do("GET", mine, "", c); rec.Code != http.StatusForbidden {
			t.Errorf("%s on the student's route: %d", name, rec.Code)
		}
	}
	if rec := f.do("GET", "/app/me/classes/"+class.String()+"/assignments/"+uuid.NewString()+"/annotations", "", w.StudentAC); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown assignment: %d", rec.Code)
	}
	// Published: their own only.
	if rec := f.do("POST", "/app/classes/"+class.String()+"/gradebook/publish", `{"all":true,"confirm_ungraded":true}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	v = annotationsOf(t, f.do("GET", mine, "", w.StudentAC))
	if !v.Published || v.Rev != 1 || len(v.Annotations) != 2 || v.Annotations[1].Body != "Mieux." || v.Annotations[1].Page != 3 {
		t.Errorf("Student A once published: %+v", v)
	}
	if v := annotationsOf(t, f.do("GET", mine, "", badr)); !v.Published || len(v.Annotations) != 0 {
		t.Errorf("Badr once published: %+v", v)
	}

	// A resubmission: the annotations stay on revision 1.
	f.submit(t, class, aid, w.StudentAC, 1, "Mon rapport, corrigé.", rapport)
	if v := annotationsOf(t, f.do("GET", mine, "", w.StudentAC)); v.Rev != 2 || v.LatestRev != 2 || len(v.Annotations) != 0 {
		t.Errorf("the student's latest after a resubmission: %+v", v)
	}
	if v := annotationsOf(t, f.do("GET", mine+"?rev=1", "", w.StudentAC)); v.Rev != 1 || v.LatestRev != 2 || len(v.Annotations) != 2 {
		t.Errorf("the student's revision 1: %+v", v)
	}
	if v := annotationsOf(t, f.do("GET", list, "", w.ProfA)); v.Rev != 2 || len(v.Annotations) != 0 {
		t.Errorf("the professor's latest: %+v", v)
	}
	if v := annotationsOf(t, f.do("GET", list+"?rev=1", "", w.ProfA)); len(v.Annotations) != 2 {
		t.Errorf("the professor's revision 1: %+v", v)
	}
	// On the new revision's copy of the file.
	if a := annotationOf(t, f.do("POST", list, body(2, rapport, 1, 0, 0, 1, 1, "Toute la page."), w.ProfA), http.StatusCreated); a.Rev != 2 {
		t.Errorf("on revision 2: %+v", a)
	}

	// The student's rev: one of their revisions only.
	for _, q := range []string{"?rev=0", "?rev=3", "?rev=x"} {
		if rec := f.do("GET", mine+q, "", w.StudentAC); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_rev" {
			t.Errorf("the student's %s: %d %s", q, rec.Code, rec.Body)
		}
	}
	// A removed member, an assignment back to draft: unknown (published,
	// with annotations on revision 1, so only the filters refuse).
	f.exec(t, `UPDATE class_members SET status = 'removed' WHERE class_id = $1 AND account_id = $2`, class, w.StudentA.ID)
	if rec := f.do("GET", mine+"?rev=1", "", w.StudentAC); rec.Code != http.StatusNotFound {
		t.Errorf("a removed member: %d %s", rec.Code, rec.Body)
	}
	f.exec(t, `UPDATE class_members SET status = 'active' WHERE class_id = $1 AND account_id = $2`, class, w.StudentA.ID)
	f.exec(t, `UPDATE assignments SET state = 'draft' WHERE assessment_id = $1`, aid)
	if rec := f.do("GET", mine+"?rev=1", "", w.StudentAC); rec.Code != http.StatusNotFound {
		t.Errorf("a draft: %d %s", rec.Code, rec.Body)
	}
	f.exec(t, `UPDATE assignments SET state = 'open' WHERE assessment_id = $1`, aid)
	if v := annotationsOf(t, f.do("GET", mine+"?rev=1", "", w.StudentAC)); !v.Published || len(v.Annotations) != 2 {
		t.Errorf("open again: %+v", v)
	}

	// Withdrawn: nothing again.
	if rec := f.do("POST", "/app/classes/"+class.String()+"/gradebook/unpublish", fmt.Sprintf(`{"assessment_ids":[%q]}`, aid), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("unpublish: %d %s", rec.Code, rec.Body)
	}
	if v := annotationsOf(t, f.do("GET", mine+"?rev=1", "", w.StudentAC)); v.Published || len(v.Annotations) != 0 {
		t.Errorf("after the withdrawal: %+v", v)
	}

	// Delete; again: unknown.
	var del struct{ Annotation *assignments.Annotation }
	if rec := f.do("DELETE", put, "", w.ProfA); rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &del) != nil || del.Annotation != nil {
		t.Errorf("delete: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", put, "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("delete again: %d", rec.Code)
	}
	if n := f.audits(t, "assignment.annotation_deleted"); n != 1 {
		t.Errorf("deleted audits: %d", n)
	}

	// An archived class reads only.
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, class)
	for m, tc := range map[string][2]string{"POST": {list, body(1, rapport, 1, 0.1, 0.1, 0, 0, "x")}, "PUT": {list + "/" + point.ID.String(), edit(1, 0.1, 0.1, 0, 0, "x")},
		"DELETE": {list + "/" + point.ID.String(), ""}} {
		if rec := f.do(m, tc[0], tc[1], w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
			t.Errorf("%s in an archived class: %d %s", m, rec.Code, rec.Body)
		}
	}
	if v := annotationsOf(t, f.do("GET", list+"?rev=1", "", w.ProfA)); len(v.Annotations) != 1 {
		t.Errorf("an archived class's list: %+v", v)
	}
}

// TestAssignmentAnnotationCascades (UX9-T04s): the student's export carries
// the published ones; annotations go with the assignment, the member's
// deletion and the student's purge, and follow a merge.
func TestAssignmentAnnotationCascades(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	class, memberA := f.class(t)
	badr := f.student(t, class)
	var badrAccount uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT a.id FROM accounts a JOIN class_members m ON m.account_id = a.id WHERE m.class_id = $1 AND a.display_name = 'Badr'`, class).Scan(&badrAccount); err != nil {
		t.Fatal(err)
	}
	aid, one := f.openAssignment(t, class, "Rapport")
	aid2, two := f.openAssignment(t, class, "Second")
	note := func(path string, sid, file uuid.UUID, text string) {
		t.Helper()
		b := fmt.Sprintf(`{"rev":1,"file_id":%q,"page":1,"x":0.1,"y":0.1,"w":0.2,"h":0.2,"body":%q}`, file, text)
		annotationOf(t, f.do("POST", path+"/submissions/"+sid.String()+"/annotations", b, w.ProfA), http.StatusCreated)
	}
	fa := f.upload(t, w.StudentAC, "assignment_submission", "a.pdf")
	note(one, f.submit(t, class, aid, w.StudentAC, 0, "A", fa), fa, "Pour A")
	fb := f.upload(t, badr, "assignment_submission", "b.pdf")
	note(one, f.submit(t, class, aid, badr, 0, "B", fb), fb, "Pour Badr")
	fa2 := f.upload(t, w.StudentAC, "assignment_submission", "a2.pdf")
	note(two, f.submit(t, class, aid2, w.StudentAC, 0, "A2", fa2), fa2, "Pour A, second")
	count := func() int {
		return f.count(t, `SELECT count(*) FROM assignment_annotations WHERE class_id = $1`, class)
	}
	if n := count(); n != 3 {
		t.Fatalf("annotations: %d", n)
	}

	// The export: published only.
	export := func(account uuid.UUID) []dbq.ExportAssignmentAnnotationsRow {
		t.Helper()
		rows, err := dbq.New(f.owner).ExportAssignmentAnnotations(ctx, dbq.ExportAssignmentAnnotationsParams{OrgID: w.A.Org.ID, AccountID: account, Lim: 10})
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	if rows := export(w.StudentA.ID); len(rows) != 0 {
		t.Errorf("exported before the publication: %+v", rows)
	}
	if rec := f.do("POST", "/app/classes/"+class.String()+"/gradebook/publish", fmt.Sprintf(`{"assessment_ids":[%q],"confirm_ungraded":true}`, aid), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	if rows := export(w.StudentA.ID); len(rows) != 1 || rows[0].Body != "Pour A" || rows[0].FileName != "a.pdf" || rows[0].Rev != 1 || rows[0].AssignmentTitle != "Rapport" || rows[0].W != 0.2 {
		t.Errorf("exported once published: %+v", rows)
	}

	// The second assignment's deletion takes its annotation.
	f.exec(t, `DELETE FROM assessments WHERE id = $1`, aid2)
	if n := count(); n != 2 {
		t.Errorf("after the assignment's deletion: %d", n)
	}

	// A merge: Badr into a new account; the annotation follows the membership.
	keep := uuid.New()
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name) VALUES ($1, 'student', $2, 'keep@etu.test', 'Badr K')`, keep, w.A.Org.ID)
	var res string
	if err := f.owner.QueryRow(ctx, `SELECT app_merge_students($1, $2, $3, $4)::text`, w.A.Org.ID, keep, badrAccount, w.Admin.ID).Scan(&res); err != nil || strings.Contains(res, "error") {
		t.Fatalf("merge: %s %v", res, err)
	}
	if n := count(); n != 2 {
		t.Errorf("after the merge: %d", n)
	}
	if rows := export(keep); len(rows) != 1 || rows[0].Body != "Pour Badr" {
		t.Errorf("the kept account's export: %+v", rows)
	}

	// The kept account's purge: her files go, their annotations with them.
	f.exec(t, `UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now() - interval '8 days' WHERE id = $1`, keep)
	var former *uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT app_purge_student($1)`, keep).Scan(&former); err != nil || former == nil {
		t.Fatalf("purge: %v %v", former, err)
	}
	if n := f.count(t, `SELECT count(*) FROM assignment_annotations WHERE body = 'Pour Badr'`); n != 0 {
		t.Errorf("Badr's annotation after the purge: %d", n)
	}
	if n := count(); n != 1 {
		t.Errorf("after the purge: %d", n)
	}

	// Student A's deletion from the class takes hers.
	if err := f.owner.QueryRow(ctx, `SELECT app_delete_class_member($1, $2, $3, $4)::text`, w.A.Org.ID, class, memberA, w.A.Professor.ID).Scan(&res); err != nil || strings.Contains(res, "error") {
		t.Fatalf("member delete: %s %v", res, err)
	}
	if n := count(); n != 0 {
		t.Errorf("after the member's deletion: %d", n)
	}
}
