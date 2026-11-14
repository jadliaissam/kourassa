package assignments_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/rubrics"
)

// rubricBody is a library rubric of two criteria: 0–4 and 0–12 points (16).
const rubricBody = `{"title":"GRILLE-SECRETE","description":"Notes","criteria":[
	{"title":"Fond","description":"","levels":[{"title":"Faible","description":"","points":0},{"title":"Bien","description":"","points":4}]},
	{"title":"Forme","description":"","levels":[{"title":"Faible","description":"","points":0},{"title":"Bien","description":"","points":12}]}]}`

// newRubric creates a library rubric as c through the API.
func (f fixture) newRubric(t *testing.T, body string, c *http.Cookie) rubrics.View {
	t.Helper()
	rec := f.do("POST", "/app/rubrics", body, c)
	var v struct{ Rubric rubrics.View }
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
		t.Fatalf("rubric: %d %s", rec.Code, rec.Body)
	}
	return v.Rubric
}

type rubricResp struct {
	Rubric     *rubrics.Attached `json:"rubric"`
	ItemPoints float64           `json:"item_points"`
	Graded     bool              `json:"graded"`
}

func attachedOf(t *testing.T, rec *httptest.ResponseRecorder) rubricResp {
	t.Helper()
	var v rubricResp
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %d %s: %v", rec.Code, rec.Body, err)
	}
	return v
}

// TestAssignmentRubric (M5-T03b): the class's owner attaches one of their
// rubrics to an assignment as a snapshot; editing or deleting the library
// rubric leaves it as it was; the same rubric again writes nothing; it is
// replaced or detached while the column holds no grade or override, and
// refused (409 rubric_in_use) once it does, until that grade is cleared.
// Another professor's rubric or class 404; a student, the admin and an
// impersonation 403; an archived class 409; no student payload carries it.
func TestAssignmentRubric(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	class, member := f.class(t)
	base := "/app/classes/" + class.String() + "/assignments"
	rec := f.do("POST", base, `{"title":"Devoir","max_points":20,"category_id":null,"opens_at":"","closes_at":"2026-04-10T18:00","body_md":""}`, w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	d := assignment(t, rec)
	if d.Rubric != nil || d.Graded {
		t.Fatalf("a new assignment: %+v", d)
	}
	one := base + "/" + d.ID.String()
	path := one + "/rubric"
	r1 := f.newRubric(t, rubricBody, w.ProfA)
	r2 := f.newRubric(t, strings.Replace(rubricBody, `"points":12`, `"points":20`, 1), w.ProfA)
	rb := f.newRubric(t, rubricBody, w.ProfB)
	attach := func(id uuid.UUID, c *http.Cookie) *httptest.ResponseRecorder {
		return f.do("PUT", path, `{"rubric_id":"`+id.String()+`"}`, c)
	}
	audits := func() int {
		return f.audits(t, "assignment.rubric_attached") + f.audits(t, "assignment.rubric_detached")
	}

	// Who may: the class's owner, with one of their own rubrics.
	if rec := attach(r1.ID, w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another professor's class: %d %s", rec.Code, rec.Body)
	}
	if rec := attach(rb.ID, w.ProfA); rec.Code != http.StatusNotFound || errCode(rec) != "rubric_not_found" {
		t.Errorf("another professor's rubric: %d %s", rec.Code, rec.Body)
	}
	if rec := attach(uuid.New(), w.ProfA); rec.Code != http.StatusNotFound || errCode(rec) != "rubric_not_found" {
		t.Errorf("an unknown rubric: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", base+"/"+uuid.NewString()+"/rubric", `{"rubric_id":"`+r1.ID.String()+`"}`, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown assignment: %d %s", rec.Code, rec.Body)
	}
	for name, body := range map[string]string{"no id": `{}`, "not a uuid": `{"rubric_id":"x"}`, "an unknown field": `{"rubric_id":"` + r1.ID.String() + `","x":1}`} {
		if rec := f.do("PUT", path, body, w.ProfA); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	for name, c := range map[string]*http.Cookie{"a student": w.StudentAC, "the admin": w.AdminC, "an impersonation": w.ImpersonatingA} {
		if rec := attach(r1.ID, c); rec.Code != http.StatusForbidden {
			t.Errorf("%s attaches: %d %s", name, rec.Code, rec.Body)
		}
		if rec := f.do("DELETE", path, "", c); rec.Code != http.StatusForbidden {
			t.Errorf("%s detaches: %d %s", name, rec.Code, rec.Body)
		}
	}
	if n := audits(); n != 0 {
		t.Fatalf("refusals audited: %d", n)
	}

	// Attached to the draft: a snapshot with its ids, total and source; both numbers.
	rec = attach(r1.ID, w.ProfA)
	v := attachedOf(t, rec)
	if rec.Code != http.StatusOK || v.Rubric == nil || v.Rubric.SourceID != r1.ID || v.Rubric.SourceRev != 1 || v.Rubric.Title != "GRILLE-SECRETE" ||
		v.Rubric.TotalPoints != 16 || v.ItemPoints != 20 || v.Graded || v.Rubric.Source != rubrics.SourceSame || len(v.Rubric.Criteria) != 2 ||
		v.Rubric.Criteria[1].ID != r1.Criteria[1].ID || v.Rubric.Criteria[1].Levels[1].ID != r1.Criteria[1].Levels[1].ID || v.Rubric.AttachedAt.IsZero() {
		t.Fatalf("attach: %d %s", rec.Code, rec.Body)
	}
	if n := f.audits(t, "assignment.rubric_attached"); n != 1 {
		t.Fatalf("attach audits: %d", n)
	}
	var meta map[string]string
	if err := f.owner.QueryRow(ctx, `SELECT meta FROM audit_log WHERE action = 'assignment.rubric_attached' AND target_id = $1`, d.ID).Scan(&meta); err != nil ||
		meta["rubric"] != r1.ID.String() || len(meta) != 1 {
		t.Errorf("attach meta: %v %v", meta, err)
	}
	// The professor's read carries it.
	got := assignment(t, f.do("GET", one, "", w.ProfA))
	if got.Rubric == nil || got.Rubric.SourceID != r1.ID || got.Graded {
		t.Fatalf("read: %+v", got.Rubric)
	}
	attachedAt := got.Rubric.AttachedAt
	// The same rubric, unchanged: nothing written.
	if rec := attach(r1.ID, w.ProfA); rec.Code != http.StatusOK || !attachedOf(t, rec).Rubric.AttachedAt.Equal(attachedAt) || audits() != 1 {
		t.Errorf("the same again: %d %s (%d audits)", rec.Code, rec.Body, audits())
	}

	// The library rubric edited: the snapshot stays, its source says changed.
	edit := strings.Replace(strings.Replace(rubricBody, "GRILLE-SECRETE", "Grille modifiée", 1), `"points":4}`, `"points":8}`, 1)
	if rec := f.do("PUT", "/app/rubrics/"+r1.ID.String(), `{"rev":1,`+edit[1:], w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("library edit: %d %s", rec.Code, rec.Body)
	}
	got = assignment(t, f.do("GET", one, "", w.ProfA))
	if got.Rubric.Title != "GRILLE-SECRETE" || got.Rubric.TotalPoints != 16 || got.Rubric.Criteria[0].Levels[1].Points != 4 || got.Rubric.Source != rubrics.SourceChanged {
		t.Fatalf("after the library's edit: %+v", got.Rubric)
	}
	// Attaching it again takes the new version (a replace: the column is ungraded).
	v = attachedOf(t, attach(r1.ID, w.ProfA))
	if v.Rubric.Title != "Grille modifiée" || v.Rubric.TotalPoints != 20 || v.Rubric.SourceRev != 2 || v.Rubric.Source != rubrics.SourceSame || f.audits(t, "assignment.rubric_attached") != 2 {
		t.Fatalf("the new version: %+v", v.Rubric)
	}
	// Replaced by another: the audit names both.
	v = attachedOf(t, attach(r2.ID, w.ProfA))
	if v.Rubric.SourceID != r2.ID || v.Rubric.TotalPoints != 24 {
		t.Fatalf("replaced: %+v", v.Rubric)
	}
	if err := f.owner.QueryRow(ctx, `SELECT meta FROM audit_log WHERE action = 'assignment.rubric_attached' AND target_id = $1 ORDER BY at DESC, id DESC LIMIT 1`, d.ID).Scan(&meta); err != nil ||
		meta["rubric"] != r2.ID.String() || meta["previous"] != r1.ID.String() {
		t.Errorf("replace meta: %v %v", meta, err)
	}
	// The library rubric deleted: the snapshot stays, its source says deleted.
	if rec := f.do("DELETE", "/app/rubrics/"+r2.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("library delete: %d", rec.Code)
	}
	got = assignment(t, f.do("GET", one, "", w.ProfA))
	if got.Rubric == nil || got.Rubric.SourceID != r2.ID || got.Rubric.TotalPoints != 24 || got.Rubric.Source != rubrics.SourceDeleted {
		t.Fatalf("after the library's delete: %+v", got.Rubric)
	}

	// Graded: detach and replace refused; the same snapshot again still answers.
	cell := "/app/classes/" + class.String() + "/gradebook/columns/" + d.ID.String() + "/grades/" + member.String()
	if rec := f.do("PUT", cell, `{"value":12}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("grade: %d %s", rec.Code, rec.Body)
	}
	before := audits()
	if rec := f.do("DELETE", path, "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "rubric_in_use" {
		t.Errorf("detach when graded: %d %s", rec.Code, rec.Body)
	}
	if rec := attach(r1.ID, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "rubric_in_use" {
		t.Errorf("replace when graded: %d %s", rec.Code, rec.Body)
	}
	if got := assignment(t, f.do("GET", one, "", w.ProfA)); !got.Graded || got.Rubric == nil || got.Rubric.SourceID != r2.ID {
		t.Errorf("graded read: %+v", got)
	}
	// The grade cleared, an override set: still in use; removed: free again.
	if rec := f.do("PUT", cell, `{"value":null}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("clear: %d %s", rec.Code, rec.Body)
	}
	override := "/app/classes/" + class.String() + "/gradebook/columns/" + d.ID.String() + "/overrides/" + member.String()
	if rec := f.do("PUT", override, `{"excused":true,"reason":"Malade"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("override: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", path, "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "rubric_in_use" {
		t.Errorf("detach with an override: %d %s", rec.Code, rec.Body)
	}
	if audits() != before {
		t.Fatalf("refusals audited")
	}
	if rec := f.do("DELETE", override, "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("override removed: %d %s", rec.Code, rec.Body)
	}
	rec = f.do("DELETE", path, "", w.ProfA)
	if v := attachedOf(t, rec); rec.Code != http.StatusOK || v.Rubric != nil || v.Graded || v.ItemPoints != 20 {
		t.Fatalf("detach: %d %s", rec.Code, rec.Body)
	}
	if err := f.owner.QueryRow(ctx, `SELECT meta FROM audit_log WHERE action = 'assignment.rubric_detached' AND target_id = $1`, d.ID).Scan(&meta); err != nil ||
		meta["rubric"] != r2.ID.String() || len(meta) != 1 {
		t.Errorf("detach meta: %v %v", meta, err)
	}
	var stored *string
	if err := f.owner.QueryRow(ctx, `SELECT rubric::text FROM assignments WHERE assessment_id = $1`, d.ID).Scan(&stored); err != nil || stored != nil {
		t.Errorf("stored after detach: %v %v", stored, err)
	}
	// Detaching none: nothing.
	if rec := f.do("DELETE", path, "", w.ProfA); rec.Code != http.StatusOK || attachedOf(t, rec).Rubric != nil || f.audits(t, "assignment.rubric_detached") != 1 {
		t.Errorf("detach none: %d %s", rec.Code, rec.Body)
	}
	// A first rubric on a graded column is taken (only detaching and replacing are refused).
	if rec := f.do("PUT", cell, `{"value":10}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if rec := attach(r1.ID, w.ProfA); rec.Code != http.StatusOK || !attachedOf(t, rec).Graded {
		t.Errorf("attach on a graded column: %d %s", rec.Code, rec.Body)
	}

	// No student payload carries it: their assignments, their grades.
	if rec := f.do("POST", one+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	f.exec(t, `UPDATE assessments SET grades_published_at = now() WHERE id = $1`, d.ID)
	if len(f.mine(t, class, w.StudentAC)) != 1 {
		t.Fatal("the student sees no assignment")
	}
	for _, p := range []string{"/app/me/classes/" + class.String() + "/assignments", "/app/me/classes/" + class.String() + "/grades"} {
		rec := f.do("GET", p, "", w.StudentAC)
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "rubric") || strings.Contains(rec.Body.String(), "Grille") || strings.Contains(rec.Body.String(), "GRILLE") {
			t.Errorf("student %s: %d %s", p, rec.Code, rec.Body)
		}
	}

	// An archived class: read only.
	f.exec(t, `DELETE FROM grades WHERE assessment_id = $1`, d.ID)
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, class)
	for _, m := range []string{"PUT", "DELETE"} {
		if rec := f.do(m, path, `{"rubric_id":"`+r1.ID.String()+`"}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
			t.Errorf("archived %s: %d %s", m, rec.Code, rec.Body)
		}
	}
	// The impersonation reads it.
	if got := assignment(t, f.do("GET", one, "", w.ImpersonatingA)); got.Rubric == nil {
		t.Errorf("impersonation read: %+v", got)
	}
}
